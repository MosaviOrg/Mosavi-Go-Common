package relayrpc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testSecret = "s3cret"
	testPubkey = "1111111111111111111111111111111111111111111111111111111111111111"
)

var testID = Identity{Pubkey: testPubkey, RealIP: "192.0.2.1", TraceID: "trace-1"}

// fixtureServer replies to one expected path with a fixture body after
// asserting method, headers and request body shape.
func fixtureServer(t *testing.T, wantPath, wantBodyFixture, replyFixture string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != wantPath {
			t.Errorf("path = %s, want %s", r.URL.Path, wantPath)
		}
		if got := r.Header.Get(HeaderSecret); got != testSecret {
			t.Errorf("secret header = %q", got)
		}
		if got := r.Header.Get(HeaderPubkey); got != testPubkey {
			t.Errorf("pubkey header = %q", got)
		}
		if got := r.Header.Get(HeaderRealIP); got != "192.0.2.1" {
			t.Errorf("real-ip header = %q", got)
		}
		if got := r.Header.Get(HeaderTraceID); got != "trace-1" {
			t.Errorf("trace header = %q", got)
		}
		if wantBodyFixture != "" {
			var want, got any
			if err := json.Unmarshal(readFixture(t, wantBodyFixture), &want); err != nil {
				t.Fatal(err)
			}
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Fatalf("decode request body: %v", err)
			}
			wb, _ := json.Marshal(want)
			gb, _ := json.Marshal(got)
			if string(wb) != string(gb) {
				t.Errorf("request body mismatch\nwant %s\ngot  %s", wb, gb)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(readFixture(t, replyFixture))
	}))
}

func filtersFromFixture(t *testing.T, name string) []json.RawMessage {
	t.Helper()
	var req FiltersRequest
	if err := json.Unmarshal(readFixture(t, name), &req); err != nil {
		t.Fatal(err)
	}
	return req.Filters
}

