package encrypt

import (
	"encoding/base64"
	"testing"
)

// TestHybridEncryptDecryptBasic tests the basic round trip of hybrid encryption
func TestHybridEncryptDecryptBasic(t *testing.T) {
	// Server key pair used for testing
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	tests := []struct {
		name    string
		content []byte
	}{
		{
			name:    "simple text",
			content: []byte("Hello, World!"),
		},
		{
			name:    "empty content",
			content: []byte(""),
		},
		{
			name:    "unicode content",
			content: []byte("你好世界 🌍"),
		},
		{
			name:    "long content",
			content: []byte("This is a very long message that should test the encryption and decryption with AES-CBC mode to ensure the hybrid encryption works correctly."),
		},
		{
			name:    "binary data",
			content: []byte{0x00, 0x01, 0x02, 0x03, 0xFF, 0xFE, 0xFD, 0xFC},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test encryption
			wire, err := HybridEncryptAES(tt.content, clientPubkeyHex, serverPrivateKey)
			if err != nil {
				t.Fatalf("HybridEncryptAES failed: %v", err)
			}

			// Verify the wire structure
			if wire.Header.EK == "" {
				t.Error("Expected non-empty encrypted key")
			}
			if wire.Body.CT == "" {
				t.Error("Expected non-empty ciphertext")
			}
			if wire.Body.IV != "" {
				t.Error("Expected IV to be empty string")
			}

			// Verify that CT is valid base64
			if !isValidBase64(wire.Body.CT) {
				t.Errorf("Expected CT to be valid base64, got: %q", wire.Body.CT)
			}

			// Test decryption
			decrypted, err := HybridDecryptAES(wire.Header.EK, wire.Body.CT, clientPubkeyHex, serverPrivateKey)
			if err != nil {
				t.Fatalf("HybridDecryptAES failed: %v", err)
			}

			// Verify that the decrypted content matches the original
			if string(decrypted) != string(tt.content) {
				t.Errorf("Decrypted content doesn't match original.\nExpected: %q\nGot: %q", string(tt.content), string(decrypted))
			}
		})
	}
}

// TestHybridEncryptDecryptInvalidClientPubkey tests an invalid client public key
func TestHybridEncryptDecryptInvalidClientPubkey(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	content := []byte("test content")
	invalidPubkey := "invalid_pubkey_hex"

	_, err := HybridEncryptAES(content, invalidPubkey, serverPrivateKey)
	if err == nil {
		t.Error("Expected error with invalid client public key, but got none")
	}
}

// TestHybridDecryptAESMissingEK tests the case of a missing encryption key
func TestHybridDecryptAESMissingEK(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	_, err := HybridDecryptAES("", "dGVzdGN0MTIzNDU2Nzg=", clientPubkeyHex, serverPrivateKey)
	if err == nil {
		t.Error("Expected error with missing EK, but got none")
	}
}

// TestHybridDecryptAESMissingCT tests the case of a missing ciphertext
func TestHybridDecryptAESMissingCT(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	_, err := HybridDecryptAES("valid_encrypted_key", "", clientPubkeyHex, serverPrivateKey)
	if err == nil {
		t.Error("Expected error with missing CT, but got none")
	}
}

// TestHybridEncryptDecryptConsistency tests the consistency of encryption and decryption
func TestHybridEncryptDecryptConsistency(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)
	content := []byte("Consistency test content")

	// Encrypt the same content several times
	var wires []Wire
	for i := 0; i < 3; i++ {
		wire, err := HybridEncryptAES(content, clientPubkeyHex, serverPrivateKey)
		if err != nil {
			t.Fatalf("Encryption %d failed: %v", i, err)
		}
		wires = append(wires, wire)
	}

	// Because of the random key and IV, every encryption result should differ
	for i := 0; i < len(wires); i++ {
		for j := i + 1; j < len(wires); j++ {
			if wires[i].Body.CT == wires[j].Body.CT {
				t.Error("Expected different ciphertext for each encryption due to random key")
			}
			if wires[i].Header.EK == wires[j].Header.EK {
				t.Error("Expected different encrypted key for each encryption due to random key")
			}
		}
	}

	// But all decryption results should be the same
	for i, wire := range wires {
		decrypted, err := HybridDecryptAES(wire.Header.EK, wire.Body.CT, clientPubkeyHex, serverPrivateKey)
		if err != nil {
			t.Fatalf("Decryption %d failed: %v", i, err)
		}
		if string(decrypted) != string(content) {
			t.Errorf("Decryption %d: expected %q, got %q", i, string(content), string(decrypted))
		}
	}
}

