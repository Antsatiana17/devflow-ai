package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Antsatiana17/devflow-ai/internal/adapters/llm/mock"
	"github.com/Antsatiana17/devflow-ai/internal/observability"
	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

func TestTracedProviderWritesJSONL(t *testing.T) {
	var buf bytes.Buffer
	tr := observability.NewTracer(&buf, "run_test", "wf_test")
	p := NewTraced(mock.New([]mock.Fixture{
		{Prompt: "ok", Response: "r", Model: "mock-1", TokensIn: 4, TokensOut: 9},
		{Prompt: "boom", Error: "HTTP 500"},
	}), tr)

	if _, err := p.Generate(context.Background(), ports.Request{Prompt: "ok"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Generate(context.Background(), ports.Request{Prompt: "boom"}); err == nil {
		t.Fatal("expected error")
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(lines))
	}
	var ok, bad observability.TraceEntry
	if err := json.Unmarshal([]byte(lines[0]), &ok); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &bad); err != nil {
		t.Fatal(err)
	}
	if ok.RunID != "run_test" || ok.WorkflowID != "wf_test" || ok.TokensIn != 4 || ok.TokensOut != 9 || ok.Status != "ok" {
		t.Fatalf("unexpected ok entry: %+v", ok)
	}
	if bad.Status != "error" || bad.Error == "" {
		t.Fatalf("unexpected error entry: %+v", bad)
	}
	if !strings.Contains(lines[0], `"latency_ms"`) {
		t.Fatal("latency_ms missing")
	}
}
