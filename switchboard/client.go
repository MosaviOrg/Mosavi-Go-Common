package switchboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/appnotice"
	"github.com/MosaviOrg/Mosavi-Go-Common/encrypt"
	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
	"github.com/MosaviOrg/Mosavi-Go-Common/logsink"
	"github.com/MosaviOrg/Mosavi-Go-Common/pushstream"
	"github.com/MosaviOrg/Mosavi-Go-Common/svcstream"
	"github.com/redis/go-redis/v9"
)

// Protocol constants agreed with the Switchboard server.
const (
	msgTypePresence      = "presence"
	msgTypeClientMessage = "client_message"
)

// Client is the single entry point of the Switchboard integration SDK.
//
// Typical lifecycle:
//
//	c, err := switchboard.New(cfg)
//	if err != nil { ... }
//	go c.Run(ctx, handler)    // blocks; consumes the service stream in the background + calls back handler
//	defer c.Stop(shutdownCtx) // drain in-flight + close Redis
//
// Handler is injected when Run is called rather than at New, so that the consumer can first build the Client with a DI framework such as fx / wire
// (depending on plain config only) and then, in a startup hook, pass the Handler that already depends on the business services
// to Run, which avoids a Client ↔ business service dependency cycle.
//
// Client is safe for concurrent use; multiple goroutines may call SendForward / Broadcast at the same time.
type Client struct {
	cfg Config
	rdb *redis.Client

	// stopped is set to true once Stop is called; Run refuses to start afterwards.
	stopped atomic.Bool
	// inflight tracks the number of Handler callbacks currently running; Stop waits for it to reach zero.
	// dispatchOne puts Add(1) at the very top of the function (before json.Unmarshal) so that
	// the Wait() in Stop cannot return early because of a happens-before window.
	inflight sync.WaitGroup
	// runMu guards runCancel, which is assigned after Run starts and read when Stop is called.
	runMu sync.Mutex
	// runCancel is the cancel function of the ctx derived by Run; Stop calls it to interrupt the stream read
	// + make the callCtx of dispatchOne time out immediately.
	runCancel context.CancelFunc
	// handlerErrLog rate-limits the Warn for handler errors that leave messages for retry (each one is also a Debug line
	// and a metric).
	handlerErrLog logsink.Limiter
}

// handlerErrLogEvery bounds the Warn for handler errors: first one at once, then at most one per interval with a count.
const handlerErrLogEvery = 30 * time.Second

// New constructs a Switchboard client.
//
// cfg needs at least Category / Redis.Addr;
// when InstanceID is left empty it is detected automatically in the order ECS metadata → HOSTNAME → UUID.
//
// Handler is injected at Run, not provided in New.
func New(cfg Config) (*Client, error) {
	if cfg.Category == "" {
		return nil, fmt.Errorf("switchboard: Config.Category is required")
	}
	if cfg.Redis.Addr == "" {
		return nil, fmt.Errorf("switchboard: Config.Redis.Addr is required")
	}
	if cfg.StreamServiceNsec != "" {
		// A misconfigured key must stop the service at startup: pushes are never sent in plaintext instead.
		if err := encrypt.ValidatePrivateKey(cfg.StreamServiceNsec); err != nil {
			return nil, fmt.Errorf("switchboard: Config.StreamServiceNsec: %w", err)
		}
	}
	cfg.InstanceID = resolveInstanceID(cfg.InstanceID)
	cfg = cfg.withDefaults()

	rdb, err := newRedisClient(cfg.Redis)
	if err != nil {
		return nil, err
	}
	return &Client{cfg: cfg, rdb: rdb}, nil
}

