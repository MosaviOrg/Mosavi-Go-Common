package shardlease

import (
	"context"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// consumeHandler is the reference wiring between Manager and ConsumeShard.
// The two contract points integrators most often get wrong:
//
//  1. Claimed must return promptly — start ConsumeShard in a goroutine.
//  2. Released must BLOCK until that goroutine has actually returned.
//     Returning early hands the ownership mark to a successor while this
//     instance is still reading, turning the crash-only double-owner
//     window into an everyday occurrence on every rebalance.
type consumeHandler struct {
	ctx context.Context
	cfg ConsumeConfig

	mu      sync.Mutex
	cancels map[int]context.CancelFunc
	dones   map[int]chan struct{}
}

func (h *consumeHandler) Claimed(k int) {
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

func (h *consumeHandler) Released(k int) {
	h.mu.Lock()
	cancel, done := h.cancels[k], h.dones[k]
	delete(h.cancels, k)
	delete(h.dones, k)
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done // ConsumeShard notices the cancel within one Block interval
	}
}

// ExampleManager shows a full consumer instance: provision streams once,
// then run the claim loop with a handler that starts/stops ConsumeShard
// per owned shard. Producers on the other side just call Producer.Publish
// with the target user's pubkey as the routing key.
func ExampleManager() {
	const (
		prefix = "push"
		group  = "gw"
		shards = 64
	)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})

	if err := EnsureStreams(ctx, client, prefix, group, shards); err != nil {
		panic(err)
	}

	h := &consumeHandler{ctx: ctx}
	m, err := NewManager(Config{
		Client:  client,
		Prefix:  prefix,
		Group:   group,
		Shards:  shards,
		Handler: h,
		// InstanceID: prefer a stable id, e.g. the container task id.
	})
	if err != nil {
		panic(err)
	}
	h.cfg = ConsumeConfig{
		Client:   client,
		Prefix:   prefix,
		Group:    group,
		Consumer: m.InstanceID(),
		Handle: func(ctx context.Context, msg Message) error {
			// Must be idempotent by msg.ID: delivery is at-least-once and a
			// brief double-owner window during handover is by design.
			_ = msg
			return nil
		},
		Grace: 2 * time.Second, // >= the longest expected Handle call
	}

	m.Run(ctx) // blocks until ctx ends; releases all shards on the way out
}
