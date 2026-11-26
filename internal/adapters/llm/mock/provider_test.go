package mock

import (
	"context"
	"errors"
	"testing"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

func newTestProvider() *MockLLMProvider {
	return New([]Fixture{
		{Prompt: "ok", Response: "réponse", Model: "mock-1", TokensIn: 3, TokensOut: 7},
		{Prompt: "boom", Error: "HTTP 500"},
	})
}

func TestGenerateReplaysFixture(t *testing.T) {
	resp, err := newTestProvider().Generate(context.Background(), ports.Request{Prompt: "ok"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Text != "réponse" || resp.Usage.TokensIn != 3 || resp.Usage.TokensOut != 7 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestGenerateIsDeterministic(t *testing.T) {
	p := newTestProvider()
	a, _ := p.Generate(context.Background(), ports.Request{Prompt: "ok"})
	b, _ := p.Generate(context.Background(), ports.Request{Prompt: "ok"})
	if a != b {
		t.Fatalf("responses differ: %+v vs %+v", a, b)
	}
}

func TestGenerateSimulatedAPIError(t *testing.T) {
	_, err := newTestProvider().Generate(context.Background(), ports.Request{Prompt: "boom"})
	if !errors.Is(err, ErrSimulatedAPI) {
		t.Fatalf("expected ErrSimulatedAPI, got %v", err)
	}
}

func TestGenerateUnknownPrompt(t *testing.T) {
	_, err := newTestProvider().Generate(context.Background(), ports.Request{Prompt: "?"})
	if !errors.Is(err, ErrNoFixture) {
		t.Fatalf("expected ErrNoFixture, got %v", err)
	}
}

func TestGenerateCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp, err := newTestProvider().Generate(ctx, ports.Request{Prompt: "ok"})
	if !errors.Is(err, context.Canceled) || resp.Text != "" {
		t.Fatalf("expected context.Canceled and empty response, got %v / %+v", err, resp)
	}
}

func TestNewFromFile(t *testing.T) {
	p, err := NewFromFile("../../../../fixtures/default.json")
	if err != nil {
		t.Fatalf("load fixtures: %v", err)
	}
	if _, err := p.Generate(context.Background(), ports.Request{Prompt: "Explique le developpement agentique"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
