package response

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/MosaviOrg/Mosavi-Go-Common/xerror"
	"github.com/nbd-wtf/go-nostr"
)

// newTestKeyPair returns a secp256k1 key pair generated for this test run, so that no key material is committed.
func newTestKeyPair(t *testing.T) (sk, pk string) {
	t.Helper()
	sk = nostr.GeneratePrivateKey()
	pk, err := nostr.GetPublicKey(sk)
	if err != nil {
		t.Fatalf("derive the test public key: %v", err)
	}
	return sk, pk
}

// TestEncryptResponseBasic tests basic response encryption
func TestEncryptResponseBasic(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	payload := EncryptSuccessPayload{
		Data: map[string]interface{}{"user_id": 123, "name": "Test User"},
		Code: 0,
		Msg:  "Success",
	}

	result, err := EncryptResponse(payload, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		t.Fatalf("EncryptResponse failed: %v", err)
	}

	// Verify that the result is not empty
	if result == nil {
		t.Error("Expected non-nil result")
	}

	// Verify the Wire structure
	if result.Wire.Header.EK == "" {
		t.Error("Expected non-empty encrypted key in Wire")
	}
	if result.Wire.Body.CT == "" {
		t.Error("Expected non-empty ciphertext in Wire")
	}

	// Verify the response headers
	if result.Header["x-content-ek"] == "" {
		t.Error("Expected non-empty x-content-ek header")
	}
	if result.Header["x-content-ek"] != result.Wire.Header.EK {
		t.Error("Header x-content-ek should match Wire.Header.EK")
	}
}

// TestEncryptResponseWithDifferentPayloads tests encryption of different payloads
func TestEncryptResponseWithDifferentPayloads(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	tests := []struct {
		name    string
		payload interface{}
	}{
		{
			name: "map payload",
			payload: map[string]interface{}{
				"status": "ok",
				"data":   []int{1, 2, 3},
			},
		},
		{
			name: "struct payload",
			payload: EncryptSuccessPayload{
				Data: "test data",
				Code: 200,
				Msg:  "OK",
			},
		},
		{
			name:    "string payload",
			payload: "Simple string response",
		},
		{
			name:    "number payload",
			payload: 12345,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := EncryptResponse(tt.payload, clientPubkeyHex, serverPrivateKey)
			if err != nil {
				t.Fatalf("EncryptResponse failed: %v", err)
			}

			if result.Wire.Header.EK == "" {
				t.Error("Expected non-empty encrypted key")
			}
			if result.Wire.Body.CT == "" {
				t.Error("Expected non-empty ciphertext")
			}
		})
	}
}

// TestDecryptRequestBasic tests basic request decryption
func TestDecryptRequestBasic(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	originalData := []byte(`{"username":"test","password":"secret"}`)

	// Encrypt the request data first
	payload := EncryptSuccessPayload{
		Data: string(originalData),
		Code: 0,
		Msg:  "OK",
	}

	encryptResult, err := EncryptResponse(payload, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		t.Fatalf("EncryptResponse failed: %v", err)
	}

	// Then decrypt
	decrypted, err := DecryptRequest(
		encryptResult.Wire.Header.EK,
		encryptResult.Wire.Body.CT,
		clientPubkeyHex,
		serverPrivateKey,
	)
	if err != nil {
		t.Fatalf("DecryptRequest failed: %v", err)
	}

	// Verify that the decrypted data can be deserialized
	var result EncryptSuccessPayload
	err = json.Unmarshal(decrypted, &result)
	if err != nil {
		t.Fatalf("Failed to unmarshal decrypted data: %v", err)
	}

	if result.Code != 0 {
		t.Errorf("Expected code 0, got %d", result.Code)
	}
	if result.Msg != "OK" {
		t.Errorf("Expected msg 'OK', got %q", result.Msg)
	}
}

