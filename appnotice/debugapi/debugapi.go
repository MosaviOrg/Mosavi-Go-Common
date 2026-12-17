// Package debugapi is the debug endpoint for app notices and conversation notifications: with a single request the client can freely trigger an API response notice
// (notice is echoed as is) and a conversation notification (chatMessage is delivered through appnotice.Sender).
// The conversation notification is delivered only to the caller's own devices: the recipient's app shows it as a server-authored system message,
// so letting a caller pick another user would let anyone put fake system messages into other users' chats.
// This package does not check the environment or register routes: the integrating service decides the path and the environments where it is enabled; it must not be mounted in production.
package debugapi

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/MosaviOrg/Mosavi-Go-Common/apicontext"
	"github.com/MosaviOrg/Mosavi-Go-Common/appnotice"
	"github.com/MosaviOrg/Mosavi-Go-Common/log"
	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
	"github.com/gin-gonic/gin"
)

// HeaderChatMessage is the response header carrying the delivery result of the conversation notification; its value is online / offline / failed.
// The response body is determined entirely by the request, so the delivery result can only go into a header.
const HeaderChatMessage = "X-Debug-Chat-Message"

// Options holds what differs between integrating services.
type Options struct {
	// BadRequestCode is the business code returned for invalid request parameters (each service has its own code range).
	BadRequestCode int
}

// request keeps data / notice as raw JSON so that "not sent" and "null" can be told apart.
type request struct {
	Code        *int            `json:"code"`
	Msg         *string         `json:"msg"`
	Data        json.RawMessage `json:"data"`
	Notice      json.RawMessage `json:"notice"`
	ChatMessage *chatMessage    `json:"chatMessage"`
}

type chatMessage struct {
	appnotice.ChatMessage
	TargetPubkey string `json:"targetPubkey"`
	DeviceID     string `json:"deviceId"`
}

type response struct {
	Code   int             `json:"code"`
	Msg    string          `json:"msg"`
	Data   json.RawMessage `json:"data"`
	Notice json.RawMessage `json:"notice,omitempty"`
}

// Handler returns the handler of the debug endpoint. Every field of the request body is optional:
//
//	{
//	  "code": 0, "msg": "success", "data": {},
//	  "notice": {"type": "toast", "title": "", "content": "Request submitted"},
//	  "chatMessage": {"chatId": "...", "content": "...", "createdAt": 1791172800,
//	                  "targetPubkey": "...", "deviceId": "..."}
//	}
//
// Processing rules:
//   - code / msg default to 0 / "success"; when data is omitted, a success response has {} and an error response has null.
//   - notice is echoed as is without validation: the field is absent from the response when not sent, and null when null is sent.
//   - when chatMessage is present the conversation notification is delivered first, always to the caller (the Pubkey request header):
//     targetPubkey may be omitted, and when it is sent it must name the caller (any letter case); any other user is refused.
//     An empty deviceId sends to all online devices of the caller, and createdAt defaults to the current time; the result is written to the response header HeaderChatMessage.
//   - when the request body or chatMessage is invalid (including a targetPubkey other than the caller), opts.BadRequestCode is returned and nothing is delivered.
func Handler(sender appnotice.Sender, opts Options) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req request
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusOK, response{Code: opts.BadRequestCode, Msg: "invalid request body: " + err.Error()})
			return
		}
		if req.ChatMessage != nil {
			if msg := sendChatMessage(c, sender, *req.ChatMessage); msg != "" {
				c.JSON(http.StatusOK, response{Code: opts.BadRequestCode, Msg: msg})
				return
			}
		}
		resp := response{Msg: "success", Data: req.Data, Notice: req.Notice}
		if req.Code != nil {
			resp.Code = *req.Code
		}
		if req.Msg != nil {
			resp.Msg = *req.Msg
		}
		if resp.Data == nil && resp.Code == 0 {
			resp.Data = json.RawMessage(`{}`)
		}
		c.JSON(http.StatusOK, resp)
	}
}

// sendChatMessage delivers the conversation notification and writes the result header; a non-empty return value means invalid parameters (nothing delivered).
func sendChatMessage(c *gin.Context, sender appnotice.Sender, m chatMessage) string {
	actx := apicontext.FromRequest(c.Request)
	caller := strings.ToLower(actx.Pubkey)
	if _, err := hex.DecodeString(caller); err != nil || len(caller) != 64 {
		return "the Pubkey request header must be 64 hex characters"
	}
	if m.TargetPubkey != "" && !strings.EqualFold(m.TargetPubkey, caller) {
		return "chatMessage.targetPubkey must be the caller's own pubkey (or omitted)"
	}
	to := appnotice.Target{Pubkey: caller, DeviceID: m.DeviceID}
	if m.CreatedAt == 0 {
		m.CreatedAt = time.Now().Unix()
	}
	if err := m.ChatMessage.Validate(); err != nil {
		return err.Error()
	}

	d, err := sender.SendChatMessage(actx, to, m.ChatMessage)
	result := "offline"
	if err != nil {
		result = "failed"
	} else if d.Online {
		result = "online"
	}
	c.Header(HeaderChatMessage, result)

	// The body may contain user information, so it is not logged.
	l := log.WithTraceIds(actx.TraceId, actx.RootTraceId).WithFields(
		log.String("targetPubkey", logmask.Pubkey(to.Pubkey)), log.String("deviceId", logmask.Pubkey(to.DeviceID)),
		log.String("chatId", m.ChatID), log.String("result", result))
	if err != nil {
		l.WithError(err).Warn("debugapi: send chat message failed")
	} else {
		l.Info("debugapi: chat message sent")
	}
	return ""
}
