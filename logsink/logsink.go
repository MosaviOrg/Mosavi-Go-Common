// Package logsink is the leveled logger shape that go-common packages accept for their own diagnostics, plus the
// helpers those packages share: an adapter for the older level-less Logf fields and a rate limiter for lines that
// could otherwise repeat once per message, per frame or per retry.
//
// Logger has the method set of *slog.Logger, so an application can pass slog.Default(), its own *slog.Logger, or
// log.KV() from the go-common log package. switchboard.Logger and relay.Logger have the same method set, so a value of
// any of these interface types can be used for the others.
//
// Level conventions used by the go-common packages:
//   - Error: a server-side fault that needs an operator (a message dropped for good, a recovered panic, an internal
//     error), rate-limited where an outage could repeat it.
//   - Warn: unexpected but handled or degraded (a dependency error that is retried, frames dropped for a slow client),
//     rate-limited or aggregated.
//   - Info: lifecycle and low-volume state changes (a shard claimed or yielded).
//   - Debug: per-message, per-frame and per-retry details.
//
// Lines never carry message content, keys, tokens, signatures, IP addresses or full public keys (see package logmask).
package logsink

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Logger is a leveled logger taking a constant message and alternating key/value pairs (the log/slog style):
//
//	logger.Warn("svcstream: read failed, retrying", "service", svc, "err", err)
type Logger interface {
	Debug(msg string, args ...any)
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
}

// Nop returns a Logger that discards everything.
func Nop() Logger { return nop{} }

type nop struct{}

func (nop) Debug(string, ...any) {}
func (nop) Info(string, ...any)  {}
func (nop) Warn(string, ...any)  {}
func (nop) Error(string, ...any) {}

// Default returns a Logger that writes through slog.Default(), looked up at each call, so it follows a later
// slog.SetDefault of the application. Without slog.SetDefault, slog writes "LEVEL msg key=value" lines at Info and
// above through the standard log package.
func Default() Logger { return slogDefault{} }

type slogDefault struct{}

func (slogDefault) Debug(msg string, args ...any) { slog.Default().Debug(msg, args...) }
func (slogDefault) Info(msg string, args ...any)  { slog.Default().Info(msg, args...) }
func (slogDefault) Warn(msg string, args ...any)  { slog.Default().Warn(msg, args...) }
func (slogDefault) Error(msg string, args ...any) { slog.Default().Error(msg, args...) }

// FromLogf adapts a level-less printf-style function, the shape of the older Logf configuration fields. Info, Warn
// and Error lines are written as "msg key=value key=value"; Debug lines are dropped, because a function without levels
// cannot be turned down and the per-message lines of the go-common packages are Debug. A nil logf gives Nop.
func FromLogf(logf func(format string, args ...any)) Logger {
	if logf == nil {
		return nop{}
	}
	return logfAdapter{logf: logf}
}

type logfAdapter struct {
	logf func(format string, args ...any)
}

func (logfAdapter) Debug(string, ...any)            {}
func (a logfAdapter) Info(msg string, args ...any)  { a.logf("%s", Format(msg, args...)) }
func (a logfAdapter) Warn(msg string, args ...any)  { a.logf("%s", Format(msg, args...)) }
func (a logfAdapter) Error(msg string, args ...any) { a.logf("%s", Format(msg, args...)) }

// Resolve returns the logger a package should use: l when it is set, otherwise FromLogf(logf) when logf is set,
// otherwise Default(). Packages call it so that the leveled field wins over the older Logf field.
func Resolve(l Logger, logf func(format string, args ...any)) Logger {
	if l != nil {
		return l
	}
	if logf != nil {
		return FromLogf(logf)
	}
	return Default()
}

// Format renders msg and alternating key/value pairs as "msg key=value key=value". A trailing key without a value is
// written as "key=<missing>". Used by FromLogf; exported for adapters written by applications.
func Format(msg string, args ...any) string {
	if len(args) == 0 {
		return msg
	}
	var b strings.Builder
	b.WriteString(msg)
	for i := 0; i < len(args); i += 2 {
		b.WriteByte(' ')
		if i+1 >= len(args) {
			fmt.Fprintf(&b, "%v=<missing>", args[i])
			break
		}
		fmt.Fprintf(&b, "%v=%v", args[i], args[i+1])
	}
	return b.String()
}

// Limiter lets one line through per interval and counts the calls held back in between, so a condition that repeats
// per message or per retry is reported as its first occurrence plus at most one line per interval carrying the count.
// The zero value is ready to use and safe for concurrent use.
type Limiter struct {
	mu   sync.Mutex
	last time.Time
	held int64
}

// Allow reports whether a line may be written now, given at most one line per every. When it may, suppressed is the
// number of calls held back since the previous allowed one (add it to the line, e.g. "suppressed", n). every <= 0 lets
// every call through.
func (l *Limiter) Allow(every time.Duration) (ok bool, suppressed int64) {
	return l.allowAt(time.Now(), every)
}

func (l *Limiter) allowAt(now time.Time, every time.Duration) (bool, int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if every > 0 && !l.last.IsZero() && now.Sub(l.last) < every {
		l.held++
		return false, 0
	}
	n := l.held
	l.held = 0
	l.last = now
	return true, n
}

// TakeHeld returns the number of calls held back since the last allowed one and resets it; use it for a final summary
// line (e.g. when a connection closes).
func (l *Limiter) TakeHeld() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.held
	l.held = 0
	return n
}
