package log

import (
	"context"
	"io"
	"os"

	"go.uber.org/zap/zapcore"
)

// Config is the internal configuration; callers modify it through Options
type Config struct {
	level         Level
	format        string // "json" | "console"
	output        io.Writer
	timeFormat    string // e.g. "2006-01-02T15:04:05.000Z07:00"
	callerSkip    int
	extraCores    []zapcore.Core
	shutdownHooks []func(context.Context) error
}

// defaultConfig returns the default configuration
func defaultConfig() *Config {
	return &Config{
		level:      LevelInfo,
		format:     "json",
		output:     os.Stderr,
		timeFormat: "", // an empty string uses zap's default ISO8601
		callerSkip: 1,
	}
}

// Option is a functional option
type Option func(*Config)

// WithLevel sets the log level (default LevelInfo)
func WithLevel(level Level) Option {
	return func(c *Config) {
		c.level = level
	}
}

// WithLevelString sets the level from a string ("debug" / "info" / "warn" / "error" / "fatal")
// Equivalent to WithLevel(ParseLevel(s))
func WithLevelString(s string) Option {
	return func(c *Config) {
		c.level = ParseLevel(s)
	}
}

// WithFormat sets the encoding format ("json" (default) / "console")
// Unknown values fall back to "json"
func WithFormat(format string) Option {
	return func(c *Config) {
		switch format {
		case "json", "console":
			c.format = format
		default:
			c.format = "json"
		}
	}
}

// WithOutput sets the output Writer (default os.Stderr)
func WithOutput(w io.Writer) Option {
	return func(c *Config) {
		if w != nil {
			c.output = w
		}
	}
}

// WithTimeFormat sets the time format layout (default: zap's built-in ISO8601)
func WithTimeFormat(layout string) Option {
	return func(c *Config) {
		c.timeFormat = layout
	}
}

// WithCallerSkip sets the number of stack frames the caller skips (default 1)
// Raise it when the wrappers inside your package are deeper
func WithCallerSkip(n int) Option {
	return func(c *Config) {
		if n >= 0 {
			c.callerSkip = n
		}
	}
}

// WithExtraCore injects an additional zapcore.Core
// Used internally by log/otel.Bridge() to inject otelzap.Core;
// callers normally do not use this Option directly
func WithExtraCore(core zapcore.Core) Option {
	return func(c *Config) {
		if core != nil {
			c.extraCores = append(c.extraCores, core)
		}
	}
}

// WithShutdown registers a shutdown hook that Shutdown(ctx) calls in registration order
// Used internally by log/otel.Bridge() to attach LoggerProvider.Shutdown;
// callers normally do not use this Option directly
func WithShutdown(fn func(context.Context) error) Option {
	return func(c *Config) {
		if fn != nil {
			c.shutdownHooks = append(c.shutdownHooks, fn)
		}
	}
}
