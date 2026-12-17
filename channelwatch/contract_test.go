package channelwatch

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Complete protocol sample: changing any line changes the wire contract, and both sides must be upgraded together.
func TestWireContract(t *testing.T) {
	for _, tc := range []struct {
		line  string
		first bool
	}{
		{`{"code":0,"data":{"type":"ready","cleanupFrame":["CLOSE","channel-agg-1"],"frame":["REQ","channel-agg-1",{"kinds":[4001,5],"#p":["a"],"limit":0}],"channels":["a"]}}`, true},
		{`{"code":0,"data":{"type":"ready","cleanupFrame":["CLOSE","channel-agg-1"],"frame":["CLOSE","channel-agg-1"],"channels":[]}}`, true},
		{`{"code":0,"data":{"type":"frame","frame":["REQ","channel-agg-1",{"kinds":[4001,5],"#p":["b","c"],"limit":0}],"channels":["b","c"]}}`, false},
		{`{"code":0,"data":{"type":"frame","frame":["CLOSE","channel-agg-1"],"channels":[]}}`, false},
		{`{"code":0,"data":{"type":"heartbeat"}}`, false},
		{`{"code":0,"data":{"type":"end","reason":"source_unavailable"}}`, false},
		{`{"code":0,"data":{"type":"end","reason":"capacity_exceeded","permanent":true}}`, false},
	} {
		r, err := Decode([]byte(tc.line), "channel-agg-1", tc.first)
		if err != nil {
			t.Fatalf("%s: %v", tc.line, err)
		}
		if err := r.Data.CheckChannels(); err != nil {
			t.Fatalf("%s: %v", tc.line, err)
		}
		b, err := Encode(r)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(string(b)) != tc.line {
			t.Fatalf("wire changed: %s", b)
		}
	}
	req := Request{Pubkey: strings.Repeat("a", 64), SubID: "channel-agg-1"}
	if b, _ := json.Marshal(req); string(b) != `{"pubkey":"`+req.Pubkey+`","subId":"channel-agg-1"}` || req.Validate() != nil {
		t.Fatalf("request wire changed: %s", b)
	}
	// The limit must not exceed the Relay's inbound single-frame limit, otherwise an oversized frame makes the Relay drop the upstream connection.
	if MaxRecordBytes != 512000 {
		t.Fatal("record limit changed: re-check the Relay inbound frame limit")
	}
	// The server is released first: unknown fields must not make an old gateway reject records.
	if _, err := Decode([]byte(`{"code":0,"msg":"ok","data":{"type":"heartbeat","added":1}}`), "channel-agg-1", false); err != nil {
		t.Fatal(err)
	}
	// A missing permanent must be treated as retryable.
	if r, _ := Decode([]byte(`{"code":0,"data":{"type":"end","reason":"server_draining"}}`), "channel-agg-1", false); r.Data.Permanent {
		t.Fatal("missing permanent must mean retryable")
	}
	// The heartbeat must be far below the idle timeout, and the idle timeout must be below the internal load balancer's 60 seconds, otherwise all streams are dropped periodically.
	if 2*HeartbeatInterval >= IdleTimeout || IdleTimeout >= 60*time.Second || ReadyTimeout >= IdleTimeout {
		t.Fatal("stream timing contract broken")
	}
}

func TestRejectBrokenStream(t *testing.T) {
	for _, tc := range []struct {
		line  string
		first bool
	}{
		{`{"code":0,"data":{"type":"heartbeat"}}`, true},
		{`{"code":0,"data":{"type":"ready","cleanupFrame":["REQ","channel-agg-1",{}],"frame":["CLOSE","channel-agg-1"]}}`, true},
		{`{"code":0,"data":{"type":"ready","cleanupFrame":["CLOSE","other"],"frame":["CLOSE","channel-agg-1"]}}`, true},
		{`{"code":0,"data":{"type":"ready","cleanupFrame":["CLOSE","channel-agg-1"],"frame":["EVENT","channel-agg-1",{}]}}`, true},
		{`{"code":0,"data":{"type":"ready","cleanupFrame":["CLOSE","channel-agg-1"],"frame":["CLOSE","channel-agg-1"]}}`, false},
		{`{"code":7501,"data":{"type":"heartbeat"}}`, false},
		{`{"code":0,"data":{"type":"end"}}`, false},
		{`{"code":0,"data":{"type":"heartbeat"}}{}`, false},
	} {
		if _, err := Decode([]byte(tc.line), "channel-agg-1", tc.first); err == nil {
			t.Errorf("accepted %s", tc.line)
		}
	}
	if _, err := Encode(Record{Data: Data{Type: Frame, Frame: json.RawMessage("bad")}}); err == nil {
		t.Fatal("invalid JSON")
	}
	if _, err := Encode(Record{Data: Data{Type: End, Reason: strings.Repeat("a", MaxRecordBytes)}}); err == nil {
		t.Fatal("oversize accepted")
	}
	for _, r := range []Request{{}, {strings.Repeat("x", 64), "channel-agg-1"}, {strings.Repeat("A", 64), "channel-agg-1"}, {strings.Repeat("a", 64), "wrong"}} {
		if r.Validate() == nil {
			t.Fatalf("invalid request accepted: %+v", r)
		}
	}
}

// channels and frame are two forms of the same set, and any drift must be caught by the contract check; Decode itself does not enforce it.
func TestChannelsMustMatchFrame(t *testing.T) {
	for _, line := range []string{
		`{"code":0,"data":{"type":"frame","frame":["REQ","channel-agg-1",{"#p":["a","b"]}],"channels":["a"]}}`,
		`{"code":0,"data":{"type":"frame","frame":["REQ","channel-agg-1",{"#p":["b","a"]}],"channels":["a","b"]}}`,
		`{"code":0,"data":{"type":"frame","frame":["CLOSE","channel-agg-1"],"channels":["a"]}}`,
		`{"code":0,"data":{"type":"frame","frame":["REQ","channel-agg-1",{"#p":[]}],"channels":[]}}`,
		`{"code":0,"data":{"type":"frame","frame":["CLOSE","channel-agg-1"]}}`,
		`{"code":0,"data":{"type":"heartbeat","channels":[]}}`,
	} {
		r, err := Decode([]byte(line), "channel-agg-1", false)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if r.Data.CheckChannels() == nil {
			t.Errorf("drift accepted: %s", line)
		}
	}
}
