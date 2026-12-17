// Package pushstream defines the wire contract of the business push downlink pipeline: business services write pushes, keyed by the recipient pubkey,
// into one of a fixed set of Shards shard streams; the ws-gateway instances claim shards through a consumer group + leases (shardlease),
// and the shard owner delivers an entry to a local connection or forwards it to the instance holding the user's connection (gateway registry).
//
// The gateway only looks at the target (pubkey / device) and knows nothing about the business: frames are built by the producer and delivered by the gateway as is.
// Every connection of the target receives the same frame; for the SB frame rules see ClientFrame / EncryptFrame.
//
// Streams are Redis data keys: the consumer creates them idempotently at startup with shardlease.EnsureStreams(ctx, c, Prefix, Group, Shards),
// and publishers only call Publish and never create streams (NOMKSTREAM).
package pushstream

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/MosaviOrg/Mosavi-Go-Common/encrypt"
	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
	"github.com/MosaviOrg/Mosavi-Go-Common/shardlease"
	"github.com/redis/go-redis/v9"
)

const (
	// Prefix is the key namespace: streams gwpush:shard:{0..Shards-1}, registry gwpush:route:{pubkey};
	// the gateway's lease keys (gwpush:alive / gwpush:owner:{k}) and the forward channels live under it as well.
	Prefix = "gwpush"
	// Group is the consumer group shared by the gateway instances.
	Group = "gw"
	// Shards is the fixed shard count N; routing = shardlease.ShardOf(pubkey, Shards). It must never change after go-live (changing it breaks per-user ordering).
	Shards = 64
	// MaxLen is the approximate cap of each stream (XADD MAXLEN ~), i.e. the replay window; trimming does not spare unconsumed entries,
	// and the memory upper bound on the shared Redis is about Shards × MaxLen × average entry size.
	MaxLen = 1000
	// MaxPayloadBytes limits the business data of one push (Forward.Data): 256KiB minus a 4KiB margin for the envelope.
	MaxPayloadBytes = 252 << 10
	// MaxFrameBytes limits Message.Payload: it has to hold the encrypted frame of MaxPayloadBytes of data (about 1.35x with base64).
	MaxFrameBytes = 2 * MaxPayloadBytes
)

// Priority values; empty = inferred by the gateway from the frame content (call signaling is critical).
const (
	PriorityCritical  = "critical"  // must-deliver: if it cannot be written to the connection queue the connection is considered dead
	PriorityDroppable = "droppable" // may be dropped when the connection cannot keep up with writes
)

// Message is one targeted push. The stream field names target_pubkey / device_id / exclude_device_id / payload /
// priority / msg_id / category are the wire contract; the entry ID is the publish time.
type Message struct {
	// TargetPubkey is the recipient pubkey (64-char lowercase hex); it is also the shard routing key.
	TargetPubkey string
	// When DeviceID is non-empty only that device is targeted; the SB device ID ({uuid}_{timestamp}) can be passed directly, and the gateway matches on the uuid part.
	DeviceID string
	// When ExcludeDeviceID is non-empty that device is skipped; the matching rule is the same as for DeviceID.
	ExcludeDeviceID string
	// Payload is the frame delivered as is to every matching connection of the target (JSON, required, ≤ MaxFrameBytes).
	Payload json.RawMessage
	// Priority: see PriorityCritical / PriorityDroppable; empty = inferred by the gateway.
	Priority string
	// MsgID / Category are used only in gateway logs (dead letters, bad entries) and take no part in routing.
	MsgID    string
	Category string
}

// Validate validates one push.
func (m Message) Validate() error {
	// The gateway matches connections and the registry by the raw value, so uppercase would silently fail to deliver.
	if len(m.TargetPubkey) != 64 || strings.ToLower(m.TargetPubkey) != m.TargetPubkey {
		return fmt.Errorf("pushstream: invalid target pubkey %q", logmask.Pubkey(m.TargetPubkey))
	}
	if _, err := hex.DecodeString(m.TargetPubkey); err != nil {
		return fmt.Errorf("pushstream: invalid target pubkey: %w", err)
	}
	if len(m.Payload) == 0 {
		return errors.New("pushstream: payload is required")
	}
	if len(m.Payload) > MaxFrameBytes {
		return fmt.Errorf("pushstream: payload is %d bytes, max %d", len(m.Payload), MaxFrameBytes)
	}
	if !json.Valid(m.Payload) {
		return errors.New("pushstream: payload is not valid JSON")
	}
	switch m.Priority {
	case "", PriorityCritical, PriorityDroppable:
	default:
		return fmt.Errorf("pushstream: invalid priority %q", m.Priority)
	}
	return nil
}

