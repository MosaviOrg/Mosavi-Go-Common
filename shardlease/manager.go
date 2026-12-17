package shardlease

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
	"github.com/MosaviOrg/Mosavi-Go-Common/logsink"
)

// logEvery bounds lines that a Redis outage or a failing handler could
// repeat on every tick or for every message: the first is written at once,
// later ones at most once per interval with the number held back.
const logEvery = 30 * time.Second

// Handler receives shard ownership changes.
//
// Claimed is called from the manager loop and must return promptly (start
// the consumer in its own goroutine). Released MAY block until the shard's
// consumer has actually stopped — the manager only deletes the ownership
// mark (making the shard claimable by others) after Released returns, which
// is what keeps the hand-over window small. Keep that wait bounded (the
// consumer stops within its Block interval once its context is cancelled).
// Released can be called for a shard whose consumer is still starting; the
// callbacks for ONE shard never overlap, but callbacks for different shards
// may run concurrently.
type Handler interface {
	Claimed(k int)
	Released(k int)
}

// Config tunes a Manager. Client, Prefix, Group, Shards and Handler are
// required.
type Config struct {
	Client redis.UniversalClient
	Prefix string // key namespace, also the stream name prefix
	Group  string // consumer group name (one per pipeline)
	Shards int    // fixed N — must match the provisioned streams

	// InstanceID identifies this instance in liveness and ownership marks
	// and is the consumer name inside the group. Default: random. Prefer a
	// STABLE id (e.g. the container task id): every fresh random id leaves one
	// more dead consumer behind in XINFO CONSUMERS output.
	InstanceID string
	// LeaseTTL is the expiry of liveness and ownership marks (default 15s).
	// A crashed owner's shards become claimable after at most this long.
	LeaseTTL time.Duration
	// RenewEvery is the renewal/scan cadence (default LeaseTTL/3). It also
	// serves as the fencing margin: when a shard's last confirmed renewal
	// is older than LeaseTTL-RenewEvery the manager treats the lease as
	// lost LOCALLY (Redis may be unreachable, the mark may already belong
	// to someone else) and releases the shard. Without this self-fencing a
	// long GC pause or network partition would leave two readers running
	// with no upper bound.
	//
	// Honest sizing note: fencing is checked on ticks, and the consumer
	// loop needs up to one Block to notice its context ending, so the real
	// double-reader window after a partition is roughly
	// (LeaseTTL - RenewEvery) + RenewEvery(tick lag) + Block + the
	// in-flight Handle call — bounded, but only if RenewEvery stays a small
	// fraction of LeaseTTL. Values above LeaseTTL/2 (or <= 0, or >=
	// LeaseTTL) are rejected and reset to the LeaseTTL/3 default.
	RenewEvery time.Duration

	Handler Handler
	// Logger receives leveled diagnostics: Info when a shard is claimed or
	// yielded, Warn when a lease is lost or fenced, for a corrected
	// RenewEvery and (rate-limited) for Redis errors. When nil, Logf is
	// used; when both are nil, logsink.Default().
	Logger logsink.Logger
	// Logf is the older level-less form of Logger, kept for compatibility:
	// it receives the Info / Warn / Error lines only.
	Logf func(format string, args ...any)
	// OnError observes Redis errors from the loop (optional); the loop
	// retries on the next tick regardless. Context-cancellation errors
	// during shutdown are not reported.
	OnError func(err error)
}

// Manager runs the claim/renew/yield loop for one instance.
type Manager struct {
	cfg    Config
	redisL logsink.Limiter // rate limit of the Redis error line

	mu        sync.Mutex
	owned     map[int]time.Time // shard → last CONFIRMED renewal (fencing clock)
	releasing map[int]bool      // Released in flight; not claimable by self
}

// renewScript renews the ownership mark only while it still carries our
// id (compare-and-expire). Plain EXPIRE would happily keep renewing a mark
// that already belongs to a successor — the lease-theft bug class.
const renewScript = `if redis.call("GET", KEYS[1]) == ARGV[1] then redis.call("PEXPIRE", KEYS[1], ARGV[2]) return 1 end return 0`

// guardedDelScript deletes the mark only while it is still ours.
const guardedDelScript = `if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) end return 0`