// TestHybridEncryptWireStructure tests the integrity of the Wire structure
func TestHybridEncryptWireStructure(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)
	content := []byte("Test Wire structure")

	wire, err := HybridEncryptAES(content, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		t.Fatalf("HybridEncryptAES failed: %v", err)
	}

	// Verify that Header.EK is not empty
	if len(wire.Header.EK) == 0 {
		t.Error("Expected non-empty Header.EK")
	}

	// Verify that Body.CT is not empty
	if len(wire.Body.CT) == 0 {
		t.Error("Expected non-empty Body.CT")
	}

	// Verify that Body.IV is an empty string
	if wire.Body.IV != "" {
		t.Errorf("Expected Body.IV to be empty string, got %q", wire.Body.IV)
	}

	// Verify that CT is valid base64 (EncryptionByAes returns plain base64)
	if !isValidBase64(wire.Body.CT) {
		t.Errorf("Expected Body.CT to be valid base64, got %q", wire.Body.CT)
	}

	// Verify that the CT length is plausible (it should be longer than the original content after encryption)
	if len(wire.Body.CT) < len(content) {
		t.Errorf("Expected encrypted CT to be at least as long as original content")
	}
}

// TestHybridEncryptDifferentClients tests encryption with different client public keys
func TestHybridEncryptDifferentClients(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	content := []byte("Test content for different clients")

	// Two different client public keys
	_, client1Pubkey := newTestKeyPair(t)
	_, client2Pubkey := newTestKeyPair(t)

	// Encrypt the same content with different client public keys
	wire1, err := HybridEncryptAES(content, client1Pubkey, serverPrivateKey)
	if err != nil {
		t.Fatalf("Encryption with client1 failed: %v", err)
	}

	wire2, err := HybridEncryptAES(content, client2Pubkey, serverPrivateKey)
	if err != nil {
		t.Fatalf("Encryption with client2 failed: %v", err)
	}

	// Because different client public keys are used, the ciphertexts should differ
	if wire1.Header.EK == wire2.Header.EK {
		t.Error("Expected different encrypted keys for different client public keys")
	}

	// Each client should only be able to decrypt its own message
	decrypted1, err := HybridDecryptAES(wire1.Header.EK, wire1.Body.CT, client1Pubkey, serverPrivateKey)
	if err != nil {
		t.Fatalf("Decryption for client1 failed: %v", err)
	}

	if string(decrypted1) != string(content) {
		t.Errorf("Client1 decryption failed: expected %q, got %q", string(content), string(decrypted1))
	}

	// Decrypting client1's message with client2's public key should fail
	_, err = HybridDecryptAES(wire1.Header.EK, wire1.Body.CT, client2Pubkey, serverPrivateKey)
	if err == nil {
		t.Error("Expected error when client2 tries to decrypt client1's message")
	}
}

// TestGenKey32Bytes tests 32-byte key generation
func TestGenKey32Bytes(t *testing.T) {
	key1, err := genKey32Bytes()
	if err != nil {
		t.Fatalf("genKey32Bytes failed: %v", err)
	}

	if len(key1) != 32 {
		t.Errorf("Expected 32 bytes, got %d", len(key1))
	}

	// Every generation should produce a different key
	key2, err := genKey32Bytes()
	if err != nil {
		t.Fatalf("genKey32Bytes failed: %v", err)
	}

	if len(key2) != 32 {
		t.Errorf("Expected 32 bytes, got %d", len(key2))
	}

	if string(key1) == string(key2) {
		t.Error("Generated keys should be different due to randomness")
	}
}

// TestHybridEncryptInvalidServerPrivateKey tests an invalid server private key
func TestHybridEncryptInvalidServerPrivateKey(t *testing.T) {
	_, clientPubkeyHex := newTestKeyPair(t)
	content := []byte("test content")
	invalidPrivateKey := "invalid_private_key"

	_, err := HybridEncryptAES(content, clientPubkeyHex, invalidPrivateKey)
	if err == nil {
		t.Error("Expected error with invalid server private key, but got none")
	}
}

// Helper function to check if a string is valid base64
func isValidBase64(s string) bool {
	// Use the standard library to really verify that base64 decoding succeeds
	_, err := base64.StdEncoding.DecodeString(s)
	return err == nil
}
