package validate

import (
	"errors"
	"testing"

	"github.com/MosaviOrg/Mosavi-Go-Common/apicontext"
	"github.com/MosaviOrg/Mosavi-Go-Common/xerror"
)

const (
	testPubkey = "test-pubkey-hex"
	testEK     = "test-ek-value"
)

// testUserAgents covers old, current, garbage and missing client versions: none of them may change how a request is treated.
var testUserAgents = []string{
	"Version/0.0.1 Build/1 OS/ios",
	"Version/1.0.0 Build/10 OS/android",
	"Version/9.9.9 Build/999 OS/ios",
	"Version/not-a-version OS/ios",
	"Version/ OS/ios",
	"okhttp/4.12.0",
	"",
}

// ============ ValidateRequest Tests ============

// TestValidateRequest_MissingUserAgent: missing UA (highest priority)
func TestValidateRequest_MissingUserAgent(t *testing.T) {
	cases := []struct {
		name   string
		pubkey string
	}{
		{"version empty and pubkey set", testPubkey},
		{"version empty and pubkey also empty", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateRequest("", c.pubkey)
			assertErrorCode(t, err, xerror.CodeDecryptRequestFailed)
		})
	}
}

// TestValidateRequest_MissingPubkey: missing Pubkey
func TestValidateRequest_MissingPubkey(t *testing.T) {
	cases := []struct {
		name    string
		version string
	}{
		{"old version, pubkey empty", "0.0.1"},
		{"current version, pubkey empty", "9.9.9"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateRequest(c.version, "")
			assertErrorCode(t, err, xerror.CodeMissingPubkey)
		})
	}
}

// TestValidateRequest_Pass: validation passes
func TestValidateRequest_Pass(t *testing.T) {
	cases := []struct {
		name    string
		version string
		pubkey  string
	}{
		{"old version", "0.0.1", testPubkey},
		{"current version", "9.9.9", testPubkey},
		{"unparsable version value (format only: present)", "not-a-version", testPubkey},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateRequest(c.version, c.pubkey)
			if err != nil {
				t.Errorf("want nil, got: %v", err)
			}
		})
	}
}

// ============ ValidateEncryption Tests ============

// TestValidateEncryption_MissingEncryptKey: a missing ek is always rejected. The client version is not an input,
// so old, current, garbage and missing versions all get this same strict rule.
func TestValidateEncryption_MissingEncryptKey(t *testing.T) {
	err := ValidateEncryption("")
	assertErrorCode(t, err, xerror.CodeDecryptRequestFailed)
	var xe *xerror.Error
	if errors.As(err, &xe) && xe.Msg != xerror.NewMissingEncryptKey().Msg {
		t.Errorf("message = %q, want the missing-ek message", xe.Msg)
	}
}

// TestValidateEncryption_Pass: a present ek passes
func TestValidateEncryption_Pass(t *testing.T) {
	if err := ValidateEncryption(testEK); err != nil {
		t.Errorf("want nil, got: %v", err)
	}
}

// TestValidateRequest_VersionValueIgnored: once a version is present, old, current and garbage values are treated the same
func TestValidateRequest_VersionValueIgnored(t *testing.T) {
	for _, ua := range testUserAgents {
		v := apicontext.ParseUserAgent(ua).Version
		if v == "" {
			continue // missing version: covered by TestValidateRequest_MissingUserAgent
		}
		if err := ValidateRequest(v, testPubkey); err != nil {
			t.Errorf("ua %q: want nil, got: %v", ua, err)
		}
		assertErrorCode(t, ValidateRequest(v, ""), xerror.CodeMissingPubkey)
	}
}

// assertErrorCode checks the returned error code
func assertErrorCode(t *testing.T, err error, expectedCode int) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, but got nil")
	}
	var xe *xerror.Error
	if !errors.As(err, &xe) {
		t.Fatalf("want *xerror.Error, got: %T", err)
	}
	if xe.Code != expectedCode {
		t.Errorf("want error code %d, got: %d", expectedCode, xe.Code)
	}
}
