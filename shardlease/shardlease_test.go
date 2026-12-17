package shardlease

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

var rdb *redis.Client

// TestMain starts a throwaway local redis-server for the whole package
// (skipped when the binary is unavailable, e.g. a bare CI runner).
func TestMain(m *testing.M) {
	path, err := exec.LookPath("redis-server")
	if err != nil {
		fmt.Println("redis-server not found; skipping shardlease integration tests")
		os.Exit(0)
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cmd := exec.Command(path, "--port", fmt.Sprint(port), "--save", "", "--appendonly", "no")
	if err := cmd.Start(); err != nil {
		fmt.Println("start redis-server:", err)
		os.Exit(1)
	}
	rdb = redis.NewClient(&redis.Options{Addr: fmt.Sprintf("127.0.0.1:%d", port)})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if rdb.Ping(context.Background()).Err() == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	code := m.Run()
	_ = cmd.Process.Kill()
	os.Exit(code)
}

// ShardOf is a pipeline contract: these LITERAL values must never change
// (changing the hash reshuffles per-user ordering for a live stream set).
func TestShardOfGolden(t *testing.T) {
	cases := map[string]int{
		"fcff890c3ed257884ab7927086227fe0400269fc142925cc92be914ea3df2d98": 29,
		"":      5,
		"alice": 39,
	}
	for key, want := range cases {
		if got := ShardOf(key, 64); got != want {
			t.Fatalf("ShardOf(%q, 64) = %d, want %d — the hash contract changed", key, got, want)
		}
	}
	defer func() {
		if recover() == nil {
			t.Fatal("ShardOf with n<=0 must panic")
		}
	}()
	ShardOf("x", 0)
}

func TestEnsureStreamsIdempotent(t *testing.T) {
	ctx := context.Background()
	pfx := uniq("t:ens")
	for i := 0; i < 2; i++ {
		if err := EnsureStreams(ctx, rdb, pfx, "g", 8); err != nil {
			t.Fatalf("EnsureStreams run %d: %v", i, err)
		}
	}
	n, err := rdb.Exists(ctx, StreamName(pfx, 0), StreamName(pfx, 7)).Result()
	if err != nil || n != 2 {
		t.Fatalf("streams missing after ensure: %d %v", n, err)
	}
}

// recorder collects Claimed/Released transitions.
type recorder struct {
	mu       sync.Mutex
	claimed  map[int]int
	released map[int]int
}

func newRecorder() *recorder {
	return &recorder{claimed: map[int]int{}, released: map[int]int{}}
}
func (r *recorder) Claimed(k int)  { r.mu.Lock(); r.claimed[k]++; r.mu.Unlock() }
func (r *recorder) Released(k int) { r.mu.Lock(); r.released[k]++; r.mu.Unlock() }
func (r *recorder) releasedCount(k int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.released[k]
}

// uniq namespaces test keys so repeated runs (-count>1) never see the
// previous run's marks, streams or pending entries.
func uniq(base string) string { return fmt.Sprintf("%s:%d", base, time.Now().UnixNano()) }

func waitUntil(t *testing.T, d time.Duration, cond func() bool, msg string) {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timeout: " + msg)
}

// runManager starts a manager and registers cleanup that cancels it and
// waits for Run to return, so goroutines never leak across test cases.
func runManager(t *testing.T, ctx context.Context, cancel context.CancelFunc, m *Manager) {
	t.Helper()
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			t.Error("manager did not stop")
		}
	})
}

