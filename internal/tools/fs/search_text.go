package fs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

const searchTextSchema = `{
  "type": "object",
  "properties": {
    "query": {
      "type": "string",
      "description": "Texte littéral à chercher.",
      "minLength": 1,
      "maxLength": 200
    },
    "path": {
      "type": "string",
      "description": "Dossier où commencer (défaut '.').",
      "maxLength": 1024
    },
    "max_results": {
      "type": "integer",
      "description": "Nombre maximal de correspondances (défaut 20, maximum 50).",
      "minimum": 1,
      "maximum": 50
    },
    "case_sensitive": {
      "type": "boolean",
      "description": "Sensible à la casse (défaut true)."
    }
  },
  "required": ["query"],
  "additionalProperties": false
}`

// SearchText cherche un texte littéral dans les fichiers du dépôt, en
// parcourant les dossiers en largeur avec ListFiles et ReadFile.
type SearchText struct{ ws ports.Workspace }

func NewSearchText(ws ports.Workspace) *SearchText { return &SearchText{ws: ws} }

func (*SearchText) Name() string { return "search_text" }
func (*SearchText) Description() string {
	return "Cherche un texte littéral (sous-chaîne, pas une expression régulière) dans les fichiers " +
		"du dépôt, en parcourant les dossiers. Renvoie des lignes au format chemin:ligne: texte. " +
		"Ignore .git, node_modules, traces et les fichiers binaires."
}
func (*SearchText) InputSchema() []byte          { return []byte(searchTextSchema) }
func (*SearchText) Permission() ports.Permission { return ports.PermRead }

type searchInput struct {
	Query         string `json:"query"`
	Path          string `json:"path"`
	MaxResults    *int   `json:"max_results"`
	CaseSensitive *bool  `json:"case_sensitive"`
}

// searchState regroupe les compteurs d'une recherche et la raison d'arrêt.
type searchState struct {
	matches      []string
	filesRead    int
	filesSkipped int // illisibles, binaires, refusés par la politique
	filesPartial int // lus en partie (> maxSearchFileBytes)
	totalBytes   int64
	listPartial  bool   // un dossier avait plus de maxSearchDirEntries entrées
	stop         string // "", "résultats", "fichiers", "octets"
}

type queueItem struct {
	dir   string
	depth int
}

func (t *SearchText) Execute(ctx context.Context, input json.RawMessage) (ports.ToolResult, error) {
	var in searchInput
	if err := decode(input, &in); err != nil {
		return ports.ToolResult{}, err
	}
	if in.Query == "" {
		return ports.ToolResult{}, invalidInput("query est obligatoire")
	}
	start := in.Path
	if start == "" {
		start = "."
	}
	limit := defaultSearchResults
	if in.MaxResults != nil {
		if *in.MaxResults < 1 {
			return ports.ToolResult{}, invalidInput("max_results doit être >= 1")
		}
		limit = min(*in.MaxResults, maxSearchResults)
	}
	caseSensitive := in.CaseSensitive == nil || *in.CaseSensitive
	needle := in.Query
	if !caseSensitive {
		needle = strings.ToLower(needle)
	}

	// Refus immédiat d'un point de départ hors dépôt, sans parcours.
	if _, err := t.ws.Resolve(start); err != nil {
		return ports.ToolResult{}, mapError(err)
	}

	st := &searchState{}
	queue := []queueItem{{dir: start}}
walk:
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return ports.ToolResult{}, err
		}
		item := queue[0]
		queue = queue[1:]

		entries, trunc, err := t.ws.ListFiles(ctx, item.dir, maxSearchDirEntries)
		if err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return ports.ToolResult{}, cerr
			}
			st.filesSkipped++ // un dossier illisible n'arrête pas la recherche
			continue
		}
		if trunc {
			st.listPartial = true
		}

		for _, e := range entries {
			if e.IsDir {
				if skippedDirs[path.Base(e.Path)] {
					continue
				}
				if item.depth+1 <= maxSearchDepth {
					queue = append(queue, queueItem{dir: e.Path, depth: item.depth + 1})
				}
				continue
			}
			if st.filesRead >= maxSearchFiles {
				st.stop = "fichiers"
				break walk
			}
			if st.totalBytes >= maxSearchTotalBytes {
				st.stop = "octets"
				break walk
			}
			if err := ctx.Err(); err != nil {
				return ports.ToolResult{}, err
			}
			if err := t.searchFile(ctx, e.Path, needle, caseSensitive, limit, st); err != nil {
				return ports.ToolResult{}, err
			}
			if st.stop != "" {
				break walk
			}
		}
	}

	return formatSearch(in.Query, start, st), nil
}

