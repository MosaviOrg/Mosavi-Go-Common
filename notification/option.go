package notification

import (
	"net/http"
	"time"
)

// Logger is the interface of the injected logger (the ContextLogger of go-common/log satisfies it)
//
// When none is injected the internal nopLogger is used, whose methods are all no-ops
type Logger interface {
	Debugf(template string, args ...any)
	Warnf(template string, args ...any)
	Errorf(template string, args ...any)
}

type nopLogger struct{}

func (nopLogger) Debugf(string, ...any) {}
func (nopLogger) Warnf(string, ...any)  {}
func (nopLogger) Errorf(string, ...any) {}

// Defaults
const (
	defaultTimeout     = 30 * time.Second
	defaultRetry       = 0
	defaultBackoff     = 100 * time.Millisecond
	defaultConcurrency = 10
	defaultQueueSize   = 1024
	defaultUserAgent   = "Mosavi-Go-Common/0.1.0"
)

// config is the internal configuration; callers modify it through Options
type config struct {
	httpClient  *http.Client
	timeout     time.Duration
	retry       int
	backoff     time.Duration
	concurrency int
	queueSize   int
	nonBlocking bool
	onFailure   func(error)
	logger      Logger
	userAgent   string
}

func defaultConfig() *config {
	return &config{
		timeout:     defaultTimeout,
		retry:       defaultRetry,
		backoff:     defaultBackoff,
		concurrency: defaultConcurrency,
		queueSize:   defaultQueueSize,
		nonBlocking: false,
		logger:      nopLogger{},
		userAgent:   defaultUserAgent,
	}
}

// Option is a functional option
type Option func(*config)

// WithHTTPClient injects a custom *http.Client
//
// Once injected, WithTimeout no longer takes effect (the timeout is held by the caller's Client)
func WithHTTPClient(c *http.Client) Option {
	return func(cfg *config) {
		cfg.httpClient = c
	}
}

// WithTimeout sets the default timeout of a single HTTP request (default 30s)
//
// Effective only when no HTTPClient is injected; non-positive values are ignored
func WithTimeout(d time.Duration) Option {
	return func(cfg *config) {
		if d > 0 {
			cfg.timeout = d
		}
	}
}

// WithRetry sets the number of retries on failure (default 0; not counting the first request)
//
// Synchronous Send and asynchronous SendAsync share this setting
func WithRetry(n int) Option {
	return func(cfg *config) {
		if n >= 0 {
			cfg.retry = n
		}
	}
}

// WithBackoff sets the base retry backoff (default 100ms; exponential backoff)
func WithBackoff(d time.Duration) Option {
	return func(cfg *config) {
		if d > 0 {
			cfg.backoff = d
		}
	}
}

// WithConcurrency sets the number of asynchronous workers (default 10)
//
// It only affects the SendAsync path; synchronous Send is not limited
// Non-positive values are ignored
func WithConcurrency(n int) Option {
	return func(cfg *config) {
		if n > 0 {
			cfg.concurrency = n
		}
	}
}

// WithQueueSize sets the capacity of the asynchronous queue (default 1024)
//
// What happens when the queue is full is decided by WithNonBlocking
// Non-positive values are ignored
func WithQueueSize(n int) Option {
	return func(cfg *config) {
		if n > 0 {
			cfg.queueSize = n
		}
	}
}

// WithNonBlocking sets the queue-full policy (default false)
//
//   - true: SendAsync returns enqueued=false immediately (the task is dropped)
//   - false: SendAsync blocks until there is room
func WithNonBlocking(b bool) Option {
	return func(cfg *config) {
		cfg.nonBlocking = b
	}
}

// WithOnFailure registers the asynchronous failure hook
//
// It fires only on the SendAsync path; failures of synchronous Send are handled through the returned error and are not reported again
// The hook is called in a worker goroutine; callers should make sure fn is non-blocking / goroutine-safe
func WithOnFailure(fn func(error)) Option {
	return func(cfg *config) {
		if fn != nil {
			cfg.onFailure = fn
		}
	}
}

// WithLogger injects a logger (default nopLogger)
func WithLogger(l Logger) Option {
	return func(cfg *config) {
		if l != nil {
			cfg.logger = l
		}
	}
}

// WithUserAgent sets the User-Agent header (default "Mosavi-Go-Common/0.1.0")
func WithUserAgent(ua string) Option {
	return func(cfg *config) {
		if ua != "" {
			cfg.userAgent = ua
		}
	}
}
