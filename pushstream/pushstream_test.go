package pushstream

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/encrypt"
	"github.com/MosaviOrg/Mosavi-Go-Common/shardlease"
	"github.com/nbd-wtf/go-nostr"
	"github.com/redis/go-redis/v9"
)

const pkA = "fcff890c3ed257884ab7927086227fe0400269fc142925cc92be914ea3df2d98"

// Encryption fixtures: a service key and a recipient pubkey generated for each test run, so that no key material is committed.
var testNsec, testPubkey = newTestKeyPair()

func newTestKeyPair() (sk, pk string) {
	sk = nostr.GeneratePrivateKey()
	pk, err := nostr.GetPublicKey(sk)
	if err != nil {
		panic(err)
	}
	return sk, pk
}

// testStream is the shard stream that testPubkey routes to.
func testStream() string {
	return shardlease.StreamName(Prefix, shardlease.ShardOf(testPubkey, Shards))
}

// Routing is part of the wire contract: producers (including non-Go implementations) and the gateway must compute the same stream.
// Rule: FNV-1a 32-bit hash of the bytes of the lowercase hex pubkey, modulo Shards (the vectors were cross-checked with an independent implementation).
func TestStreamGolden(t *testing.T) {
	for pk, want := range map[string]string{
		pkA:                                   "gwpush:shard:29", // fnv1a32 = 0x35975d1d
		strings.Repeat("a", 64):               "gwpush:shard:5",  // fnv1a32 = 0xd96f0f85
		strings.Repeat("0123456789abcdef", 4): "gwpush:shard:37", // fnv1a32 = 0xdf1f5865
	} {
		if got := shardlease.StreamName(Prefix, shardlease.ShardOf(pk, Shards)); got != want {
			t.Fatalf("stream for %s = %s, want %s — the routing contract changed", pk, got, want)
		}
	}
	if RouteKey(strings.ToUpper(pkA)) != "gwpush:route:"+pkA {
		t.Fatalf("RouteKey = %s", RouteKey(pkA))
	}
}

func TestValidate(t *testing.T) {
	frame := json.RawMessage(`{"category":"channel-chat","data":{"a":1}}`)
	valid := map[string]Message{
		"payload only":  {TargetPubkey: pkA, Payload: frame},
		"critical":      {TargetPubkey: pkA, Payload: frame, Priority: PriorityCritical},
		"device fields": {TargetPubkey: pkA, Payload: frame, DeviceID: "d", ExcludeDeviceID: "e"},
	}
	for name, m := range valid {
		if err := m.Validate(); err != nil {
			t.Errorf("%s rejected: %v", name, err)
		}
	}
	ok := valid["payload only"]
	invalid := map[string]func(m *Message){
		"uppercase pubkey":    func(m *Message) { m.TargetPubkey = strings.ToUpper(pkA) },
		"short pubkey":        func(m *Message) { m.TargetPubkey = pkA[:63] },
		"non-hex pubkey":      func(m *Message) { m.TargetPubkey = "z" + pkA[1:] },
		"no payload":          func(m *Message) { m.Payload = nil },
		"invalid json":        func(m *Message) { m.Payload = []byte(`{`) },
		"oversized payload":   func(m *Message) { m.Payload = []byte(`"` + strings.Repeat("x", MaxFrameBytes) + `"`) },
		"noticeable priority": func(m *Message) { m.Priority = "noticeable" },
	}
	for name, mutate := range invalid {
		m := ok
		mutate(&m)
		if m.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPublishDecode(t *testing.T) {
	c := startRedis(t)
	ctx := context.Background()
	full := Message{
		TargetPubkey: pkA, DeviceID: "dev_2026", ExcludeDeviceID: "other",
		Payload:  []byte(`{"cmd":"x"}`),
		Priority: PriorityCritical, MsgID: "m1", Category: "pre-chat-call",
	}

	if err := Publish(ctx, c, full); err == nil || !strings.Contains(err.Error(), "not provisioned") {
		t.Fatalf("publish before EnsureStreams: err = %v, want not provisioned", err)
	}
	if err := shardlease.EnsureStreams(ctx, c, Prefix, Group, Shards); err != nil {
		t.Fatal(err)
	}

	bare := Message{TargetPubkey: pkA, Payload: []byte(`[1,2]`)}
	bad := Message{TargetPubkey: "nope", Payload: []byte(`1`)}
	err := Publish(ctx, c, full, bad, bare)
	if err == nil || !strings.Contains(err.Error(), "1/3") {
		t.Fatalf("err = %v, want 1/3 messages not published", err)
	}

	entries, err := c.XRange(ctx, "gwpush:shard:29", "-", "+").Result()
	if err != nil || len(entries) != 2 {
		t.Fatalf("XRANGE = %d entries, err %v; want 2", len(entries), err)
	}
	for i, want := range []Message{full, bare} {
		got, err := Decode(entries[i].Values)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("entry %d: Decode = %+v, %v; want %+v", i, got, err, want)
		}
	}
	if len(entries[1].Values) != 2 {
		t.Fatalf("empty optional fields must not be written: %v", entries[1].Values)
	}

	// Unknown fields are ignored: fields can be added to the contract in a backward-compatible way.
	vals := full.values()
	vals["future_field"] = "1"
	if got, err := Decode(vals); err != nil || !reflect.DeepEqual(got, full) {
		t.Fatalf("Decode with unknown field = %+v, %v", got, err)
	}
}

// Client version fields are not part of the contract: an entry that carries a per-version alternative frame is decoded
// to the same single frame for everyone, and an entry with no common frame is rejected instead of reaching some clients only.
func TestDecodeIgnoresClientVersionFields(t *testing.T) {
	want := Message{TargetPubkey: pkA, Payload: []byte(`{"category":"group-chat","data":{"g":1}}`)}
	vals := want.values()
	vals["alt_payload"] = `{"category":"group-chat","data":"x"}`
	vals["alt_min_version"] = "9.9.9"
	if got, err := Decode(vals); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Decode = %+v, %v; want %+v", got, err, want)
	}
	delete(vals, "payload")
	if _, err := Decode(vals); err == nil {
		t.Fatal("entry without payload accepted")
	}
}

