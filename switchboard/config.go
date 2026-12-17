package switchboard

import "time"

// Config describes the runtime parameters of a Switchboard integration client.
// Applications usually build this struct after loading their own config file / environment variables and pass it to New.
type Config struct {
	// Category is the category under which this service instance registers with Switchboard.
	// It is also the name of the service stream: Run consumes gwsvc:stream:{Category} and registers
	// Category → Category in gwsvc:routes (package svcstream).
	// pre / prod isolation is controlled through this field by the deployment, e.g. a prod deployment uses "channel"
	// and a pre deployment uses "pre-channel". The Switchboard server reads the registered categories from gwsvc:routes
	// to decide which categories have a pre-* variant; the SDK itself is not aware of the environment.
	Category string

	// InstanceID is the unique identifier of this service process; it is this instance's consumer name in the
	// svcstream consumer group. When left empty the SDK detects it automatically in the following order:
	//   1. ECS_CONTAINER_METADATA_URI_V4 → the last segment of the TaskARN from the task metadata
	//   2. the HOSTNAME environment variable
	//   3. a random UUID (fallback; changes on restart)
	InstanceID string

	// Redis is the Redis that holds the service streams (svcstream), the push shard streams and the gateway registry
	// (pushstream). It must be the same Redis DB that Switchboard and ws-gateway use for these keys.
	Redis RedisConfig

	// When StreamServiceNsec is non-empty, pushes of Config.Category are delivered to every recipient as an encrypted frame
	// (application-layer encryption for group-chat / channel-chat with the service private key MosaviServiceNsec).
	// New rejects a value that is not a valid private key; a push that cannot be encrypted is not sent (no plaintext fallback).
	// See pushstream.Forward.
	StreamServiceNsec string

	// BroadcastConcurrency is the size of the outbound worker pool of Broadcast.
	// Inbound Handler dispatch is not affected by this field.
	// The zero value means the default, 50.
	BroadcastConcurrency int

	// DispatchTimeout is the timeout of the Handler callback for a single Direction A message.
	// The zero value means the default, 30s.
	DispatchTimeout time.Duration

	// Logger is used for the library's observability logs; noop when left nil.
	// The library code never writes directly to stdout / stderr.
	Logger Logger

	// Metrics is used for the library's metrics; noop when left nil.
	Metrics Metrics
}

// RedisConfig describes the Redis connection parameters.
type RedisConfig struct {
	// Addr has the form "host:port". Required.
	Addr string
	// An empty Password means no password.
	Password string
	// DB is the number of the Redis logical database to use, default 0.
	DB int
	// TLS controls whether TLS is enabled (with TLS 1.2 as the minimum version).
	// It usually has to be enabled for managed Redis clusters.
	TLS bool
}

// Default value constants. Changing a default is not a SemVer breaking change, but it must be mentioned in the release notes.
const (
	defaultBroadcastConcurrency = 50
	defaultDispatchTimeout      = 30 * time.Second
)

// withDefaults returns a copy of Config with the defaults applied; the argument is not modified.
func (c Config) withDefaults() Config {
	if c.BroadcastConcurrency == 0 {
		c.BroadcastConcurrency = defaultBroadcastConcurrency
	}
	if c.DispatchTimeout == 0 {
		c.DispatchTimeout = defaultDispatchTimeout
	}
	if c.Logger == nil {
		c.Logger = noopLogger{}
	}
	if c.Metrics == nil {
		c.Metrics = noopMetrics{}
	}
	return c
}
