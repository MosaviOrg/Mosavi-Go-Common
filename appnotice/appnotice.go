// Package appnotice is the common protocol for app notices and conversation notifications:
// the notice in API responses (Toast / Dialog), and the conversation notification chat-message-notification delivered over the long-lived connection.
// All text is the actual display text provided by the server, not a client-side i18n key.
package appnotice

import (
	"context"
	"errors"
	"fmt"
)

// Values of notice.type, case-sensitive; a notice whose type the client does not recognize is ignored entirely.
const (
	TypeToast  = "toast"
	TypeDialog = "dialog"
)

// Notice is a notice in an API response that the client should display; at most one per response, and both success and error responses may carry one.
// Title / Content may be empty strings (Toast does not use Title); the client displays the values as is.
type Notice struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// Toast constructs a Toast notice.
func Toast(content string) *Notice { return &Notice{Type: TypeToast, Content: content} }

// Dialog constructs a Dialog notice.
func Dialog(title, content string) *Notice {
	return &Notice{Type: TypeDialog, Title: title, Content: content}
}

// ChatMessageCategory is the long-lived-connection category of conversation notifications.
const ChatMessageCategory = "chat-message-notification"

// maxUnixSeconds is the upper bound of CreatedAt (around the year 5138); anything above it is treated as a millisecond value passed by mistake.
const maxUnixSeconds = 1e11

// ChatMessage is the data of a conversation notification: the client uses it to insert a local system message into the conversation identified by ChatID.
// It is delivered only to the target's connections that are online right now; notifications missed while disconnected are not re-sent.
type ChatMessage struct {
	ChatID    string `json:"chatId"`    // peer pubkey of a private chat / group ID / channel ID
	Content   string `json:"content"`   // message body, plain text
	CreatedAt int64  `json:"createdAt"` // server-side creation time, Unix seconds; the client uses it as the message time and sort key
}

// Validate checks what the protocol requires of the server: ChatID and Content are non-empty and CreatedAt is a valid Unix-seconds value.
func (m ChatMessage) Validate() error {
	switch {
	case m.ChatID == "":
		return errors.New("appnotice: chatId is required")
	case m.Content == "":
		return errors.New("appnotice: content is required")
	case m.CreatedAt <= 0 || m.CreatedAt >= maxUnixSeconds:
		return fmt.Errorf("appnotice: createdAt %d is not unix seconds", m.CreatedAt)
	}
	return nil
}

// Target is the recipient of a conversation notification. Empty DeviceID = all online devices of the user; non-empty = only that device (the client's Device-Id request header).
type Target struct {
	Pubkey   string
	DeviceID string
}

// Delivery is the result of one delivery. Online == false means the target has no online connection right now; the notification is not delivered and will not be re-sent.
type Delivery struct {
	Online bool
}

// Sender delivers a conversation notification to the target's online connections; it is implemented by each service's long-lived-connection push client (e.g. switchboard.Client).
type Sender interface {
	SendChatMessage(ctx context.Context, to Target, m ChatMessage) (Delivery, error)
}
