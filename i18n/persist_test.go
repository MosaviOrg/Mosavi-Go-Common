package i18n

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A successful refresh is written to disk; after a restart (new Client) the local cache is used, so usable text is returned even when the bundle server is unreachable.
func TestCachePersistAndFallbackWhenServerDown(t *testing.T) {
	dir := t.TempDir()
	cacheFile := filepath.Join(dir, "i18n_cache.json")

	m := newMockBundleServer(map[string]map[string]string{
		"k": {"zh": "你好", "source": "Hello"},
	}, "v1")

	// First time: fetch normally and write to disk
	c1 := New(WithSource(m.URL), WithCacheFile(cacheFile))
	if err := c1.Start(context.Background()); err != nil {
		t.Fatalf("start c1: %v", err)
	}
	_ = c1.Close(context.Background())

	if _, err := os.Stat(cacheFile); err != nil {
		t.Fatalf("cache file not written: %v", err)
	}

	// the bundle server goes offline
	m.Close()

	// Second time: the source is unreachable and the initial refresh in Start fails, but T still works after the local cache is preloaded
	c2 := New(WithSource(m.URL), WithCacheFile(cacheFile))
	err := c2.Start(context.Background())
	if err == nil {
		t.Error("expected first-fetch error when the bundle server is down")
	}
	defer c2.Close(context.Background())

	if got := c2.T(ctxLang("zh"), "k"); got != "你好" {
		t.Errorf("fallback to local cache: got %q; want 你好", got)
	}
	if c2.Version() != "v1" {
		t.Errorf("cache version: got %q", c2.Version())
	}
}

func TestLoadCache_MissingAndCorrupt(t *testing.T) {
	dir := t.TempDir()

	// cacheFile not configured → (nil, nil)
	c0 := New()
	if snap, err := c0.loadCache(); snap != nil || err != nil {
		t.Errorf("no cacheFile: got (%v,%v)", snap, err)
	}

	// File does not exist → error
	c1 := New(WithCacheFile(filepath.Join(dir, "nope.json")))
	if _, err := c1.loadCache(); err == nil {
		t.Error("expected error for missing cache file")
	}

	// Corrupt JSON → error
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte("{not json"), 0o644)
	c2 := New(WithCacheFile(bad))
	if _, err := c2.loadCache(); err == nil {
		t.Error("expected error for corrupt cache file")
	}

	// No version → error (prevents an error response body from being treated as cache)
	nover := filepath.Join(dir, "nover.json")
	_ = os.WriteFile(nover, []byte(`{"entries":{}}`), 0o644)
	c3 := New(WithCacheFile(nover))
	if _, err := c3.loadCache(); err == nil {
		t.Error("expected error for cache without version")
	}
}

func TestSaveCache_NoopWhenDisabled(t *testing.T) {
	// When cacheFile is not configured saveCache must not panic / has no side effects
	c := New()
	c.saveCache(&snapshot{version: "v1", entries: map[string]map[string]string{}})
}
