package shardlease

// Regression tests:
//   - zombie-stranded pending entries must be recovered while tailing;
//   - othersPending must not truncate at a page window;
//   - RenewEvery too close to LeaseTTL must be rejected.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// C-1: a fenced previous owner can slip one last XREADGROUP in AFTER the
// new owner's initial takeover drain, stranding entries in its pending
// list. The tail loop's periodic sweep must deliver them anyway.
func TestTailSweepRecoversZombiePending(t *testing.T) {
	ctx := context.Background()
	pfx := uniq("t:sweep")
	if err := EnsureStreams(ctx, rdb, pfx, "g", 1); err != nil {
		t.Fatal(err)
	}
	stream := StreamName(pfx, 0)

	var mu sync.Mutex
	got := map[string]bool{}
	cctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ConsumeShard(cctx, 0, ConsumeConfig{
			Client: rdb, Prefix: pfx, Group: "g", Consumer: "B",
			Grace: 100 * time.Millisecond, Block: 100 * time.Millisecond,
			RetryEvery: 300 * time.Millisecond,
			Handle: func(_ context.Context, msg Message) error {
				mu.Lock()
				got[msg.Values["v"].(string)] = true
				mu.Unlock()
				return nil
			},
			Logf: func(string, ...any) {},
		})
	}()
	// Prove B finished its (empty) takeover drain and is tailing.
	if _, err := rdb.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"v": "warm"}}).Result(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 5*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return got["warm"] }, "warm-up entry delivered")

	// Zombie grabs a fresh entry; B and the zombie race on ">", so retry
	// until the zombie wins one (group semantics: each entry goes to only
	// one of them).
	zombieWon := ""
	for i := 0; i < 50 && zombieWon == ""; i++ {
		v := fmt.Sprintf("z%d", i)
		if _, err := rdb.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"v": v}}).Result(); err != nil {
			t.Fatal(err)
		}
		res, err := rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: "g", Consumer: "zombie", Streams: []string{stream, ">"},
			Count: 1, Block: 50 * time.Millisecond,
		}).Result()
		if err != nil && !errors.Is(err, redis.Nil) {
			t.Fatal(err)
		}
		if len(res) == 1 && len(res[0].Messages) == 1 {
			zombieWon = res[0].Messages[0].Values["v"].(string)
		}
	}
	if zombieWon == "" {
		t.Fatal("zombie never won an entry; cannot exercise the sweep")
	}
	// The zombie never acks and never reads again. Only the periodic sweep
	// can deliver its entry now.
	waitUntil(t, 5*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return got[zombieWon] }, "zombie-stranded entry recovered by sweep")
	cancel()
	<-done
}

// I-1: counting other consumers' pending via a paged listing truncates at
// the page size; the summary form must return exact totals.
func TestOthersPendingCountsBeyondPageWindow(t *testing.T) {
	ctx := context.Background()
	pfx := uniq("t:opcount")
	if err := EnsureStreams(ctx, rdb, pfx, "g", 1); err != nil {
		t.Fatal(err)
	}
	stream := StreamName(pfx, 0)
	const n = 300 // > the old Batch*4 = 256 window
	for i := 0; i < n; i++ {
		if _, err := rdb.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"i": i}}).Result(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group: "g", Consumer: "ghost", Streams: []string{stream, ">"},
		Count: n, Block: time.Millisecond,
	}).Result(); err != nil && !errors.Is(err, redis.Nil) {
		t.Fatal(err)
	}
	cfg := ConsumeConfig{Client: rdb, Prefix: pfx, Group: "g", Consumer: "me"}
	cfg.defaults()
	gotN, err := othersPending(ctx, stream, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if gotN != n {
		t.Fatalf("othersPending = %d, want %d (page-window truncation)", gotN, n)
	}
}

type nopHandler struct{}

func (nopHandler) Claimed(int)  {}
func (nopHandler) Released(int) {}

// I-2: RenewEvery above LeaseTTL/2 leaves no fencing margin and must be
// reset to the default.
func TestRenewEveryClampedToSafeFraction(t *testing.T) {
	m, err := NewManager(Config{
		Client: rdb, Prefix: uniq("t:clamp"), Group: "g", Shards: 1,
		Handler:  nopHandler{},
		LeaseTTL: 10 * time.Second, RenewEvery: 9 * time.Second,
		Logf: func(string, ...any) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := 10 * time.Second / 3; m.cfg.RenewEvery != want {
		t.Fatalf("RenewEvery = %s, want clamped to %s", m.cfg.RenewEvery, want)
	}
}
