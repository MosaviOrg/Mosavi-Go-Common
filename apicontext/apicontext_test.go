package apicontext

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/apicontext/header"
	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

// ===== New / NewApiContext / FromRequest =====

func TestNew(t *testing.T) {
	c := New()
	if c.TraceId == "" || c.RootTraceId == "" {
		t.Error("New() should auto-generate non-empty TraceId/RootTraceId")
	}
	if c.TraceId != c.RootTraceId {
		t.Errorf("New() TraceId(%s) should equal RootTraceId(%s)", c.TraceId, c.RootTraceId)
	}
	if c.Context == nil {
		t.Error("Context should not be nil")
	}
}

func TestNewApiContext_Nil(t *testing.T) {
	c := NewApiContext(nil)
	if c == nil || c.TraceId == "" {
		t.Error("NewApiContext(nil) should return valid ApiContext with generated TraceId")
	}
}

func TestFromRequest_Nil(t *testing.T) {
	c := FromRequest(nil)
	if c == nil || c.TraceId == "" {
		t.Error("FromRequest(nil) should return valid ApiContext")
	}
}

// ===== TraceId fill-in rules (4 combinations) =====

func TestTraceIDFilling(t *testing.T) {
	cases := []struct {
		name  string
		trace string
		root  string
		check func(*testing.T, *ApiContext)
	}{
		{
			name: "both empty → both newly generated",
			check: func(t *testing.T, c *ApiContext) {
				if c.TraceId == "" || c.TraceId != c.RootTraceId {
					t.Errorf("expected new TraceId == RootTraceId; got trace=%q root=%q", c.TraceId, c.RootTraceId)
				}
			},
		},
		{
			name:  "only Trace present → promoted to Root",
			trace: "abc",
			check: func(t *testing.T, c *ApiContext) {
				if c.TraceId != "abc" || c.RootTraceId != "abc" {
					t.Errorf("expected trace=abc root=abc; got trace=%q root=%q", c.TraceId, c.RootTraceId)
				}
			},
		},
		{
			name: "only Root present → Trace newly generated",
			root: "root-1",
			check: func(t *testing.T, c *ApiContext) {
				if c.TraceId == "" || c.TraceId == "root-1" || c.RootTraceId != "root-1" {
					t.Errorf("expected trace=new root=root-1; got trace=%q root=%q", c.TraceId, c.RootTraceId)
				}
			},
		},
		{
			name:  "both present → original values",
			trace: "t-1",
			root:  "r-1",
			check: func(t *testing.T, c *ApiContext) {
				if c.TraceId != "t-1" || c.RootTraceId != "r-1" {
					t.Errorf("expected trace=t-1 root=r-1; got trace=%q root=%q", c.TraceId, c.RootTraceId)
				}
			},
		},
	}

	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if cs.trace != "" {
				req.Header.Set(header.TraceID, cs.trace)
			}
			if cs.root != "" {
				req.Header.Set(header.RootTraceID, cs.root)
			}
			cs.check(t, FromRequest(req))
		})
	}
}

// ===== NewApiContext side effect: writes the response headers =====

func TestNewApiContext_WritesResponseHeader(t *testing.T) {
	w := httptest.NewRecorder()
	gctx, _ := gin.CreateTestContext(w)
	gctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	gctx.Request.Header.Set(header.TraceID, "trace-x")
	gctx.Request.Header.Set(header.RootTraceID, "root-x")

	c := NewApiContext(gctx)
	if c.TraceId != "trace-x" {
		t.Errorf("trace = %q, want trace-x", c.TraceId)
	}
	// gin.Context.Header writes to the ResponseWriter immediately
	if w.Header().Get(header.TraceID) != "trace-x" {
		t.Errorf("response Trace-Id = %q, want trace-x", w.Header().Get(header.TraceID))
	}
	if w.Header().Get(header.RootTraceID) != "root-x" {
		t.Errorf("response Root-Trace-Id = %q, want root-x", w.Header().Get(header.RootTraceID))
	}
}

// ===== NewApiContext parses UA / Pubkey / Device-Id =====

func TestNewApiContext_ParsesAllFields(t *testing.T) {
	w := httptest.NewRecorder()
	gctx, _ := gin.CreateTestContext(w)
	gctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	gctx.Request.Header.Set(header.UserAgent, "Version/1.0 OS/ios")
	gctx.Request.Header.Set(header.Pubkey, "pub-1")
	gctx.Request.Header.Set(header.DeviceID, "dev-1")

	c := NewApiContext(gctx)
	if c.UserAgent.Version != "1.0" || c.UserAgent.OS != "ios" {
		t.Errorf("UA parse failed: %+v", c.UserAgent)
	}
	if c.Pubkey != "pub-1" || c.DeviceID != "dev-1" {
		t.Errorf("pubkey/deviceID = %q/%q", c.Pubkey, c.DeviceID)
	}
	if c.GetRawUserAgent() != "Version/1.0 OS/ios" {
		t.Errorf("GetRawUserAgent = %q", c.GetRawUserAgent())
	}
}

