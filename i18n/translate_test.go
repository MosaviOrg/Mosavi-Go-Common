package i18n

import (
	"context"
	"testing"

	"github.com/MosaviOrg/Mosavi-Go-Common/apicontext"
)

// newTestClient constructs a Client preloaded with the given entries (no network calls).
func newTestClient(entries map[string]map[string]string, opts ...Option) *Client {
	c := New(opts...)
	c.snap.Store(&snapshot{version: "test", entries: entries})
	return c
}

func ctxLang(lang string) context.Context {
	return apicontext.New().WithUserAgent(apicontext.UserAgentInfo{Language: lang})
}

func TestT_HitAndFallbackChain(t *testing.T) {
	c := newTestClient(map[string]map[string]string{
		"k_full": {"en": "Hello", "zh": "你好", "zh-hk": "你好嗎", "source": "Hello"},
		"k_en":   {"en": "OnlyEn", "source": "SRC"},
		"k_src":  {"source": "SRC only"},
	})

	// Target language hit
	if got := c.T(ctxLang("zh-Hans"), "k_full"); got != "你好" {
		t.Errorf("zh hit: got %q", got)
	}
	// Target missing → fallback chain en
	if got := c.T(ctxLang("th"), "k_en"); got != "OnlyEn" {
		t.Errorf("fallback en: got %q", got)
	}
	// Target + chain both missing → source
	if got := c.T(ctxLang("th"), "k_src"); got != "SRC only" {
		t.Errorf("fallback source: got %q", got)
	}
	// key does not exist → returns the key itself
	if got := c.T(ctxLang("zh"), "missing_key"); got != "missing_key" {
		t.Errorf("missing key: got %q", got)
	}
}

func TestT_DefaultLangAndTLang(t *testing.T) {
	c := newTestClient(map[string]map[string]string{
		"k": {"en": "E", "ja": "J"},
	}, WithDefaultLang("ja"))

	// ctx without UA → defaultLang=ja
	if got := c.T(context.Background(), "k"); got != "J" {
		t.Errorf("defaultLang ja: got %q", got)
	}
	// Unrecognized language → defaultLang
	if got := c.T(ctxLang("xx"), "k"); got != "J" {
		t.Errorf("unknown lang → default: got %q", got)
	}
	// TLang, explicit
	if got := c.TLang("en", "k"); got != "E" {
		t.Errorf("TLang en: got %q", got)
	}
	if got := c.TLang("", "k"); got != "J" {
		t.Errorf("TLang empty → default: got %q", got)
	}
}

func TestT_PlaceholderPercentS(t *testing.T) {
	c := newTestClient(map[string]map[string]string{
		"one_arg":  {"zh": "%s秒后将停止录音"},
		"two_args": {"zh": "频道成员上限为 %s 人，目前仅可添加 %s 人"},
		"static":   {"zh": "请稍后再试"},
	})

	if got := c.T(ctxLang("zh"), "one_arg", 10); got != "10秒后将停止录音" {
		t.Errorf("one_arg: got %q", got)
	}
	if got := c.T(ctxLang("zh"), "two_args", 500, 3); got != "频道成员上限为 500 人，目前仅可添加 3 人" {
		t.Errorf("two_args: got %q", got)
	}
	// Passing args to static text must not break it
	if got := c.T(ctxLang("zh"), "static", 1); got != "请稍后再试" {
		t.Errorf("static with args: got %q", got)
	}
	// Placeholder text without args is returned as is
	if got := c.T(ctxLang("zh"), "one_arg"); got != "%s秒后将停止录音" {
		t.Errorf("no args: got %q", got)
	}
}

func TestT_PlaceholderPercentAt(t *testing.T) {
	c := newTestClient(map[string]map[string]string{
		"ios": {"zh": "%@秒后将停止录音"},
	})
	if got := c.T(ctxLang("zh"), "ios", 10); got != "10秒后将停止录音" {
		t.Errorf("%%@ normalize: got %q", got)
	}
}

func TestT_ICU(t *testing.T) {
	c := newTestClient(map[string]map[string]string{
		"day":           {"en": "{count, plural, one {1 day} other {# days}}", "zh": "{count, plural, other {# 天}}"},
		"banner":        {"zh": "{count, plural, other {{count}条新消息}}"},
		"nootherbranch": {"en": "{count, plural, one {only one}}"},
	})

	// English singular takes the one branch
	if got := c.T(ctxLang("en"), "day", 1); got != "1 day" {
		t.Errorf("icu en one: got %q", got)
	}
	// English plural takes other + # replacement
	if got := c.T(ctxLang("en"), "day", 3); got != "3 days" {
		t.Errorf("icu en other: got %q", got)
	}
	// Chinese only has other; # is replaced
	if got := c.T(ctxLang("zh"), "day", 3); got != "3 天" {
		t.Errorf("icu zh other: got %q", got)
	}
	// Nested {count} replacement
	if got := c.T(ctxLang("zh"), "banner", 5); got != "5条新消息" {
		t.Errorf("icu var: got %q", got)
	}
	// Only a one branch, count != 1 and no other → returned as is
	raw := "{count, plural, one {only one}}"
	if got := c.T(ctxLang("en"), "nootherbranch", 3); got != raw {
		t.Errorf("icu no-other passthrough: got %q", got)
	}
}

func TestT_EmptySnapshot(t *testing.T) {
	c := New() // no snapshot
	if got := c.T(ctxLang("zh"), "any_key"); got != "any_key" {
		t.Errorf("empty snapshot: got %q", got)
	}
}

func TestT_EmptyStringTreatedAsMiss(t *testing.T) {
	c := newTestClient(map[string]map[string]string{
		"k": {"zh": "", "en": "En"},
	})
	// An empty zh string counts as a miss → fallback en
	if got := c.T(ctxLang("zh"), "k"); got != "En" {
		t.Errorf("empty string miss: got %q", got)
	}
}

var _ = apicontext.UserAgentInfo{}
