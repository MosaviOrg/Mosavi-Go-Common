package relay

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

func withConnect(t *testing.T, fn func(ctx context.Context, url string, opts ...nostr.RelayOption) (*nostr.Relay, error)) {
	t.Helper()
	prev := connectRelay
	connectRelay = fn
	t.Cleanup(func() { connectRelay = prev })
}

func attr(e logEntry, key string) string {
	for i := 0; i+1 < len(e.attrs); i += 2 {
		if e.attrs[i] == key {
			return fmt.Sprint(e.attrs[i+1])
		}
	}
	return ""
}

// A panic while publishing to one relay becomes a failed result and one Error line with the stack.
func TestPublishPanicLoggedWithStack(t *testing.T) {
	withConnect(t, func(context.Context, string, ...nostr.RelayOption) (*nostr.Relay, error) { panic("relay lib bug") })
	logger := &recordedLogger{}
	c := New(WithRelays([]string{"wss://relay.example.com/?token=abc"}), WithSignKey(testPriv), WithLogger(logger))
	defer c.Close(t.Context())
	res := c.Publish(context.Background(), signedEvent(t, 1, "x", testPriv))
	if len(res) != 1 || res[0].Success || res[0].Error == nil {
		t.Fatalf("results = %+v", res)
	}
	hits := logger.findByMsg("relay: publish panic recovered")
	if len(hits) != 1 || hits[0].level != "error" || !strings.HasPrefix(attr(hits[0], "stack"), "goroutine") {
		t.Fatalf("panic lines = %+v", logger.snapshot())
	}
	if u := attr(hits[0], "url"); u != "wss://relay.example.com" {
		t.Fatalf("url attr = %q, want scheme and host only", u)
	}
}

// A panic in a query goroutine is recovered and logged at Error with the stack; the query still returns.
func TestQueryPanicLoggedWithStack(t *testing.T) {
	withConnect(t, func(context.Context, string, ...nostr.RelayOption) (*nostr.Relay, error) { panic("relay lib bug") })
	logger := &recordedLogger{}
	c := New(WithRelays([]string{"wss://a.example.com"}), WithLogger(logger))
	defer c.Close(t.Context())
	if _, err := c.QueryEvents(context.Background(), nostr.Filter{Kinds: []int{0}}); err != nil {
		t.Fatalf("QueryEvents err = %v", err)
	}
	hits := logger.findByMsg("relay: query panic recovered")
	if len(hits) != 1 || hits[0].level != "error" || !strings.HasPrefix(attr(hits[0], "stack"), "goroutine") {
		t.Fatalf("panic lines = %+v", logger.snapshot())
	}
}

// Per-relay query failures are Debug; when no relay answers, one rate-limited Warn says so.
func TestQueryAllRelaysFailedWarnsOnce(t *testing.T) {
	withConnect(t, func(context.Context, string, ...nostr.RelayOption) (*nostr.Relay, error) {
		return nil, errors.New("connection refused")
	})
	logger := &recordedLogger{}
	c := New(WithRelays([]string{"wss://a.example.com", "wss://b.example.com"}), WithLogger(logger))
	defer c.Close(t.Context())
	for i := 0; i < 3; i++ {
		evs, err := c.QueryEvents(context.Background(), nostr.Filter{Kinds: []int{0}})
		if err != nil || len(evs) != 0 {
			t.Fatalf("QueryEvents = %v, %v; want empty and nil (unchanged contract)", evs, err)
		}
	}
	if n := len(logger.findByMsg("relay: connect failed")); n != 6 {
		t.Fatalf("per-relay debug lines = %d, want 6", n)
	}
	warns := logger.findByMsg("relay: query failed on every relay, returning no events")
	if len(warns) != 1 || warns[0].level != "warn" {
		t.Fatalf("warn lines = %+v", warns)
	}
	for _, e := range logger.snapshot() {
		if e.level == "info" || (e.level == "warn" && e.msg != warns[0].msg) {
			t.Fatalf("unexpected line %+v", e)
		}
	}
}

