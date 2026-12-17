package relay

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

func TestNewAndCloseIdempotent(t *testing.T) {
	c := New(WithConcurrency(2))
	if err := c.Close(t.Context()); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := c.Close(t.Context()); err != nil {
		t.Fatalf("second Close (idempotent): %v", err)
	}
}

func TestCloseWaitsForInflight(t *testing.T) {
	m := newMockRelay()
	defer m.close()

	var (
		mu       sync.Mutex
		recvHook bool
	)
	m.onEvent = func(ev *nostr.Event) error {
		// Make the worker pause before the OK comes back so that Close has something to wait for
		time.Sleep(40 * time.Millisecond)
		mu.Lock()
		recvHook = true
		mu.Unlock()
		return nil
	}

	c := New(
		WithRelays([]string{m.publicURL()}),
		WithSignKey(testPriv),
		WithConcurrency(2),
		WithQueueSize(8),
	)

	ev := signedEvent(t, 1, "hello", testPriv)
	if !c.PublishAsync(context.Background(), ev) {
		t.Fatalf("enqueue failed")
	}

	closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.Close(closeCtx); err != nil {
		t.Fatalf("Close: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if !recvHook {
		t.Fatalf("Close did not wait for in-flight handler")
	}
}

func TestCloseDeadlineReturnsCtxErr(t *testing.T) {
	m := newMockRelay()
	defer m.close()

	hold := make(chan struct{})
	m.onEvent = func(ev *nostr.Event) error {
		<-hold // never returns; simulates a stuck worker
		return nil
	}

	c := New(
		WithRelays([]string{m.publicURL()}),
		WithSignKey(testPriv),
		WithConcurrency(1),
	)

	ev := signedEvent(t, 1, "hello", testPriv)
	c.PublishAsync(context.Background(), ev)

	closeCtx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if err := c.Close(closeCtx); err == nil {
		t.Fatalf("expected ctx deadline err")
	}
	close(hold)
}

func TestPublishAsyncRejectedAfterClose(t *testing.T) {
	c := New(WithRelays([]string{"ws://unused"}))
	_ = c.Close(t.Context())

	ev := signedEvent(t, 1, "x", testPriv)
	if c.PublishAsync(context.Background(), ev) {
		t.Fatalf("PublishAsync after Close should return false")
	}
}

// TestPublishAsyncCloseRace: highly concurrent PublishAsync + Close must not panic
//
// Reproduction path: after closed.Load() returns false in PublishAsync and before the send, another
// goroutine gets in first with Close (closed=true + close(queue)), and this method sends on the closed
// channel and panics. The recover safety net should return false instead of crashing.
//
// Running it with `go test -race -run TestPublishAsyncCloseRace` is recommended; in the default mode
// it only guarantees "no panic", and only the race detector can verify memory visibility.
func TestPublishAsyncCloseRace(t *testing.T) {
	for iter := 0; iter < 50; iter++ {
		c := New(
			WithRelays([]string{"ws://unused.invalid"}),
			WithSignKey(testPriv),
			WithConcurrency(2),
			WithQueueSize(4),
			WithNonBlocking(true),
		)
		ev := signedEvent(t, 1, "race", testPriv)

		// A group of producers enqueue at high speed while one goroutine triggers Close;
		// the closer joins wg as well to avoid goroutines leaking across iterations (workers of the previous round still stuck in
		// the RelayConnect timeout would pile up hundreds of Clients in the background and waste resources).
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < 20; j++ {
					_ = c.PublishAsync(context.Background(), ev)
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			closeCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			_ = c.Close(closeCtx)
		}()
		wg.Wait()
		// Not panicking means pass (-race mode additionally verifies memory visibility)
	}
}
