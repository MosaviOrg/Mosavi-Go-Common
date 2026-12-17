package switchboard

import (
	"context"
	"encoding/json"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/appnotice"
	"github.com/MosaviOrg/Mosavi-Go-Common/encrypt"
	"github.com/MosaviOrg/Mosavi-Go-Common/pushstream"
	"github.com/MosaviOrg/Mosavi-Go-Common/shardlease"
	"github.com/nbd-wtf/go-nostr"
	"github.com/redis/go-redis/v9"
)

// SendForward: shard-stream entries are written only for pubkeys that are online in the gateway registry, frames are built following the SB rules,
// and when a service private key is configured every recipient gets the encrypted frame (there is no per-version alternative).
func TestSendForwardViaStream(t *testing.T) {
	addr := startRedis(t)
	ctx := context.Background()
	// The service key and the online recipient (a valid pubkey, so that the encrypted frame can be built) are generated for this run,
	// so that no key material is committed.
	nsec := nostr.GeneratePrivateKey()
	online, err := nostr.GetPublicKey(nostr.GeneratePrivateKey())
	if err != nil {
		t.Fatal(err)
	}
	offline := strings.Repeat("b", 64)

	c, err := New(Config{
		Category: "pre-channel-chat", InstanceID: "i1",
		Redis:             RedisConfig{Addr: addr},
		StreamServiceNsec: nsec,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.rdb.Close() })
	rdb := c.rdb
	if err := shardlease.EnsureStreams(ctx, rdb, pushstream.Prefix, pushstream.Group, pushstream.Shards); err != nil {
		t.Fatal(err)
	}
	rdb.HSet(ctx, pushstream.RouteKey(online), "gw-1", "1")

	if err := c.SendForward(ctx, []string{online, offline}, []byte(`{"n":1}`), "ek"); err != nil {
		t.Fatal(err)
	}
	got := streamMessages(t, rdb)
	if len(got) != 1 || got[0].TargetPubkey != online || got[0].Category != "pre-channel-chat" {
		t.Fatalf("published %+v, want one message for the online pubkey", got)
	}
	var enc struct {
		Category   string `json:"category"`
		EncryptKey string `json:"encrypt_key"`
		Data       string `json:"data"`
	}
	if err := json.Unmarshal(got[0].Payload, &enc); err != nil || enc.Category != "channel-chat" || enc.EncryptKey == "ek" {
		t.Fatalf("payload %s: %v; want the encrypted channel-chat frame", got[0].Payload, err)
	}
	if plain, err := encrypt.HybridDecryptAES(enc.EncryptKey, enc.Data, online, nsec); err != nil || string(plain) != `{"n":1}` {
		t.Fatalf("payload decrypts to %q, %v", plain, err)
	}
}

// Without a service private key the plaintext SB frame is sent.
func TestSendForwardViaStreamPlain(t *testing.T) {
	addr := startRedis(t)
	ctx := context.Background()
	c, err := New(Config{Category: "channel-chat", InstanceID: "i1", Redis: RedisConfig{Addr: addr}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.rdb.Close() })
	rdb := c.rdb
	if err := shardlease.EnsureStreams(ctx, rdb, pushstream.Prefix, pushstream.Group, pushstream.Shards); err != nil {
		t.Fatal(err)
	}
	online := strings.Repeat("a", 64)
	rdb.HSet(ctx, pushstream.RouteKey(online), "gw-1", "1")
	if err := c.SendForward(ctx, []string{online}, []byte(`{"n":2}`), "ek"); err != nil {
		t.Fatal(err)
	}
	got := streamMessages(t, rdb)
	if len(got) != 1 || string(got[0].Payload) != `{"category":"channel-chat","encrypt_key":"ek","data":{"n":2}}` {
		t.Fatalf("published %+v, want one plaintext SB-format message", got)
	}
}

// Conversation notifications go through the shard streams: the notification category is used, the target device is carried along, and the encryption of this service's category is not applied.
func TestSendChatMessageViaStream(t *testing.T) {
	addr := startRedis(t)
	ctx := context.Background()
	c, err := New(Config{
		Category: "pre-channel-chat", InstanceID: "i1",
		Redis:             RedisConfig{Addr: addr},
		StreamServiceNsec: strings.Repeat("1", 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.rdb.Close() })
	rdb := c.rdb
	if err := shardlease.EnsureStreams(ctx, rdb, pushstream.Prefix, pushstream.Group, pushstream.Shards); err != nil {
		t.Fatal(err)
	}
	online, offline := strings.Repeat("a", 64), strings.Repeat("b", 64)
	rdb.HSet(ctx, pushstream.RouteKey(online), "gw-1", "1")

	m := appnotice.ChatMessage{ChatID: "g1", Content: "The conversation status has been updated", CreatedAt: 1791172800}
	if d, err := c.SendChatMessage(ctx, appnotice.Target{Pubkey: online, DeviceID: "d1"}, m); err != nil || !d.Online {
		t.Fatalf("online target: %+v, %v", d, err)
	}
	if d, err := c.SendChatMessage(ctx, appnotice.Target{Pubkey: offline}, m); err != nil || d.Online {
		t.Fatalf("offline target: %+v, %v", d, err)
	}
	got := streamMessages(t, rdb)
	want := `{"category":"chat-message-notification","data":{"chatId":"g1","content":"The conversation status has been updated","createdAt":1791172800}}`
	if len(got) != 1 || got[0].TargetPubkey != online || got[0].DeviceID != "d1" || got[0].Category != appnotice.ChatMessageCategory ||
		string(got[0].Payload) != want {
		t.Fatalf("published %+v, want one plain chat-message-notification frame for device d1", got)
	}
}

// streamMessages reads the pushes from all shard streams.
func streamMessages(t *testing.T, rdb *redis.Client) []pushstream.Message {
	t.Helper()
	var got []pushstream.Message
	for k := 0; k < pushstream.Shards; k++ {
		entries, err := rdb.XRange(context.Background(), shardlease.StreamName(pushstream.Prefix, k), "-", "+").Result()
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			m, err := pushstream.Decode(e.Values)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, m)
		}
	}
	return got
}

func startRedis(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("redis-server not found")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cmd := exec.Command(path, "--port", addr[strings.LastIndex(addr, ":")+1:], "--save", "", "--appendonly", "no")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	c := redis.NewClient(&redis.Options{Addr: addr})
	defer c.Close()
	for deadline := time.Now().Add(5 * time.Second); c.Ping(context.Background()).Err() != nil; {
		if time.Now().After(deadline) {
			t.Fatal("redis-server did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return addr
}
