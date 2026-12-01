package observability

import (
	"io"
	"log/slog"
	"os"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

// slogLogger adapte *slog.Logger au port [ports.Logger] (With doit retourner un ports.Logger).
type slogLogger struct{ l *slog.Logger }

// Warn implements [ports.Logger].
func (s slogLogger) Warn(msg string, args ...any) {
	s.l.Warn(msg, args...)
}

// With implements [ports.Logger].
func (s slogLogger) With(a ...any) ports.Logger {
	return slogLogger{
		l: s.l.With(a...),
	}
}

// Debug implements [ports.Logger].
func (s slogLogger) Debug(msg string, args ...any) {
	s.l.Debug(msg, args...)
}

// Error implements [ports.Logger].
func (s slogLogger) Error(msg string, args ...any) {
	s.l.Error(msg, args...)
}

// Info implements [ports.Logger].
func (s slogLogger) Info(msg string, args ...any) {
	s.l.Info(msg, args...)
}

var _ ports.Logger = slogLogger{}

// NewLogger crée un logger JSON sur la sortie standard, niveau debug.
func NewLogger() ports.Logger {
	return newLoggerTo(os.Stdout)
}

func newLoggerTo(w io.Writer) ports.Logger {
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug})
	return slogLogger{l: slog.New(handler)}
}