// Run consumes Direction A messages and dispatches them to handler.
//
// It runs a svcstream consumer (package svcstream) for the stream gwsvc:stream:{Category}: it creates the consumer group,
// registers Category in gwsvc:routes, keeps renewing the alive marker gwsvc:alive:{Category}, reads new entries
// and hands every message body to handler; entries that were not acknowledged are taken over again after svcstream.Reclaim.
//
// The method blocks and only returns when ctx is cancelled or Stop is called (returning the ctx error).
//
// All handler fields are optional - nil means no interest in that kind of event, and the SDK acknowledges and discards such events automatically.
// Do not replace handler while Run is running; the behavior is undefined otherwise.
//
// Stop interrupts the stream read and the dispatchOne callback timeout by cancelling the runCtx derived inside this function,
// so callers do not need to cancel the outer ctx before calling Stop; either way works.
func (c *Client) Run(ctx context.Context, handler Handler) error {
	if c.stopped.Load() {
		return fmt.Errorf("switchboard: client already stopped")
	}

	// Derive runCtx + expose cancel to Stop. defer cancel makes sure the cancel is not missed when Run
	// returns early on any path. Stop may also call cancel concurrently; context.CancelFunc itself is idempotent.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	c.runMu.Lock()
	c.runCancel = cancel
	c.runMu.Unlock()
	// Stop may have run between the check above and the assignment of runCancel, in which case it found no cancel to call.
	if c.stopped.Load() {
		return fmt.Errorf("switchboard: client already stopped")
	}

	c.cfg.Logger.Info("switchboard: consuming svcstream",
		"category", c.cfg.Category,
		"instance_id", c.cfg.InstanceID,
		"stream", svcstream.StreamKey(c.cfg.Category),
	)
	c.cfg.Metrics.Inc("switchboard.client.started", "category="+c.cfg.Category)
	return svcstream.Consumer{
		Client:     c.rdb,
		Service:    c.cfg.Category,
		Categories: []string{c.cfg.Category},
		Name:       c.cfg.InstanceID,
		Handle: func(ctx context.Context, body []byte) error {
			if !c.dispatchOne(ctx, body, handler) {
				return errStreamRetry
			}
			return nil
		},
		Logger: c.cfg.Logger,
	}.Run(runCtx)
}

// errStreamRetry tells the svcstream consumer to leave the entry unacknowledged, so that it is retried after svcstream.Reclaim.
var errStreamRetry = errors.New("switchboard: message left for retry")

// dispatchOne parses the message type, routes it to the matching Handler callback and reports whether the message is done
// (handled or dropped, so it can be acknowledged). false leaves the entry for retry.
//
// Key point: on panic the message must not be acknowledged, otherwise a single panic loses the message for good.
// A named return value + defer recover map the panic path explicitly to false
// (the entry is retried after svcstream.Reclaim, and the caller decides through alerts whether manual intervention is needed).
//
// inflight.Add(1) must be at the very top of the function (before json.Unmarshal): otherwise, when Stop is called
// while a message has been taken out but not yet Added, the Wait() in Stop sees counter=0 and returns immediately,
// which leaves a happens-before hole with the running dispatchOne (closing Redis
// concurrently with the handler callback).
// defers follow LIFO order: the recover defer is registered first and runs first, setting done; the Done defer
// is registered later and runs later, so the counter is given back after recover.
func (c *Client) dispatchOne(ctx context.Context, body []byte, handler Handler) (done bool) {
	c.inflight.Add(1)
	defer c.inflight.Done()
	defer func() {
		if r := recover(); r != nil {
			c.cfg.Logger.Error("switchboard: handler panic recovered, message left for retry",
				"panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			c.cfg.Metrics.Inc("switchboard.dispatch.panic", "category="+c.cfg.Category)
			done = false
		}
	}()

	var probe struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		c.cfg.Logger.Warn("switchboard: invalid payload, dropping", "err", err)
		c.cfg.Metrics.Inc("switchboard.dispatch.invalid", "category="+c.cfg.Category)
		return true
	}

	callCtx, cancel := context.WithTimeout(ctx, c.cfg.DispatchTimeout)
	defer cancel()

	switch probe.Type {
	case msgTypePresence:
		if handler.OnPresence == nil {
			return true
		}
		var ev PresenceEvent
		if err := json.Unmarshal(body, &ev); err != nil {
			c.cfg.Logger.Warn("switchboard: invalid presence payload", "err", err)
			return true
		}
		err := handler.OnPresence(callCtx, ev)
		return c.handled(err, "presence")

	case msgTypeClientMessage:
		if handler.OnClientMessage == nil {
			return true
		}
		var env ClientEnvelope
		if err := json.Unmarshal(body, &env); err != nil {
			c.cfg.Logger.Warn("switchboard: invalid client_message payload", "err", err)
			return true
		}
		err := handler.OnClientMessage(callCtx, env)
		return c.handled(err, "client_message")

	default:
		c.cfg.Logger.Debug("switchboard: unknown message type, dropping", "type", probe.Type)
		return true
	}
}

