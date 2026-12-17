package i18n

import (
	"context"
	"strings"

	"github.com/MosaviOrg/Mosavi-Go-Common/apicontext"
)

// langCarrier is a local interface: any context exposing GetUserAgent() (e.g. *apicontext.ApiContext)
// can be passed as the ctx of T, which keeps i18n decoupled from gin / any concrete framework.
type langCarrier interface {
	GetUserAgent() apicontext.UserAgentInfo
}

// langFromContext takes the user language from ctx (UA.Language); when unavailable it returns an empty string and leaves it to defaultLang.
func langFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if c, ok := ctx.(langCarrier); ok {
		return c.GetUserAgent().Language
	}
	return ""
}

// normalizeLang normalizes the language tag of the app's UA to the bundle language enum
// (en / zh / zh-hk / ja / th / ms / ru).
//
// Rules (case-insensitive, based on the BCP-47 primary subtag):
//   - zh-Hans / zh-CN / zh        → zh
//   - zh-Hant / zh-HK / zh-TW/MO  → zh-hk
//   - ja / th / ms / ru / en      → same name
//   - empty / unrecognized        → "" (the caller falls back to defaultLang)
//
// source is the system language; it is only the end of the fallback chain and never a normalization target.
func normalizeLang(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "_", "-") // unify the separator (zh_Hant_HK → zh-hant-hk)

	// All regional variants of Traditional Chinese are unified to zh-hk
	switch s {
	case "zh-hant", "zh-hk", "zh-tw", "zh-mo", "zh-hant-hk", "zh-hant-tw", "zh-hant-mo":
		return "zh-hk"
	}

	base := s
	if i := strings.IndexAny(s, "-_"); i >= 0 {
		base = s[:i]
	}
	switch base {
	case "zh": // the remaining zh-* (including zh-Hans / zh-CN / zh-SG) map to Simplified
		return "zh"
	case "ja":
		return "ja"
	case "th":
		return "th"
	case "ms":
		return "ms"
	case "ru":
		return "ru"
	case "en":
		return "en"
	}
	return ""
}
