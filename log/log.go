// Package log provides structured logging based on zap
//
// Default behavior:
//   - JSON encoding, ISO8601 timestamps, Info level, output to stderr
//   - a package-level global logger, initialized with Init and shut down with Shutdown
//   - before Init, lines are written to stderr as JSON at Info level and above (so start-up errors are not lost)
//   - Fatal runs the shutdown hooks (e.g. the OTel flush) with a short timeout before the process exits
//
// OTel bridge (optional):
//   - import the subpackage log/otel and inject the otel.Bridge() Option to enable otelzap.Core
//   - the configured level applies to the bridge as well: lines below it are neither written nor exported
//   - without log/otel, the parent log package has zero otelzap dependencies (verify with go list -deps ./log)
//
// SDK packages: KV() (and ContextLogger.KV()) adapts this logger to the leveled key/value shape that the go-common
// packages accept (logsink.Logger, switchboard.Logger, relay.Logger).
//
// What may be logged: a constant message plus typed fields (String, Int, Err, ...) or key/value pairs; never message
// content, request or response bodies, keys, tokens, signatures, passwords, DSNs, credential URLs, IP addresses or full
// public keys (use package logmask: Pubkey, Error, URL, Body). Log an error once, where it is handled, at a level that
// matches who caused it: client mistakes at Debug or Info, server faults at Error.
package log