// Publish writes the pushes into their respective shard streams (one pipeline, one round trip). Entries that fail validation or fail to write do not affect the others
// and are aggregated into a single returned error; entries already written are not rolled back, and retrying is up to the caller (retries may produce duplicates, which the consumer side accepts).
func Publish(ctx context.Context, c redis.Cmdable, msgs ...Message) error {
	var failed []error
	pipe := c.Pipeline()
	type sent struct {
		stream string
		cmd    *redis.StringCmd
	}
	var cmds []sent
	for _, m := range msgs {
		if err := m.Validate(); err != nil {
			failed = append(failed, err)
			continue
		}
		stream := shardlease.StreamName(Prefix, shardlease.ShardOf(m.TargetPubkey, Shards))
		cmds = append(cmds, sent{stream, pipe.XAdd(ctx, &redis.XAddArgs{
			Stream:     stream,
			NoMkStream: true,
			MaxLen:     MaxLen,
			Approx:     true,
			Values:     m.values(),
		})})
	}
	if len(cmds) > 0 {
		_, _ = pipe.Exec(ctx) // results are checked per command: the empty NOMKSTREAM reply only shows on that one command
	}
	for _, s := range cmds {
		err := s.cmd.Err()
		if errors.Is(err, redis.Nil) {
			err = fmt.Errorf("pushstream: stream %s not provisioned (consumer runs EnsureStreams at startup)", s.stream)
		}
		if err != nil {
			failed = append(failed, err)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("pushstream: %d/%d messages not published, first error: %w", len(failed), len(msgs), failed[0])
	}
	return nil
}

// Forward is one push sent to multiple users.
type Forward struct {
	// Category / EncryptKey / Data are the service's push (Category may carry the pre- prefix; Data ≤ MaxPayloadBytes);
	// the client frame is built following the SB rules (ClientFrame).
	Category   string
	EncryptKey string
	Data       json.RawMessage
	// Pubkeys are the recipients; case-insensitive, and duplicates are sent only once.
	Pubkeys []string
	// DeviceID / ExcludeDeviceID / Priority / MsgID go into every Message as is.
	DeviceID        string
	ExcludeDeviceID string
	Priority        string
	MsgID           string
	// When ServiceNsec is non-empty, every recipient receives the encrypted frame (EncryptFrame) instead of the plaintext one:
	// SB's application-layer encryption for group-chat / channel-chat. There is no plaintext fallback: a recipient for whom
	// encryption fails is not sent anything and Send returns an error.
	ServiceNsec string
}

// Send writes f to those of the users that are online (gateway registry) and returns the offline pubkeys (lowercase),
// meant for offline fallbacks such as VoIP / APNs. If Data exceeds MaxPayloadBytes, ServiceNsec is set but not a valid
// private key (encrypt.ValidatePrivateKey), or the Online query fails, nothing is written and an error is returned.
// Online recipients whose frame cannot be encrypted are skipped (nothing is written for them; they are not reported as offline)
// and counted in the returned error; entries that fail to write are aggregated in the error as well (see Publish).
func Send(ctx context.Context, c redis.Cmdable, f Forward) (offline []string, err error) {
	if len(f.Data) > MaxPayloadBytes {
		return nil, fmt.Errorf("pushstream: data is %d bytes, max %d", len(f.Data), MaxPayloadBytes)
	}
	if f.ServiceNsec != "" {
		if err := encrypt.ValidatePrivateKey(f.ServiceNsec); err != nil {
			return nil, fmt.Errorf("pushstream: ServiceNsec: %w", err)
		}
	}
	pks := make([]string, 0, len(f.Pubkeys))
	seen := make(map[string]bool, len(f.Pubkeys))
	for _, pk := range f.Pubkeys {
		if pk = strings.ToLower(strings.TrimSpace(pk)); pk != "" && !seen[pk] {
			seen[pk] = true
			pks = append(pks, pk)
		}
	}
	online, err := Online(ctx, c, pks)
	if err != nil {
		return nil, err
	}
	var plain json.RawMessage // the shared plaintext frame; built only when the push is not encrypted
	if f.ServiceNsec == "" {
		if plain, err = ClientFrame(f.Category, f.EncryptKey, f.Data); err != nil {
			return nil, fmt.Errorf("pushstream: build frame: %w", err)
		}
	}
	msgs := make([]Message, 0, len(pks))
	var encFailed int
	var encErr error
	for _, pk := range pks {
		if !online[pk] {
			offline = append(offline, pk)
			continue
		}
		m := Message{TargetPubkey: pk, Payload: plain, DeviceID: f.DeviceID, ExcludeDeviceID: f.ExcludeDeviceID,
			Priority: f.Priority, MsgID: f.MsgID, Category: f.Category}
		if f.ServiceNsec != "" {
			enc, err := EncryptFrame(f.Category, f.Data, pk, f.ServiceNsec)
			if err != nil {
				// Never fall back to plaintext: this recipient gets nothing. The error carries no key material or payload;
				// it is reported once, aggregated, in the returned error (no per-recipient log line).
				if encFailed++; encErr == nil {
					encErr = err
				}
				continue
			}
			m.Payload = enc
		}
		msgs = append(msgs, m)
	}
	if encFailed > 0 {
		encErr = fmt.Errorf("pushstream: encryption failed for %d/%d online recipient(s), not sent: %w", encFailed, encFailed+len(msgs), encErr)
	}
	if len(msgs) == 0 {
		return offline, encErr
	}
	return offline, errors.Join(encErr, Publish(ctx, c, msgs...))
}

// Decode restores a push from the stream entry fields and validates it. Unknown fields are ignored, so fields can be added to the contract in a backward-compatible way.
func Decode(values map[string]any) (Message, error) {
	str := func(k string) string { s, _ := values[k].(string); return s }
	raw := func(k string) json.RawMessage {
		if s := str(k); s != "" {
			return json.RawMessage(s)
		}
		return nil
	}
	m := Message{
		TargetPubkey:    str("target_pubkey"),
		DeviceID:        str("device_id"),
		ExcludeDeviceID: str("exclude_device_id"),
		Payload:         raw("payload"),
		Priority:        str("priority"),
		MsgID:           str("msg_id"),
		Category:        str("category"),
	}
	return m, m.Validate()
}

// values writes only the non-empty fields.
func (m Message) values() map[string]any {
	v := map[string]any{"target_pubkey": m.TargetPubkey}
	for k, s := range map[string]string{
		"device_id": m.DeviceID, "exclude_device_id": m.ExcludeDeviceID,
		"payload": string(m.Payload), "priority": m.Priority, "msg_id": m.MsgID, "category": m.Category,
	} {
		if s != "" {
			v[k] = s
		}
	}
	return v
}

// RouteKey is the gateway registry key: a HASH whose fields are the IDs of the gateway instances holding a connection of the pubkey. It is maintained by the gateway (written whenever connections come and go,
// renewed periodically) and is read-only for producers (Online).
func RouteKey(pubkey string) string { return Prefix + ":route:" + strings.ToLower(pubkey) }

// Online reports whether each pubkey is connected to some gateway instance right now (reads the gateway registry; pipelined EXISTS, one round trip).
// Producers use it to skip offline users: entries for offline users would only be discarded by the owner while still taking up the MAXLEN window.
// There is a millisecond-level race between the registry and the connections (just connected / just disconnected), so the result is only for filtering and for deciding "is an offline fallback push needed"; it does not mean delivery.
func Online(ctx context.Context, c redis.Cmdable, pubkeys []string) (map[string]bool, error) {
	out := make(map[string]bool, len(pubkeys))
	if len(pubkeys) == 0 {
		return out, nil
	}
	pipe := c.Pipeline()
	cmds := make([]*redis.IntCmd, len(pubkeys))
	for i, pk := range pubkeys {
		cmds[i] = pipe.Exists(ctx, RouteKey(pk))
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, fmt.Errorf("pushstream: online lookup: %w", err)
	}
	for i, pk := range pubkeys {
		out[pk] = cmds[i].Val() > 0
	}
	return out, nil
}

// sbFrame has the same fields and field order as the push frame clients have always received from Switchboard (switchboard.ForwardMsg).
type sbFrame struct {
	Category   string          `json:"category"`
	EncryptKey string          `json:"encrypt_key,omitempty"`
	Data       json.RawMessage `json:"data"`
}

// ClientFrame turns the Switchboard-era (category, encrypt_key, data) into the frame the client receives, following the SB frame
// rules: strip "pre-"; a chat-call without encrypt_key delivers the unwrapped data, everything else is {category, encrypt_key?, data}.
func ClientFrame(category, encryptKey string, data json.RawMessage) (json.RawMessage, error) {
	category = clientCategory(category)
	if strings.EqualFold(strings.TrimSpace(category), "chat-call") && encryptKey == "" {
		return unwrapCallPayload(data), nil
	}
	return json.Marshal(sbFrame{Category: category, EncryptKey: encryptKey, Data: data})
}

// EncryptFrame is the encrypted frame of SB's application-layer encryption: data is encrypted with the service private key
// (MosaviServiceNsec) for the recipient pubkey using encrypt.HybridEncryptAES, and the frame is {category, encrypt_key: ek, data: "<ct>"}.
// Send puts it into Payload for every recipient when Forward.ServiceNsec is set; when encryption fails nothing is sent to that recipient (no plaintext fallback).
func EncryptFrame(category string, data json.RawMessage, targetPubkey, serviceNsec string) (json.RawMessage, error) {
	wire, err := encrypt.HybridEncryptAES(data, targetPubkey, serviceNsec)
	if err != nil {
		return nil, err
	}
	ct, err := json.Marshal(wire.Body.CT) // SB embeds the base64 ciphertext as a JSON string
	if err != nil {
		return nil, err
	}
	return json.Marshal(sbFrame{Category: clientCategory(category), EncryptKey: wire.Header.EK, Data: ct})
}

func clientCategory(category string) string {
	return strings.TrimPrefix(category, "pre-")
}

// unwrapCallPayload comes from SB: the data of a chat-call may be a JSON string that itself contains JSON.
func unwrapCallPayload(data json.RawMessage) json.RawMessage {
	var decoded string
	if json.Unmarshal(data, &decoded) == nil {
		if trimmed := strings.TrimSpace(decoded); trimmed != "" && json.Valid([]byte(trimmed)) {
			return json.RawMessage(trimmed)
		}
	}
	return data
}
