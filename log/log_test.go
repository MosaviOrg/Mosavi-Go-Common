package log

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap/zapcore"
)

// ===== ParseLevel =====

func TestParseLevel(t *testing.T) {
	cases := []struct {
		in   string
		want Level
	}{
		{"debug", LevelDebug},
		{"DEBUG", LevelDebug},
		{"info", LevelInfo},
		{"warn", LevelWarn},
		{"warning", LevelWarn},
		{"error", LevelError},
		{"fatal", LevelFatal},
		{"", LevelInfo},
		{"unknown", LevelInfo},
		{"  Info  ", LevelInfo},
	}
	for _, c := range cases {
		if got := ParseLevel(c.in); got != c.want {
			t.Errorf("ParseLevel(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestLevel_zapLevel(t *testing.T) {
	cases := []struct {
		l    Level
		want zapcore.Level
	}{
		{LevelDebug, zapcore.DebugLevel},
		{LevelInfo, zapcore.InfoLevel},
		{LevelWarn, zapcore.WarnLevel},
		{LevelError, zapcore.ErrorLevel},
		{LevelFatal, zapcore.FatalLevel},
		{Level(99), zapcore.InfoLevel}, // fallback for unknown values
	}
	for _, c := range cases {
		if got := c.l.zapLevel(); got != c.want {
			t.Errorf("Level(%d).zapLevel() = %v, want %v", c.l, got, c.want)
		}
	}
}

// ===== Init / Shutdown =====

func TestInit_Default(t *testing.T) {
	if err := Init(); err != nil {
		t.Fatalf("Init() err = %v", err)
	}
	defer func() { _ = Shutdown(context.Background()) }()
	if loggerSnapshot() == nil {
		t.Fatal("global logger should be set after Init()")
	}
}

func TestInit_AllOptions(t *testing.T) {
	var buf bytes.Buffer
	err := Init(
		WithLevel(LevelDebug),
		WithLevelString("warn"), // the later one overrides the earlier one
		WithFormat("json"),
		WithOutput(&buf),
		WithTimeFormat("2006-01-02"),
		WithCallerSkip(2),
	)
	if err != nil {
		t.Fatalf("Init() err = %v", err)
	}
	defer func() { _ = Shutdown(context.Background()) }()

	Warn("test-warn")
	out := buf.String()
	if !strings.Contains(out, "test-warn") {
		t.Errorf("expected output to contain 'test-warn'; got %q", out)
	}
	// The default level has been overridden by WithLevelString("warn"): Info must not be output
	buf.Reset()
	Info("should-not-appear")
	if buf.Len() != 0 {
		t.Errorf("Info should be filtered at warn level; got %q", buf.String())
	}
}

func TestInit_FormatConsole(t *testing.T) {
	var buf bytes.Buffer
	if err := Init(WithFormat("console"), WithOutput(&buf)); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = Shutdown(context.Background()) }()

	Info("hello")
	out := buf.String()
	if !strings.Contains(out, "hello") {
		t.Errorf("console output missing 'hello'; got %q", out)
	}
}

func TestInit_FormatFallback(t *testing.T) {
	// Unknown format falls back to json
	var buf bytes.Buffer
	if err := Init(WithFormat("yaml"), WithOutput(&buf)); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = Shutdown(context.Background()) }()

	Info("hello")
	out := buf.String()
	// JSON output contains double-quoted fields
	if !strings.Contains(out, `"msg":"hello"`) {
		t.Errorf("expected json fallback; got %q", out)
	}
}

func TestInit_Reentrant(t *testing.T) {
	var buf1, buf2 bytes.Buffer
	if err := Init(WithOutput(&buf1)); err != nil {
		t.Fatal(err)
	}
	Info("first")

	// Init again to override the configuration
	if err := Init(WithOutput(&buf2)); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = Shutdown(context.Background()) }()
	Info("second")

	if !strings.Contains(buf1.String(), "first") {
		t.Errorf("first Init output missing 'first': %q", buf1.String())
	}
	if !strings.Contains(buf2.String(), "second") {
		t.Errorf("second Init output missing 'second': %q", buf2.String())
	}
	if strings.Contains(buf2.String(), "first") {
		t.Errorf("second buffer should not contain 'first': %q", buf2.String())
	}
}