func newTestManager(t *testing.T, prefix, id string, h Handler) *Manager {
	t.Helper()
	m, err := NewManager(Config{
		Client: rdb, Prefix: prefix, Group: "g", Shards: 8, InstanceID: id,
		LeaseTTL: 1200 * time.Millisecond, RenewEvery: 300 * time.Millisecond,
		Handler: h, Logf: func(string, ...any) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// --- C1 regression: a stolen lease must be detected, never re-renewed. ---
func TestStolenLeaseDetectedAndNeverRenewed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	pfx := uniq("t:theft")
	if err := EnsureStreams(ctx, rdb, pfx, "g", 8); err != nil {
		t.Fatal(err)
	}
	ra := newRecorder()
	ma := newTestManager(t, pfx, "A", ra)
	runManager(t, ctx, cancel, ma)
	waitUntil(t, 4*time.Second, func() bool { return len(ma.Owned()) == 8 }, "A claims all")

	// Forge a successor: shard 3's mark now belongs to "B" with a long TTL.
	if err := rdb.Set(ctx, fmt.Sprintf("%s:owner:%d", pfx, 3), "B", 10*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	// Within ~2 ticks A must notice (CAS renewal returns 0) and release.
	waitUntil(t, 3*time.Second, func() bool {
		for _, k := range ma.Owned() {
			if k == 3 {
				return false
			}
		}
		return ra.releasedCount(3) >= 1
	}, "A must release stolen shard 3")
	// And must never have renewed B's mark: value still B, TTL only decayed.
	v, _ := rdb.Get(ctx, fmt.Sprintf("%s:owner:%d", pfx, 3)).Result()
	ttl, _ := rdb.PTTL(ctx, fmt.Sprintf("%s:owner:%d", pfx, 3)).Result()
	if v != "B" || ttl > 10*time.Second {
		t.Fatalf("stolen mark tampered: value=%q ttl=%v", v, ttl)
	}
}

// --- C2 regression (fencing, unit level): a shard whose renewal has not
// been confirmed within LeaseTTL-RenewEvery is considered lost locally. ---
func TestFenceExpired(t *testing.T) {
	m, err := NewManager(Config{Client: rdb, Prefix: "t:fence", Group: "g", Shards: 1,
		LeaseTTL: 1200 * time.Millisecond, RenewEvery: 300 * time.Millisecond,
		Handler: newRecorder(), Logf: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m.owned[0] = now.Add(-500 * time.Millisecond)
	if m.fenceExpired(0, now) {
		t.Fatal("fence must not trip while within budget")
	}
	m.owned[0] = now.Add(-1000 * time.Millisecond) // > TTL-Renew = 900ms
	if !m.fenceExpired(0, now) {
		t.Fatal("fence must trip once the renewal confirmation is too old")
	}
}

func TestFairRebalanceAndYield(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	pfx := uniq("t:bal")
	if err := EnsureStreams(ctx, rdb, pfx, "g", 8); err != nil {
		t.Fatal(err)
	}
	ra, rb := newRecorder(), newRecorder()
	ma := newTestManager(t, pfx, "A", ra)
	runManager(t, ctx, cancel, ma)
	waitUntil(t, 4*time.Second, func() bool { return len(ma.Owned()) == 8 }, "A should claim all 8")

	ctxB, cancelB := context.WithCancel(ctx)
	t.Cleanup(cancelB)
	mb := newTestManager(t, pfx, "B", rb)
	runManager(t, ctxB, cancelB, mb)
	waitUntil(t, 6*time.Second, func() bool {
		return len(ma.Owned()) == 4 && len(mb.Owned()) == 4
	}, "A and B should settle at 4/4")

	// No overlap — checked against the authoritative marks, not memory.
	for k := 0; k < 8; k++ {
		owner, err := rdb.Get(ctx, fmt.Sprintf("%s:owner:%d", pfx, k)).Result()
		if err != nil {
			t.Fatalf("shard %d has no owner mark: %v", k, err)
		}
		inA, inB := contains(ma.Owned(), k), contains(mb.Owned(), k)
		if (owner == "A") != inA || (owner == "B") != inB || (inA && inB) {
			t.Fatalf("shard %d mark=%s memA=%v memB=%v", k, owner, inA, inB)
		}
	}

	cancelB()
	waitUntil(t, 6*time.Second, func() bool { return len(ma.Owned()) == 8 }, "A should reclaim all after B stops")
}

func contains(xs []int, k int) bool {
	for _, x := range xs {
		if x == k {
			return true
		}
	}
	return false
}

// --- End to end through Manager + ConsumeShard + Producer. ---
func TestProduceConsumeEndToEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	pfx := uniq("t:e2e")
	if err := EnsureStreams(ctx, rdb, pfx, "g", 8); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	got := map[string][]string{}
	h := &consumingHandler{t: t, ctx: ctx, cfg: ConsumeConfig{
		Client: rdb, Prefix: pfx, Group: "g", Consumer: "A",
		Grace: 200 * time.Millisecond, Block: 200 * time.Millisecond,
		Handle: func(_ context.Context, msg Message) error {
			mu.Lock()
			k := msg.Values["k"].(string)
			got[k] = append(got[k], msg.Values["seq"].(string))
			mu.Unlock()
			return nil
		},
		Logf: func(string, ...any) {},
	}}
	m := newTestManager(t, pfx, "A", h)
	runManager(t, ctx, cancel, m)
	waitUntil(t, 4*time.Second, func() bool { return len(m.Owned()) == 8 }, "claim all")

	p, err := NewProducer(rdb, pfx, 8, 1000)
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{"alice", "bob", "carol", "dave"}
	for seq := 0; seq < 20; seq++ {
		for _, k := range keys {
			if _, err := p.Publish(ctx, k, map[string]any{"k": k, "seq": fmt.Sprint(seq)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	waitUntil(t, 6*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		total := 0
		for _, v := range got {
			total += len(v)
		}
		return total == 80
	}, "all 80 messages delivered")
	mu.Lock()
	for _, k := range keys {
		for i, seq := range got[k] {
			if seq != fmt.Sprint(i) {
				t.Fatalf("key %s out of order at %d: %v", k, i, got[k])
			}
		}
	}
	mu.Unlock()
	for k := 0; k < 8; k++ {
		pd, err := rdb.XPending(ctx, StreamName(pfx, k), "g").Result()
		if err != nil {
			t.Fatal(err)
		}
		if pd.Count != 0 {
			t.Fatalf("shard %d still has %d pending", k, pd.Count)
		}
	}
}

// consumingHandler starts/stops a ConsumeShard goroutine per shard.
type consumingHandler struct {
	t   *testing.T
	ctx context.Context
	cfg ConsumeConfig

	mu      sync.Mutex
	cancels map[int]context.CancelFunc
	dones   map[int]chan struct{}
}

func (h *consumingHandler) Claimed(k int) {
	cctx, cancel := context.WithCancel(h.ctx)
	done := make(chan struct{})
	h.mu.Lock()
	if h.cancels == nil {
		h.cancels = map[int]context.CancelFunc{}
		h.dones = map[int]chan struct{}{}
	}
	h.cancels[k] = cancel
	h.dones[k] = done
	h.mu.Unlock()
	go func() {
		defer close(done)
		_ = ConsumeShard(cctx, k, h.cfg)
	}()
}

// Released blocks until the shard's consumer has stopped (the contract the
// manager relies on for small hand-over windows).
func (h *consumingHandler) Released(k int) {
	h.mu.Lock()
	cancel, done := h.cancels[k], h.dones[k]
	delete(h.cancels, k)
	delete(h.dones, k)
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			h.t.Error("consumer did not stop in time")
		}
	}
}

// --- C3 regression: takeover must wait out and steal YOUNG pending
// entries, preserving order, instead of skipping them. ---
func TestTakeoverDrainsYoungBacklogFirst(t *testing.T) {
	ctx := context.Background()
	pfx := uniq("t:take")
	if err := EnsureStreams(ctx, rdb, pfx, "g", 1); err != nil {
		t.Fatal(err)
	}
	stream := StreamName(pfx, 0)
	_, _ = rdb.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"seq": "0"}}).Result()
	_, err := rdb.XReadGroup(ctx, &redis.XReadGroupArgs{Group: "g", Consumer: "ghost", Streams: []string{stream, ">"}, Count: 1, Block: time.Millisecond}).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		t.Fatal(err)
	}
	_, _ = rdb.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"seq": "1"}}).Result()

	// No aging sleep: the ghost's entry is only milliseconds old. The new
	// owner must WAIT (Grace) and then steal it — order 0 then 1.
	var mu sync.Mutex
	var order []string
	cctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ConsumeShard(cctx, 0, ConsumeConfig{
			Client: rdb, Prefix: pfx, Group: "g", Consumer: "B",
			Grace: 300 * time.Millisecond, Block: 100 * time.Millisecond,
			Handle: func(_ context.Context, msg Message) error {
				mu.Lock()
				order = append(order, msg.Values["seq"].(string))
				mu.Unlock()
				return nil
			},
			Logf: func(string, ...any) {},
		})
	}()
	waitUntil(t, 5*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return len(order) == 2 }, "both entries delivered")
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if order[0] != "0" || order[1] != "1" {
		t.Fatalf("takeover order wrong: %v (young backlog must still come first)", order)
	}
}

