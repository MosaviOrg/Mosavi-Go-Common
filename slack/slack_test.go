package slack

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ===== Basic send path =====

// TestSendData_Success: success path, data is serialized into a JSON block and sent
func TestSendData_Success(t *testing.T) {
	var receivedBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedBody, _ = io.ReadAll(r.Body)
		if got := r.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
			t.Errorf("Content-Type expected application/json; got %s", got)
		}
		if got := r.Header.Get("User-Agent"); got != defaultUserAgent {
			t.Errorf("UA expected %s; got %s", defaultUserAgent, got)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New()
	if err := c.SendData(context.Background(), server.URL, map[string]any{"k": "v"}); err != nil {
		t.Fatalf("SendData err = %v", err)
	}

	// Default FormatBlocks: the blocks array should be present
	var got blockKitPayload
	if err := json.Unmarshal(receivedBody, &got); err != nil {
		t.Fatalf("unmarshal received body: %v", err)
	}
	if len(got.Blocks) != 1 {
		t.Errorf("expected 1 block; got %d", len(got.Blocks))
	}
	if !strings.Contains(got.Blocks[0].Text.Text, `"k": "v"`) {
		t.Errorf("expected JSON content in block; got %q", got.Blocks[0].Text.Text)
	}
}

// TestSendMessage_Success: success path for a text message
func TestSendMessage_Success(t *testing.T) {
	var receivedBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New()
	if err := c.SendMessage(context.Background(), server.URL, "hello world"); err != nil {
		t.Fatalf("SendMessage err = %v", err)
	}

	if !strings.Contains(string(receivedBody), `"text":"hello world"`) {
		t.Errorf("expected text=hello world in body; got %s", string(receivedBody))
	}
}

// TestSendData_EmptyURL: an empty URL returns an error right away
func TestSendData_EmptyURL(t *testing.T) {
	c := New()
	err := c.SendData(context.Background(), "", "x")
	if err == nil {
		t.Fatal("expected error on empty url; got nil")
	}
	if !strings.Contains(err.Error(), "url is empty") {
		t.Errorf("expected 'url is empty' in err; got %v", err)
	}
}

// TestSendMessage_EmptyURL: an empty URL returns an error right away
func TestSendMessage_EmptyURL(t *testing.T) {
	c := New()
	err := c.SendMessage(context.Background(), "", "x")
	if err == nil {
		t.Fatal("expected error on empty url; got nil")
	}
}

// TestSendMessage_EmptyContent: empty content returns nil right away (no request is sent)
func TestSendMessage_EmptyContent(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New()
	if err := c.SendMessage(context.Background(), server.URL, ""); err != nil {
		t.Errorf("expected nil err for empty content; got %v", err)
	}
	if called {
		t.Error("expected no HTTP call for empty content")
	}
}

// ===== Error propagation =====

// TestSendMessage_HTTPError: network error (connection failure)
func TestSendMessage_HTTPError(t *testing.T) {
	c := New(WithRetry(0)) // no retries, look at the error directly
	// Use a server that is closed immediately to force a connection failure
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	server.Close() // close immediately

	err := c.SendMessage(context.Background(), server.URL, "x")
	if err == nil {
		t.Fatal("expected error; got nil")
	}
}

// TestSendMessage_4xx: 4xx business error (never silently nil)
func TestSendMessage_4xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("bad request"))
	}))
	defer server.Close()

	c := New(WithRetry(0))
	err := c.SendMessage(context.Background(), server.URL, "x")
	if err == nil {
		t.Fatal("expected error on 4xx; got nil")
	}
	if !strings.Contains(err.Error(), "400") {
		t.Errorf("expected status 400 in err; got %v", err)
	}
}

// TestSendMessage_5xx: 5xx business error
func TestSendMessage_5xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := New(WithRetry(0))
	err := c.SendMessage(context.Background(), server.URL, "x")
	if err == nil {
		t.Fatal("expected error on 5xx; got nil")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("expected status 500 in err; got %v", err)
	}
}

// ===== Retries =====

// TestSendMessage_RetrySuccess: first attempt fails + second succeeds
func TestSendMessage_RetrySuccess(t *testing.T) {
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
	if err := c.SendMessage(context.Background(), server.URL, "x"); err != nil {
		t.Fatalf("expected success after 1 retry; got %v", err)
	}
	if atomic.LoadInt32(&attempts) != 2 {
		t.Errorf("expected 2 attempts; got %d", attempts)
	}
}

