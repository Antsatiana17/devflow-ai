package fs

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

const listFilesSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Dossier relatif à la racine. Défaut : '.' (la racine).",
      "maxLength": 1024
    },
    "max_entries": {
      "type": "integer",
      "description": "Nombre maximal d'entrées (défaut et maximum : 200).",
      "minimum": 1,
      "maximum": 200
    }
  },
  "additionalProperties": false
}`

// ListFiles liste un dossier du dépôt (non récursif).
type ListFiles struct{ ws ports.Workspace }

func NewListFiles(ws ports.Workspace) *ListFiles { return &ListFiles{ws: ws} }

func (*ListFiles) Name() string { return "list_files" }
func (*ListFiles) Description() string {
	return "Liste le contenu d'un dossier du dépôt (non récursif). Les chemins renvoyés sont " +
		"relatifs à la racine du dépôt et réutilisables tels quels avec read_file."
}
func (*ListFiles) InputSchema() []byte          { return []byte(listFilesSchema) }
func (*ListFiles) Permission() ports.Permission { return ports.PermRead }

type listFilesInput struct {
	Path       string `json:"path"`
	MaxEntries *int   `json:"max_entries"`
}

func (t *ListFiles) Execute(ctx context.Context, input json.RawMessage) (ports.ToolResult, error) {
	var in listFilesInput
	if err := decode(input, &in); err != nil {
		return ports.ToolResult{}, err
	}
	dir := in.Path
	if dir == "" {
		dir = "."
	}
	n := maxListEntries
	if in.MaxEntries != nil {
		if *in.MaxEntries < 1 {
			return ports.ToolResult{}, invalidInput("max_entries doit être >= 1")
		}
		n = min(*in.MaxEntries, maxListEntries)
	}

	entries, truncated, err := t.ws.ListFiles(ctx, dir, n)
	if err != nil {
		return ports.ToolResult{}, mapError(err)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "[list_files path=%q : %d %s]", dir, len(entries), plural(len(entries), "entrée", "entrées"))
	for _, e := range entries {
		if e.IsDir {
			fmt.Fprintf(&b, "\ndir   %s/", e.Path)
		} else {
			fmt.Fprintf(&b, "\nfile  %s  %d octets", e.Path, e.Size)
		}
	}
	if truncated {
		b.WriteString("\n[tronqué : d'autres entrées existent ; précisez un sous-dossier]")
	}
	return ports.ToolResult{Output: b.String(), Truncated: truncated}, nil
}
