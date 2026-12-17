package slack

import (
	"context"
	"net/http"
	"sync"
)

// Client is the Slack webhook client; it is goroutine-safe
//
// Construct it with New(opts...); it holds the *http.Client and config and can be shared by multiple goroutines
type Client struct {
	cfg        *config
	httpClient *http.Client
}

// New constructs a Client
//
// Without Options the defaults are used:
//   - 30s timeout / 3000-character chunks / 1 retry / 100ms exponential backoff
//   - FormatBlocks / "Mosavi-Go-Common/0.1.0" UA / nopLogger
//
// When WithHTTPClient is injected, WithTimeout no longer takes effect (the timeout is held by the caller's Client)
func New(opts ...Option) *Client {
	cfg := defaultConfig()
	for _, opt := range opts {
		opt(cfg)
	}
	httpClient := cfg.httpClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: cfg.timeout}
	}
	return &Client{
		cfg:        cfg,
		httpClient: httpClient,
	}
}

// Lazy default Client for the package-level convenience functions
//
// Suitable for occasional calls / test cases; production code should call New explicitly and use separate instances per business domain
var (
	defaultClientOnce sync.Once
	defaultClient     *Client
)

func getDefaultClient() *Client {
	defaultClientOnce.Do(func() {
		defaultClient = New()
	})
	return defaultClient
}

// SendData is a package-level convenience function: it sends JSON data with the lazy default Client
//
// Equivalent to New().SendData(ctx, url, data)
func SendData(ctx context.Context, url string, data any) error {
	return getDefaultClient().SendData(ctx, url, data)
}

// SendMessage is a package-level convenience function: it sends a text message with the lazy default Client
//
// Equivalent to New().SendMessage(ctx, url, message)
func SendMessage(ctx context.Context, url, message string) error {
	return getDefaultClient().SendMessage(ctx, url, message)
}

// resetDefaultClient is a test helper: it resets the default Client (call it in tests only)
//
// Used to verify the sync.Once behavior; production code should not use it
func resetDefaultClient() {
	defaultClientOnce = sync.Once{}
	defaultClient = nil
}
