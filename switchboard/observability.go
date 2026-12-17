package switchboard

// Logger is the logging interface injected by the application.
//
// The SDK library code never writes directly to stdout / stderr; everything goes through this interface.
// Applications usually adapt it with slog / zap / logrus, etc.
// When left nil the SDK uses noopLogger and is completely silent.
//
// attrs use the alternating key/value ...any style (the same as log/slog):
//
//	logger.Info("consuming svcstream", "category", "channel", "stream", stream)
type Logger interface {
	Debug(msg string, attrs ...any)
	Info(msg string, attrs ...any)
	Warn(msg string, attrs ...any)
	Error(msg string, attrs ...any)
}

// Metrics is the metrics interface injected by the application.
//
// The SDK records metrics for sends / handler results / client lifecycle, all through this interface.
// When left nil the SDK uses noopMetrics and reports nothing.
//
// tags are a list of "k=v" strings:
//
//	metrics.Inc("switchboard.dispatch.ok", "category=channel")
type Metrics interface {
	// Inc adds 1 to a counter.
	Inc(name string, tags ...string)
	// Observe records one observation for a histogram / gauge.
	Observe(name string, value float64, tags ...string)
}

// noopLogger is the default implementation when Config.Logger is left empty; it discards all logs.
type noopLogger struct{}

func (noopLogger) Debug(string, ...any) {}
func (noopLogger) Info(string, ...any)  {}
func (noopLogger) Warn(string, ...any)  {}
func (noopLogger) Error(string, ...any) {}

// noopMetrics is the default implementation when Config.Metrics is left empty; it discards all metrics.
type noopMetrics struct{}

func (noopMetrics) Inc(string, ...string)              {}
func (noopMetrics) Observe(string, float64, ...string) {}
