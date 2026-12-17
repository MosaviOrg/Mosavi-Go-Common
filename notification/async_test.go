package notification

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ===== Basic asynchronous path =====

// TestSendAsync_Success: enqueue + actual delivery
func TestSendAsync_Success(t *testing.T) {
	var delivered int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&delivered, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithConcurrency(2))
	defer func() { _ = c.Close(context.Background()) }()

	if !c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil) {
		t.Fatal("expected enqueued=true")
	}

	// Wait for delivery
	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&delivered) < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if atomic.LoadInt32(&delivered) != 1 {
		t.Errorf("expected 1 delivery; got %d", delivered)
	}
}

// TestSendAsync_EmptyEndpoint: an empty endpoint returns false immediately
func TestSendAsync_EmptyEndpoint(t *testing.T) {
	c := New()
	defer func() { _ = c.Close(context.Background()) }()

	if c.SendAsync(context.Background(), "", nil, nil) {
		t.Error("expected enqueued=false on empty endpoint")
	}
}

// ===== 4 ctx timings: key invariant "the asynchronous path is not affected by ctx" =====

// TestSendAsync_Ctx_AlreadyCanceled ① ctx already cancelled before enqueue
func TestSendAsync_Ctx_AlreadyCanceled(t *testing.T) {
	var delivered int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&delivered, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithConcurrency(2))
	defer func() { _ = c.Close(context.Background()) }()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel before enqueue

	if !c.SendAsync(ctx, server.URL, []byte(`{}`), nil) {
		t.Fatal("expected enqueued=true even when ctx already canceled")
	}

	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&delivered) < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if atomic.LoadInt32(&delivered) != 1 {
		t.Errorf("expected delivery despite canceled ctx; got %d", delivered)
	}
}

// TestSendAsync_Ctx_CancelAfterEnqueue ② ctx cancelled after enqueue
//
// Simplified timing: cancel right after enqueue; the worker may or may not have taken the task yet,
// and in both cases delivery should succeed (the detached ctx is not affected by cancel)
func TestSendAsync_Ctx_CancelAfterEnqueue(t *testing.T) {
	var delivered int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&delivered, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithConcurrency(1), WithQueueSize(10))
	defer func() { _ = c.Close(context.Background()) }()

	ctx, cancel := context.WithCancel(context.Background())
	if !c.SendAsync(ctx, server.URL, []byte(`{}`), nil) {
		t.Fatal("expected enqueued=true")
	}
	cancel() // cancel right after enqueue; ctx has already been detached, so delivery is unaffected

	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&delivered) < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if atomic.LoadInt32(&delivered) != 1 {
		t.Errorf("expected delivery despite ctx cancel after enqueue; got %d", delivered)
	}
}

// TestSendAsync_Ctx_CancelDuringHTTP ③ ctx cancelled after the worker took the task but before the HTTP request is sent
//
// Uses 1 worker + lets task 1 through immediately; cancel is injected before the server handles it
func TestSendAsync_Ctx_CancelDuringHTTP(t *testing.T) {
	var delivered int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Slow response, leaving a window for cancel
		time.Sleep(100 * time.Millisecond)
		atomic.AddInt32(&delivered, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithConcurrency(1))
	defer func() { _ = c.Close(context.Background()) }()

	ctx, cancel := context.WithCancel(context.Background())
	if !c.SendAsync(ctx, server.URL, []byte(`{}`), nil) {
		t.Fatal("expected enqueued=true")
	}

	// Give the worker a moment to start processing (it may already have sent the HTTP request)
	time.Sleep(20 * time.Millisecond)
	cancel() // the server is still sleeping at this point; if ctx affected the request it would fail immediately

	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&delivered) < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if atomic.LoadInt32(&delivered) != 1 {
		t.Errorf("expected delivery despite ctx cancel during HTTP; got %d", delivered)
	}
}

// TestSendAsync_Ctx_AlreadyDeadlinePassed ④ ctx deadline already passed
func TestSendAsync_Ctx_AlreadyDeadlinePassed(t *testing.T) {
	var delivered int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&delivered, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithConcurrency(2))
	defer func() { _ = c.Close(context.Background()) }()

	// A ctx that has already timed out
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Nanosecond)
	defer cancel()
	time.Sleep(10 * time.Millisecond) // make sure the deadline has passed

	if !c.SendAsync(ctx, server.URL, []byte(`{}`), nil) {
		t.Fatal("expected enqueued=true even with passed deadline")
	}

	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&delivered) < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if atomic.LoadInt32(&delivered) != 1 {
		t.Errorf("expected delivery despite passed deadline; got %d", delivered)
	}
}

// ===== Queue-full policy =====

