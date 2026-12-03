package fs

import (
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Antsatiana17/devflow-ai/internal/adapters/workspace/local"
	"github.com/Antsatiana17/devflow-ai/internal/ports"
	"github.com/Antsatiana17/devflow-ai/internal/tools"
)

// newIntegration assemble le vrai registre (réglé comme à l'étape 5) et le
// vrai workspace local sur un dossier temporaire.
func newIntegration(t *testing.T) (*tools.Registry, string) {
	t.Helper()
	root := t.TempDir()
	ws, err := local.New(root)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := tools.NewRegistry(tools.Config{
		MaxPermission:  ports.PermRead,
		Timeout:        10 * time.Second,
		MaxOutputBytes: 48 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []ports.Tool{NewListFiles(ws), NewReadFile(ws), NewSearchText(ws)} {
		if err := reg.Register(tool); err != nil {
			t.Fatalf("Register(%s): %v", tool.Name(), err)
		}
	}
	return reg, root
}

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink non supporté (privilèges Windows ?): %v", err)
	}
}

func exec(reg *tools.Registry, name, in string) (ports.ToolResult, error) {
	return reg.Execute(context.Background(), name, json.RawMessage(in))
}

func TestIntegrationHappyPath(t *testing.T) {
	reg, root := newIntegration(t)
	write(t, root, "src/main.go", "package main\nfunc main() {}\n")
	write(t, root, "README.md", "hello")

	res, err := exec(reg, "list_files", `{}`)
	if err != nil || !strings.Contains(res.Output, "dir   src/") {
		t.Fatalf("list_files: %v / %s", err, res.Output)
	}
	res, err = exec(reg, "read_file", `{"path":"src/main.go"}`)
	if err != nil || !strings.Contains(res.Output, "func main()") {
		t.Fatalf("read_file: %v / %s", err, res.Output)
	}
	res, err = exec(reg, "search_text", `{"query":"func main"}`)
	if err != nil || !strings.Contains(res.Output, "src/main.go:2: func main() {}") {
		t.Fatalf("search_text: %v / %s", err, res.Output)
	}
}

func TestIntegrationRegistryRejections(t *testing.T) {
	reg, root := newIntegration(t)

	cases := []struct {
		tool, in string
		want     error
	}{
		{"read_file", `{"path":"a","extra":1}`, ports.ErrInvalidInput},
		{"read_file", `{"path":"a","max_bytes":1099511627776}`, ports.ErrInvalidInput},
		{"read_file", `{}`, ports.ErrInvalidInput},
		{"search_text", `{"query":"x","max_results":1000}`, ports.ErrInvalidInput},
		{"inconnu", `{}`, ports.ErrUnknownTool},
		{"read_file", `{"path":"../x"}`, ports.ErrOutsideWorkspace},
		{"list_files", `{"path":"a/../../x"}`, ports.ErrOutsideWorkspace},
		{"search_text", `{"query":"x","path":".."}`, ports.ErrOutsideWorkspace},
	}
	for _, c := range cases {
		_, err := exec(reg, c.tool, c.in)
		if !errors.Is(err, c.want) {
			t.Errorf("%s %s : attendu %v, obtenu %v", c.tool, c.in, c.want, err)
		}
		if err != nil && (strings.Contains(err.Error(), root) || strings.Contains(err.Error(), filepath.ToSlash(root))) {
			t.Errorf("%s : l'erreur contient un chemin absolu: %v", c.tool, err)
		}
	}
}

// Le plafond de read_file est plus bas que celui du registre : c'est l'outil
// qui tronque (avec le conseil d'offset), pas le registre à l'aveugle.
func TestIntegrationToolCapIsBelowRegistryCap(t *testing.T) {
	reg, root := newIntegration(t)
	write(t, root, "big.txt", strings.Repeat("a", 100*1024))

	res, err := exec(reg, "read_file", `{"path":"big.txt","max_bytes":32768}`)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Truncated || !strings.HasSuffix(res.Output, "[tronqué : reprendre avec offset=32768]") {
		t.Errorf("le pied de l'outil est absent (coupe du registre ?): ...%q", res.Output[max(0, len(res.Output)-80):])
	}
	if len(res.Output) > 48*1024 {
		t.Errorf("sortie > plafond du registre: %d", len(res.Output))
	}
}

