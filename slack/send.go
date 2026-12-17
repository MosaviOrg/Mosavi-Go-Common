package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
)

// SendData serializes data to JSON and sends it to the Slack webhook
//
// Behavior:
//   - data is rendered as readable JSON with json.MarshalIndent(data, "", "  ")
//   - when it exceeds chunkSize it is chunked according to Format (multiple blocks for FormatBlocks / joined for FormatText)
//   - business errors (4xx / 5xx) are retried up to Retry times and an error is returned if it still fails
//   - ctx is used for cancellation and trace propagation
func (c *Client) SendData(ctx context.Context, url string, data any) error {
	if url == "" {
		return fmt.Errorf("slack: url is empty")
	}
	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("slack: marshal data: %w", err)
	}
	return c.sendString(ctx, url, string(jsonData))
}

// SendMessage sends a text message directly to the Slack webhook
//
// It behaves like SendData but skips the JSON serialization step; suitable for already-formatted plain text
func (c *Client) SendMessage(ctx context.Context, url, message string) error {
	if url == "" {
		return fmt.Errorf("slack: url is empty")
	}
	return c.sendString(ctx, url, message)
}

// sendString is the single internal send path
func (c *Client) sendString(ctx context.Context, url, content string) error {
	chunks := splitMessage(content, c.cfg.chunkSize)
	if len(chunks) == 0 {
		// An empty message returns nil right away (no request is sent)
		return nil
	}
	payload := buildPayload(c.cfg.format, chunks)
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("slack: marshal payload: %w", err)
	}
	return c.doRequest(ctx, url, body)
}

// doRequest performs the HTTP POST, with retries + exponential backoff
//
// Retry policy: wait backoff << (N-1) before the Nth retry; return immediately when ctx is cancelled
func (c *Client) doRequest(ctx context.Context, url string, body []byte) error {
	var lastErr error
	for attempt := 0; attempt <= c.cfg.retry; attempt++ {
		if attempt > 0 {
			delay := c.cfg.backoff << (attempt - 1)
			c.cfg.logger.Debugf("slack: retrying after %v (attempt %d/%d)", delay, attempt+1, c.cfg.retry+1)
			select {
			case <-ctx.Done():
				return fmt.Errorf("slack: ctx done during backoff: %w", ctx.Err())
			case <-time.After(delay):
			}
		}

		err := c.singleRequest(ctx, url, body)
		if err == nil {
			return nil
		}
		lastErr = err
		// Per attempt only Debug: the final error is returned to the caller, which logs it where it handles it.
		c.cfg.logger.Debugf("slack: request failed (attempt %d/%d): %v", attempt+1, c.cfg.retry+1, err)
	}
	return fmt.Errorf("slack: all attempts exhausted: %w", lastErr)
}

// singleRequest performs one HTTP call
//
// Error detection (a failed request never returns nil):
//   - http.Client.Do error → network error (wrapped and returned)
//   - StatusCode outside [200, 300) → business error (an error is built and returned, never nil)
func (c *Client) singleRequest(ctx context.Context, url string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		// NewRequest errors (url.Parse) embed the URL too: keep only the cause
		var ue *neturl.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("User-Agent", c.cfg.userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		// *url.Error embeds the full webhook URL (a secret): keep only its cause
		var ue *neturl.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("do request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Slack answers short error codes ("invalid_payload"); anything else is reduced to its size.
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("slack returned status %d: %s", resp.StatusCode, logmask.Body(respBody))
	}
	return nil
}
