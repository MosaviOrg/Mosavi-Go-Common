package encrypt

import (
	"errors"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// newTestKeyPair returns a secp256k1 key pair generated for this test run, so that no key material is committed.
// The tests of this package (hybrid_test.go, nip44_test.go, key_test.go) use it for every key they need.
func newTestKeyPair(t *testing.T) (sk, pk string) {
	t.Helper()
	sk = nostr.GeneratePrivateKey()
	pk, err := nostr.GetPublicKey(sk)
	if err != nil {
		t.Fatalf("derive the test public key: %v", err)
	}
	return sk, pk
}

func TestValidatePrivateKey(t *testing.T) {
	valid, _ := newTestKeyPair(t)
	for _, sk := range []string{
		valid,
		strings.ToUpper(valid),
		strings.Repeat("0", 63) + "1", // 1
		"fffffffffffffffffffffffffffffffebaaedce6af48a03bbfd25e8cd0364140", // n-1
	} {
		if err := ValidatePrivateKey(sk); err != nil {
			t.Errorf("ValidatePrivateKey(%s...) = %v, want nil", sk[:4], err)
		}
	}
	for name, sk := range map[string]string{
		"empty":   "",
		"zero":    strings.Repeat("0", 64),
		"order n": "fffffffffffffffffffffffffffffffebaaedce6af48a03bbfd25e8cd0364141",
		"above n": strings.Repeat("f", 64),
		"short":   valid[:62],
		"long":    valid + "00",
		"odd":     valid[:63],
		"not hex": "z" + valid[1:],
		"bech32":  "nsec1" + valid[:59],
	} {
		err := ValidatePrivateKey(sk)
		if !errors.Is(err, ErrInvalidPrivateKey) {
			t.Errorf("%s: err = %v, want ErrInvalidPrivateKey", name, err)
		}
		if sk != "" && err != nil && strings.Contains(err.Error(), sk) {
			t.Errorf("%s: error message contains the key", name)
		}
	}
}

// The NIP-44 library embeds the keys in its errors; the wrappers must not pass them on.
func TestNip44KeyErrorsCarryNoKeyMaterial(t *testing.T) {
	sk, _ := newTestKeyPair(t)
	_, pub := newTestKeyPair(t)
	badSK, badPub := strings.Repeat("f", 64), strings.Repeat("f", 64)
	for name, call := range map[string]func() error{
		"encrypt bad sk":  func() error { _, err := Nip44Encrypt([]byte("x"), pub, badSK); return err },
		"encrypt bad pub": func() error { _, err := Nip44Encrypt([]byte("x"), badPub, sk); return err },
		"decrypt bad sk":  func() error { _, err := Nip44Decrypt("x", pub, badSK); return err },
		"hybrid bad pub":  func() error { _, err := HybridEncryptAES([]byte("x"), badPub, sk); return err },
	} {
		err := call()
		if !errors.Is(err, ErrConversationKey) {
			t.Errorf("%s: err = %v, want ErrConversationKey", name, err)
			continue
		}
		if strings.Contains(err.Error(), strings.Repeat("f", 16)) || strings.Contains(err.Error(), sk[:16]) {
			t.Errorf("%s: error carries key material: %v", name, err)
		}
	}
}