// NewManager validates cfg and prepares a manager (Run starts it).
func NewManager(cfg Config) (*Manager, error) {
	if cfg.Client == nil || cfg.Prefix == "" || cfg.Group == "" || cfg.Shards <= 0 || cfg.Handler == nil {
		return nil, fmt.Errorf("shardlease: Client, Prefix, Group, Shards and Handler are required")
	}
	if cfg.InstanceID == "" {
		var b [8]byte
		_, _ = rand.Read(b[:])
		cfg.InstanceID = hex.EncodeToString(b[:])
	}
	if cfg.LeaseTTL <= 0 {
		cfg.LeaseTTL = 15 * time.Second
	}
	cfg.Logger = logsink.Resolve(cfg.Logger, cfg.Logf)
	// RenewEvery above LeaseTTL/2 leaves no usable fencing margin
	// (LeaseTTL-RenewEvery) and lets a single missed tick ride straight
	// into mark expiry — reset to the safe default rather than run with it.
	if cfg.RenewEvery > cfg.LeaseTTL/2 {
		cfg.Logger.Warn("shardlease: RenewEvery too close to LeaseTTL, using LeaseTTL/3",
			"renew_every", cfg.RenewEvery.String(), "lease_ttl", cfg.LeaseTTL.String(), "using", (cfg.LeaseTTL / 3).String())
		cfg.RenewEvery = 0
	}
	if cfg.RenewEvery <= 0 {
		cfg.RenewEvery = cfg.LeaseTTL / 3
	}
	return &Manager{cfg: cfg, owned: make(map[int]time.Time), releasing: make(map[int]bool)}, nil
}

// InstanceID returns the effective instance id (consumer name).
func (m *Manager) InstanceID() string { return m.cfg.InstanceID }

// Owned returns the currently owned shards (sorted).
func (m *Manager) Owned() []int {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]int, 0, len(m.owned))
	for k := range m.owned {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func (m *Manager) aliveKey() string      { return m.cfg.Prefix + ":alive" }
func (m *Manager) ownerKey(k int) string { return fmt.Sprintf("%s:owner:%d", m.cfg.Prefix, k) }

// Run starts the loop and blocks until ctx is done; on exit every owned
// shard is released gracefully (Released returns, then the mark is deleted
// so successors claim immediately instead of waiting for expiry).
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(m.cfg.RenewEvery)
	defer t.Stop()
	m.tick(ctx) // claim eagerly at startup
	for {
		select {
		case <-ctx.Done():
			m.shutdown()
			return
		case <-t.C:
			m.tick(ctx)
		}
	}
}

// tick = one round of: liveness → renewal/fencing → fairness yield → claim.
func (m *Manager) tick(ctx context.Context) {
	now := time.Now()
	c, ttl := m.cfg.Client, m.cfg.LeaseTTL
	ttlMS := strconv.FormatInt(ttl.Milliseconds(), 10)

	// Liveness: one sorted set, member = instance id, score = unix ms.
	// A single key stays cheap and correct under Redis Cluster (the SCAN
	// alternative only visits one node there and over-counts nothing but
	// also sees nothing). Failure here must NOT skip lease renewal below.
	liveOK := true
	if err := c.ZAdd(ctx, m.aliveKey(), redis.Z{Score: float64(now.UnixMilli()), Member: m.cfg.InstanceID}).Err(); err != nil {
		m.fail(err)
		liveOK = false
	} else {
		_ = c.ZRemRangeByScore(ctx, m.aliveKey(), "0", strconv.FormatInt(now.Add(-ttl).UnixMilli(), 10)).Err()
	}

	// Renew every owned shard via compare-and-expire; fence locally when a
	// renewal has not been CONFIRMED for LeaseTTL-RenewEvery (the mark may
	// have expired and been claimed while we were partitioned or paused).
	releasedNow := map[int]bool{}
	for _, k := range m.Owned() {
		res, err := c.Eval(ctx, renewScript, []string{m.ownerKey(k)}, m.cfg.InstanceID, ttlMS).Int()
		switch {
		case err != nil:
			m.fail(err)
			if m.fenceExpired(k, now) {
				m.log().Warn("shardlease: fencing shard, renewal unconfirmed",
					"shard", k, "unconfirmed_for", (ttl - m.cfg.RenewEvery).String())
				m.lostLease(k)
				releasedNow[k] = true
			}
		case res == 0:
			// Expired and possibly re-claimed by a successor: we must not
			// touch the mark (it may be theirs) — just stop consuming.
			m.log().Warn("shardlease: lease lost", "shard", k)
			m.lostLease(k)
			releasedNow[k] = true
		default:
			m.mu.Lock()
			m.owned[k] = now
			m.mu.Unlock()
		}
	}

	// Fair share. Counting errors (or missing liveness) skip the CLAIM and
	// YIELD phases only: unbalanced-but-single ownership beats churn.
	if !liveOK {
		return
	}
	alive, err := c.ZCount(ctx, m.aliveKey(), strconv.FormatInt(now.Add(-ttl).UnixMilli(), 10), "+inf").Result()
	if err != nil {
		m.fail(err)
		return
	}
	if alive < 1 {
		alive = 1
	}
	fair := (m.cfg.Shards + int(alive) - 1) / int(alive) // ceil(N/alive)

	// Yield surplus (highest shard numbers first; claimers scan from the
	// bottom, so the two ends do not fight). The mark is deleted only after
	// Released returns — see Handler docs.
	owned := m.Owned()
	for i := len(owned) - 1; i >= 0 && len(owned)-(len(owned)-1-i) > fair; i-- {
		m.yield(ctx, owned[i])
	}

	// Claim unowned shards up to the fair share. Never re-claim a shard
	// released in this same tick: its consumer may still be stopping and
	// an immediate re-claim would overlap Released(k) with Claimed(k).
	for k := 0; k < m.cfg.Shards; k++ {
		m.mu.Lock()
		count := len(m.owned)
		mine := m.owned[k] != (time.Time{}) || m.releasing[k]
		m.mu.Unlock()
		if count >= fair {
			break
		}
		if mine || releasedNow[k] {
			continue
		}
		got, err := c.SetNX(ctx, m.ownerKey(k), m.cfg.InstanceID, ttl).Result()
		if err != nil {
			m.fail(err)
			return
		}
		if got {
			m.mu.Lock()
			m.owned[k] = now
			m.mu.Unlock()
			m.log().Info("shardlease: shard claimed", "shard", k, "fair", fair, "alive", alive)
			m.cfg.Handler.Claimed(k)
		}
	}
}

