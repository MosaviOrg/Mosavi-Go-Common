package response

import (
	"encoding/json"

	"github.com/MosaviOrg/Mosavi-Go-Common/encrypt"
	"github.com/MosaviOrg/Mosavi-Go-Common/xerror"
)

// EncryptSuccess is the result of an encrypted success response
// It contains the encrypted data in Wire format and the response headers
type EncryptSuccess struct {
	Wire   encrypt.Wire
	Header map[string]string
}

// EncryptSuccessPayload is the payload structure of an encrypted response
// Compatible with the res.Result[T] structure of Mosavi-Moments-Service
type EncryptSuccessPayload struct {
	Data interface{} `json:"data"`
	Code int         `json:"code"`
	Msg  string      `json:"msg"`
}

// EncryptResponse encrypts the data and returns an encrypted result that can be used directly in an HTTP response
// payload: the raw data structure to encrypt, or an EncryptSuccessPayload
// clientPubkeyHex: the client public key (hex string)
// serverPrivateKey: the server private key (hex string)
// Returns an EncryptSuccess containing the encrypted Wire structure and the response headers
func EncryptResponse(payload interface{}, clientPubkeyHex string, serverPrivateKey string) (*EncryptSuccess, error) {
	// Serialize payload to JSON
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	// Hybrid-encrypt
	wire, err := encrypt.HybridEncryptAES(data, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		return nil, err
	}

	// Build the response headers
	headers := map[string]string{
		"x-content-ek": wire.Header.EK,
	}

	return &EncryptSuccess{
		Wire:   wire,
		Header: headers,
	}, nil
}

// DecryptRequest decrypts a client request
// ekHeader: the value of the x-content-ek request header
// ctBody: the encrypted request body (base64-encoded ciphertext)
// clientPubkeyHex: the client public key (hex string)
// serverPrivateKey: the server private key (hex string)
// Returns the decrypted plaintext
func DecryptRequest(ekHeader string, ctBody string, clientPubkeyHex string, serverPrivateKey string) ([]byte, error) {
	if ekHeader == "" || ctBody == "" {
		return nil, xerror.Wrap(xerror.CodeDecryptRequestFailed, "missing encryption parameter (ek or ciphertext is empty)", nil)
	}

	plaintext, err := encrypt.HybridDecryptAES(ekHeader, ctBody, clientPubkeyHex, serverPrivateKey)
	if err != nil {
		return nil, xerror.Wrap(xerror.CodeDecryptRequestFailed, "request body decryption failed", err)
	}
	return plaintext, nil
}
