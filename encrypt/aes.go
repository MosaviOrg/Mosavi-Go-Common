package encrypt

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/crypto/hkdf"
)

// pkcs7Padding applies padding
func pkcs7Padding(data []byte, blockSize int) []byte {
	// Work out how many bytes are missing: at least 1, at most blockSize
	padding := blockSize - len(data)%blockSize
	// Fill up the missing bytes by repeating the slice []byte{byte(padding)} padding times
	padText := bytes.Repeat([]byte{byte(padding)}, padding)
	return append(data, padText...)
}

// pkcs7UnPadding is the inverse of padding
func pkcs7UnPadding(data []byte) ([]byte, error) {
	length := len(data)
	if length == 0 {
		return nil, errors.New("invalid encrypted string")
	}
	// Get the padding length
	unPadding := int(data[length-1])
	// Validate the padding length range: > 0, <= plaintext length, <= block size
	if unPadding <= 0 || unPadding > length || unPadding > aes.BlockSize {
		return nil, errors.New("invalid encrypted string")
	}
	// Check that all padding bytes are identical
	for i := 0; i < unPadding; i++ {
		if data[length-1-i] != byte(unPadding) {
			return nil, errors.New("invalid encrypted string")
		}
	}
	return data[:(length - unPadding)], nil
}

// AesEncrypt encrypts data with AES-CBC and PKCS#7 padding, using the first 16 bytes of key as the IV.
//
// Deprecated: the key doubles as the IV and there is no MAC. Every message under one key gets the same
// IV, so equal plaintext prefixes give equal ciphertext prefixes; anyone who sees the decryption of a
// ciphertext they chose recovers the first 16 bytes of the key (the whole key for AES-128); and the
// ciphertext can be altered without detection. Nothing in this library calls it. For new code use
// Nip44Encrypt / Nip44Decrypt (authenticated) when both sides hold secp256k1 keys, or an AEAD such as
// AES-GCM from crypto/cipher for a shared symmetric key. See "Legacy AES-CBC helpers" in the README.
func AesEncrypt(data []byte, key []byte) ([]byte, error) {
	// Create the cipher instance
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	// Get the cipher block size
	blockSize := block.BlockSize()
	// Pad
	encryptBytes := pkcs7Padding(data, blockSize)
	// Allocate the slice that receives the encrypted data
	crypted := make([]byte, len(encryptBytes))
	// Use CBC encryption mode
	blockMode := cipher.NewCBCEncrypter(block, key[:blockSize])
	// Encrypt
	blockMode.CryptBlocks(crypted, encryptBytes)
	return crypted, nil
}

// AesDecrypt reverses AesEncrypt (AES-CBC, PKCS#7 padding, IV = the first 16 bytes of key).
//
// Deprecated: same weaknesses as AesEncrypt (key as IV, no MAC). Without a MAC the padding check is the
// only integrity check, and a caller that lets the peer tell padding errors apart from other failures
// gives it a padding oracle. Nothing in this library calls it. For new code use Nip44Decrypt
// (authenticated) or an AEAD such as AES-GCM from crypto/cipher. See "Legacy AES-CBC helpers" in the README.
func AesDecrypt(data []byte, key []byte) ([]byte, error) {
	// Create the instance
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	// Get the block size
	blockSize := block.BlockSize()
	// Check that the data length is a multiple of the block size
	if len(data)%blockSize != 0 {
		return nil, errors.New("invalid encrypted string")
	}
	// Use CBC
	blockMode := cipher.NewCBCDecrypter(block, key[:blockSize])
	// Allocate the slice that receives the decrypted data
	crypted := make([]byte, len(data))
	// Decrypt
	blockMode.CryptBlocks(crypted, data)
	// Remove the padding
	crypted, err = pkcs7UnPadding(crypted)
	if err != nil {
		return nil, err
	}
	return crypted, nil
}

// AesEncryptWithIV encrypts and supports a non-fixed IV
func AesEncryptWithIV(data []byte, key []byte, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	blockSize := block.BlockSize()
	if len(iv) != blockSize {
		return nil, errors.New("invalid IV length")
	}
	encryptBytes := pkcs7Padding(data, blockSize)
	crypted := make([]byte, len(encryptBytes))
	blockMode := cipher.NewCBCEncrypter(block, iv)
	blockMode.CryptBlocks(crypted, encryptBytes)
	return crypted, nil
}

// AesDecryptWithIV decrypts and supports a non-fixed IV
func AesDecryptWithIV(data []byte, key []byte, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	blockSize := block.BlockSize()
	if len(iv) != blockSize {
		return nil, errors.New("invalid IV length")
	}
	// Check that the data length is a multiple of the block size
	if len(data)%blockSize != 0 {
		return nil, errors.New("invalid encrypted string")
	}
	decrypted := make([]byte, len(data))
	blockMode := cipher.NewCBCDecrypter(block, iv)
	blockMode.CryptBlocks(decrypted, data)
	return pkcs7UnPadding(decrypted)
}

