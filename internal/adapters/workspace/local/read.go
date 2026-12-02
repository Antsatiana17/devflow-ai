package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
)

// ReadFile lit au plus maxBytes octets à partir de offset.
// truncated vaut true si le fichier contient encore des données après.
func (w *Workspace) ReadFile(ctx context.Context, rel string, offset, maxBytes int64) ([]byte, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if offset < 0 || maxBytes <= 0 {
		return nil, false, errors.New("workspace: offset/maxBytes invalides")
	}
	p, err := w.Resolve(rel)
	if err != nil {
		return nil, false, err
	}
	info, err := os.Stat(p)
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("workspace: %q n'est pas un fichier régulier", rel)
	}
	if offset >= info.Size() {
		return []byte{}, false, nil
	}

	f, err := os.Open(p)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	// Allocation plafonnée par ce qui reste dans le fichier (+1 octet sentinelle).
	want := min(maxBytes, info.Size()-offset)
	buf := make([]byte, want+1)
	n, err := f.ReadAt(buf, offset)
	if err != nil && err != io.EOF {
		return nil, false, err
	}
	if int64(n) > maxBytes {
		return buf[:maxBytes], true, nil
	}
	return buf[:n], false, nil
}
