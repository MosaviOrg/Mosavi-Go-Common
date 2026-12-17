package relay

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nbd-wtf/go-nostr"

	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
	"github.com/MosaviOrg/Mosavi-Go-Common/logsink"
)

const (
	defaultTimeout     = 5 * time.Second
	defaultConcurrency = 8
	defaultQueueSize   = 1024

	// failLogEvery bounds the Warn lines that a relay outage would repeat for every query or event.
	failLogEvery = 30 * time.Second
)

// Client is a client instance for Nostr relays.
//
// Construct it with New(opts...); the PublishAsync path starts Concurrency workers, and Close
// closes the queue and waits for in-flight jobs to finish (or ctx to time out).
//
// The synchronous paths (Publish / QueryEvents) do not depend on the worker pool and go concurrently to every URL in
// Relays; the asynchronous path goes through the worker pool, and ctx is enqueued after an internal WithoutCancel.
//
// closeMu serializes Close vs PublishAsync: Close only calls close(queue) after taking the write lock,
// and PublishAsync holds the read lock throughout, so send and close never run concurrently (race-clean).
type Client struct {
	cfg     Config
	queue   chan asyncJob
	wg      sync.WaitGroup
	closeMu sync.RWMutex
	closed  atomic.Bool

	queryFailLog logsink.Limiter // QueryEvents with no relay answering
	asyncFailLog logsink.Limiter // PublishAsync failures when no OnFailure hook is set
}

// asyncJob is the internal delivery unit of the asynchronous path.
type asyncJob struct {
	ctx   context.Context
	event nostr.Event
}

// New constructs a Client and starts the worker pool.
//
// Call Close to shut it down; calling Close repeatedly is safe (idempotent).
func New(opts ...Option) *Client {
	cfg := Config{
		Timeout:     defaultTimeout,
		Concurrency: defaultConcurrency,
		QueueSize:   defaultQueueSize,
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = defaultConcurrency
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = defaultQueueSize
	}
	if cfg.Logger == nil {
		cfg.Logger = noopLogger{}
	}

	c := &Client{
		cfg:   cfg,
		queue: make(chan asyncJob, cfg.QueueSize),
	}

	for i := 0; i < cfg.Concurrency; i++ {
		c.wg.Add(1)
		go c.worker()
	}
	return c
}

// Close shuts down the worker pool and waits for in-flight jobs to finish or ctx to time out.
//
// Meant to be hooked into fx OnStop; repeated calls are safe (idempotent) and the second call returns nil right away.
//
// When ctx times out, in-flight jobs are not interrupted (HTTP RelayConnect has its own short timeout), but
// Close returns ctx.Err so that the caller notices; the worker goroutines still end naturally.
func (c *Client) Close(ctx context.Context) error {
	if !c.closed.CompareAndSwap(false, true) {
		return nil
	}
	// The write lock waits for all in-flight PublishAsync calls to finish (they hold the read lock) before closing the queue;
	// later PublishAsync calls are also short-circuited by closed.Load() before they get the read lock.
	c.closeMu.Lock()
	close(c.queue)
	c.closeMu.Unlock()

	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// worker keeps consuming asyncJobs from the queue and, once delivery is done, calls OnFailure according to the PublishResults.
// Without an OnFailure hook nobody else sees the failures, so they are reported here as one rate-limited Warn per event.
func (c *Client) worker() {
	defer c.wg.Done()
	for job := range c.queue {
		results := c.publishOne(job.ctx, job.event)
		if c.cfg.OnFailure == nil {
			c.warnAsyncFailures(job.event.ID, results)
			continue
		}
		for _, r := range results {
			if !r.Success && r.Error != nil {
				c.cfg.OnFailure(r.Error)
			}
		}
	}
}

func (c *Client) warnAsyncFailures(eventID string, results []PublishResult) {
	failed := 0
	var firstErr error
	for _, r := range results {
		if !r.Success {
			if failed++; firstErr == nil {
				firstErr = r.Error
			}
		}
	}
	if failed == 0 {
		return
	}
	if ok, held := c.asyncFailLog.Allow(failLogEvery); ok {
		c.cfg.Logger.Warn("relay: async publish failed", "event_id", eventID, "failed", failed, "total", len(results),
			"first_err", logmask.Error(firstErr), "suppressed", held)
	}
}

// connectRelay opens a relay connection; a variable so that tests can make it fail or panic.
var connectRelay = nostr.RelayConnect

// redactURL returns err with every occurrence of the configured relay URL replaced by its logged form (scheme + host).
// go-nostr writes the full URL into its error texts, and a relay URL may carry a token in its path or query; the
// redacted error is what gets logged, kept as the first error of a summary and returned in PublishResult. errors.Is /
// errors.As still see the original error (Unwrap).
func redactURL(err error, raw, logged string) error {
	if err == nil || raw == "" || raw == logged {
		return err
	}
	msg := err.Error()
	if !strings.Contains(msg, raw) {
		return err
	}
	return &redactedError{msg: strings.ReplaceAll(msg, raw, logged), err: err}
}

type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// errEmptyRelays is used when no relay is configured: the synchronous path returns empty results and the asynchronous path triggers
// OnFailure with it.
var errEmptyRelays = errors.New("relay: no relays configured")
