package observability

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func lines(t *testing.T, b *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("invalid JSON line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

func TestLoggerWithAddsFields(t *testing.T) {
	var buf bytes.Buffer
	l := newLoggerTo(&buf)
	l.With("run_id", "x").Info("hi", "k", "v")
	got := lines(t, &buf)[0]
	if got["msg"] != "hi" || got["run_id"] != "x" || got["k"] != "v" {
		t.Fatalf("unexpected line: %v", got)
	}
}

func TestLoggerWithDoesNotMutateParent(t *testing.T) {
	var buf bytes.Buffer
	l := newLoggerTo(&buf)
	_ = l.With("run_id", "x")
	l.Info("parent")
	if _, ok := lines(t, &buf)[0]["run_id"]; ok {
		t.Fatal("parent logger must not carry child fields")
	}
}
