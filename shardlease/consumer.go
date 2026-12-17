package shardlease

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
	"github.com/MosaviOrg/Mosavi-Go-Common/logsink"
)

// Message is one entry read from a shard stream. Values are the XADD field
// map as written by the producer; note go-redis returns every value as a
// string regardless of the type passed to Publish.
type Message struct {
	Shard  int
	ID     string
	Values map[string]any
}

// ConsumeConfig tunes ConsumeShard.
//
// Requires Redis (or a compatible engine) with XAUTOCLAIM's modern reply (Redis ≥ 7; the
// target managed Redis-compatible engine qualifies). On Redis 6.2 deleted pending
// entries poison the reply parsing.
type ConsumeConfig struct {
	Client   redis.UniversalClient
	Prefix   string
	Group    string
	Consumer string // this instance's consumer name (Manager.InstanceID())

	// Grace is the minimum idle age before another consumer's pending entry
	// is stolen during takeover (default 1s). Holding the shard's ownership
	// mark is what authorizes the takeover; Grace exists only to let a
	// predecessor finish its in-flight handler calls, so set it at or above
	// the longest Handle call you expect. Large values delay and reorder
	// delivery of the predecessor's backlog — do NOT set this anywhere near
	// the lease TTL.
	Grace time.Duration
	// Block is the XREADGROUP blocking interval per iteration (default 2s);
	// it bounds how quickly the loop notices context cancellation. Keep it
	// well below the Manager's RenewEvery: after a lost lease the old owner
	// can keep reading for up to one Block, and that time adds directly to
	// the double-owner window.
	Block time.Duration
	// Batch is the max entries per read (default 64).
	Batch int64
	// RetryEvery is how often this consumer re-attempts its OWN pending
	// entries — messages whose Handle returned an error (default 5s).
	RetryEvery time.Duration
	// RetryMax is the delivery-count limit per entry; beyond it the entry
	// is acked away (dead-lettered to OnDrop if set) so one poison message
	// cannot wedge a user's queue forever (default 5).
	RetryMax int64

	// Handle processes one message. Returning nil acks the entry; an error
	// leaves it pending for RetryEvery-paced retries (up to RetryMax).
	// Handlers must be idempotent by message id: at-least-once delivery
	// plus the accepted brief double-owner window mean duplicates are
	// possible by design (D7).
	Handle func(ctx context.Context, msg Message) error
	// OnDrop observes dead-lettered entries (optional).
	OnDrop func(msg Message)

	// Logger receives leveled diagnostics: Error for a dead-lettered entry,
	// Warn for Redis errors that are retried (both rate-limited), Debug for
	// each failed Handle left pending for retry. When nil, Logf is used;
	// when both are nil, logsink.Default().
	Logger logsink.Logger
	// Logf is the older level-less form of Logger, kept for compatibility:
	// it receives the Info / Warn / Error lines only.
	Logf func(format string, args ...any)

	lim *consumeLimits // set by defaults
}

// consumeLimits are the rate limits of one ConsumeShard call.
type consumeLimits struct {
	read, sweep, retry, ack, dead logsink.Limiter
}

func (cfg *ConsumeConfig) log() logsink.Logger { return logsink.Resolve(cfg.Logger, cfg.Logf) }

func (cfg *ConsumeConfig) limits() *consumeLimits {
	if cfg.lim == nil {
		cfg.lim = &consumeLimits{}
	}
	return cfg.lim
}

// warnLimited writes a rate-limited Warn for a Redis error that is retried. Cancellation (the shard is being released
// or the process stops) is not an error and is not logged.
func (cfg *ConsumeConfig) warnLimited(l *logsink.Limiter, msg string, shard int, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	if ok, held := l.Allow(logEvery); ok {
		cfg.log().Warn(msg, "shard", shard, "err", logmask.Error(err), "suppressed", held)
	}
}

func (cfg *ConsumeConfig) defaults() {
	if cfg.Grace <= 0 {
		cfg.Grace = time.Second
	}
	if cfg.Block <= 0 {
		cfg.Block = 2 * time.Second
	}
	if cfg.Batch <= 0 {
		cfg.Batch = 64
	}
	if cfg.RetryEvery <= 0 {
		cfg.RetryEvery = 5 * time.Second
	}
	if cfg.RetryMax <= 0 {
		cfg.RetryMax = 5
	}
	cfg.Logger = logsink.Resolve(cfg.Logger, cfg.Logf)
	cfg.limits()
}

const (
	consumeBackoffMin = 200 * time.Millisecond
	consumeBackoffMax = 5 * time.Second
)

// ConsumeShard owns the read loop for one claimed shard until ctx is done
// (cancel it from Handler.Released; the loop notices within Block).
//
// Sequence: first drain EVERY pending entry of other consumers — holding
// the ownership mark authorizes the theft; entries younger than Grace are
// waited out, never skipped — and only then read new entries (">"). Reading
// new entries while a predecessor's backlog is still pending would reorder
// that user's messages across the hand-over. While tailing, the loop also
// re-sweeps other consumers' pending every RetryEvery (see sweepOthers):
// a fenced predecessor can strand entries in its own pending list after
// the initial drain, and nothing else would ever retry them. Transient
// Redis errors are retried with capped backoff; the function returns only
// when ctx ends.
func ConsumeShard(ctx context.Context, shard int, cfg ConsumeConfig) error {
	cfg.defaults()
	stream := StreamName(cfg.Prefix, shard)
	if err := drainOthers(ctx, stream, shard, cfg); err != nil {
		return err // ctx ended
	}
	return tailLoop(ctx, stream, shard, cfg)
}

