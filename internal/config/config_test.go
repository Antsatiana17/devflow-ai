package config

import (
	"testing"
	"time"
)

func TestFromEnvDefaults(t *testing.T) {
	for _, k := range []string{"LLM_PROVIDER", "LLM_MODEL", "LLM_TEMPERATURE", "LLM_TIMEOUT_SECONDS", "LLM_MAX_TOKENS"} {
		t.Setenv(k, "")
	}
	c := FromEnv()
	if c.Provider != "mock" || c.Model != "claude-haiku-5-5" || c.Temperature != 0 || c.Timeout != 30*time.Second || c.MaxTokens != 1024 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestFromEnvGeminiDefaultModel(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "gemini")
	t.Setenv("LLM_MODEL", "")
	if m := FromEnv().Model; m != "gemini-2.5-flash" {
		t.Fatalf("got %q", m)
	}
}

func TestTemperature(t *testing.T) {
	t.Setenv("LLM_TEMPERATURE", "0.7")
	if got := FromEnv().Temperature; got != 0.7 {
		t.Fatalf("got %v", got)
	}
	t.Setenv("LLM_TEMPERATURE", "abc")
	if got := FromEnv().Temperature; got != 0 {
		t.Fatalf("invalid value should fall back to 0, got %v", got)
	}
}
