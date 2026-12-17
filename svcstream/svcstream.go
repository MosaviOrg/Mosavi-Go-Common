// Package svcstream is the Redis Streams contract of the Switchboard → business service direction (client messages client_message, presence events presence):
//
//   - each business service has one stream gwsvc:stream:{service}, with the JSON message body in the payload field;
//   - all instances of a service belong to the consumer group svc and consume competitively (each entry goes to one instance), XACKing once processing succeeds;
//   - at startup a service registers the categories it handles in gwsvc:routes (category → service) and keeps renewing
//     gwsvc:alive:{service}. Switchboard picks the stream from the registrations: a service receives only one copy of a presence event.
//
// Delivery is at least once: entries left behind by processing failures or instance crashes are taken over and retried by an instance of the same group once idle for longer than Reclaim,
// and are no longer processed once older than MaxAge. Messages written while a service restarts stay in the stream,
// and the new instance continues with them once it is up.
package svcstream

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
	"github.com/MosaviOrg/Mosavi-Go-Common/logsink"
)

const (
	Prefix    = "gwsvc"
	Group     = "svc"
	RoutesKey = Prefix + ":routes" // HASH category → service
	MaxLen    = 10000              // cap of each stream (XADD MAXLEN ~)
	AliveTTL  = 30 * time.Second   // lifetime of the alive marker; consumers renew it every AliveTTL/3
	Reclaim   = 30 * time.Second   // entries idle for longer than this are taken over and retried by an instance of the same group
	MaxAge    = 5 * time.Minute    // entries written longer ago than this are no longer processed
	// MaxPayloadBytes bounds one message body. Every stream is capped by entry count (MaxLen), so this keeps the memory
	// a stream can take on the shared Redis bounded (about MaxLen × MaxPayloadBytes). Switchboard limits client frames
	// to at most 1 MiB, and its envelope adds well under 1 MiB.
	MaxPayloadBytes = 2 << 20

	// logEvery bounds lines that an outage or a backlog could repeat (Redis errors, dropped entries): the first is
	// written at once, later ones at most once per interval with the number held back.
	logEvery = 30 * time.Second
)

// ErrPayloadTooLarge is returned by Publish for a payload above MaxPayloadBytes (nothing is written).
var ErrPayloadTooLarge = errors.New("svcstream: payload too large")

// StreamKey is the stream of service.
func StreamKey(service string) string { return Prefix + ":stream:" + service }

// AliveKey is the marker that service has a consumer online.
func AliveKey(service string) string { return Prefix + ":alive:" + service }

// Publish appends one message to the stream of service (used by Switchboard). The stream is created when the consumer creates the group; if it does not exist an error is returned and no orphan stream is created.
// A payload above MaxPayloadBytes is refused with ErrPayloadTooLarge.
func Publish(ctx context.Context, c redis.Cmdable, service string, payload []byte) error {
	if len(payload) > MaxPayloadBytes {
		return fmt.Errorf("%w: %d bytes, max %d", ErrPayloadTooLarge, len(payload), MaxPayloadBytes)
	}
	stream := StreamKey(service)
	err := c.XAdd(ctx, &redis.XAddArgs{
		Stream: stream, NoMkStream: true, MaxLen: MaxLen, Approx: true,
		Values: map[string]any{"payload": payload},
	}).Err()
	if errors.Is(err, redis.Nil) {
		return fmt.Errorf("svcstream: stream %s not provisioned (no consumer has started)", stream)
	}
	return err
}

// Lookup returns the category → service registrations and which of those services currently have a consumer online (used by Switchboard; two round trips).
func Lookup(ctx context.Context, c redis.Cmdable) (routes map[string]string, alive map[string]bool, err error) {
	routes, err = c.HGetAll(ctx, RoutesKey).Result()
	if err != nil || len(routes) == 0 {
		return routes, map[string]bool{}, err
	}
	pipe := c.Pipeline()
	cmds := make(map[string]*redis.IntCmd)
	for _, svc := range routes {
		if _, ok := cmds[svc]; !ok {
			cmds[svc] = pipe.Exists(ctx, AliveKey(svc))
		}
	}
	if _, err = pipe.Exec(ctx); err != nil {
		return nil, nil, err
	}
	alive = make(map[string]bool, len(cmds))
	for svc, cmd := range cmds {
		alive[svc] = cmd.Val() > 0
	}
	return routes, alive, nil
}

