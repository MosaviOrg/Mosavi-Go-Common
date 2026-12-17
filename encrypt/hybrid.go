package encrypt

import (
	cryptoRand "crypto/rand"
	"encoding/base64"
	"errors"
	"io"
)

// HybridEncryptAES encrypts the body with EncryptionByAes and wraps the random key with NIP-44 into header.ek
// serverPrivateKey: the server private key (hex string)
func HybridEncryptAES(content []byte, clientPubkeyHex string, serverPrivateKey string) (Wire, error) {
	var out Wire

	// 1) Generate a new symmetric key for every message (32 raw bytes)
	keyBytes, err := genKey32Bytes()
	if err != nil {
		return out, err
	}

	// 2) Symmetric encryption
	keyBase64 := base64.StdEncoding.EncodeToString(keyBytes)
	ctWithIV, err := EncryptionByAes(content, keyBase64, "")
	if err != nil {
		return out, err
	}

	// 3) Wrap encryptionKey with NIP-44 → ek (using the raw bytes)
	ek, err := Nip44Encrypt(keyBytes, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		return out, err
	}

	// 4) Assemble the wire format: EncryptionByAes returns the base64 ciphertext without the IV
	// The IV is omitted during JSON serialization because of the omitempty tag
	out.Header.EK = ek
	out.Body.CT = ctWithIV
	out.Body.IV = ""

	return out, nil
}

// HybridDecryptAES recovers encryptionKey from header.ek and hands it to DecryptionByAes to open body.ct
// serverPrivateKey: the server private key (hex string)
func HybridDecryptAES(encryptKey, content string, clientPubkeyHex string, serverPrivateKey string) ([]byte, error) {
	// Basic checks
	if encryptKey == "" || content == "" {
		return nil, errors.New("missing ek or ct")
	}

	// 1) Recover the symmetric key
	key, err := Nip44Decrypt(encryptKey, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		return nil, err
	}

	// 2) The ct fragment was produced by EncryptionByAes, so pass it straight to DecryptionByAes
	plainStr, err := DecryptionByAes(content, base64.StdEncoding.EncodeToString(key), "")
	if err != nil {
		return nil, err
	}
	return plainStr, nil
}

// Generate a one-time symmetric key (32B) and return the raw bytes
func genKey32Bytes() ([]byte, error) {
	k := make([]byte, 32)
	_, err := io.ReadFull(cryptoRand.Reader, k)
	return k, err
}
