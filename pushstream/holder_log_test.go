package pushstream

import (
	"context"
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

// While Redis is unreachable every flush fails: onError sees each failure, the log gets one rate-limited Warn without
// the Redis address.
func TestRegistryFailureLoggedOnceRateLimited(t *testing.T) {
	c := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 50 * time.Millisecond, MaxRetries: -1})
	defer c.Close()
	fails := 0
	r := NewRegistry(c, "holder-1", time.Second, func(string) bool { return true }, func(error) { fails++ })
	rec := &recLogger{}
	r.SetLogger(rec)
	mine := map[string]struct{}{}
	for i := 0; i < 3; i++ {
		r.Touch("ab12")
		r.flush(context.Background(), mine, false)
	}
	if fails != 3 {
		t.Fatalf("onError calls = %d, want 3", fails)
	}
	if len(rec.lines) != 1 || !strings.HasPrefix(rec.lines[0], "WARN pushstream: registry update failed") ||
		strings.Contains(rec.lines[0], "127.0.0.1:1") {
		t.Fatalf("lines = %q", rec.lines)
	}
}
