package transport

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/lxzan/gws"
)

// fakeConn records writes and write deadlines.
type fakeConn struct {
	mu        sync.Mutex
	writes    []fakeWrite
	deadlines []time.Time
	failAfter int // fail writes once len(writes) reaches this (<0 = never)
}

type fakeWrite struct {
	opcode gws.Opcode
	data   []byte
}

func newFakeConn() *fakeConn { return &fakeConn{failAfter: -1} }

func (f *fakeConn) WriteMessage(op gws.Opcode, p []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failAfter >= 0 && len(f.writes) >= f.failAfter {
		return errors.New("write failed")
	}
	cp := make([]byte, len(p))
	copy(cp, p)
	f.writes = append(f.writes, fakeWrite{op, cp})
	return nil
}

func (f *fakeConn) SetWriteDeadline(t time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deadlines = append(f.deadlines, t)
	return nil
}

func (f *fakeConn) snapshot() ([]fakeWrite, []time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeWrite(nil), f.writes...), append([]time.Time(nil), f.deadlines...)
}

func waitWrites(t *testing.T, f *fakeConn, n int) []fakeWrite {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		w, _ := f.snapshot()
		if len(w) >= n {
			return w
		}
		time.Sleep(5 * time.Millisecond)
	}
	w, _ := f.snapshot()
	t.Fatalf("timeout waiting for %d writes, got %d", n, len(w))
	return w
}

// Every write must carry a write deadline — the mandatory protection
// against a peer that stops reading (holds the conn write lock forever).
func TestEveryWriteGetsDeadline(t *testing.T) {
	f := newFakeConn()
	w := NewWriter(f, Config{})
	defer w.Close()
	w.Enqueue(gws.OpcodeText, []byte("a"), Droppable, "t")
	w.Enqueue(gws.OpcodeText, []byte("b"), Droppable, "t")
	waitWrites(t, f, 2)
	_, dls := f.snapshot()
	if len(dls) != 4 {
		t.Fatalf("deadline calls = %d, want 4 (set+clear per write)", len(dls))
	}
	for i := 0; i < len(dls); i += 2 {
		if until := time.Until(dls[i]); until <= 0 || until > DefaultWriteTimeout+time.Second {
			t.Fatalf("deadline %d not within (0, default]: %v", i, until)
		}
		if !dls[i+1].IsZero() {
			t.Fatalf("deadline %d not cleared after write: %v", i+1, dls[i+1])
		}
	}
}

// Graded drop on full queue: critical fires OnCritical, noticeable queues
// the drop notice, droppable is silent. Queue is never consumed (no loop
// progress) by making the first write block the queue: we simply fill it.
func TestGradedDropOnFullQueue(t *testing.T) {
	f := newFakeConn()
	var criticalFired, drops int
	var mu sync.Mutex
	// Queue=1 and no consumption: construct Writer manually without loop.
	w := &Writer{conn: f, cfg: Config{Queue: 1, WriteTimeout: time.Second,
		OnCritical: func() { mu.Lock(); criticalFired++; mu.Unlock() },
		OnDrop:     func(Class) { mu.Lock(); drops++; mu.Unlock() },
		DropNotice: []byte(`notice`),
		Logf:       func(string, ...any) {},
	}, ch: make(chan job, 1), done: make(chan struct{})}

	w.Enqueue(gws.OpcodeText, []byte("fill"), Droppable, "t") // fills queue
	w.Enqueue(gws.OpcodeText, []byte("x"), Droppable, "t")    // silent drop
	mu.Lock()
	if criticalFired != 0 || drops != 1 {
		t.Fatalf("after droppable: critical=%d drops=%d", criticalFired, drops)
	}
	mu.Unlock()

	w.Enqueue(gws.OpcodeText, []byte("y"), Noticeable, "t") // drop; notice doesn't fit either
	mu.Lock()
	if drops != 2 {
		t.Fatalf("after noticeable: drops=%d, want 2", drops)
	}
	mu.Unlock()

	w.Enqueue(gws.OpcodeText, []byte("z"), Critical, "t")
	mu.Lock()
	if criticalFired != 1 {
		t.Fatalf("critical full queue must fire OnCritical once, got %d", criticalFired)
	}
	mu.Unlock()
	if w.Dropped() != 3 {
		t.Fatalf("Dropped() = %d, want 3", w.Dropped())
	}
}

