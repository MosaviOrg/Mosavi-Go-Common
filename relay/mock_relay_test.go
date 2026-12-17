package relay

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

// mockRelay is a minimal NIP-01 relay implementation for unit tests:
//   - on EVENT it calls the onEvent callback and replies OK true (or OK false when onEvent returns an err);
//   - on REQ it pushes back every event in stored that matches the filter and then sends EOSE;
//   - on CLOSE it does nothing;
//   - NIP-42 auth, NIP-15, etc. are not implemented.
//
// Use publicURL() to get the ws://... address for Client.WithRelays.
type mockRelay struct {
	srv     *httptest.Server
	mu      sync.Mutex
	stored  []*nostr.Event
	onEvent func(ev *nostr.Event) error // accepts everything when nil
	// When rejectConnect is true the HTTP handler returns 503 right away, to simulate an unreachable relay.
	rejectConnect bool
}

func newMockRelay() *mockRelay {
	m := &mockRelay{}
	m.srv = httptest.NewServer(http.HandlerFunc(m.handle))
	return m
}

func (m *mockRelay) publicURL() string {
	return strings.Replace(m.srv.URL, "http://", "ws://", 1)
}

func (m *mockRelay) close() {
	m.srv.Close()
}

func (m *mockRelay) snapshot() []*nostr.Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]*nostr.Event, len(m.stored))
	copy(cp, m.stored)
	return cp
}

func (m *mockRelay) seed(events ...*nostr.Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stored = append(m.stored, events...)
}

func (m *mockRelay) handle(w http.ResponseWriter, r *http.Request) {
	if m.rejectConnect {
		http.Error(w, "rejected", http.StatusServiceUnavailable)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusInternalError, "bye")

	ctx := r.Context()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		m.dispatch(ctx, conn, data)
	}
}

func (m *mockRelay) dispatch(ctx context.Context, conn *websocket.Conn, data []byte) {
	// Sniff the envelope type
	var head []json.RawMessage
	if err := json.Unmarshal(data, &head); err != nil || len(head) < 1 {
		return
	}
	var label string
	_ = json.Unmarshal(head[0], &label)

	switch label {
	case "EVENT":
		m.handleEvent(ctx, conn, data)
	case "REQ":
		m.handleReq(ctx, conn, data)
	case "CLOSE":
		// Ignore
	}
}

func (m *mockRelay) handleEvent(ctx context.Context, conn *websocket.Conn, data []byte) {
	var env nostr.EventEnvelope
	if err := env.FromJSON(string(data)); err != nil {
		return
	}
	ev := env.Event
	if dump, err := json.MarshalIndent(ev, "", "  "); err == nil {
		log.Printf("[mockRelay %s] received EVENT:\n%s", m.srv.URL, dump)
	}
	accept := true
	reason := ""
	if m.onEvent != nil {
		if err := m.onEvent(&ev); err != nil {
			accept = false
			reason = err.Error()
		}
	}
	if accept {
		m.mu.Lock()
		stored := ev
		m.stored = append(m.stored, &stored)
		m.mu.Unlock()
	}
	ok := nostr.OKEnvelope{EventID: ev.ID, OK: accept, Reason: reason}
	b, _ := ok.MarshalJSON()
	_ = conn.Write(ctx, websocket.MessageText, b)
}

func (m *mockRelay) handleReq(ctx context.Context, conn *websocket.Conn, data []byte) {
	var env nostr.ReqEnvelope
	if err := env.FromJSON(string(data)); err != nil {
		return
	}
	subID := env.SubscriptionID
	m.mu.Lock()
	matched := make([]*nostr.Event, 0, len(m.stored))
	for _, ev := range m.stored {
		for _, f := range env.Filters {
			if f.Matches(ev) {
				matched = append(matched, ev)
				break
			}
		}
	}
	m.mu.Unlock()

	for _, ev := range matched {
		ee := nostr.EventEnvelope{SubscriptionID: &subID, Event: *ev}
		b, _ := ee.MarshalJSON()
		if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
			return
		}
	}
	eose := nostr.EOSEEnvelope(subID)
	b, _ := eose.MarshalJSON()
	_ = conn.Write(ctx, websocket.MessageText, b)
}

// signedEvent creates an event signed with testPriv so that tests can build samples quickly.
func signedEvent(t *testing.T, kind int, content, priv string) nostr.Event {
	t.Helper()
	pub, err := nostr.GetPublicKey(priv)
	if err != nil {
		t.Fatalf("get pub: %v", err)
	}
	ev := nostr.Event{
		PubKey:    pub,
		Kind:      kind,
		Content:   content,
		CreatedAt: nostr.Now(),
		Tags:      nostr.Tags{},
	}
	if err := ev.Sign(priv); err != nil {
		t.Fatalf("sign: %v", err)
	}
	return ev
}

// recordedLogger is a logger for unit tests that appends every call to entries.
type recordedLogger struct {
	mu      sync.Mutex
	entries []logEntry
}

type logEntry struct {
	level string
	msg   string
	attrs []any
}

func (l *recordedLogger) record(level, msg string, attrs []any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, logEntry{level: level, msg: msg, attrs: attrs})
}

func (l *recordedLogger) Debug(msg string, attrs ...any) { l.record("debug", msg, attrs) }
func (l *recordedLogger) Info(msg string, attrs ...any)  { l.record("info", msg, attrs) }
func (l *recordedLogger) Warn(msg string, attrs ...any)  { l.record("warn", msg, attrs) }
func (l *recordedLogger) Error(msg string, attrs ...any) { l.record("error", msg, attrs) }

func (l *recordedLogger) snapshot() []logEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	cp := make([]logEntry, len(l.entries))
	copy(cp, l.entries)
	return cp
}

func (l *recordedLogger) findByMsg(msg string) []logEntry {
	out := []logEntry{}
	for _, e := range l.snapshot() {
		if e.msg == msg {
			out = append(out, e)
		}
	}
	return out
}

// Fixed private key for tests; do not reuse it in application code.
const testPriv = "0000000000000000000000000000000000000000000000000000000000000001"
