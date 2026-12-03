// Package fs contient les outils en lecture seule exposés au LLM
// (list_files, read_file, search_text). Chaque outil enveloppe un
// ports.Workspace : la sécurité des chemins reste dans le workspace, l'outil
// décode le JSON, applique ses plafonds et sa politique, puis formate un texte.
//
// Ce package n'importe jamais os ni path/filepath : les chemins sont des
// chaînes relatives à la racine, avec le séparateur '/'.
package fs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

// Plafonds des outils. Ils restent inférieurs à Config.MaxOutputBytes du
// registre (à régler à 48 Ko minimum) : ainsi, c'est l'outil qui tronque, avec
// le conseil « reprendre à offset=N », et non le registre à l'aveugle.
const (
	maxListEntries       = 200
	defaultReadBytes     = 8192
	maxReadBytes         = 32768
	defaultSearchResults = 20
	maxSearchResults     = 50
	maxSearchDepth       = 20
	maxSearchDirEntries  = 1000
	maxMatchLineRunes    = 200
)

// Variables (et non constantes) uniquement pour que les tests puissent les
// abaisser. Elles ne sont pas configurables en production.
var (
	maxSearchFiles            = 2000
	maxSearchFileBytes  int64 = 256 * 1024
	maxSearchTotalBytes int64 = 16 << 20
)

// skippedDirs ne sont jamais parcourus par search_text.
var skippedDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"traces":       true,
}

// toolError est l'erreur renvoyée au registre puis à la boucle d'agent.
// msg est le seul texte destiné au LLM : fixe, sans chemin absolu ni détail
// système. kind permet errors.Is (ports.ErrOutsideWorkspace, ...).
type toolError struct {
	kind error
	msg  string
}

func (e *toolError) Error() string { return e.msg }
func (e *toolError) Unwrap() error { return e.kind }

func invalidInput(msg string) error {
	return &toolError{kind: ports.ErrInvalidInput, msg: msg}
}

// mapError convertit une erreur du workspace en erreur destinée au LLM.
func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err // le registre sait les distinguer
	case errors.Is(err, ports.ErrOutsideWorkspace):
		return &toolError{kind: ports.ErrOutsideWorkspace, msg: "chemin refusé : hors du dépôt"}
	case errors.Is(err, ports.ErrNotFound):
		return &toolError{kind: ports.ErrNotFound, msg: "chemin introuvable"}
	default:
		// Le détail (souvent un chemin absolu) ne sort pas.
		return &toolError{kind: err, msg: "accès impossible"}
	}
}

// decode remplit v depuis l'entrée JSON de l'outil. Le registre a déjà validé
// le schéma ; ce décodage est une seconde ceinture (champs inconnus refusés,
// entrée vide ou null traitée comme {}).
func decode(input json.RawMessage, v any) error {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		trimmed = []byte(`{}`)
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return invalidInput("arguments invalides")
	}
	return nil
}

// denySensitive refuse la lecture de fichiers qui contiennent typiquement des
// secrets. rel est le chemin demandé ; resolved est le chemin canonique renvoyé
// par ws.Resolve (il capte un lien dont la cible est .env). Le chemin canonique
// n'est comparé que par segments, jamais affiché.
func denySensitive(rel, resolved string) error {
	if isSensitive(rel) || isSensitive(resolved) {
		return &toolError{kind: ports.ErrDenied, msg: "fichier protégé : lecture refusée"}
	}
	return nil
}

func isSensitive(p string) bool {
	segs := strings.Split(strings.ReplaceAll(p, `\`, "/"), "/")
	for i, s := range segs {
		low := strings.ToLower(s)
		if low == ".git" && i < len(segs)-1 { // le contenu de .git ; le dossier se liste
			return true
		}
		if low == ".env" || (strings.HasPrefix(low, ".env.") &&
			low != ".env.example" && low != ".env.sample") {
			return true
		}
	}
	return false
}

func hasNUL(b []byte) bool { return bytes.IndexByte(b, 0) >= 0 }

// toValidUTF8 remplace les octets invalides par U+FFFD avant affichage.
func toValidUTF8(s string) string { return strings.ToValidUTF8(s, "�") }

// clip coupe s à n runes (jamais au milieu d'une rune) et ajoute « … ».
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// trimPartialRune retire une rune incomplète en fin de b. Si le retrait vide
// b, b est rendu tel quel : sinon une lecture paginée ne progresserait jamais.
func trimPartialRune(b []byte) []byte {
	end := len(b)
	for i := 1; i <= utf8.UTFMax && i <= end; i++ {
		if utf8.RuneStart(b[end-i]) {
			if !utf8.FullRune(b[end-i:]) && end-i > 0 {
				return b[:end-i]
			}
			return b
		}
	}
	return b
}

func plural(n int, one, many string) string {
	if n > 1 {
		return many
	}
	return one
}