// drainOthers steals and processes all pending entries of other consumers,
// oldest first, waiting out entries younger than Grace.
func drainOthers(ctx context.Context, stream string, shard int, cfg ConsumeConfig) error {
	backoff := consumeBackoffMin
	for ctx.Err() == nil {
		// Full XAUTOCLAIM sweep: completion is next=="0-0" ONLY (an empty
		// page just means that page held nothing old enough).
		start := "0-0"
		for ctx.Err() == nil {
			claimed, next, err := cfg.Client.XAutoClaim(ctx, &redis.XAutoClaimArgs{
				Stream: stream, Group: cfg.Group, Consumer: cfg.Consumer,
				MinIdle: cfg.Grace, Start: start, Count: cfg.Batch,
			}).Result()
			if err != nil {
				if sleepBackoff(ctx, &backoff, cfg, shard, "takeover autoclaim", err) {
					continue
				}
				return ctx.Err()
			}
			backoff = consumeBackoffMin
			for _, e := range claimed {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// XAUTOCLAIM does not report delivery counts, so inherited
				// entries are handled as first deliveries here; if one keeps
				// failing, retryOwn later sees its real count via XPENDING
				// and dead-letters it.
				processEntry(ctx, cfg, shard, stream, e, 1)
			}
			if next == "0-0" {
				break
			}
			start = next
		}
		// Anything still pending for OTHER consumers is younger than Grace:
		// wait it out and sweep again. Our own pending (failed handles) is
		// the tail loop's retry job, not a takeover blocker.
		others, err := othersPending(ctx, stream, cfg)
		if err != nil {
			if sleepBackoff(ctx, &backoff, cfg, shard, "takeover xpending", err) {
				continue
			}
			return ctx.Err()
		}
		if others == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(cfg.Grace):
		}
	}
	return ctx.Err()
}

// othersPending counts entries pending for OTHER consumers using the
// XPENDING summary form, which reports exact per-consumer totals with no
// page limit. (The ext form pages by entry id: a large backlog of our own
// failed entries, which sort first, could hide other consumers' entries
// behind the page window and end the takeover drain early — reordering
// that user's messages across the hand-over.)
func othersPending(ctx context.Context, stream string, cfg ConsumeConfig) (int64, error) {
	sum, err := cfg.Client.XPending(ctx, stream, cfg.Group).Result()
	if err != nil {
		return 0, err
	}
	var n int64
	for consumer, cnt := range sum.Consumers {
		if consumer != cfg.Consumer {
			n += cnt
		}
	}
	return n, nil
}

// sweepOthers reclaims entries that landed in OTHER consumers' pending
// lists AFTER the initial takeover drain. The gap it closes: a previous
// owner that lost its lease can get one last XREADGROUP in before noticing
// (the accepted double-owner window); the server records those entries in
// its pending list, and once it shuts down nobody would ever retry them —
// they would sit there, undelivered and unalarmed, until the shard changed
// hands again. Holding the ownership mark authorizes the steal. Entries
// are claimed per source consumer with their REAL delivery counts, so
// RetryMax dead-lettering still applies.
func sweepOthers(ctx context.Context, stream string, shard int, cfg ConsumeConfig) {
	sum, err := cfg.Client.XPending(ctx, stream, cfg.Group).Result()
	if err != nil {
		cfg.warnLimited(&cfg.limits().sweep, "shardlease: sweep scan failed, retrying", shard, err)
		return
	}
	for consumer, cnt := range sum.Consumers {
		if consumer == cfg.Consumer || cnt == 0 {
			continue
		}
		for ctx.Err() == nil {
			ext, err := cfg.Client.XPendingExt(ctx, &redis.XPendingExtArgs{
				Stream: stream, Group: cfg.Group, Start: "-", End: "+",
				Count: cfg.Batch, Idle: cfg.Grace, Consumer: consumer,
			}).Result()
			if err != nil {
				cfg.warnLimited(&cfg.limits().sweep, "shardlease: sweep of another consumer failed, retrying", shard, err)
				return
			}
			progress := false
			for _, p := range ext {
				if ctx.Err() != nil {
					return
				}
				msgs, err := cfg.Client.XClaim(ctx, &redis.XClaimArgs{
					Stream: stream, Group: cfg.Group, Consumer: cfg.Consumer,
					MinIdle: cfg.Grace, Messages: []string{p.ID},
				}).Result()
				if err != nil || len(msgs) == 0 {
					continue // raced away or already gone; revisit next sweep
				}
				progress = true
				processEntry(ctx, cfg, shard, stream, msgs[0], p.RetryCount)
			}
			// Entries younger than Grace (or ones we lost races on) are
			// left for the next sweep; without progress another pass of the
			// same page would spin.
			if len(ext) == 0 || !progress {
				break
			}
		}
	}
}