// TestSendAsync_QueueFull_NonBlocking: queue full in non-blocking mode → enqueued=false
func TestSendAsync_QueueFull_NonBlocking(t *testing.T) {
	gate := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-gate
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	// 1 worker + queue of 1; occupy the worker first, then fill the queue
	c := New(WithConcurrency(1), WithQueueSize(1), WithNonBlocking(true))
	defer func() {
		close(gate)
		_ = c.Close(context.Background())
	}()

	// 1st: occupies the worker (the worker is blocked by the server)
	c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	time.Sleep(50 * time.Millisecond) // wait until the worker has really started reading from the server
	// 2nd: goes into the queue (queue size 1)
	c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	// 3rd: the queue is full; NonBlocking mode should return false
	if c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil) {
		t.Error("expected enqueued=false on full queue with NonBlocking")
	}
}

// TestSendAsync_QueueFull_Blocking: queue full in blocking mode → blocks until consumed
func TestSendAsync_QueueFull_Blocking(t *testing.T) {
	gate := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-gate
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithConcurrency(1), WithQueueSize(1), WithNonBlocking(false))
	defer func() {
		close(gate)
		_ = c.Close(context.Background())
	}()

	c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	time.Sleep(50 * time.Millisecond)
	c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)

	// 3rd: should block (verified in another goroutine)
	enqueued := make(chan bool, 1)
	go func() {
		enqueued <- c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	}()

	// It must not be enqueued within a short time (it is blocked)
	select {
	case <-enqueued:
		t.Fatal("expected blocking; got immediate enqueue")
	case <-time.After(100 * time.Millisecond):
	}
}

// TestSendAsync_AfterClose: SendAsync returns false after Close
func TestSendAsync_AfterClose(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New()
	_ = c.Close(context.Background())

	if c.SendAsync(context.Background(), server.URL, nil, nil) {
		t.Error("expected enqueued=false after Close")
	}
}

// ===== Worker pool concurrency limit =====

// TestSendAsync_ConcurrencyLimit: with WithConcurrency(n) the actual concurrency is ≤ n
func TestSendAsync_ConcurrencyLimit(t *testing.T) {
	var (
		concurrent atomic.Int32
		peak       atomic.Int32
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := concurrent.Add(1)
		// Update peak (CAS style)
		for {
			old := peak.Load()
			if cur <= old || peak.CompareAndSwap(old, cur) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
		concurrent.Add(-1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithConcurrency(3), WithQueueSize(20))
	for i := 0; i < 10; i++ {
		c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	}
	_ = c.Close(context.Background())

	if peak.Load() > 3 {
		t.Errorf("expected concurrent <= 3; got peak=%d", peak.Load())
	}
}

// ===== Close behavior =====

// TestClose_WaitsInflight: Close waits for in-flight requests to finish
func TestClose_WaitsInflight(t *testing.T) {
	var delivered int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		atomic.AddInt32(&delivered, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(WithConcurrency(2), WithQueueSize(10))
	for i := 0; i < 5; i++ {
		c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	}

	if err := c.Close(context.Background()); err != nil {
		t.Errorf("unexpected close err: %v", err)
	}
	if atomic.LoadInt32(&delivered) != 5 {
		t.Errorf("expected 5 deliveries before close; got %d", delivered)
	}
}

// TestClose_CtxTimeout: Close ctx times out → dropped tasks are reported through OnFailure
func TestClose_CtxTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	var dropped atomic.Int32
	c := New(
		WithConcurrency(1),
		WithQueueSize(20),
		WithOnFailure(func(error) { dropped.Add(1) }),
	)

	// Submit 5 slow tasks
	for i := 0; i < 5; i++ {
		c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	}
	time.Sleep(20 * time.Millisecond) // let the worker take the 1st one

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	err := c.Close(ctx)
	if err == nil {
		t.Fatal("expected close timeout error")
	}
	// At least some of the queued tasks are reported as dropped
	if dropped.Load() == 0 {
		t.Errorf("expected some dropped tasks via OnFailure; got 0")
	}
}

// TestClose_Idempotent: Close is safe to call again
func TestClose_Idempotent(t *testing.T) {
	c := New()
	if err := c.Close(context.Background()); err != nil {
		t.Errorf("first close err: %v", err)
	}
	if err := c.Close(context.Background()); err != nil {
		t.Errorf("second close err: %v", err)
	}
	if err := c.Close(context.Background()); err != nil {
		t.Errorf("third close err: %v", err)
	}
}

// ===== OnFailure hook =====

// TestOnFailure_4xx: 4xx triggers OnFailure
func TestOnFailure_4xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()

	var failures atomic.Int32
	c := New(
		WithConcurrency(2),
		WithRetry(0),
		WithOnFailure(func(error) { failures.Add(1) }),
	)
	c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	_ = c.Close(context.Background())

	if failures.Load() != 1 {
		t.Errorf("expected 1 OnFailure call; got %d", failures.Load())
	}
}

// TestOnFailure_5xx: 5xx triggers OnFailure
func TestOnFailure_5xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	var failures atomic.Int32
	c := New(
		WithConcurrency(2),
		WithRetry(0),
		WithOnFailure(func(error) { failures.Add(1) }),
	)
	c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	_ = c.Close(context.Background())

	if failures.Load() != 1 {
		t.Errorf("expected 1 OnFailure call; got %d", failures.Load())
	}
}

