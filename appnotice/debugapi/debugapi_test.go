package debugapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/appnotice"
	"github.com/gin-gonic/gin"
)

type sent struct {
	to appnotice.Target
	m  appnotice.ChatMessage
}

type fakeSender struct {
	calls  []sent
	online bool
	err    error
}

func (f *fakeSender) SendChatMessage(_ context.Context, to appnotice.Target, m appnotice.ChatMessage) (appnotice.Delivery, error) {
	f.calls = append(f.calls, sent{to, m})
	return appnotice.Delivery{Online: f.online}, f.err
}

var (
	caller = strings.Repeat("a", 64)
	other  = strings.Repeat("b", 64)
)

func serve(t *testing.T, s appnotice.Sender, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/debug/notice", Handler(s, Options{BadRequestCode: 8400}))
	req := httptest.NewRequest(http.MethodPost, "/debug/notice", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Pubkey", caller)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("HTTP %d", w.Code)
	}
	return w
}

// The response envelope is determined entirely by the request, and notice is echoed as is.
func TestEnvelope(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"all defaults", `{}`, `{"code":0,"msg":"success","data":{}}`},
		{"success with Toast", `{"data":{"id":1},"notice":{"type":"toast","title":"","content":"Request submitted"}}`,
			`{"code":0,"msg":"success","data":{"id":1},"notice":{"type":"toast","title":"","content":"Request submitted"}}`},
		{"failure with Dialog, data defaults to null", `{"code":8608,"msg":"Group call is full","notice":{"type":"dialog","title":"Unable to join","content":"The call is full"}}`,
			`{"code":8608,"msg":"Group call is full","data":null,"notice":{"type":"dialog","title":"Unable to join","content":"The call is full"}}`},
		{"notice is null", `{"notice":null}`, `{"code":0,"msg":"success","data":{},"notice":null}`},
		{"unknown type and extra fields are not validated", `{"notice":{"type":"Banner","x":1}}`, `{"code":0,"msg":"success","data":{},"notice":{"type":"Banner","x":1}}`},
		{"explicit data null and empty msg", `{"msg":"","data":null}`, `{"code":0,"msg":"","data":null}`},
		{"request body is not JSON", `notice`, ``},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &fakeSender{}
			w := serve(t, s, tc.body)
			if tc.want == "" {
				if !strings.HasPrefix(w.Body.String(), `{"code":8400,`) {
					t.Fatalf("got %s, want code 8400", w.Body.String())
				}
			} else if w.Body.String() != tc.want {
				t.Fatalf("got %s, want %s", w.Body.String(), tc.want)
			}
			if len(s.calls) != 0 || w.Header().Get(HeaderChatMessage) != "" {
				t.Fatalf("no chatMessage, but sent %v / header %q", s.calls, w.Header().Get(HeaderChatMessage))
			}
		})
	}
}

