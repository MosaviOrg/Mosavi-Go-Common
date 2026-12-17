package i18n

import (
	"context"
	"errors"
	"testing"
)

func TestTOr(t *testing.T) {
	c := newTestClient(map[string]map[string]string{
		"k": {"zh": "你好", "en": "Hi"},
	})
	// Hit → rendered
	if got := c.TOr(ctxLang("zh"), "k", "fallback"); got != "你好" {
		t.Errorf("hit: got %q", got)
	}
	// key does not exist → fallback (the key itself is not returned)
	if got := c.TOr(ctxLang("zh"), "missing", "fallback"); got != "fallback" {
		t.Errorf("miss → fallback: got %q", got)
	}
	// Empty snapshot → fallback
	empty := New()
	if got := empty.TOr(ctxLang("zh"), "k", "fallback"); got != "fallback" {
		t.Errorf("empty snapshot → fallback: got %q", got)
	}
}

// keyedError simulates a service-side xerror.Error that implements Keyed
type keyedError struct {
	code int
	msg  string
	key  string
	args []any
}

func (e *keyedError) Error() string   { return e.msg }
func (e *keyedError) I18nKey() string { return e.key }
func (e *keyedError) I18nArgs() []any { return e.args }

func TestLocalizeError(t *testing.T) {
	c := newTestClient(map[string]map[string]string{
		"group_error_no_permission_toast": {"zh": "您无权限发起此操作", "en": "No permission"},
		"limit":                           {"zh": "上限为 %s 人"},
	})

	// Keyed error hit → localized
	err := &keyedError{code: 7604, msg: "insufficient permission", key: "group_error_no_permission_toast"}
	if got := c.LocalizeError(ctxLang("zh"), err, err.msg); got != "您无权限发起此操作" {
		t.Errorf("keyed localize: got %q", got)
	}
	// English
	if got := c.LocalizeError(ctxLang("en"), err, err.msg); got != "No permission" {
		t.Errorf("keyed localize en: got %q", got)
	}
	// With arguments
	errArgs := &keyedError{code: 7622, msg: "not enough remaining member slots", key: "limit", args: []any{500}}
	if got := c.LocalizeError(ctxLang("zh"), errArgs, errArgs.msg); got != "上限为 500 人" {
		t.Errorf("keyed args: got %q", got)
	}

	// key missed → falls back to the static Msg (backward compatible)
	errMiss := &keyedError{code: 9999, msg: "original text", key: "no_such_key"}
	if got := c.LocalizeError(ctxLang("zh"), errMiss, errMiss.msg); got != "original text" {
		t.Errorf("miss → fallback: got %q", got)
	}

	// Empty key → fallback
	errNoKey := &keyedError{code: 1, msg: "static", key: ""}
	if got := c.LocalizeError(ctxLang("zh"), errNoKey, errNoKey.msg); got != "static" {
		t.Errorf("empty key → fallback: got %q", got)
	}

	// Non-Keyed error → fallback
	plain := errors.New("plain")
	if got := c.LocalizeError(ctxLang("zh"), plain, "fallback"); got != "fallback" {
		t.Errorf("non-keyed → fallback: got %q", got)
	}
}

// Make sure the context package is referenced (used by the TOr signature)
var _ = context.Background