func TestPublish(t *testing.T) {
	srv := fixtureServer(t, PathEvents, "events_request.json", "ok_result_success.json")
	defer srv.Close()
	c := New(srv.URL, testSecret, 2*time.Second, 2*time.Second)
	res, err := c.Publish(context.Background(), testID, readFixture(t, "events_request.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.EventID == "" {
		t.Errorf("unexpected result: %+v", res)
	}
}

func TestPublishBatchAbortForm(t *testing.T) {
	srv := fixtureServer(t, PathEventsBatch, "batch_request.json", "batch_response_abort.json")
	defer srv.Close()
	c := New(srv.URL, testSecret, 2*time.Second, 2*time.Second)
	var evts []json.RawMessage
	if err := json.Unmarshal(readFixture(t, "batch_request.json"), &evts); err != nil {
		t.Fatal(err)
	}
	res, err := c.PublishBatch(context.Background(), testID, evts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Aborted || len(res.Results) != 0 || res.AbortReason == "" {
		t.Errorf("abort form parsed wrong: %+v", res)
	}
}

func TestCountThreeShapes(t *testing.T) {
	for _, tc := range []struct {
		reply string
		check func(CountResponse) bool
	}{
		{"count_response_count.json", func(r CountResponse) bool { return r.ClosedReason == "" && r.Notice == "" && r.Count == 0 }},
		{"count_response_closed.json", func(r CountResponse) bool { return r.ClosedReason != "" }},
		{"count_response_notice.json", func(r CountResponse) bool { return r.Notice != "" }},
	} {
		srv := fixtureServer(t, PathCount, "count_request.json", tc.reply)
		c := New(srv.URL, testSecret, 2*time.Second, 2*time.Second)
		res, err := c.Count(context.Background(), testID, filtersFromFixture(t, "count_request.json"))
		srv.Close()
		if err != nil {
			t.Fatalf("%s: %v", tc.reply, err)
		}
		if !tc.check(res) {
			t.Errorf("%s: shape check failed: %+v", tc.reply, res)
		}
	}
}

func TestReqAcceptReject(t *testing.T) {
	srv := fixtureServer(t, PathReqAccept, "req_accept_request.json", "req_accept_response_reject.json")
	defer srv.Close()
	c := New(srv.URL, testSecret, 2*time.Second, 2*time.Second)
	res, err := c.ReqAccept(context.Background(), testID, filtersFromFixture(t, "req_accept_request.json"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted || res.Reason == "" {
		t.Errorf("reject parsed wrong: %+v", res)
	}
}

func TestReqAcceptRewritten(t *testing.T) {
	srv := fixtureServer(t, PathReqAccept, "req_accept_request.json", "req_accept_response_rewritten.json")
	defer srv.Close()
	c := New(srv.URL, testSecret, 2*time.Second, 2*time.Second)
	res, err := c.ReqAccept(context.Background(), testID, filtersFromFixture(t, "req_accept_request.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Accepted || !res.Rewritten || len(res.Filters) != 1 {
		t.Errorf("rewritten parsed wrong: %+v", res)
	}
}

func TestQueryHistory(t *testing.T) {
	srv := fixtureServer(t, PathQuery, "query_request.json", "query_response_ok.json")
	defer srv.Close()
	c := New(srv.URL, testSecret, 2*time.Second, 2*time.Second)
	events, err := c.QueryHistory(context.Background(), testID, filtersFromFixture(t, "query_request.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Errorf("events = %d, want 1", len(events))
	}
}

// QueryHistory failure triple: HTTP error, code != 0,
// failed_filters > 0 — each must surface as an error, never as "0 events".
func TestQueryHistoryFailures(t *testing.T) {
	replies := []struct {
		name   string
		status int
		body   string
	}{
		{"code-nonzero", http.StatusOK, `{"code":-1,"msg":"blocked: filter not accepted","data":null}`},
		{"failed-filters", http.StatusOK, `{"code":0,"msg":"getEventsSuccess (0 events)","data":[],"failed_filters":1}`},
		{"http-500", http.StatusInternalServerError, `boom`},
	}
	for _, tc := range replies {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		c := New(srv.URL, testSecret, 2*time.Second, 2*time.Second)
		_, err := c.QueryHistory(context.Background(), testID, filtersFromFixture(t, "query_request.json"))
		srv.Close()
		if err == nil {
			t.Errorf("%s: want error, got nil", tc.name)
		}
	}
}

func TestNon200IsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	c := New(srv.URL, testSecret, 2*time.Second, 2*time.Second)
	if _, err := c.Publish(context.Background(), testID, readFixture(t, "events_request.json")); err == nil {
		t.Error("403 must be an error")
	} else if !strings.Contains(err.Error(), "403") {
		t.Errorf("error should carry the status: %v", err)
	}
}

// Retry semantics: a connection-level failure before any response
// bytes is retried exactly once; a timeout is never retried.
func TestRetryOnConnectionReset(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			// Kill the TCP connection before writing anything.
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Fatal("no hijacker")
			}
			conn, _, _ := hj.Hijack()
			conn.Close()
			return
		}
		_, _ = w.Write(readFixture(t, "ok_result_success.json"))
	}))
	defer srv.Close()
	c := New(srv.URL, testSecret, 2*time.Second, 2*time.Second)
	res, err := c.Publish(context.Background(), testID, readFixture(t, "events_request.json"))
	if err != nil {
		t.Fatalf("retry should have recovered: %v", err)
	}
	if !res.OK {
		t.Errorf("unexpected result: %+v", res)
	}
	if n := atomic.LoadInt32(&calls); n != 2 {
		t.Errorf("calls = %d, want 2 (one retry)", n)
	}
}

func TestNoRetryOnTimeout(t *testing.T) {
	var calls int32
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		<-block
	}))
	// LIFO: release the blocked handler BEFORE srv.Close waits on it.
	defer srv.Close()
	defer close(block)
	c := New(srv.URL, testSecret, 150*time.Millisecond, 150*time.Millisecond)
	start := time.Now()
	_, err := c.Publish(context.Background(), testID, readFixture(t, "events_request.json"))
	if err == nil {
		t.Fatal("timeout must be an error")
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Errorf("calls = %d, want 1 (timeouts are never retried)", n)
	}
	if time.Since(start) > time.Second {
		t.Error("timed-out call waited past a single timeout window — looks like it retried")
	}
}
