package transport

import (
	"bytes"
	"encoding/hex"
	"testing"

	commonEncrypt "github.com/MosaviOrg/Mosavi-Go-Common/encrypt"
)

// Fixed secp256k1 key pairs (reproducible, not random). botPub derives from
// botPriv. The client seals the key with (userPriv, botPub); the server
// unseals with (botPriv, userPub).
const (
	testUserPriv = "0000000000000000000000000000000000000000000000000000000000000001"
	testUserPub  = "79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798"
	testBotPriv  = "0000000000000000000000000000000000000000000000000000000000000002"
	testBotPub   = "c6047f9441ed7d6d3045406e95c07cd85c778e4b8cef3ca7abac09b95c709ee5"
)

// makeSessionKey returns a deterministic 32-byte AES key (0x00..0x1f).
func makeSessionKey() []byte {
	k := make([]byte, AESKeyLen)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

// clientEncryptEK plays the client: seal the raw 32-byte key with
// NIP44v2(userPriv, botPub). Uses the same underlying library as the
// server-side Nip44Decrypt, proving cross-direction interop.
func clientEncryptEK(t *testing.T, key []byte) string {
	t.Helper()
	ek, err := commonEncrypt.Nip44Encrypt(key, testBotPub, testUserPriv)
	if err != nil {
		t.Fatalf("client Nip44Encrypt: %v", err)
	}
	return ek
}

// TestDecryptSessionKey: unsealing the handshake payload yields the raw
// 32-byte key (matches the client encryptWithBytes semantics).
func TestDecryptSessionKey(t *testing.T) {
	key := makeSessionKey()
	ek := clientEncryptEK(t, key)

	got, err := DecryptSessionKey(ek, testUserPub, testBotPriv)
	if err != nil {
		t.Fatalf("decryptSessionKey: %v", err)
	}
	if !bytes.Equal(got, key) {
		t.Fatalf("session key mismatch\n got=%s\nwant=%s", hex.EncodeToString(got), hex.EncodeToString(key))
	}
}

// TestDecryptSessionKey_BadLen: a sealed plaintext that is not 32 bytes is
// rejected (guards against misconfigured key length).
func TestDecryptSessionKey_BadLen(t *testing.T) {
	ek, err := commonEncrypt.Nip44Encrypt([]byte("short-key"), testBotPub, testUserPriv)
	if err != nil {
		t.Fatalf("Nip44Encrypt: %v", err)
	}
	if _, err := DecryptSessionKey(ek, testUserPub, testBotPriv); err != ErrBadKeyLen {
		t.Fatalf("expected ErrBadKeyLen, got %v", err)
	}
}

// TestDecryptSessionKey_Corrupt: corrupt payloads fail (NIP44 carries a MAC).
func TestDecryptSessionKey_Corrupt(t *testing.T) {
	if _, err := DecryptSessionKey("not-a-valid-nip44-payload", testUserPub, testBotPriv); err == nil {
		t.Fatal("expected error on corrupt ek, got nil")
	}
}

// TestFrameRoundTrip: plaintext → EncryptFrame → DecryptFrame → original.
// IV = key[:16], raw bytes, no base64 (matches the client AES-256-CBC).
func TestFrameRoundTrip(t *testing.T) {
	key := makeSessionKey()
	cases := []string{
		`["REQ","sub1",{"kinds":[1]}]`,
		`{"category":"chat-call","data":{"x":1}}`,
		"",                         // empty plaintext
		"a",                        // 1 byte, full-block padding
		string(make([]byte, 4096)), // large frame
	}
	for _, plain := range cases {
		ct, err := EncryptFrame([]byte(plain), key)
		if err != nil {
			t.Fatalf("EncryptFrame(%q): %v", plain, err)
		}
		// Ciphertext length must be a multiple of the CBC block size.
		if len(ct)%aesIVLen != 0 {
			t.Fatalf("ciphertext len %d not multiple of %d", len(ct), aesIVLen)
		}
		got, err := DecryptFrame(ct, key)
		if err != nil {
			t.Fatalf("decryptFrame: %v", err)
		}
		if string(got) != plain {
			t.Fatalf("roundtrip mismatch: got %q want %q", got, plain)
		}
	}
}

// TestDecryptFrame_BadLen: non-block-aligned ciphertext fails.
func TestDecryptFrame_BadLen(t *testing.T) {
	key := makeSessionKey()
	if _, err := DecryptFrame([]byte("123"), key); err == nil {
		t.Fatal("expected error on non-block-aligned ciphertext, got nil")
	}
}

// TestFrameIVIsKeyPrefix pins the client-facing contract "IV = key[:16]":
// encrypting via the explicit-IV helper must match EncryptFrame.
func TestFrameIVIsKeyPrefix(t *testing.T) {
	key := makeSessionKey()
	plain := []byte(`["EVENT","s",{}]`)

	viaHelper, err := EncryptFrame(plain, key)
	if err != nil {
		t.Fatalf("encryptFrame: %v", err)
	}
	viaExplicit, err := commonEncrypt.AesEncryptWithIV(plain, key, key[:aesIVLen])
	if err != nil {
		t.Fatalf("AesEncryptWithIV: %v", err)
	}
	if !bytes.Equal(viaHelper, viaExplicit) {
		t.Fatal("encryptFrame IV must be key[:16]")
	}
}
