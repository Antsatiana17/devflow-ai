// Package tools contient le registre d'outils : contrôleur d'accès entre le
// LLM et les outils. Le modèle propose un appel, le registre décide.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

// ErrTimeout est renvoyée quand un outil dépasse le délai imposé par le registre.
var ErrTimeout = errors.New("tool: timeout")

// permRank ordonne les permissions : read < write < destructive < exec.
// Une permission inconnue n'a pas de rang et est toujours refusée.
var permRank = map[ports.Permission]int{
	ports.PermRead:        0,
	ports.PermWrite:       1,
	ports.PermDestructive: 2,
	ports.PermExec:        3,
}

// Config fixe les règles appliquées à tous les outils.
type Config struct {
	MaxPermission  ports.Permission // permission maximale de la phase (MVP 1 : PermRead)
	Timeout        time.Duration    // délai maximal par appel
	MaxOutputBytes int              // taille maximale de la sortie renvoyée au LLM
}

// Spec décrit un outil pour le prompt système.
type Spec struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

type entry struct {
	tool   ports.Tool
	schema *schema
}

// Registry est sûr pour un usage concurrent en lecture une fois les outils
// enregistrés ; Register n'est pas prévu pour être appelé en parallèle d'Execute.
type Registry struct {
	cfg   Config
	tools map[string]entry
}

func NewRegistry(cfg Config) (*Registry, error) {
	if _, ok := permRank[cfg.MaxPermission]; !ok {
		return nil, fmt.Errorf("registry: permission maximale inconnue %q", cfg.MaxPermission)
	}
	if cfg.Timeout <= 0 {
		return nil, errors.New("registry: Timeout doit être > 0")
	}
	if cfg.MaxOutputBytes <= 0 {
		return nil, errors.New("registry: MaxOutputBytes doit être > 0")
	}
	return &Registry{cfg: cfg, tools: make(map[string]entry)}, nil
}

// Register ajoute un outil. Refuse nom vide ou en double, permission inconnue
// et schéma invalide ou non supporté.
func (r *Registry) Register(t ports.Tool) error {
	name := t.Name()
	if name == "" {
		return errors.New("registry: nom d'outil vide")
	}
	if _, dup := r.tools[name]; dup {
		return fmt.Errorf("registry: outil %q déjà enregistré", name)
	}
	if _, ok := permRank[t.Permission()]; !ok {
		return fmt.Errorf("registry: outil %q: permission inconnue %q", name, t.Permission())
	}
	s, err := compileSchema(t.InputSchema())
	if err != nil {
		return fmt.Errorf("registry: outil %q: %w", name, err)
	}
	r.tools[name] = entry{tool: t, schema: s}
	return nil
}

// Specs renvoie les outils enregistrés, triés par nom (prompt déterministe).
func (r *Registry) Specs() []Spec {
	specs := make([]Spec, 0, len(r.tools))
	for _, e := range r.tools {
		specs = append(specs, Spec{
			Name:        e.tool.Name(),
			Description: e.tool.Description(),
			InputSchema: json.RawMessage(e.tool.InputSchema()),
		})
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].Name < specs[j].Name })
	return specs
}

// Execute applique, dans l'ordre : existence, permission, schéma, puis exécute
// avec timeout et plafonne la taille de la sortie.
func (r *Registry) Execute(ctx context.Context, name string, input json.RawMessage) (ports.ToolResult, error) {
	e, ok := r.tools[name]
	if !ok {
		return ports.ToolResult{}, fmt.Errorf("%w: %q", ports.ErrUnknownTool, name)
	}
	perm := e.tool.Permission()
	if rank, ok := permRank[perm]; !ok || rank > permRank[r.cfg.MaxPermission] {
		return ports.ToolResult{}, fmt.Errorf("%w: outil %q (permission %q, maximum %q)",
			ports.ErrDenied, name, perm, r.cfg.MaxPermission)
	}
	if err := e.schema.validateInput(input); err != nil {
		return ports.ToolResult{}, fmt.Errorf("outil %q: %w", name, err)
	}
	if err := ctx.Err(); err != nil {
		return ports.ToolResult{}, err
	}

	tctx, cancel := context.WithTimeout(ctx, r.cfg.Timeout)
	defer cancel()

	type outcome struct {
		res ports.ToolResult
		err error
	}
	ch := make(chan outcome, 1) // bufferisé : une goroutine tardive ne fuit pas
	go func() {
		defer func() {
			if p := recover(); p != nil {
				ch <- outcome{err: fmt.Errorf("tool %q: panic: %v", name, p)}
			}
		}()
		res, err := e.tool.Execute(tctx, input)
		ch <- outcome{res, err}
	}()

	select {
	case o := <-ch:
		if o.err != nil {
			return ports.ToolResult{}, o.err
		}
		return r.capOutput(o.res), nil
	case <-tctx.Done():
		if err := ctx.Err(); err != nil {
			return ports.ToolResult{}, err // annulation par l'appelant
		}
		return ports.ToolResult{}, fmt.Errorf("%w: outil %q après %s", ErrTimeout, name, r.cfg.Timeout)
	}
}

// capOutput tronque la sortie sans couper un caractère UTF-8 en deux.
func (r *Registry) capOutput(res ports.ToolResult) ports.ToolResult {
	if len(res.Output) <= r.cfg.MaxOutputBytes {
		return res
	}
	cut := r.cfg.MaxOutputBytes
	for cut > 0 && !utf8.RuneStart(res.Output[cut]) {
		cut--
	}
	res.Output = res.Output[:cut]
	res.Truncated = true
	return res
}
