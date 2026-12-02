package local

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

// ListFiles liste un dossier (trié par nom), borné à maxEntries.
// Les symlinks sont listés sans être suivis (Size 0, IsDir false).
func (w *Workspace) ListFiles(ctx context.Context, dir string, maxEntries int) ([]ports.FileInfo, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if maxEntries <= 0 {
		return nil, false, errors.New("workspace: maxEntries doit être > 0")
	}
	p, err := w.Resolve(dir)
	if err != nil {
		return nil, false, err
	}
	info, err := os.Stat(p)
	if err != nil {
		return nil, false, err
	}
	if !info.IsDir() {
		return nil, false, fmt.Errorf("workspace: %q n'est pas un dossier", dir)
	}

	entries, err := os.ReadDir(p)
	if err != nil {
		return nil, false, err
	}

	out := make([]ports.FileInfo, 0, min(len(entries), maxEntries))
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if len(out) == maxEntries {
			return out, true, nil
		}
		relPath, err := filepath.Rel(w.root, filepath.Join(p, e.Name()))
		if err != nil {
			continue
		}
		fi := ports.FileInfo{Path: filepath.ToSlash(relPath), IsDir: e.IsDir()}
		if e.Type()&fs.ModeSymlink == 0 && !e.IsDir() {
			if inf, err := e.Info(); err == nil {
				fi.Size = inf.Size()
			}
		}
		out = append(out, fi)
	}
	return out, false, nil
}
