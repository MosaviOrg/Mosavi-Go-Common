package switchboard

import (
	"crypto/tls"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// newRedisClient builds a Redis client from cfg. The returned client must be closed after use.
func newRedisClient(cfg RedisConfig) (*redis.Client, error) {
	if cfg.Addr == "" {
		return nil, fmt.Errorf("switchboard: RedisConfig.Addr is required")
	}
	opts := &redis.Options{
		Addr:     cfg.Addr,
		Password: cfg.Password,
		DB:       cfg.DB,
	}
	if cfg.TLS {
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return redis.NewClient(opts), nil
}
