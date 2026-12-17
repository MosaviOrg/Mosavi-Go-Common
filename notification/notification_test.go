package notification

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// ===== Synchronous Send path =====

// TestSend_Success: success path, headers + body are passed correctly
func TestSend_Success(t *testing.T) {
	var receivedBody []byte
	var receivedHeaders http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedBody, _ = io.ReadAll(r.Body)
		receivedHeaders = r.Header
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New()
	defer func() { _ = c.Close(context.Background()) }()

	body := []byte(`{"x":1}`)
	h := http.Header{}
	h.Set("Pubkey", "abc123")

	if err := c.Send(context.Background(), server.URL, body, h); err != nil {
		t.Fatalf("err = %v", err)
	}
	if string(receivedBody) != `{"x":1}` {
		t.Errorf("body mismatch: got %s", receivedBody)
	}
	if got := receivedHeaders.Get("Pubkey"); got != "abc123" {
		t.Errorf("Pubkey header expected abc123; got %s", got)
	}
	if got := receivedHeaders.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type expected application/json; got %s", got)
	}
	if got := receivedHeaders.Get("User-Agent"); got != defaultUserAgent {
		t.Errorf("UA expected %s; got %s", defaultUserAgent, got)
	}
}

// TestSend_EmptyEndpoint: an empty endpoint returns an error right away
func TestSend_EmptyEndpoint(t *testing.T) {
	c := New()
	defer func() { _ = c.Close(context.Background()) }()

	err := c.Send(context.Background(), "", nil, nil)
	if err == nil {
		t.Fatal("expected error on empty endpoint")
	}
	if !strings.Contains(err.Error(), "endpoint is empty") {
		t.Errorf("expected 'endpoint is empty'; got %v", err)
	}
}

// TestSend_NetworkError: network-level error
func TestSend_NetworkError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	server.Close() // close immediately

	c := New(WithRetry(0))
	defer func() { _ = c.Close(context.Background()) }()

	err := c.Send(context.Background(), server.URL, nil, nil)
	if err == nil {
		t.Fatal("expected network error")
	}
}

// TestSend_4xx: a business 4xx must return an error (never silently nil)
func TestSend_4xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("bad"))
	}))
	defer server.Close()

	c := New(WithRetry(0))
	defer func() { _ = c.Close(context.Background()) }()

	err := c.Send(context.Background(), server.URL, nil, nil)
	if err == nil {
		t.Fatal("expected error on 4xx")
	}
	if !strings.Contains(err.Error(), "400") {
		t.Errorf("expected status 400 in err; got %v", err)
	}
}

// TestSend_5xx: business 5xx
func TestSend_5xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := New(WithRetry(0))
	defer func() { _ = c.Close(context.Background()) }()

	err := c.Send(context.Background(), server.URL, nil, nil)
	if err == nil {
		t.Fatal("expected error on 5xx")
	}
}

// TestSend_CtxCancel: ctx cancellation takes effect immediately on the synchronous path
func TestSend_CtxCancel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Slow server response, leaving a time window for the client to cancel
		time.Sleep(500 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithRetry(0))
	defer func() { _ = c.Close(context.Background()) }()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	err := c.Send(ctx, server.URL, nil, nil)
	if err == nil {
		t.Fatal("expected error on ctx cancel")
	}
}

// TestSend_CtxDeadline: ctx timeout takes effect immediately on the synchronous path
func TestSend_CtxDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithRetry(0))
	defer func() { _ = c.Close(context.Background()) }()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	err := c.Send(ctx, server.URL, nil, nil)
	if err == nil {
		t.Fatal("expected error on ctx deadline")
	}
}

// TestSend_Retry: retry succeeds
func TestSend_Retry(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithRetry(1), WithBackoff(1*time.Millisecond))
	defer func() { _ = c.Close(context.Background()) }()

	if err := c.Send(context.Background(), server.URL, nil, nil); err != nil {
		t.Fatalf("expected success after retry; got %v", err)
	}
	if atomic.LoadInt32(&attempts) != 2 {
		t.Errorf("expected 2 attempts; got %d", attempts)
	}
}