// Consumer is the consume loop on the business service side, one per instance.
//
// Note: every process start leaves one consumer name in the consumer group (it has no pending entries and does not affect delivery); clean them up with XGROUP DELCONSUMER by idle time when needed.
type Consumer struct {
	Client     redis.UniversalClient
	Service    string   // stream name, usually the service's main category
	Categories []string // categories handled by this service, registered in RoutesKey
	Name       string   // this instance's name within the consumer group (instance ID)
	// Handle processes one message body: returning nil means ACK; returning an error (or panicking) leaves the entry to be retried after Reclaim, until MaxAge.
	Handle func(ctx context.Context, payload []byte) error
	// Logger receives leveled diagnostics: Error for entries dropped for good (older than MaxAge, or without payload)
	// and for a recovered Handle panic (with the stack), Warn for Redis errors that are retried (both rate-limited),
	// Debug for each failed Handle left for retry. When nil, Logf is used; when both are nil, logsink.Default().
	Logger logsink.Logger
	// Logf is the older level-less form of Logger, kept for compatibility: it receives the Info / Warn / Error lines
	// only (see logsink.FromLogf).
	Logf func(format string, args ...any)

	reclaim, maxAge time.Duration // for tests; zero values mean Reclaim / MaxAge
	lim             *consumerLimits
}

// consumerLimits are the rate limits of one Run.
type consumerLimits struct {
	read, keepAlive, reclaim, ack, stale, empty logsink.Limiter
}

func (c Consumer) log() logsink.Logger { return logsink.Resolve(c.Logger, c.Logf) }

func (c Consumer) limits() *consumerLimits {
	if c.lim == nil {
		return &consumerLimits{} // only for a Consumer used without Run
	}
	return c.lim
}

// warnLimited writes a rate-limited Warn for a Redis error that is retried; cancellation is not logged.
func (c Consumer) warnLimited(l *logsink.Limiter, msg string, err error, args ...any) {
	if errors.Is(err, context.Canceled) {
		return // shutting down: not an error
	}
	if ok, held := l.Allow(logEvery); ok {
		kv := append([]any{"service", c.Service}, args...)
		c.log().Warn(msg, append(kv, "err", logmask.Error(err), "suppressed", held)...)
	}
}

// Run creates the consumer group (already existing counts as success), registers the categories and keeps renewing the alive marker, reads new messages and hands them to Handle,
// and periodically takes over entries idle for longer than Reclaim; on Redis errors it retries with backoff, and it blocks until ctx ends.
func (c Consumer) Run(ctx context.Context) error {
	if c.Client == nil || c.Service == "" || c.Name == "" || c.Handle == nil || len(c.Categories) == 0 {
		return fmt.Errorf("svcstream: Client, Service, Name, Handle and Categories are required")
	}
	c.Logger = logsink.Resolve(c.Logger, c.Logf)
	c.lim = &consumerLimits{}
	if c.reclaim <= 0 {
		c.reclaim = Reclaim
	}
	if c.maxAge <= 0 {
		c.maxAge = MaxAge
	}
	stream := StreamKey(c.Service)
	for err := c.register(ctx); err != nil; err = c.register(ctx) {
		c.warnLimited(&c.lim.read, "svcstream: register failed, retrying in 1s", err)
		if !sleep(ctx, time.Second) {
			return ctx.Err()
		}
	}
	go func() {
		t := time.NewTicker(AliveTTL / 3)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				// Self-healing along the way: recreate the stream or consumer group after it was deleted (e.g. FLUSHDB)
				if err := c.register(ctx); err != nil && ctx.Err() == nil {
					c.warnLimited(&c.lim.keepAlive, "svcstream: keep-alive failed, retrying", err)
				}
			}
		}
	}()

	lastReclaim := time.Now()
	for ctx.Err() == nil {
		res, err := c.Client.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: Group, Consumer: c.Name, Streams: []string{stream, ">"}, Count: 16, Block: 2 * time.Second,
		}).Result()
		switch {
		case err == nil:
			for _, s := range res {
				for _, m := range s.Messages {
					c.process(ctx, stream, m)
				}
			}
		case errors.Is(err, redis.Nil) || ctx.Err() != nil:
		default:
			c.warnLimited(&c.lim.read, "svcstream: read failed, retrying in 1s", err)
			if strings.HasPrefix(err.Error(), "NOGROUP") {
				_ = c.register(ctx)
			}
			sleep(ctx, time.Second)
		}
		if time.Since(lastReclaim) >= c.reclaim/2 {
			lastReclaim = time.Now()
			c.reclaimIdle(ctx, stream)
		}
	}
	return ctx.Err()
}

