package switchboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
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
func (r *recLogger) count(prefix string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, l := range r.lines {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

func newLoggedClient(t *testing.T) (*Client, *recLogger) {
	t.Helper()
	rec := &recLogger{}
	c, err := New(Config{Category: "channel-chat", InstanceID: "i1", Redis: RedisConfig{Addr: "127.0.0.1:1"}, Logger: rec})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.rdb.Close() })
	return c, rec
}

// Retries are Debug per message; generic handler errors add one rate-limited Warn; a panic is an Error with the stack.
func TestDispatchLogLevels(t *testing.T) {
	c, rec := newLoggedClient(t)
	presence := []byte(`{"type":"presence","event":"online","pubkey":"p1"}`)
	h := func(err error) Handler {
		return Handler{OnPresence: func(context.Context, PresenceEvent) error { return err }}
	}
	for i := 0; i < 5; i++ {
		c.dispatchOne(context.Background(), presence, h(errors.New("db down")))
		c.dispatchOne(context.Background(), presence, h(&RetryableError{Err: errors.New("busy")}))
		c.dispatchOne(context.Background(), presence, h(ErrDrop))
	}
	if n := rec.count("WARN switchboard: handler errors"); n != 1 {
		t.Fatalf("aggregated warn lines = %d, want 1: %q", n, rec.lines)
	}
	if n := rec.count("DEBUG"); n != 15 {
		t.Fatalf("debug lines = %d, want 15: %q", n, rec.lines)
	}
	c.dispatchOne(context.Background(), presence, Handler{OnPresence: func(context.Context, PresenceEvent) error { panic("boom") }})
	rec.mu.Lock()
	last := rec.lines[len(rec.lines)-1]
	rec.mu.Unlock()
	if !strings.HasPrefix(last, "ERROR switchboard: handler panic recovered") || !strings.Contains(last, "panic=boom") ||
		!strings.Contains(last, "stack=goroutine") {
		t.Fatalf("panic line = %q", last)
	}
}

// A Broadcast whose recipients all fail writes one Warn with the counts, not one line per pubkey above Debug.
func TestBroadcastFailuresAggregated(t *testing.T) {
	c, rec := newLoggedClient(t)
	pks := []string{"aaaa1111aaaa1111", "bbbb2222bbbb2222", "cccc3333cccc3333"}
	err := c.Broadcast(context.Background(), pks, func(string) (json.RawMessage, string, error) {
		return nil, "", errors.New("encrypt failed")
	})
	if err == nil {
		t.Fatal("Broadcast should fail when every pubkey fails")
	}
	if n := rec.count("WARN switchboard: broadcast incomplete"); n != 1 {
		t.Fatalf("aggregated lines = %d: %q", n, rec.lines)
	}
	if n := rec.count("DEBUG switchboard: payloadFn failed"); n != 3 {
		t.Fatalf("per-pubkey debug lines = %d: %q", n, rec.lines)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, l := range rec.lines {
		if strings.Contains(l, "aaaa1111aaaa1111") {
			t.Fatalf("full pubkey in log line: %q", l)
		}
	}
}

// A panicking payloadFn is recovered in the worker and logged at Error with the stack.
func TestBroadcastWorkerPanicLoggedWithStack(t *testing.T) {
	c, rec := newLoggedClient(t)
	_ = c.Broadcast(context.Background(), []string{"aaaa1111aaaa1111"}, func(string) (json.RawMessage, string, error) {
		panic("payload bug")
	})
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.lines) != 1 || !strings.HasPrefix(rec.lines[0], "ERROR switchboard: broadcast worker panic recovered") ||
		!strings.Contains(rec.lines[0], "panic=payload bug") || !strings.Contains(rec.lines[0], "stack=goroutine") {
		t.Fatalf("lines = %q", rec.lines)
	}
}
