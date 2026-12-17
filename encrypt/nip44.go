package encrypt

import (
	"encoding/hex"
	"errors"
	"math/big"

	"github.com/nbd-wtf/go-nostr/nip44"
)

// ErrConversationKey is returned when the NIP-44 conversation key cannot be derived (invalid public or private key).
// The underlying library error embeds the key material, so it is never returned or logged.
var ErrConversationKey = errors.New("nip44: cannot derive the conversation key (invalid public or private key)")

// ErrInvalidPrivateKey is returned by ValidatePrivateKey; it never contains the key.
var ErrInvalidPrivateKey = errors.New("encrypt: invalid private key (want 64 hex characters encoding a secp256k1 scalar in [1, n-1])")

// secp256k1Order is the order n of the secp256k1 group.
var secp256k1Order, _ = new(big.Int).SetString("fffffffffffffffffffffffffffffffebaaedce6af48a03bbfd25e8cd0364141", 16)

// ValidatePrivateKey reports whether sk is a usable secp256k1 private key in hex (64 hex characters, 0 < k < n).
// Use it to reject a misconfigured service key at startup instead of failing on every message.
func ValidatePrivateKey(sk string) error {
	b, err := hex.DecodeString(sk)
	if err != nil || len(b) != 32 {
		return ErrInvalidPrivateKey
	}
	if k := new(big.Int).SetBytes(b); k.Sign() == 0 || k.Cmp(secp256k1Order) >= 0 {
		return ErrInvalidPrivateKey
	}
	return nil
}

// Nip44Encrypt encrypts according to the NIP-44 specification
// It writes no log: failures are returned to the caller, which logs them where they are handled.
// content: the content to encrypt (byte slice)
// clientPubkeyHex: the client public key (hex string)
// serverPrivateKey: the server private key (hex string)
// Returns: the encrypted string
func Nip44Encrypt(content []byte, clientPubkeyHex string, serverPrivateKey string) (string, error) {
	sharedKey, err := nip44.GenerateConversationKey(clientPubkeyHex, serverPrivateKey)
	if err != nil {
		return "", ErrConversationKey
	}
	encryptedContent, err := nip44.Encrypt(string(content), sharedKey)
	if err != nil {
		return "", err
	}
	return encryptedContent, nil
}

// Nip44Decrypt decrypts according to the NIP-44 specification
// It writes no log: content usually comes from a client, so a failure is a client error that the caller handles
// (and logs at its own level).
// content: the encrypted content (string)
// clientPubkeyHex: the client public key (hex string)
// serverPrivateKey: the server private key (hex string)
// Returns: the decrypted byte slice
func Nip44Decrypt(content string, clientPubkeyHex string, serverPrivateKey string) ([]byte, error) {
	sharedKey, err := nip44.GenerateConversationKey(clientPubkeyHex, serverPrivateKey)
	if err != nil {
		return nil, ErrConversationKey
	}
	decryptedContent, err := nip44.Decrypt(content, sharedKey)
	if err != nil {
		return nil, err
	}
	return []byte(decryptedContent), nil
}
