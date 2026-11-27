package gemini

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
	p.retryDelay = time.Millisecond
	return p
}

func TestGenerateSuccess(t *testing.T) {
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key" {
			t.Errorf("missing api key header")
		}
		if r.URL.Path != "/models/m:generateContent" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `"text":"salut"`) {
			t.Errorf("prompt missing from body: %s", b)
		}
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"bon"},{"text":"jour"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":2},"modelVersion":"mv"}`))
	})
	resp, err := p.Generate(context.Background(), ports.Request{Prompt: "salut", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "bonjour" || resp.Usage.TokensIn != 5 || resp.Usage.TokensOut != 2 || resp.Model != "mv" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestGenerateDefaultModel(t *testing.T) {
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models/"+defaultModel+":generateContent" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	})
	resp, err := p.Generate(context.Background(), ports.Request{Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Model != defaultModel {
		t.Fatalf("expected fallback model, got %q", resp.Model)
	}
}

func TestGenerateAPIError(t *testing.T) {
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":{"code":403,"status":"PERMISSION_DENIED","message":"slow down"}}`))
	})
	_, err := p.Generate(context.Background(), ports.Request{Prompt: "x"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 403 || apiErr.Message != "slow down" {
		t.Fatalf("expected APIError 403, got %v", err)
	}
}

func TestGenerateRetriesOn503(t *testing.T) {
	calls := 0
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"error":{"code":503,"message":"high demand"}}`))
			return
		}
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	})
	resp, err := p.Generate(context.Background(), ports.Request{Prompt: "x"})
	if err != nil || resp.Text != "ok" || calls != 3 {
		t.Fatalf("err=%v calls=%d resp=%+v", err, calls, resp)
	}
}

func TestGenerateNoRetryOn400(t *testing.T) {
	calls := 0
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"code":400,"message":"bad"}}`))
	})
	if _, err := p.Generate(context.Background(), ports.Request{Prompt: "x"}); err == nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestGenerateBlockedPrompt(t *testing.T) {
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"promptFeedback":{"blockReason":"SAFETY"}}`))
	})
	_, err := p.Generate(context.Background(), ports.Request{Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "SAFETY") {
		t.Fatalf("expected blocked error, got %v", err)
	}
}

func TestGenerateNoCandidatesNoPanic(t *testing.T) {
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) })
	if _, err := p.Generate(context.Background(), ports.Request{Prompt: "x"}); err == nil {
		t.Fatal("expected error")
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

func TestGenerateNoRetryOnDailyQuota(t *testing.T) {
	calls := 0
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":{"code":429,"message":"quota","details":[{"@type":"type.googleapis.com/google.rpc.QuotaFailure","violations":[{"quotaId":"GenerateRequestsPerDayPerProjectPerModel-FreeTier"}]},{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"2170s"}]}}`))
	})
	_, err := p.Generate(context.Background(), ports.Request{Prompt: "x"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.DailyQuota || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestGenerateRetriesOnShortRateLimit(t *testing.T) {
	calls := 0
	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":{"code":429,"message":"rate","details":[{"retryDelay":"0.01s"}]}}`))
			return
		}
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	})
	if resp, err := p.Generate(context.Background(), ports.Request{Prompt: "x"}); err != nil || resp.Text != "ok" || calls != 2 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
