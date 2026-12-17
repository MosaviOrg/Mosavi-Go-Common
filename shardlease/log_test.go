package shardlease

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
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

// A failing handler is Debug per attempt; the dead-letter that loses the message is an ERROR.
func TestDeadLetterIsErrorAndRetriesAreDebug(t *testing.T) {
	ctx := context.Background()
	pfx := uniq("t:poisonlog")
	if err := EnsureStreams(ctx, rdb, pfx, "g", 1); err != nil {
		t.Fatal(err)
	}
	stream := StreamName(pfx, 0)
	_, _ = rdb.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"seq": "bad"}}).Result()
	rec := &recLogger{}
	var drops atomic.Int32
	cctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ConsumeShard(cctx, 0, ConsumeConfig{
			Client: rdb, Prefix: pfx, Group: "g", Consumer: "A",
			Grace: 50 * time.Millisecond, Block: 100 * time.Millisecond,
			RetryEvery: 150 * time.Millisecond, RetryMax: 2,
			Handle: func(context.Context, Message) error { return errors.New("poison") },
			OnDrop: func(Message) { drops.Add(1) },
			Logger: rec,
			Logf:   func(string, ...any) { t.Error("Logf must not be used when Logger is set") },
		})
	}()
	waitUntil(t, 8*time.Second, func() bool { return drops.Load() == 1 }, "poison entry must be dead-lettered")
	cancel()
	<-done
	if dead := rec.find("ERROR shardlease: entry dead-lettered"); len(dead) != 1 || !strings.Contains(dead[0], "deliveries=3") {
		t.Fatalf("dead-letter lines = %q", dead)
	}
	if dbg := rec.find("DEBUG shardlease: handle failed"); len(dbg) < 2 {
		t.Fatalf("retry lines = %q, want at least 2 DEBUG", dbg)
	}
	if w := rec.find("WARN"); len(w) != 0 {
		t.Fatalf("unexpected WARN lines: %q", w)
	}
}

// Claimed / yielded are Info; the corrected RenewEvery is a Warn; Redis errors are rate-limited.
func TestManagerLevels(t *testing.T) {
	rec := &recLogger{}
	m, err := NewManager(Config{
		Client: rdb, Prefix: uniq("t:mlog"), Group: "g", Shards: 2, Handler: nopHandler{},
		LeaseTTL: 10 * time.Second, RenewEvery: 9 * time.Second, Logger: rec,
	})
	if err != nil {
		t.Fatal(err)
	}
	if w := rec.find("WARN shardlease: RenewEvery too close"); len(w) != 1 {
		t.Fatalf("clamp lines = %q", rec.lines)
	}
	m.tick(context.Background())
	if got := rec.find("INFO shardlease: shard claimed"); len(got) != 2 {
		t.Fatalf("claim lines = %q", rec.lines)
	}
	for i := 0; i < 10; i++ {
		m.fail(errors.New("connection refused"))
	}
	if got := rec.find("WARN shardlease: redis error"); len(got) != 1 {
		t.Fatalf("redis error lines = %q, want 1 (rate-limited)", got)
	}
	m.fail(context.Canceled)
	if got := rec.find("WARN shardlease: redis error"); len(got) != 1 {
		t.Fatalf("cancellation must not be logged: %q", got)
	}
}
