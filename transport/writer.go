// Package transport is the shared write-side of a websocket connection
// providing single-writer serialization,
// graded backpressure, optional egress encryption and a mandatory per-write
// deadline, packaged as a library so these constraints are enforced by code
// structure across services instead of by convention.
//
// Scope note: this package covers the WRITE side (one Writer per
// connection). The reconnecting dialer / heartbeat half of the transport
// layer is extracted separately (it is being reworked in the gateway at the
// time of this package's birth).
package transport

import (
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"time"

	"github.com/lxzan/gws"

	"github.com/MosaviOrg/Mosavi-Go-Common/logsink"
)

// Class decides how a frame is treated when the write queue is full
// (graded drop). Call signaling must be delivered,
// nostr EVENTs may be dropped with a notice, the rest may be dropped.
type Class int

const (
	// Droppable frames are silently dropped when the queue is full.
	Droppable Class = iota
	// Noticeable frames are dropped with a best-effort notice frame queued
	// in their place (Config.DropNotice), so the client can re-request.
	Noticeable
	// Critical frames must be delivered: a full queue means the client is
	// gone, so Config.OnCritical fires (callers close the connection).
	Critical
)

// String returns the class name used in log lines.
func (c Class) String() string {
	switch c {
	case Droppable:
		return "droppable"
	case Noticeable:
		return "noticeable"
	case Critical:
		return "critical"
	default:
		return fmt.Sprintf("class(%d)", int(c))
	}
}

// dropLogEvery bounds the drop lines of one Writer: the first drop is logged
// at once, later drops at most once per interval with the number held back,
// and Close reports drops held back since the last line.
const dropLogEvery = 10 * time.Second

// Conn is the write surface the Writer needs. *gws.Conn satisfies it.
type Conn interface {
	WriteMessage(opcode gws.Opcode, payload []byte) error
	SetWriteDeadline(t time.Time) error
}

// DefaultQueue is the default bounded queue size per connection.
const DefaultQueue = 256

// DefaultWriteTimeout is the default per-write deadline. Every write gets a
// deadline unconditionally: a peer that stops reading (dead TCP, half-open
// connection) must fail the write instead of blocking the writer goroutine
// forever while it holds the connection's write lock.
const DefaultWriteTimeout = 10 * time.Second

// Config tunes a Writer. The zero value is usable: defaults applied, no
// encryption, no callbacks.
type Config struct {
	// Queue is the bounded queue size (DefaultQueue when <= 0).
	Queue int
	// WriteTimeout is the per-write deadline (DefaultWriteTimeout when <= 0).
	// It cannot be disabled.
	WriteTimeout time.Duration
	// AESKey enables egress encryption when non-nil (32-byte AES-256 key):
	// every frame is CBC-encrypted at the socket boundary and sent as a
	// binary frame. The queue always holds plaintext, so grading and
	// backpressure are unaffected. See EncryptFrame for the scheme, which is
	// the legacy link format (key as IV, no MAC) kept for current clients.
	AESKey []byte
	// OnCritical fires when a Critical frame cannot be queued (callers
	// should close the connection). Optional. It runs synchronously on the
	// Enqueue caller's goroutine and may fire more than once (including
	// after Close for late Enqueues), so it must be idempotent.
	OnCritical func()
	// OnDrop fires once per dropped frame with its class. Optional.
	OnDrop func(Class)
	// DropNotice, when non-nil, is queued (as Droppable, text) in place of a
	// dropped Noticeable frame, e.g. a nostr NOTICE asking to re-subscribe.
	DropNotice []byte
	// Logger receives leveled diagnostics (the connection's trace id should
	// be baked in by the caller): Error when encryption fails, Warn for
	// dropped frames (rate-limited per Writer), Debug when a write fails
	// (normally the peer went away). When nil, Logf is used; when both are
	// nil, logsink.Default() (slog.Default()).
	Logger logsink.Logger
	// Logf is the older level-less form of Logger, kept for compatibility:
	// it receives the Info / Warn / Error lines only (see logsink.FromLogf).
	Logf func(format string, args ...any)
}

// Writer serializes all writes to one connection through a single
// goroutine with a bounded queue (the single-writer constraint: concurrent
// WriteMessage callers contend on the conn mutex and pile up goroutines
// under backpressure).
type Writer struct {
	conn    Conn
	cfg     Config
	ch      chan job
	done    chan struct{}
	dropped atomic.Int64

	dropLog logsink.Limiter // drop lines of Droppable / Noticeable frames
	critLog logsink.Limiter // drop lines of Critical frames
}

type job struct {
	opcode gws.Opcode
	data   []byte
	class  Class
	src    string // origin tag for diagnostics (e.g. relay / sb / gateway)
}

// NewWriter starts the writer goroutine for conn. A non-empty AESKey of
// the wrong length is a programming error and panics immediately: failing
// later would silently stall the writer on its first frame instead.
func NewWriter(conn Conn, cfg Config) *Writer {
	if len(cfg.AESKey) == 0 {
		cfg.AESKey = nil // empty and nil both mean plaintext
	} else if len(cfg.AESKey) != AESKeyLen {
		panic(fmt.Sprintf("transport: AESKey must be %d bytes, got %d", AESKeyLen, len(cfg.AESKey)))
	}
	// Private exact-capacity copy: the notice is enqueued per drop and, under
	// encryption, padded with append — sharing the caller's backing array
	// across writers (or leaving spare capacity) could let that write escape.
	if cfg.DropNotice != nil {
		notice := make([]byte, len(cfg.DropNotice))
		copy(notice, cfg.DropNotice)
		cfg.DropNotice = notice
	}
	if cfg.Queue <= 0 {
		cfg.Queue = DefaultQueue
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = DefaultWriteTimeout
	}
	cfg.Logger = logsink.Resolve(cfg.Logger, cfg.Logf)
	w := &Writer{conn: conn, cfg: cfg, ch: make(chan job, cfg.Queue), done: make(chan struct{})}
	go w.loop()
	return w
}