// TestDecryptRequestEmptyPayload tests decryption of an empty payload
func TestDecryptRequestEmptyPayload(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	payload := EncryptSuccessPayload{
		Data: "",
		Code: 0,
		Msg:  "",
	}

	encryptResult, err := EncryptResponse(payload, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		t.Fatalf("EncryptResponse failed: %v", err)
	}

	decrypted, err := DecryptRequest(
		encryptResult.Wire.Header.EK,
		encryptResult.Wire.Body.CT,
		clientPubkeyHex,
		serverPrivateKey,
	)
	if err != nil {
		t.Fatalf("DecryptRequest failed: %v", err)
	}

	var result EncryptSuccessPayload
	err = json.Unmarshal(decrypted, &result)
	if err != nil {
		t.Fatalf("Failed to unmarshal decrypted data: %v", err)
	}

	if result.Data != "" {
		t.Errorf("Expected empty Data, got %q", result.Data)
	}
}

// TestEncryptResponseRoundTrip tests the encrypt-decrypt round trip
func TestEncryptResponseRoundTrip(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	originalPayload := EncryptSuccessPayload{
		Data: map[string]interface{}{
			"user_id": 12345,
			"email":   "test@example.com",
		},
		Code: 0,
		Msg:  "Success",
	}

	// Encrypt
	encryptResult, err := EncryptResponse(originalPayload, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		t.Fatalf("EncryptResponse failed: %v", err)
	}

	// Decrypt
	decrypted, err := DecryptRequest(
		encryptResult.Wire.Header.EK,
		encryptResult.Wire.Body.CT,
		clientPubkeyHex,
		serverPrivateKey,
	)
	if err != nil {
		t.Fatalf("DecryptRequest failed: %v", err)
	}

	// Deserialize and verify
	var decryptedPayload EncryptSuccessPayload
	err = json.Unmarshal(decrypted, &decryptedPayload)
	if err != nil {
		t.Fatalf("Failed to unmarshal decrypted data: %v", err)
	}

	if decryptedPayload.Code != originalPayload.Code {
		t.Errorf("Code mismatch: expected %d, got %d", originalPayload.Code, decryptedPayload.Code)
	}
	if decryptedPayload.Msg != originalPayload.Msg {
		t.Errorf("Msg mismatch: expected %q, got %q", originalPayload.Msg, decryptedPayload.Msg)
	}
}

// TestEncryptResponseMultipleTimes tests encrypting several times
func TestEncryptResponseMultipleTimes(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	payload := EncryptSuccessPayload{
		Data: "Same content",
		Code: 0,
		Msg:  "OK",
	}

	// Encrypt several times
	result1, err := EncryptResponse(payload, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		t.Fatalf("First encryption failed: %v", err)
	}

	result2, err := EncryptResponse(payload, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		t.Fatalf("Second encryption failed: %v", err)
	}

	// Because of randomness, the ciphertexts should differ
	if result1.Wire.Header.EK == result2.Wire.Header.EK {
		t.Error("Expected different encrypted keys for multiple encryptions")
	}
	if result1.Wire.Body.CT == result2.Wire.Body.CT {
		t.Error("Expected different ciphertexts for multiple encryptions")
	}

	// But all of them decrypt correctly
	decrypted1, err := DecryptRequest(
		result1.Wire.Header.EK,
		result1.Wire.Body.CT,
		clientPubkeyHex,
		serverPrivateKey,
	)
	if err != nil {
		t.Fatalf("First decryption failed: %v", err)
	}

	decrypted2, err := DecryptRequest(
		result2.Wire.Header.EK,
		result2.Wire.Body.CT,
		clientPubkeyHex,
		serverPrivateKey,
	)
	if err != nil {
		t.Fatalf("Second decryption failed: %v", err)
	}

	var payload1, payload2 EncryptSuccessPayload
	if err := json.Unmarshal(decrypted1, &payload1); err != nil {
		t.Fatalf("Failed to unmarshal first decrypted payload: %v", err)
	}
	if err := json.Unmarshal(decrypted2, &payload2); err != nil {
		t.Fatalf("Failed to unmarshal second decrypted payload: %v", err)
	}

	if payload1.Data != payload2.Data {
		t.Error("Both decryptions should have the same data")
	}
}

