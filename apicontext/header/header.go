// Package header exports the HTTP header constants used by apicontext
//
// It is a separate subpackage so that callers do not have to hard-code the strings.
package header

const (
	// TraceID is the TraceId of the current request (UUID v4)
	TraceID = "Trace-Id"

	// RootTraceID is the TraceId of the root trace (for cross-service correlation)
	RootTraceID = "Root-Trace-Id"

	// Pubkey is the Nostr public key (optional; sent by mobile clients after login)
	Pubkey = "Pubkey"

	// DeviceID is the device identifier (optional; mobile client identity)
	DeviceID = "Device-Id"

	// UserAgent is the standard HTTP User-Agent
	UserAgent = "User-Agent"
)
