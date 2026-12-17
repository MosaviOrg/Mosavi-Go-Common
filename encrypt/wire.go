package encrypt

// Wire defines the data structure for encrypted transport
type Wire struct {
	Header struct {
		EK string `json:"ek"` // NIP-44 ciphertext (wraps only encryptionKey)
	} `json:"header"`
	Body struct {
		CT string `json:"ct"`           // base64 ciphertext returned by EncryptionByAes (without the IV)
		IV string `json:"iv,omitempty"` // empty string; the field is omitted during JSON serialization
	} `json:"body"`
}
