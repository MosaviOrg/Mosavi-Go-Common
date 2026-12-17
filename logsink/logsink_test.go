package logsink

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFromLogf_DropsDebugAndFormats(t *testing.T) {
	var lines []string
	l := FromLogf(func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) })
	l.Debug("dbg", "k", 1)
	l.Info("svcstream: claimed", "shard", 3)
	l.Warn("w", "err", errors.New("boom"), "n", 2)
	l.Error("e")
	want := []string{"svcstream: claimed shard=3", "w err=boom n=2", "e"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
}

func TestFromLogf_NilIsNop(t *testing.T) {
	if _, ok := FromLogf(nil).(nop); !ok {
		t.Fatalf("FromLogf(nil) should be Nop")
	}
}

func TestFormat_OddArgs(t *testing.T) {
	if got := Format("m", "a", 1, "b"); got != "m a=1 b=<missing>" {
		t.Fatalf("Format = %q", got)
	}
	if got := Format("m"); got != "m" {
		t.Fatalf("Format = %q", got)
	}
}

func TestResolve_Precedence(t *testing.T) {
	custom := Nop()
	if Resolve(custom, func(string, ...any) {}) != custom {
		t.Fatal("Logger must win over Logf")
	}
	if _, ok := Resolve(nil, func(string, ...any) {}).(logfAdapter); !ok {
		t.Fatal("Logf must be adapted when Logger is nil")
	}
	if _, ok := Resolve(nil, nil).(slogDefault); !ok {
		t.Fatal("neither set must give Default")
	}
}

func TestDefault_FollowsSlogSetDefault(t *testing.T) {
	prev := slog.Default()
	defer slog.SetDefault(prev)

	d := Default() // created before SetDefault: must still write through the new default
	var buf bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	d.Debug("hidden")
	d.Warn("shown", "k", "v")
	out := buf.String()
	if strings.Contains(out, "hidden") {
		t.Fatalf("debug line passed an info-level handler: %s", out)
	}
	if !strings.Contains(out, `"level":"WARN"`) || !strings.Contains(out, `"msg":"shown"`) || !strings.Contains(out, `"k":"v"`) {
		t.Fatalf("warn line missing or malformed: %s", out)
	}
}

func TestSlogLoggerSatisfiesLogger(t *testing.T) {
	var _ Logger = slog.Default()
}

func TestLimiter_FirstThenEveryInterval(t *testing.T) {
	var l Limiter
	t0 := time.Unix(1000, 0)
	if ok, n := l.allowAt(t0, 10*time.Second); !ok || n != 0 {
		t.Fatalf("first call: ok=%v n=%d", ok, n)
	}
	for i := 1; i <= 5; i++ {
		if ok, _ := l.allowAt(t0.Add(time.Duration(i)*time.Second), 10*time.Second); ok {
			t.Fatalf("call %d inside the interval was allowed", i)
		}
	}
	if ok, n := l.allowAt(t0.Add(10*time.Second), 10*time.Second); !ok || n != 5 {
		t.Fatalf("after interval: ok=%v suppressed=%d, want true 5", ok, n)
	}
	if ok, _ := l.allowAt(t0.Add(11*time.Second), 10*time.Second); ok {
		t.Fatal("interval must restart at the allowed call")
	}
	if n := l.TakeHeld(); n != 1 {
		t.Fatalf("TakeHeld = %d, want 1", n)
	}
	if n := l.TakeHeld(); n != 0 {
		t.Fatalf("TakeHeld after reset = %d, want 0", n)
	}
}

func TestLimiter_ZeroIntervalAllowsAll(t *testing.T) {
	var l Limiter
	for i := 0; i < 3; i++ {
		if ok, n := l.Allow(0); !ok || n != 0 {
			t.Fatalf("call %d: ok=%v n=%d", i, ok, n)
		}
	}
}

func TestLimiter_Concurrent(t *testing.T) {
	var l Limiter
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := l.Allow(time.Hour); ok {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if allowed != 1 {
		t.Fatalf("allowed = %d, want 1", allowed)
	}
	if n := l.TakeHeld(); n != 49 {
		t.Fatalf("held = %d, want 49", n)
	}
}
