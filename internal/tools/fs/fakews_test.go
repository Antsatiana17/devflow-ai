package fs

import (
	"context"
	"errors"
	"path"
	"sort"
	"strings"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

// fakeWS est un workspace en mémoire, avec un journal d'appels pour vérifier
// qu'un outil n'a PAS lu ou listé un chemin refusé.
type fakeWS struct {
	files     map[string]string // "dir/a.txt" -> contenu
	dirs      map[string]bool   // dossiers vides explicites
	errs      map[string]error  // chemin demandé -> erreur de Resolve
	resolveTo map[string]string // chemin demandé -> chemin canonique simulé (lien)
	calls     []string          // "list:src", "read:src/a.txt"
}

var _ ports.Workspace = (*fakeWS)(nil)

func (f *fakeWS) Root() string { return "/root" }

func (f *fakeWS) Resolve(rel string) (string, error) {
	if rel == "" {
		rel = "."
	}
	if err, ok := f.errs[rel]; ok {
		return "", err
	}
	c := path.Clean(rel)
	if c == ".." || strings.HasPrefix(c, "../") || path.IsAbs(c) {
		return "", ports.ErrOutsideWorkspace
	}
	if r, ok := f.resolveTo[rel]; ok {
		return r, nil
	}
	return path.Join("/root", c), nil
}

func (f *fakeWS) isDir(p string) bool {
	if p == "." || f.dirs[p] {
		return true
	}
	for name := range f.files {
		if strings.HasPrefix(name, p+"/") {
			return true
		}
	}
	return false
}

func (f *fakeWS) ListFiles(ctx context.Context, dir string, maxEntries int) ([]ports.FileInfo, bool, error) {
	f.calls = append(f.calls, "list:"+dir)
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if _, err := f.Resolve(dir); err != nil {
		return nil, false, err
	}
	c := path.Clean(dir)
	if !f.isDir(c) {
		if _, ok := f.files[c]; ok {
			return nil, false, errors.New("not a directory")
		}
		return nil, false, ports.ErrNotFound
	}
	prefix := ""
	if c != "." {
		prefix = c + "/"
	}
	children := map[string]ports.FileInfo{}
	add := func(p string, size int64, isDir bool) {
		if !strings.HasPrefix(p, prefix) {
			return
		}
		rest := p[len(prefix):]
		if rest == "" {
			return
		}
		if i := strings.Index(rest, "/"); i >= 0 {
			name := prefix + rest[:i]
			children[name] = ports.FileInfo{Path: name, IsDir: true}
			return
		}
		children[p] = ports.FileInfo{Path: p, Size: size, IsDir: isDir}
	}
	for p, content := range f.files {
		add(p, int64(len(content)), false)
	}
	for p := range f.dirs {
		add(p, 0, true)
	}
	out := make([]ports.FileInfo, 0, len(children))
	for _, fi := range children {
		out = append(out, fi)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	if len(out) > maxEntries {
		return out[:maxEntries], true, nil
	}
	return out, false, nil
}

func (f *fakeWS) ReadFile(ctx context.Context, rel string, offset, maxBytes int64) ([]byte, bool, error) {
	f.calls = append(f.calls, "read:"+rel)
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if _, err := f.Resolve(rel); err != nil {
		return nil, false, err
	}
	c := path.Clean(rel)
	content, ok := f.files[c]
	if !ok {
		if f.isDir(c) {
			return nil, false, errors.New("not a regular file")
		}
		return nil, false, ports.ErrNotFound
	}
	if offset >= int64(len(content)) {
		return []byte{}, false, nil
	}
	end := min(offset+maxBytes, int64(len(content)))
	return []byte(content[offset:end]), end < int64(len(content)), nil
}

func (f *fakeWS) called(prefix string) bool {
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}
