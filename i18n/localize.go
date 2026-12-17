package i18n

import (
	"context"
	"errors"
)

// Keyed is the interface of errors that "carry an i18n key". Once each service's xerror.Error implements it,
// LocalizeError can render it into localized text by language (hooked in once at the response-layer choke point; call sites need no changes).
//
//   - I18nKey: the i18n key for this error (response code → key; the mapping is maintained by each service); an empty string means no localization
//   - I18nArgs: placeholder arguments (nil when there are none)
type Keyed interface {
	I18nKey() string
	I18nArgs() []any
}

// LocalizeError renders an error that implements Keyed in the language taken from ctx.
//
//   - the err chain contains a Keyed with a non-empty key that is found in the snapshot → returns the localized text
//   - otherwise returns fallback (pass the original static Msg so that behavior is unchanged when i18n is unavailable / there is no key)
//
// Typical usage (at the service's local response.Error choke point):
//
//	msg := i18nClient.LocalizeError(apiCtx, err, staticMsg)
func (c *Client) LocalizeError(ctx context.Context, err error, fallback string) string {
	var k Keyed
	if errors.As(err, &k) && k.I18nKey() != "" {
		return c.TOr(ctx, k.I18nKey(), fallback, k.I18nArgs()...)
	}
	return fallback
}
