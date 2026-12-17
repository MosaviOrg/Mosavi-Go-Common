package transport

import (
	"errors"

	"github.com/MosaviOrg/Mosavi-Go-Common/encrypt"
)

// Session-level websocket link encryption: the AES session key
// is carried in the handshake (NIP44-sealed, see DecryptSessionKey), then
// every frame is AES-256-CBC with IV = key[:16], sent as raw binary (no
// base64, no wire envelope). This mirrors the existing HTTP API encryption
// convention; the Hybrid*/ByAes helpers in the encrypt package are bound to
// the base64 Wire struct for HTTP bodies and are deliberately not used.
// The frame format is legacy (key as IV, no MAC) and is kept only for
// compatibility with current clients: see the Deprecated notes below.

// AESKeyLen is the AES-256 session key length.
const AESKeyLen = 32

// aesIVLen is the CBC IV length (= AES block size); IV is key[:aesIVLen].
const aesIVLen = 16

// ErrBadKeyLen reports a session key that is not AESKeyLen bytes.
var ErrBadKeyLen = errors.New("transport: session key must be 32 bytes")

// DecryptSessionKey unseals the handshake-carried session key.
//
//	sealed      : the NIP44v2 payload string (e.g. an X-Content-ek header)
//	peerPubkey  : the peer's public key (hex)
//	selfPrivkey : this side's private key (hex)
//
// The returned key is used as the AES key directly (no further decoding).
func DecryptSessionKey(sealed, peerPubkey, selfPrivkey string) ([]byte, error) {
	key, err := encrypt.Nip44Decrypt(sealed, peerPubkey, selfPrivkey)
	if err != nil {
		return nil, err
	}
	if len(key) != AESKeyLen {
		return nil, ErrBadKeyLen
	}
	return key, nil
}

// DecryptFrame decrypts one inbound binary frame to the plaintext bytes.
// On error the caller must close the connection and must not send a
// distinguishing error to the peer (padding-oracle hardening).
//
// Deprecated: the link format reuses the session key as the CBC IV for
// every frame and carries no MAC (see EncryptFrame). It is kept unchanged
// because current clients speak exactly this format; this library has no
// replacement, and moving away needs a new link-protocol version agreed
// with the clients. See "Legacy AES-CBC helpers" in the README.
func DecryptFrame(ciphertext, key []byte) ([]byte, error) {
	if len(key) != AESKeyLen {
		return nil, ErrBadKeyLen
	}
	return encrypt.AesDecryptWithIV(ciphertext, key, key[:aesIVLen])
}

// EncryptFrame encrypts one outbound plaintext frame to the ciphertext
// bytes sent as a binary frame.
//
// Deprecated: the link format reuses the session key as the CBC IV for
// every frame and carries no MAC. Frames that start with the same bytes
// encrypt to the same leading blocks; anyone who sees the decryption of a
// frame they chose learns the first 16 bytes of the session key; and a
// frame can be altered without detection (only TLS protects it in
// transit). It is kept unchanged because current clients speak exactly
// this format (Writer uses it when Config.AESKey is set); this library has
// no replacement, and moving away needs a new link-protocol version agreed
// with the clients. See "Legacy AES-CBC helpers" in the README.
func EncryptFrame(plaintext, key []byte) ([]byte, error) {
	if len(key) != AESKeyLen {
		return nil, ErrBadKeyLen
	}
	return encrypt.AesEncryptWithIV(plaintext, key, key[:aesIVLen])
}
