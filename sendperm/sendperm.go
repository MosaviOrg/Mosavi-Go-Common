// Package sendperm is the authoritative wire contract of channel-service's
// internal send-permission API. Both the server (channel-service) and the
// client (ws-gateway) import this package; neither may define its own copy of
// the route, response structs, or reason strings.
//
// Wire shape (HTTP status is always 200; business status rides the code field):
//
//	GET /internal/v1/channels/{channelId}/send-permission?pubkey={pubkey}
//	→ {"code":0,"msg":"ok","data":{"allowed":false,"reason":"muted"}}
//
// The contract fields are code and data; msg is human-facing information and
// NOT part of the contract (server implementations may return any localized
// string — clients must not depend on its value).
// A business denial is expressed as data.allowed=false plus a reason (code
// stays 0). Query/system errors use a non-zero code with data null — Data then
// unmarshals to its zero value (Allowed=false), so callers MUST check
// Code != 0 before reading Data, or a system error will be misread as a
// denial.
package sendperm

import "net/url"

// GinRoute is the relative path the server registers under its /internal/v1
// route group.
const GinRoute = "/channels/:channelId/send-permission"

// pathPrefix is the full client-side path prefix (including /internal/v1).
const pathPrefix = "/internal/v1/channels/"

// Path builds the client request path (without host). channelID and pubkey
// are URL-escaped.
func Path(channelID, pubkey string) string {
	return pathPrefix + url.PathEscape(channelID) + "/send-permission?pubkey=" + url.QueryEscape(pubkey)
}

// Data is the business payload of send-permission (the response data field).
type Data struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
}

// Response is the full response for client-side unmarshaling (same envelope
// as go-common response.Result, with a strongly-typed Data).
type Response struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data Data   `json:"data"`
}

// Canonical deny reason values (returned by the server; clients may branch on
// or display them). They map to the channel message validation scenario list:
const (
	DenyNotMember   = "not a channel member" // not a member of the channel
	DenyLeft        = "left the channel"     // left or was removed
	DenyBlacklisted = "blacklisted"          // blacklisted
	DenyDissolved   = "channel dissolved"    // channel dissolved
	DenyAllMuted    = "all members muted"    // all-member mute (regular members)
	DenyMuted       = "muted"                // individually muted
)