// tailLoop reads new entries and periodically retries this consumer's own
// failed entries (bounded by RetryMax, then dead-lettered).
func tailLoop(ctx context.Context, stream string, shard int, cfg ConsumeConfig) error {
	backoff := consumeBackoffMin
	lastRetry := time.Now()
	for ctx.Err() == nil {
		res, err := cfg.Client.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: cfg.Group, Consumer: cfg.Consumer,
			Streams: []string{stream, ">"}, Count: cfg.Batch, Block: cfg.Block,
		}).Result()
		switch {
		case err == nil:
			backoff = consumeBackoffMin
			for _, s := range res {
				for _, e := range s.Messages {
					if ctx.Err() != nil {
						return ctx.Err() // unprocessed entries stay pending for the successor's drain
					}
					processEntry(ctx, cfg, shard, stream, e, 1)
				}
			}
		case errors.Is(err, redis.Nil):
			backoff = consumeBackoffMin // just an empty block window
		case ctx.Err() != nil:
			return ctx.Err()
		default:
			if !sleepBackoff(ctx, &backoff, cfg, shard, "read", err) {
				return ctx.Err()
			}
			continue
		}
		if time.Since(lastRetry) >= cfg.RetryEvery {
			lastRetry = time.Now()
			sweepOthers(ctx, stream, shard, cfg)
			retryOwn(ctx, stream, shard, cfg)
		}
	}
	return ctx.Err()
}

// retryOwn re-processes this consumer's own pending entries older than
// RetryEvery; entries past RetryMax deliveries are acked away (dead
// letter). A failed handle here leaves the entry for the next round.
func retryOwn(ctx context.Context, stream string, shard int, cfg ConsumeConfig) {
	ext, err := cfg.Client.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: stream, Group: cfg.Group, Start: "-", End: "+",
		Count: cfg.Batch, Idle: cfg.RetryEvery, Consumer: cfg.Consumer,
	}).Result()
	if err != nil {
		cfg.warnLimited(&cfg.limits().retry, "shardlease: retry scan failed, retrying", shard, err)
		return
	}
	for _, p := range ext {
		if ctx.Err() != nil {
			return
		}
		msgs, err := cfg.Client.XClaim(ctx, &redis.XClaimArgs{
			Stream: stream, Group: cfg.Group, Consumer: cfg.Consumer,
			MinIdle: cfg.RetryEvery, Messages: []string{p.ID},
		}).Result()
		if err != nil || len(msgs) == 0 {
			continue // raced away or deleted; nothing to do
		}
		processEntry(ctx, cfg, shard, stream, msgs[0], p.RetryCount)
	}
}

// processEntry handles one entry and acks on success; past RetryMax
// deliveries it dead-letters (ack + OnDrop) instead of handling. Acks use
// a cancellation-free context: an entry that WAS handled must be acked
// even while the shard is being released, or the successor re-delivers it.
func processEntry(ctx context.Context, cfg ConsumeConfig, shard int, stream string, e redis.XMessage, deliveries int64) {
	msg := Message{Shard: shard, ID: e.ID, Values: e.Values}
	if deliveries > cfg.RetryMax {
		// The entry is acked away unhandled: the message is lost unless OnDrop keeps it.
		if ok, held := cfg.limits().dead.Allow(logEvery); ok {
			cfg.log().Error("shardlease: entry dead-lettered after too many deliveries",
				"shard", shard, "id", e.ID, "deliveries", deliveries, "suppressed", held)
		}
		if cfg.OnDrop != nil {
			cfg.OnDrop(msg)
		}
		ack(ctx, cfg, stream, e.ID)
		return
	}
	if err := cfg.Handle(ctx, msg); err != nil {
		cfg.log().Debug("shardlease: handle failed, entry pending for retry", "shard", shard, "id", e.ID, "err", logmask.Error(err))
		return
	}
	ack(ctx, cfg, stream, e.ID)
}

func ack(ctx context.Context, cfg ConsumeConfig, stream, id string) {
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := cfg.Client.XAck(actx, stream, cfg.Group, id).Err(); err != nil {
		if ok, held := cfg.limits().ack.Allow(logEvery); ok {
			cfg.log().Warn("shardlease: ack failed, entry will be re-delivered", "id", id, "err", logmask.Error(err), "suppressed", held)
		}
	}
}

// sleepBackoff logs err (rate-limited), sleeps the current backoff
// (doubling it, capped) and reports whether the caller should retry
// (false = ctx ended).
func sleepBackoff(ctx context.Context, backoff *time.Duration, cfg ConsumeConfig, shard int, what string, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	if ok, held := cfg.limits().read.Allow(logEvery); ok {
		cfg.log().Warn("shardlease: redis "+what+" failed, retrying",
			"shard", shard, "retry_in", backoff.String(), "err", logmask.Error(err), "suppressed", held)
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(*backoff):
	}
	*backoff = min(*backoff*2, consumeBackoffMax)
	return true
}
