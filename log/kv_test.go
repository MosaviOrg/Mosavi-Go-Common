package log

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestKV_GlobalLevelsAndFields(t *testing.T) {
	var buf bytes.Buffer
	if err := Init(WithOutput(&buf), WithLevel(LevelInfo)); err != nil {
		t.Fatal(err)
	}
	defer resetGlobal()
	k := KV()
	k.Debug("kv-debug", "a", 1)
	k.Info("kv-info", "shard", 3)
	k.Warn("kv-warn", "err", errors.New("boom"))
	k.Error("kv-error", "id", "x1")
	out := buf.String()
	if strings.Contains(out, "kv-debug") {
		t.Fatalf("debug line written at info level: %s", out)
	}
	for _, want := range []string{`"msg":"kv-info"`, `"shard":3`, `"level":"warn"`, `"err":"boom"`, `"level":"error"`, `"id":"x1"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	// the caller field must point at this file, not at kv.go
	if !strings.Contains(out, "log/kv_test.go") {
		t.Errorf("caller does not point at the call site: %s", out)
	}
}

func TestKV_CreatedBeforeInitFollowsInit(t *testing.T) {
	resetGlobal()
	k := KV() // before Init
	var buf bytes.Buffer
	if err := Init(WithOutput(&buf)); err != nil {
		t.Fatal(err)
	}
	defer resetGlobal()
	k.Info("after-init")
	if !strings.Contains(buf.String(), "after-init") {
		t.Fatalf("KV created before Init did not write through the new logger: %q", buf.String())
	}
}

func TestKV_ContextLoggerCarriesTrace(t *testing.T) {
	buf := setupBuf(t)
	defer resetGlobal()
	WithTraceIds("t-1", "r-1").KV().Debug("kv-ctx", "k", "v")
	out := buf.String()
	for _, want := range []string{`"trace.id":"t-1"`, `"root.trace.id":"r-1"`, `"k":"v"`, `"msg":"kv-ctx"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
}

func TestFatal_RunsShutdownHooksThenExits(t *testing.T) {
	var buf bytes.Buffer
	var order []string
	code := -1
	prevExit := exit
	exit = func(c int) { order = append(order, "exit"); code = c }
	defer func() { exit = prevExit; resetGlobal() }()

	if err := Init(WithOutput(&buf), WithShutdown(func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("fatal flush hook must get a deadline")
		}
		order = append(order, "hook")
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	Fatal("fatal-line")
	if !strings.Contains(buf.String(), "fatal-line") {
		t.Fatalf("fatal line not written: %q", buf.String())
	}
	if strings.Join(order, ",") != "hook,exit" || code != 1 {
		t.Fatalf("order = %v, code = %d; want hook,exit and 1", order, code)
	}
}

func TestFatal_ContextLoggerAlsoFlushes(t *testing.T) {
	var buf bytes.Buffer
	hooks := 0
	prevExit := exit
	exit = func(int) {}
	defer func() { exit = prevExit; resetGlobal() }()
	if err := Init(WithOutput(&buf), WithShutdown(func(context.Context) error { hooks++; return nil })); err != nil {
		t.Fatal(err)
	}
	WithTraceId("t").Fatalf("fatal %d", 1)
	if hooks != 1 {
		t.Fatalf("hooks = %d, want 1", hooks)
	}
}
