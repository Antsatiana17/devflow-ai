package fs

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

const readFileSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Fichier relatif à la racine du dépôt.",
      "minLength": 1,
      "maxLength": 1024
    },
    "offset": {
      "type": "integer",
      "description": "Position de départ en octets (défaut 0).",
      "minimum": 0
    },
    "max_bytes": {
      "type": "integer",
      "description": "Octets maximum à lire (défaut 8192, maximum 32768).",
      "minimum": 1,
      "maximum": 32768
    }
  },
  "required": ["path"],
  "additionalProperties": false
}`

// ReadFile lit une plage d'un fichier texte du dépôt.
type ReadFile struct{ ws ports.Workspace }

func NewReadFile(ws ports.Workspace) *ReadFile { return &ReadFile{ws: ws} }

func (*ReadFile) Name() string { return "read_file" }
func (*ReadFile) Description() string {
	return "Lit une plage d'un fichier texte du dépôt. Renvoie au plus max_bytes octets à partir de " +
		"offset. Si le résultat est tronqué, relancez avec l'offset indiqué pour lire la suite."
}
func (*ReadFile) InputSchema() []byte          { return []byte(readFileSchema) }
func (*ReadFile) Permission() ports.Permission { return ports.PermRead }

type readFileInput struct {
	Path     string `json:"path"`
	Offset   *int64 `json:"offset"`
	MaxBytes *int64 `json:"max_bytes"`
}

func (t *ReadFile) Execute(ctx context.Context, input json.RawMessage) (ports.ToolResult, error) {
	var in readFileInput
	if err := decode(input, &in); err != nil {
		return ports.ToolResult{}, err
	}
	if in.Path == "" {
		return ports.ToolResult{}, invalidInput("path est obligatoire")
	}
	offset := int64(0)
	if in.Offset != nil {
		offset = *in.Offset
	}
	limit := int64(defaultReadBytes)
	if in.MaxBytes != nil {
		limit = *in.MaxBytes
	}
	if offset < 0 || limit < 1 {
		return ports.ToolResult{}, invalidInput("offset doit être >= 0 et max_bytes >= 1")
	}
	limit = min(limit, int64(maxReadBytes))

	resolved, err := t.ws.Resolve(in.Path)
	if err != nil {
		return ports.ToolResult{}, mapError(err)
	}
	if err := denySensitive(in.Path, resolved); err != nil {
		return ports.ToolResult{}, err
	}

	data, truncated, err := t.ws.ReadFile(ctx, in.Path, offset, limit)
	if err != nil {
		return ports.ToolResult{}, mapError(err)
	}

	if len(data) == 0 {
		return ports.ToolResult{
			Output: fmt.Sprintf("[read_file path=%q offset=%d : fin de fichier, rien à lire]", in.Path, offset),
		}, nil
	}
	if hasNUL(data) {
		return ports.ToolResult{
			Output: fmt.Sprintf("[read_file path=%q : fichier binaire, contenu non affiché]", in.Path),
		}, nil
	}
	if truncated {
		data = trimPartialRune(data)
	}

	next := offset + int64(len(data))
	out := fmt.Sprintf("[read_file path=%q octets %d-%d]\n%s", in.Path, offset, next-1, toValidUTF8(string(data)))
	if truncated {
		out += fmt.Sprintf("\n[tronqué : reprendre avec offset=%d]", next)
	}
	return ports.ToolResult{Output: out, Truncated: truncated}, nil
}
