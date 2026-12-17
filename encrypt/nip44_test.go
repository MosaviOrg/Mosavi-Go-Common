package encrypt

import (
	"testing"
)

// TestNip44EncryptDecryptBasic tests basic NIP-44 encryption/decryption
func TestNip44EncryptDecryptBasic(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)
	content := []byte("Test NIP-44 encryption")

	// Encrypt
	encrypted, err := Nip44Encrypt(content, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		t.Fatalf("Nip44Encrypt failed: %v", err)
	}

	if encrypted == "" {
		t.Error("Expected non-empty encrypted result")
	}

	// Decrypt
	decrypted, err := Nip44Decrypt(encrypted, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		t.Fatalf("Nip44Decrypt failed: %v", err)
	}

	if string(decrypted) != string(content) {
		t.Errorf("Decrypted content doesn't match original.\nExpected: %q\nGot: %q", string(content), string(decrypted))
	}
}

// TestNip44EncryptDecryptVariousContent tests NIP-44 encryption/decryption of various content
func TestNip44EncryptDecryptVariousContent(t *testing.T) {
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
			name:    "single byte",
			content: []byte("a"),
		},
		{
			name:    "unicode content",
			content: []byte("你好世界 🌍"),
		},
		{
			name:    "long content",
			content: []byte("This is a very long message that tests NIP-44 encryption with extended content to ensure the protocol handles larger payloads correctly."),
		},
		{
			name:    "special characters",
			content: []byte("!@#$%^&*()_+-=[]{}|;':\",./<>?"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Encrypt
			encrypted, err := Nip44Encrypt(tt.content, clientPubkeyHex, serverPrivateKey)
			if err != nil {
				t.Fatalf("Nip44Encrypt failed: %v", err)
			}

			if encrypted == "" {
				t.Error("Expected non-empty encrypted result")
			}

			// Decrypt
			decrypted, err := Nip44Decrypt(encrypted, clientPubkeyHex, serverPrivateKey)
			if err != nil {
				t.Fatalf("Nip44Decrypt failed: %v", err)
			}

			if string(decrypted) != string(tt.content) {
				t.Errorf("Decrypted content doesn't match original.\nExpected: %q\nGot: %q", string(tt.content), string(decrypted))
			}
		})
	}
}

// TestNip44DifferentClients tests NIP-44 encryption for different clients
func TestNip44DifferentClients(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	content := []byte("Test content")

	_, client1Pubkey := newTestKeyPair(t)
	_, client2Pubkey := newTestKeyPair(t)

	// Encrypt with different client public keys
	encrypted1, err := Nip44Encrypt(content, client1Pubkey, serverPrivateKey)
	if err != nil {
		t.Fatalf("Encryption for client1 failed: %v", err)
	}

	encrypted2, err := Nip44Encrypt(content, client2Pubkey, serverPrivateKey)
	if err != nil {
		t.Fatalf("Encryption for client2 failed: %v", err)
	}

	// The ciphertexts should differ
	if encrypted1 == encrypted2 {
		t.Error("Expected different encrypted results for different client public keys")
	}

	// Verify that each one can decrypt its own message
	decrypted1, err := Nip44Decrypt(encrypted1, client1Pubkey, serverPrivateKey)
	if err != nil {
		t.Fatalf("Decryption for client1 failed: %v", err)
	}

	if string(decrypted1) != string(content) {
		t.Errorf("Client1 decryption failed: expected %q, got %q", string(content), string(decrypted1))
	}

	decrypted2, err := Nip44Decrypt(encrypted2, client2Pubkey, serverPrivateKey)
	if err != nil {
		t.Fatalf("Decryption for client2 failed: %v", err)
	}

	if string(decrypted2) != string(content) {
		t.Errorf("Client2 decryption failed: expected %q, got %q", string(content), string(decrypted2))
	}

	// Decrypting client2's message with client1's key should fail
	_, err = Nip44Decrypt(encrypted2, client1Pubkey, serverPrivateKey)
	if err == nil {
		t.Error("Expected error when client1 tries to decrypt client2's message")
	}

	// Decrypting client1's message with client2's key should fail
	_, err = Nip44Decrypt(encrypted1, client2Pubkey, serverPrivateKey)
	if err == nil {
		t.Error("Expected error when client2 tries to decrypt client1's message")
	}
}

// TestNip44InvalidClientPubkey tests an invalid client public key
func TestNip44InvalidClientPubkey(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	content := []byte("test content")
	invalidPubkey := "invalid_pubkey_hex"

	_, err := Nip44Encrypt(content, invalidPubkey, serverPrivateKey)
	if err == nil {
		t.Error("Expected error with invalid client public key, but got none")
	}
}

// TestNip44InvalidServerPrivateKey tests an invalid server private key
func TestNip44InvalidServerPrivateKey(t *testing.T) {
	_, clientPubkeyHex := newTestKeyPair(t)
	content := []byte("test content")
	invalidPrivateKey := "invalid_private_key"

	_, err := Nip44Encrypt(content, clientPubkeyHex, invalidPrivateKey)
	if err == nil {
		t.Error("Expected error with invalid server private key, but got none")
	}
}

// TestNip44EncryptRandomness tests the randomness of NIP-44 encryption
func TestNip44EncryptRandomness(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)
	content := []byte("Same content multiple times")

	// Encrypt the same content several times
	var encrypted []string
	for i := 0; i < 3; i++ {
		enc, err := Nip44Encrypt(content, clientPubkeyHex, serverPrivateKey)
		if err != nil {
			t.Fatalf("Encryption %d failed: %v", i, err)
		}
		encrypted = append(encrypted, enc)
	}

	// Because of randomness, every encryption result should differ
	for i := 0; i < len(encrypted); i++ {
		for j := i + 1; j < len(encrypted); j++ {
			if encrypted[i] == encrypted[j] {
				t.Errorf("Expected different ciphertext for encryption %d and %d due to randomness", i, j)
			}
		}
	}

	// But all decryption results should be the same
	for i, enc := range encrypted {
		decrypted, err := Nip44Decrypt(enc, clientPubkeyHex, serverPrivateKey)
		if err != nil {
			t.Fatalf("Decryption %d failed: %v", i, err)
		}
		if string(decrypted) != string(content) {
			t.Errorf("Decryption %d: expected %q, got %q", i, string(content), string(decrypted))
		}
	}
}
