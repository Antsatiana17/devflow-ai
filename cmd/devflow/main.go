package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Antsatiana17/devflow-ai/internal/adapters/llm"
	"github.com/Antsatiana17/devflow-ai/internal/adapters/llm/anthropic"
	"github.com/Antsatiana17/devflow-ai/internal/adapters/llm/gemini"
	"github.com/Antsatiana17/devflow-ai/internal/adapters/llm/mock"
	"github.com/Antsatiana17/devflow-ai/internal/config"
	"github.com/Antsatiana17/devflow-ai/internal/observability"
	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

func newProvider(cfg config.Config) (ports.LLMProvider, error) {
	switch cfg.Provider {
	case "mock":
		return mock.NewFromFile(filepath.Join("fixtures", "default.json"))
	case "anthropic":
		return anthropic.New(cfg.AnthropicAPIKey, cfg.MaxTokens, cfg.Timeout), nil
	case "gemini":
		return gemini.New(cfg.GeminiAPIKey, cfg.MaxTokens, cfg.Timeout), nil
	default:
		return nil, fmt.Errorf("unknown LLM_PROVIDER %q", cfg.Provider)
	}
}

func main() {
	runID := observability.NewRunID()
	logger := observability.NewLogger().With("run_id", runID)
	logger.Info("Starting Devflow AI", "component", "application")

	if err := config.LoadDotEnv(".env"); err != nil {
		logger.Error("cannot load .env", "error", err)
		os.Exit(1)
	}
	cfg := config.FromEnv()

	if err := os.MkdirAll("traces", 0o755); err != nil {
		logger.Error("cannot create traces dir", "error", err)
		os.Exit(1)
	}
	traceFile, err := os.Create(filepath.Join("traces", runID+".jsonl"))
	if err != nil {
		logger.Error("cannot create trace file", "error", err)
		os.Exit(1)
	}
	defer traceFile.Close()
	tracer := observability.NewTracer(traceFile, runID, "")

	base, err := newProvider(cfg)
	if err != nil {
		logger.Error("cannot create provider", "error", err)
		os.Exit(1)
	}
	provider := llm.NewTraced(base, tracer)

	prompt := "Explique le developpement agentique"
	if len(os.Args) > 1 {
		prompt = os.Args[1]
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout*4) // budget global : timeout HTTP par tentative x (1 + 3 retries)
	defer cancel()
	resp, err := provider.Generate(ctx, ports.Request{Prompt: prompt, Model: cfg.Model, Temperature: cfg.Temperature})
	if err != nil {
		logger.Error("LLM generation failed", "component", "llm", "provider", provider.Name(), "error", err)
		cancel()
		os.Exit(1)
	}
	logger.Info("DevFlow AI response",
		"response", resp.Text,
		"tokens_in", resp.Usage.TokensIn,
		"tokens_out", resp.Usage.TokensOut,
		"latency_ms", resp.Latency.Milliseconds(),
	)
}
