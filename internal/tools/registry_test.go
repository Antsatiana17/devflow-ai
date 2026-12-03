package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

type fakeTool struct {
	name   string
	perm   ports.Permission
	schema string
	exec   func(ctx context.Context, in json.RawMessage) (ports.ToolResult, error)
	calls  int
}

func (f *fakeTool) Name() string        { return f.name }
func (f *fakeTool) Description() string { return "fake " + f.name }
func (f *fakeTool) InputSchema() []byte { return []byte(f.schema) }
func (f *fakeTool) Permission() ports.Permission {
	return f.perm
}
func (f *fakeTool) Execute(ctx context.Context, in json.RawMessage) (ports.ToolResult, error) {
	f.calls++
	if f.exec != nil {
		return f.exec(ctx, in)
	}
	return ports.ToolResult{Output: "ok"}, nil
}

const pathSchema = `{
  "type":"object",
  "properties":{
    "path":{"type":"string","minLength":1,"maxLength":50},
    "limit":{"type":"integer","minimum":1,"maximum":100},
    "mode":{"type":"string","enum":["a","b"]},
    "tags":{"type":"array","items":{"type":"string"},"maxItems":2}
  },
  "required":["path"]
}`

func newReg(t *testing.T, mutate func(*Config)) *Registry {
	t.Helper()
	cfg := Config{MaxPermission: ports.PermRead, Timeout: time.Second, MaxOutputBytes: 100}
	if mutate != nil {
		mutate(&cfg)
	}
	r, err := NewRegistry(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNewRegistryConfig(t *testing.T) {
	bad := []Config{
		{MaxPermission: "bogus", Timeout: time.Second, MaxOutputBytes: 1},
		{MaxPermission: ports.PermRead, Timeout: 0, MaxOutputBytes: 1},
		{MaxPermission: ports.PermRead, Timeout: time.Second, MaxOutputBytes: 0},
	}
	for i, c := range bad {
		if _, err := NewRegistry(c); err == nil {
			t.Errorf("cas %d: erreur attendue", i)
		}
	}
}

func TestRegister(t *testing.T) {
	r := newReg(t, nil)
	good := &fakeTool{name: "read_file", perm: ports.PermRead, schema: pathSchema}
	if err := r.Register(good); err != nil {
		t.Fatal(err)
	}
	cases := map[string]*fakeTool{
		"doublon":          {name: "read_file", perm: ports.PermRead, schema: pathSchema},
		"nom vide":         {name: "", perm: ports.PermRead, schema: pathSchema},
		"perm inconnue":    {name: "x", perm: "bogus", schema: pathSchema},
		"schéma non JSON":  {name: "y", perm: ports.PermRead, schema: `{`},
		"racine non objet": {name: "z", perm: ports.PermRead, schema: `{"type":"string"}`},
		"mot-clé non supporté": {name: "w", perm: ports.PermRead,
			schema: `{"type":"object","properties":{"p":{"type":"string","pattern":"^a"}}}`},
		"required orphelin": {name: "v", perm: ports.PermRead,
			schema: `{"type":"object","properties":{},"required":["p"]}`},
	}
	for name, tool := range cases {
		if err := r.Register(tool); err == nil {
			t.Errorf("%s: erreur attendue", name)
		}
	}
}

func TestExecuteUnknownTool(t *testing.T) {
	r := newReg(t, nil)
	_, err := r.Execute(context.Background(), "inventé", json.RawMessage(`{}`))
	if !errors.Is(err, ports.ErrUnknownTool) {
		t.Errorf("attendu ErrUnknownTool, obtenu %v", err)
	}
}

func TestExecutePermission(t *testing.T) {
	r := newReg(t, nil)
	tools := map[string]ports.Permission{
		"w": ports.PermWrite, "d": ports.PermDestructive, "e": ports.PermExec,
	}
	fakes := map[string]*fakeTool{}
	for n, p := range tools {
		ft := &fakeTool{name: n, perm: p, schema: `{"type":"object"}`}
		fakes[n] = ft
		if err := r.Register(ft); err != nil {
			t.Fatal(err)
		}
	}
	for n := range tools {
		_, err := r.Execute(context.Background(), n, json.RawMessage(`{}`))
		if !errors.Is(err, ports.ErrDenied) {
			t.Errorf("%s: attendu ErrDenied, obtenu %v", n, err)
		}
		if fakes[n].calls != 0 {
			t.Errorf("%s: l'outil refusé ne doit jamais être exécuté", n)
		}
	}

	// Une phase plus permissive autorise write mais pas exec.
	r2 := newReg(t, func(c *Config) { c.MaxPermission = ports.PermWrite })
	_ = r2.Register(&fakeTool{name: "w", perm: ports.PermWrite, schema: `{"type":"object"}`})
	_ = r2.Register(&fakeTool{name: "e", perm: ports.PermExec, schema: `{"type":"object"}`})
	if _, err := r2.Execute(context.Background(), "w", nil); err != nil {
		t.Errorf("write autorisé en phase write: %v", err)
	}
	if _, err := r2.Execute(context.Background(), "e", nil); !errors.Is(err, ports.ErrDenied) {
		t.Errorf("exec refusé en phase write: %v", err)
	}
}

func TestExecuteInputValidation(t *testing.T) {
	r := newReg(t, nil)
	ft := &fakeTool{name: "read_file", perm: ports.PermRead, schema: pathSchema}
	if err := r.Register(ft); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	valid := []string{
		`{"path":"a.txt"}`,
		`{"path":"a.txt","limit":10,"mode":"a","tags":["x","y"]}`,
		`{"path":"a.txt","limit":10.0}`,
	}
	for _, in := range valid {
		if _, err := r.Execute(ctx, "read_file", json.RawMessage(in)); err != nil {
			t.Errorf("%s: %v", in, err)
		}
	}

	invalid := map[string]string{
		"champ requis absent":  `{}`,
		"entrée vide":          ``,
		"null":                 `null`,
		"champ en trop":        `{"path":"a","extra":1}`,
		"mauvais type":         `{"path":42}`,
		"string vide":          `{"path":""}`,
		"trop long":            `{"path":"` + strings.Repeat("a", 51) + `"}`,
		"entier flottant":      `{"path":"a","limit":1.5}`,
		"sous minimum":         `{"path":"a","limit":0}`,
		"au-dessus du maximum": `{"path":"a","limit":101}`,
		"limit en string":      `{"path":"a","limit":"10"}`,
		"hors enum":            `{"path":"a","mode":"c"}`,
		"trop d'éléments":      `{"path":"a","tags":["1","2","3"]}`,
		"élément mal typé":     `{"path":"a","tags":[1]}`,
		"pas un objet":         `["a"]`,
		"JSON invalide":        `{"path":`,
		"données après":        `{"path":"a"} {"path":"b"}`,
	}
	before := ft.calls
	for name, in := range invalid {
		_, err := r.Execute(ctx, "read_file", json.RawMessage(in))
		if !errors.Is(err, ports.ErrInvalidInput) {
			t.Errorf("%s: attendu ErrInvalidInput, obtenu %v", name, err)
		}
	}
	if ft.calls != before {
		t.Error("une entrée invalide ne doit jamais atteindre l'outil")
	}
}

func TestExecuteAdditionalPropertiesOptIn(t *testing.T) {
	r := newReg(t, nil)
	_ = r.Register(&fakeTool{name: "open", perm: ports.PermRead,
		schema: `{"type":"object","additionalProperties":true}`})
	if _, err := r.Execute(context.Background(), "open", json.RawMessage(`{"x":1}`)); err != nil {
		t.Errorf("additionalProperties:true: %v", err)
	}
}

func TestExecuteTimeout(t *testing.T) {
	r := newReg(t, func(c *Config) { c.Timeout = 50 * time.Millisecond })
	block := make(chan struct{})
	defer close(block)
	// Outil qui ignore le contexte : le registre doit quand même rendre la main.
	_ = r.Register(&fakeTool{name: "slow", perm: ports.PermRead, schema: `{"type":"object"}`,
		exec: func(ctx context.Context, in json.RawMessage) (ports.ToolResult, error) {
			<-block
			return ports.ToolResult{}, nil
		}})
	start := time.Now()
	_, err := r.Execute(context.Background(), "slow", nil)
	if !errors.Is(err, ErrTimeout) {
		t.Errorf("attendu ErrTimeout, obtenu %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("le registre n'a pas rendu la main à temps")
	}
}

func TestExecuteCallerCancel(t *testing.T) {
	r := newReg(t, nil)
	_ = r.Register(&fakeTool{name: "ok", perm: ports.PermRead, schema: `{"type":"object"}`})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Execute(ctx, "ok", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("attendu context.Canceled, obtenu %v", err)
	}
}

func TestExecuteCancelDuringRun(t *testing.T) {
	r := newReg(t, func(c *Config) { c.Timeout = 5 * time.Second })
	started := make(chan struct{})
	_ = r.Register(&fakeTool{name: "wait", perm: ports.PermRead, schema: `{"type":"object"}`,
		exec: func(ctx context.Context, in json.RawMessage) (ports.ToolResult, error) {
			close(started)
			<-ctx.Done()
			return ports.ToolResult{}, ctx.Err()
		}})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; cancel() }()
	if _, err := r.Execute(ctx, "wait", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("annulation appelant: attendu context.Canceled, obtenu %v", err)
	}
}

func TestExecuteToolErrorAndPanic(t *testing.T) {
	r := newReg(t, nil)
	boom := errors.New("boom")
	_ = r.Register(&fakeTool{name: "err", perm: ports.PermRead, schema: `{"type":"object"}`,
		exec: func(context.Context, json.RawMessage) (ports.ToolResult, error) {
			return ports.ToolResult{}, boom
		}})
	_ = r.Register(&fakeTool{name: "panic", perm: ports.PermRead, schema: `{"type":"object"}`,
		exec: func(context.Context, json.RawMessage) (ports.ToolResult, error) {
			panic("oups")
		}})
	if _, err := r.Execute(context.Background(), "err", nil); !errors.Is(err, boom) {
		t.Errorf("erreur de l'outil perdue: %v", err)
	}
	_, err := r.Execute(context.Background(), "panic", nil)
	if err == nil || !strings.Contains(err.Error(), "panic") {
		t.Errorf("panic doit devenir une erreur, obtenu %v", err)
	}
}

func TestExecuteOutputCap(t *testing.T) {
	r := newReg(t, func(c *Config) { c.MaxOutputBytes = 10 })
	out := ""
	_ = r.Register(&fakeTool{name: "big", perm: ports.PermRead, schema: `{"type":"object"}`,
		exec: func(context.Context, json.RawMessage) (ports.ToolResult, error) {
			return ports.ToolResult{Output: out}, nil
		}})

	out = "0123456789" // exactement la limite : pas tronqué
	res, err := r.Execute(context.Background(), "big", nil)
	if err != nil || res.Truncated || res.Output != out {
		t.Errorf("limite exacte: %+v %v", res, err)
	}

	out = "0123456789X"
	res, _ = r.Execute(context.Background(), "big", nil)
	if !res.Truncated || res.Output != "0123456789" {
		t.Errorf("limite+1: %+v", res)
	}

	out = "aaaaaaaaé" + "zzz" // 'é' = 2 octets aux positions 8-9 ; coupe à 10 OK
	res, _ = r.Execute(context.Background(), "big", nil)
	if !res.Truncated || res.Output != "aaaaaaaaé" {
		t.Errorf("rune entière attendue: %+v", res)
	}

	out = "aaaaaaaaaé" // 'é' occupe les octets 9-10 : coupe à 10 tomberait au milieu
	res, _ = r.Execute(context.Background(), "big", nil)
	if !res.Truncated || res.Output != "aaaaaaaaa" {
		t.Errorf("ne pas couper une rune en deux: %q", res.Output)
	}
}

func TestSpecsSorted(t *testing.T) {
	r := newReg(t, nil)
	for _, n := range []string{"search_text", "list_files", "read_file"} {
		_ = r.Register(&fakeTool{name: n, perm: ports.PermRead, schema: `{"type":"object"}`})
	}
	specs := r.Specs()
	if len(specs) != 3 || specs[0].Name != "list_files" || specs[1].Name != "read_file" || specs[2].Name != "search_text" {
		t.Errorf("tri inattendu: %+v", specs)
	}
}