func TestChatMessage(t *testing.T) {
	t.Run("sent to the caller by default, createdAt is the current time", func(t *testing.T) {
		s := &fakeSender{online: true}
		before := time.Now().Unix()
		w := serve(t, s, `{"chatMessage":{"chatId":"g1","content":"The conversation status has been updated"}}`)
		if w.Body.String() != `{"code":0,"msg":"success","data":{}}` || w.Header().Get(HeaderChatMessage) != "online" {
			t.Fatalf("got %s / %q", w.Body.String(), w.Header().Get(HeaderChatMessage))
		}
		if len(s.calls) != 1 || s.calls[0].to != (appnotice.Target{Pubkey: caller}) ||
			s.calls[0].m.ChatID != "g1" || s.calls[0].m.Content != "The conversation status has been updated" ||
			s.calls[0].m.CreatedAt < before || s.calls[0].m.CreatedAt > time.Now().Unix() {
			t.Fatalf("sent %+v", s.calls)
		}
	})
	t.Run("the caller's own pubkey in upper case and a device, together with notice", func(t *testing.T) {
		s := &fakeSender{}
		w := serve(t, s, `{"notice":{"type":"toast","title":"","content":"ok"},"chatMessage":{"chatId":"g1","content":"x","createdAt":1791172800,"targetPubkey":"`+
			strings.ToUpper(caller)+`","deviceId":"d1"}}`)
		if w.Body.String() != `{"code":0,"msg":"success","data":{},"notice":{"type":"toast","title":"","content":"ok"}}` ||
			w.Header().Get(HeaderChatMessage) != "offline" {
			t.Fatalf("got %s / %q", w.Body.String(), w.Header().Get(HeaderChatMessage))
		}
		want := sent{appnotice.Target{Pubkey: caller, DeviceID: "d1"}, appnotice.ChatMessage{ChatID: "g1", Content: "x", CreatedAt: 1791172800}}
		if len(s.calls) != 1 || s.calls[0] != want {
			t.Fatalf("sent %+v, want %+v", s.calls, want)
		}
	})
	// The recipient's app shows the notification as a server-authored system message, so a caller must not reach another user.
	for _, target := range []string{other, strings.ToUpper(other)} {
		t.Run("another user is refused and nothing is delivered: "+target[:4], func(t *testing.T) {
			s := &fakeSender{online: true}
			w := serve(t, s, `{"chatMessage":{"chatId":"`+caller+`","content":"x","targetPubkey":"`+target+`","deviceId":"d1"}}`)
			if !strings.HasPrefix(w.Body.String(), `{"code":8400,`) || !strings.Contains(w.Body.String(), "caller's own pubkey") ||
				len(s.calls) != 0 || w.Header().Get(HeaderChatMessage) != "" {
				t.Fatalf("got %s / sent %v / header %q", w.Body.String(), s.calls, w.Header().Get(HeaderChatMessage))
			}
		})
	}
	t.Run("no valid caller pubkey: refused", func(t *testing.T) {
		s := &fakeSender{}
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.POST("/debug/notice", Handler(s, Options{BadRequestCode: 8400}))
		req := httptest.NewRequest(http.MethodPost, "/debug/notice",
			strings.NewReader(`{"chatMessage":{"chatId":"g1","content":"x","targetPubkey":"`+other+`"}}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if !strings.HasPrefix(w.Body.String(), `{"code":8400,`) || len(s.calls) != 0 {
			t.Fatalf("got %s / sent %v", w.Body.String(), s.calls)
		}
	})
	t.Run("delivery failure only shows in the response header", func(t *testing.T) {
		w := serve(t, &fakeSender{err: errors.New("redis down")}, `{"code":1,"chatMessage":{"chatId":"g1","content":"x"}}`)
		if w.Body.String() != `{"code":1,"msg":"success","data":null}` || w.Header().Get(HeaderChatMessage) != "failed" {
			t.Fatalf("got %s / %q", w.Body.String(), w.Header().Get(HeaderChatMessage))
		}
	})
	for _, body := range []string{
		`{"chatMessage":{"content":"x"}}`,
		`{"chatMessage":{"chatId":"g1"}}`,
		`{"chatMessage":{"chatId":"g1","content":"x","createdAt":1791172800000}}`,
		`{"chatMessage":{"chatId":"g1","content":"x","targetPubkey":"abc"}}`,
		`{"chatMessage":{"chatId":"g1","content":"x","targetPubkey":"` + strings.Repeat("g", 64) + `"}}`,
	} {
		t.Run("invalid parameters are not delivered: "+body, func(t *testing.T) {
			s := &fakeSender{}
			w := serve(t, s, body)
			if !strings.HasPrefix(w.Body.String(), `{"code":8400,`) || len(s.calls) != 0 || w.Header().Get(HeaderChatMessage) != "" {
				t.Fatalf("got %s / sent %v", w.Body.String(), s.calls)
			}
		})
	}
}
