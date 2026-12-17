package switchboard

import (
	"context"
	"errors"
	"fmt"
)

// Handler is the set of event callbacks provided by the application.
//
// All fields are optional - nil means no interest in that kind of event, and the SDK acknowledges and discards such events automatically.
// This "partial subscription" model lets a service care about presence only or about client_message only,
// without having to supply noop implementations for callbacks it does not need.
//
// The return value of a callback decides whether the stream entry is acknowledged: nil and ErrDrop / PermanentError acknowledge it;
// any other error (including ErrRetry / RetryableError) or a panic leaves it to be retried after svcstream.Reclaim, until svcstream.MaxAge.
type Handler struct {
	// OnPresence receives client online / offline events.
	OnPresence func(ctx context.Context, ev PresenceEvent) error

	// OnClientMessage receives business messages sent by clients through Switchboard.
	OnClientMessage func(ctx context.Context, env ClientEnvelope) error
}

// ErrRetry means the message needs to be retried.
// The SDK leaves the stream entry unacknowledged, and it is retried after svcstream.Reclaim.
//
// For transient failures (network jitter / a downstream dependency temporarily unavailable) the application should return this error or wrap it as a RetryableError.
var ErrRetry = errors.New("switchboard: retry message")

// ErrDrop means the message should be dropped permanently.
// The SDK acknowledges the stream entry immediately and the message is not redelivered.
//
// For permanent errors (invalid protocol fields / messages that the business should not process) the application should return this error or wrap it as a PermanentError
// to avoid wasting work on endless retries.
var ErrDrop = errors.New("switchboard: drop message")

// RetryableError wraps an underlying error and marks the message for retry.
// It is equivalent to returning ErrRetry but can carry the cause for easier log tracing.
type RetryableError struct {
	// Err is the underlying cause, used for logging.
	Err error
}

// Error implements the error interface.
func (e *RetryableError) Error() string {
	if e == nil || e.Err == nil {
		return "switchboard: retryable error"
	}
	return fmt.Sprintf("switchboard: retryable: %v", e.Err)
}

// Unwrap exposes the underlying error to support errors.Is / errors.As.
func (e *RetryableError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is makes errors.Is(err, ErrRetry) return true.
func (e *RetryableError) Is(target error) bool {
	return target == ErrRetry
}

// PermanentError wraps an underlying error and marks the message as unrecoverable, to be dropped.
// It is equivalent to returning ErrDrop but can carry the cause for easier log tracing.
type PermanentError struct {
	// Err is the underlying cause.
	Err error
}

// Error implements the error interface.
func (e *PermanentError) Error() string {
	if e == nil || e.Err == nil {
		return "switchboard: permanent error"
	}
	return fmt.Sprintf("switchboard: permanent: %v", e.Err)
}

// Unwrap exposes the underlying error to support errors.Is / errors.As.
func (e *PermanentError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is makes errors.Is(err, ErrDrop) return true.
func (e *PermanentError) Is(target error) bool {
	return target == ErrDrop
}
