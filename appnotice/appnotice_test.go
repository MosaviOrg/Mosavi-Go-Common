package appnotice

import (
	"encoding/json"
	"testing"
)

func TestNoticeJSON(t *testing.T) {
	for _, tc := range []struct {
		name string
		n    *Notice
		want string
	}{
		{"toast", Toast("Operation completed"), `{"type":"toast","title":"","content":"Operation completed"}`},
		{"dialog", Dialog("Unable to join the call", "The call is full"), `{"type":"dialog","title":"Unable to join the call","content":"The call is full"}`},
		{"dialog keeps empty strings as is", Dialog("", " "), `{"type":"dialog","title":"","content":" "}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := json.Marshal(tc.n)
			if err != nil || string(b) != tc.want {
				t.Fatalf("got %s, %v; want %s", b, err, tc.want)
			}
		})
	}
}

func TestChatMessageJSON(t *testing.T) {
	b, err := json.Marshal(ChatMessage{ChatID: "g1", Content: "The conversation status has been updated", CreatedAt: 1791172800})
	want := `{"chatId":"g1","content":"The conversation status has been updated","createdAt":1791172800}`
	if err != nil || string(b) != want {
		t.Fatalf("got %s, %v; want %s", b, err, want)
	}
}

func TestChatMessageValidate(t *testing.T) {
	ok := ChatMessage{ChatID: "g1", Content: "x", CreatedAt: 1791172800}
	for _, tc := range []struct {
		name    string
		mutate  func(*ChatMessage)
		wantErr bool
	}{
		{"valid", func(*ChatMessage) {}, false},
		{"within the seconds upper bound", func(m *ChatMessage) { m.CreatedAt = maxUnixSeconds - 1 }, false},
		{"empty chatId", func(m *ChatMessage) { m.ChatID = "" }, true},
		{"empty content", func(m *ChatMessage) { m.Content = "" }, true},
		{"createdAt is 0", func(m *ChatMessage) { m.CreatedAt = 0 }, true},
		{"negative createdAt", func(m *ChatMessage) { m.CreatedAt = -1 }, true},
		{"createdAt passed in milliseconds by mistake", func(m *ChatMessage) { m.CreatedAt = 1791172800000 }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ok
			tc.mutate(&m)
			if err := m.Validate(); (err != nil) != tc.wantErr {
				t.Fatalf("Validate() = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
