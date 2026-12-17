package i18n

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// bundlePath is the fixed path of the bundle server's read-only snapshot endpoint (part of the wire contract).
const bundlePath = "/moss/api/v1/i18n/bundle"

// bundleResponse is the response body of GET /moss/api/v1/i18n/bundle.
type bundleResponse struct {
	Version   string                       `json:"version"`
	Languages []Language                   `json:"languages"`
	Entries   map[string]map[string]string `json:"entries"`
}

// bundleURL builds the bundle request URL (including the reserved scope query).
func (c *Client) bundleURL() (string, error) {
	base := strings.TrimRight(c.cfg.source, "/")
	u, err := url.Parse(base + bundlePath)
	if err != nil {
		return "", fmt.Errorf("i18n: bad source url: %w", err)
	}
	if c.cfg.scope != "" {
		q := u.Query()
		q.Set("scope", c.cfg.scope)
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// fetchBundle fetches the bundle once.
//
//   - sends etag as If-None-Match; on 304 it returns (nil, false, nil) and the caller keeps the old snapshot
//   - on 200 it returns the new snapshot (snap, true, nil)
//   - other statuses / network / decoding errors return an error (the caller keeps the old snapshot)
func (c *Client) fetchBundle(ctx context.Context, etag string) (*snapshot, bool, error) {
	urlStr, err := c.bundleURL()
	if err != nil {
		return nil, false, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, false, fmt.Errorf("i18n: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("i18n: fetch bundle: %w", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, false, nil
	case http.StatusOK:
		// Continue parsing
	default:
		return nil, false, fmt.Errorf("i18n: bundle status %d", resp.StatusCode)
	}

	var br bundleResponse
	if err := json.NewDecoder(resp.Body).Decode(&br); err != nil {
		return nil, false, fmt.Errorf("i18n: decode bundle: %w", err)
	}
	// A server that always answers HTTP 200 returns errors as 200 + {code,msg} (without version/entries).
	// A valid bundle always has a non-empty version; use that to reject error response bodies so that an empty snapshot never overwrites the old one.
	if br.Version == "" {
		return nil, false, fmt.Errorf("i18n: bundle missing version (likely error response)")
	}

	snap := &snapshot{
		version:   br.Version,
		etag:      resp.Header.Get("ETag"),
		languages: br.Languages,
		entries:   br.Entries,
	}
	if snap.entries == nil {
		snap.entries = map[string]map[string]string{}
	}
	// When the server sets no ETag header, fall back to the body version as the If-None-Match value
	if snap.etag == "" {
		snap.etag = br.Version
	}
	return snap, true, nil
}
