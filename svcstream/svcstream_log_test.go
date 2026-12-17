package svcstream

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

type recLogger struct {
	mu    sync.Mutex
	lines []string
}

func (r *recLogger) add(level, msg string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	line := level + " " + msg
	for i := 0; i+1 < len(args); i += 2 {
		line += fmt.Sprintf(" %v=%v", args[i], args[i+1])
	}
	r.lines = append(r.lines, line)
}
func (r *recLogger) Debug(msg string, args ...any) { r.add("DEBUG", msg, args...) }
func (r *recLogger) Info(msg string, args ...any)  { r.add("INFO", msg, args...) }
func (r *recLogger) Warn(msg string, args ...any)  { r.add("WARN", msg, args...) }
func (r *recLogger) Error(msg string, args ...any) { r.add("ERROR", msg, args...) }
func (r *recLogger) find(prefix string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, l := range r.lines {
		if strings.HasPrefix(l, prefix) {
			out = append(out, l)
		}
	}
	return out
}

// A panicking handler is logged once at ERROR with its stack, the consumer keeps running and the entry is retried.
func TestHandlerPanicRecoveredWithStack(t *testing.T) {
	c := startRedis(t)
	rec := &recLogger{}
	var mu sync.Mutex
	calls := 0
	done := make(chan struct{})
	stop := runConsumer(t, Consumer{
		Client: c, Service: "svc-p", Categories: []string{"cat"}, Name: "i1", reclaim: 200 * time.Millisecond,
		Logger: rec,
		Handle: func(context.Context, []byte) error {
			mu.Lock()
			defer mu.Unlock()
			if calls++; calls == 1 {
				panic("handler bug")
			}
			close(done)
			return nil
		},
	})
	defer stop()
	waitRoute(t, c, "cat", "svc-p")
	if err := Publish(context.Background(), c, "svc-p", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("entry was not retried after the panic")
	}
	waitPending(t, c, "svc-p", 0)
	errs := rec.find("ERROR svcstream: handler panic recovered")
	if len(errs) != 1 || !strings.Contains(errs[0], "panic=handler bug") || !strings.Contains(errs[0], "stack=goroutine") ||
		!strings.Contains(errs[0], "svcstream_log_test.go") {
		t.Fatalf("panic lines = %q", errs)
	}
	if dbg := rec.find("DEBUG svcstream: handle failed"); len(dbg) != 1 {
		t.Fatalf("retry lines = %q, want one DEBUG", dbg)
	}
	if w := rec.find("WARN"); len(w) != 0 {
		t.Fatalf("unexpected WARN lines: %q", w)
	}
}

// A failed Handle is Debug (it is retried); an entry dropped because it is too old is an ERROR.
func TestRetryIsDebugAndStaleDropIsError(t *testing.T) {
	c := startRedis(t)
	ctx := context.Background()
	rec := &recLogger{}
	stop := runConsumer(t, Consumer{
		Client: c, Service: "svc-l", Categories: []string{"cat"}, Name: "i1", reclaim: 200 * time.Millisecond,
		Logger: rec,
		Handle: func(context.Context, []byte) error { return errors.New("db unavailable") },
	})
	defer stop()
	waitRoute(t, c, "cat", "svc-l")
	if err := c.XAdd(ctx, &redis.XAddArgs{Stream: StreamKey("svc-l"), ID: "1-1", Values: map[string]any{"payload": "old"}}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := Publish(ctx, c, "svc-l", []byte("new")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(rec.find("DEBUG svcstream: handle failed")) < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("expected retries, lines = %q", rec.lines)
		}
		time.Sleep(20 * time.Millisecond)
	}
	stale := rec.find("ERROR svcstream: entry dropped unhandled")
	if len(stale) != 1 || !strings.Contains(stale[0], "id=1-1") {
		t.Fatalf("stale lines = %q", stale)
	}
	if w := rec.find("WARN"); len(w) != 0 {
		t.Fatalf("handler errors must not be WARN: %q", w)
	}
}

// While Redis is unreachable, the read error is logged once per interval, not once per second.
func TestRedisErrorsRateLimited(t *testing.T) {
	rec := &recLogger{}
	cons := Consumer{
		Service: "svc-r", Logger: rec,
		lim: &consumerLimits{},
	}
	for i := 0; i < 20; i++ {
		cons.warnLimited(&cons.lim.read, "svcstream: read failed, retrying in 1s", errors.New("dial tcp 192.0.2.1:6379: connect: connection refused"))
	}
	w := rec.find("WARN")
	if len(w) != 1 || !strings.Contains(w[0], "service=svc-r") || !strings.Contains(w[0], "suppressed=0") {
		t.Fatalf("lines = %q", w)
	}
}