// register creates the group first (so that the group already exists when Switchboard picks this stream), then registers the categories and the alive marker.
func (c Consumer) register(ctx context.Context) error {
	err := c.Client.XGroupCreateMkStream(ctx, StreamKey(c.Service), Group, "$").Err()
	if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
		return err
	}
	pipe := c.Client.Pipeline()
	for _, cat := range c.Categories {
		pipe.HSet(ctx, RoutesKey, cat, c.Service)
	}
	pipe.Set(ctx, AliveKey(c.Service), c.Name, AliveTTL)
	_, err = pipe.Exec(ctx)
	return err
}

// reclaimIdle takes over the group's entries idle for longer than reclaim (including the ones this instance itself failed to process) and reprocesses them one by one.
func (c Consumer) reclaimIdle(ctx context.Context, stream string) {
	start := "0-0"
	for ctx.Err() == nil {
		msgs, next, err := c.Client.XAutoClaim(ctx, &redis.XAutoClaimArgs{
			Stream: stream, Group: Group, Consumer: c.Name, MinIdle: c.reclaim, Start: start, Count: 16,
		}).Result()
		if err != nil {
			c.warnLimited(&c.limits().reclaim, "svcstream: reclaim failed, retrying", err)
			return
		}
		for _, m := range msgs {
			c.process(ctx, stream, m)
		}
		if next == "0-0" {
			return
		}
		start = next
	}
}

// process handles one entry: expired or malformed entries are ACKed and discarded right away; otherwise it ACKs only when Handle succeeds.
func (c Consumer) process(ctx context.Context, stream string, m redis.XMessage) {
	if age := time.Since(entryTime(m.ID)); age > c.maxAge {
		// The message is lost: it was not handled successfully within maxAge.
		if ok, held := c.limits().stale.Allow(logEvery); ok {
			c.log().Error("svcstream: entry dropped unhandled, older than max age",
				"service", c.Service, "id", m.ID, "age", age.Round(time.Second).String(), "suppressed", held)
		}
		c.ack(ctx, stream, m.ID)
		return
	}
	payload, _ := m.Values["payload"].(string)
	if payload == "" {
		if ok, held := c.limits().empty.Allow(logEvery); ok {
			c.log().Error("svcstream: entry dropped, no payload", "service", c.Service, "id", m.ID, "suppressed", held)
		}
		c.ack(ctx, stream, m.ID)
		return
	}
	if err := c.handle(ctx, m.ID, []byte(payload)); err != nil {
		c.log().Debug("svcstream: handle failed, entry left for retry",
			"service", c.Service, "id", m.ID, "retry_after", c.reclaim.String(), "err", logmask.Error(err))
		return
	}
	c.ack(ctx, stream, m.ID)
}

// handle runs Handle; a panic is logged with its stack and turned into an error, so the entry is retried and the
// consumer keeps running.
func (c Consumer) handle(ctx context.Context, id string, payload []byte) (err error) {
	defer func() {
		if r := recover(); r != nil {
			c.log().Error("svcstream: handler panic recovered, entry left for retry",
				"service", c.Service, "id", id, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return c.Handle(ctx, payload)
}

// ack uses a context that is not cancelled with ctx: processed entries must be acknowledged even during shutdown, otherwise an instance of the same group would process them again.
func (c Consumer) ack(ctx context.Context, stream, id string) {
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := c.Client.XAck(actx, stream, Group, id).Err(); err != nil {
		c.warnLimited(&c.limits().ack, "svcstream: ack failed, entry will be redelivered", err, "id", id)
	}
}

// entryTime takes the millisecond timestamp of the entry ID ("<ms>-<seq>").
func entryTime(id string) time.Time {
	ms, _ := strconv.ParseInt(strings.SplitN(id, "-", 2)[0], 10, 64)
	return time.UnixMilli(ms)
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
