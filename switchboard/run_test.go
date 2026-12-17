package switchboard

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/svcstream"
)

// Run registers the category in svcstream, reads the service stream and hands the messages to Handler; Stop ends Run.
func TestRunConsumesServiceStream(t *testing.T) {
	addr := startRedis(t)
	c, err := New(Config{Category: "channel-chat", InstanceID: "i1", Redis: RedisConfig{Addr: addr}})
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan PresenceEvent, 1)
	done := make(chan error, 1)
	go func() {
		done <- c.Run(context.Background(), Handler{OnPresence: func(_ context.Context, ev PresenceEvent) error {
			got <- ev
			return nil
		}})
	}()
	rdb := c.rdb
	for deadline := time.Now().Add(5 * time.Second); rdb.HGet(context.Background(), svcstream.RoutesKey, "channel-chat").Val() != "channel-chat"; {
		if time.Now().After(deadline) {
			t.Fatal("svcstream route not registered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := svcstream.Publish(context.Background(), rdb, "channel-chat", []byte(`{"type":"presence","event":"online","pubkey":"p1"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-got:
		if ev.Event != "online" || ev.Pubkey != "p1" {
			t.Fatalf("presence = %+v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("presence not delivered")
	}
	if err := c.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-done
}

// Run refuses to start once Stop has been called.
func TestRunAfterStop(t *testing.T) {
	c, err := New(Config{Category: "channel-chat", InstanceID: "i1", Redis: RedisConfig{Addr: "127.0.0.1:1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.Run(context.Background(), Handler{}); err == nil {
		t.Fatal("Run after Stop should fail")
	}
}

// dispatchOne acknowledges successes, drops and unusable messages, and leaves retries, other errors and panics for retry.
func TestDispatchOne(t *testing.T) {
	c, err := New(Config{Category: "channel-chat", InstanceID: "i1", Redis: RedisConfig{Addr: "127.0.0.1:1"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.rdb.Close() })
	presence := []byte(`{"type":"presence","event":"online","pubkey":"p1"}`)
	returns := func(err error) Handler {
		return Handler{OnPresence: func(context.Context, PresenceEvent) error { return err }}
	}
	panics := Handler{OnPresence: func(context.Context, PresenceEvent) error { panic("boom") }}
	for _, tc := range []struct {
		name    string
		body    []byte
		handler Handler
		want    bool
	}{
		{"success", presence, returns(nil), true},
		{"ErrDrop", presence, returns(ErrDrop), true},
		{"PermanentError", presence, returns(&PermanentError{Err: errors.New("bad")}), true},
		{"ErrRetry", presence, returns(ErrRetry), false},
		{"RetryableError", presence, returns(&RetryableError{Err: errors.New("busy")}), false},
		{"other error", presence, returns(errors.New("boom")), false},
		{"panic", presence, panics, false},
		{"no callback", presence, Handler{}, true},
		{"invalid JSON", []byte(`{`), returns(nil), true},
		{"unknown type", []byte(`{"type":"other"}`), returns(errors.New("not called")), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.dispatchOne(context.Background(), tc.body, tc.handler); got != tc.want {
				t.Errorf("dispatchOne = %v, want %v", got, tc.want)
			}
		})
	}
}