// searchFile lit un fichier et ajoute ses correspondances à st. Elle ne
// renvoie d'erreur que pour l'annulation du contexte ; tout autre échec
// (lecture, politique, binaire) incrémente filesSkipped.
func (t *SearchText) searchFile(ctx context.Context, p, needle string, caseSensitive bool, limit int, st *searchState) error {
	resolved, err := t.ws.Resolve(p)
	if err != nil || denySensitive(p, resolved) != nil {
		st.filesSkipped++
		return nil
	}
	data, trunc, err := t.ws.ReadFile(ctx, p, 0, maxSearchFileBytes)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		st.filesSkipped++
		return nil
	}
	st.totalBytes += int64(len(data))
	if hasNUL(data) {
		st.filesSkipped++
		return nil
	}
	st.filesRead++
	if trunc {
		st.filesPartial++
	}

	for i, line := range bytes.Split(data, []byte{'\n'}) {
		s := strings.TrimRight(toValidUTF8(string(line)), "\r")
		hay := s
		if !caseSensitive {
			hay = strings.ToLower(s)
		}
		if !strings.Contains(hay, needle) {
			continue
		}
		st.matches = append(st.matches,
			fmt.Sprintf("%s:%d: %s", p, i+1, clip(strings.TrimSpace(s), maxMatchLineRunes)))
		if len(st.matches) >= limit {
			st.stop = "résultats"
			return nil
		}
	}
	return nil
}

// formatSearch dit toujours pourquoi un résultat est incomplet, pour que le
// modèle ne confonde pas « aucun résultat » avec « absent du dépôt ».
func formatSearch(query, start string, st *searchState) ports.ToolResult {
	var b strings.Builder
	if n := len(st.matches); n == 0 {
		fmt.Fprintf(&b, "[search_text query=%q path=%q : aucun résultat]", query, start)
	} else {
		fmt.Fprintf(&b, "[search_text query=%q path=%q : %d %s]", query, start, n, plural(n, "résultat", "résultats"))
	}
	for _, m := range st.matches {
		b.WriteString("\n" + m)
	}

	var notes []string
	switch st.stop {
	case "résultats":
		notes = append(notes, "limite de résultats atteinte")
	case "fichiers":
		notes = append(notes, "limite de fichiers lus atteinte")
	case "octets":
		notes = append(notes, "limite d'octets lus atteinte")
	}
	if st.listPartial {
		notes = append(notes, fmt.Sprintf("certains dossiers contiennent plus de %d entrées (non toutes parcourues)", maxSearchDirEntries))
	}
	if st.filesPartial > 0 {
		notes = append(notes, fmt.Sprintf("%d %s lus seulement en partie", st.filesPartial, plural(st.filesPartial, "fichier", "fichiers")))
	}
	truncated := len(notes) > 0
	if !truncated {
		notes = append(notes, "résultats complets")
	}
	fmt.Fprintf(&b, "\n[%d %s lus, %d ignorés ; %s]",
		st.filesRead, plural(st.filesRead, "fichier", "fichiers"), st.filesSkipped, strings.Join(notes, " ; "))
	return ports.ToolResult{Output: b.String(), Truncated: truncated}
}