func PadBase64String(encoded string, length int) (string, error) {
	// Strip the existing padding characters
	encoded = strings.TrimRight(encoded, "=")

	// Compute the padding length needed
	padding := length - len(encoded)
	if padding < 0 {
		return "", errors.New("target length is less than the original encoded string length")
	}

	// Pad with equals signs
	paddedEncoded := encoded + strings.Repeat("=", padding)
	return paddedEncoded, nil
}

// EncryptionByAes encrypts data with AES-CBC under the base64 key and returns the base64 ciphertext.
// An empty ivBase64 means IV = the first 16 bytes of the key: HybridEncryptAES relies on that (it uses a
// fresh random key for every message, so the IV is never reused); there is no MAC. See "Legacy AES-CBC
// helpers" in the README.
func EncryptionByAes(data []byte, encryptionKey string, ivBase64 string) (string, error) {
	key, err := base64.StdEncoding.DecodeString(encryptionKey)
	if err != nil {
		return "", err
	}
	blockSize := aes.BlockSize
	var iv []byte
	if ivBase64 != "" {
		iv, err = base64.StdEncoding.DecodeString(ivBase64)
		if err != nil {
			return "", err
		}
	} else {
		iv = key[:blockSize]
	}
	encrypted, err := AesEncryptWithIV(data, key, iv)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(encrypted), nil
}

// DecryptionByAes reverses EncryptionByAes (an empty ivBase64 means IV = the first 16 bytes of the key).
func DecryptionByAes(data string, encryptionKey string, ivBase64 string) ([]byte, error) {
	encryptedData, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(encryptionKey)
	if err != nil {
		return nil, err
	}
	blockSize := aes.BlockSize
	var iv []byte
	if ivBase64 != "" {
		iv, err = base64.StdEncoding.DecodeString(ivBase64)
		if err != nil {
			return nil, err
		}
	} else {
		iv = key[:blockSize]
	}
	return AesDecryptWithIV(encryptedData, key, iv)
}

// DeriveKey derives a key from secret, info, and path using HKDF-SHA256
// Note: secret must be high-entropy key material (at least 32 bytes of random data)
// Using user passwords or low-entropy data as secret is not recommended
func DeriveKey(secret, info, path string) ([]byte, error) {
	// Derive the key with HKDF-SHA256, which is safer than plain SHA-256
	// salt is info and context is path, so that different contexts use different keys
	h := hkdf.New(sha256.New, []byte(secret), []byte(info), []byte(path))
	key := make([]byte, 32)
	if _, err := io.ReadFull(h, key); err != nil {
		return nil, err
	}

	return key, nil
}

// AESEncryptExt encrypts text using the derived key and returns the base64 encoded ciphertext and IV
func AESEncryptExt(key []byte, text string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	// Generate a new IV
	iv := make([]byte, aes.BlockSize)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", err
	}

	// Pad the text
	padding := aes.BlockSize - len(text)%aes.BlockSize
	padtext := append([]byte(text), bytes.Repeat([]byte{byte(padding)}, padding)...)

	ciphertext := make([]byte, len(padtext))
	mode := cipher.NewCBCEncrypter(block, iv)
	mode.CryptBlocks(ciphertext, padtext)

	// Return the base64 encoded ciphertext and IV
	return fmt.Sprintf("%s?iv=%s", base64.StdEncoding.EncodeToString(ciphertext), base64.StdEncoding.EncodeToString(iv)), nil
}

// AESDecryptExt decrypts the base64 encoded ciphertext and IV using the derived key
func AESDecryptExt(key []byte, data string) (string, error) {
	parts := strings.Split(data, "?iv=")
	if len(parts) != 2 {
		return "", errors.New("invalid data format")
	}

	ciphertext, err := base64.StdEncoding.DecodeString(parts[0])
	if err != nil {
		return "", err
	}

	iv, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}

	// Check the IV length
	if len(iv) != aes.BlockSize {
		return "", errors.New("invalid IV length")
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	if len(ciphertext) < aes.BlockSize {
		return "", errors.New("ciphertext too short")
	}

	if len(ciphertext)%aes.BlockSize != 0 {
		return "", errors.New("ciphertext is not a multiple of the block size")
	}

	mode := cipher.NewCBCDecrypter(block, iv)
	mode.CryptBlocks(ciphertext, ciphertext)

	// Remove padding
	padding := int(ciphertext[len(ciphertext)-1])
	if padding > aes.BlockSize || padding == 0 {
		return "", errors.New("invalid padding")
	}
	plaintext := ciphertext[:len(ciphertext)-padding]

	return string(plaintext), nil
}

func AesEncryptWithDk(data []byte, encryptKey string, encryptInfo string, path string) (string, error) {
	// Encrypt the response data
	key, err := DeriveKey(encryptKey, encryptInfo, path)
	if err != nil {
		return "", err
	}
	encryptData, err := AESEncryptExt(key, string(data))
	if err != nil {
		return "", err
	}

	return encryptData, nil
}

func AesDecryptWithDk(data string, encryptKey string, encryptInfo string, path string) (string, error) {
	// Encrypt the response data
	key, err := DeriveKey(encryptKey, encryptInfo, path)
	if err != nil {
		return "", err
	}
	decryptData, err := AESDecryptExt(key, data)
	if err != nil {
		return "", err
	}

	return decryptData, nil
}
