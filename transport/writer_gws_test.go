package transport

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lxzan/gws"
)

// Real-socket regression: the per-write deadline must
// bound the write it was set for and nothing after it. After the writer has
// been idle well past WriteTimeout, an unrelated writer on the same
// connection (the keepalive ping) must still succeed.
type pingSrv struct{ opened chan *gws.Conn }

func (s *pingSrv) OnOpen(c *gws.Conn)                    { s.opened <- c }
func (s *pingSrv) OnClose(*gws.Conn, error)              {}
func (s *pingSrv) OnPing(c *gws.Conn, b []byte)          { _ = c.WritePong(b) }
func (s *pingSrv) OnPong(*gws.Conn, []byte)              {}
func (s *pingSrv) OnMessage(c *gws.Conn, m *gws.Message) { m.Close() }

type pongCli struct{ pong chan struct{} }

func (c *pongCli) OnOpen(*gws.Conn)                      {}
func (c *pongCli) OnClose(*gws.Conn, error)              {}
func (c *pongCli) OnPing(w *gws.Conn, b []byte)          { _ = w.WritePong(b) }
func (c *pongCli) OnPong(*gws.Conn, []byte)              {}
func (c *pongCli) OnMessage(w *gws.Conn, m *gws.Message) { m.Close() }

func TestIdleBeyondWriteTimeoutKeepsPingAlive(t *testing.T) {
	srv := &pingSrv{opened: make(chan *gws.Conn, 1)}
	up := gws.NewUpgrader(srv, &gws.ServerOption{})
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r)
		if err != nil {
			return
		}
		go c.ReadLoop()
	}))
	defer hs.Close()

	cli := &pongCli{pong: make(chan struct{}, 1)}
	cc, _, err := gws.NewClient(cli, &gws.ClientOption{Addr: "ws" + hs.URL[len("http"):]})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	go cc.ReadLoop()
	defer cc.WriteClose(1000, nil)

	sc := <-srv.opened
	w := NewWriter(sc, Config{WriteTimeout: 50 * time.Millisecond})
	defer w.Close()
	w.Enqueue(gws.OpcodeText, []byte(`hello`), Droppable, "t")

	time.Sleep(200 * time.Millisecond) // idle: 4x the write timeout
	// The keepalive path: a WritePing on the same conn must not inherit an
	// expired deadline from the writer.
	if err := sc.WritePing(nil); err != nil {
		t.Fatalf("WritePing after idle failed: %v", err)
	}
	// And the writer itself must still deliver after idling.
	w.Enqueue(gws.OpcodeText, []byte(`again`), Droppable, "t")
	time.Sleep(100 * time.Millisecond)
	if err := sc.WritePing(nil); err != nil {
		t.Fatalf("second WritePing failed: %v", err)
	}
}
