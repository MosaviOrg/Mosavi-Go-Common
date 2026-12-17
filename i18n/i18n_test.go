package i18n

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestStart_SuccessAndClose(t *testing.T) {
	m := newMockBundleServer(map[string]map[string]string{
		"k": {"zh": "你好"},
	}, "v1")
	defer m.Close()

	c := New(WithSource(m.URL), WithRefreshInterval(20*time.Millisecond))
	if err := c.Start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}
	if got := c.T(ctxLang("zh"), "k"); got != "你好" {
		t.Errorf("after start: got %q", got)
	}

	// Wait for the periodic refresh to fire at least once
	deadline := time.Now().Add(time.Second)
	for m.hitCount.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.hitCount.Load() < 2 {
		t.Errorf("expected periodic refresh; hits=%d", m.hitCount.Load())
	}

	if err := c.Close(context.Background()); err != nil {
		t.Errorf("close: %v", err)
	}
	// Closing repeatedly is safe
	if err := c.Close(context.Background()); err != nil {
		t.Errorf("second close: %v", err)
	}
}

func TestStart_FirstFetchFailsButLoopRuns(t *testing.T) {
	// Source unreachable: the initial refresh fails and returns an error, but T still goes through the fallback and returns the key
	c := New(WithSource("http://127.0.0.1:0"), WithRefreshInterval(time.Hour))
	if err := c.Start(context.Background()); err == nil {
		t.Error("expected first-fetch error")
	}
	if got := c.T(ctxLang("zh"), "any"); got != "any" {
		t.Errorf("empty snapshot returns key: got %q", got)
	}
	_ = c.Close(context.Background())
}

func TestStart_Idempotent(t *testing.T) {
	m := newMockBundleServer(map[string]map[string]string{"k": {"zh": "v"}}, "v1")
	defer m.Close()
	c := New(WithSource(m.URL), WithRefreshInterval(time.Hour))
	_ = c.Start(context.Background())
	_ = c.Start(context.Background()) // the second call should be a no-op (startOnce)
	_ = c.Close(context.Background())
}

func TestOnRefreshError(t *testing.T) {
	m := newMockBundleServer(map[string]map[string]string{"k": {"zh": "v"}}, "v1")
	c := New(WithSource(m.URL), WithRefreshInterval(15*time.Millisecond))
	var errCount int
	var mu sync.Mutex
	c2 := New(WithSource(m.URL), WithRefreshInterval(15*time.Millisecond),
		WithOnRefreshError(func(error) {
			mu.Lock()
			errCount++
			mu.Unlock()
		}))
	_ = c.Start(context.Background())
	_ = c2.Start(context.Background())
	m.Close() // make subsequent periodic refreshes fail

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := errCount
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	n := errCount
	mu.Unlock()
	if n == 0 {
		t.Error("expected onRefreshError to be called after server down")
	}
	_ = c.Close(context.Background())
	_ = c2.Close(context.Background())
}

func TestConcurrentReadDuringRefresh(t *testing.T) {
	m := newMockBundleServer(map[string]map[string]string{
		"k": {"zh": "你好"},
	}, "v1")
	defer m.Close()

	c := New(WithSource(m.URL), WithRefreshInterval(5*time.Millisecond))
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = c.T(ctxLang("zh"), "k")
				}
			}
		}()
	}
	// Switch versions concurrently to drive snapshot replacement
	go func() {
		for i := 0; i < 20; i++ {
			v := "v" + time.Duration(i).String()
			m.version.Store(&v)
			time.Sleep(3 * time.Millisecond)
		}
	}()
	time.Sleep(120 * time.Millisecond)
	close(stop)
	wg.Wait()
	_ = c.Close(context.Background())
}

func TestClose_Timeout(t *testing.T) {
	m := newMockBundleServer(map[string]map[string]string{"k": {"zh": "v"}}, "v1")
	defer m.Close()
	c := New(WithSource(m.URL), WithRefreshInterval(time.Hour))
	_ = c.Start(context.Background())

	// Already-cancelled ctx: Close should return a timeout error (the extreme edge where wg.Wait has not finished yet; this mainly covers the branch)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = c.Close(ctx) // no strict assertion (the goroutine may already have exited); this only covers the ctx.Done branch
}
