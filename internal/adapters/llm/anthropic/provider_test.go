package anthropic

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

func newTestProvider(t *testing.T, h http.HandlerFunc) *Provider {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	p := New("test-key", 64, 2*time.Second)
	p.baseURL = srv.URL
	return p
}

func TestGenerateSuccess(t *testing.T) {
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "test-key" || r.Header.Get("anthropic-version") == "" {
			t.Errorf("missing auth headers")
		}
		w.Write([]byte(`{"model":"m","content":[{"type":"text","text":"bonjour"}],"usage":{"input_tokens":5,"output_tokens":2}}`))
	})
	resp, err := p.Generate(context.Background(), ports.Request{Prompt: "salut", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "bonjour" || resp.Usage.TokensIn != 5 || resp.Usage.TokensOut != 2 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestGenerateAPIError(t *testing.T) {
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":{"type":"rate_limit_error","message":"slow down"}}`))
	})
	_, err := p.Generate(context.Background(), ports.Request{Prompt: "x"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 429 || apiErr.Type != "rate_limit_error" {
		t.Fatalf("expected APIError 429, got %v", err)
	}
}

func TestGenerateInvalidJSON(t *testing.T) {
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("not json")) })
	if _, err := p.Generate(context.Background(), ports.Request{Prompt: "x"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestGenerateTimeout(t *testing.T) {
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) })
	p.client.Timeout = 50 * time.Millisecond
	if _, err := p.Generate(context.Background(), ports.Request{Prompt: "x"}); err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestGenerateMissingKey(t *testing.T) {
	_, err := New("", 64, time.Second).Generate(context.Background(), ports.Request{Prompt: "x"})
	if !errors.Is(err, ErrMissingAPIKey) {
		t.Fatalf("expected ErrMissingAPIKey, got %v", err)
	}
}