// handled maps the error returned by a Handler to "done" (acknowledge) or "not done" (leave for retry), with logs and metrics.
func (c *Client) handled(err error, msgType string) bool {
	if err == nil {
		c.cfg.Metrics.Inc("switchboard.dispatch.ok", "category="+c.cfg.Category, "type="+msgType)
		return true
	}
	// PermanentError / ErrDrop → acknowledged and dropped (the handler's decision: debug + metric)
	if errors.Is(err, ErrDrop) {
		c.cfg.Logger.Debug("switchboard: handler dropped message", "type", msgType, "err", logmask.Error(err))
		c.cfg.Metrics.Inc("switchboard.dispatch.drop", "category="+c.cfg.Category, "type="+msgType)
		return true
	}
	// RetryableError / ErrRetry → left for retry
	var retryable *RetryableError
	if errors.As(err, &retryable) {
		c.cfg.Logger.Debug("switchboard: handler requested retry (typed)", "type", msgType, "err", logmask.Error(err))
		c.cfg.Metrics.Inc("switchboard.dispatch.retry", "category="+c.cfg.Category, "type="+msgType, "shape=typed")
		return false
	}
	if errors.Is(err, ErrRetry) {
		c.cfg.Logger.Debug("switchboard: handler requested retry (sentinel)",
			"type", msgType, "err", logmask.Error(err))
		c.cfg.Metrics.Inc("switchboard.dispatch.retry", "category="+c.cfg.Category, "type="+msgType, "shape=sentinel")
		return false
	}
	// Other errors → left for retry as well: debug per message, plus an aggregated warn
	c.cfg.Logger.Debug("switchboard: handler error, leaving for retry", "type", msgType, "err", logmask.Error(err))
	if ok, held := c.handlerErrLog.Allow(handlerErrLogEvery); ok {
		c.cfg.Logger.Warn("switchboard: handler errors, messages left for retry",
			"category", c.cfg.Category, "type", msgType, "err", logmask.Error(err), "suppressed", held)
	}
	c.cfg.Metrics.Inc("switchboard.dispatch.error", "category="+c.cfg.Category, "type="+msgType)
	return false
}

// Stop triggers a graceful shutdown: it cancels the internal ctx of Run so that the stream read returns immediately, waits for in-flight
// handlers to finish and closes the Redis connection. The svcstream alive marker is not deleted; it expires after svcstream.AliveTTL.
//
// Callers simply call it after receiving the shutdown signal; there is no need to first cancel the outer ctx passed to Run -
// the runCtx derived inside the SDK is cancelled by Stop itself. Repeated calls are no-ops.
// ctx is the timeout control of Stop itself (typically 30s) and is unrelated to the ctx of Run; even if ctx times out,
// Redis is still closed.
func (c *Client) Stop(ctx context.Context) error {
	if !c.stopped.CompareAndSwap(false, true) {
		return nil
	}

	// Cancel the runCtx derived by Run so that the stream read returns immediately + the callCtx
	// already derived by dispatchOne times out immediately. runCancel may still be nil before Run starts (Stop called before
	// Run); in that case the stopped flag makes Run return right away.
	c.runMu.Lock()
	cancelRun := c.runCancel
	c.runMu.Unlock()
	if cancelRun != nil {
		cancelRun()
	}

	// Wait for in-flight handlers. dispatchOne puts inflight.Add(1) at
	// the very top of the function; together with the runCtx cancel above this guarantees that the consumer starts no new dispatchOne
	// and that Wait cannot return early because of a happens-before window.
	doneCh := make(chan struct{})
	go func() {
		c.inflight.Wait()
		close(doneCh)
	}()
	select {
	case <-doneCh:
	case <-ctx.Done():
		c.cfg.Logger.Warn("switchboard: stop ctx done before in-flight drained")
	}

	if err := c.rdb.Close(); err != nil {
		c.cfg.Logger.Warn("switchboard: redis close failed", "err", logmask.Error(err))
	}
	c.cfg.Metrics.Inc("switchboard.client.stopped", "category="+c.cfg.Category)
	return nil
}

