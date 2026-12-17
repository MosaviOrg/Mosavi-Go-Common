package sendperm

import (
	"encoding/json"
	"testing"
)

// The contract is pinned here: code and data are contract (changing an
// assertion = changing the protocol; both sides must upgrade the go-common
// version together). msg is human-facing and not asserted — the sample below
// uses a neutral placeholder; production emits a localized string, and its
// value must never matter to a client.

// sampleServerBody follows the server's envelope shape (response.Success:
// {code, msg, data}); msg is a placeholder, not asserted.
const sampleServerBody = `{"code":0,"msg":"ok","data":{"allowed":false,"reason":"muted"}}`

func TestResponseWireFormat(t *testing.T) {
	// Unmarshal the sample: contract fields code/data must parse to the right
	// values; msg only passes through, its value is not asserted.
	var r Response
	if err := json.Unmarshal([]byte(sampleServerBody), &r); err != nil {
		t.Fatalf("unmarshal sample body: %v", err)
	}
	if r.Code != 0 || r.Data.Allowed || r.Data.Reason != DenyMuted {
		t.Fatalf("unmarshal mismatch: %+v", r)
	}
	if r.Msg == "" {
		t.Fatal("msg should pass through")
	}

	// Pin the serialized form of the data sub-object (field names/order).
	out, err := json.Marshal(Data{Allowed: false, Reason: DenyMuted})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if golden := `{"allowed":false,"reason":"muted"}`; string(out) != golden {
		t.Fatalf("data marshal drift:\n got %s\nwant %s", out, golden)
	}

	// Error response: data null → Data unmarshals to zero value; callers must
	// check Code first.
	var e Response
	if err := json.Unmarshal([]byte(`{"code":6409,"msg":"system error","data":null}`), &e); err != nil {
		t.Fatalf("unmarshal error body: %v", err)
	}
	if e.Code != 6409 || e.Data.Allowed {
		t.Fatalf("error body mismatch: %+v", e)
	}
}

func TestPath(t *testing.T) {
	got := Path("chan/1", "pub key")
	want := "/internal/v1/channels/chan%2F1/send-permission?pubkey=pub+key"
	if got != want {
		t.Fatalf("Path drift:\n got %s\nwant %s", got, want)
	}
}

func TestDenyReasons(t *testing.T) {
	// Reason strings are part of the wire contract; changing a value =
	// changing the protocol.
	pins := []struct{ got, want string }{
		{DenyNotMember, "not a channel member"},
		{DenyLeft, "left the channel"},
		{DenyBlacklisted, "blacklisted"},
		{DenyDissolved, "channel dissolved"},
		{DenyAllMuted, "all members muted"},
		{DenyMuted, "muted"},
	}
	for _, p := range pins {
		if p.got != p.want {
			t.Fatalf("reason drift: %q != %q", p.got, p.want)
		}
	}
}
