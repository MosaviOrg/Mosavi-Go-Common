package relay

import (
	"context"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

func TestQueryEventsAcrossRelaysWithDedup(t *testing.T) {
	m1 := newMockRelay()
	defer m1.close()
	m2 := newMockRelay()
	defer m2.close()

	// Both relays store the same event (same ID); after aggregation it should be deduplicated to 1
	ev := signedEvent(t, 0, `{"name":"alice","picture":"https://example.com/a.png"}`, testPriv)
	m1.seed(&ev)
	m2.seed(&ev)

	c := New(
		WithRelays([]string{m1.publicURL(), m2.publicURL()}),
	)
	defer c.Close(t.Context())

	events, err := c.QueryEvents(context.Background(), nostr.Filter{
		Kinds:   []int{0},
		Authors: []string{ev.PubKey},
	})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("dedup failed: got %d events, want 1", len(events))
	}
	if events[0].ID != ev.ID {
		t.Fatalf("unexpected event ID")
	}
}

func TestQueryEventsBatchAuthors(t *testing.T) {
	m := newMockRelay()
	defer m.close()

	const priv2 = "0000000000000000000000000000000000000000000000000000000000000002"
	const priv3 = "0000000000000000000000000000000000000000000000000000000000000003"

	ev1 := signedEvent(t, 0, `{"name":"alice"}`, testPriv)
	ev2 := signedEvent(t, 0, `{"name":"bob"}`, priv2)
	ev3 := signedEvent(t, 0, `{"name":"carol"}`, priv3)
	m.seed(&ev1, &ev2, &ev3)

	c := New(WithRelays([]string{m.publicURL()}))
	defer c.Close(t.Context())

	events, err := c.QueryEvents(context.Background(), nostr.Filter{
		Kinds:   []int{0},
		Authors: []string{ev1.PubKey, ev2.PubKey, ev3.PubKey},
	})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("want 3 events (batch authors), got %d", len(events))
	}
}

func TestQueryEventsNoRelaysReturnsError(t *testing.T) {
	c := New()
	defer c.Close(t.Context())
	if _, err := c.QueryEvents(context.Background(), nostr.Filter{}); err != errEmptyRelays {
		t.Fatalf("want errEmptyRelays, got %v", err)
	}
}

func TestQueryEventsAllRelaysFailReturnsEmpty(t *testing.T) {
	bad1 := newMockRelay()
	bad1.rejectConnect = true
	defer bad1.close()
	bad2 := newMockRelay()
	bad2.rejectConnect = true
	defer bad2.close()

	c := New(
		WithRelays([]string{bad1.publicURL(), bad2.publicURL()}),
		WithTimeout(300*time.Millisecond),
	)
	defer c.Close(t.Context())

	events, err := c.QueryEvents(context.Background(), nostr.Filter{Kinds: []int{0}})
	if err != nil {
		t.Fatalf("expected nil err on all-fail (degraded), got %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("expected 0 events on all-fail, got %d", len(events))
	}
}

func TestQueryEventsPartialFailStillReturnsGood(t *testing.T) {
	good := newMockRelay()
	defer good.close()
	bad := newMockRelay()
	bad.rejectConnect = true
	defer bad.close()

	ev := signedEvent(t, 0, `{"name":"alice"}`, testPriv)
	good.seed(&ev)

	c := New(
		WithRelays([]string{good.publicURL(), bad.publicURL()}),
		WithTimeout(300*time.Millisecond),
	)
	defer c.Close(t.Context())

	events, err := c.QueryEvents(context.Background(), nostr.Filter{
		Kinds:   []int{0},
		Authors: []string{ev.PubKey},
	})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(events) != 1 || events[0].ID != ev.ID {
		t.Fatalf("partial-fail recovery failed: %d events", len(events))
	}
}
