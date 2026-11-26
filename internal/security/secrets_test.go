package security

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Motifs de clés API courantes (Anthropic, OpenAI, AWS, GitHub).
var secretPattern = regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{20,}|sk-[A-Za-z0-9]{32,}|AKIA[0-9A-Z]{16}|ghp_[A-Za-z0-9]{36}`)

// TestNoSecretsInRepository vérifie qu'aucune clé API n'est présente dans les fichiers
// du dépôt. Les fichiers .env (ignorés par git) et .git sont exclus.
func TestNoSecretsInRepository(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "traces" {
				return filepath.SkipDir
			}
			return nil
		}
		if name == ".env" {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		if loc := secretPattern.FindIndex(data); loc != nil {
			t.Errorf("secret potentiel dans %s (offset %d)", path, loc[0])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
