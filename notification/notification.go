// Package notification provides an HTTP client for a push server (the service that relays pushes to devices)
//
// Design notes:
//   - body []byte is the interface boundary: the caller is responsible for JSON-serializing the business payload (including i18n mapping / field assembly)
//   - Client instance model: each instance has its own worker pool + queue; different business domains can use separate Clients
//   - the ctx of SendAsync only propagates the trace (context.WithoutCancel internally); the HTTP handler returning does not cancel the push
//   - the queue-full policy is configurable (WithNonBlocking); OnFailure fires only on the asynchronous path
//   - hook Close into fx OnStop; it waits for in-flight requests to finish or ctx to time out
package notification

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/logsink"
)

// failLogEvery bounds the lines that a push-server outage would repeat for every task (failures, full queue).
const failLogEvery = 10 * time.Second

// asyncTask wraps an asynchronous task: a worker takes it from the queue and runs it
type asyncTask struct {
	ctx      context.Context // already passed through WithoutCancel; only propagates the trace
	endpoint string
	body     []byte
	headers  http.Header
}

// Client is the Push Server client
//
// Construct it with New(opts...); it holds the worker pool + queue + httpClient
// Call Close(ctx) before shutdown to wait for in-flight requests; after Close, SendAsync returns enqueued=false
type Client struct {
	cfg        *config
	httpClient *http.Client

	queue   chan asyncTask
	workers sync.WaitGroup

	closeOnce sync.Once
	closeCh   chan struct{} // closed on Close so that the workers exit
	closed    chan struct{} // closed once Close has completed

	failLog logsink.Limiter // async task failures
	fullLog logsink.Limiter // tasks dropped on a full queue
}

// errClientClosed is an internal error: the Client was used after Close
var errClientClosed = errors.New("notification: client closed")

// New constructs a Client
//
// Defaults:
//   - 30s timeout / Concurrency=10 / QueueSize=1024 / NonBlocking=false
//   - Retry=0 / Backoff=100ms / "Mosavi-Go-Common/0.1.0" UA / nopLogger
func New(opts ...Option) *Client {
	cfg := defaultConfig()
	for _, opt := range opts {
		opt(cfg)
	}
	httpClient := cfg.httpClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: cfg.timeout}
	}

	c := &Client{
		cfg:        cfg,
		httpClient: httpClient,
		queue:      make(chan asyncTask, cfg.queueSize),
		closeCh:    make(chan struct{}),
		closed:     make(chan struct{}),
	}

	// Start the worker pool
	for i := 0; i < cfg.concurrency; i++ {
		c.workers.Add(1)
		go c.worker()
	}
	return c
}

// worker is the consume loop for asynchronous tasks
//
// Exit conditions:
//   - closeCh is closed (Close was called)
//   - the queue is empty and closeCh is closed (drain mode makes sure already-enqueued tasks are processed)
func (c *Client) worker() {
	defer c.workers.Done()
	for {
		select {
		case <-c.closeCh:
			// Drain the remaining tasks
			for {
				select {
				case task := <-c.queue:
					c.executeTask(task)
				default:
					return
				}
			}
		case task := <-c.queue:
			c.executeTask(task)
		}
	}
}

// executeTask runs a single asynchronous task (including retries + OnFailure reporting)
func (c *Client) executeTask(task asyncTask) {
	err := c.doWithRetry(task.ctx, task.endpoint, task.body, task.headers)
	if err != nil {
		// The push is lost after all retries: one Error per task, rate-limited while the push server is down
		// (OnFailure still sees every failure).
		if ok, held := c.failLog.Allow(failLogEvery); ok {
			c.cfg.logger.Errorf("notification: async push failed after all attempts (suppressed=%d): %v", held, err)
		}
		if c.cfg.onFailure != nil {
			c.cfg.onFailure(err)
		}
	}
}

// Close shuts down the Client
//
// Behavior:
//   - blocks further SendAsync enqueues (they return enqueued=false)
//   - waits until the workers have processed the already-enqueued tasks
//   - if ctx times out it stops waiting and tries to report the tasks left in the queue through OnFailure
//
// Safe to call again: only the first Close takes effect, later calls return nil
//
// Note (accuracy of the ctx-timeout path): "reporting drops" is best effort and not guaranteed to be exact.
// When the ctx timeout fires, workers may still be consuming the queue concurrently in drain mode;
// drainAndReportLost races with the workers on the same channel, so the outcome may be:
//   - some tasks are taken and run by workers (not counted in OnFailure)
//   - some tasks are read by drainAndReportLost and reported as dropped (they may or may not actually have run)
//
// Advice for callers: give ctx enough time (≥ Timeout × Concurrency is a safe choice)
// so that workers.Wait() finishes before ctx.Done(); the OnFailure count is for observability only
// and must not be relied on as an exact statement that "these tasks were definitely not delivered".
func (c *Client) Close(ctx context.Context) error {
	var err error
	c.closeOnce.Do(func() {
		close(c.closeCh) // tell the workers to exit
		done := make(chan struct{})
		go func() {
			c.workers.Wait()
			close(done)
		}()

		select {
		case <-done:
			// All workers have exited; cleanup is complete
		case <-ctx.Done():
			err = fmt.Errorf("notification: close timeout: %w", ctx.Err())
			// Timed out: report through OnFailure that the tasks left in the queue were dropped
			c.drainAndReportLost()
		}
		close(c.closed)
	})
	return err
}

// drainAndReportLost reports the tasks left in the queue as dropped through OnFailure after Close times out
//
// Note: workers may still be consuming concurrently; this is best effort and not guaranteed to be exact
func (c *Client) drainAndReportLost() {
	if c.cfg.onFailure == nil {
		return
	}
	for {
		select {
		case <-c.queue:
			c.cfg.onFailure(fmt.Errorf("notification: task dropped due to close timeout"))
		default:
			return
		}
	}
}

// isClosed reports whether the Client has started closing
func (c *Client) isClosed() bool {
	select {
	case <-c.closeCh:
		return true
	default:
		return false
	}
}
