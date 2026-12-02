// Package local implémente ports.Workspace sur le disque local, en lecture seule.
package local

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

var _ ports.Workspace = (*Workspace)(nil)

// Workspace cantonne l'accès aux fichiers à une racine canonique.
type Workspace struct {
	root string // canonique : Abs + EvalSymlinks
}

// New crée un workspace ancré sur root, qui doit être un dossier existant.
func New(root string) (*Workspace, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("workspace: abs: %w", err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("workspace: eval root: %w", err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, fmt.Errorf("workspace: stat root: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("workspace: %q n'est pas un dossier", root)
	}
	return &Workspace{root: real}, nil
}

func (w *Workspace) Root() string { return w.root }

// Resolve convertit un chemin relatif en chemin canonique sous la racine.
// Un chemin vide désigne la racine. Le contrôle d'appartenance se fait
// après EvalSymlinks ; les ".." sont rejetés avant tout accès disque pour
// ne pas offrir d'oracle d'existence hors racine.
func (w *Workspace) Resolve(rel string) (string, error) {
	if strings.ContainsRune(rel, 0) {
		return "", fmt.Errorf("workspace: octet nul dans le chemin: %w", ports.ErrOutsideWorkspace)
	}
	if rel == "" {
		rel = "."
	}
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" ||
		strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", ports.ErrOutsideWorkspace
	}

	cleaned := filepath.Clean(filepath.FromSlash(rel))
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", ports.ErrOutsideWorkspace
	}

	full := filepath.Join(w.root, cleaned)
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("%w: %s", ports.ErrNotFound, rel)
		}
		return "", err
	}
	if !within(w.root, real) {
		return "", ports.ErrOutsideWorkspace
	}
	return real, nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
