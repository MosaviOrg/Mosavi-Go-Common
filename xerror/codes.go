package xerror

// Error codes for business validation

// CodeMissingPubkey: the Pubkey request header is missing
// Trigger: the request headers carry no Pubkey field
// Response: returned as plaintext JSON
const CodeMissingPubkey = 6404

// NewMissingPubkey creates the missing-Pubkey error
func NewMissingPubkey() *Error {
	return New(CodeMissingPubkey, "pubkey is required")
}

// Error codes for encryption

// CodeDecryptRequestFailed: decrypting a POST/PUT/DELETE request body failed (invalid EK or ciphertext)
// Trigger: the x-content-ek or the encrypted request body sent by the client cannot be decrypted correctly
// Response: returned as plaintext JSON (encryptResponseWriter has not been swapped in yet)
const CodeDecryptRequestFailed = 6409

// ErrDecryptRequestFailed is the predefined error for a request body decryption failure
var ErrDecryptRequestFailed = New(CodeDecryptRequestFailed, "request body decryption failed")

// NewDecryptRequestFailed creates a decryption-failed error that carries the original error
func NewDecryptRequestFailed(err error) *Error {
	return Wrap(CodeDecryptRequestFailed, "request body decryption failed", err)
}

// NewMissingUserAgent creates the missing-User-Agent error (reuses code 6409; told apart by the message)
func NewMissingUserAgent() *Error {
	return New(CodeDecryptRequestFailed, "User-Agent is missing or version parse failed")
}

// NewMissingEncryptKey creates the missing-encryption-key error (reuses code 6409; told apart by the message)
func NewMissingEncryptKey() *Error {
	return New(CodeDecryptRequestFailed, "x-content-ek is required")
}