// Without OnFailure, asynchronous failures are reported as one rate-limited Warn per event.
func TestAsyncFailureWarnsWithoutHook(t *testing.T) {
	withConnect(t, func(context.Context, string, ...nostr.RelayOption) (*nostr.Relay, error) {
		return nil, errors.New("connection refused")
	})
	logger := &recordedLogger{}
	c := New(WithRelays([]string{"wss://a.example.com"}), WithSignKey(testPriv), WithLogger(logger))
	for i := 0; i < 3; i++ {
		if !c.PublishAsync(context.Background(), signedEvent(t, 1, fmt.Sprint("a", i), testPriv)) {
			t.Fatal("not enqueued")
		}
	}
	_ = c.Close(context.Background())
	warns := logger.findByMsg("relay: async publish failed")
	if len(warns) != 1 || warns[0].level != "warn" || attr(warns[0], "failed") != "1" {
		t.Fatalf("warn lines = %+v", warns)
	}
}

// The safety-net recover in PublishAsync (a send on a queue closed behind the closed flag) is logged at Error with the
// stack and reports enqueued=false instead of crashing the caller.
func TestPublishAsyncPanicLoggedWithStack(t *testing.T) {
	logger := &recordedLogger{}
	c := New(WithRelays([]string{"wss://a.example.com"}), WithLogger(logger))
	close(c.queue) // simulate a future refactor breaking the closeMu protocol; workers exit
	c.wg.Wait()
	if c.PublishAsync(context.Background(), nostr.Event{ID: "e1"}) {
		t.Fatal("PublishAsync reported enqueued on a closed queue")
	}
	hits := logger.findByMsg("relay: publish async panic recovered, event not enqueued")
	if len(hits) != 1 || hits[0].level != "error" || !strings.HasPrefix(attr(hits[0], "stack"), "goroutine") ||
		attr(hits[0], "event_id") != "e1" {
		t.Fatalf("lines = %+v", logger.snapshot())
	}
}

// go-nostr writes the full relay URL into its errors: neither log lines, the summary's first_err nor the returned
// PublishResult.Error may carry the token of a relay URL.
func TestRelayURLTokenNotLogged(t *testing.T) {
	const raw = "wss://relay.example.com/sub?token=SECRET123"
	withConnect(t, func(_ context.Context, url string, _ ...nostr.RelayOption) (*nostr.Relay, error) {
		return nil, fmt.Errorf("error opening websocket to '%s': %w", url, context.DeadlineExceeded)
	})
	logger := &recordedLogger{}
	c := New(WithRelays([]string{raw}), WithSignKey(testPriv), WithLogger(logger))
	defer c.Close(t.Context())
	if _, err := c.QueryEvents(context.Background(), nostr.Filter{Kinds: []int{0}}); err != nil {
		t.Fatal(err)
	}
	res := c.Publish(context.Background(), signedEvent(t, 1, "tok", testPriv))
	if len(res) != 1 || strings.Contains(res[0].Error.Error(), "SECRET123") {
		t.Fatalf("PublishResult.Error = %v", res[0].Error)
	}
	if !errors.Is(res[0].Error, context.DeadlineExceeded) {
		t.Fatalf("redacted error must still unwrap to the cause: %v", res[0].Error)
	}
	warns := logger.findByMsg("relay: query failed on every relay, returning no events")
	if len(warns) != 1 || !strings.Contains(attr(warns[0], "first_err"), "wss://relay.example.com") {
		t.Fatalf("warn = %+v", warns)
	}
	for _, e := range logger.snapshot() {
		if strings.Contains(fmt.Sprint(e.attrs...), "SECRET123") {
			t.Fatalf("token in log line %+v", e)
		}
	}
}

func TestRedactURL(t *testing.T) {
	base := errors.New("dial wss://r.example.com/x?t=1 failed")
	if got := redactURL(base, "wss://r.example.com/x?t=1", "wss://r.example.com"); got.Error() != "dial wss://r.example.com failed" ||
		!errors.Is(got, base) {
		t.Fatalf("redactURL = %v", got)
	}
	if redactURL(base, "wss://other", "wss://other") != base || redactURL(nil, "a", "b") != nil {
		t.Fatal("redactURL must leave other errors unchanged")
	}
}
