package pushstream

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
	"github.com/MosaviOrg/Mosavi-Go-Common/logsink"
)

// registryLogEvery bounds the registry error line while Redis is unreachable.
const registryLogEvery = 30 * time.Second

// A holder is the party that holds client connections and does the final delivery: the ws-gateway instances, and the
// Switchboard instances that receive on behalf of directly connected clients. After reading an entry, the shard owner delivers it to its local connections and forwards it to the other holders in the registry.
// This file holds the rules shared by holders: device matching, the forwarding wire format and registry maintenance.
// Every matching connection receives Message.Payload as is; the client's User-Agent plays no part in delivery.

// ForDevice reports whether a connection with Device-Id deviceID is within the device scope of this push. The producer supplies the SB device ID
// {uuid}_{RFC3339Nano} (SB requires Device-Id to be a UUID, so the first "_" is the separator); all connections of the device are matched on the uuid part.
func (m Message) ForDevice(deviceID string) bool {
	same := func(producerID string) bool {
		base, _, _ := strings.Cut(producerID, "_")
		return deviceID != "" && base == deviceID
	}
	if m.DeviceID != "" && !same(m.DeviceID) {
		return false
	}
	return m.ExcludeDeviceID == "" || !same(m.ExcludeDeviceID)
}

// ForwardChannel is the Pub/Sub channel on which holder receives forwards. Pub/Sub is not scoped by DB, so holder must be globally unique.
func ForwardChannel(holder string) string { return Prefix + ":fwd:" + holder }

// forward is the forwarding wire format: the stream entry as read (entry ID + fields).
type forward struct {
	ID     string         `json:"id"`
	Values map[string]any `json:"v"`
}

// EncodeForward encodes a stream entry that was read into a forward message.
func EncodeForward(id string, values map[string]any) ([]byte, error) {
	return json.Marshal(forward{ID: id, Values: values})
}

// DecodeForward restores a forward message and returns the push and the original entry ID (the entry ID is the write time).
func DecodeForward(b []byte) (Message, string, error) {
	var f forward
	if err := json.Unmarshal(b, &f); err != nil {
		return Message{}, "", fmt.Errorf("pushstream: bad forward: %w", err)
	}
	m, err := Decode(f.Values)
	return m, f.ID, err
}

// Registry maintains the entries of one holder in the gateway registry: while holder holds a connection of a pubkey, RouteKey(pubkey) lists holder.
// Pubkeys marked by Touch are written or deleted immediately according to the current result of has; everything is rewritten once every 2×ttl (keys expire after 6×ttl),
// so lost writes or a flushed Redis heal by themselves; when Run ends all entries of holder are deleted.
type Registry struct {
	c       redis.Cmdable
	holder  string
	ttl     time.Duration
	has     func(pubkey string) bool
	onError func(error)
	logger  logsink.Logger
	errLog  logsink.Limiter

	mu    sync.Mutex
	dirty map[string]struct{}
	kick  chan struct{}
}

// SetLogger sets the logger for registry update failures (a rate-limited Warn; onError still sees every failure).
// Call it before Run. Default: logsink.Default().
func (r *Registry) SetLogger(l logsink.Logger) {
	r.logger = l
}

// NewRegistry creates a registry maintainer. has reports whether holder currently holds a connection of the given (lowercase) pubkey; onError may be nil.
func NewRegistry(c redis.Cmdable, holder string, ttl time.Duration, has func(pubkey string) bool, onError func(error)) *Registry {
	return &Registry{c: c, holder: holder, ttl: ttl, has: has, onError: onError,
		dirty: map[string]struct{}{}, kick: make(chan struct{}, 1)}
}

// Touch marks pubkey for refresh. It does not block and may be called while holding the connection-lifecycle lock.
func (r *Registry) Touch(pubkey string) {
	r.mu.Lock()
	r.dirty[strings.ToLower(pubkey)] = struct{}{}
	r.mu.Unlock()
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// Run processes marks and periodic refreshes until ctx ends; on exit it deletes all entries of holder.
func (r *Registry) Run(ctx context.Context) {
	tick := time.NewTicker(2 * r.ttl)
	defer tick.Stop()
	mine := map[string]struct{}{}
	for {
		select {
		case <-r.kick:
			r.flush(ctx, mine, false)
		case <-tick.C:
			r.flush(ctx, mine, true)
		case <-ctx.Done():
			dctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if len(mine) > 0 {
				pipe := r.c.Pipeline()
				for pk := range mine {
					pipe.HDel(dctx, RouteKey(pk), r.holder)
				}
				_, _ = pipe.Exec(dctx)
			}
			return
		}
	}
}

// flush writes the marked pubkeys according to the current result of has (with all, everything under holder as well).
func (r *Registry) flush(ctx context.Context, mine map[string]struct{}, all bool) {
	r.mu.Lock()
	dirty := r.dirty
	r.dirty = map[string]struct{}{}
	r.mu.Unlock()
	if all {
		for pk := range mine {
			dirty[pk] = struct{}{}
		}
	}
	if len(dirty) == 0 {
		return
	}
	pipe := r.c.Pipeline()
	for pk := range dirty {
		key := RouteKey(pk)
		if r.has(pk) {
			pipe.HSet(ctx, key, r.holder, "1")
			pipe.PExpire(ctx, key, 6*r.ttl)
			mine[pk] = struct{}{}
		} else {
			pipe.HDel(ctx, key, r.holder)
			delete(mine, pk)
		}
	}
	if _, err := pipe.Exec(ctx); err != nil && ctx.Err() == nil {
		if r.onError != nil {
			r.onError(err)
		}
		if ok, held := r.errLog.Allow(registryLogEvery); ok {
			logsink.Resolve(r.logger, nil).Warn("pushstream: registry update failed, retrying",
				"holder", r.holder, "pubkeys", len(dirty), "err", logmask.Error(err), "suppressed", held)
		}
		r.mu.Lock()
		for pk := range dirty {
			r.dirty[pk] = struct{}{}
		}
		r.mu.Unlock()
	}
}
