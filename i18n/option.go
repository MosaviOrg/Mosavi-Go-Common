package i18n

import (
	"net/http"
	"time"
)

// Logger is the interface of the injected logger (the ContextLogger of go-common/log satisfies it).
// When none is injected the internal nopLogger is used, whose methods are all no-ops.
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
	defaultRefreshInterval = 5 * time.Minute
	defaultTimeout         = 5 * time.Second
	defaultLang            = "en"
)

// config is the internal configuration; callers modify it through Options
type config struct {
	source          string
	scope           string
	refreshInterval time.Duration
	httpClient      *http.Client
	timeout         time.Duration
	defaultLang     string
	fallbackChain   []string
	logger          Logger
	onRefreshError  func(error)
	cacheFile       string
}

func defaultConfig() *config {
	return &config{
		refreshInterval: defaultRefreshInterval,
		timeout:         defaultTimeout,
		defaultLang:     defaultLang,
		fallbackChain:   []string{"en"},
		logger:          nopLogger{},
	}
}

// Option is a functional option
type Option func(*config)

// WithSource sets the base URL of the i18n bundle server (e.g. http://host:8080).
// The module appends the fixed path /moss/api/v1/i18n/bundle internally (see the README for the endpoint contract).
func WithSource(baseURL string) Option {
	return func(cfg *config) {
		cfg.source = baseURL
	}
}

// WithScope sets the namespace filter (reserved; passed through as the ?scope= query).
// A server may ignore it; the default is empty (everything).
func WithScope(scope string) Option {
	return func(cfg *config) {
		cfg.scope = scope
	}
}

// WithRefreshInterval sets the periodic refresh interval (default 5m); non-positive values are ignored.
func WithRefreshInterval(d time.Duration) Option {
	return func(cfg *config) {
		if d > 0 {
			cfg.refreshInterval = d
		}
	}
}

// WithHTTPClient injects a custom *http.Client; once injected, WithTimeout no longer takes effect.
func WithHTTPClient(c *http.Client) Option {
	return func(cfg *config) {
		cfg.httpClient = c
	}
}

// WithTimeout sets the timeout of a single fetch (default 5s); it is also the upper bound of the periodic-refresh ctx timeout.
// When an HTTPClient is injected: the HTTP-level timeout follows that client's Timeout, and the periodic-refresh ctx uses its Timeout as well.
// Non-positive values are ignored.
func WithTimeout(d time.Duration) Option {
	return func(cfg *config) {
		if d > 0 {
			cfg.timeout = d
		}
	}
}

// WithDefaultLang sets the target language used when ctx has no language / it is unrecognized (default en).
func WithDefaultLang(lang string) Option {
	return func(cfg *config) {
		if lang != "" {
			cfg.defaultLang = lang
		}
	}
}

// WithFallbackChain sets the fallback chain used when the target language lacks the key (default [en]).
// nil is ignored; an empty slice means no extra fallback (source → key still applies).
func WithFallbackChain(chain []string) Option {
	return func(cfg *config) {
		if chain != nil {
			cfg.fallbackChain = chain
		}
	}
}

// WithLogger injects a logger (default nopLogger).
func WithLogger(l Logger) Option {
	return func(cfg *config) {
		if l != nil {
			cfg.logger = l
		}
	}
}

// WithOnRefreshError registers a refresh-failure hook (fired when a periodic refresh fails to fetch; failures of a synchronous Refresh are handled through the returned error).
func WithOnRefreshError(fn func(error)) Option {
	return func(cfg *config) {
		if fn != nil {
			cfg.onRefreshError = fn
		}
	}
}

// WithCacheFile enables local cache persistence: every successful refresh writes a snapshot to path;
// the file is preloaded at startup, and when the bundle server cannot be reached the last usable cache is used as a fallback (instead of an empty snapshot returning keys).
// Default is empty (no persistence). The directory must already exist.
func WithCacheFile(path string) Option {
	return func(cfg *config) {
		cfg.cacheFile = path
	}
}
