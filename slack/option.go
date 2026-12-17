package slack

import (
	"net/http"
	"time"
)

// Logger is the interface of the injected logger (the ContextLogger of go-common/log satisfies it)
//
// Callers usually inject a *gclog.ContextLogger to get failure logs;
// When none is injected the internal nopLogger is used, whose methods are all no-ops
type Logger interface {
	Debugf(template string, args ...any)
	Warnf(template string, args ...any)
	Errorf(template string, args ...any)
}

// nopLogger is the default no-op implementation, which avoids nil panics
type nopLogger struct{}

func (nopLogger) Debugf(string, ...any) {}
func (nopLogger) Warnf(string, ...any)  {}
func (nopLogger) Errorf(string, ...any) {}

// Defaults
const (
	defaultTimeout   = 30 * time.Second
	defaultChunkSize = 3000
	defaultRetry     = 1
	defaultBackoff   = 100 * time.Millisecond
	defaultUserAgent = "Mosavi-Go-Common/0.1.0"
	defaultFormat    = FormatBlocks
)

// config is the internal configuration; callers modify it through Options
type config struct {
	httpClient *http.Client  // injected external client; created internally when nil
	timeout    time.Duration // effective only when no httpClient is injected
	chunkSize  int           // 0 = no chunking
	retry      int
	backoff    time.Duration // base retry backoff (exponential)
	userAgent  string
	format     Format
	logger     Logger
}

func defaultConfig() *config {
	return &config{
		timeout:   defaultTimeout,
		chunkSize: defaultChunkSize,
		retry:     defaultRetry,
		backoff:   defaultBackoff,
		userAgent: defaultUserAgent,
		format:    defaultFormat,
		logger:    nopLogger{},
	}
}

// Option is a functional option
type Option func(*config)

// WithHTTPClient injects a custom *http.Client
//
// Once injected, WithTimeout no longer takes effect (the Timeout field is held by the caller's Client)
func WithHTTPClient(c *http.Client) Option {
	return func(cfg *config) {
		cfg.httpClient = c
	}
}

// WithTimeout sets the default HTTP timeout (default 30s)
//
// Effective only when no HTTPClient is injected; non-positive values are ignored
func WithTimeout(d time.Duration) Option {
	return func(cfg *config) {
		if d > 0 {
			cfg.timeout = d
		}
	}
}

// WithChunkSize sets the chunk size (counted in runes; default 3000)
//
// 0 = chunking off (the whole text is sent as a single block / a single text)
// Negative values are ignored
func WithChunkSize(n int) Option {
	return func(cfg *config) {
		if n >= 0 {
			cfg.chunkSize = n
		}
	}
}

// WithRetry sets the number of retries on failure (default 1; not counting the first request)
func WithRetry(n int) Option {
	return func(cfg *config) {
		if n >= 0 {
			cfg.retry = n
		}
	}
}

// WithBackoff sets the base retry backoff (default 100ms)
//
// The Nth retry waits backoff << (N-1): 100ms / 200ms / 400ms ...
func WithBackoff(d time.Duration) Option {
	return func(cfg *config) {
		if d > 0 {
			cfg.backoff = d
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

// WithMessageFormat sets the request body format (default FormatBlocks)
func WithMessageFormat(f Format) Option {
	return func(cfg *config) {
		cfg.format = f
	}
}

// WithLogger injects a logger (default nopLogger)
//
// A nil argument is ignored
func WithLogger(l Logger) Option {
	return func(cfg *config) {
		if l != nil {
			cfg.logger = l
		}
	}
}
