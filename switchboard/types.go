package switchboard

import "encoding/json"

// PresenceEvent represents a client online / offline event.
// It is sent by Switchboard through Direction A to the stream of the downstream service (package svcstream).
type PresenceEvent struct {
	// Type is always "presence".
	Type string `json:"type"`
	// Event is "online" or "offline".
	Event string `json:"event"`
	// Pubkey is the client's Nostr public key (hex, 64 characters).
	Pubkey string `json:"pubkey"`
	// DeviceID is the unique device identifier, with a nanosecond suffix to tell apart multiple connections of the same device.
	DeviceID string `json:"device_id,omitempty"`
	// Environment comes from the Environment/<value> field of the client UA; by current convention it is "pre" or empty (prod / normal).
	// Downstream services normally do not need to read this field; environment isolation is done by Switchboard when routing the delivery.
	Environment string `json:"environment,omitempty"`
	// Timestamp is the Unix time in seconds at which the event happened.
	Timestamp int64 `json:"timestamp"`
}

// ClientEnvelope represents a business message sent by a client through Switchboard to a downstream service.
// It is sent by Switchboard through Direction A and is produced only when a client uses the client_message protocol.
type ClientEnvelope struct {
	// Type is always "client_message".
	Type string `json:"type"`
	// Pubkey is the Nostr public key of the sending client.
	Pubkey string `json:"pubkey"`
	// DeviceID is the device ID of the sender.
	DeviceID string `json:"device_id,omitempty"`
	// Category is the business category the message belongs to; it corresponds to the category registered by the service.
	Category string `json:"category"`
	// EncryptKey is the end-to-end encryption key (base64); empty means plaintext.
	EncryptKey string `json:"encrypt_key,omitempty"`
	// Data is the business payload; it is not parsed at the SDK level.
	Data json.RawMessage `json:"data"`
	// Timestamp is the Unix time in seconds at which the message entered Switchboard.
	Timestamp int64 `json:"timestamp"`
}

// ForwardMsg is the frame a WebSocket client receives for a Direction B push (built by pushstream.ClientFrame).
// It documents the client-side format; applications normally do not need to construct it directly.
type ForwardMsg struct {
	Category   string          `json:"category"`
	EncryptKey string          `json:"encrypt_key,omitempty"`
	Data       json.RawMessage `json:"data"`
}
