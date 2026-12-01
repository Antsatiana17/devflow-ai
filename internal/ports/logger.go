package ports

// Logger est le port de journalisation applicative lisible.
// args = paires clé, valeur (comme log/slog).
type Logger interface {
	Debug(msg string, args ...any)
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
	// With retourne un logger enfant dont chaque ligne porte ces champs.
	With(args ...any) Logger
}
