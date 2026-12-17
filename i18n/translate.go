package i18n

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// T renders the text for key in the user language taken from ctx.
//
//   - if ctx carries a UserAgent (e.g. *apicontext.ApiContext) its Language is used; otherwise defaultLang
//   - args are filled in according to the placeholder strategy (%s main path / %@ normalized / minimal local ICU)
//   - never panics and never returns empty: on a miss it falls back along the fallback chain and finally returns the key itself
func (c *Client) T(ctx context.Context, key string, args ...any) string {
	lang := normalizeLang(langFromContext(ctx))
	if lang == "" {
		lang = c.cfg.defaultLang
	}
	return c.render(lang, key, args)
}

// TLang renders in an explicitly specified language (push / background scenarios without a ctx).
func (c *Client) TLang(lang, key string, args ...any) string {
	n := normalizeLang(lang)
	if n == "" {
		n = c.cfg.defaultLang
	}
	return c.render(n, key, args)
}

// TOr is the same as T, but when the key is missing (no snapshot / no such key / no translation at all) it returns fallback instead of the key itself.
// Meant for the response layer: pass the original static Msg as fallback so that behavior stays the same as before when i18n is unavailable (backward compatible).
func (c *Client) TOr(ctx context.Context, key, fallback string, args ...any) string {
	lang := normalizeLang(langFromContext(ctx))
	if lang == "" {
		lang = c.cfg.defaultLang
	}
	if s, ok := c.tryRender(lang, key, args); ok {
		return s
	}
	return fallback
}

// render does the lookup (including the fallback chain) + placeholder interpolation; on a miss it returns the key itself.
func (c *Client) render(lang, key string, args []any) string {
	if s, ok := c.tryRender(lang, key, args); ok {
		return s
	}
	return key
}

// tryRender does lookup + interpolation; the bool tells whether a usable translation for the key was found in the snapshot.
func (c *Client) tryRender(lang, key string, args []any) (string, bool) {
	snap := c.snap.Load()
	if snap == nil {
		return "", false
	}
	entry := snap.entries[key]
	if entry == nil {
		return "", false
	}
	text, ok := c.lookup(entry, lang)
	if !ok {
		return "", false
	}
	if isICU(text) {
		return renderICU(text, args), true
	}
	return interpolate(text, args), true
}

// lookup takes the first non-empty translation in the order "target language → fallbackChain → source".
func (c *Client) lookup(entry map[string]string, lang string) (string, bool) {
	if v, ok := nonEmpty(entry, lang); ok {
		return v, true
	}
	for _, fb := range c.cfg.fallbackChain {
		if v, ok := nonEmpty(entry, fb); ok {
			return v, true
		}
	}
	return nonEmpty(entry, "source")
}

func nonEmpty(m map[string]string, k string) (string, bool) {
	if v, ok := m[k]; ok && v != "" {
		return v, true
	}
	return "", false
}

// interpolate handles the %s / %@ placeholders: with no args or no placeholders the text is returned as is;
// otherwise %@ is normalized to %s, args are all converted to strings, and fmt.Sprintf is applied.
func interpolate(text string, args []any) string {
	if len(args) == 0 || !strings.Contains(text, "%") {
		return text
	}
	t := strings.ReplaceAll(text, "%@", "%s")
	sargs := make([]any, len(args))
	for i, a := range args {
		sargs[i] = fmt.Sprint(a)
	}
	return fmt.Sprintf(t, sargs...)
}

// ===== Minimal local ICU handling =====

var (
	// Recognizes ICU MessageFormat (plural / select) syntax
	icuDetectRe = regexp.MustCompile(`\{\s*[A-Za-z0-9_]+\s*,\s*(?:plural|select|selectordinal)\b`)
	// Locates the start of the one / other branches (the branch body is extracted by brace matching)
	icuBranchRe = regexp.MustCompile(`\b(one|other)\s*\{`)
	// Named placeholders {var} nested inside a branch body
	icuVarRe = regexp.MustCompile(`\{[A-Za-z0-9_]+\}`)
)

// isICU reports whether the text is ICU MessageFormat (plural / select).
func isICU(s string) bool {
	return icuDetectRe.MatchString(s)
}

// renderICU is a minimal local renderer: it picks the one (=1) / other branch by args[0] and replaces # and {var}.
// It only distinguishes one and other and does not implement the full CLDR rules; when no branch matches the text is returned as is.
func renderICU(s string, args []any) string {
	var argStr string
	if len(args) > 0 {
		argStr = fmt.Sprint(args[0])
	}

	branches := parseICUBranches(s)
	var body string
	var ok bool
	if argStr == "1" {
		body, ok = branches["one"]
	}
	if !ok {
		body, ok = branches["other"]
	}
	if !ok {
		return s // no other branch / parse failure: degrade to returning the text as is
	}

	body = strings.ReplaceAll(body, "#", argStr)
	body = icuVarRe.ReplaceAllString(body, argStr)
	return body
}

// parseICUBranches extracts the one / other branch bodies (brace matching, nested {var} supported).
func parseICUBranches(s string) map[string]string {
	res := make(map[string]string, 2)
	for _, loc := range icuBranchRe.FindAllStringSubmatchIndex(s, -1) {
		name := s[loc[2]:loc[3]] // capture group: one | other
		open := loc[1] - 1       // the '{' at the end of the match
		if body, ok := matchBrace(s, open); ok {
			if _, exists := res[name]; !exists {
				res[name] = body
			}
		}
	}
	return res
}

// matchBrace matches braces starting at s[open] (which should be '{') and returns the inner text (without the outer braces).
func matchBrace(s string, open int) (string, bool) {
	if open < 0 || open >= len(s) || s[open] != '{' {
		return "", false
	}
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[open+1 : i], true
			}
		}
	}
	return "", false
}