// SendForward pushes (Direction B) one identical payload to the given pubkeys.
//
// It writes one entry per online pubkey into the ws-gateway shard streams (package pushstream); pubkeys that are not online
// in the gateway registry are skipped. The client frame is built following the Switchboard frame rules (pushstream.ClientFrame).
//
// payload is the business payload and becomes the data of the client frame; encryptKey is optional and becomes its
// encrypt_key (applications usually keep the encryption logic inside payload, in which case this argument can be left empty).
//
// When all pubkeys are offline it returns nil; this is not an error.
//
// A payload larger than pushstream.MaxPayloadBytes (252 KiB) is rejected right away: nothing is written and an error is returned.
func (c *Client) SendForward(ctx context.Context, pubkeys []string, payload json.RawMessage, encryptKey string) error {
	_, err := c.SendForwardWith(ctx, pubkeys, payload, encryptKey, ForwardOptions{})
	return err
}

// ForwardOptions are the options of SendForwardWith; the zero value is equivalent to SendForward.
type ForwardOptions struct {
	// A non-empty Category replaces Config.Category; it is used to push messages outside this service's own category
	// (e.g. appnotice.ChatMessageCategory). Only messages of Config.Category are encrypted (Config.StreamServiceNsec).
	Category string
	// A non-empty DeviceID pushes to that device only: the client Device-Id (uuid) or a connection key {uuid}_{RFC3339Nano}.
	// Only the uuid part is matched, so every connection of the device receives the push.
	DeviceID string
}

// SendForwardWith is the same as SendForward, but additionally lets you specify the category and the target device, and returns the pubkeys that are not online.
// Online is decided from the gateway registry at user granularity only, so a user whose specified device is not online still counts as online
// (the gateway discards the message).
func (c *Client) SendForwardWith(ctx context.Context, pubkeys []string, payload json.RawMessage, encryptKey string, opts ForwardOptions) (offline []string, err error) {
	if len(pubkeys) == 0 {
		return nil, nil
	}
	if len(payload) > pushstream.MaxPayloadBytes {
		return nil, fmt.Errorf("switchboard: payload %d bytes exceeds limit (max %d)", len(payload), pushstream.MaxPayloadBytes)
	}
	category := opts.Category
	if category == "" {
		category = c.cfg.Category
	}
	f := pushstream.Forward{
		Category: category, EncryptKey: encryptKey, Data: payload, Pubkeys: pubkeys, DeviceID: opts.DeviceID,
	}
	if category == c.cfg.Category { // application-layer encryption is configured per category and covers only this service's category
		f.ServiceNsec = c.cfg.StreamServiceNsec
	}
	offline, err = pushstream.Send(ctx, c.rdb, f)
	if sent := len(pubkeys) - len(offline); sent > 0 {
		c.cfg.Metrics.Observe("switchboard.send.msgs", float64(sent), "category="+category)
	}
	return offline, err
}

