package i18n

import (
	"context"
	"testing"

	"github.com/MosaviOrg/Mosavi-Go-Common/apicontext"
)

func TestNormalizeLang(t *testing.T) {
	cases := map[string]string{
		"zh-Hans":    "zh",
		"zh-CN":      "zh",
		"zh":         "zh",
		"zh-Hant":    "zh-hk",
		"zh-HK":      "zh-hk",
		"zh-TW":      "zh-hk",
		"zh-MO":      "zh-hk",
		"ja":         "ja",
		"ja-JP":      "ja",
		"th":         "th",
		"th-TH":      "th",
		"ms":         "ms",
		"ms-MY":      "ms",
		"ru":         "ru",
		"ru-RU":      "ru",
		"en":         "en",
		"en-US":      "en",
		"EN":         "en",
		"  ja  ":     "ja",
		"":           "",
		"fr":         "", // unrecognized
		"klingon":    "",
		"zh_Hant_HK": "zh-hk",
	}
	for in, want := range cases {
		if got := normalizeLang(in); got != want {
			t.Errorf("normalizeLang(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestLangFromContext(t *testing.T) {
	// Plain ctx without a UA
	if got := langFromContext(context.Background()); got != "" {
		t.Errorf("plain ctx: got %q; want empty", got)
	}
	// nil ctx
	if got := langFromContext(nil); got != "" {
		t.Errorf("nil ctx: got %q; want empty", got)
	}
	// ApiContext carrying a UA
	apiCtx := apicontext.New().WithUserAgent(apicontext.UserAgentInfo{Language: "zh-Hant"})
	if got := langFromContext(apiCtx); got != "zh-Hant" {
		t.Errorf("apiCtx: got %q; want zh-Hant", got)
	}
}