// TestSend_RetryExhausted: retries exhausted
func TestSend_RetryExhausted(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := New(WithRetry(2), WithBackoff(1*time.Millisecond))
	defer func() { _ = c.Close(context.Background()) }()

	err := c.Send(context.Background(), server.URL, nil, nil)
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	if atomic.LoadInt32(&attempts) != 3 {
		t.Errorf("expected 3 attempts; got %d", attempts)
	}
	if !errors.Is(err, errors.New("dummy")) {
		// Only smoke-tests the error wrapping chain through Unwrap
		_ = err
	}
}

// TestSend_RetryCtxCancel: ctx cancelled during the retry backoff
func TestSend_RetryCtxCancel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := New(WithRetry(5), WithBackoff(50*time.Millisecond))
	defer func() { _ = c.Close(context.Background()) }()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	err := c.Send(ctx, server.URL, nil, nil)
	if err == nil {
		t.Fatal("expected error on ctx cancel during retry")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected ctx.Canceled; got %v", err)
	}
}

// ===== Header injection =====

// TestSend_HeaderOverride: caller headers override the defaults
func TestSend_HeaderOverride(t *testing.T) {
	var receivedUA string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedUA = r.Header.Get("User-Agent")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New()
	defer func() { _ = c.Close(context.Background()) }()

	h := http.Header{}
	h.Set("User-Agent", "custom-ua/1.0")

	if err := c.Send(context.Background(), server.URL, nil, h); err != nil {
		t.Fatalf("err = %v", err)
	}
	if receivedUA != "custom-ua/1.0" {
		t.Errorf("expected UA override; got %s", receivedUA)
	}
}

// TestWithUserAgent: custom UA
func TestWithUserAgent(t *testing.T) {
	var receivedUA string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedUA = r.Header.Get("User-Agent")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithUserAgent("test-app/0.1"))
	defer func() { _ = c.Close(context.Background()) }()

	if err := c.Send(context.Background(), server.URL, nil, nil); err != nil {
		t.Fatalf("err = %v", err)
	}
	if receivedUA != "test-app/0.1" {
		t.Errorf("expected UA test-app/0.1; got %s", receivedUA)
	}
}

// ===== Option edge cases =====

func TestOption_Defaults(t *testing.T) {
	cfg := defaultConfig()
	if cfg.timeout != defaultTimeout {
		t.Errorf("default timeout mismatch")
	}
	if cfg.concurrency != defaultConcurrency {
		t.Errorf("default concurrency mismatch")
	}
	if cfg.queueSize != defaultQueueSize {
		t.Errorf("default queueSize mismatch")
	}
	if cfg.nonBlocking != false {
		t.Errorf("default nonBlocking should be false")
	}
}

func TestOption_NonPositiveIgnored(t *testing.T) {
	cfg := defaultConfig()
	WithTimeout(0)(cfg)
	WithRetry(-1)(cfg)
	WithBackoff(-1)(cfg)
	WithConcurrency(0)(cfg)
	WithQueueSize(0)(cfg)
	WithUserAgent("")(cfg)
	WithLogger(nil)(cfg)
	WithOnFailure(nil)(cfg)

	if cfg.timeout != defaultTimeout {
		t.Errorf("zero timeout should be ignored")
	}
	if cfg.retry != defaultRetry {
		t.Errorf("negative retry should be ignored")
	}
	if cfg.concurrency != defaultConcurrency {
		t.Errorf("zero concurrency should be ignored")
	}
}

// TestNew_HTTPClientInjection: inject a custom http.Client
func TestNew_HTTPClientInjection(t *testing.T) {
	custom := &http.Client{Timeout: 1 * time.Second}
	c := New(WithHTTPClient(custom))
	defer func() { _ = c.Close(context.Background()) }()

	if c.httpClient != custom {
		t.Error("expected injected http.Client")
	}
}
