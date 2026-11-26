package llm

import (
	"context"
	"time"

	"github.com/Antsatiana17/devflow-ai/internal/observability"
	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

// TracedProvider décore un LLMProvider et trace chaque appel (succès ou erreur).
type TracedProvider struct {
	inner  ports.LLMProvider
	tracer *observability.Tracer
}

var _ ports.LLMProvider = (*TracedProvider)(nil)

func NewTraced(inner ports.LLMProvider, tracer *observability.Tracer) *TracedProvider {
	return &TracedProvider{inner: inner, tracer: tracer}
}

func (p *TracedProvider) Name() string { return p.inner.Name() }

func (p *TracedProvider) Generate(ctx context.Context, req ports.Request) (ports.Response, error) {
	start := time.Now()
	resp, err := p.inner.Generate(ctx, req)
	resp.Latency = time.Since(start)

	entry := observability.TraceEntry{
		Event:     "llm_call",
		Provider:  p.inner.Name(),
		Model:     resp.Model,
		TokensIn:  resp.Usage.TokensIn,
		TokensOut: resp.Usage.TokensOut,
		LatencyMS: resp.Latency.Milliseconds(),
		Status:    "ok",
	}
	if entry.Model == "" {
		entry.Model = req.Model
	}
	if err != nil {
		entry.Status = "error"
		entry.Error = err.Error()
	}
	_ = p.tracer.Record(entry)
	return resp, err
}