func TestIntegrationSensitiveFiles(t *testing.T) {
	reg, root := newIntegration(t)
	write(t, root, ".env", "API_KEY=SECRET123")
	write(t, root, ".env.example", "API_KEY=")
	write(t, root, ".git/config", "url = https://token@example.com")
	write(t, root, "src/a.txt", "SECRET123 is in the clear here? no: SECRET123")

	if _, err := exec(reg, "read_file", `{"path":".env"}`); !errors.Is(err, ports.ErrDenied) {
		t.Errorf(".env : attendu ErrDenied, obtenu %v", err)
	}
	if _, err := exec(reg, "read_file", `{"path":".git/config"}`); !errors.Is(err, ports.ErrDenied) {
		t.Errorf(".git/config : attendu ErrDenied, obtenu %v", err)
	}
	if _, err := exec(reg, "read_file", `{"path":".env.example"}`); err != nil {
		t.Errorf(".env.example doit rester lisible: %v", err)
	}
	res, err := exec(reg, "search_text", `{"query":"SECRET123"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, ".env:") || strings.Contains(res.Output, ".git/") {
		t.Errorf("search_text a lu un fichier protégé: %s", res.Output)
	}
	if !strings.Contains(res.Output, "src/a.txt:1") {
		t.Errorf("search_text doit trouver le fichier normal: %s", res.Output)
	}
}

// Ces tests sont les plus importants de l'étape ; ils sont ignorés sous
// Windows sans privilège. À exécuter au moins une fois sous Linux/WSL/CI.
func TestIntegrationSymlinks(t *testing.T) {
	reg, root := newIntegration(t)
	outside := t.TempDir()
	write(t, outside, "secret.txt", "TOPSECRET")
	write(t, root, ".env", "TOPSECRET")
	write(t, root, "ok.txt", "TOPSECRET aussi")

	mustSymlink(t, filepath.Join(outside, "secret.txt"), filepath.Join(root, "leak.txt"))
	mustSymlink(t, outside, filepath.Join(root, "outdir"))
	mustSymlink(t, filepath.Join(root, ".env"), filepath.Join(root, "alias.txt"))

	if _, err := exec(reg, "read_file", `{"path":"leak.txt"}`); !errors.Is(err, ports.ErrOutsideWorkspace) {
		t.Errorf("lien sortant (fichier) : attendu ErrOutsideWorkspace, obtenu %v", err)
	}
	if _, err := exec(reg, "read_file", `{"path":"outdir/secret.txt"}`); !errors.Is(err, ports.ErrOutsideWorkspace) {
		t.Errorf("lien sortant (dossier) : attendu ErrOutsideWorkspace, obtenu %v", err)
	}
	if _, err := exec(reg, "read_file", `{"path":"alias.txt"}`); !errors.Is(err, ports.ErrDenied) {
		t.Errorf("lien vers .env : attendu ErrDenied, obtenu %v", err)
	}

	res, err := exec(reg, "search_text", `{"query":"TOPSECRET"}`)
	if err != nil {
		t.Fatalf("search_text ne doit pas échouer à cause d'un lien: %v", err)
	}
	if strings.Contains(res.Output, "leak.txt") || strings.Contains(res.Output, "alias.txt") || strings.Contains(res.Output, "outdir") {
		t.Errorf("search_text a suivi un lien: %s", res.Output)
	}
	if !strings.Contains(res.Output, "ok.txt:1") {
		t.Errorf("search_text doit trouver ok.txt: %s", res.Output)
	}
}

// Les outils ne doivent jamais accéder au disque eux-mêmes.
func TestNoDiskImports(t *testing.T) {
	matches, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, m := range matches {
		if strings.HasSuffix(m, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, m, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			switch strings.Trim(imp.Path.Value, `"`) {
			case "os", "path/filepath", "io/ioutil", "io/fs":
				t.Errorf("%s importe %s : interdit, passer par ports.Workspace", m, imp.Path.Value)
			}
		}
	}
}