// Dropped reports the number of frames dropped so far.
func (w *Writer) Dropped() int64 { return w.dropped.Load() }

// log returns the configured logger (resolved again for Writers built
// without NewWriter).
func (w *Writer) log() logsink.Logger {
	return logsink.Resolve(w.cfg.Logger, w.cfg.Logf)
}

// logDrop writes the rate-limited line for one dropped frame.
func (w *Writer) logDrop(class Class, src string, size int) {
	lim, msg := &w.dropLog, "transport: frame dropped, write queue full"
	if class == Critical {
		lim, msg = &w.critLog, "transport: critical frame undeliverable, write queue full"
	}
	ok, held := lim.Allow(dropLogEvery)
	if !ok {
		return
	}
	w.log().Warn(msg, "class", class.String(), "src", src, "bytes", size,
		"dropped_total", w.dropped.Load(), "suppressed", held)
}

func (w *Writer) loop() {
	for {
		select {
		case <-w.done:
			return
		case j := <-w.ch:
			opcode, data := j.opcode, j.data
			if w.cfg.AESKey != nil {
				ct, err := EncryptFrame(data, w.cfg.AESKey)
				if err != nil {
					// Treat as a dead connection: exit the loop, the owner
					// closes the connection via its usual lifecycle. Never
					// leak encryption error details to the peer.
					w.log().Error("transport: frame encryption failed, writer stopped", "src", j.src, "err", err)
					return
				}
				opcode, data = gws.OpcodeBinary, ct
			}
			// Mandatory per-write deadline: without it a peer that stops
			// reading blocks this goroutine forever while it holds the
			// connection write lock, and the connection can never close.
			_ = w.conn.SetWriteDeadline(time.Now().Add(w.cfg.WriteTimeout))
			if err := w.conn.WriteMessage(opcode, data); err != nil {
				// *net.OpError embeds the local and remote addresses (client IP): log only its cause
				logErr := err
				var opErr *net.OpError
				if errors.As(err, &opErr) && opErr.Err != nil {
					logErr = opErr.Err
				}
				w.log().Debug("transport: write failed, writer stopped", "src", j.src, "err", logErr)
				return
			}
			// Clear the deadline after a successful write: it must bound THIS
			// write only. A lingering deadline would expire while the
			// connection idles and fail unrelated writers on the same conn
			// (keepalive pings, pong replies), killing healthy connections.
			_ = w.conn.SetWriteDeadline(time.Time{})
		}
	}
}

// Enqueue queues one frame, applying the graded-drop policy when the queue
// is full. data is copied (upstream message buffers may be reused).
func (w *Writer) Enqueue(opcode gws.Opcode, data []byte, class Class, src string) {
	w.TryEnqueue(opcode, data, class, src)
}

// TryEnqueue is Enqueue with a result: it reports whether the frame entered
// the queue. On false the graded-drop policy has already run (drop counter,
// OnDrop, class-specific handling), exactly as Enqueue. Callers that must
// know delivery eligibility — e.g. the gateway's handover dedup, which may
// record an event as seen only when the frame was actually queued — use this
// variant; fire-and-forget callers keep Enqueue.
func (w *Writer) TryEnqueue(opcode gws.Opcode, data []byte, class Class, src string) bool {
	cp := make([]byte, len(data))
	copy(cp, data)
	select {
	case w.ch <- job{opcode: opcode, data: cp, class: class, src: src}:
		return true
	default:
	}

	w.dropped.Add(1)
	if w.cfg.OnDrop != nil {
		w.cfg.OnDrop(class)
	}
	switch class {
	case Critical:
		// Undeliverable must-deliver frame: the client is effectively gone.
		w.logDrop(class, src, len(data))
		if w.cfg.OnCritical != nil {
			w.cfg.OnCritical()
		}
	case Noticeable:
		w.logDrop(class, src, len(data))
		if w.cfg.DropNotice != nil {
			// Best effort: if even the notice does not fit, drop it silently.
			select {
			case w.ch <- job{opcode: gws.OpcodeText, data: w.cfg.DropNotice, class: Droppable, src: "transport"}:
			default:
			}
		}
	default:
		w.logDrop(class, src, len(data))
	}
	return false
}

// Close stops the writer goroutine (idempotent). It does not close the
// underlying connection; that stays with the connection's owner. Enqueue
// after Close keeps the pre-Close drop semantics (frames may fill the
// abandoned queue and then count as drops); owners close the connection
// itself to stop producers.
func (w *Writer) Close() {
	select {
	case <-w.done:
	default:
		close(w.done)
		w.logHeldDrops()
	}
}

// logHeldDrops reports, once at Close, the drops that the rate limit held
// back since the last drop line.
func (w *Writer) logHeldDrops() {
	held := w.dropLog.TakeHeld() + w.critLog.TakeHeld()
	if held == 0 {
		return
	}
	w.log().Warn("transport: writer closed with dropped frames not logged individually",
		"suppressed", held, "dropped_total", w.dropped.Load())
}
