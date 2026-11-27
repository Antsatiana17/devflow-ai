package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config regroupe la configuration lue depuis l'environnement.
type Config struct {
	Provider        string
	Model           string
	Timeout         time.Duration
	MaxTokens       int
	AnthropicAPIKey string
	GeminiAPIKey    string
	Temperature     float64
}

// LoadDotEnv charge un fichier .env (KEY=VALUE) sans écraser les variables déjà définies.
// Un fichier absent n'est pas une erreur.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
	return sc.Err()
}

// FromEnv construit la configuration avec des valeurs par défaut sûres.
func FromEnv() Config {
	provider := getenv("LLM_PROVIDER", "mock")
	defaultModel := "claude-haiku-5-5"
	if provider == "gemini" {
		defaultModel = "gemini-2.5-flash"
	}
	return Config{
		Provider:        provider,
		Model:           getenv("LLM_MODEL", defaultModel),
		GeminiAPIKey:    os.Getenv("GEMINI_API_KEY"),
		Timeout:         time.Duration(getint("LLM_TIMEOUT_SECONDS", 30)) * time.Second,
		MaxTokens:       getint("LLM_MAX_TOKENS", 1024),
		AnthropicAPIKey: os.Getenv("ANTHROPIC_API_KEY"),
		Temperature:     getEnvFloat(os.Getenv("LLM_TEMPERATURE"), 0),
	}
}

func getEnvFloat(valStr string, defaultVal float64) float64 {
	if valStr == "" {
		return defaultVal
	}

	val, err := strconv.ParseFloat(valStr, 64)
	if err != nil {
		return defaultVal
	}

	return val
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func getint(k string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil && n > 0 {
		return n
	}
	return def
}
