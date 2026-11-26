package observability

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"sync"
	"time"
)

// TraceEntry est une ligne du journal technique JSONL.
type TraceEntry struct {
	Timestamp  time.Time `json:"timestamp"`
	RunID      string    `json:"run_id"`
	WorkflowID string    `json:"workflow_id,omitempty"`
	Event      string    `json:"event"`
	Provider   string    `json:"provider,omitempty"`
	Model      string    `json:"model,omitempty"`
	TokensIn   int       `json:"tokens_in"`
	TokensOut  int       `json:"tokens_out"`
	LatencyMS  int64     `json:"latency_ms"`
	Status     string    `json:"status"`
	Error      string    `json:"error,omitempty"`
}

// Tracer écrit des entrées JSONL corrélées par run_id / workflow_id.
type Tracer struct {
	mu         sync.Mutex
	w          io.Writer
	RunID      string
	WorkflowID string
}

func NewTracer(w io.Writer, runID, workflowID string) *Tracer {
	return &Tracer{w: w, RunID: runID, WorkflowID: workflowID}
}

// Record complète l'entrée (horodatage, identifiants) puis l'écrit sur une ligne.
func (t *Tracer) Record(e TraceEntry) error {
	e.Timestamp = time.Now().UTC()
	e.RunID = t.RunID
	e.WorkflowID = t.WorkflowID
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	_, err = t.w.Write(append(line, '\n'))
	return err
}

// NewRunID génère un identifiant d'exécution aléatoire.
func NewRunID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "run_" + hex.EncodeToString(b)
}