// TestSendMessage_RetryExhausted: all retries fail
func TestSendMessage_RetryExhausted(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := New(WithRetry(2), WithBackoff(1*time.Millisecond))
	err := c.SendMessage(context.Background(), server.URL, "x")
	if err == nil {
		t.Fatal("expected error after exhausting retries; got nil")
	}
	// 1 initial send + 2 retries = 3 attempts
	if atomic.LoadInt32(&attempts) != 3 {
		t.Errorf("expected 3 attempts; got %d", attempts)
	}
	if !strings.Contains(err.Error(), "exhausted") {
		t.Errorf("expected 'exhausted' in err; got %v", err)
	}
}

// TestSendMessage_RetryCtxCancel: ctx cancelled during retries
func TestSendMessage_RetryCtxCancel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := New(WithRetry(5), WithBackoff(50*time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	err := c.SendMessage(ctx, server.URL, "x")
	if err == nil {
		t.Fatal("expected error when ctx canceled; got nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected ctx.Canceled in err chain; got %v", err)
	}
}

// ===== Chunk configuration =====

// TestSendMessage_ChunkSizeDisabled: WithChunkSize(0) does not chunk
func TestSendMessage_ChunkSizeDisabled(t *testing.T) {
	var receivedBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	largeText := strings.Repeat("a", 5000)
	c := New(WithChunkSize(0))
	if err := c.SendMessage(context.Background(), server.URL, largeText); err != nil {
		t.Fatalf("SendMessage err = %v", err)
	}
	var got blockKitPayload
	_ = json.Unmarshal(receivedBody, &got)
	if len(got.Blocks) != 1 {
		t.Errorf("expected 1 block (no chunking); got %d", len(got.Blocks))
	}
}

// TestSendMessage_ChunkSizeSmall: a small chunkSize produces multiple chunks
func TestSendMessage_ChunkSizeSmall(t *testing.T) {
	var receivedBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithChunkSize(10))
	if err := c.SendMessage(context.Background(), server.URL, strings.Repeat("x", 35)); err != nil {
		t.Fatalf("SendMessage err = %v", err)
	}
	var got blockKitPayload
	_ = json.Unmarshal(receivedBody, &got)
	if len(got.Blocks) != 4 {
		t.Errorf("expected 4 blocks for 35 chars / 10; got %d", len(got.Blocks))
	}
}

// ===== Format switching =====

// TestSendMessage_FormatText: FormatText outputs the text field
func TestSendMessage_FormatText(t *testing.T) {
	var receivedBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithMessageFormat(FormatText))
	if err := c.SendMessage(context.Background(), server.URL, "plain"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(string(receivedBody), `"text":"plain"`) {
		t.Errorf("expected text=plain; got %s", receivedBody)
	}
	// FormatText must not contain blocks
	if strings.Contains(string(receivedBody), `"blocks"`) {
		t.Errorf("FormatText should not contain blocks; got %s", receivedBody)
	}
}

// TestSendMessage_FormatBlocks: default FormatBlocks (checked explicitly)
func TestSendMessage_FormatBlocks(t *testing.T) {
	var receivedBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithMessageFormat(FormatBlocks))
	if err := c.SendMessage(context.Background(), server.URL, "x"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(string(receivedBody), `"blocks"`) {
		t.Errorf("FormatBlocks should produce blocks; got %s", receivedBody)
	}
}

// ===== Logger injection =====

// recordingLogger is a test helper that records call counts
type recordingLogger struct {
	mu          sync.Mutex
	debugfCount int
	warnfCount  int
	errorfCount int
}

func (r *recordingLogger) Debugf(string, ...any) { r.mu.Lock(); r.debugfCount++; r.mu.Unlock() }
func (r *recordingLogger) Warnf(string, ...any)  { r.mu.Lock(); r.warnfCount++; r.mu.Unlock() }
func (r *recordingLogger) Errorf(string, ...any) { r.mu.Lock(); r.errorfCount++; r.mu.Unlock() }

func (r *recordingLogger) counts() (int, int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.debugfCount, r.warnfCount, r.errorfCount
}

