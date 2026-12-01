package ports

import (
	"context"
	"encoding/json"
	"testing"
)

// Faux de test : prouvent que les contrats sont implémentables et serviront
// à tester le registre et la boucle d'agent (MVP 1) sans disque ni réseau.

type fakeTool struct{}

func (fakeTool) Name() string           { return "fake" }
func (fakeTool) Description() string    { return "outil factice" }
func (fakeTool) InputSchema() []byte    { return []byte(`{"type":"object"}`) }
func (fakeTool) Permission() Permission { return PermRead }
func (fakeTool) Execute(ctx context.Context, in json.RawMessage) (ToolResult, error) {
	return ToolResult{Output: string(in)}, nil
}

type fakeWorkspace struct{ files map[string]string }

func (fakeWorkspace) Root() string                       { return "/fake" }
func (fakeWorkspace) Resolve(rel string) (string, error) { return rel, nil }
func (f fakeWorkspace) ListFiles(ctx context.Context, dir string, max int) ([]FileInfo, bool, error) {
	var out []FileInfo
	for p, c := range f.files {
		out = append(out, FileInfo{Path: p, Size: int64(len(c))})
	}
	return out, false, nil
}
func (f fakeWorkspace) ReadFile(ctx context.Context, rel string, offset, max int64) ([]byte, bool, error) {
	c, ok := f.files[rel]
	if !ok {
		return nil, false, ErrNotFound
	}
	return []byte(c), false, nil
}

var (
	_ Tool      = fakeTool{}
	_ Workspace = fakeWorkspace{}
)

func TestFakesWork(t *testing.T) {
	r, err := fakeTool{}.Execute(context.Background(), json.RawMessage(`{"a":1}`))
	if err != nil || r.Output != `{"a":1}` {
		t.Fatalf("got %+v, %v", r, err)
	}
	if _, _, err := (fakeWorkspace{}).ReadFile(context.Background(), "x", 0, 10); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