// TestInit_Reentrant_OldShutdownHooksInvoked verifies that the old shutdownHooks run when Init is called again,
// so that hooks holding resources such as the OTel LoggerProvider are not dropped and leaked
func TestInit_Reentrant_OldShutdownHooksInvoked(t *testing.T) {
	var hook1Called, hook2Called int32
	hook1 := func(context.Context) error { atomic.AddInt32(&hook1Called, 1); return nil }
	hook2 := func(context.Context) error { atomic.AddInt32(&hook2Called, 1); return nil }

	// The first Init injects 2 hooks
	if err := Init(WithShutdown(hook1), WithShutdown(hook2)); err != nil {
		t.Fatal(err)
	}

	// The second Init has no hooks - the old hook1 / hook2 should each run once before being replaced
	if err := Init(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = Shutdown(context.Background()) }()

	if got := atomic.LoadInt32(&hook1Called); got != 1 {
		t.Errorf("hook1 should be called once by the old shutdownHooks; got %d", got)
	}
	if got := atomic.LoadInt32(&hook2Called); got != 1 {
		t.Errorf("hook2 should be called once by the old shutdownHooks; got %d", got)
	}
}

// TestInit_Reentrant_OldHookErrorIgnored: an error returned by an old hook does not block the new Init
func TestInit_Reentrant_OldHookErrorIgnored(t *testing.T) {
	hookWithErr := func(context.Context) error { return errors.New("intentional") }

	if err := Init(WithShutdown(hookWithErr)); err != nil {
		t.Fatal(err)
	}

	// An err returned by an old hook must not block the new Init
	if err := Init(); err != nil {
		t.Errorf("the new Init must not be blocked by an old hook error; err=%v", err)
	}
	defer func() { _ = Shutdown(context.Background()) }()
}

func TestShutdown_Empty(t *testing.T) {
	// Shutdown without Init should not panic
	resetGlobal()
	if err := Shutdown(context.Background()); err != nil {
		t.Errorf("Shutdown without Init should be no-op; got %v", err)
	}
}

func TestShutdown_Hooks(t *testing.T) {
	called := 0
	hook1 := func(context.Context) error { called++; return nil }
	hook2 := func(context.Context) error { called += 10; return nil }
	if err := Init(WithShutdown(hook1), WithShutdown(hook2)); err != nil {
		t.Fatal(err)
	}
	if err := Shutdown(context.Background()); err != nil {
		t.Errorf("Shutdown err = %v", err)
	}
	if called != 11 {
		t.Errorf("expected hook1 + hook2 called (11); got %d", called)
	}
}

func TestShutdown_HookError(t *testing.T) {
	hookErr := errors.New("flush failed")
	called := 0
	hook1 := func(context.Context) error { called++; return hookErr }
	hook2 := func(context.Context) error { called++; return nil }
	if err := Init(WithShutdown(hook1), WithShutdown(hook2)); err != nil {
		t.Fatal(err)
	}
	err := Shutdown(context.Background())
	if !errors.Is(err, hookErr) {
		t.Errorf("Shutdown err = %v; want %v", err, hookErr)
	}
	// Returns immediately after hook1 fails; hook2 is not called
	if called != 1 {
		t.Errorf("expected only hook1 called; got %d", called)
	}
}

// ===== Field factories =====

func TestFieldFactories(t *testing.T) {
	// Verify that the Fields returned by the 9 factories do not panic and have the right key
	cases := []struct {
		name string
		f    Field
		key  string
	}{
		{"String", String("k", "v"), "k"},
		{"Int", Int("k", 1), "k"},
		{"Int64", Int64("k", 1), "k"},
		{"Float64", Float64("k", 1.0), "k"},
		{"Bool", Bool("k", true), "k"},
		{"Duration", Duration("k", time.Second), "k"},
		{"Time", Time("k", time.Now()), "k"},
		{"Any", Any("k", []int{1, 2}), "k"},
		{"ErrorField", ErrorField(errors.New("x")), "error"},
	}
	for _, c := range cases {
		if c.f.Key != c.key {
			t.Errorf("%s key = %q, want %q", c.name, c.f.Key, c.key)
		}
	}
}

func TestFieldKeyConstants(t *testing.T) {
	if TraceIDKey != "trace.id" {
		t.Errorf("TraceIDKey = %q, want trace.id", TraceIDKey)
	}
	if RootTraceIDKey != "root.trace.id" {
		t.Errorf("RootTraceIDKey = %q, want root.trace.id", RootTraceIDKey)
	}
}

// ===== Test helpers =====

// resetGlobal clears the global state to isolate tests from each other
func resetGlobal() {
	mu.Lock()
	defer mu.Unlock()
	if global != nil {
		_ = global.Sync()
	}
	global = nil
	shutdownHooks = nil
}
