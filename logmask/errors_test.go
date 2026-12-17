package logmask

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"
)

func TestError_URLError(t *testing.T) {
	inner := errors.New("connection refused")
	err := fmt.Errorf("send: %w", &url.Error{Op: "Post", URL: "https://user:pw@push.example.com/hook/T0K3N?sig=abc", Err: inner})
	got := Error(err)
	if strings.Contains(got, "T0K3N") || strings.Contains(got, "sig=abc") || strings.Contains(got, "pw@") {
		t.Fatalf("credential parts left in %q", got)
	}
	if !strings.Contains(got, "https://push.example.com") || !strings.Contains(got, "connection refused") {
		t.Fatalf("useful parts lost in %q", got)
	}
}

func TestError_OpError(t *testing.T) {
	err := fmt.Errorf("query: %w", &net.OpError{
		Op: "dial", Net: "tcp",
		Source: &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 50123},
		Addr:   &net.TCPAddr{IP: net.ParseIP("198.51.100.7"), Port: 5432},
		Err:    errors.New("connect: connection refused"),
	})
	got := Error(err)
	if strings.Contains(got, "192.0.2.10") || strings.Contains(got, "198.51.100.7") {
		t.Fatalf("address left in %q", got)
	}
	if !strings.Contains(got, "connection refused") || !strings.Contains(got, "<addr>") {
		t.Fatalf("unexpected text %q", got)
	}
}

func TestError_OpErrorNilAddr(t *testing.T) {
	var nilAddr *net.TCPAddr
	err := &net.OpError{Op: "read", Net: "tcp", Addr: nilAddr, Err: errors.New("i/o timeout")}
	if got := Error(err); !strings.Contains(got, "i/o timeout") {
		t.Fatalf("unexpected text %q", got)
	}
}

func TestError_DNSError(t *testing.T) {
	err := &net.DNSError{Err: "no such host", Name: "db.internal", Server: "203.0.113.53:53"}
	got := Error(err)
	if strings.Contains(got, "203.0.113.53") || !strings.Contains(got, "db.internal") {
		t.Fatalf("unexpected text %q", got)
	}
}

func TestError_Plain(t *testing.T) {
	if Error(nil) != "" {
		t.Fatal("nil error must give empty string")
	}
	if got := Error(errors.New("plain")); got != "plain" {
		t.Fatalf("plain error changed: %q", got)
	}
}

func TestURL(t *testing.T) {
	cases := map[string]string{
		"https://u:p@example.com:8443/a/b?x=1#f": "https://example.com:8443",
		"wss://relay.example.com":                "wss://relay.example.com",
		"/relative/path":                         "<url>",
		"::not a url":                            "<url>",
	}
	for in, want := range cases {
		if got := URL(in); got != want {
			t.Errorf("URL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBody(t *testing.T) {
	cases := map[string]string{
		"invalid_payload":                  "invalid_payload",
		" no_service \n":                   "no_service",
		`{"error":"token abc expired"}`:    "<29-byte body>",
		"0123456789abcdef0123456789abcdef": "<32-byte body>",
		"":                                 "<0-byte body>",
		"Bad Request":                      "<11-byte body>",
	}
	for in, want := range cases {
		if got := Body([]byte(in)); got != want {
			t.Errorf("Body(%q) = %q, want %q", in, got, want)
		}
	}
}

// Libraries such as go-nostr build errors with fmt.Errorf and the raw URL: the text itself must be cleaned.
func TestError_URLsInPlainText(t *testing.T) {
	cases := []struct{ in, want string }{
		{`failed to connect to "wss://relay.example.com/?token=SECRET1": dial failed`,
			`failed to connect to "wss://relay.example.com": dial failed`},
		{`error opening websocket to 'ws://user:pw@10.0.0.9:7777/sub?auth=SECRET2'`,
			`error opening websocket to 'ws://10.0.0.9:7777'`},
		{"post https://hooks.example.com/services/T000/B000/SECRET3: timeout",
			"post https://hooks.example.com: timeout"},
		{"GET http://a.example.com/x?sig=SECRET4, then wss://b.example.com/y#SECRET5.",
			"GET http://a.example.com, then wss://b.example.com."},
		{"open postgres://app:SECRET6@db.example.com:5432/relay?sslmode=require failed",
			"open postgres://db.example.com:5432 failed"},
		{"no url here: 12:30", "no url here: 12:30"},
	}
	for _, c := range cases {
		got := Error(errors.New(c.in))
		if got != c.want {
			t.Errorf("Error(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
		if strings.Contains(got, "SECRET") {
			t.Errorf("secret left in %q", got)
		}
	}
}

func TestError_URLErrorAndTextTogether(t *testing.T) {
	err := fmt.Errorf("relay wss://r.example.com/?k=SECRET7: %w",
		&url.Error{Op: "Get", URL: "https://api.example.com/v1?token=SECRET8", Err: errors.New("EOF")})
	got := Error(err)
	if strings.Contains(got, "SECRET") || !strings.Contains(got, "wss://r.example.com") || !strings.Contains(got, "https://api.example.com") {
		t.Fatalf("got %q", got)
	}
}
