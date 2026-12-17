package relay

// Logger is the logging interface injected by the application.
//
// The SDK library code never writes directly to stdout / stderr; everything goes through this interface.
// Applications usually adapt it with slog / zap / gclog, etc.
// When left nil the SDK uses noopLogger and is completely silent.
//
// The shape matches the Logger of the switchboard package; attrs use the alternating key/value ...any style (the same as
// log/slog):
//
//	logger.Info("publish ok", "url", url, "event_id", event.ID)
type Logger interface {
	Debug(msg string, attrs ...any)
	Info(msg string, attrs ...any)
	Warn(msg string, attrs ...any)
	Error(msg string, attrs ...any)
}

// noopLogger is the default implementation when Config.Logger is left empty; it discards all logs.
type noopLogger struct{}

func (noopLogger) Debug(string, ...any) {}
func (noopLogger) Info(string, ...any)  {}
func (noopLogger) Warn(string, ...any)  {}
func (noopLogger) Error(string, ...any) {}
