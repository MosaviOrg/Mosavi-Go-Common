package encrypt

import (
	"crypto/aes"
	"crypto/rand"
	"encoding/base64"
	"io"
	"testing"
)

// TestAESEncryptDecryptBasic tests the basic AES encrypt/decrypt round trip
func TestAESEncryptDecryptBasic(t *testing.T) {
	plaintext := []byte("Hello, World!")
	key := make([]byte, 32)
	io.ReadFull(rand.Reader, key)

	// Encrypt
	ciphertext, err := AesEncrypt(plaintext, key)
	if err != nil {
		t.Fatalf("AesEncrypt failed: %v", err)
	}

	// Decrypt
	decrypted, err := AesDecrypt(ciphertext, key)
	if err != nil {
		t.Fatalf("AesDecrypt failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("Decrypted content doesn't match original.\nExpected: %q\nGot: %q", string(plaintext), string(decrypted))
	}
}

// TestAESEncryptDecryptEmptyContent tests encrypting/decrypting empty content
func TestAESEncryptDecryptEmptyContent(t *testing.T) {
	plaintext := []byte("")
	key := make([]byte, 32)
	io.ReadFull(rand.Reader, key)

	ciphertext, err := AesEncrypt(plaintext, key)
	if err != nil {
		t.Fatalf("AesEncrypt failed: %v", err)
	}

	decrypted, err := AesDecrypt(ciphertext, key)
	if err != nil {
		t.Fatalf("AesDecrypt failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("Decrypted empty content doesn't match.\nExpected: %q\nGot: %q", string(plaintext), string(decrypted))
	}
}

// TestAESEncryptDecryptLongContent tests encrypting/decrypting long content
func TestAESEncryptDecryptLongContent(t *testing.T) {
	plaintext := []byte("This is a very long message that should test the encryption and decryption with AES-CBC mode to ensure proper handling of multiple blocks and padding.")
	key := make([]byte, 32)
	io.ReadFull(rand.Reader, key)

	ciphertext, err := AesEncrypt(plaintext, key)
	if err != nil {
		t.Fatalf("AesEncrypt failed: %v", err)
	}

	decrypted, err := AesDecrypt(ciphertext, key)
	if err != nil {
		t.Fatalf("AesDecrypt failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("Decrypted long content doesn't match.\nExpected: %q\nGot: %q", string(plaintext), string(decrypted))
	}
}

// TestAESEncryptDecryptBinaryData tests encrypting/decrypting binary data
func TestAESEncryptDecryptBinaryData(t *testing.T) {
	plaintext := []byte{0x00, 0x01, 0x02, 0x03, 0xFF, 0xFE, 0xFD, 0xFC}
	key := make([]byte, 32)
	io.ReadFull(rand.Reader, key)

	ciphertext, err := AesEncrypt(plaintext, key)
	if err != nil {
		t.Fatalf("AesEncrypt failed: %v", err)
	}

	decrypted, err := AesDecrypt(ciphertext, key)
	if err != nil {
		t.Fatalf("AesDecrypt failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("Decrypted binary data doesn't match.\nExpected: %v\nGot: %v", plaintext, decrypted)
	}
}

// TestAESEncryptWithIVBasic tests encryption/decryption with an IV
func TestAESEncryptWithIVBasic(t *testing.T) {
	plaintext := []byte("Test with explicit IV")
	key := make([]byte, 32)
	iv := make([]byte, aes.BlockSize)
	io.ReadFull(rand.Reader, key)
	io.ReadFull(rand.Reader, iv)

	ciphertext, err := AesEncryptWithIV(plaintext, key, iv)
	if err != nil {
		t.Fatalf("AesEncryptWithIV failed: %v", err)
	}

	decrypted, err := AesDecryptWithIV(ciphertext, key, iv)
	if err != nil {
		t.Fatalf("AesDecryptWithIV failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("Decrypted content doesn't match.\nExpected: %q\nGot: %q", string(plaintext), string(decrypted))
	}
}

// TestAESEncryptWithIVInvalidIVLength tests an invalid IV length
func TestAESEncryptWithIVInvalidIVLength(t *testing.T) {
	plaintext := []byte("Test")
	key := make([]byte, 32)
	invalidIV := make([]byte, 8) // wrong IV length
	io.ReadFull(rand.Reader, key)

	_, err := AesEncryptWithIV(plaintext, key, invalidIV)
	if err == nil {
		t.Error("Expected error with invalid IV length, but got none")
	}
}

// TestEncryptionByAesBasic tests the basic behavior of the high-level encryption function
func TestEncryptionByAesBasic(t *testing.T) {
	plaintext := []byte("Hello, World!")
	key := make([]byte, 32)
	io.ReadFull(rand.Reader, key)
	keyBase64 := base64.StdEncoding.EncodeToString(key)

	// Encrypt
	ciphertext, err := EncryptionByAes(plaintext, keyBase64, "")
	if err != nil {
		t.Fatalf("EncryptionByAes failed: %v", err)
	}

	// Decrypt
	decrypted, err := DecryptionByAes(ciphertext, keyBase64, "")
	if err != nil {
		t.Fatalf("DecryptionByAes failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("Decrypted content doesn't match.\nExpected: %q\nGot: %q", string(plaintext), string(decrypted))
	}
}

// TestEncryptionByAesWithCustomIV tests encryption with a custom IV
func TestEncryptionByAesWithCustomIV(t *testing.T) {
	plaintext := []byte("Test with custom IV")
	key := make([]byte, 32)
	iv := make([]byte, aes.BlockSize)
	io.ReadFull(rand.Reader, key)
	io.ReadFull(rand.Reader, iv)

	keyBase64 := base64.StdEncoding.EncodeToString(key)
	ivBase64 := base64.StdEncoding.EncodeToString(iv)

	// Encrypt
	ciphertext, err := EncryptionByAes(plaintext, keyBase64, ivBase64)
	if err != nil {
		t.Fatalf("EncryptionByAes failed: %v", err)
	}

	// Decrypt
	decrypted, err := DecryptionByAes(ciphertext, keyBase64, ivBase64)
	if err != nil {
		t.Fatalf("DecryptionByAes failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("Decrypted content doesn't match.\nExpected: %q\nGot: %q", string(plaintext), string(decrypted))
	}
}

// TestAESEncryptExtBasic tests the extended encryption function
func TestAESEncryptExtBasic(t *testing.T) {
	plaintext := "Hello, World!"
	key := make([]byte, 32)
	io.ReadFull(rand.Reader, key)

	// Encrypt
	encrypted, err := AESEncryptExt(key, plaintext)
	if err != nil {
		t.Fatalf("AESEncryptExt failed: %v", err)
	}

	// Decrypt
	decrypted, err := AESDecryptExt(key, encrypted)
	if err != nil {
		t.Fatalf("AESDecryptExt failed: %v", err)
	}

	if decrypted != plaintext {
		t.Errorf("Decrypted content doesn't match.\nExpected: %q\nGot: %q", plaintext, decrypted)
	}
}

// TestAESEncryptExtFormat tests the extended encryption format (ciphertext?iv=...)
func TestAESEncryptExtFormat(t *testing.T) {
	plaintext := "Test format"
	key := make([]byte, 32)
	io.ReadFull(rand.Reader, key)

	encrypted, err := AESEncryptExt(key, plaintext)
	if err != nil {
		t.Fatalf("AESEncryptExt failed: %v", err)
	}

	// Check the format: ciphertext?iv=base64_iv
	if !containsSubstring(encrypted, "?iv=") {
		t.Errorf("Expected encrypted format to contain '?iv=', got: %q", encrypted)
	}
}

// TestDeriveKey tests the key derivation function
func TestDeriveKey(t *testing.T) {
	secret := "my_secret"
	info := "context_info"
	path := "/api/endpoint"

	key1, err := DeriveKey(secret, info, path)
	if err != nil {
		t.Fatalf("DeriveKey failed: %v", err)
	}

	// The same parameters should produce the same key
	key2, err := DeriveKey(secret, info, path)
	if err != nil {
		t.Fatalf("DeriveKey failed: %v", err)
	}

	if string(key1) != string(key2) {
		t.Error("DeriveKey should produce consistent results for the same inputs")
	}

	// Different parameters should produce different keys
	key3, err := DeriveKey(secret, "different_info", path)
	if err != nil {
		t.Fatalf("DeriveKey failed: %v", err)
	}

	if string(key1) == string(key3) {
		t.Error("DeriveKey should produce different results for different inputs")
	}

	// The key length should be 32 bytes
	if len(key1) != 32 {
		t.Errorf("Expected 32 bytes key, got %d", len(key1))
	}
}

// TestAesEncryptWithDk tests encryption with a derived key
func TestAesEncryptWithDk(t *testing.T) {
	plaintext := []byte("Test with derived key")
	encryptKey := "my_secret_key"
	encryptInfo := "encryption_context"
	path := "/api/data"

	// Encrypt
	encrypted, err := AesEncryptWithDk(plaintext, encryptKey, encryptInfo, path)
	if err != nil {
		t.Fatalf("AesEncryptWithDk failed: %v", err)
	}

	// Decrypt
	decrypted, err := AesDecryptWithDk(encrypted, encryptKey, encryptInfo, path)
	if err != nil {
		t.Fatalf("AesDecryptWithDk failed: %v", err)
	}

	if decrypted != string(plaintext) {
		t.Errorf("Decrypted content doesn't match.\nExpected: %q\nGot: %q", string(plaintext), decrypted)
	}
}

// TestAESEncryptExtMultipleTimes tests the randomness of repeated extended encryption
func TestAESEncryptExtMultipleTimes(t *testing.T) {
	plaintext := "Same content"
	key := make([]byte, 32)
	io.ReadFull(rand.Reader, key)

	// Encrypt the same content several times
	encrypted1, err := AESEncryptExt(key, plaintext)
	if err != nil {
		t.Fatalf("First encryption failed: %v", err)
	}

	encrypted2, err := AESEncryptExt(key, plaintext)
	if err != nil {
		t.Fatalf("Second encryption failed: %v", err)
	}

	// Because of the random IV, the ciphertexts should differ
	if encrypted1 == encrypted2 {
		t.Error("Multiple encryptions of the same content should produce different results due to random IV")
	}

	// But they should all decrypt to the same plaintext
	decrypted1, err := AESDecryptExt(key, encrypted1)
	if err != nil {
		t.Fatalf("First decryption failed: %v", err)
	}

	decrypted2, err := AESDecryptExt(key, encrypted2)
	if err != nil {
		t.Fatalf("Second decryption failed: %v", err)
	}

	if decrypted1 != plaintext || decrypted2 != plaintext {
		t.Error("Both decryptions should result in the original plaintext")
	}
}

// TestEncryptionByAesInvalidKey tests an invalid key
func TestEncryptionByAesInvalidKey(t *testing.T) {
	plaintext := []byte("Test")
	invalidKey := "not_valid_base64!!!"

	_, err := EncryptionByAes(plaintext, invalidKey, "")
	if err == nil {
		t.Error("Expected error with invalid key, but got none")
	}
}

// TestDecryptionByAesInvalidCiphertext tests an invalid ciphertext
func TestDecryptionByAesInvalidCiphertext(t *testing.T) {
	key := make([]byte, 32)
	io.ReadFull(rand.Reader, key)
	keyBase64 := base64.StdEncoding.EncodeToString(key)
	invalidCiphertext := "not_valid_base64!!!"

	_, err := DecryptionByAes(invalidCiphertext, keyBase64, "")
	if err == nil {
		t.Error("Expected error with invalid ciphertext, but got none")
	}
}

// Helper function to check if a string contains a substring
func containsSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
