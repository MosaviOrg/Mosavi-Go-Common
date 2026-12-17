package svcstream

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// Once the registration and alive marker are in place, published messages are handed to Handle in order and all acknowledged; both categories point to the same service.
func TestConsumeRoundTrip(t *testing.T) {
	c := startRedis(t)
	got := make(chan string, 8)
	stop := runConsumer(t, Consumer{
		Client: c, Service: "svc-a", Categories: []string{"cat1", "pre-cat1"}, Name: "i1",
		Handle: func(_ context.Context, p []byte) error { got <- string(p); return nil },
	})
	defer stop()
	waitRoute(t, c, "cat1", "svc-a")

	routes, alive, err := Lookup(context.Background(), c)
	if err != nil || routes["pre-cat1"] != "svc-a" || !alive["svc-a"] {
		t.Fatalf("Lookup = %v %v %v", routes, alive, err)
	}
	for i := range 3 {
		if err := Publish(context.Background(), c, "svc-a", []byte(fmt.Sprintf(`{"n":%d}`, i))); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 3 {
		if p := recv(t, got); p != fmt.Sprintf(`{"n":%d}`, i) {
			t.Fatalf("message %d = %s", i, p)
		}
	}
	waitPending(t, c, "svc-a", 0)
}

// An entry whose processing failed is taken over and retried once idle for longer than reclaim, and acknowledged after it succeeds.
func TestReclaimRetriesFailed(t *testing.T) {
	c := startRedis(t)
	var mu sync.Mutex
	calls := 0
	done := make(chan struct{})
	stop := runConsumer(t, Consumer{
		Client: c, Service: "svc-b", Categories: []string{"cat"}, Name: "i1", reclaim: 200 * time.Millisecond,
		Handle: func(context.Context, []byte) error {
			mu.Lock()
			defer mu.Unlock()
			if calls++; calls == 1 {
				return errors.New("boom")
			}
			close(done)
			return nil
		},
	})
	defer stop()
	waitRoute(t, c, "cat", "svc-b")
	if err := Publish(context.Background(), c, "svc-b", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("failed entry was not retried")
	}
	waitPending(t, c, "svc-b", 0)
}

// Entries older than maxAge are not handed to Handle and are acknowledged right away; publishing to a service whose consumer has not created the group returns an error.
func TestStaleDroppedAndUnprovisioned(t *testing.T) {
	c := startRedis(t)
	ctx := context.Background()
	if err := Publish(ctx, c, "nobody", []byte(`{}`)); err == nil {
		t.Fatal("publish to unprovisioned stream succeeded")
	}
	called := make(chan string, 1)
	stop := runConsumer(t, Consumer{
		Client: c, Service: "svc-c", Categories: []string{"cat"}, Name: "i1", reclaim: 200 * time.Millisecond,
		Handle: func(_ context.Context, p []byte) error { called <- string(p); return nil },
	})
	defer stop()
	waitRoute(t, c, "cat", "svc-c")
	// An entry whose ID timestamp is 1ms (the stream is empty when the group is created, so it can be written): once read it is not handed to Handle and is acknowledged right away; later new entries are processed as usual
	if err := c.XAdd(ctx, &redis.XAddArgs{Stream: StreamKey("svc-c"), ID: "1-1", Values: map[string]any{"payload": "old"}}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := Publish(ctx, c, "svc-c", []byte("new")); err != nil {
		t.Fatal(err)
	}
	if p := recv(t, called); p != "new" {
		t.Fatalf("handled %q, want only the fresh entry", p)
	}
	waitPending(t, c, "svc-c", 0)
}

func runConsumer(t *testing.T, cons Consumer) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	cons.Logf = t.Logf
	go func() { defer close(done); _ = cons.Run(ctx) }()
	return func() { cancel(); <-done }
}

func waitRoute(t *testing.T, c *redis.Client, category, service string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); c.HGet(context.Background(), RoutesKey, category).Val() != service; {
		if time.Now().After(deadline) {
			t.Fatalf("route %s not registered", category)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitPending(t *testing.T, c *redis.Client, service string, want int64) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; {
		p, err := c.XPending(context.Background(), StreamKey(service), Group).Result()
		if err == nil && p.Count == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("pending = %+v, %v; want %d", p, err, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func recv(t *testing.T, ch chan string) string {
	t.Helper()
	select {
	case p := <-ch:
		return p
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
		return ""
	}
}

// startRedis starts a throwaway redis-server; the test is skipped when none is installed locally (other tests in the package are unaffected).
func startRedis(t *testing.T) *redis.Client {
	t.Helper()
	path, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("redis-server not found")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cmd := exec.Command(path, "--port", fmt.Sprint(port), "--save", "", "--appendonly", "no")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	c := redis.NewClient(&redis.Options{Addr: fmt.Sprintf("127.0.0.1:%d", port)})
	t.Cleanup(func() { _ = c.Close() })
	for deadline := time.Now().Add(5 * time.Second); c.Ping(context.Background()).Err() != nil; {
		if time.Now().After(deadline) {
			t.Fatal("redis-server did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return c
}

// A payload above MaxPayloadBytes is refused before anything is written.
func TestPublishRefusesOversizedPayload(t *testing.T) {
	c := startRedis(t)
	ctx := context.Background()
	if err := c.XGroupCreateMkStream(ctx, StreamKey("big"), Group, "$").Err(); err != nil {
		t.Fatal(err)
	}
	if err := Publish(ctx, c, "big", make([]byte, MaxPayloadBytes+1)); !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("err = %v, want ErrPayloadTooLarge", err)
	}
	if n := c.XLen(ctx, StreamKey("big")).Val(); n != 0 {
		t.Fatalf("%d entries written", n)
	}
	if err := Publish(ctx, c, "big", []byte(`{"ok":true}`)); err != nil {
		t.Fatalf("a normal payload: %v", err)
	}
}