func TestOnline(t *testing.T) {
	c := startRedis(t)
	ctx := context.Background()
	on, off := pkA, strings.Repeat("b", 64)
	c.HSet(ctx, RouteKey(on), "gw-1", "1")
	got, err := Online(ctx, c, []string{on, off})
	if err != nil || !got[on] || got[off] || len(got) != 2 {
		t.Fatalf("Online = %v, %v; want %s online only", got, err, on)
	}
	if got, err := Online(ctx, c, nil); err != nil || len(got) != 0 {
		t.Fatalf("Online(nil) = %v, %v", got, err)
	}
}

// The frame rules follow the SB client frame format: same input, same bytes.
func TestClientFrame(t *testing.T) {
	cases := []struct{ name, category, ek, data, want string }{
		{"pre- stripped, chat-call unwrapped", "pre-chat-call", "", `"{\"cmd\":\"CallInvite\"}"`, `{"cmd":"CallInvite"}`},
		{"chat-call object passes through", "chat-call", "", `{"cmd":"CallEnd"}`, `{"cmd":"CallEnd"}`},
		{"chat-call with key stays wrapped", "chat-call", "k", `{"x":1}`, `{"category":"chat-call","encrypt_key":"k","data":{"x":1}}`},
		{"other categories unchanged", "officialAccount", "", `{"u":1}`, `{"category":"officialAccount","data":{"u":1}}`},
		{"pre- stripped", "pre-channel-chat", "pek", `{"c":1}`, `{"category":"channel-chat","encrypt_key":"pek","data":{"c":1}}`},
	}
	for _, c := range cases {
		got, err := ClientFrame(c.category, c.ek, json.RawMessage(c.data))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: frame = %s, %v; want %s", c.name, got, err, c.want)
		}
	}
}

