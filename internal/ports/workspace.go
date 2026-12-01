package ports

import (
	"context"
	"errors"
)

var (
	ErrOutsideWorkspace = errors.New("workspace: path outside root")
	ErrNotFound         = errors.New("workspace: not found")
)

// FileInfo décrit une entrée du workspace.
type FileInfo struct {
	Path  string // relatif à la racine, séparateur '/'
	Size  int64
	IsDir bool
}

// Workspace est la seule porte d'accès au système de fichiers du dépôt cible,
// cantonnée à une racine. Lecture seule jusqu'au MVP 3a. Les outils n'importent jamais os.
type Workspace interface {
	Root() string
	// Resolve renvoie le chemin canonique (EvalSymlinks) ou ErrOutsideWorkspace.
	Resolve(rel string) (string, error)
	ListFiles(ctx context.Context, dir string, maxEntries int) (entries []FileInfo, truncated bool, err error)
	ReadFile(ctx context.Context, rel string, offset, maxBytes int64) (data []byte, truncated bool, err error)
}