// flakyClient fails the first N XReadGroup calls (transient error).
type flakyClient struct {
	redis.UniversalClient
	fails atomic.Int32
}

func (f *flakyClient) XReadGroup(ctx context.Context, a *redis.XReadGroupArgs) *redis.XStreamSliceCmd {
	if f.fails.Add(-1) >= 0 {
		cmd := redis.NewXStreamSliceCmd(ctx, "xreadgroup")
		cmd.SetErr(errors.New("transient network error"))
		return cmd
	}
	return f.UniversalClient.XReadGroup(ctx, a)
}

// --- C4 regression: transient read errors are retried with backoff; the
// consumer keeps the shard alive instead of exiting silently. ---
func TestConsumerRetriesTransientErrors(t *testing.T) {
	ctx := context.Background()
	pfx := uniq("t:retry")
	if err := EnsureStreams(ctx, rdb, pfx, "g", 1); err != nil {
		t.Fatal(err)
	}
	fc := &flakyClient{UniversalClient: rdb}
	fc.fails.Store(3)
	var mu sync.Mutex
	var seen []string
	cctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ConsumeShard(cctx, 0, ConsumeConfig{
			Client: fc, Prefix: pfx, Group: "g", Consumer: "A",
			Grace: 100 * time.Millisecond, Block: 100 * time.Millisecond,
			Handle: func(_ context.Context, msg Message) error {
				mu.Lock()
				seen = append(seen, msg.Values["seq"].(string))
				mu.Unlock()
				return nil
			},
			Logf: func(string, ...any) {},
		})
	}()
	_, _ = rdb.XAdd(ctx, &redis.XAddArgs{Stream: StreamName(pfx, 0), Values: map[string]any{"seq": "0"}}).Result()
	waitUntil(t, 6*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return len(seen) == 1 }, "message delivered despite transient errors")
	cancel()
	<-done
}