// The encrypted frame carries a fresh ek and base64 ciphertext, which the client opens with its own private key (verified here from the symmetric server-side view).
func TestEncryptFrame(t *testing.T) {
	data := `{"channel":"c1","text":"hi"}`
	b, err := EncryptFrame("pre-group-chat", json.RawMessage(data), testPubkey, testNsec)
	if err != nil {
		t.Fatal(err)
	}
	var got sbFrame
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("frame %s: %v", b, err)
	}
	var ct string
	if err := json.Unmarshal(got.Data, &ct); err != nil {
		t.Fatalf("data is not the ciphertext string: %s", got.Data)
	}
	if got.Category != "group-chat" || got.EncryptKey == "" {
		t.Fatalf("frame %s: want category group-chat with an encrypt_key", b)
	}
	plain, err := encrypt.HybridDecryptAES(got.EncryptKey, ct, testPubkey, testNsec)
	if err != nil || string(plain) != data {
		t.Fatalf("decrypt = %q, %v; want %s", plain, err, data)
	}
}

// startRedis starts a throwaway redis-server; the test is skipped when none is installed locally (other tests in the package are unaffected).
func startRedis(t *testing.T) *redis.Client {
	t.Helper()
	path, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("redis-server not found")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cmd := exec.Command(path, "--port", fmt.Sprint(port), "--save", "", "--appendonly", "no")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	c := redis.NewClient(&redis.Options{Addr: fmt.Sprintf("127.0.0.1:%d", port)})
	t.Cleanup(func() { _ = c.Close() })
	for deadline := time.Now().Add(5 * time.Second); c.Ping(context.Background()).Err() != nil; {
		if time.Now().After(deadline) {
			t.Fatal("redis-server did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return c
}

// Send: writes only online users (case and duplicates are normalized) and returns the offline ones; with a service key the
// single frame of every recipient is the encrypted one and can be decrypted; device / priority are passed along as is.
func TestSend(t *testing.T) {
	c := startRedis(t)
	ctx := context.Background()
	if err := shardlease.EnsureStreams(ctx, c, Prefix, Group, Shards); err != nil {
		t.Fatal(err)
	}
	off := strings.Repeat("b", 64)
	c.HSet(ctx, RouteKey(testPubkey), "gw-1", "1")
	offline, err := Send(ctx, c, Forward{
		Category: "pre-group-chat", Data: json.RawMessage(`{"g":1}`),
		Pubkeys:  []string{strings.ToUpper(testPubkey), testPubkey, off},
		DeviceID: "dev", Priority: PriorityCritical, MsgID: "m1",
		ServiceNsec: testNsec,
	})
	if err != nil || len(offline) != 1 || offline[0] != off {
		t.Fatalf("Send = %v, %v; want offline [%s]", offline, err, off)
	}
	entries, err := c.XRange(ctx, testStream(), "-", "+").Result()
	if err != nil || len(entries) != 1 {
		t.Fatalf("XRANGE = %d entries, %v; want 1 (deduplicated)", len(entries), err)
	}
	if _, ok := entries[0].Values["alt_payload"]; ok {
		t.Fatalf("entry carries a per-version alternative frame: %v", entries[0].Values)
	}
	m, err := Decode(entries[0].Values)
	if err != nil {
		t.Fatal(err)
	}
	if m.DeviceID != "dev" || m.Priority != PriorityCritical || m.MsgID != "m1" || m.Category != "pre-group-chat" {
		t.Fatalf("entry = %+v", m)
	}
	var enc sbFrame
	var ct string
	if json.Unmarshal(m.Payload, &enc) != nil || json.Unmarshal(enc.Data, &ct) != nil || enc.Category != "group-chat" || enc.EncryptKey == "" {
		t.Fatalf("payload %s: want the encrypted group-chat frame", m.Payload)
	}
	if plain, err := encrypt.HybridDecryptAES(enc.EncryptKey, ct, testPubkey, testNsec); err != nil || string(plain) != `{"g":1}` {
		t.Fatalf("payload decrypts to %q, %v", plain, err)
	}

	// Without a service key the plaintext frame is sent.
	c.Del(ctx, testStream())
	if err := shardlease.EnsureStreams(ctx, c, Prefix, Group, Shards); err != nil {
		t.Fatal(err)
	}
	if _, err := Send(ctx, c, Forward{Category: "group-chat", Data: json.RawMessage(`{"g":2}`), Pubkeys: []string{testPubkey}}); err != nil {
		t.Fatal(err)
	}
	entries, err = c.XRange(ctx, testStream(), "-", "+").Result()
	if err != nil || len(entries) != 1 {
		t.Fatalf("XRANGE = %d entries, %v; want 1", len(entries), err)
	}
	if m, err := Decode(entries[0].Values); err != nil || string(m.Payload) != `{"category":"group-chat","data":{"g":2}}` {
		t.Fatalf("plaintext entry = %+v, %v", m, err)
	}

	// Data over MaxPayloadBytes is rejected before anything is read or written, with or without encryption.
	big := json.RawMessage(`"` + strings.Repeat("x", MaxPayloadBytes) + `"`)
	for _, nsec := range []string{"", testNsec} {
		if _, err := Send(ctx, c, Forward{Category: "group-chat", Data: big, Pubkeys: []string{testPubkey}, ServiceNsec: nsec}); err == nil {
			t.Fatalf("oversized data accepted (nsec set: %v)", nsec != "")
		}
	}
}

// Encryption never falls back to plaintext: an invalid service key fails the whole Send before anything is written,
// and a recipient whose frame cannot be encrypted gets nothing while Send reports the failure.
func TestSendEncryptionFailureSendsNothing(t *testing.T) {
	c := startRedis(t)
	ctx := context.Background()
	if err := shardlease.EnsureStreams(ctx, c, Prefix, Group, Shards); err != nil {
		t.Fatal(err)
	}
	// 64 hex characters but not an x coordinate on the curve (≥ the field prime): passes Validate, cannot be encrypted to.
	bad := strings.Repeat("f", 64)
	for _, pk := range []string{testPubkey, bad} {
		c.HSet(ctx, RouteKey(pk), "gw-1", "1")
	}
	total := func() int {
		n := 0
		for k := 0; k < Shards; k++ {
			n += int(c.XLen(ctx, shardlease.StreamName(Prefix, k)).Val())
		}
		return n
	}
	data := json.RawMessage(`{"secret":"do-not-leak"}`)

	for name, nsec := range map[string]string{"not hex": "not-a-key", "zero": strings.Repeat("0", 64), "above order": strings.Repeat("f", 64)} {
		offline, err := Send(ctx, c, Forward{Category: "group-chat", Data: data, Pubkeys: []string{testPubkey}, ServiceNsec: nsec})
		if err == nil || offline != nil || total() != 0 {
			t.Fatalf("invalid nsec (%s): offline %v, err %v, entries %d; want an error and nothing written", name, offline, err, total())
		}
		if strings.Contains(err.Error(), nsec) {
			t.Fatalf("invalid nsec (%s): error carries the key: %v", name, err)
		}
	}

	offline, err := Send(ctx, c, Forward{Category: "group-chat", Data: data, Pubkeys: []string{bad}, ServiceNsec: testNsec})
	if err == nil || len(offline) != 0 || total() != 0 {
		t.Fatalf("unencryptable recipient: offline %v, err %v, entries %d; want an error, not offline, nothing written", offline, err, total())
	}
	if strings.Contains(err.Error(), "do-not-leak") || strings.Contains(err.Error(), bad[:16]) {
		t.Fatalf("error carries payload or key material: %v", err)
	}

	// The other recipients are still sent their encrypted frame; only the failing one is skipped.
	if _, err := Send(ctx, c, Forward{Category: "group-chat", Data: data, Pubkeys: []string{bad, testPubkey}, ServiceNsec: testNsec}); err == nil {
		t.Fatal("partial encryption failure not reported")
	}
	entries, err := c.XRange(ctx, testStream(), "-", "+").Result()
	if err != nil || len(entries) != 1 || total() != 1 {
		t.Fatalf("entries = %d (total %d), %v; want exactly the one for the good recipient", len(entries), total(), err)
	}
	if m, err := Decode(entries[0].Values); err != nil || m.TargetPubkey != testPubkey || strings.Contains(string(m.Payload), "do-not-leak") {
		t.Fatalf("entry = %+v, %v; want the encrypted frame for the good recipient", m, err)
	}
}

// The encrypted frame (about 1.35x) of the largest allowed data must fit in MaxFrameBytes.
func TestValidateFrameSize(t *testing.T) {
	data := json.RawMessage(`"` + strings.Repeat("x", MaxPayloadBytes-2) + `"`)
	frame, err := EncryptFrame("group-chat", data, testPubkey, testNsec)
	if err != nil {
		t.Fatal(err)
	}
	if m := (Message{TargetPubkey: pkA, Payload: frame}); m.Validate() != nil {
		t.Fatalf("encrypted frame of %d bytes of data (%d bytes) rejected: %v", len(data), len(frame), m.Validate())
	}
	m := Message{TargetPubkey: pkA, Payload: json.RawMessage(`"` + strings.Repeat("x", MaxFrameBytes) + `"`)}
	if m.Validate() == nil {
		t.Fatal("payload over MaxFrameBytes accepted")
	}
}

// Device matching is a rule shared by holders (the gateway and the SB receiving on behalf of directly connected clients must agree).
func TestForDevice(t *testing.T) {
	const sbID = "dev-a_2026-10-15T09:00:00.1+09:00"
	for _, c := range []struct {
		m    Message
		dev  string
		want bool
	}{
		{Message{}, "dev-a", true}, {Message{}, "", true},
		{Message{DeviceID: sbID}, "dev-a", true}, {Message{DeviceID: sbID}, "dev-b", false}, {Message{DeviceID: sbID}, "", false},
		{Message{DeviceID: "dev-a"}, "dev-a", true},
		{Message{ExcludeDeviceID: sbID}, "dev-a", false}, {Message{ExcludeDeviceID: sbID}, "dev-b", true}, {Message{ExcludeDeviceID: sbID}, "", true},
	} {
		if got := c.m.ForDevice(c.dev); got != c.want {
			t.Errorf("ForDevice(%+v, %q) = %v, want %v", c.m, c.dev, got, c.want)
		}
	}
}

func TestForwardCodec(t *testing.T) {
	want := Message{TargetPubkey: pkA, Payload: []byte(`{"a":1}`), Priority: PriorityCritical}
	b, err := EncodeForward("1700000000000-0", want.values())
	if err != nil {
		t.Fatal(err)
	}
	got, id, err := DecodeForward(b)
	if err != nil || id != "1700000000000-0" || !reflect.DeepEqual(got, want) {
		t.Fatalf("DecodeForward = %+v, %q, %v", got, id, err)
	}
	if _, _, err := DecodeForward([]byte(`{`)); err == nil {
		t.Fatal("bad forward accepted")
	}
}

// Registry: written as soon as marked (HSET + expiry when there is a connection, HDEL when there is none), fully rewritten periodically (self-heals after FLUSHDB), and its own entries are removed on stop.
func TestRegistry(t *testing.T) {
	c := startRedis(t)
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	held := map[string]bool{pkA: true}
	has := func(pk string) bool { mu.Lock(); defer mu.Unlock(); return held[pk] }
	r := NewRegistry(c, "gw-1", 100*time.Millisecond, has, nil)
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	field := func() bool { return c.HExists(context.Background(), RouteKey(pkA), "gw-1").Val() }
	waitUntil := func(cond func() bool, what string) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); !cond(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timeout: %s", what)
			}
		}
	}

	r.Touch(strings.ToUpper(pkA))
	waitUntil(field, "registered on Touch")
	if ttl := c.PTTL(context.Background(), RouteKey(pkA)).Val(); ttl <= 0 {
		t.Fatalf("route key without expiry: %s", ttl)
	}
	c.FlushDB(context.Background())
	waitUntil(field, "re-registered by the periodic refresh")
	mu.Lock()
	held[pkA] = false
	mu.Unlock()
	r.Touch(pkA)
	waitUntil(func() bool { return !field() }, "removed on Touch")

	mu.Lock()
	held[pkA] = true
	mu.Unlock()
	r.Touch(pkA)
	waitUntil(field, "registered again")
	cancel()
	<-done
	if field() {
		t.Fatal("entry left behind after Run returned")
	}
}
