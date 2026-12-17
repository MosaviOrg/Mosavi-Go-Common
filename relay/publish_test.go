package relay

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

func TestPublishSyncSucceedsAllRelays(t *testing.T) {
	m1 := newMockRelay()
	defer m1.close()
	m2 := newMockRelay()
	defer m2.close()

	c := New(
		WithRelays([]string{m1.publicURL(), m2.publicURL()}),
		WithSignKey(testPriv),
	)
	defer c.Close(t.Context())

	ev := signedEvent(t, 1, "broadcast", testPriv)
	results := c.Publish(context.Background(), ev)
	if len(results) != 2 {
		t.Fatalf("want 2 results, got %d", len(results))
	}
	for _, r := range results {
		if !r.Success {
			t.Fatalf("relay %s failed: %v", r.RelayURL, r.Error)
		}
	}
	if got := len(m1.snapshot()); got != 1 {
		t.Fatalf("m1 stored %d events, want 1", got)
	}
	if got := len(m2.snapshot()); got != 1 {
		t.Fatalf("m2 stored %d events, want 1", got)
	}
}

func TestPublishUnsignedAutoSignWithKey(t *testing.T) {
	m := newMockRelay()
	defer m.close()

	c := New(
		WithRelays([]string{m.publicURL()}),
		WithSignKey(testPriv),
	)
	defer c.Close(t.Context())

	// Note: explicitly build an unsigned event
	pub, _ := nostr.GetPublicKey(testPriv)
	ev := nostr.Event{
		PubKey:    pub,
		Kind:      1,
		Content:   "unsigned",
		CreatedAt: nostr.Now(),
		Tags:      nostr.Tags{},
	}
	results := c.Publish(context.Background(), ev)
	if len(results) != 1 || !results[0].Success {
		t.Fatalf("publish failed: %+v", results)
	}
	stored := m.snapshot()
	if len(stored) != 1 {
		t.Fatalf("expected 1 stored event, got %d", len(stored))
	}
	if stored[0].Sig == "" {
		t.Fatalf("stored event missing Sig (auto sign expected)")
	}
}

func TestPublishUnsignedNoKeyReturnsError(t *testing.T) {
	c := New(WithRelays([]string{"ws://unused"}))
	defer c.Close(t.Context())

	pub, _ := nostr.GetPublicKey(testPriv)
	ev := nostr.Event{PubKey: pub, Kind: 1, Content: "x", CreatedAt: nostr.Now()}
	results := c.Publish(context.Background(), ev)
	if len(results) != 1 || results[0].Success || results[0].Error == nil {
		t.Fatalf("expected single failure result, got %+v", results)
	}
}

func TestPublishNoRelaysReturnsSingleError(t *testing.T) {
	c := New(WithSignKey(testPriv))
	defer c.Close(t.Context())

	ev := signedEvent(t, 1, "x", testPriv)
	results := c.Publish(context.Background(), ev)
	if len(results) != 1 || results[0].Success || results[0].Error != errEmptyRelays {
		t.Fatalf("want single errEmptyRelays, got %+v", results)
	}
}

func TestPublishOneRelayFailsOthersSucceed(t *testing.T) {
	good := newMockRelay()
	defer good.close()
	bad := newMockRelay()
	bad.rejectConnect = true
	defer bad.close()

	c := New(
		WithRelays([]string{good.publicURL(), bad.publicURL()}),
		WithSignKey(testPriv),
		WithTimeout(time.Second),
	)
	defer c.Close(t.Context())

	ev := signedEvent(t, 1, "mixed", testPriv)
	results := c.Publish(context.Background(), ev)
	if len(results) != 2 {
		t.Fatalf("want 2 results, got %d", len(results))
	}
	var okCount, failCount int
	for _, r := range results {
		if r.Success {
			okCount++
		} else {
			failCount++
		}
	}
	if okCount != 1 || failCount != 1 {
		t.Fatalf("want 1 ok + 1 fail, got %d/%d", okCount, failCount)
	}
	if got := len(good.snapshot()); got != 1 {
		t.Fatalf("good relay stored %d, want 1", got)
	}
}

func TestPublishManyAggregatesPerRelayResults(t *testing.T) {
	m1 := newMockRelay()
	defer m1.close()
	m2 := newMockRelay()
	defer m2.close()

	c := New(
		WithRelays([]string{m1.publicURL(), m2.publicURL()}),
		WithSignKey(testPriv),
	)
	defer c.Close(t.Context())

	ev1 := signedEvent(t, 1, "a", testPriv)
	ev2 := signedEvent(t, 1, "b", testPriv)
	results := c.PublishMany(context.Background(), []nostr.Event{ev1, ev2})
	// 2 events * 2 relays = 4 results
	if len(results) != 4 {
		t.Fatalf("want 4 results, got %d", len(results))
	}
	if len(m1.snapshot()) != 2 || len(m2.snapshot()) != 2 {
		t.Fatalf("each relay should have 2 events: m1=%d m2=%d", len(m1.snapshot()), len(m2.snapshot()))
	}
}

