package shardlease

import (
	"context"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// Producer appends messages to the shard streams. Business services use
// only this (and ShardOf implicitly): they never know which instance will
// consume a shard — that is the whole point of the decoupling (6.2).
type Producer struct {
	client redis.UniversalClient
	prefix string
	shards int
	maxLen int64
}

// NewProducer builds a producer for a provisioned stream set. maxLen is
// the approximate per-stream cap (XADD MAXLEN ~) and is MANDATORY: the
// streams live in a shared Redis and the cap is the replay window that
// keeps them from growing without bound (D7 hard constraint). Note that
// trimming does not spare unconsumed or pending entries — size maxLen well
// above the largest backlog you are willing to lose.
func NewProducer(client redis.UniversalClient, prefix string, shards int, maxLen int64) (*Producer, error) {
	if client == nil || prefix == "" || shards <= 0 {
		return nil, fmt.Errorf("shardlease: client, prefix and shards are required")
	}
	if maxLen <= 0 {
		return nil, fmt.Errorf("shardlease: maxLen is mandatory (replay window / OOM guard)")
	}
	return &Producer{client: client, prefix: prefix, shards: shards, maxLen: maxLen}, nil
}

// Publish appends one message routed by key (the target user's pubkey).
// Same key → same shard → per-user ordering (the property the lease layer
// exists to preserve). Returns the stream entry id. Publishing to a stream
// that was never provisioned fails (NoMkStream) instead of silently
// creating an orphan stream no consumer group reads.
func (p *Producer) Publish(ctx context.Context, key string, values map[string]any) (string, error) {
	if key == "" {
		return "", fmt.Errorf("shardlease: routing key must not be empty")
	}
	stream := StreamName(p.prefix, ShardOf(key, p.shards))
	id, err := p.client.XAdd(ctx, &redis.XAddArgs{
		Stream:     stream,
		NoMkStream: true,
		MaxLen:     p.maxLen,
		Approx:     true,
		Values:     values,
	}).Result()
	if errors.Is(err, redis.Nil) {
		// NOMKSTREAM on a missing key answers with a nil reply; name the
		// actual problem instead of surfacing a bare "redis: nil".
		return "", fmt.Errorf("shardlease: stream %s not provisioned (run EnsureStreams at startup): %w", stream, err)
	}
	return id, err
}
