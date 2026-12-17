package notification

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
)

// Send synchronously sends an HTTP POST to endpoint
//
// Behavior:
//   - controlled by ctx (cancel / deadline take effect immediately)
//   - body is the already-serialized JSON bytes; the caller is responsible for serialization
//   - headers are extra HTTP headers (business fields such as Content-Type / Pubkey)
//   - on failure it retries up to Retry times and returns an error if it still fails
//   - ctx is honoured, so the trace chain and timeout control are consistent with the caller
//   - an HTTP status of 4xx/5xx returns an error (business errors are never passed silently)
func (c *Client) Send(ctx context.Context, endpoint string, body []byte, headers http.Header) error {
	if endpoint == "" {
		return fmt.Errorf("notification: endpoint is empty")
	}
	return c.doWithRetry(ctx, endpoint, body, headers)
}

// doWithRetry is the retry logic shared by the synchronous + asynchronous paths
//
// Note: when called from the asynchronous path, ctx has already gone through context.WithoutCancel (it only propagates the trace)
func (c *Client) doWithRetry(ctx context.Context, endpoint string, body []byte, headers http.Header) error {
	var lastErr error
	for attempt := 0; attempt <= c.cfg.retry; attempt++ {
		if attempt > 0 {
			delay := c.cfg.backoff << (attempt - 1)
			c.cfg.logger.Debugf("notification: retrying after %v (attempt %d/%d)", delay, attempt+1, c.cfg.retry+1)
			select {
			case <-ctx.Done():
				return fmt.Errorf("notification: ctx done during backoff: %w", ctx.Err())
			case <-time.After(delay):
			}
		}

		err := c.singleRequest(ctx, endpoint, body, headers)
		if err == nil {
			return nil
		}
		lastErr = err
		// Per attempt only Debug: the final error is returned (Send) or logged once by the async worker.
		c.cfg.logger.Debugf("notification: request failed (attempt %d/%d): %v", attempt+1, c.cfg.retry+1, err)
	}
	return fmt.Errorf("notification: all attempts exhausted: %w", lastErr)
}

// singleRequest performs one HTTP call
func (c *Client) singleRequest(ctx context.Context, endpoint string, body []byte, headers http.Header) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		var ue *neturl.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("create request: %w", err)
	}

	// Default headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", c.cfg.userAgent)

	// Headers injected by the caller override the defaults
	for k, vs := range headers {
		req.Header[k] = vs
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		// *url.Error embeds the full request URL (may carry a query / token): keep only its cause
		var ue *neturl.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("do request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// The body may echo request data (device tokens, user fields): only a short error code or its size goes into
		// the error, which callers log.
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("notification: returned status %d: %s", resp.StatusCode, logmask.Body(respBody))
	}
	return nil
}