// TestDecryptRequestMissingParams tests missing encryption parameters
func TestDecryptRequestMissingParams(t *testing.T) {
	tests := []struct {
		name string
		ek   string
		ct   string
	}{
		{"empty ek", "", "dGVzdA=="},
		{"empty ct", "some_ek", ""},
		{"both empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := DecryptRequest(tt.ek, tt.ct, "pubkey", "privkey")
			if err == nil {
				t.Fatal("expected an error")
			}
			var xe *xerror.Error
			if !errors.As(err, &xe) {
				t.Fatal("expected type *xerror.Error")
			}
			if xe.Code != xerror.CodeDecryptRequestFailed {
				t.Errorf("want code=%d, got=%d", xerror.CodeDecryptRequestFailed, xe.Code)
			}
			if xe.Msg != "missing encryption parameter (ek or ciphertext is empty)" {
				t.Errorf("want the missing-parameter message, got=%s", xe.Msg)
			}
		})
	}
}

// TestDecryptRequestInvalidEK tests an invalid encryption key
func TestDecryptRequestInvalidEK(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	_, err := DecryptRequest("invalid_ek", "dGVzdGN0YXRh", clientPubkeyHex, serverPrivateKey)
	if err == nil {
		t.Fatal("expected an error")
	}
	var xe *xerror.Error
	if !errors.As(err, &xe) {
		t.Fatal("expected type *xerror.Error")
	}
	if xe.Code != xerror.CodeDecryptRequestFailed {
		t.Errorf("want code=%d, got=%d", xerror.CodeDecryptRequestFailed, xe.Code)
	}
	if xe.Msg != "request body decryption failed" {
		t.Errorf("want the decryption-failed message, got=%s", xe.Msg)
	}
}

// TestDecryptRequestInvalidCT tests an invalid ciphertext
func TestDecryptRequestInvalidCT(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	_, err := DecryptRequest("valid_ek_from_client", "invalid!@#$%", clientPubkeyHex, serverPrivateKey)
	if err == nil {
		t.Error("Expected error with invalid ciphertext, but got none")
	}
}

// TestEncryptResponseWithComplexData tests encryption of a complex data structure
func TestEncryptResponseWithComplexData(t *testing.T) {
	serverPrivateKey, _ := newTestKeyPair(t)
	_, clientPubkeyHex := newTestKeyPair(t)

	complexPayload := EncryptSuccessPayload{
		Data: map[string]interface{}{
			"user": map[string]interface{}{
				"id":    123,
				"name":  "Test User",
				"email": "test@example.com",
				"roles": []string{"admin", "user"},
			},
			"metadata": map[string]interface{}{
				"created_at": "2024-01-01T00:00:00Z",
				"updated_at": "2024-03-23T12:00:00Z",
			},
		},
		Code: 200,
		Msg:  "User retrieved successfully",
	}

	// Encrypt
	result, err := EncryptResponse(complexPayload, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		t.Fatalf("EncryptResponse failed: %v", err)
	}

	// Decrypt and verify
	decrypted, err := DecryptRequest(
		result.Wire.Header.EK,
		result.Wire.Body.CT,
		clientPubkeyHex,
		serverPrivateKey,
	)
	if err != nil {
		t.Fatalf("DecryptRequest failed: %v", err)
	}

	var decryptedPayload EncryptSuccessPayload
	err = json.Unmarshal(decrypted, &decryptedPayload)
	if err != nil {
		t.Fatalf("Failed to unmarshal decrypted data: %v", err)
	}

	if decryptedPayload.Code != 200 {
		t.Errorf("Expected code 200, got %d", decryptedPayload.Code)
	}
	if decryptedPayload.Msg != "User retrieved successfully" {
		t.Errorf("Expected msg 'User retrieved successfully', got %q", decryptedPayload.Msg)
	}
}
