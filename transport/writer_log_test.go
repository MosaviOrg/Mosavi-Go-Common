package transport

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lxzan/gws"
)

// recLogger records leveled lines as "LEVEL msg k=v ...".
type recLogger struct {
	mu    sync.Mutex
	lines []string
}

func (r *recLogger) add(level, msg string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	line := level + " " + msg
	for i := 0; i+1 < len(args); i += 2 {
		line += fmt.Sprintf(" %v=%v", args[i], args[i+1])
	}
	r.lines = append(r.lines, line)
}
func (r *recLogger) Debug(msg string, args ...any) { r.add("DEBUG", msg, args...) }
func (r *recLogger) Info(msg string, args ...any)  { r.add("INFO", msg, args...) }
func (r *recLogger) Warn(msg string, args ...any)  { r.add("WARN", msg, args...) }
func (r *recLogger) Error(msg string, args ...any) { r.add("ERROR", msg, args...) }
func (r *recLogger) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lines...)
}

// A slow client on a busy subscription drops many frames: only the first is
// logged at once, the rest are counted and reported at Close.
func TestDropLinesAreRateLimited(t *testing.T) {
	rec := &recLogger{}
	w := &Writer{conn: newFakeConn(), cfg: Config{Logger: rec}, ch: make(chan job, 1), done: make(chan struct{})}
	w.Enqueue(gws.OpcodeText, []byte("fill"), Droppable, "relay")
	for i := 0; i < 100; i++ {
		w.Enqueue(gws.OpcodeText, []byte("x"), Droppable, "relay")
		w.Enqueue(gws.OpcodeText, []byte("y"), Noticeable, "relay")
	}
	lines := rec.all()
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "WARN transport: frame dropped") ||
		!strings.Contains(lines[0], "class=droppable") || !strings.Contains(lines[0], "suppressed=0") {
		t.Fatalf("drop lines = %q, want one WARN for the first drop", lines)
	}
	w.Close()
	w.Close() // idempotent: the summary is written once
	lines = rec.all()
	if len(lines) != 2 || !strings.Contains(lines[1], "writer closed") || !strings.Contains(lines[1], "suppressed=199") ||
		!strings.Contains(lines[1], "dropped_total=200") {
		t.Fatalf("close summary = %q", lines)
	}
}

// A Critical drop is logged on its own limiter: a recent droppable line must
// not hide it.
func TestCriticalDropNotHiddenByDroppable(t *testing.T) {
	rec := &recLogger{}
	w := &Writer{conn: newFakeConn(), cfg: Config{Logger: rec}, ch: make(chan job, 1), done: make(chan struct{})}
	w.Enqueue(gws.OpcodeText, []byte("fill"), Droppable, "t")
	w.Enqueue(gws.OpcodeText, []byte("x"), Droppable, "t")
	w.Enqueue(gws.OpcodeText, []byte("call"), Critical, "sb")
	lines := rec.all()
	if len(lines) != 2 || !strings.Contains(lines[1], "critical frame undeliverable") || !strings.Contains(lines[1], "class=critical") {
		t.Fatalf("lines = %q", lines)
	}
}

// A failed write (normally the peer went away) is Debug, without the socket
// addresses.
func TestWriteFailureIsDebugWithoutAddresses(t *testing.T) {
	rec := &recLogger{}
	conn := &opErrConn{}
	w := NewWriter(conn, Config{Logger: rec})
	defer w.Close()
	w.Enqueue(gws.OpcodeText, []byte("a"), Droppable, "t")
	waitFor(t, func() bool { return len(rec.all()) == 1 })
	line := rec.all()[0]
	if !strings.HasPrefix(line, "DEBUG transport: write failed") || strings.Contains(line, "192.0.2.1") {
		t.Fatalf("line = %q", line)
	}
}

// The older Logf field keeps working and receives only Info and above.
func TestLogfStillReceivesWarnLines(t *testing.T) {
	var mu sync.Mutex
	var got []string
	logf := func(format string, args ...any) {
		mu.Lock()
		got = append(got, fmt.Sprintf(format, args...))
		mu.Unlock()
	}
	conn := &opErrConn{}
	w := NewWriter(conn, Config{Logf: logf, Queue: 1})
	w.Enqueue(gws.OpcodeText, []byte("a"), Droppable, "t") // write fails: Debug, not passed to Logf
	for i := 0; i < 5; i++ {
		w.Enqueue(gws.OpcodeText, []byte("b"), Droppable, "t")
	}
	w.Close()
	mu.Lock()
	defer mu.Unlock()
	for _, l := range got {
		if strings.Contains(l, "write failed") {
			t.Fatalf("debug line reached Logf: %q", got)
		}
	}
	if len(got) == 0 || !strings.Contains(got[0], "transport: frame dropped") {
		t.Fatalf("Logf lines = %q", got)
	}
}

type opErrConn struct{ fakeConn }

func (c *opErrConn) WriteMessage(gws.Opcode, []byte) error {
	return &net.OpError{Op: "write", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 443},
		Err: errors.New("broken pipe")}
}

func TestClassString(t *testing.T) {
	if Droppable.String() != "droppable" || Noticeable.String() != "noticeable" || Critical.String() != "critical" ||
		Class(9).String() != "class(9)" {
		t.Fatal("Class.String mismatch")
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 600; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}
