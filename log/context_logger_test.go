package log

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"go.uber.org/zap/zapcore"
)

// Helper: re-Init to a buffer before each test
func setupBuf(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	if err := Init(WithOutput(buf), WithLevel(LevelDebug)); err != nil {
		t.Fatalf("Init() err = %v", err)
	}
	return buf
}

// ===== WithTraceId / WithTraceIds =====

func TestWithTraceId(t *testing.T) {
	buf := setupBuf(t)
	WithTraceId("trace-1").Info("hello")
	out := buf.String()
	if !strings.Contains(out, `"trace.id":"trace-1"`) {
		t.Errorf("expected trace.id field; got %q", out)
	}
	if !strings.Contains(out, `"msg":"hello"`) {
		t.Errorf("expected msg field; got %q", out)
	}
}

func TestWithTraceIds(t *testing.T) {
	buf := setupBuf(t)
	WithTraceIds("trace-2", "root-2").Info("hi")
	out := buf.String()
	if !strings.Contains(out, `"trace.id":"trace-2"`) {
		t.Errorf("expected trace.id; got %q", out)
	}
	if !strings.Contains(out, `"root.trace.id":"root-2"`) {
		t.Errorf("expected root.trace.id; got %q", out)
	}
}

// ===== WithContext =====

func TestWithContext_NilCtx(t *testing.T) {
	buf := setupBuf(t)
	WithContext(nil).Info("hi")
	out := buf.String()
	if !strings.Contains(out, `"msg":"hi"`) {
		t.Errorf("expected msg field; got %q", out)
	}
	if strings.Contains(out, "trace.id") {
		t.Errorf("nil ctx should not produce trace.id; got %q", out)
	}
}

func TestWithContext_NoTrace(t *testing.T) {
	buf := setupBuf(t)
	WithContext(context.Background()).Info("hi")
	out := buf.String()
	if strings.Contains(out, "trace.id") {
		t.Errorf("background ctx should not produce trace.id; got %q", out)
	}
}

func TestWithContext_WithExtractor(t *testing.T) {
	buf := setupBuf(t)
	// Simulate the log/otel subpackage injecting an extractor
	orig := extractTraceIDsFromContext
	extractTraceIDsFromContext = func(ctx context.Context) (string, string) {
		return "trace-3", "root-3"
	}
	defer func() { extractTraceIDsFromContext = orig }()

	WithContext(context.Background()).Info("hi")
	out := buf.String()
	if !strings.Contains(out, `"trace.id":"trace-3"`) {
		t.Errorf("expected trace.id from extractor; got %q", out)
	}
	if !strings.Contains(out, `"root.trace.id":"root-3"`) {
		t.Errorf("expected root.trace.id from extractor; got %q", out)
	}
}

// ===== WithFields / WithError =====

func TestWithFields(t *testing.T) {
	buf := setupBuf(t)
	WithTraceId("trace-x").
		WithFields(String("user", "alice"), Int("age", 30)).
		Info("ok")
	out := buf.String()
	if !strings.Contains(out, `"user":"alice"`) || !strings.Contains(out, `"age":30`) {
		t.Errorf("expected user/age fields; got %q", out)
	}
}

func TestWithFields_Empty(t *testing.T) {
	buf := setupBuf(t)
	cl := WithTraceId("trace-x")
	// Empty fields should return the same object (no error)
	cl.WithFields().Info("ok")
	out := buf.String()
	if !strings.Contains(out, `"trace.id":"trace-x"`) {
		t.Errorf("expected trace.id preserved; got %q", out)
	}
}

func TestWithError(t *testing.T) {
	buf := setupBuf(t)
	err := errors.New("boom")
	WithTraceId("t").WithError(err).Info("x")
	out := buf.String()
	if !strings.Contains(out, `"error":"boom"`) {
		t.Errorf("expected error field; got %q", out)
	}
}

func TestWithError_Nil(t *testing.T) {
	buf := setupBuf(t)
	WithTraceId("t").WithError(nil).Info("x")
	out := buf.String()
	if strings.Contains(out, `"error"`) {
		t.Errorf("nil error should not produce error field; got %q", out)
	}
}

// ===== Smoke test of the 10 methods (coverage) =====

func TestContextLogger_Methods(t *testing.T) {
	buf := setupBuf(t)
	cl := WithTraceIds("t", "r")

	cl.Debug("d")
	cl.Debugf("d-%d", 1)
	cl.Info("i")
	cl.Infof("i-%d", 1)
	cl.Warn("w")
	cl.Warnf("w-%d", 1)
	cl.Error("e")
	cl.Errorf("e-%d", 1)

	out := buf.String()
	for _, want := range []string{`"msg":"d"`, `"msg":"d-1"`, `"msg":"i"`, `"msg":"i-1"`,
		`"msg":"w"`, `"msg":"w-1"`, `"msg":"e"`, `"msg":"e-1"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing log line %q in %q", want, out)
		}
	}
}

// ===== Smoke test of the global convenience functions =====

func TestGlobalMethods(t *testing.T) {
	buf := setupBuf(t)
	Debug("d")
	Debugf("d-%d", 1)
	Info("i")
	Infof("i-%d", 1)
	Warn("w")
	Warnf("w-%d", 1)
	Error("e")
	Errorf("e-%d", 1)

	out := buf.String()
	for _, want := range []string{`"msg":"d"`, `"msg":"d-1"`, `"msg":"i"`, `"msg":"i-1"`,
		`"msg":"w"`, `"msg":"w-1"`, `"msg":"e"`, `"msg":"e-1"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing log line %q in %q", want, out)
		}
	}
}

func TestGlobal_FallbackBeforeInit(t *testing.T) {
	resetGlobal()
	// Before Init the global functions use the stderr fallback (Info and above) and must not panic
	core := loggerSnapshot().Core()
	if !core.Enabled(zapcore.InfoLevel) || core.Enabled(zapcore.DebugLevel) {
		t.Fatalf("fallback before Init must write Info and above only")
	}
	Debug("fallback-debug-dropped")
	// Before Init ContextLogger and KV must not panic either
	WithTraceId("t").Debug("fallback-trace")
	WithTraceIds("t", "r").Debug("fallback-trace2")
	WithContext(context.Background()).Debug("fallback-ctx")
	KV().Debug("fallback-kv")
}