// ===== Detach =====

func TestDetach_CtxNotCancelled(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	c := &ApiContext{Context: parent, TraceId: "t", RootTraceId: "r", Pubkey: "p"}

	d := c.Detach()
	cancel() // cancel the parent ctx

	select {
	case <-d.Context.Done():
		t.Error("Detach() ctx should not be cancelled when parent is")
	case <-time.After(50 * time.Millisecond):
		// Expect: Done() does not fire within 50ms
	}

	// Fields should be kept
	if d.TraceId != "t" || d.RootTraceId != "r" || d.Pubkey != "p" {
		t.Errorf("Detach() should preserve fields; got %+v", d)
	}
}

func TestDetach_DeadlineNotInherited(t *testing.T) {
	parent, cancel := context.WithDeadline(context.Background(), time.Now().Add(10*time.Millisecond))
	defer cancel()
	c := &ApiContext{Context: parent, TraceId: "t", RootTraceId: "r"}

	d := c.Detach()
	// Wait for the parent deadline to pass
	time.Sleep(30 * time.Millisecond)

	if _, hasDeadline := d.Context.Deadline(); hasDeadline {
		t.Error("Detach() ctx should not inherit deadline")
	}
	if d.Context.Err() != nil {
		t.Errorf("Detach() ctx should still be alive; got err = %v", d.Context.Err())
	}
}

// ===== Trace =====

func TestTrace_NewTraceIdSameRoot(t *testing.T) {
	c := &ApiContext{TraceId: "t1", RootTraceId: "r1"}
	d := c.Trace()
	if d.TraceId == c.TraceId {
		t.Error("Trace() should generate new TraceId")
	}
	if d.RootTraceId != "r1" {
		t.Errorf("Trace() RootTraceId = %q, want r1", d.RootTraceId)
	}
	// The original object is unchanged
	if c.TraceId != "t1" {
		t.Error("Trace() should not mutate original")
	}
}

func TestTrace_RootEmptyPromoted(t *testing.T) {
	c := &ApiContext{TraceId: "t1", RootTraceId: ""}
	d := c.Trace()
	if d.RootTraceId != "t1" {
		t.Errorf("Trace() should promote TraceId to RootTraceId; got %q", d.RootTraceId)
	}
}

// ===== WriteTraceIdsToRequest / WriteTraceIdsToHeader =====

func TestWriteTraceIdsToRequest(t *testing.T) {
	c := &ApiContext{TraceId: "t", RootTraceId: "r"}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(header.TraceID, "old") // should be overwritten
	c.WriteTraceIdsToRequest(req)

	if req.Header.Get(header.TraceID) != "t" {
		t.Errorf("Trace-Id = %q, want t", req.Header.Get(header.TraceID))
	}
	if req.Header.Get(header.RootTraceID) != "r" {
		t.Errorf("Root-Trace-Id = %q, want r", req.Header.Get(header.RootTraceID))
	}
}

func TestWriteTraceIdsToRequest_Nil(t *testing.T) {
	c := &ApiContext{TraceId: "t"}
	c.WriteTraceIdsToRequest(nil) // must not panic
}

func TestWriteTraceIdsToHeader(t *testing.T) {
	c := &ApiContext{TraceId: "t", RootTraceId: "r"}
	h := http.Header{}
	c.WriteTraceIdsToHeader(h)
	if h.Get(header.TraceID) != "t" || h.Get(header.RootTraceID) != "r" {
		t.Errorf("WriteTraceIdsToHeader failed: %v", h)
	}
}

func TestWriteTraceIdsToHeader_Nil(t *testing.T) {
	c := &ApiContext{TraceId: "t"}
	c.WriteTraceIdsToHeader(nil) // must not panic
}

// ===== Chainable setters =====

func TestWith_Setters(t *testing.T) {
	c := New().
		WithPubkey("pub").
		WithDeviceID("dev").
		WithUserAgent(UserAgentInfo{Version: "1.0"})

	if c.Pubkey != "pub" || c.DeviceID != "dev" || c.UserAgent.Version != "1.0" {
		t.Errorf("setter failed: %+v", c)
	}
}

// ===== Getters smoke =====

func TestGetters(t *testing.T) {
	c := &ApiContext{
		TraceId:     "t",
		RootTraceId: "r",
		Pubkey:      "p",
		DeviceID:    "d",
		UserAgent:   UserAgentInfo{Version: "1.0", RawUserAgent: "Version/1.0"},
	}

	if c.GetTraceId() != "t" || c.GetRootTraceId() != "r" {
		t.Error("GetTraceId/GetRootTraceId failed")
	}
	if c.GetPubkey() != "p" || c.GetDeviceID() != "d" {
		t.Error("GetPubkey/GetDeviceID failed")
	}
	if c.GetUserAgent().Version != "1.0" {
		t.Error("GetUserAgent failed")
	}
	if c.GetRawUserAgent() != "Version/1.0" {
		t.Error("GetRawUserAgent failed")
	}
}