// TestOnFailure_NetworkError: a network error triggers OnFailure
func TestOnFailure_NetworkError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	server.Close() // close immediately

	var failures atomic.Int32
	c := New(
		WithConcurrency(2),
		WithRetry(0),
		WithOnFailure(func(error) { failures.Add(1) }),
	)
	c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	_ = c.Close(context.Background())

	if failures.Load() != 1 {
		t.Errorf("expected 1 OnFailure call; got %d", failures.Load())
	}
}

// ===== Asynchronous retries =====

// TestSendAsync_RetrySuccess: retries on the asynchronous path
func TestSendAsync_RetrySuccess(t *testing.T) {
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

	var failures atomic.Int32
	c := New(
		WithConcurrency(1),
		WithRetry(1),
		WithBackoff(1*time.Millisecond),
		WithOnFailure(func(error) { failures.Add(1) }),
	)
	c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	_ = c.Close(context.Background())

	if atomic.LoadInt32(&attempts) != 2 {
		t.Errorf("expected 2 attempts; got %d", attempts)
	}
	if failures.Load() != 0 {
		t.Errorf("expected 0 OnFailure calls (retry succeeded); got %d", failures.Load())
	}
}

// TestSendAsync_RetryExhausted: retries exhausted on the asynchronous path
func TestSendAsync_RetryExhausted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	var failures atomic.Int32
	c := New(
		WithConcurrency(1),
		WithRetry(2),
		WithBackoff(1*time.Millisecond),
		WithOnFailure(func(error) { failures.Add(1) }),
	)
	c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	_ = c.Close(context.Background())

	if failures.Load() != 1 {
		t.Errorf("expected 1 OnFailure call after exhausted retries; got %d", failures.Load())
	}
}

// ===== Logger injection =====

type recordingLogger struct {
	mu          sync.Mutex
	debugfCount int
	warnfCount  int
	errorf      []string
}

func (r *recordingLogger) Debugf(string, ...any) { r.mu.Lock(); r.debugfCount++; r.mu.Unlock() }
func (r *recordingLogger) Warnf(string, ...any)  { r.mu.Lock(); r.warnfCount++; r.mu.Unlock() }
func (r *recordingLogger) Errorf(format string, args ...any) {
	r.mu.Lock()
	r.errorf = append(r.errorf, fmt.Sprintf(format, args...))
	r.mu.Unlock()
}

func (r *recordingLogger) counts() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.debugfCount, r.warnfCount
}

// TestSendAsync_LoggerCalled: a failed async push is one Errorf after all attempts (each attempt is a Debugf), and the
// response body is not in the line
func TestSendAsync_LoggerCalled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"bad token","token":"device-token-123"}`))
	}))
	defer server.Close()

	logger := &recordingLogger{}
	c := New(
		WithConcurrency(1),
		WithRetry(1),
		WithBackoff(time.Millisecond),
		WithLogger(logger),
	)
	c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil)
	_ = c.Close(context.Background())

	d, w := logger.counts()
	if w != 0 || d != 3 { // 1 retry wait + 2 failed attempts
		t.Errorf("Debugf=%d Warnf=%d; want 3 and 0", d, w)
	}
	logger.mu.Lock()
	defer logger.mu.Unlock()
	if len(logger.errorf) != 1 || strings.Contains(logger.errorf[0], "device-token-123") ||
		!strings.Contains(logger.errorf[0], "status 500") {
		t.Errorf("Errorf lines = %q", logger.errorf)
	}
}

// TestSendAsync_QueueFullRateLimited: dropped tasks on a full queue are reported once per interval with a count
func TestSendAsync_QueueFullRateLimited(t *testing.T) {
	logger := &recordingLogger{}
	block := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	defer server.Close()
	c := New(WithConcurrency(1), WithQueueSize(1), WithNonBlocking(true), WithLogger(logger))
	dropped := 0
	for i := 0; i < 20; i++ {
		if !c.SendAsync(context.Background(), server.URL, []byte(`{}`), nil) {
			dropped++
		}
	}
	close(block)
	_ = c.Close(context.Background())
	if _, w := logger.counts(); dropped < 10 || w != 1 {
		t.Errorf("dropped=%d Warnf=%d; want many drops and 1 warn", dropped, w)
	}
}
