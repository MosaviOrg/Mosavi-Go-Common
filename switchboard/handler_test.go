package switchboard

import (
	"errors"
	"testing"
)

// TestRetryableErrorIsErrRetry verifies that errors.Is matches ErrRetry.
func TestRetryableErrorIsErrRetry(t *testing.T) {
	base := errors.New("upstream timeout")
	wrapped := &RetryableError{Err: base}

	if !errors.Is(wrapped, ErrRetry) {
		t.Fatal("RetryableError should match ErrRetry")
	}
	// The Unwrap chain reaches the underlying error
	if !errors.Is(wrapped, base) {
		t.Fatal("RetryableError should unwrap to underlying error")
	}
	// It must not match ErrDrop by mistake
	if errors.Is(wrapped, ErrDrop) {
		t.Fatal("RetryableError must not match ErrDrop")
	}
}

// TestPermanentErrorIsErrDrop verifies that errors.Is matches ErrDrop.
func TestPermanentErrorIsErrDrop(t *testing.T) {
	base := errors.New("invalid pubkey format")
	wrapped := &PermanentError{Err: base}

	if !errors.Is(wrapped, ErrDrop) {
		t.Fatal("PermanentError should match ErrDrop")
	}
	if !errors.Is(wrapped, base) {
		t.Fatal("PermanentError should unwrap to underlying error")
	}
	if errors.Is(wrapped, ErrRetry) {
		t.Fatal("PermanentError must not match ErrRetry")
	}
}

// TestErrorMessages verifies that Error() does not panic and is nil-safe.
func TestErrorMessages(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"RetryableError with err", &RetryableError{Err: errors.New("x")}},
		{"RetryableError nil err", &RetryableError{}},
		{"PermanentError with err", &PermanentError{Err: errors.New("y")}},
		{"PermanentError nil err", &PermanentError{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if msg := c.err.Error(); msg == "" {
				t.Fatal("Error() should not return empty string")
			}
		})
	}
}
