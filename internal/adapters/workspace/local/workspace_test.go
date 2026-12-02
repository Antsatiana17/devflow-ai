package local

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

func newWS(t *testing.T) (*Workspace, string) {
	t.Helper()
	root := t.TempDir()
	ws, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	return ws, ws.Root()
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink non supporté (privilèges ?): %v", err)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNew(t *testing.T) {
	if _, err := New(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("racine inexistante: erreur attendue")
	}
	f := filepath.Join(t.TempDir(), "f.txt")
	write(t, f, "x")
	if _, err := New(f); err == nil {
		t.Error("racine fichier: erreur attendue")
	}
}

func TestResolve(t *testing.T) {
	ws, root := newWS(t)
	write(t, filepath.Join(root, "a", "b.txt"), "hello")

	got, err := ws.Resolve("a/b.txt")
	if err != nil || got != filepath.Join(root, "a", "b.txt") {
		t.Fatalf("a/b.txt: %q, %v", got, err)
	}
	for _, rel := range []string{".", ""} {
		if got, err := ws.Resolve(rel); err != nil || got != root {
			t.Errorf("%q: %q, %v", rel, got, err)
		}
	}

	outside := []string{"../x", "a/../../x", "/etc/passwd", `\x`, "../inexistant"}
	if runtime.GOOS == "windows" {
		outside = append(outside, `C:\Windows`, "C:foo", `\\srv\share`)
	}
	for _, rel := range outside {
		if _, err := ws.Resolve(rel); !errors.Is(err, ports.ErrOutsideWorkspace) {
			t.Errorf("%q: attendu ErrOutsideWorkspace, obtenu %v", rel, err)
		}
	}

	if _, err := ws.Resolve("a\x00b"); err == nil {
		t.Error("octet nul: erreur attendue")
	}
	if _, err := ws.Resolve("absent.txt"); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("absent.txt: attendu ErrNotFound, obtenu %v", err)
	}
}

func TestResolveSymlinks(t *testing.T) {
	ws, root := newWS(t)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret.txt"), "secret")
	write(t, filepath.Join(root, "in.txt"), "in")

	mustSymlink(t, filepath.Join(root, "in.txt"), filepath.Join(root, "ok"))
	mustSymlink(t, filepath.Join(outside, "secret.txt"), filepath.Join(root, "leak"))
	mustSymlink(t, outside, filepath.Join(root, "dirlink"))
	mustSymlink(t, filepath.Join(root, "leak"), filepath.Join(root, "hop2"))

	if _, err := ws.Resolve("ok"); err != nil {
		t.Errorf("symlink interne: %v", err)
	}
	for _, rel := range []string{"leak", "dirlink", "dirlink/secret.txt", "hop2"} {
		if _, err := ws.Resolve(rel); !errors.Is(err, ports.ErrOutsideWorkspace) {
			t.Errorf("%q: attendu ErrOutsideWorkspace, obtenu %v", rel, err)
		}
	}
}

func TestResolveSiblingPrefix(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	evil := filepath.Join(base, "repo-evil")
	write(t, filepath.Join(root, "f"), "x")
	write(t, filepath.Join(evil, "secret"), "s")
	ws, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	mustSymlink(t, filepath.Join(evil, "secret"), filepath.Join(root, "l"))
	if _, err := ws.Resolve("l"); !errors.Is(err, ports.ErrOutsideWorkspace) {
		t.Errorf("repo-evil: attendu ErrOutsideWorkspace, obtenu %v", err)
	}
}

