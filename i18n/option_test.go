package i18n

import (
	"net/http"
	"testing"
	"time"
)

func TestDefaultConfig(t *testing.T) {
	cfg := defaultConfig()
	if cfg.refreshInterval != 5*time.Minute {
		t.Errorf("refreshInterval default: %v", cfg.refreshInterval)
	}
	if cfg.timeout != 5*time.Second {
		t.Errorf("timeout default: %v", cfg.timeout)
	}
	if cfg.defaultLang != "en" {
		t.Errorf("defaultLang default: %q", cfg.defaultLang)
	}
	if len(cfg.fallbackChain) != 1 || cfg.fallbackChain[0] != "en" {
		t.Errorf("fallbackChain default: %v", cfg.fallbackChain)
	}
	if cfg.logger == nil {
		t.Error("logger default nil")
	}
}

func TestOptionsOverride(t *testing.T) {
	hc := &http.Client{}
	cfg := defaultConfig()
	for _, opt := range []Option{
		WithSource("http://x"),
		WithScope("channel"),
		WithRefreshInterval(time.Minute),
		WithHTTPClient(hc),
		WithTimeout(2 * time.Second),
		WithDefaultLang("ja"),
		WithFallbackChain([]string{"zh", "en"}),
		WithOnRefreshError(func(error) {}),
	} {
		opt(cfg)
	}
	if cfg.source != "http://x" {
		t.Errorf("source: %q", cfg.source)
	}
	if cfg.scope != "channel" {
		t.Errorf("scope: %q", cfg.scope)
	}
	if cfg.refreshInterval != time.Minute {
		t.Errorf("refreshInterval: %v", cfg.refreshInterval)
	}
	if cfg.httpClient != hc {
		t.Error("httpClient not set")
	}
	if cfg.timeout != 2*time.Second {
		t.Errorf("timeout: %v", cfg.timeout)
	}
	if cfg.defaultLang != "ja" {
		t.Errorf("defaultLang: %q", cfg.defaultLang)
	}
	if len(cfg.fallbackChain) != 2 {
		t.Errorf("fallbackChain: %v", cfg.fallbackChain)
	}
	if cfg.onRefreshError == nil {
		t.Error("onRefreshError not set")
	}
}

func TestOptions_InvalidIgnored(t *testing.T) {
	cfg := defaultConfig()
	WithRefreshInterval(-1)(cfg)
	WithTimeout(0)(cfg)
	WithDefaultLang("")(cfg)
	WithFallbackChain(nil)(cfg)
	WithLogger(nil)(cfg)
	WithOnRefreshError(nil)(cfg)
	if cfg.refreshInterval != 5*time.Minute || cfg.timeout != 5*time.Second || cfg.defaultLang != "en" {
		t.Error("invalid options should be ignored")
	}
	if len(cfg.fallbackChain) != 1 {
		t.Error("nil fallbackChain should be ignored")
	}
}

func TestNew_UsesTimeoutForDefaultClient(t *testing.T) {
	c := New(WithTimeout(3 * time.Second))
	if c.httpClient.Timeout != 3*time.Second {
		t.Errorf("default client timeout: %v", c.httpClient.Timeout)
	}
	// When a client is injected, the timeout is held by the client itself
	hc := &http.Client{Timeout: time.Second}
	c2 := New(WithHTTPClient(hc))
	if c2.httpClient != hc {
		t.Error("injected http client not used")
	}
}

func TestNew_RefreshTimeoutFromInjectedClient(t *testing.T) {
	// No client injected → refreshTimeout = cfg.timeout
	c1 := New(WithTimeout(2 * time.Second))
	if c1.refreshTimeout != 2*time.Second {
		t.Errorf("default refreshTimeout: %v", c1.refreshTimeout)
	}
	// Client injected (30s) → refreshTimeout takes its Timeout
	c2 := New(WithHTTPClient(&http.Client{Timeout: 30 * time.Second}))
	if c2.refreshTimeout != 30*time.Second {
		t.Errorf("injected refreshTimeout: %v; want 30s", c2.refreshTimeout)
	}
}
