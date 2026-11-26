package ports

import (
	"context"
	"time"
)

// Request décrit un appel au LLM.
type Request struct {
	Prompt      string
	Model       string
	Temperature float64
}

// Usage expose la consommation en tokens d'un appel.
type Usage struct {
	TokensIn  int
	TokensOut int
}

// Response est le résultat d'un appel au LLM.
type Response struct {
	Text    string
	Model   string
	Usage   Usage
	Latency time.Duration
}

// LLMProvider est le port d'accès à un fournisseur LLM.
type LLMProvider interface {
	// Name identifie le fournisseur (ex. "mock", "openai").
	Name() string
	Generate(ctx context.Context, req Request) (Response, error)
}
