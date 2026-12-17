// Package apicontext provides the HTTP request context (TraceId / RootTraceId / UserAgent / Pubkey, etc.)
//
// Design notes:
//   - embeds context.Context, so it can be passed directly as the ctx argument
//   - the TraceId / RootTraceId header names are unified as Trace-Id / Root-Trace-Id (the OTel field names trace.id / root.trace.id are handled by the log package)
//   - Detach lets asynchronous tasks leave the HTTP lifecycle (Go 1.21+ context.WithoutCancel)
//   - Trace creates a child trace (new TraceId, same RootTraceId)
package apicontext

import (
	"context"
	"net/http"

	"github.com/MosaviOrg/Mosavi-Go-Common/apicontext/header"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ApiContext is the standard HTTP request context; it embeds context.Context as its container
type ApiContext struct {
	context.Context
	TraceId     string        // TraceId of the current request (UUID v4)
	RootTraceId string        // TraceId of the root trace (cross-service correlation)
	UserAgent   UserAgentInfo // structured UA (includes RawUserAgent)
	Pubkey      string        // optional (Nostr public key)
	DeviceID    string        // optional (mobile device identifier)
}

// New creates an ApiContext for background tasks
// It embeds context.Background(), generates a TraceId automatically and sets RootTraceId to the same value
func New() *ApiContext {
	traceId := uuid.NewString()
	return &ApiContext{
		Context:     context.Background(),
		TraceId:     traceId,
		RootTraceId: traceId,
	}
}

// NewApiContext constructs an ApiContext from a Gin request
//
// Behavior:
//   - reads the Trace-Id / Root-Trace-Id request headers; fills them in by rule when missing
//   - parses User-Agent / Pubkey / Device-Id
//   - writes Trace-Id / Root-Trace-Id back to the response headers (c.Header)
//   - embeds c.Request.Context() so that upstream cancel/deadline keeps propagating
//
// Note: writing the response headers is a side effect; capture it with httptest.NewRecorder in tests
func NewApiContext(c *gin.Context) *ApiContext {
	if c == nil || c.Request == nil {
		return New()
	}
	apiCtx := buildFromHeaders(c.Request.Context(), c.Request.Header)

	// Side effect: write back the response headers
	c.Header(header.TraceID, apiCtx.TraceId)
	c.Header(header.RootTraceID, apiCtx.RootTraceId)
	return apiCtx
}

// FromRequest constructs from a standard-library *http.Request (for non-Gin frameworks)
// It does not write response headers (there is no ResponseWriter); otherwise it behaves like NewApiContext
func FromRequest(r *http.Request) *ApiContext {
	if r == nil {
		return New()
	}
	return buildFromHeaders(r.Context(), r.Header)
}

// buildFromHeaders constructs an ApiContext from ctx + headers (shared by NewApiContext / FromRequest)
func buildFromHeaders(parent context.Context, h http.Header) *ApiContext {
	traceId := h.Get(header.TraceID)
	rootTraceId := h.Get(header.RootTraceID)

	// TraceId fill-in rules
	switch {
	case traceId == "" && rootTraceId == "":
		traceId = uuid.NewString()
		rootTraceId = traceId
	case traceId != "" && rootTraceId == "":
		rootTraceId = traceId
	case traceId == "" && rootTraceId != "":
		traceId = uuid.NewString()
	}

	rawUA := h.Get(header.UserAgent)
	return &ApiContext{
		Context:     parent,
		TraceId:     traceId,
		RootTraceId: rootTraceId,
		UserAgent:   ParseUserAgent(rawUA),
		Pubkey:      h.Get(header.Pubkey),
		DeviceID:    h.Get(header.DeviceID),
	}
}

// Detach leaves the HTTP request lifecycle; internally it uses context.WithoutCancel(c.Context)
// It keeps TraceId / RootTraceId / UserAgent / Pubkey / DeviceID,
// breaks the cancel chain and drops the deadline
//
// Use it for asynchronous tasks that must keep running after the handler has returned (e.g. push delivery)
func (c *ApiContext) Detach() *ApiContext {
	clone := *c
	clone.Context = context.WithoutCancel(c.Context)
	return &clone
}

// Trace creates a child trace:
//   - TraceId is regenerated (uuid v4)
//   - RootTraceId is kept; if the original RootTraceId is empty, the original TraceId is promoted to RootTraceId
//   - context is kept (not detached)
//
// It returns a new *ApiContext; the original object is unchanged.
func (c *ApiContext) Trace() *ApiContext {
	rootId := c.RootTraceId
	if rootId == "" {
		rootId = c.TraceId
	}
	return &ApiContext{
		Context:     c.Context,
		TraceId:     uuid.NewString(),
		RootTraceId: rootId,
		UserAgent:   c.UserAgent,
		Pubkey:      c.Pubkey,
		DeviceID:    c.DeviceID,
	}
}

// WriteTraceIdsToRequest injects Trace-Id / Root-Trace-Id into the headers of a downstream HTTP request (overwriting headers of the same name)
func (c *ApiContext) WriteTraceIdsToRequest(r *http.Request) {
	if r == nil {
		return
	}
	r.Header.Set(header.TraceID, c.TraceId)
	r.Header.Set(header.RootTraceID, c.RootTraceId)
}

// WriteTraceIdsToHeader injects Trace-Id / Root-Trace-Id into any http.Header (overwriting headers of the same name)
// Suitable for SDK clients and similar scenarios
func (c *ApiContext) WriteTraceIdsToHeader(h http.Header) {
	if h == nil {
		return
	}
	h.Set(header.TraceID, c.TraceId)
	h.Set(header.RootTraceID, c.RootTraceId)
}

// WithPubkey is a chainable setter (returns the same object for chaining)
func (c *ApiContext) WithPubkey(k string) *ApiContext {
	c.Pubkey = k
	return c
}

// WithDeviceID is a chainable setter
func (c *ApiContext) WithDeviceID(id string) *ApiContext {
	c.DeviceID = id
	return c
}

// WithUserAgent is a chainable setter (replaces the whole UserAgentInfo)
func (c *ApiContext) WithUserAgent(ua UserAgentInfo) *ApiContext {
	c.UserAgent = ua
	return c
}

// GetTraceId returns the current TraceId
func (c *ApiContext) GetTraceId() string {
	return c.TraceId
}

// GetRootTraceId returns the TraceId of the root trace
func (c *ApiContext) GetRootTraceId() string {
	return c.RootTraceId
}

// GetUserAgent returns the structured UA
func (c *ApiContext) GetUserAgent() UserAgentInfo {
	return c.UserAgent
}

// GetPubkey returns Pubkey
func (c *ApiContext) GetPubkey() string {
	return c.Pubkey
}

// GetDeviceID returns DeviceID
func (c *ApiContext) GetDeviceID() string {
	return c.DeviceID
}

// GetRawUserAgent returns the raw UA string (equivalent to c.UserAgent.RawUserAgent)
func (c *ApiContext) GetRawUserAgent() string {
	return c.UserAgent.RawUserAgent
}