// With AESKey set, frames are encrypted at the socket boundary and sent as
// binary; DecryptFrame round-trips to the original plaintext.
func TestEncryptedEgressRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{7}, AESKeyLen)
	f := newFakeConn()
	w := NewWriter(f, Config{AESKey: key})
	defer w.Close()
	plain := []byte(`["EVENT","s",{"kind":1}]`)
	w.Enqueue(gws.OpcodeText, plain, Droppable, "t")
	writes := waitWrites(t, f, 1)
	if writes[0].opcode != gws.OpcodeBinary {
		t.Fatalf("encrypted frame opcode = %d, want binary", writes[0].opcode)
	}
	if bytes.Equal(writes[0].data, plain) {
		t.Fatal("frame left the socket as plaintext")
	}
	got, err := DecryptFrame(writes[0].data, key)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("round trip = %q, %v", got, err)
	}
}

// A failed write stops the loop; Close is idempotent and nil callbacks are
// safe throughout.
func TestWriteFailureStopsLoopAndCloseIdempotent(t *testing.T) {
	f := newFakeConn()
	f.failAfter = 0
	w := NewWriter(f, Config{Logf: func(string, ...any) {}})
	w.Enqueue(gws.OpcodeText, []byte("a"), Droppable, "t")
	time.Sleep(50 * time.Millisecond) // let the loop hit the failing write and exit
	w.Close()
	w.Close()
}

// Key length is enforced on both frame helpers.
func TestFrameKeyLength(t *testing.T) {
	if _, err := EncryptFrame([]byte("x"), []byte("short")); !errors.Is(err, ErrBadKeyLen) {
		t.Fatalf("EncryptFrame short key err = %v", err)
	}
	if _, err := DecryptFrame([]byte("x"), []byte("short")); !errors.Is(err, ErrBadKeyLen) {
		t.Fatalf("DecryptFrame short key err = %v", err)
	}
}

// A full queue with every callback nil must not panic, for any class.
func TestNilCallbacksOnFullQueue(t *testing.T) {
	w := &Writer{conn: newFakeConn(), cfg: Config{Logf: func(string, ...any) {}},
		ch: make(chan job, 1), done: make(chan struct{})}
	w.Enqueue(gws.OpcodeText, []byte("fill"), Droppable, "t")
	w.Enqueue(gws.OpcodeText, []byte("x"), Droppable, "t")
	w.Enqueue(gws.OpcodeText, []byte("y"), Noticeable, "t")
	w.Enqueue(gws.OpcodeText, []byte("z"), Critical, "t")
}

// NewWriter must take a private copy of DropNotice: the notice is enqueued
// (and under encryption padded in place) per drop, so sharing the caller's
// backing array across writers would race and corrupt.
func TestDropNoticeIsCloned(t *testing.T) {
	buf := append(make([]byte, 0, 64), []byte("re-REQ")...) // spare capacity on purpose
	w := NewWriter(newFakeConn(), Config{DropNotice: buf, Logf: func(string, ...any) {}})
	defer w.Close()
	buf[0] = 'X' // caller mutates its slice after construction
	if string(w.cfg.DropNotice) != "re-REQ" {
		t.Fatalf("DropNotice not cloned: %q", w.cfg.DropNotice)
	}
	if cap(w.cfg.DropNotice) != len(w.cfg.DropNotice) {
		t.Fatalf("clone kept spare capacity (cap=%d len=%d): in-place padding would escape", cap(w.cfg.DropNotice), len(w.cfg.DropNotice))
	}
}

// NewWriter panics on a non-empty AESKey of the wrong length.
func TestBadAESKeyPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on short AESKey")
		}
	}()
	NewWriter(newFakeConn(), Config{AESKey: []byte("short")})
}

// TryEnqueue reports queue acceptance: true when the frame entered the
// queue, false when the graded-drop policy handled it instead (
// the gateway's handover dedup records an event as seen only on true).
func TestTryEnqueueReportsAcceptance(t *testing.T) {
	notices := 0
	w := &Writer{conn: newFakeConn(), cfg: Config{Logf: func(string, ...any) {},
		DropNotice: []byte(`["NOTICE","drop"]`),
		OnDrop:     func(Class) { notices++ }},
		ch: make(chan job, 1), done: make(chan struct{})}

	if !w.TryEnqueue(gws.OpcodeText, []byte("first"), Noticeable, "t") {
		t.Fatal("first frame must be accepted")
	}
	// Queue (cap 1, no draining goroutine) is now full; the DropNotice slot
	// is also taken by the frame, so the second TryEnqueue must report false
	// and still run the drop policy.
	if w.TryEnqueue(gws.OpcodeText, []byte("second"), Noticeable, "t") {
		t.Fatal("full queue must report false")
	}
	if notices != 1 {
		t.Fatalf("drop policy must still run: OnDrop calls = %d", notices)
	}
	if got := w.Dropped(); got != 1 {
		t.Fatalf("dropped counter = %d, want 1", got)
	}
}
