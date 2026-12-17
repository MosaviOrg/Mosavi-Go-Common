package switchboard

import (
	"encoding/json"
	"testing"
)

// TestPresenceEventRoundtrip verifies that PresenceEvent survives a JSON round trip and that the field names match the protocol.
func TestPresenceEventRoundtrip(t *testing.T) {
	want := PresenceEvent{
		Type:        "presence",
		Event:       "online",
		Pubkey:      "abcdef0123456789",
		DeviceID:    "uuid_2026-05-18T",
		Environment: "pre",
		Timestamp:   1700000000,
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	// Check the actual form of the key field names (per the protocol with the Switchboard server).
	if !contains(b, `"type":"presence"`) ||
		!contains(b, `"event":"online"`) ||
		!contains(b, `"pubkey":"abcdef0123456789"`) ||
		!contains(b, `"device_id":"uuid_2026-05-18T"`) ||
		!contains(b, `"environment":"pre"`) ||
		!contains(b, `"timestamp":1700000000`) {
		t.Fatalf("unexpected wire format: %s", b)
	}
	var got PresenceEvent
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got != want {
		t.Fatalf("roundtrip mismatch: got=%+v want=%+v", got, want)
	}
}

// TestPresenceEventOmitEmpty verifies that optional fields with zero values do not appear in the wire format.
func TestPresenceEventOmitEmpty(t *testing.T) {
	ev := PresenceEvent{
		Type:      "presence",
		Event:     "offline",
		Pubkey:    "ab",
		Timestamp: 1,
	}
	b, _ := json.Marshal(ev)
	if contains(b, "device_id") || contains(b, "environment") {
		t.Fatalf("optional fields should be omitted: %s", b)
	}
}

// TestClientEnvelopeRoundtrip verifies that the RawMessage carried by ClientEnvelope is not corrupted.
func TestClientEnvelopeRoundtrip(t *testing.T) {
	raw := json.RawMessage(`{"cmd":"hi","n":3}`)
	want := ClientEnvelope{
		Type:       "client_message",
		Pubkey:     "ab",
		DeviceID:   "d1",
		Category:   "channel",
		EncryptKey: "key",
		Data:       raw,
		Timestamp:  2,
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got ClientEnvelope
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if string(got.Data) != string(raw) {
		t.Fatalf("Data mangled: %s", got.Data)
	}
	if got.Category != want.Category || got.EncryptKey != want.EncryptKey {
		t.Fatalf("field mismatch: %+v", got)
	}
}

// contains is a simple substring check, to avoid importing strings for a single use.
func contains(b []byte, sub string) bool {
	s := string(b)
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
