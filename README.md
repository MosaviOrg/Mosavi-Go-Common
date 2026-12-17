# Mosavi-Go-Common

A unified Go common library that implements shared functionality for the Mosavi ecosystem.

## 🗂️ Feature overview

| module NO | module | function NO | function | params | description |
|---|---|---|---|---|---|
| [M-001](#m-001) | [`encrypt`](#m-001) | FUNC-001 | `AesEncrypt` | `data []byte, key []byte` | AES-CBC encryption (deprecated: key as IV, no MAC; see [Legacy AES-CBC helpers](#legacy-aes-cbc-helpers)) |
|  |  | FUNC-002 | `AesDecrypt` | `data []byte, key []byte` | AES-CBC decryption (deprecated: key as IV, no MAC) |
|  |  | FUNC-003 | `AESEncryptExt` | `key []byte, text string` | AES encryption (random IV) |
|  |  | FUNC-004 | `AESDecryptExt` | `key []byte, data string` | AES decryption (format with IV) |
|  |  | FUNC-005 | `Nip44Encrypt` | `content []byte, clientPubkeyHex string, serverPrivateKey string` | NIP-44 public-key encryption |
|  |  | FUNC-006 | `Nip44Decrypt` | `content string, clientPubkeyHex string, serverPrivateKey string` | NIP-44 public-key decryption |
|  |  | FUNC-007 | `HybridEncryptAES` | `content []byte, clientPubkeyHex string, serverPrivateKey string` | Hybrid encryption (NIP-44 + AES) |
|  |  | FUNC-008 | `HybridDecryptAES` | `encryptKey, content string, clientPubkeyHex string, serverPrivateKey string` | Hybrid decryption |
|  |  | FUNC-009 | `DeriveKey` | `secret, info, path string` | SHA-256 key derivation |
|  |  | FUNC-092 | `ValidatePrivateKey` | `sk string` | Check a hex secp256k1 private key (reject a bad service key at startup) |
| [M-002](#m-002) | [`response`](#m-002) | FUNC-010 | `EncryptResponse` | `payload interface{}, clientPubkeyHex string, serverPrivateKey string` | Pack an encrypted response |
|  |  | FUNC-011 | `DecryptRequest` | `ekHeader string, ctBody string, clientPubkeyHex string, serverPrivateKey string` | Decrypt an encrypted request |
|  |  | FUNC-075 | `SuccessWithNotice` | `ctx *gin.Context, data interface{}, notice *appnotice.Notice` | Success response with a Toast / Dialog notice |
|  |  | FUNC-076 | `ErrorWithNotice` | `ctx *gin.Context, err error, notice *appnotice.Notice` | Error response with a Toast / Dialog notice |
| [M-003](#m-003) | [`log`](#m-003) | FUNC-012 | `Init` | `opts ...Option` | Initialize the global logger |
|  |  | FUNC-013 | `Shutdown` | `ctx context.Context` | Shut down the logger |
|  |  | FUNC-014 | `WithTraceId` | `traceId string` | Derive a logger carrying TraceId |
|  |  | FUNC-015 | `WithTraceIds` | `traceId, rootTraceId string` | Derive a logger carrying TraceId + RootTraceId |
|  |  | FUNC-016 | `WithContext` | `ctx context.Context` | Derive a logger from ctx |
|  |  | FUNC-093 | `KV` / `ContextLogger.KV` | — | Leveled key/value adapter for the SDK packages (`logsink.Logger`, `switchboard.Logger`, `relay.Logger`) |
|  | `log/otel` | FUNC-017 | `otel.Bridge` | `opts ...BridgeOption` | OTel log bridge (honours the configured level) |
| [M-004](#m-004) | [`apicontext`](#m-004) | FUNC-018 | `New` | — | Construct an empty ApiContext |
|  |  | FUNC-019 | `NewApiContext` | `c *gin.Context` | Construct from gin.Context |
|  |  | FUNC-020 | `FromRequest` | `r *http.Request` | Construct from http.Request |
|  |  | FUNC-021 | `Detach` | — | Derive a non-cancellable ctx |
|  |  | FUNC-022 | `Trace` | — | Derive a child trace |
|  |  | FUNC-023 | `WriteTraceIdsToRequest` | `r *http.Request` | Inject headers into a downstream request |
| [M-005](#m-005) | [`switchboard`](#m-005) | FUNC-024 | `New` | `cfg Config` | Construct a Client |
|  |  | FUNC-025 | `Run` | `ctx context.Context, handler Handler` | Start the inbound dispatch loop |
|  |  | FUNC-026 | `Stop` | `ctx context.Context` | Graceful shutdown |
|  |  | FUNC-027 | `SendForward` | `ctx context.Context, pubkeys []string, payload json.RawMessage, encryptKey string` | Broadcast the same ciphertext |
|  |  | FUNC-028 | `Broadcast` | `ctx context.Context, pubkeys []string, payloadFn PayloadFn` | Broadcast with per-recipient encryption |
|  |  | FUNC-073 | `SendForwardWith` | `ctx context.Context, pubkeys []string, payload json.RawMessage, encryptKey string, opts ForwardOptions` | Push with a given category / device; returns offline pubkeys |
|  |  | FUNC-074 | `SendChatMessage` | `ctx context.Context, to appnotice.Target, m appnotice.ChatMessage` | Deliver a conversation notification (implements appnotice.Sender) |
| [M-006](#m-006) | [`relay`](#m-006) | FUNC-029 | `New` | `opts ...Option` | Construct a Client |
|  |  | FUNC-030 | `Close` | `ctx context.Context` | Graceful shutdown |
|  |  | FUNC-031 | `Publish` | `ctx context.Context, event nostr.Event` | Synchronous concurrent delivery |
|  |  | FUNC-032 | `PublishMany` | `ctx context.Context, events []nostr.Event` | Batch synchronous delivery |
|  |  | FUNC-033 | `PublishAsync` | `ctx context.Context, event nostr.Event` | Asynchronous delivery |
|  |  | FUNC-034 | `QueryEvents` | `ctx context.Context, filter nostr.Filter` | Concurrent query with deduplication |
| [M-007](#m-007) | [`validate`](#m-007) | FUNC-035 | `ValidateRequest` | `version, pubkey string` | Basic request validation (User-Agent version present, Pubkey present) |
|  |  | FUNC-036 | `ValidateEncryption` | `ek string` | Encrypted request validation (the EK is required from every client) |
| [M-008](#m-008) | [`xerror`](#m-008) | FUNC-038 | `New` | `code int, message string` | Construct a business error |
|  |  | FUNC-039 | `Wrap` | `code int, message string, err error` | Wrap the original error |
|  |  | FUNC-040 | `NewMissingPubkey` | — | Missing Pubkey (6404) |
|  |  | FUNC-041 | `NewMissingUserAgent` | — | Missing User-Agent (6409) |
|  |  | FUNC-042 | `NewMissingEncryptKey` | — | Missing EK (6409) |
|  |  | FUNC-043 | `NewDecryptRequestFailed` | `err error` | Decryption failed (6409) |
|  |  | FUNC-044 | `Error.Is` | `target error` | Match by Code |
| [M-009](#m-009) | [`slack`](#m-009) | FUNC-045 | `New` | `opts ...Option` | Construct a Client |
|  |  | FUNC-046 | `SendData` | `ctx context.Context, url string, data any` | Send structured data (JSON-serialized into the message body) |
|  |  | FUNC-047 | `SendMessage` | `ctx context.Context, url, message string` | Send a text message (chunked according to Format) |
| [M-010](#m-010) | [`notification`](#m-010) | FUNC-048 | `New` | `opts ...Option` | Construct a Client (worker pool + queue) |
|  |  | FUNC-049 | `Send` | `ctx context.Context, endpoint string, body []byte, headers http.Header` | Synchronous send (ctx-controlled + retries) |
|  |  | FUNC-050 | `SendAsync` | `ctx context.Context, endpoint string, body []byte, headers http.Header` | Asynchronous enqueue-and-deliver (ctx only propagates the trace) |
|  |  | FUNC-051 | `Close` | `ctx context.Context` | Graceful shutdown; waits for in-flight requests |
| [M-011](#m-011) | [`i18n`](#m-011) | FUNC-052 | `New` | `opts ...Option` | Construct a Client (snapshot cache) |
|  |  | FUNC-053 | `Start` | `ctx context.Context` | Initial refresh + start periodic refresh |
|  |  | FUNC-054 | `Refresh` | `ctx context.Context` | Refresh once manually |
|  |  | FUNC-055 | `Close` | `ctx context.Context` | Stop the refresh goroutine |
|  |  | FUNC-056 | `T` | `ctx context.Context, key string, args ...any` | Render text in the language taken from ctx |
|  |  | FUNC-057 | `TLang` | `lang, key string, args ...any` | Render in an explicitly specified language |
|  |  | FUNC-058 | `TOr` | `ctx context.Context, key, fallback string, args ...any` | Render; returns fallback on a miss |
|  |  | FUNC-059 | `LocalizeError` | `ctx context.Context, err error, fallback string` | Render a Keyed error (i18n wrapper for responses) |
| [M-012](#m-012) | [`transport`](#m-012) | FUNC-060 | `NewWriter` | `conn Conn, cfg Config` | Connection write side: single writer + tiered backpressure + egress encryption + enforced write timeout |
|  |  | FUNC-061 | `DecryptSessionKey` | `sealed, peerPubkey, selfPrivkey string` | Unseal the WS session key with NIP44 (32B) |
|  |  | FUNC-062 | `EncryptFrame` / `DecryptFrame` | `data []byte, key []byte` | WS frame AES-256-CBC (IV=key[:16]; deprecated, kept for the current link protocol; see [Legacy AES-CBC helpers](#legacy-aes-cbc-helpers)) |
| [M-013](#m-013) | [`shardlease`](#m-013) | FUNC-063 | `EnsureStreams` | `ctx, client, prefix, group string, n int` | Idempotently create N shard streams + consumer group at startup |
|  |  | FUNC-064 | `NewManager` / `Manager.Run` | `cfg Config` | Shard claim loop: liveness + lease renewal + fair yielding + claiming |
|  |  | FUNC-065 | `ConsumeShard` | `ctx, shard int, cfg ConsumeConfig` | Take over the predecessor's leftovers → consume in order → retry on failure / dead-letter |
|  |  | FUNC-066 | `NewProducer` / `Publish` | `client, prefix, shards, maxLen` | Publish routed by user key (MAXLEN enforced) |
| [M-014](#m-014) | [`pushstream`](#m-014) | FUNC-067 | `Publish` | `ctx, c redis.Cmdable, msgs ...Message` | Write business pushes into the gateway shard streams (one pipeline) |
|  |  | FUNC-068 | `Decode` | `values map[string]any` | Restore a stream entry into a push and validate it |
|  |  | FUNC-069 | `Online` | `ctx, c redis.Cmdable, pubkeys []string` | Read the gateway registry to skip offline users |
|  |  | FUNC-070 | `ClientFrame` / `EncryptFrame` | `category, encryptKey, data` / `category, data, pubkey, nsec` | Build the client frame / encrypted frame following the SB rules |
|  |  | FUNC-071 | `Send` | `ctx, c redis.Cmdable, f Forward` | Send one push to multiple users: filter offline users, build frames, write, return the offline users |
|  |  | FUNC-072 | `NewRegistry` / `ForDevice` / `EncodeForward` / `DecodeForward` | — | Shared by connection holders (the gateway / the SB that receives on behalf of directly connected clients): registry maintenance, device matching, forwarding wire format |
| [M-015](#m-015) | [`appnotice`](#m-015) | FUNC-077 | `Toast` / `Dialog` | `content string` / `title, content string` | Construct an API response notice |
|  |  | FUNC-078 | `ChatMessage.Validate` | — | Validate the chat-message-notification conversation notification (createdAt in seconds) |
| [M-016](#m-016) | [`appnotice/debugapi`](#m-016) | FUNC-079 | `Handler` | `sender appnotice.Sender, opts Options` | Debug endpoint: echo the notice, deliver a conversation notification |
| [M-017](#m-017) | [`svcstream`](#m-017) | FUNC-080 | `Publish` | `ctx context.Context, c redis.Cmdable, service string, payload []byte` | Switchboard writes client messages / presence events into a business service's stream |
|  |  | FUNC-081 | `Lookup` | `ctx context.Context, c redis.Cmdable` | The category → service registrations, and which of those services have a consumer online |
|  |  | FUNC-082 | `Consumer.Run` | `ctx context.Context` | A business service's consume loop: create the group, register and renew, read new messages, take over idle entries |
| [M-018](#m-018) | [`channelwatch`](#m-018) | FUNC-083 | `Encode` | `r Record` | Encode one NDJSON record of the channel subscription stream (size limit enforced) |
|  |  | FUNC-084 | `Decode` | `line []byte, subID string, first bool` | Decode one record and check the record order and target subscription |
|  |  | FUNC-085 | `Data.CheckChannels` / `Request.Validate` | — | Check that `channels` and `frame` describe the same set / check the request |
| [M-019](#m-019) | [`logmask`](#m-019) | FUNC-086 | `Pubkey` | `s string` | Shorten a public key for logs (first 4 + last 4 characters) |
|  |  | FUNC-087 | `Pubkeys` | `list []string` | `Pubkey` for every element |
|  |  | FUNC-094 | `Error` / `Text` | `err error` / `s string` | Error text with every URL cut to scheme + host and without socket / DNS server addresses |
|  |  | FUNC-095 | `URL` / `Body` | `raw string` / `b []byte` | Scheme + host of a URL / a response body reduced to a short error code or its size |
| [M-020](#m-020) | [`relayrpc`](#m-020) | FUNC-088 | `New` | `baseURL, secret string, publishTimeout, queryTimeout time.Duration` | Construct a Caller for the relay's internal HTTP API |
|  |  | FUNC-089 | `Publish` / `PublishBatch` | `ctx, id Identity, rawEvent` / `ctx, id Identity, rawEvents` | Publish one event / a batch of events |
|  |  | FUNC-090 | `Count` / `ReqAccept` / `QueryHistory` | `ctx context.Context, id Identity, filters []json.RawMessage` | COUNT / REQ admission / history query |
| [M-021](#m-021) | [`sendperm`](#m-021) | FUNC-091 | `Path` | `channelID, pubkey string` | Build the request path of the channel send-permission API |
| [M-022](#m-022) | [`logsink`](#m-022) | FUNC-096 | `Logger` / `Resolve` / `FromLogf` / `Default` | — | The leveled logger the packages accept; adapter for the older `Logf` fields |
|  |  | FUNC-097 | `Limiter.Allow` | `every time.Duration` | First line at once, then at most one per interval with the number held back |

## 📦 Module details

### M-001

```go
// FUNC-001 AES-CBC encryption (deprecated: IV = key[:16], no MAC)
func AesEncrypt(data []byte, key []byte) ([]byte, error)
// FUNC-002 AES-CBC decryption (deprecated: IV = key[:16], no MAC)
func AesDecrypt(data []byte, key []byte) ([]byte, error)
// FUNC-003 AES encryption (random IV)
func AESEncryptExt(key []byte, text string) (string, error)
// FUNC-004 AES decryption (format with IV)
func AESDecryptExt(key []byte, data string) (string, error)
// FUNC-005 NIP-44 public-key encryption
func Nip44Encrypt(content []byte, clientPubkeyHex string, serverPrivateKey string) (string, error)
// FUNC-006 NIP-44 public-key decryption
func Nip44Decrypt(content string, clientPubkeyHex string, serverPrivateKey string) ([]byte, error)
// FUNC-007 Hybrid encryption (NIP-44 + AES)
func HybridEncryptAES(content []byte, clientPubkeyHex string, serverPrivateKey string) (Wire, error)
// FUNC-008 Hybrid decryption
func HybridDecryptAES(encryptKey, content string, clientPubkeyHex string, serverPrivateKey string) ([]byte, error)
// FUNC-009 SHA-256 key derivation
func DeriveKey(secret, info, path string) ([]byte, error)
// FUNC-092 64 hex characters, 0 < k < n; the error (ErrInvalidPrivateKey) never contains the key
func ValidatePrivateKey(sk string) error
```

NIP-44 key failures (invalid public or private key) are returned as `ErrConversationKey`; the underlying library error, which
embeds the keys, is never returned or logged.

### M-002

```go
// FUNC-010 Pack an encrypted response
func EncryptResponse(payload interface{}, clientPubkeyHex string, serverPrivateKey string) (*EncryptSuccess, error)
// FUNC-011 Decrypt an encrypted request
func DecryptRequest(ekHeader string, ctBody string, clientPubkeyHex string, serverPrivateKey string) ([]byte, error)
// FUNC-075 Success response with a notice (the notice field is omitted when Result.Notice is nil)
func SuccessWithNotice(ctx *gin.Context, data interface{}, notice *appnotice.Notice)
// FUNC-076 Error response with a notice (code / msg follow the same rules as Error)
func ErrorWithNotice(ctx *gin.Context, err error, notice *appnotice.Notice)
```

### M-003

```go
// FUNC-012 Initialize the global logger
func Init(opts ...Option) error
// FUNC-013 Shut down the logger
func Shutdown(ctx context.Context) error
// FUNC-014 Derive a logger carrying TraceId
func WithTraceId(traceId string) *ContextLogger
// FUNC-015 Derive a logger carrying TraceId + RootTraceId
func WithTraceIds(traceId, rootTraceId string) *ContextLogger
// FUNC-016 Derive a logger from ctx
func WithContext(ctx context.Context) *ContextLogger
// FUNC-017 OTel log bridge (log/otel subpackage); lines below the configured level are not exported
func Bridge(opts ...BridgeOption) gclog.Option
// FUNC-093 Leveled key/value adapter: Debug / Info / Warn / Error(msg string, keysAndValues ...any).
// KV() looks the global logger up at each call (it may be created before Init); ContextLogger.KV() keeps the trace fields.
func KV() KVLogger
func (cl *ContextLogger) KV() KVLogger
```

- Before `Init`, lines go to stderr as JSON at Info level and above (so a start-up `Fatal` is not lost).
- `Fatal` / `Fatalf` run the shutdown hooks (e.g. the OTel flush) with a 3s timeout before the process exits.
- Pass `log.KV()` to the SDK packages so that their lines use this logger and its level, e.g.
  `svcstream.Consumer{..., Logger: log.KV()}`, `switchboard.Config{..., Logger: log.KV()}`, `relay.WithLogger(log.KV())`.

### M-004

```go
// FUNC-018 Construct an empty ApiContext
func New() *ApiContext
// FUNC-019 Construct from gin.Context
func NewApiContext(c *gin.Context) *ApiContext
// FUNC-020 Construct from http.Request
func FromRequest(r *http.Request) *ApiContext
// FUNC-021 Derive a non-cancellable ctx
func (c *ApiContext) Detach() *ApiContext
// FUNC-022 Derive a child trace
func (c *ApiContext) Trace() *ApiContext
// FUNC-023 Inject headers into a downstream request
func (c *ApiContext) WriteTraceIdsToRequest(r *http.Request)
```

### M-005

```go
// FUNC-024 Construct a Client
func New(cfg Config) (*Client, error)
// FUNC-025 Start the inbound dispatch loop
func (c *Client) Run(ctx context.Context, handler Handler) error
// FUNC-026 Graceful shutdown
func (c *Client) Stop(ctx context.Context) error
// FUNC-027 Broadcast the same ciphertext
func (c *Client) SendForward(ctx context.Context, pubkeys []string, payload json.RawMessage, encryptKey string) error
// FUNC-028 Broadcast with per-recipient encryption
func (c *Client) Broadcast(ctx context.Context, pubkeys []string, payloadFn PayloadFn) error
// FUNC-073 Same as SendForward, but lets you specify the category and the target device (client Device-Id or SB connection key, matched on the uuid part);
// returns the pubkeys that are not online (decided at user granularity only); SendForward is the zero-value ForwardOptions
func (c *Client) SendForwardWith(ctx context.Context, pubkeys []string, payload json.RawMessage, encryptKey string, opts ForwardOptions) (offline []string, err error)
// FUNC-074 Conversation notification (category chat-message-notification, plaintext); implements appnotice.Sender
func (c *Client) SendChatMessage(ctx context.Context, to appnotice.Target, m appnotice.ChatMessage) (appnotice.Delivery, error)
```

Uplink (presence / client messages) is read from the [`svcstream`](#m-017) stream `gwsvc:stream:{Category}`; `Run` registers `Category` in
`gwsvc:routes`. Downlink is written to the [`pushstream`](#m-014) shard streams, only for users that are online in the gateway registry.
`Config` needs `Category` and `Redis` (the same Redis DB that Switchboard and ws-gateway use for these keys); set `StreamServiceNsec`
to deliver the pushes of `Category` to every recipient as an encrypted frame (application-layer encryption). `New` rejects a
`StreamServiceNsec` that is not a valid private key, and a push that cannot be encrypted is not sent (there is no plaintext fallback). Handler errors: `nil` / `ErrDrop` / `PermanentError` acknowledge the
entry; anything else (including `ErrRetry` / `RetryableError`) or a panic leaves it to be retried after 30s.

### M-006

```go
// FUNC-029 Construct a Client
func New(opts ...Option) *Client
// FUNC-030 Graceful shutdown
func (c *Client) Close(ctx context.Context) error
// FUNC-031 Synchronous concurrent delivery
func (c *Client) Publish(ctx context.Context, event nostr.Event) []PublishResult
// FUNC-032 Batch synchronous delivery
func (c *Client) PublishMany(ctx context.Context, events []nostr.Event) []PublishResult
// FUNC-033 Asynchronous delivery
func (c *Client) PublishAsync(ctx context.Context, event nostr.Event) (enqueued bool)
// FUNC-034 Concurrent query with deduplication
func (c *Client) QueryEvents(ctx context.Context, filter nostr.Filter) ([]*nostr.Event, error)
```

### M-007

```go
// FUNC-035 Basic request validation: the User-Agent must carry a version (format check only; the value is never compared) and Pubkey must be present
func ValidateRequest(version, pubkey string) error
// FUNC-036 Encrypted request validation: the EK (x-content-ek) is required from every client
func ValidateEncryption(ek string) error
```

### M-008

```go
// FUNC-038 Construct a business error
func New(code int, message string) *Error
// FUNC-039 Wrap the original error
func Wrap(code int, message string, err error) *Error
// FUNC-040 Missing Pubkey (6404)
func NewMissingPubkey() *Error
// FUNC-041 Missing User-Agent (6409)
func NewMissingUserAgent() *Error
// FUNC-042 Missing EK (6409)
func NewMissingEncryptKey() *Error
// FUNC-043 Decryption failed (6409)
func NewDecryptRequestFailed(err error) *Error
// FUNC-044 Match by Code
func (e *Error) Is(target error) bool
```

### M-009

Slack webhook notification client: automatic chunking / retries / two Formats (`FormatBlocks`, the default, sends Block Kit with one `section` block (mrkdwn) per chunk; `FormatText` sends the chunks joined with newlines in the top-level `text` field). It is a low-level client with no built-in high-level text wrapping - the business text format is owned by the caller.

```go
// FUNC-045 Construct a Client
func New(opts ...Option) *Client
// FUNC-046 Send structured data (the caller's data is JSON-serialized into the message body)
func (c *Client) SendData(ctx context.Context, url string, data any) error
// FUNC-047 Send a text message (chunked according to Format when it exceeds chunkSize)
func (c *Client) SendMessage(ctx context.Context, url, message string) error

// Package-level convenience functions (lazy default Client, equivalent to calling them on New())
func SendData(ctx context.Context, url string, data any) error
func SendMessage(ctx context.Context, url, message string) error

// Option: WithHTTPClient / WithTimeout / WithChunkSize / WithRetry /
//         WithBackoff / WithUserAgent / WithMessageFormat / WithLogger
```

### M-010

HTTP client for a push server (the service that relays pushes to devices; any endpoint that accepts a JSON POST): synchronous `Send` + asynchronous `SendAsync` (worker pool + queue). The caller is responsible for JSON-serializing `body []byte`; the package only does transport. `SendAsync` internally uses `context.WithoutCancel(ctx)` so that only the trace is propagated; cancellation of ctx after the HTTP handler returns does not affect delivery.

```go
// FUNC-048 Construct a Client (worker pool + queue)
func New(opts ...Option) *Client
// FUNC-049 Synchronous send (ctx-controlled, retried according to Retry, 4xx/5xx return an error)
func (c *Client) Send(ctx context.Context, endpoint string, body []byte, headers http.Header) error
// FUNC-050 Asynchronous enqueue-and-deliver (ctx only propagates the trace; failures go to the OnFailure hook)
func (c *Client) SendAsync(ctx context.Context, endpoint string, body []byte, headers http.Header) (enqueued bool)
// FUNC-051 Graceful shutdown; waits for in-flight requests to finish or ctx to time out
func (c *Client) Close(ctx context.Context) error

// Option: WithHTTPClient / WithTimeout / WithRetry / WithBackoff /
//         WithConcurrency / WithQueueSize / WithNonBlocking /
//         WithOnFailure / WithLogger / WithUserAgent
```

### M-011

i18n module for consuming localized text: pulls the full set of texts from the read-only bundle endpoint of an i18n bundle server (not part of this library; any server that implements the contract below), caches them as an in-memory snapshot (`atomic.Pointer`), and renders them in the user's language. `T(ctx, ...)` takes the language from `ctx.UserAgent.Language`, while `TLang` takes it explicitly; language normalization (zh-Hans/zh-Hant → zh/zh-hk, etc.) + fallback chain (target → en → source → key). Placeholder handling covers `%s`, `%@` (normalized to `%s`) and a minimal local ICU plural implementation (picks one/other by count). It refreshes periodically; when the bundle server is flaky (fetch failure/304) the old snapshot is kept; with `WithCacheFile` the snapshot is persisted locally, and the last usable cache is used as a fallback when the server is unreachable.

Bundle endpoint contract (the path is fixed; `WithSource` sets only the base URL):

```text
GET {source}/moss/api/v1/i18n/bundle[?scope={scope}]     scope only when WithScope is set; a server may ignore it
Accept: application/json
If-None-Match: {ETag of the current snapshot}            sent once a snapshot exists

200 OK
ETag: "..."                                              optional; without it the body's version is used as the ETag
{
  "version":   "v42",                                    required, any non-empty string; a body without it is treated as an error
  "languages": [{"code": "en", "name": "English", "enabled": true}],
  "entries":   {"universal_please_try_again_later_toast": {"en": "Please try again later.", "ja": "..."}}
}

304 Not Modified                                         the current snapshot is kept
any other status / network error / invalid JSON          an error; the current snapshot is kept
```

`entries` maps key → language code → text. `languages` is informational (`EnabledLanguages`); rendering only uses `entries`.

```go
// FUNC-052 Construct a Client (no network calls; the initial refresh happens in Start)
func New(opts ...Option) *Client
// FUNC-053 Initial refresh + start the periodic refresh goroutine (hook into fx OnStart)
func (c *Client) Start(ctx context.Context) error
// FUNC-054 Refresh once manually (the old snapshot is kept on 304/failure)
func (c *Client) Refresh(ctx context.Context) error
// FUNC-055 Stop the refresh goroutine (hook into fx OnStop)
func (c *Client) Close(ctx context.Context) error
// FUNC-056 Render key in the language taken from ctx; on a miss it falls back along the fallback chain and finally returns the key itself
func (c *Client) T(ctx context.Context, key string, args ...any) string
// FUNC-057 Render in an explicitly specified language
func (c *Client) TLang(lang, key string, args ...any) string
// FUNC-058 Same as T, but returns fallback instead of key on a miss (lets the response layer fall back to the original static Msg)
func (c *Client) TOr(ctx context.Context, key, fallback string, args ...any) string
// FUNC-059 Render an error that implements Keyed (i18n wrapper for responses); returns fallback on a miss
func (c *Client) LocalizeError(ctx context.Context, err error, fallback string) string

// Option: WithSource / WithScope / WithRefreshInterval / WithHTTPClient /
//         WithTimeout / WithDefaultLang / WithFallbackChain /
//         WithLogger / WithOnRefreshError / WithCacheFile
```

i18n wrapper for responses (hooked in at each service's local `response.Error` choke point; call sites need no changes):

```go
// Once the service-side xerror.Error implements i18n.Keyed (by adding Key/Args):
r.Msg = i18nClient.LocalizeError(apiCtx, err, e.Msg) // hit → localized; otherwise falls back to the static Msg
r.Code = e.Code
```

Usage example:

```go
client := i18n.New(
    i18n.WithSource("http://i18n.example.com:8080"),
    i18n.WithLogger(logger),
)
// fx: OnStart→client.Start / OnStop→client.Close
_ = client.Start(ctx)

// Inside a handler: apiCtx is the *apicontext.ApiContext
msg := client.T(apiCtx, "channel_error_channel_not_found_toast")
// push / scenarios without a ctx
msg = client.TLang("ja", "universal_please_try_again_later_toast")
```

### M-012

`transport` — shared base capability for the write side of websocket connections: a single-writer bounded queue,
tiered backpressure (must-deliver / droppable-with-notice / droppable), egress AES-256-CBC encryption, and an enforced deadline on every write (cleared after the write).
Protocol content (NOTICE text, etc.) is injected by the caller through `Config`; the library stays protocol-agnostic.
The session key is unsealed with `DecryptSessionKey` (NIP44); frame encryption/decryption uses IV = the first 16 bytes of the key, raw binary.
This frame format has no MAC and is kept only for compatibility with current clients (see [Legacy AES-CBC helpers](#legacy-aes-cbc-helpers)).


```go
// FUNC-060 Construct a Writer and start its write goroutine (one per connection; non-empty AESKey = egress encryption)
func NewWriter(conn Conn, cfg Config) *Writer
// Enqueue one frame; when the queue is full the behavior depends on class: Critical → triggers OnCritical (the caller should close the connection),
// Noticeable → dropped and followed by one DropNotice frame, Droppable → silently dropped
func (w *Writer) Enqueue(opcode gws.Opcode, data []byte, class Class, src string)
// Stop the write goroutine (idempotent; a late Critical enqueue after Close still triggers OnCritical)
func (w *Writer) Close()
// Cumulative number of dropped frames
func (w *Writer) Dropped() int64

// FUNC-061 Unseal the WS session key with NIP44 (returns a 32-byte AES-256 key)
func DecryptSessionKey(sealed, peerPubkey, selfPrivkey string) ([]byte, error)
// FUNC-062 WS frame AES-256-CBC encryption/decryption (IV = the first 16 bytes of the key, raw binary frames;
// deprecated, kept unchanged because current clients use this format)
func EncryptFrame(plaintext, key []byte) ([]byte, error)
func DecryptFrame(ciphertext, key []byte) ([]byte, error)

// Config: Queue (default 256) / WriteTimeout (default 10s, cannot be disabled) / AESKey /
//         OnCritical / OnDrop / DropNotice / Logger (leveled; Logf is the older level-less form)
// Log lines: Error when frame encryption fails; Warn for dropped frames, at most one per Writer every 10s with the
// number held back, plus a summary at Close; Debug when a write fails (normally the peer went away)
// Class: Critical (must-deliver) / Noticeable (droppable, followed by a notice) / Droppable (droppable)
// Conn: two methods, WriteMessage + SetWriteDeadline; *gws.Conn satisfies it directly
```

Usage example (the actual wiring in ws-gateway's `internal/gateway/conn`):

```go
w := transport.NewWriter(ws, transport.Config{
    AESKey:     sessionKey, // result of DecryptSessionKey; nil = no encryption
    OnCritical: func() { closeSession(s, 1000, nil) },
    OnDrop:     func(class transport.Class) { countDrop(m, class) },
    DropNotice: []byte(`["NOTICE","server overloaded, please re-subscribe"]`),
    Logger:     sessionLogger, // leveled logger carrying the trace id (e.g. slog.Default().With("trace_id", id))
})
defer w.Close()

w.Enqueue(gws.OpcodeText, callFrame, transport.Critical, "sb")     // call signaling: must-deliver
w.Enqueue(gws.OpcodeText, nostrEvent, transport.Noticeable, "relay") // nostr EVENT: droppable, followed by a notice
```


### M-013

`shardlease` — the claim layer for sharded Redis Streams:
a fixed set of N streams is created idempotently when the application starts (streams are Redis data keys and are not managed as infrastructure code); instances use an expiring
ownership marker to guarantee that each stream has only one reader at any moment (the basis of per-user ordering); lease renewal carries an identity check + local-timeout
self-abdication; fair shares are achieved by voluntary yielding; on crash takeover the predecessor's leftovers are cleared before new messages are read; processing failures are retried periodically and
dead-lettered once over the limit. While consuming, every retry period also sweeps pending entries stranded by other consumers (messages taken by a zombie
instance during a dual-owner window that nobody looks after any more; otherwise they would silently stay stuck until the next ownership change). Consumers must deduplicate idempotently by message id (accepting
a brief dual-owner window, at-least-once). Requires Redis ≥7 or a compatible engine.

Division of labor: the **publisher** creates just one `Producer` and calls `Publish(ctx, userKey, values)` for every message -
the package hash-routes by key to one of the N streams (the same user always lands on the same stream, which is where ordering comes from), and that is all.
The **consumer** runs one `Manager.Run` per instance (it automatically shares the N streams with the other instances and guarantees that each stream has only
one reader at a time); when a stream is claimed, `Handler.Claimed` tells you to start a goroutine running `ConsumeShard`,
which calls the `Handle` you wrote for every message read; when the stream is yielded/lost, `Released` tells you to stop that goroutine
(you must block until it exits). All that the application actually has to write is `Handle` plus the copy-and-paste Claimed/Released glue.

```go
// FUNC-063 Idempotently create N shard streams + consumer group at startup (streams are data keys, not managed as infrastructure code)
func EnsureStreams(ctx context.Context, c redis.Cmdable, prefix, group string, n int) error
// Routing: key (e.g. the user pubkey) → shard number / shard number → stream name
func ShardOf(key string, n int) int
func StreamName(prefix string, k int) string

// FUNC-064 Claim loop: validates cfg (Client/Prefix/Group/Shards/Handler are required)
func NewManager(cfg Config) (*Manager, error)
// Blocks while running liveness reporting + lease renewal + fair yielding + claiming; releases all shards when ctx ends
func (m *Manager) Run(ctx context.Context)
// This instance's id (used as ConsumeConfig.Consumer) / the shard numbers currently held
func (m *Manager) InstanceID() string
func (m *Manager) Owned() []int

// FUNC-065 Consume one shard stream: first take over the predecessor's leftovers → consume in order → retry failures periodically / dead-letter once over the limit;
// returns within one Block interval after ctx is cancelled
func ConsumeShard(ctx context.Context, shard int, cfg ConsumeConfig) error

// FUNC-066 Publish side: route by key to a shard stream (XADD MAXLEN~ enforces the cap)
func NewProducer(client redis.UniversalClient, prefix string, shards int, maxLen int64) (*Producer, error)
func (p *Producer) Publish(ctx context.Context, key string, values map[string]any) (string, error)

// Config (Manager): LeaseTTL (default 15s) / RenewEvery (default TTL/3; values > TTL/2 are reset with a warning) /
//                    InstanceID (a stable id is recommended, e.g. the container task id) / Logger / OnError
// ConsumeConfig: Handle (must be idempotent by msg.ID) / Grace (≥ the longest single Handle) /
//                Block / RetryEvery / MaxDeliveries (moved to <prefix>:dead once over the limit) / Logger
// Logger (both configs; leveled, Logf is the older level-less form): Info shard claimed / yielded; Warn lease lost or
// fenced, RenewEvery corrected, Redis errors (at most one per 30s with a count); Error entry dead-lettered (rate-limited);
// Debug each failed Handle left pending
// Handler contract: Claimed must return immediately (start a goroutine running ConsumeShard);
//               Released must block until that goroutine has really exited (returning early = creating a dual-reader window yourself)
```

Usage example (see `ExampleManager` and `consumeHandler` in the package for the complete wiring):

```go
_ = shardlease.EnsureStreams(ctx, client, "push", "gw", 64)

h := &consumeHandler{ctx: ctx} // Claimed starts the goroutine, Released waits for it to exit
m, _ := shardlease.NewManager(shardlease.Config{
    Client: client, Prefix: "push", Group: "gw", Shards: 64, Handler: h,
})
h.cfg = shardlease.ConsumeConfig{
    Client: client, Prefix: "push", Group: "gw", Consumer: m.InstanceID(),
    Handle: func(ctx context.Context, msg shardlease.Message) error {
        return deliver(msg) // must be idempotent by msg.ID
    },
    Grace: 2 * time.Second,
}
m.Run(ctx) // blocks; on the other end the publish side calls Producer.Publish(ctx, userPubkey, values)
```

### M-014

`pushstream` — the wire contract of the business push downlink pipeline: business services write pushes, keyed by the recipient pubkey, into
a fixed set of 64 shard streams `gwpush:shard:{0..63}` (routed by `shardlease.ShardOf`: FNV-1a 32-bit hash of the lowercase hex bytes, mod 64).
The ws-gateway instances claim shards through a consumer group + leases; the owner delivers an entry to a local connection or forwards it to the instance holding the connection.
The gateway only looks at the target (pubkey / device) and delivers the frame as is: frames are built by the producer (`ClientFrame` / `EncryptFrame` copy Switchboard's rules),
and every matching connection of the target receives the same frame; the client's User-Agent plays no part in delivery.
The streams are created by the gateway at startup with `shardlease.EnsureStreams(ctx, c, pushstream.Prefix, pushstream.Group, pushstream.Shards)`;
publishers never create streams (NOMKSTREAM; an error is returned if they do not exist yet). Services using the [`switchboard`](#m-005) SDK write here
through `SendForward` / `SendForwardWith` / `Broadcast` (offline users are skipped based on the gateway registry; set `StreamServiceNsec` to send every recipient the encrypted frame).
Encryption never falls back to plaintext: with an invalid `ServiceNsec` `Send` writes nothing and returns an error; a recipient whose frame
cannot be encrypted is sent nothing and is counted in the returned error (the other recipients are still sent their frames).
The business data of one push is limited to `MaxPayloadBytes` (252 KiB); `Message.Payload`, which may hold the encrypted frame, to `MaxFrameBytes` (504 KiB).

```go
// FUNC-067 Writes in one pipeline; entries that fail validation / fail to write are aggregated into a single error, the rest are written as usual
func Publish(ctx context.Context, c redis.Cmdable, msgs ...Message) error
// FUNC-068 Stream entry → Message (unknown fields are ignored, then it is validated)
func Decode(values map[string]any) (Message, error)
// FUNC-069 Whether each pubkey is connected to some gateway (registry gwpush:route:{pubkey}, one round trip)
func Online(ctx context.Context, c redis.Cmdable, pubkeys []string) (map[string]bool, error)
// FUNC-070 Client frame per the SB rules (strip pre-, chat-call unwrapping) / encrypted frame (HybridEncryptAES)
func ClientFrame(category, encryptKey string, data json.RawMessage) (json.RawMessage, error)
func EncryptFrame(category string, data json.RawMessage, targetPubkey, serviceNsec string) (json.RawMessage, error)
// FUNC-071 Preferred by producers: send one push to multiple users (case-insensitive, automatically deduplicated); only online users are written, offline ones are returned (for fallbacks such as VoIP);
// with Forward.ServiceNsec set every recipient gets the encrypted frame; no plaintext fallback (see above)
func Send(ctx context.Context, c redis.Cmdable, f Forward) (offline []string, err error)
// FUNC-072 Shared by connection holders (each matching connection is sent Message.Payload)
func NewRegistry(c redis.Cmdable, holder string, ttl time.Duration, has func(pubkey string) bool, onError func(error)) *Registry
func (m Message) ForDevice(deviceID string) bool
func EncodeForward(id string, values map[string]any) ([]byte, error)
func DecodeForward(b []byte) (Message, string, error)

type Message struct {
    TargetPubkey    string          // 64-char lowercase hex; also the shard key
    DeviceID        string          // optional: deliver only to this device (an SB device ID works; matched on the uuid part)
    ExcludeDeviceID string          // optional: skip this device
    Payload         json.RawMessage // required: the frame delivered as is to every matching connection (≤ MaxFrameBytes)
    Priority        string          // optional: critical / droppable; empty = inferred by the gateway from the content
    MsgID, Category string          // optional: used for logging only
}
```

### M-015

`appnotice` — the common protocol for app notices and conversation notifications.
An API response may carry one `notice` (`toast` / `dialog`; title / content are the actual display text, not i18n keys);
conversation notifications go over the long-lived connection with category `chat-message-notification` and data `{chatId, content, createdAt}` (Unix seconds);
they are delivered to online connections only and are never re-sent. Each service's long-lived-connection push client implements `Sender` (`switchboard.Client` already does).

```go
const TypeToast, TypeDialog = "toast", "dialog"
const ChatMessageCategory = "chat-message-notification"
type Notice struct{ Type, Title, Content string }                   // json: type / title / content
type ChatMessage struct{ ChatID, Content string; CreatedAt int64 }  // json: chatId / content / createdAt
type Target struct{ Pubkey, DeviceID string }                       // empty DeviceID = all online devices
type Delivery struct{ Online bool }
type Sender interface {
    SendChatMessage(ctx context.Context, to Target, m ChatMessage) (Delivery, error)
}
// FUNC-077 Construct a notice
func Toast(content string) *Notice
func Dialog(title, content string) *Notice
// FUNC-078 chatId / content must be non-empty and createdAt is Unix seconds (milliseconds passed by mistake are rejected)
func (m ChatMessage) Validate() error
```

### M-016

`appnotice/debugapi` — the handler of the debug endpoint: with a single request the client triggers an API response notice and a conversation notification.
It does not check the environment or register routes; the integrating service mounts it in test environments only. Every field of the request body is optional:
`{code, msg, data, notice, chatMessage: {chatId, content, createdAt, targetPubkey, deviceId}}`.
The envelope is echoed from the request (code defaults to 0, msg defaults to success, and when data is omitted it is `{}` on success and `null` on failure), and notice is echoed as is
(the field is absent when not sent, and null when null is sent); when chatMessage is present a conversation notification is delivered **only to the caller's own devices**
(`targetPubkey` may be omitted; when sent it must be the caller's `Pubkey`, otherwise the request is refused with `opts.BadRequestCode` and nothing is delivered, because
the recipient's app shows the notification as a server-authored system message; createdAt defaults to the current time),
and the outcome is written to the response header `X-Debug-Chat-Message: online / offline / failed`.

```go
// FUNC-079 Returns opts.BadRequestCode on invalid parameters
func Handler(sender appnotice.Sender, opts Options) gin.HandlerFunc
```

### M-017

`svcstream` — the wire contract of the Switchboard → business service direction (client messages `client_message`, presence events `presence`).
Each business service has one stream `gwsvc:stream:{service}` (the JSON message body is in the `payload` field);
all instances of a service belong to the consumer group `svc` and consume competitively, XACKing once processing succeeds. At startup a service registers the categories it handles in `gwsvc:routes`
(category → service) and renews `gwsvc:alive:{service}` every 10s (expires after 30s). Switchboard picks the stream from the registrations:
a service receives only one copy of a presence event. Switchboard writes to the stream even while the service is not online, and the service continues from there once it is up.
Entries left behind by processing failures or instance crashes are taken over and retried by an instance of the same group after being idle for 30s; entries written more than 5 minutes ago are no longer processed.

```go
const Prefix, Group, RoutesKey = "gwsvc", "svc", "gwsvc:routes"
const MaxPayloadBytes = 2 << 20 // one message body; streams are capped by entry count (MaxLen 10000)
var ErrPayloadTooLarge error
func StreamKey(service string) string // gwsvc:stream:{service}
func AliveKey(service string) string  // gwsvc:alive:{service}
// FUNC-080 The stream is created when the consumer creates the group; an error is returned if it does not exist yet.
// A payload above MaxPayloadBytes is refused with ErrPayloadTooLarge (nothing is written)
func Publish(ctx context.Context, c redis.Cmdable, service string, payload []byte) error
// FUNC-081
func Lookup(ctx context.Context, c redis.Cmdable) (routes map[string]string, alive map[string]bool, err error)
// FUNC-082 Blocks until ctx ends; Handle returning nil means ACK, an error or panic leaves the entry to be taken over and retried
type Consumer struct {
    Client     redis.UniversalClient
    Service    string   // stream name, usually the service's main category
    Categories []string // registered in gwsvc:routes
    Name       string   // this instance's name within the consumer group
    Handle     func(ctx context.Context, payload []byte) error
    Logger     logsink.Logger                   // leveled; nil → Logf → logsink.Default()
    Logf       func(format string, args ...any) // older level-less form: receives Info / Warn / Error only
}
func (c Consumer) Run(ctx context.Context) error
```

Log lines: Error for an entry dropped unhandled (older than 5 minutes, or without payload) and for a recovered `Handle`
panic (with the stack); Warn for Redis errors that are retried; both at most one per 30s with the number held back; Debug
for each failed `Handle` left for retry.

Non-Go services do the same: at startup run `XGROUP CREATE gwsvc:stream:{service} svc $ MKSTREAM` (treat BUSYGROUP as success),
then `HSET gwsvc:routes {category} {service}` and `SET gwsvc:alive:{service} {instance} PX 30000` (repeat these three steps every 10s);
read with `XREADGROUP GROUP svc {instance} COUNT 16 BLOCK 2000 STREAMS gwsvc:stream:{service} >` and `XACK` after successful processing;
every 15s take over idle entries with `XAUTOCLAIM gwsvc:stream:{service} svc {instance} 30000 0-0 COUNT 16`; entries whose ID millisecond timestamp is older than 5 minutes are discarded with a direct `XACK`.

### M-018

`channelwatch` — the HTTP NDJSON contract of the channel subscription stream between the channel service (server) and the
gateway (caller), served at `POST /internal/v1/channel-subscriptions/watch` (`application/x-ndjson`). Records are `ready` (first),
`frame`, `heartbeat` and `end`; timing (`ReadyTimeout` / `HeartbeatInterval` / `IdleTimeout`), the `end` reasons and the record size
limit are defined here. Full protocol description: [channelwatch/README.md](channelwatch/README.md).

```go
const Path, ContentType, Prefix = "/internal/v1/channel-subscriptions/watch", "application/x-ndjson", "channel-agg-"
type Request struct{ Pubkey, SubID string } // json: pubkey / subId
type Record struct{ Code int; Data Data }
// FUNC-083 Encode one record with a trailing newline (MaxRecordBytes enforced)
func Encode(r Record) ([]byte, error)
// FUNC-084 Check the record order (first must be ready) and the target subID; unknown fields are tolerated
func Decode(line []byte, subID string, first bool) (Record, error)
// FUNC-085
func (d Data) CheckChannels() error
func (r Request) Validate() error
```

### M-019

`logmask` — shortens user identifiers and strips sensitive parts before values are logged. Rule used by the Mosavi services: a user
public key is logged only as its first 4 and last 4 characters; user content, request and response bodies, keys, tokens, signatures,
passwords, DSNs, credential URLs and IP addresses are not logged.

```go
// FUNC-086 First 4 + last 4 characters; empty stays empty; 8 characters or fewer, or non-ASCII input, is fully masked
func Pubkey(s string) string
// FUNC-087
func Pubkeys(list []string) []string
// FUNC-094 Text of err with every URL in it ("scheme://...", also the URL of a *url.Error) cut to scheme + host and the
// addresses of a *net.OpError / *net.DNSError replaced with "<addr>"; use it for errors from HTTP clients, database
// drivers, relays and sockets (libraries often write the raw URL into the error text). Text does the URL part for any string.
func Error(err error) string
func Text(s string) string
// FUNC-095 Scheme + host only ("<url>" when not an absolute URL) / the body when it is a short lowercase error code,
// otherwise "<N-byte body>"
func URL(raw string) string
func Body(b []byte) string
```

### M-020

`relayrpc` — the typed client and wire contract of the relay's internal HTTP API (Mosavi-Relay-Service), used by the gateway to publish
events, count, ask REQ admission and query history over HTTP. Every `/internal/v1/*` call carries `X-Internal-Secret`; the relay
disables these endpoints (404) when its secret is unset. The caller identity travels in the `Pubkey` (required), `X-Real-Ip` and `Trace-Id`
headers. The relay does not import this package; it keeps a copy of `relayrpc/testdata/fixtures` and tests its own types against it.

```go
const PathEvents, PathEventsBatch = "/internal/v1/events", "/internal/v1/events/batch"
const PathCount, PathReqAccept, PathQuery = "/internal/v1/count", "/internal/v1/req-accept", "/query"
type Identity struct{ Pubkey, RealIP, TraceID string }
// FUNC-088 publishTimeout bounds events / batch / count / req-accept calls, queryTimeout bounds /query calls
func New(baseURL, secret string, publishTimeout, queryTimeout time.Duration) *Caller
// FUNC-089
func (c *Caller) Publish(ctx context.Context, id Identity, rawEvent json.RawMessage) (OKResult, error)
func (c *Caller) PublishBatch(ctx context.Context, id Identity, rawEvents []json.RawMessage) (BatchResponse, error)
// FUNC-090 QueryHistory returns an error (never an empty result) on HTTP errors, code != 0 or failed_filters > 0
func (c *Caller) Count(ctx context.Context, id Identity, filters []json.RawMessage) (CountResponse, error)
func (c *Caller) ReqAccept(ctx context.Context, id Identity, filters []json.RawMessage) (ReqAcceptResponse, error)
func (c *Caller) QueryHistory(ctx context.Context, id Identity, filters []json.RawMessage) ([]json.RawMessage, error)
```

### M-021

`sendperm` — the wire contract of the channel service's internal send-permission API, shared by the channel service (server) and the
gateway (client). HTTP status is always 200: a denial is `code: 0` with `data.allowed = false` and a `reason` (one of the `Deny*`
constants); a system error is a non-zero `code` with `data: null`, so check `Code` before reading `Data`.

```go
// GET /internal/v1/channels/{channelId}/send-permission?pubkey={pubkey}
// → {"code":0,"msg":"ok","data":{"allowed":false,"reason":"muted"}}
const GinRoute = "/channels/:channelId/send-permission" // registered under /internal/v1
type Data struct{ Allowed bool; Reason string }      // json: allowed / reason
type Response struct{ Code int; Msg string; Data Data }
// FUNC-091 Request path without host; channelID and pubkey are URL-escaped
func Path(channelID, pubkey string) string
```

### M-022

`logsink` — the leveled logger shape that the packages accept for their own diagnostics (`transport.Config.Logger`,
`svcstream.Consumer.Logger`, `shardlease.Config.Logger` / `ConsumeConfig.Logger`, `pushstream.Registry.SetLogger`).
It has the method set of `*slog.Logger`; `switchboard.Logger` and `relay.Logger` have the same method set.
When no logger is given, a package uses the older `Logf` field if set (Info / Warn / Error lines only, since a function without
levels cannot be turned down), otherwise `slog.Default()` (it follows the application's `slog.SetDefault`). No package writes to
the standard `log` package or to stdout directly.

```go
type Logger interface {
    Debug(msg string, args ...any)
    Info(msg string, args ...any)
    Warn(msg string, args ...any)
    Error(msg string, args ...any)
}
// FUNC-096 l if set, else FromLogf(logf) if set, else Default()
func Resolve(l Logger, logf func(format string, args ...any)) Logger
func FromLogf(logf func(format string, args ...any)) Logger // drops Debug; "msg key=value ..."
func Default() Logger                                       // slog.Default(), looked up at each call
func Nop() Logger
// FUNC-097 Rate limit for lines an outage could repeat: the first passes, then at most one per interval;
// suppressed is the number held back since the previous line. The zero value is ready to use.
func (l *Limiter) Allow(every time.Duration) (ok bool, suppressed int64)
func (l *Limiter) TakeHeld() int64
```

## Legacy AES-CBC helpers

Some helpers use AES-CBC with PKCS#7 padding, take the IV from the key itself (IV = the first 16 bytes of the key) and add no MAC.
They exist because current wire formats depend on them, not because the construction is sound.

| Helper | Status | Where it is still needed |
|---|---|---|
| `encrypt.AesEncrypt` / `encrypt.AesDecrypt` | Deprecated | Nowhere: neither this library nor the Mosavi services call them. They stay exported for compatibility. |
| `transport.EncryptFrame` / `transport.DecryptFrame` | Deprecated | The encrypted WebSocket link between clients and ws-gateway: the client seals a random 32-byte session key with NIP-44 in the `X-Content-ek` handshake header, then every frame in both directions is AES-256-CBC with IV = key[:16] (`transport.Writer` with `Config.AESKey` encrypts outbound frames this way). Current clients use exactly this format, so it cannot change without a new link-protocol version. |
| `encrypt.HybridEncryptAES` / `encrypt.HybridDecryptAES` (via `EncryptionByAes` / `DecryptionByAes` with an empty IV) | Not deprecated | Encrypted HTTP bodies (`response.EncryptResponse` / `DecryptRequest`) and encrypted push frames (`pushstream.EncryptFrame`, `switchboard` with `StreamServiceNsec`). Every message gets a fresh random key, so the IV is never reused, but the AES body has no MAC (only the NIP-44 sealed key is authenticated). |

Risks:

- **Same IV for every message under one key.** On the WebSocket link (and with `AesEncrypt` under a reused key), messages that start
  with the same bytes encrypt to the same leading ciphertext blocks, so an observer can tell that two messages share a prefix.
- **Key used as the IV.** Anyone who sees the decryption of a ciphertext they chose (for example echoed in an error message or a log)
  can recover the first 16 bytes of the key: the whole key for AES-128 (`AesEncrypt` with a 16-byte key), half of an AES-256 key.
- **No integrity protection.** CBC ciphertext can be modified (bit flipping) without the receiver noticing; only TLS protects these
  messages in transit.
- **Padding oracle.** Decryption failures must not be reported to the peer in a distinguishable way. ws-gateway closes the connection
  without a reason, and `response.DecryptRequest` reports every decryption failure with the same code and message (do not put the
  wrapped error into the response).

For new code use `encrypt.Nip44Encrypt` / `encrypt.Nip44Decrypt` (NIP-44 v2, authenticated) when both sides hold secp256k1 keys, or an
AEAD such as AES-GCM from Go's `crypto/cipher` for a shared symmetric key. `AESEncryptExt` / `AESDecryptExt` use a random IV but carry
no MAC either.

## Development

Requires the Go version declared in `go.mod`.

```sh
go build ./...
go test ./...
```

The tests of `pushstream`, `shardlease`, `svcstream` and `switchboard` that need Redis start a throwaway local `redis-server` and are skipped when none is installed.

## Trademarks

"Mosavi" and the Mosavi logo are trademarks and are not licensed under the AGPL. If you distribute a
modified version or run it as a public service, use your own name and logo so that it cannot be confused with the
official Mosavi service.

## License

Copyright (C) 2026 Mosavi

Mosavi-Go-Common is licensed under the [GNU Affero General Public License v3.0](LICENSE).