func TestPublishAsyncBlocksUntilEnqueued(t *testing.T) {
	m := newMockRelay()
	defer m.close()

	c := New(
		WithRelays([]string{m.publicURL()}),
		WithSignKey(testPriv),
		WithConcurrency(1),
		WithQueueSize(1),
	)
	defer c.Close(t.Context())

	ev := signedEvent(t, 1, "async", testPriv)
	if !c.PublishAsync(context.Background(), ev) {
		t.Fatalf("first enqueue failed")
	}

	// Give the worker some time to process, then check the store
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(m.snapshot()) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(m.snapshot()) == 0 {
		t.Fatalf("async publish did not reach relay")
	}
}

func TestPublishAsyncNonBlockingReturnsFalseWhenQueueFull(t *testing.T) {
	m := newMockRelay()
	hold := make(chan struct{})
	m.onEvent = func(ev *nostr.Event) error {
		<-hold
		return nil
	}
	defer m.close()
	defer close(hold)

	c := New(
		WithRelays([]string{m.publicURL()}),
		WithSignKey(testPriv),
		WithConcurrency(1),
		WithQueueSize(1),
		WithNonBlocking(true),
	)
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_ = c.Close(closeCtx)
	}()

	ev := signedEvent(t, 1, "n1", testPriv)
	first := c.PublishAsync(context.Background(), ev)
	if !first {
		t.Fatalf("first enqueue should succeed")
	}

	// Wait for the worker to take the first job
	time.Sleep(50 * time.Millisecond)

	// Push two more to fill the queue + trigger the NonBlocking rejection
	c.PublishAsync(context.Background(), ev)
	gotFalse := false
	for i := 0; i < 5; i++ {
		if !c.PublishAsync(context.Background(), ev) {
			gotFalse = true
			break
		}
	}
	if !gotFalse {
		t.Fatalf("NonBlocking PublishAsync never returned false even when queue full")
	}
}

func TestPublishAsyncBlockingRespectsCtxCancel(t *testing.T) {
	m := newMockRelay()
	hold := make(chan struct{})
	m.onEvent = func(ev *nostr.Event) error {
		<-hold
		return nil
	}
	defer m.close()
	defer close(hold)

	c := New(
		WithRelays([]string{m.publicURL()}),
		WithSignKey(testPriv),
		WithConcurrency(1),
		WithQueueSize(1),
	)
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_ = c.Close(closeCtx)
	}()

	ev := signedEvent(t, 1, "blk", testPriv)
	// First enqueue (taken by the worker), second enqueue (fills the queue), the third blocks
	c.PublishAsync(context.Background(), ev)
	time.Sleep(30 * time.Millisecond)
	c.PublishAsync(context.Background(), ev)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if c.PublishAsync(ctx, ev) {
		t.Fatalf("blocking PublishAsync should fail when ctx canceled with full queue")
	}
}

func TestOnFailureCalledOnAsyncRelayFailure(t *testing.T) {
	bad := newMockRelay()
	bad.rejectConnect = true
	defer bad.close()

	var calls int64
	c := New(
		WithRelays([]string{bad.publicURL()}),
		WithSignKey(testPriv),
		WithConcurrency(1),
		WithTimeout(300*time.Millisecond),
		WithOnFailure(func(err error) {
			atomic.AddInt64(&calls, 1)
		}),
	)

	ev := signedEvent(t, 1, "async-fail", testPriv)
	if !c.PublishAsync(context.Background(), ev) {
		t.Fatalf("enqueue failed")
	}

	closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = c.Close(closeCtx)

	if atomic.LoadInt64(&calls) == 0 {
		t.Fatalf("OnFailure not invoked")
	}
}

func TestPublishLogsOkOnSuccess(t *testing.T) {
	m := newMockRelay()
	defer m.close()

	logger := &recordedLogger{}
	c := New(
		WithRelays([]string{m.publicURL()}),
		WithSignKey(testPriv),
		WithLogger(logger),
	)
	defer c.Close(t.Context())

	ev := signedEvent(t, 1, "log-check", testPriv)
	c.Publish(context.Background(), ev)

	hits := logger.findByMsg("relay: publish ok")
	if len(hits) != 1 {
		t.Fatalf("want 1 'relay: publish ok' log, got %d", len(hits))
	}
	if hits[0].level != "debug" {
		t.Fatalf("'relay: publish ok' is per event and relay: want debug, got %s", hits[0].level)
	}
}

// Make sure sync is used (the code already uses sync.Mutex / sync.WaitGroup)
var _ = sync.Mutex{}
