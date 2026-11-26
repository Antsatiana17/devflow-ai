package observability

import (
	"log/slog"
	"os"
)

func NewLogger() *slog.Logger {
	options := &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}

	handler := slog.NewJSONHandler(
		os.Stdout,
		options,
	)

	return slog.New(handler)
}
