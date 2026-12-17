// Package relayrpc is the authoritative wire contract of the relay's internal
// HTTP API (the gateway publishes events, counts, and asks REQ admission over
// HTTP instead of a per-session relay websocket).
//
// The relay (Mosavi-Relay-Service) does NOT import this package: it defines
// local structs with identical JSON shapes, and both repos keep an identical
// copy of testdata/fixtures — each side asserts its own types against the
// fixtures, which locks the contract in both test suites.
//
// Request bodies:
//   - PathEvents:      the raw nostr event object, passed through verbatim.
//   - PathEventsBatch: the raw JSON array of event objects.
//   - PathCount, PathReqAccept, PathQuery: FiltersRequest ({"filters":[...]}).
//
// Identity headers (HeaderPubkey / HeaderRealIP / HeaderTraceID) carry the
// edge-authenticated caller. HeaderPubkey is REQUIRED — without it the
// relay's scope policy silently disables itself. It is NOT a NIP-42 auth
// substitute: the relay does not treat it as an authenticated pubkey, so
// NIP-70 protected events keep their current always-rejected semantics.
//
// All /internal/v1/* endpoints require HeaderSecret. An unset secret on the
// relay side disables the endpoints entirely (404), so the query-service
// role, which shares the same mux, never exposes them.
package relayrpc

import "encoding/json"

const (
	PathEvents      = "/internal/v1/events"
	PathEventsBatch = "/internal/v1/events/batch"
	PathCount       = "/internal/v1/count"
	PathReqAccept   = "/internal/v1/req-accept"
	PathQuery       = "/query"

	HeaderPubkey  = "Pubkey"
	HeaderRealIP  = "X-Real-Ip"
	HeaderTraceID = "Trace-Id"
	HeaderSecret  = "X-Internal-Secret"
)

// OKResult mirrors the relay's per-event outcome. A duplicate submission is
// ok:true with reason "duplicate: event already exists" — the relay still
// re-broadcasts it (compensation path for commit-ok + XADD-fail + retry), so
// callers must treat it as success.
type OKResult struct {
	EventID string `json:"event_id"`
	OK      bool   `json:"ok"`
	Reason  string `json:"reason"`
}

// BatchResponse mirrors doEvents' two reply shapes. Discriminator rule:
// Aborted=true → Results is empty and the gateway replies a single abort-form
// ["OK",AbortEventID,false,AbortReason] with no trailer; Aborted=false →
// Results correspond one-to-one with the submitted events, and the gateway
// replies per-event OKs followed by the ["OK","",true,"batch processed"]
// trailer.
type BatchResponse struct {
	Results      []OKResult `json:"results"`
	Aborted      bool       `json:"aborted"`
	AbortEventID string     `json:"abort_event_id"`
	AbortReason  string     `json:"abort_reason"`
}

// CountResponse carries COUNT's three mutually exclusive reply shapes:
// ClosedReason non-empty → CLOSED; else Notice non-empty → NOTICE; else →
// COUNT (Count=0 is a valid count, not an absence).
type CountResponse struct {
	Count        int64  `json:"count"`
	ClosedReason string `json:"closed_reason"`
	Notice       string `json:"notice"`
}

// FiltersRequest is the shared request body of count, req-accept and /query.
// Filters are passed through as raw JSON so limit:0 detection and any
// go-nostr version differences stay on the relay side.
type FiltersRequest struct {
	Filters []json.RawMessage `json:"filters"`
}

// ReqAcceptResponse is the REQ admission verdict (full AcceptReqWithReason
// chain: scope, blocklist, MaxFilters, anchor). Reason is the CLOSED text the
// gateway forwards verbatim on rejection.
//
// Rewritten / Filters are the additive extension for the relay's exposure
// rewrite (narrowing a REQ to what the caller may see). Both are omitted unless the relay runs the rewrite in enforce mode and narrowed
// the request, so the pre-rewrite wire shape and older consumers are
// unaffected. With Rewritten=true, Filters are the filters to index and
// query instead of the ones sent; Rewritten=true with no Filters means every
// filter was dropped (reply EOSE, register nothing). Filters are kept as raw
// JSON (like FiltersRequest) so limit:0 and go-nostr version differences are
// parsed by the consumer's own filter parser.
type ReqAcceptResponse struct {
	Accepted  bool              `json:"accepted"`
	Reason    string            `json:"reason"`
	Rewritten bool              `json:"rewritten,omitempty"`
	Filters   []json.RawMessage `json:"filters,omitempty"`
}

// QueryResponse is /query's reply envelope. FailedFilters is an additive
// extension (omitted when zero, so older consumers are unaffected): the
// count of filters whose store query errored. Any FailedFilters > 0 means
// the history result is incomplete and callers must treat the whole query as
// failed — a relay without this extension logs such errors and still replies
// code:0.
type QueryResponse struct {
	Code          int               `json:"code"`
	Msg           string            `json:"msg"`
	Data          []json.RawMessage `json:"data"`
	FailedFilters int               `json:"failed_filters,omitempty"`
}
