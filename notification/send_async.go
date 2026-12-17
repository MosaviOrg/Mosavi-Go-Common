package notification

import (
	"context"
	"net/http"
)

// SendAsync sends asynchronously: it enqueues the task for the worker pool to consume
//
// Behavior:
//   - **ctx only propagates the trace**: context.WithoutCancel(ctx) is applied internally,
//     so cancellation of ctx after the HTTP handler returns does not affect push delivery (key invariant)
//   - the queue-full policy is decided by WithNonBlocking:
//     true → returns enqueued=false immediately (the task is dropped)
//     false (default) → blocks until there is room
//   - returns enqueued=false when the Client is already closed
//
// Differences from synchronous Send:
//   - no error is returned; failures are reported through the OnFailure hook
//   - ctx does not affect delivery (it is only used to pass the trace fields to the logger)
func (c *Client) SendAsync(ctx context.Context, endpoint string, body []byte, headers http.Header) (enqueued bool) {
	if endpoint == "" {
		c.cfg.logger.Warnf("notification: SendAsync called with empty endpoint")
		return false
	}
	if c.isClosed() {
		c.cfg.logger.Warnf("notification: SendAsync called on closed client")
		return false
	}

	// Key invariant: ctx only propagates the trace; cancel/deadline are cut off
	detached := context.WithoutCancel(ctx)
	task := asyncTask{
		ctx:      detached,
		endpoint: endpoint,
		body:     body,
		headers:  headers,
	}

	if c.cfg.nonBlocking {
		// Non-blocking: drop when full
		select {
		case c.queue <- task:
			return true
		default:
			if ok, held := c.fullLog.Allow(failLogEvery); ok {
				c.cfg.logger.Warnf("notification: queue full (size=%d), task dropped (NonBlocking=true, suppressed=%d)", c.cfg.queueSize, held)
			}
			return false
		}
	}

	// Blocking mode: wait for room, but return immediately if the Client is closed while waiting
	select {
	case c.queue <- task:
		return true
	case <-c.closeCh:
		c.cfg.logger.Warnf("notification: client closed while waiting to enqueue")
		return false
	}
}
