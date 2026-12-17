package validate

import (
	"github.com/MosaviOrg/Mosavi-Go-Common/xerror"
)

// ValidateRequest performs the basic validation of a business request
// It checks that the User-Agent carries a version and that a Pubkey is present
//
// Validation order (decreasing priority):
//  1. version is empty (User-Agent missing or failed to parse) → CodeDecryptRequestFailed(6409)
//  2. pubkey is empty (the Pubkey request header is missing) → CodeMissingPubkey(6404)
//
// nil means validation passed; a *xerror.Error means validation failed
// Only the presence of the version is checked (User-Agent format); its value never changes how a request is treated.
func ValidateRequest(version, pubkey string) error {
	// version is empty: User-Agent missing or failed to parse
	if version == "" {
		return xerror.NewMissingUserAgent()
	}

	// Pubkey missing
	if pubkey == "" {
		return xerror.NewMissingPubkey()
	}

	return nil
}

// ValidateEncryption validates the encryption key of an encrypted request
// Every client must send the encryption key (x-content-ek); there are no exceptions.
//
// ek is empty → CodeDecryptRequestFailed(6409)
//
// nil means validation passed; a *xerror.Error means validation failed
func ValidateEncryption(ek string) error {
	if ek == "" {
		return xerror.NewMissingEncryptKey()
	}
	return nil
}