// SendChatMessage pushes a conversation notification (appnotice.ChatMessageCategory, plaintext) to the online connections of to; it implements appnotice.Sender.
func (c *Client) SendChatMessage(ctx context.Context, to appnotice.Target, m appnotice.ChatMessage) (appnotice.Delivery, error) {
	if err := m.Validate(); err != nil {
		return appnotice.Delivery{}, err
	}
	data, err := json.Marshal(m)
	if err != nil {
		return appnotice.Delivery{}, err
	}
	offline, err := c.SendForwardWith(ctx, []string{to.Pubkey}, data, "",
		ForwardOptions{Category: appnotice.ChatMessageCategory, DeviceID: to.DeviceID})
	return appnotice.Delivery{Online: len(offline) == 0}, err
}

// PayloadFn is the callback with which Broadcast computes (data, encryptKey) for each target pubkey.
//
// The application implements per-pubkey encryption (e.g. NIP-44) or per-pubkey template filling here.
// Returning an error skips that pubkey without affecting delivery to the other pubkeys.
type PayloadFn func(pubkey string) (data json.RawMessage, encryptKey string, err error)

// Broadcast concurrently computes a personalized payload for each target pubkey and delivers it (Direction B).
//
// It uses a worker pool internally (size = Config.BroadcastConcurrency); payloadFn is called in worker
// goroutines, so the application must make sure it is thread-safe.
//
// A payloadFn or delivery failure for a single pubkey is logged and does not block the other pubkeys.
// When everything fails an aggregated error is returned.
func (c *Client) Broadcast(ctx context.Context, pubkeys []string, payloadFn PayloadFn) error {
	if len(pubkeys) == 0 {
		return nil
	}
	if payloadFn == nil {
		return fmt.Errorf("switchboard: Broadcast payloadFn is required")
	}

	workerCount := c.cfg.BroadcastConcurrency
	if workerCount > len(pubkeys) {
		workerCount = len(pubkeys)
	}

	type task struct{ pubkey string }
	taskCh := make(chan task, len(pubkeys))
	for _, pk := range pubkeys {
		taskCh <- task{pubkey: pk}
	}
	close(taskCh)

	var (
		wg           sync.WaitGroup
		successCount atomic.Int32
		failCount    atomic.Int32
		firstErrOnce sync.Once
		firstErr     error
	)
	noteErr := func(err error) {
		failCount.Add(1)
		firstErrOnce.Do(func() { firstErr = err })
	}
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					c.cfg.Logger.Error("switchboard: broadcast worker panic recovered",
						"panic", fmt.Sprint(r), "stack", string(debug.Stack()))
				}
			}()
			for t := range taskCh {
				if ctx.Err() != nil {
					noteErr(ctx.Err())
					continue
				}
				data, encryptKey, err := payloadFn(t.pubkey)
				if err != nil {
					c.cfg.Logger.Debug("switchboard: payloadFn failed", "pubkey", logmask.Pubkey(t.pubkey), "err", logmask.Error(err))
					noteErr(err)
					continue
				}
				if err := c.SendForward(ctx, []string{t.pubkey}, data, encryptKey); err != nil {
					c.cfg.Logger.Debug("switchboard: broadcast send failed", "pubkey", logmask.Pubkey(t.pubkey), "err", logmask.Error(err))
					noteErr(err)
					continue
				}
				successCount.Add(1)
			}
		}()
	}
	wg.Wait()

	// One line per Broadcast instead of one per recipient (a Redis outage would otherwise write one line per pubkey).
	if fails := failCount.Load(); fails > 0 {
		logf := c.cfg.Logger.Warn
		if errors.Is(firstErr, context.Canceled) {
			logf = c.cfg.Logger.Debug // the caller gave up
		}
		logf("switchboard: broadcast incomplete",
			"category", c.cfg.Category, "failed", fails, "total", len(pubkeys), "first_err", logmask.Error(firstErr))
	}

	c.cfg.Metrics.Observe("switchboard.broadcast.success", float64(successCount.Load()), "category="+c.cfg.Category)
	c.cfg.Metrics.Observe("switchboard.broadcast.fail", float64(failCount.Load()), "category="+c.cfg.Category)

	if successCount.Load() == 0 && failCount.Load() > 0 {
		return fmt.Errorf("switchboard: broadcast failed for all %d pubkeys", len(pubkeys))
	}
	return nil
}
