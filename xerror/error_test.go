package xerror

import (
	"errors"
	"fmt"
	"testing"
)

func TestNew(t *testing.T) {
	e := New(6409, "request body decryption failed")
	if e.Code != 6409 {
		t.Errorf("want Code=6409, got=%d", e.Code)
	}
	if e.Msg != "request body decryption failed" {
		t.Errorf("want Message=request body decryption failed, got=%s", e.Msg)
	}
	if e.Err != nil {
		t.Errorf("want Err=nil, got=%v", e.Err)
	}
}

func TestWrap(t *testing.T) {
	cause := fmt.Errorf("invalid base64")
	e := Wrap(6409, "request body decryption failed", cause)
	if e.Code != 6409 {
		t.Errorf("want Code=6409, got=%d", e.Code)
	}
	if e.Err != cause {
		t.Errorf("want Err=%v, got=%v", cause, e.Err)
	}
}

func TestError_ErrorString(t *testing.T) {
	// Without an original error
	e1 := New(6409, "request body decryption failed")
	expected1 := "[6409] request body decryption failed"
	if e1.Error() != expected1 {
		t.Errorf("want=%q, got=%q", expected1, e1.Error())
	}

	// With an original error
	cause := fmt.Errorf("bad key")
	e2 := Wrap(6409, "request body decryption failed", cause)
	expected2 := "[6409] request body decryption failed: bad key"
	if e2.Error() != expected2 {
		t.Errorf("want=%q, got=%q", expected2, e2.Error())
	}
}

func TestError_Unwrap(t *testing.T) {
	cause := fmt.Errorf("original error")
	e := Wrap(6409, "request body decryption failed", cause)

	if !errors.Is(e, cause) {
		t.Error("errors.Is should match the original error")
	}
}

func TestError_ErrorsAs(t *testing.T) {
	cause := fmt.Errorf("invalid ciphertext")
	e := Wrap(6409, "request body decryption failed", cause)

	var target *Error
	if !errors.As(e, &target) {
		t.Fatal("errors.As should resolve to *Error")
	}
	if target.Code != 6409 {
		t.Errorf("want Code=6409, got=%d", target.Code)
	}
}

func TestError_Is(t *testing.T) {
	// Different instances, same business code → errors.Is returns true
	e := NewDecryptRequestFailed(fmt.Errorf("bad key"))
	if !errors.Is(e, ErrDecryptRequestFailed) {
		t.Error("errors.Is should match by business code")
	}

	// Different business codes → errors.Is returns false
	other := New(4001, "token not found")
	if errors.Is(e, other) {
		t.Error("different business codes should not match")
	}
}

func TestErrDecryptRequestFailed(t *testing.T) {
	if ErrDecryptRequestFailed.Code != CodeDecryptRequestFailed {
		t.Errorf("want Code=%d, got=%d", CodeDecryptRequestFailed, ErrDecryptRequestFailed.Code)
	}
}

func TestNewDecryptRequestFailed(t *testing.T) {
	cause := fmt.Errorf("nip44 decrypt failed")
	e := NewDecryptRequestFailed(cause)
	if e.Code != CodeDecryptRequestFailed {
		t.Errorf("want Code=%d, got=%d", CodeDecryptRequestFailed, e.Code)
	}
	if e.Err != cause {
		t.Errorf("expected the original error to be wrapped")
	}
}

func TestNewMissingPubkey(t *testing.T) {
	e := NewMissingPubkey()
	if e.Code != CodeMissingPubkey {
		t.Errorf("want Code=%d, got=%d", CodeMissingPubkey, e.Code)
	}
	if e.Msg == "" {
		t.Error("want a non-empty Message")
	}
	if e.Err != nil {
		t.Errorf("want Err=nil, got=%v", e.Err)
	}
}

func TestNewMissingUserAgent(t *testing.T) {
	e := NewMissingUserAgent()
	if e.Code != CodeDecryptRequestFailed {
		t.Errorf("want Code=%d, got=%d", CodeDecryptRequestFailed, e.Code)
	}
	if e.Msg == "" {
		t.Error("want a non-empty Message")
	}
	if e.Err != nil {
		t.Errorf("want Err=nil, got=%v", e.Err)
	}
}

func TestNewMissingEncryptKey(t *testing.T) {
	e := NewMissingEncryptKey()
	if e.Code != CodeDecryptRequestFailed {
		t.Errorf("want Code=%d, got=%d", CodeDecryptRequestFailed, e.Code)
	}
	if e.Msg == "" {
		t.Error("want a non-empty Message")
	}
	if e.Err != nil {
		t.Errorf("want Err=nil, got=%v", e.Err)
	}
}