// --- I1 regression: cancellation mid-batch stops processing further
// entries, and every HANDLED entry is acked (cancellation-free ack). ---
func TestCancelMidBatchAcksHandled(t *testing.T) {
	ctx := context.Background()
	pfx := uniq("t:cancel")
	if err := EnsureStreams(ctx, rdb, pfx, "g", 1); err != nil {
		t.Fatal(err)
	}
	stream := StreamName(pfx, 0)
	for i := 0; i < 10; i++ {
		_, _ = rdb.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"seq": fmt.Sprint(i)}}).Result()
	}
	var handled atomic.Int32
	cctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ConsumeShard(cctx, 0, ConsumeConfig{
			Client: rdb, Prefix: pfx, Group: "g", Consumer: "A",
			Grace: 100 * time.Millisecond, Block: 100 * time.Millisecond,
			Handle: func(_ context.Context, msg Message) error {
				if handled.Add(1) == 3 {
					cancel() // cancelled while the batch is half-done
				}
				return nil
			},
			Logf: func(string, ...any) {},
		})
	}()
	<-done
	h := int64(handled.Load())
	if h >= 10 {
		t.Fatalf("processing did not stop on cancellation (handled %d)", h)
	}
	pd, err := rdb.XPending(ctx, stream, "g").Result()
	if err != nil {
		t.Fatal(err)
	}
	if pd.Count != 10-h {
		t.Fatalf("pending = %d, want %d (handled entries must be acked even after cancel)", pd.Count, 10-h)
	}
}

// --- Dead letter: an entry failing past RetryMax is acked away and
// reported, so one poison message cannot wedge the shard. ---
func TestPoisonMessageDeadLettered(t *testing.T) {
	ctx := context.Background()
	pfx := uniq("t:poison")
	if err := EnsureStreams(ctx, rdb, pfx, "g", 1); err != nil {
		t.Fatal(err)
	}
	stream := StreamName(pfx, 0)
	_, _ = rdb.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"seq": "bad"}}).Result()
	var drops atomic.Int32
	cctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ConsumeShard(cctx, 0, ConsumeConfig{
			Client: rdb, Prefix: pfx, Group: "g", Consumer: "A",
			Grace: 50 * time.Millisecond, Block: 100 * time.Millisecond,
			RetryEvery: 150 * time.Millisecond, RetryMax: 2,
			Handle: func(_ context.Context, msg Message) error { return errors.New("poison") },
			OnDrop: func(Message) { drops.Add(1) },
			Logf:   func(string, ...any) {},
		})
	}()
	waitUntil(t, 8*time.Second, func() bool {
		pd, err := rdb.XPending(ctx, stream, "g").Result()
		return err == nil && pd.Count == 0 && drops.Load() == 1
	}, "poison entry must be dead-lettered (acked + reported)")
	cancel()
	<-done
}