func TestReadFile(t *testing.T) {
	ws, root := newWS(t)
	ctx := context.Background()
	write(t, filepath.Join(root, "f.txt"), "0123456789")

	cases := []struct {
		name      string
		off, max  int64
		want      string
		wantTrunc bool
	}{
		{"exact", 0, 10, "0123456789", false},
		{"limite-1", 0, 9, "012345678", true},
		{"enorme", 0, 1 << 40, "0123456789", false},
		{"offset", 4, 3, "456", true},
		{"offset-fin-exacte", 7, 3, "789", false},
		{"offset==taille", 10, 5, "", false},
		{"offset>taille", 99, 5, "", false},
	}
	for _, c := range cases {
		got, tr, err := ws.ReadFile(ctx, "f.txt", c.off, c.max)
		if err != nil || string(got) != c.want || tr != c.wantTrunc {
			t.Errorf("%s: %q trunc=%v err=%v", c.name, got, tr, err)
		}
	}

	if _, _, err := ws.ReadFile(ctx, "f.txt", -1, 5); err == nil {
		t.Error("offset négatif: erreur attendue")
	}
	if _, _, err := ws.ReadFile(ctx, "f.txt", 0, 0); err == nil {
		t.Error("maxBytes 0: erreur attendue")
	}
	if _, _, err := ws.ReadFile(ctx, ".", 0, 5); err == nil {
		t.Error("lecture d'un dossier: erreur attendue")
	}
	if _, _, err := ws.ReadFile(ctx, "../x", 0, 5); !errors.Is(err, ports.ErrOutsideWorkspace) {
		t.Errorf("hors racine: %v", err)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := ws.ReadFile(cctx, "f.txt", 0, 5); !errors.Is(err, context.Canceled) {
		t.Errorf("ctx annulé: %v", err)
	}
}

func TestReadFileSymlinkOutside(t *testing.T) {
	ws, root := newWS(t)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret.txt"), "secret")
	mustSymlink(t, filepath.Join(outside, "secret.txt"), filepath.Join(root, "leak"))
	if _, _, err := ws.ReadFile(context.Background(), "leak", 0, 100); !errors.Is(err, ports.ErrOutsideWorkspace) {
		t.Errorf("attendu ErrOutsideWorkspace, obtenu %v", err)
	}
}

func TestListFiles(t *testing.T) {
	ws, root := newWS(t)
	ctx := context.Background()
	for _, n := range []string{"e", "d", "c", "b", "a"} {
		write(t, filepath.Join(root, n), "xx")
	}
	write(t, filepath.Join(root, "sub", "inner.txt"), "yyy")

	got, tr, err := ws.ListFiles(ctx, ".", 6)
	if err != nil || tr || len(got) != 6 {
		t.Fatalf("max=6: len=%d trunc=%v err=%v", len(got), tr, err)
	}
	if got[0].Path != "a" || got[0].Size != 2 || got[5].Path != "sub" || !got[5].IsDir {
		t.Errorf("tri/contenu inattendu: %+v", got)
	}

	got, tr, err = ws.ListFiles(ctx, ".", 4)
	if err != nil || !tr || len(got) != 4 {
		t.Errorf("max=4: len=%d trunc=%v err=%v", len(got), tr, err)
	}

	sub, _, err := ws.ListFiles(ctx, "sub", 10)
	if err != nil || len(sub) != 1 || sub[0].Path != "sub/inner.txt" || strings.Contains(sub[0].Path, `\`) {
		t.Errorf("sous-dossier: %+v err=%v", sub, err)
	}

	if _, _, err := ws.ListFiles(ctx, ".", 0); err == nil {
		t.Error("max=0: erreur attendue")
	}
	if _, _, err := ws.ListFiles(ctx, "a", 5); err == nil {
		t.Error("lister un fichier: erreur attendue")
	}
	if _, _, err := ws.ListFiles(ctx, "../x", 5); !errors.Is(err, ports.ErrOutsideWorkspace) {
		t.Errorf("hors racine: %v", err)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := ws.ListFiles(cctx, ".", 5); !errors.Is(err, context.Canceled) {
		t.Errorf("ctx annulé: %v", err)
	}
}

func TestListFilesSymlinkNotFollowed(t *testing.T) {
	ws, root := newWS(t)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret.txt"), "secret")
	mustSymlink(t, outside, filepath.Join(root, "dirlink"))

	got, _, err := ws.ListFiles(context.Background(), ".", 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].Path != "dirlink" || got[0].Size != 0 || got[0].IsDir {
		t.Errorf("symlink doit être listé sans être suivi: %+v", got[0])
	}
	if _, _, err := ws.ListFiles(context.Background(), "dirlink", 10); !errors.Is(err, ports.ErrOutsideWorkspace) {
		t.Errorf("lister via le lien: %v", err)
	}
}
