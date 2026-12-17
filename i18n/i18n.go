// Package i18n is the consumer-side module for localized text: it pulls the full text snapshot from the read-only bundle endpoint
// of an i18n bundle server (GET {source}/moss/api/v1/i18n/bundle, contract in the README), caches it in memory and renders it in the user's language.
//
// Design notes:
//   - a single source of truth for the data: the bundle server and its bundle snapshot
//   - Client + Option shape, aligned with notification / relay
//   - atomic.Pointer snapshot; the read path (T / TLang) is lock-free; a single periodic-refresh goroutine writes
//   - when the bundle server is flaky (fetch failure / 304) the old snapshot is kept and business reads are unaffected
//   - T(ctx, key, args...) renders by ctx.UserAgent.Language; TLang takes the language explicitly
package i18n

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
)

// Client is the i18n text client.
//
// Construct it with New(opts...); hook Start into fx OnStart (initial refresh + start periodic refresh)
// and Close into fx OnStop (stops the refresh goroutine). The read path T / TLang is concurrency-safe and lock-free.
type Client struct {
	cfg        *config
	httpClient *http.Client

	snap atomic.Pointer[snapshot]

	refreshTimeout time.Duration // upper bound of the periodic-refresh ctx timeout (resolved in New from the injected client)

	refreshMu sync.Mutex // serializes refreshes and protects etag
	etag      string     // last ETag, protected by refreshMu

	startOnce sync.Once
	closeOnce sync.Once
	closeCh   chan struct{}
	wg        sync.WaitGroup
}

// New constructs a Client. Defaults: refresh interval 5m / timeout 5s / defaultLang=en / fallbackChain=[en] / nopLogger.
// No network request is made at construction; the initial refresh happens in Start.
func New(opts ...Option) *Client {
	cfg := defaultConfig()
	for _, opt := range opts {
		opt(cfg)
	}
	httpClient := cfg.httpClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: cfg.timeout}
	}
	// Upper bound of the periodic-refresh ctx timeout: when a custom client is injected its Timeout wins (so it is not cut short by the default 5s),
	// otherwise cfg.timeout is used; this keeps it as strict as a manual Refresh(ctx).
	refreshTimeout := cfg.timeout
	if cfg.httpClient != nil && cfg.httpClient.Timeout > 0 {
		refreshTimeout = cfg.httpClient.Timeout
	}
	return &Client{
		cfg:            cfg,
		httpClient:     httpClient,
		refreshTimeout: refreshTimeout,
		closeCh:        make(chan struct{}),
	}
}

// Start does the first synchronous fetch + starts the periodic refresh goroutine (hook into fx OnStart).
//
// If WithCacheFile is configured, the local cache is preloaded first as the initial snapshot (so that text is available when the bundle server is unreachable);
// then the initial refresh runs: on success the snapshot is updated and written to disk, on 304 it is kept, and on failure the (preloaded) cache is kept.
// A failed initial refresh returns the error (passed through so the caller can observe it); the periodic refresh goroutine starts whether or not the initial refresh succeeds.
// Only the first of multiple calls takes effect.
func (c *Client) Start(ctx context.Context) error {
	var firstErr error
	c.startOnce.Do(func() {
		// Preload the local cache as a fallback
		if snap, err := c.loadCache(); err == nil && snap != nil {
			c.snap.Store(snap)
			c.etag = snap.etag
			c.cfg.logger.Debugf("i18n: preloaded local cache version=%s", snap.version)
		}
		firstErr = c.Refresh(ctx)
		c.wg.Add(1)
		go c.refreshLoop()
	})
	return firstErr
}

// Refresh triggers one refresh manually: it fetches the bundle and atomically replaces the snapshot if the version changed.
// On fetch failure / 304 the old snapshot is kept. It may be called concurrently (serialized internally).
func (c *Client) Refresh(ctx context.Context) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	snap, changed, err := c.fetchBundle(ctx, c.etag)
	if err != nil {
		return err
	}
	if !changed { // 304: keep the old snapshot
		return nil
	}
	c.snap.Store(snap)
	c.etag = snap.etag
	c.saveCache(snap) // persist the latest usable snapshot as a fallback for restarts / when the bundle server is unreachable
	return nil
}

// refreshLoop is the periodic refresh loop; it runs until Close.
func (c *Client) refreshLoop() {
	defer c.wg.Done()
	t := time.NewTicker(c.cfg.refreshInterval)
	defer t.Stop()
	for {
		select {
		case <-c.closeCh:
			return
		case <-t.C:
			ctx, cancel := context.WithTimeout(context.Background(), c.refreshTimeout)
			err := c.Refresh(ctx)
			cancel()
			if err != nil {
				// The error may carry the configured source URL (a *url.Error or a parse error): log it cleaned.
				c.cfg.logger.Warnf("i18n: refresh failed, keeping the current bundle: %s", logmask.Error(err))
				if c.cfg.onRefreshError != nil {
					c.cfg.onRefreshError(err)
				}
			}
		}
	}
}

// Close stops the refresh goroutine (hook into fx OnStop). It waits for the goroutine to exit or for ctx to time out.
// Only the first of multiple calls takes effect.
func (c *Client) Close(ctx context.Context) error {
	c.closeOnce.Do(func() {
		close(c.closeCh)
	})
	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("i18n: close timeout: %w", ctx.Err())
	}
}

// Version returns the version key of the current snapshot (empty string when there is no snapshot); meant for observability.
func (c *Client) Version() string {
	if s := c.snap.Load(); s != nil {
		return s.version
	}
	return ""
}

// EnabledLanguages returns the list of enabled language codes of the current snapshot (nil when there is no snapshot).
func (c *Client) EnabledLanguages() []string {
	s := c.snap.Load()
	if s == nil {
		return nil
	}
	codes := make([]string, 0, len(s.languages))
	for _, l := range s.languages {
		if l.Enabled {
			codes = append(codes, l.Code)
		}
	}
	return codes
}