import (
	"context"
	"os"
	"sync"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// initShutdownTimeout is the timeout for a single run of each old shutdownHook when Init is called again
const initShutdownTimeout = 5 * time.Second

// fatalFlushTimeout bounds the shutdown hooks that Fatal runs before the process exits
const fatalFlushTimeout = 3 * time.Second

var (
	mu            sync.RWMutex
	global        *zap.Logger
	shutdownHooks []func(context.Context) error // flush functions injected by the OTel bridge; nil in pure zap mode

	fallbackOnce sync.Once
	fallback     *zap.Logger // used before Init: stderr JSON at Info level

	exit = os.Exit // replaced in tests
)

// Init initializes the global logger
//
// Callers call it once at program startup (fx OnStart or main); calling it again is allowed and overrides the previous configuration.
//
// Semantics of repeated calls:
//   - Sync the old logger (flush buffered entries)
//   - run the old shutdownHooks in registration order (e.g. OTel LoggerProvider.Shutdown)
//     so that the goroutines / network resources held by the OTel Provider injected by the previous Init do not leak;
//     each hook gets a 5s timeout (initShutdownTimeout) and errors are ignored
//   - replace the global logger and shutdownHooks with the new configuration
//
// Recommended path: the caller calls Shutdown explicitly before calling Init again. The cleanup inside Init is only a safety net.
func Init(opts ...Option) error {
	cfg := defaultConfig()
	for _, opt := range opts {
		opt(cfg)
	}
	logger := build(cfg)

	mu.Lock()
	defer mu.Unlock()

	// Sync the old logger before replacing it (flush buffered entries)
	if global != nil {
		_ = global.Sync()
	}
	// Run the old shutdownHooks before replacing them (e.g. OTel LoggerProvider.Shutdown)
	// so that the goroutines / network resources held by the OTel Provider do not leak when Init is called again.
	// Each hook gets its own 5s timeout; errors are ignored (they do not block Init).
	for _, fn := range shutdownHooks {
		ctx, cancel := context.WithTimeout(context.Background(), initShutdownTimeout)
		_ = fn(ctx)
		cancel()
	}

	global = logger
	// Reset the shutdown hooks; the hooks of this Init replace the ones accumulated before
	shutdownHooks = cfg.shutdownHooks
	return nil
}

// build constructs the zap logger described by cfg.
//
// Every extra core (e.g. the OTel bridge) is gated by the configured level: some cores accept every level on their own
// (the OTel batch processor reports every level as enabled), which would export Debug lines although the service runs
// at Info. Fatal runs cfg.shutdownHooks (bounded by fatalFlushTimeout) before exiting, so the fatal line reaches them.
func build(cfg *Config) *zap.Logger {
	// Encoder
	encCfg := zap.NewProductionEncoderConfig()
	encCfg.TimeKey = "ts"
	encCfg.LevelKey = "level"
	encCfg.CallerKey = "caller"
	encCfg.MessageKey = "msg"
	encCfg.EncodeLevel = zapcore.LowercaseLevelEncoder
	if cfg.timeFormat != "" {
		encCfg.EncodeTime = zapcore.TimeEncoderOfLayout(cfg.timeFormat)
	} else {
		encCfg.EncodeTime = zapcore.ISO8601TimeEncoder
	}
	encCfg.EncodeCaller = zapcore.ShortCallerEncoder

	var encoder zapcore.Encoder
	if cfg.format == "console" {
		encCfg.EncodeLevel = zapcore.CapitalLevelEncoder
		encoder = zapcore.NewConsoleEncoder(encCfg)
	} else {
		encoder = zapcore.NewJSONEncoder(encCfg)
	}

	level := zap.NewAtomicLevelAt(cfg.level.zapLevel())

	// Main core
	mainCore := zapcore.NewCore(
		encoder,
		zapcore.AddSync(cfg.output),
		level,
	)

	// Merge extraCores (injected by the log/otel subpackage through WithExtraCore), each gated by the level
	cores := []zapcore.Core{mainCore}
	for _, c := range cfg.extraCores {
		cores = append(cores, levelGate{Core: c, level: level})
	}

	return zap.New(
		zapcore.NewTee(cores...),
		zap.AddCaller(),
		zap.AddCallerSkip(cfg.callerSkip),
		zap.WithFatalHook(flushThenExit{hooks: cfg.shutdownHooks}),
	)
}

// levelGate wraps a core so that it sees only entries at or above level.
// (zapcore.NewIncreaseLevelCore refuses cores that report a level as disabled, such as an OTel provider without
// processors, so the gate is written out here.)
type levelGate struct {
	zapcore.Core
	level zapcore.LevelEnabler
}

func (g levelGate) Enabled(l zapcore.Level) bool {
	return g.level.Enabled(l) && g.Core.Enabled(l)
}

func (g levelGate) With(fields []zapcore.Field) zapcore.Core {
	return levelGate{Core: g.Core.With(fields), level: g.level}
}

func (g levelGate) Check(ent zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if !g.level.Enabled(ent.Level) {
		return ce
	}
	return g.Core.Check(ent, ce)
}

// flushThenExit is the Fatal hook: the entry has been written to every core when it runs; it runs the shutdown hooks
// (flushing the OTel exporter, for example) and exits with status 1.
type flushThenExit struct {
	hooks []func(context.Context) error
}

func (h flushThenExit) OnWrite(*zapcore.CheckedEntry, []zapcore.Field) {
	if len(h.hooks) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), fatalFlushTimeout)
		for _, fn := range h.hooks {
			_ = fn(ctx)
		}
		cancel()
	}
	exit(1)
}

// Shutdown shuts down the global logger
// With the OTel bridge enabled it calls LoggerProvider.Shutdown; in pure zap mode it only Syncs
// Call it in fx OnStop; ctx controls how long to wait for the flush
//
// Multiple shutdown hooks are called in registration order; it returns immediately on the first non-nil error,
// but the hooks before it have already run
func Shutdown(ctx context.Context) error {
	mu.RLock()
	g := global
	hooks := append([]func(context.Context) error(nil), shutdownHooks...)
	mu.RUnlock()

	if g != nil {
		_ = g.Sync()
	}
	for _, fn := range hooks {
		if err := fn(ctx); err != nil {
			return err
		}
	}
	return nil
}

// loggerSnapshot takes a snapshot of the current global logger (package-internal use)
// Before Init it returns a fallback logger (stderr, JSON, Info level and above) so that lines written before Init,
// such as a start-up Fatal, are not lost.
func loggerSnapshot() *zap.Logger {
	mu.RLock()
	g := global
	mu.RUnlock()
	if g != nil {
		return g
	}
	fallbackOnce.Do(func() { fallback = build(defaultConfig()) })
	return fallback
}