// fenceExpired reports whether shard k's last confirmed renewal is too old
// to assume we still own it.
func (m *Manager) fenceExpired(k int, now time.Time) bool {
	m.mu.Lock()
	last := m.owned[k]
	m.mu.Unlock()
	return !last.IsZero() && now.Sub(last) > m.cfg.LeaseTTL-m.cfg.RenewEvery
}

// lostLease drops local ownership and notifies the handler; the mark is
// NOT touched (it has expired or belongs to a successor). Runs Released in
// its own goroutine so a blocking consumer stop cannot stall renewals of
// the remaining shards.
func (m *Manager) lostLease(k int) {
	m.mu.Lock()
	delete(m.owned, k)
	m.releasing[k] = true
	m.mu.Unlock()
	go func() {
		m.cfg.Handler.Released(k)
		m.mu.Lock()
		delete(m.releasing, k)
		m.mu.Unlock()
	}()
}

// yield voluntarily gives up shard k: Released (blocking, consumer stops)
// → guarded DEL (mark removed only if still ours) → claimable by others.
func (m *Manager) yield(ctx context.Context, k int) {
	m.mu.Lock()
	delete(m.owned, k)
	m.releasing[k] = true
	m.mu.Unlock()
	go func() {
		m.cfg.Handler.Released(k)
		// Cancellation-free context: if shutdown lands mid-yield, the mark
		// must still be deleted now, or successors wait out the full TTL.
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if err := m.cfg.Client.Eval(dctx, guardedDelScript, []string{m.ownerKey(k)}, m.cfg.InstanceID).Err(); err != nil && !errors.Is(err, redis.Nil) {
			m.fail(err)
		}
		m.mu.Lock()
		delete(m.releasing, k)
		m.mu.Unlock()
		m.log().Info("shardlease: shard yielded", "shard", k)
	}()
}

// shutdown releases everything synchronously (bounded) on context end.
func (m *Manager) shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, k := range m.Owned() {
		k := k
		m.mu.Lock()
		delete(m.owned, k)
		m.mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.cfg.Handler.Released(k)
			_ = m.cfg.Client.Eval(ctx, guardedDelScript, []string{m.ownerKey(k)}, m.cfg.InstanceID).Err()
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	// Own deadline: the releases above may have used up ctx, and a phantom
	// member left in the alive set makes peers compute a smaller fair share
	// (leaving shards unowned) for up to a whole LeaseTTL.
	zctx, zcancel := context.WithTimeout(context.Background(), time.Second)
	defer zcancel()
	_ = m.cfg.Client.ZRem(zctx, m.aliveKey(), m.cfg.InstanceID).Err()
}

func (m *Manager) fail(err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	if m.cfg.OnError != nil {
		m.cfg.OnError(err)
	}
	if ok, held := m.redisL.Allow(logEvery); ok {
		m.log().Warn("shardlease: redis error, retrying next tick", "err", logmask.Error(err), "suppressed", held)
	}
}

// log returns the configured logger (resolved again for a Manager built
// without NewManager).
func (m *Manager) log() logsink.Logger { return logsink.Resolve(m.cfg.Logger, m.cfg.Logf) }
