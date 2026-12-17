package relayrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// Identity is the edge-authenticated caller the gateway forwards on every
// request. Pubkey must be non-empty or the relay's scope policy silently
// disables itself.
type Identity struct {
	Pubkey  string
	RealIP  string
	TraceID string
}

// Caller is the typed client of the relay internal HTTP API.
type Caller struct {
	baseURL        string
	secret         string
	publishTimeout time.Duration
	queryTimeout   time.Duration
	hc             *http.Client
}

// New builds a Caller. publishTimeout bounds events/batch/count/req-accept
// calls; queryTimeout bounds /query history calls. Both are total per-attempt
// deadlines (a retried attempt gets a fresh window).
func New(baseURL, secret string, publishTimeout, queryTimeout time.Duration) *Caller {
	return &Caller{
		baseURL:        baseURL,
		secret:         secret,
		publishTimeout: publishTimeout,
		queryTimeout:   queryTimeout,
		hc:             &http.Client{},
	}
}

// Publish stores one event (raw event object bytes, passed through verbatim).
func (c *Caller) Publish(ctx context.Context, id Identity, rawEvent json.RawMessage) (OKResult, error) {
	var out OKResult
	err := c.callID(ctx, id, PathEvents, []byte(rawEvent), c.publishTimeout, &out)
	return out, err
}

// PublishBatch stores a batch; the body is the raw JSON array of events.
func (c *Caller) PublishBatch(ctx context.Context, id Identity, rawEvents []json.RawMessage) (BatchResponse, error) {
	body, err := json.Marshal(rawEvents)
	if err != nil {
		return BatchResponse{}, fmt.Errorf("relayrpc: marshal batch: %w", err)
	}
	var out BatchResponse
	err = c.callID(ctx, id, PathEventsBatch, body, c.publishTimeout, &out)
	return out, err
}

// Count runs COUNT admission + counting.
func (c *Caller) Count(ctx context.Context, id Identity, filters []json.RawMessage) (CountResponse, error) {
	var out CountResponse
	err := c.filtersCall(ctx, id, PathCount, filters, c.publishTimeout, &out)
	return out, err
}

// ReqAccept runs the full REQ admission chain.
func (c *Caller) ReqAccept(ctx context.Context, id Identity, filters []json.RawMessage) (ReqAcceptResponse, error) {
	var out ReqAcceptResponse
	err := c.filtersCall(ctx, id, PathReqAccept, filters, c.publishTimeout, &out)
	return out, err
}

// QueryHistory fetches stored events via /query. It fails on any of: HTTP
// transport/status error, business code != 0, or failed_filters > 0 (the
// additive partial-failure signal) — an incomplete history must never be
// mistaken for a short one.
func (c *Caller) QueryHistory(ctx context.Context, id Identity, filters []json.RawMessage) ([]json.RawMessage, error) {
	var out QueryResponse
	if err := c.filtersCall(ctx, id, PathQuery, filters, c.queryTimeout, &out); err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("relayrpc: query code %d: %s", out.Code, out.Msg)
	}
	if out.FailedFilters > 0 {
		return nil, fmt.Errorf("relayrpc: query had %d failed filters", out.FailedFilters)
	}
	return out.Data, nil
}

func (c *Caller) filtersCall(ctx context.Context, id Identity, path string, filters []json.RawMessage, timeout time.Duration, out any) error {
	body, err := json.Marshal(FiltersRequest{Filters: filters})
	if err != nil {
		return fmt.Errorf("relayrpc: marshal filters: %w", err)
	}
	return c.callID(ctx, id, path, body, timeout, out)
}

func (c *Caller) callID(ctx context.Context, id Identity, path string, body []byte, timeout time.Duration, out any) error {
	err := c.doOnce(ctx, id, path, body, timeout, out)
	if err == nil || !retryable(ctx, err) {
		return err
	}
	// Connection-level failure before any response bytes: one retry.
	return c.doOnce(ctx, id, path, body, timeout, out)
}

// retryable reports whether err is a connection-level failure (no response
// bytes read) that is safe to retry once. Timeouts and context cancellation
// mean the outcome is unknown and are never retried.
func retryable(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return false
	}
	var se *statusError
	if errors.As(err, &se) {
		return false // a status line arrived; the request reached the server
	}
	var de *decodeError
	return !errors.As(err, &de) // response bytes arrived but were malformed: not retryable
}

type statusError struct{ status int }

func (e *statusError) Error() string { return fmt.Sprintf("relayrpc: HTTP %d", e.status) }

type decodeError struct{ err error }

func (e *decodeError) Error() string { return "relayrpc: decode response: " + e.err.Error() }
func (e *decodeError) Unwrap() error { return e.err }

func (c *Caller) doOnce(ctx context.Context, id Identity, path string, body []byte, timeout time.Duration, out any) error {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(cctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("relayrpc: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.secret != "" {
		req.Header.Set(HeaderSecret, c.secret)
	}
	if id.Pubkey != "" {
		req.Header.Set(HeaderPubkey, id.Pubkey)
	}
	if id.RealIP != "" {
		req.Header.Set(HeaderRealIP, id.RealIP)
	}
	if id.TraceID != "" {
		req.Header.Set(HeaderTraceID, id.TraceID)
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("relayrpc: %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("relayrpc: %s: %w", path, &statusError{status: resp.StatusCode})
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("relayrpc: %s: %w", path, &decodeError{err: err})
	}
	return nil
}
