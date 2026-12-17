// Package shardlease implements the shard-claim layer of the sharded Redis
// Streams pipeline:
// N fixed streams carry business push messages, a fleet of consumer instances claims
// shards through expiring ownership marks, and crashed owners are taken over
// safely via the consumer group's pending-entries machinery (XAUTOCLAIM).
//
// Redis natively provides the hard part — per-group read positions, the
// pending-entries list that survives a consumer's death, XACK and the atomic
// XAUTOCLAIM transfer. This package adds only the thin allocation layer:
//
//   - liveness: each instance keeps an expiring presence key alive;
//   - ownership: one expiring mark per shard (SET NX PX + renewal), so a
//     shard has at most one reader at a time (per-user ordering depends on
//     this) — with the documented exception of the brief double-owner window
//     accepted by D7 (consumers must deduplicate by message id);
//   - fairness: on every renewal an instance computes its fair share
//     N / alive-instances and voluntarily stops renewing surplus shards, so
//     newly started instances always find shards to claim;
//   - takeover: a new owner first drains the previous owner's pending
//     entries (XAUTOCLAIM with a minimum idle time) before reading new ones.
//
// Streams are data keys inside Redis, not cloud resources: they are created
// by the application at startup via EnsureStreams (safe to run repeatedly
// and concurrently), never by infrastructure tooling, and never created or deleted at
// runtime (the fixed-N discipline that replaces Switchboard's
// queue-per-instance churn).
package shardlease

import (
	"context"
	"fmt"
	"hash/fnv"

	"github.com/redis/go-redis/v9"
)

// ShardOf maps a routing key (a user pubkey) to a shard index in [0, n).
// The function is part of the pipeline contract: producers and any future
// tooling must agree on it, so it must never change for a deployed stream
// set (changing it reshuffles per-user ordering guarantees).
func ShardOf(key string, n int) int {
	if n <= 0 {
		panic("shardlease: shard count must be positive")
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return int(h.Sum32() % uint32(n))
}

// StreamName returns the stream key for shard k under prefix, e.g.
// "push:shard:7".
func StreamName(prefix string, k int) string {
	return fmt.Sprintf("%s:shard:%d", prefix, k)
}

// EnsureStreams creates the N shard streams and their consumer group at
// application startup. Existing streams/groups are left untouched
// (BUSYGROUP is success), so the call is safe to repeat and to run from
// several instances at once. Runtime code must never create or delete
// shard streams.
func EnsureStreams(ctx context.Context, c redis.Cmdable, prefix, group string, n int) error {
	if n <= 0 {
		return fmt.Errorf("shardlease: shard count must be positive, got %d", n)
	}
	for k := 0; k < n; k++ {
		err := c.XGroupCreateMkStream(ctx, StreamName(prefix, k), group, "0").Err()
		if err != nil && !isBusyGroup(err) {
			return fmt.Errorf("shardlease: ensure shard %d: %w", k, err)
		}
	}
	return nil
}

func isBusyGroup(err error) bool {
	return err != nil && len(err.Error()) >= 9 && err.Error()[:9] == "BUSYGROUP"
}