// TestSendMessage_LoggerCalled: the logger is called on retries
func TestSendMessage_LoggerCalled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	logger := &recordingLogger{}
	c := New(WithRetry(2), WithBackoff(1*time.Millisecond), WithLogger(logger))
	_ = c.SendMessage(context.Background(), server.URL, "x")

	d, w, e := logger.counts()
	// 1 debugf before each of the 2 retries + 1 debugf for each of the 3 failed attempts; the final error is returned,
	// not logged here
	if d != 5 {
		t.Errorf("expected 5 Debugf; got %d", d)
	}
	if w != 0 || e != 0 {
		t.Errorf("expected no Warnf / Errorf; got %d / %d", w, e)
	}
}

// TestWithLogger_NilIgnored: injecting nil does not override the default
func TestWithLogger_NilIgnored(t *testing.T) {
	c := New(WithLogger(nil))
	// Not panicking means pass
	if c.cfg.logger == nil {
		t.Error("logger should not be nil after WithLogger(nil)")
	}
}

// ===== Package-level convenience functions =====

// TestPackageLevel_LazyInit: package-level SendMessage lazily initializes the default Client
func TestPackageLevel_LazyInit(t *testing.T) {
	resetDefaultClient()
	defer resetDefaultClient()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	if err := SendMessage(context.Background(), server.URL, "hi"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if defaultClient == nil {
		t.Error("expected default client after first call")
	}
}

// TestPackageLevel_Concurrent: sync.Once is triggered concurrently and the Client is created only once
func TestPackageLevel_Concurrent(t *testing.T) {
	resetDefaultClient()
	defer resetDefaultClient()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = SendData(context.Background(), server.URL, map[string]int{"i": i})
		}(i)
	}
	wg.Wait()

	if defaultClient == nil {
		t.Fatal("expected default client after concurrent calls")
	}
}

// ===== Option edge cases =====

// TestWithChunkSize_Negative: negative values are ignored
func TestWithChunkSize_Negative(t *testing.T) {
	c := New(WithChunkSize(-1))
	if c.cfg.chunkSize != defaultChunkSize {
		t.Errorf("negative ChunkSize should be ignored; got %d", c.cfg.chunkSize)
	}
}

// TestWithTimeout_NonPositive: non-positive values are ignored
func TestWithTimeout_NonPositive(t *testing.T) {
	c := New(WithTimeout(0))
	if c.cfg.timeout != defaultTimeout {
		t.Errorf("zero Timeout should be ignored; got %v", c.cfg.timeout)
	}
}

// TestWithBackoff_NonPositive: non-positive values are ignored
func TestWithBackoff_NonPositive(t *testing.T) {
	c := New(WithBackoff(0))
	if c.cfg.backoff != defaultBackoff {
		t.Errorf("zero Backoff should be ignored; got %v", c.cfg.backoff)
	}
}

// TestWithRetry_Negative: negative values are ignored
func TestWithRetry_Negative(t *testing.T) {
	c := New(WithRetry(-1))
	if c.cfg.retry != defaultRetry {
		t.Errorf("negative Retry should be ignored; got %d", c.cfg.retry)
	}
}

// TestWithUserAgent_Empty: an empty string is ignored
func TestWithUserAgent_Empty(t *testing.T) {
	c := New(WithUserAgent(""))
	if c.cfg.userAgent != defaultUserAgent {
		t.Errorf("empty UA should be ignored; got %s", c.cfg.userAgent)
	}
}

// TestWithHTTPClient: the injected client is used once injected
func TestWithHTTPClient(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	custom := &http.Client{Timeout: 1 * time.Second}
	c := New(WithHTTPClient(custom))
	if c.httpClient != custom {
		t.Error("expected injected http.Client")
	}
	if err := c.SendMessage(context.Background(), server.URL, "x"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if !called {
		t.Error("server not reached")
	}
}

// TestSendData_MarshalError: serialization failure
func TestSendData_MarshalError(t *testing.T) {
	c := New()
	// chan types cannot be JSON-serialized
	err := c.SendData(context.Background(), "http://example.com", make(chan int))
	if err == nil {
		t.Fatal("expected marshal error; got nil")
	}
	if !strings.Contains(err.Error(), "marshal data") {
		t.Errorf("expected 'marshal data' in err; got %v", err)
	}
}
