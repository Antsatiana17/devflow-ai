package ports

import (
	"context"
	"encoding/json"
	"errors"
)

// Permission classe le niveau de risque d'un outil ; le registre refuse
// tout outil dont la permission dépasse celle de la phase en cours.
type Permission string

const (
	PermRead        Permission = "read"
	PermWrite       Permission = "write"
	PermDestructive Permission = "destructive"
	PermExec        Permission = "exec"
)

var (
	ErrInvalidInput = errors.New("tool: invalid input")
	ErrDenied       = errors.New("tool: permission denied")
	ErrUnknownTool  = errors.New("tool: unknown tool")
)

// ToolResult est la sortie d'un outil, renvoyée au LLM comme observation (donnée non fiable).
type ToolResult struct {
	Output    string
	Truncated bool // sortie tronquée (limite de taille)
}

// Tool est une capacité que l'agent peut demander ; c'est le code qui l'exécute, jamais le modèle.
// Le registre valide l'entrée avec InputSchema et impose timeout et taille max avant Execute.
type Tool interface {
	Name() string        // identifiant unique cité par le LLM
	Description() string // montrée au LLM dans le prompt
	InputSchema() []byte // JSON Schema (objet)
	Permission() Permission
	Execute(ctx context.Context, input json.RawMessage) (ToolResult, error)
}
