package relay

import (
	"errors"
	"testing"
	"time"
)

func TestOptionsAppliedAndDefaults(t *testing.T) {
	logger := &recordedLogger{}
	onFail := func(error) {}

	c := New(
		WithRelays([]string{"ws://r1", "ws://r2"}),
		WithSignKey("abc"),
		WithTimeout(2*time.Second),
		WithConcurrency(3),
		WithQueueSize(7),
		WithNonBlocking(true),
		WithOnFailure(onFail),
		WithLogger(logger),
	)
	defer c.Close(t.Context())

	if got := c.cfg.Relays; len(got) != 2 || got[0] != "ws://r1" {
		t.Fatalf("Relays not applied: %v", got)
	}
	if c.cfg.SignKey != "abc" {
		t.Fatalf("SignKey not applied: %q", c.cfg.SignKey)
	}
	if c.cfg.Timeout != 2*time.Second {
		t.Fatalf("Timeout not applied: %v", c.cfg.Timeout)
	}
	if c.cfg.Concurrency != 3 {
		t.Fatalf("Concurrency not applied: %d", c.cfg.Concurrency)
	}
	if c.cfg.QueueSize != 7 {
		t.Fatalf("QueueSize not applied: %d", c.cfg.QueueSize)
	}
	if !c.cfg.NonBlocking {
		t.Fatalf("NonBlocking not applied")
	}
	if c.cfg.OnFailure == nil {
		t.Fatalf("OnFailure not applied")
	}
	if c.cfg.Logger != logger {
		t.Fatalf("Logger not applied")
	}
}

func TestDefaultsWhenZeroOrNil(t *testing.T) {
	c := New() // all defaults
	defer c.Close(t.Context())

	if c.cfg.Timeout != defaultTimeout {
		t.Fatalf("Timeout default: want %v got %v", defaultTimeout, c.cfg.Timeout)
	}
	if c.cfg.Concurrency != defaultConcurrency {
		t.Fatalf("Concurrency default: want %d got %d", defaultConcurrency, c.cfg.Concurrency)
	}
	if c.cfg.QueueSize != defaultQueueSize {
		t.Fatalf("QueueSize default: want %d got %d", defaultQueueSize, c.cfg.QueueSize)
	}
	if _, ok := c.cfg.Logger.(noopLogger); !ok {
		t.Fatalf("Logger default: want noopLogger got %T", c.cfg.Logger)
	}
}

func TestZeroOrNegativeValuesFallbackToDefaults(t *testing.T) {
	c := New(
		WithTimeout(0),
		WithConcurrency(-1),
		WithQueueSize(-5),
	)
	defer c.Close(t.Context())

	if c.cfg.Timeout != defaultTimeout {
		t.Fatalf("Timeout zero fallback: %v", c.cfg.Timeout)
	}
	if c.cfg.Concurrency != defaultConcurrency {
		t.Fatalf("Concurrency negative fallback: %d", c.cfg.Concurrency)
	}
	if c.cfg.QueueSize != defaultQueueSize {
		t.Fatalf("QueueSize negative fallback: %d", c.cfg.QueueSize)
	}
}

func TestNoopLoggerNeverPanics(t *testing.T) {
	var l Logger = noopLogger{}
	l.Debug("a", "k", "v")
	l.Info("b")
	l.Warn("c", "x", 1)
	l.Error("d", "err", errors.New("x"))
}
