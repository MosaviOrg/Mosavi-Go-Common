package logmask

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// urlInText matches a URL written into an error text ("scheme://..." up to a space or a quote). Libraries often build
// errors with fmt.Errorf("... %s ...", url) instead of a *url.Error, so the text itself is searched.
var urlInText = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.\-]*://[^\s"'<>` + "`" + `]+`)

// Error returns the text of err with the parts that must not reach a log removed:
//   - every URL in the text ("scheme://...", including the URL of a *url.Error) is cut to its scheme and host: user
//     info, path, query and fragment may carry a token, a password, a presigned signature or a credential path;
//   - the local and remote addresses of a *net.OpError and the server address of a *net.DNSError are replaced with
//     "<addr>".
//
// Use it whenever an error from an HTTP client, a database driver, a relay or a socket is written to a log. A nil err
// gives "".
func Error(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) && ue.URL != "" {
		s = strings.ReplaceAll(s, ue.URL, URL(ue.URL))
	}
	s = Text(s)
	var oe *net.OpError
	if errors.As(err, &oe) {
		s = replaceAddr(s, oe.Source)
		s = replaceAddr(s, oe.Addr)
	}
	var de *net.DNSError
	if errors.As(err, &de) && de.Server != "" {
		s = strings.ReplaceAll(s, de.Server, "<addr>")
	}
	return s
}

func replaceAddr(s string, a net.Addr) string {
	if a == nil {
		return s
	}
	as := a.String()
	if as == "" || as == "<nil>" {
		return s
	}
	return strings.ReplaceAll(s, as, "<addr>")
}

// Text returns s with every URL in it ("scheme://...") cut to its scheme and host (see URL). Punctuation that ends a
// sentence or a list right after the URL (".,;:)]}") is kept outside it.
func Text(s string) string {
	return urlInText.ReplaceAllStringFunc(s, func(m string) string {
		core := strings.TrimRight(m, ".,;:)]}")
		return URL(core) + m[len(core):]
	})
}

// URL returns only the scheme and host of raw ("https://example.com"): user info, path, query and fragment are
// dropped, since any of them may act as a credential. Anything that does not parse as an absolute URL gives "<url>".
func URL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "<url>"
	}
	return u.Scheme + "://" + u.Host
}

// Body returns what of an HTTP response body may appear in a log or an error: the body itself when it is a short
// lowercase error code (letters and underscores, at most 48 characters, as Slack answers), otherwise only its size
// ("<N-byte body>").
func Body(b []byte) string {
	s := strings.TrimSpace(string(b))
	if isCode(s) {
		return s
	}
	return fmt.Sprintf("<%d-byte body>", len(b))
}

func isCode(s string) bool {
	if s == "" || len(s) > 48 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if (s[i] < 'a' || s[i] > 'z') && s[i] != '_' {
			return false
		}
	}
	return true
}
