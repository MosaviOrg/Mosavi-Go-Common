package xerror

import "fmt"

// Error is the business error type
// Services carry the business error code in the Code field; the HTTP status code is always 200
type Error struct {
	Code int    // business error code (e.g. 6409)
	Msg  string // error description (same field name as each service's xerror.Error.Msg)
	Err  error  // original error (for tracing)
}

// Error implements the error interface
func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("[%d] %s: %v", e.Code, e.Msg, e.Err)
	}
	return fmt.Sprintf("[%d] %s", e.Code, e.Msg)
}

// Is supports matching by business code
// errors.Is(NewDecryptRequestFailed(err), ErrDecryptRequestFailed) returns true
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && e.Code == t.Code
}

// Unwrap supports errors.As and tracing the original error
func (e *Error) Unwrap() error {
	return e.Err
}

// New creates a business error
func New(code int, message string) *Error {
	return &Error{Code: code, Msg: message}
}

// Wrap wraps the original error into a business error
func Wrap(code int, message string, err error) *Error {
	return &Error{Code: code, Msg: message, Err: err}
}
