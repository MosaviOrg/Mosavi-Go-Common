package relay

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"

	"github.com/nbd-wtf/go-nostr"

	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
)

// Publish synchronously publishes a single event to all configured relays, delivering concurrently, and returns per-relay results.
//
// An unsigned event (Sig=="") is signed automatically with SignKey; signed events are left alone. When SignKey
// is missing, a single Success=false result is returned and nothing is delivered.
//
// Delivery failures are not returned as an error; they are reported through PublishResult.Success / Error. A failure of any relay
// does not block the other relays.
//
// Error exposure semantics (compared with QueryEvents):
//   - this method only returns []PublishResult and has no separate error channel; configuration errors (no SignKey /
//     no Relays) are reported through a single synthetic failed result (RelayURL=""), so that callers can handle them the same way as real
//     relay failures;
//   - QueryEvents has a separate error channel: configuration errors go through error, runtime failures yield an empty slice.
//
// The two differ because the output shape of Publish is a per-relay list to begin with; forcing in an extra error
// channel would give callers one more branch to check; configuration errors can still be recognized by EventID + error type.
func (c *Client) Publish(ctx context.Context, event nostr.Event) []PublishResult {
	return c.publishOne(ctx, event)
}

// PublishMany synchronously publishes a batch of events; it loops over Publish internally and flattens the results.
//
// Events are not processed in parallel (parallelism across relays already happens inside Publish); callers may start their own
// goroutines to publish several events in parallel if needed.
//
// The results are flattened in the input order of events: first all relay results of events[0], then
// all relay results of events[1], and so on. The relay order within one event is not guaranteed
// (because of concurrent delivery). To look results up by EventID, callers index by result.EventID themselves.
func (c *Client) PublishMany(ctx context.Context, events []nostr.Event) []PublishResult {
	var all []PublishResult
	for _, e := range events {
		all = append(all, c.publishOne(ctx, e)...)
	}
	return all
}

// PublishAsync publishes asynchronously: ctx goes through WithoutCancel internally and the job is enqueued to the worker pool, so the HTTP handler
// returning does not affect delivery (only the trace values are propagated). It returns whether the job was enqueued.
//
//   - NonBlocking=false (default): blocks until enqueued or ctx is cancelled; returns false when ctx is cancelled.
//   - NonBlocking=true: returns false immediately when the queue is full.
//
// After the Client is closed it returns false immediately. Delivery failures (relay unreachable, etc.) are reported through the OnFailure
// hook, not through the return value.
//
// Concurrency safety: it holds the closeMu read lock throughout, which guarantees it never runs concurrently with Close (write lock) - send and
// close(queue) are strictly serialized, so there is neither a panic nor a data race visible to the race detector.
// A defer recover() is kept as an extra safety net so that a new panic path introduced by future code changes cannot bring the service down.
func (c *Client) PublishAsync(ctx context.Context, event nostr.Event) (enqueued bool) {
	c.closeMu.RLock()
	defer c.closeMu.RUnlock()
	if c.closed.Load() {
		return false
	}
	defer func() {
		// belt-and-suspenders: in theory the RWMutex already serializes send and close;
		// recover guards against new panic paths introduced by future refactors.
		if r := recover(); r != nil {
			c.cfg.Logger.Error("relay: publish async panic recovered, event not enqueued",
				"event_id", event.ID, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			enqueued = false
		}
	}()
	job := asyncJob{
		ctx:   context.WithoutCancel(ctx),
		event: event,
	}
	if c.cfg.NonBlocking {
		select {
		case c.queue <- job:
			return true
		default:
			return false
		}
	}
	select {
	case c.queue <- job:
		return true
	case <-ctx.Done():
		return false
	}
}

// publishOne is the internal delivery implementation shared by synchronous Publish / the asynchronous workers.
//
// Flow:
//  1. sign unsigned events automatically (return a single failure when there is no SignKey);
//  2. return a single failure when no Relays are configured;
//  3. deliver to all relays concurrently and aggregate the PublishResults; panics are turned into results by recover.
func (c *Client) publishOne(ctx context.Context, event nostr.Event) []PublishResult {
	if event.Sig == "" {
		if c.cfg.SignKey == "" {
			return []PublishResult{{
				EventID: event.ID,
				Success: false,
				Error:   errors.New("relay: event unsigned and no sign key configured"),
			}}
		}
		if err := event.Sign(c.cfg.SignKey); err != nil {
			return []PublishResult{{
				EventID: event.ID,
				Success: false,
				Error:   fmt.Errorf("relay: sign event: %w", err),
			}}
		}
	}

	if len(c.cfg.Relays) == 0 {
		return []PublishResult{{
			EventID: event.ID,
			Success: false,
			Error:   errEmptyRelays,
		}}
	}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results = make([]PublishResult, 0, len(c.cfg.Relays))
	)

	for _, url := range c.cfg.Relays {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			r := c.publishToRelay(ctx, url, event)
			mu.Lock()
			results = append(results, r)
			mu.Unlock()
		}(url)
	}
	wg.Wait()
	return results
}

// publishToRelay does Connect→Publish→Close for a single relay, with timeout and panic protection.
//
// Per-relay outcomes are Debug lines: the caller receives them in PublishResult (or through OnFailure on the
// asynchronous path) and logs them where it handles them.
func (c *Client) publishToRelay(ctx context.Context, url string, event nostr.Event) (result PublishResult) {
	result.RelayURL = url
	result.EventID = event.ID
	logURL := logmask.URL(url)

	defer func() {
		if pv := recover(); pv != nil {
			result.Success = false
			result.Error = fmt.Errorf("relay: publish panic: %v", pv)
			c.cfg.Logger.Error("relay: publish panic recovered", "url", logURL, "event_id", event.ID,
				"panic", fmt.Sprint(pv), "stack", string(debug.Stack()))
		}
	}()

	relayCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	r, err := connectRelay(relayCtx, url)
	if err != nil {
		err = redactURL(err, url, logURL)
		c.cfg.Logger.Debug("relay: connect failed", "url", logURL, "event_id", event.ID, "err", logmask.Error(err))
		result.Error = err
		return result
	}
	defer func() {
		if cerr := r.Close(); cerr != nil {
			c.cfg.Logger.Debug("relay: close failed", "url", logURL, "err", logmask.Error(redactURL(cerr, url, logURL)))
		}
	}()

	if err := r.Publish(relayCtx, event); err != nil {
		err = redactURL(err, url, logURL)
		c.cfg.Logger.Debug("relay: publish failed", "url", logURL, "event_id", event.ID, "err", logmask.Error(err))
		result.Error = err
		return result
	}

	c.cfg.Logger.Debug("relay: publish ok", "url", logURL, "event_id", event.ID)
	result.Success = true
	return result
}
