package i18n

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// mockBundleServer returns a controllable bundle: it sets ETag and supports If-None-Match → 304.
// version is switched through an atomic pointer to simulate content changes.
type mockBundleServer struct {
	*httptest.Server
	version  atomic.Pointer[string]
	entries  map[string]map[string]string
	hitCount atomic.Int32
	lastPath atomic.Pointer[string]
}

func newMockBundleServer(entries map[string]map[string]string, version string) *mockBundleServer {
	m := &mockBundleServer{entries: entries}
	m.version.Store(&version)
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.hitCount.Add(1)
		p := r.URL.RequestURI()
		m.lastPath.Store(&p)
		ver := *m.version.Load()
		etag := `"` + ver + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(bundleResponse{
			Version: ver,
			Languages: []Language{
				{Code: "en", Name: "English", Enabled: true},
				{Code: "zh", Name: "简体中文", Enabled: true},
			},
			Entries: m.entries,
		})
	}))
	return m
}

func TestFetchBundle_OKThen304(t *testing.T) {
	m := newMockBundleServer(map[string]map[string]string{
		"k": {"en": "Hi", "zh": "你好"},
	}, "v1")
	defer m.Close()

	c := New(WithSource(m.URL))

	// Initial refresh: 200
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	if got := c.T(ctxLang("zh"), "k"); got != "你好" {
		t.Errorf("after refresh: got %q", got)
	}
	if c.Version() != "v1" {
		t.Errorf("version: got %q", c.Version())
	}
	if langs := c.EnabledLanguages(); len(langs) != 2 {
		t.Errorf("enabled langs: got %v", langs)
	}

	// Second time: version unchanged → the server returns 304 and the old snapshot is kept
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatalf("second refresh: %v", err)
	}
	if got := c.T(ctxLang("zh"), "k"); got != "你好" {
		t.Errorf("after 304: got %q", got)
	}
}

func TestFetchBundle_VersionChange(t *testing.T) {
	m := newMockBundleServer(map[string]map[string]string{
		"k": {"zh": "旧"},
	}, "v1")
	defer m.Close()

	c := New(WithSource(m.URL))
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Change the content + version
	m.entries["k"] = map[string]string{"zh": "新"}
	v2 := "v2"
	m.version.Store(&v2)

	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := c.T(ctxLang("zh"), "k"); got != "新" {
		t.Errorf("after version change: got %q", got)
	}
}

func TestFetchBundle_ErrorKeepsOldSnapshot(t *testing.T) {
	m := newMockBundleServer(map[string]map[string]string{
		"k": {"zh": "旧"},
	}, "v1")

	c := New(WithSource(m.URL))
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Shut down the server to force a fetch failure
	m.Close()
	if err := c.Refresh(context.Background()); err == nil {
		t.Error("expected refresh error after server down")
	}
	// The old snapshot is still usable
	if got := c.T(ctxLang("zh"), "k"); got != "旧" {
		t.Errorf("old snapshot after error: got %q", got)
	}
}

func TestFetchBundle_Non200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := New(WithSource(srv.URL))
	if err := c.Refresh(context.Background()); err == nil {
		t.Error("expected error on 500")
	}
}

// A server that always answers HTTP 200 returns errors as 200 + {code,msg} (without version).
// The client should reject it and keep the old snapshot rather than overwrite it with an empty bundle.
func TestFetchBundle_ErrorBodyWith200KeepsOld(t *testing.T) {
	var errorMode atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if errorMode.Load() {
			_, _ = w.Write([]byte(`{"code":7502,"msg":"db error"}`))
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_ = json.NewEncoder(w).Encode(bundleResponse{
			Version: "v1",
			Entries: map[string]map[string]string{"k": {"zh": "旧"}},
		})
	}))
	defer srv.Close()

	c := New(WithSource(srv.URL))
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Switch to the error response (200 + {code,msg})
	errorMode.Store(true)
	if err := c.Refresh(context.Background()); err == nil {
		t.Error("expected error on 200 error-body (missing version)")
	}
	// The old snapshot is still there and was not overwritten by an empty bundle
	if got := c.T(ctxLang("zh"), "k"); got != "旧" {
		t.Errorf("old snapshot kept: got %q", got)
	}
}

func TestBundleURL_Scope(t *testing.T) {
	c := New(WithSource("http://host:8080/"), WithScope("channel"))
	u, err := c.bundleURL()
	if err != nil {
		t.Fatal(err)
	}
	want := "http://host:8080/moss/api/v1/i18n/bundle?scope=channel"
	if u != want {
		t.Errorf("bundleURL: got %q; want %q", u, want)
	}
}

func TestEnabledLanguages_FiltersDisabled(t *testing.T) {
	c := New()
	c.snap.Store(&snapshot{
		version: "v1",
		languages: []Language{
			{Code: "en", Enabled: true},
			{Code: "zz", Enabled: false},
		},
		entries: map[string]map[string]string{},
	})
	got := c.EnabledLanguages()
	if len(got) != 1 || got[0] != "en" {
		t.Errorf("EnabledLanguages should filter disabled: got %v", got)
	}
}
