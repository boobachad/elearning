package apperr

import (
	"errors"
	"net/http"
)

// Error is the canonical domain error carrying an HTTP status code, stable
// machine-readable code, user-facing message, and optional wrapped cause.
type Error struct {
	Status  int
	Code    string
	Message string
	Err     error
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		if e.Message != "" {
			return e.Message + ": " + e.Err.Error()
		}
		return e.Err.Error()
	}
	return e.Message
}

// Unwrap returns the wrapped underlying error for errors.Is / errors.As.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// New constructs a domain Error with the given HTTP status, code, and message.
func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Wrap constructs a domain Error wrapping an underlying error.
func Wrap(status int, code, message string, err error) *Error {
	return &Error{Status: status, Code: code, Message: message, Err: err}
}

// BadRequest returns a 400 Bad Request domain Error.
func BadRequest(code, message string) *Error {
	return New(http.StatusBadRequest, code, message)
}

// Unauthorized returns a 401 Unauthorized domain Error.
func Unauthorized(code, message string) *Error {
	return New(http.StatusUnauthorized, code, message)
}

// Forbidden returns a 403 Forbidden domain Error.
func Forbidden(code, message string) *Error {
	return New(http.StatusForbidden, code, message)
}

// NotFound returns a 404 Not Found domain Error.
func NotFound(code, message string) *Error {
	return New(http.StatusNotFound, code, message)
}

// Conflict returns a 409 Conflict domain Error.
func Conflict(code, message string) *Error {
	return New(http.StatusConflict, code, message)
}

// Internal returns a 500 Internal Server Error domain Error wrapping err.
func Internal(code, message string, err error) *Error {
	return Wrap(http.StatusInternalServerError, code, message, err)
}

// As extracts the first *Error in err's unwrap chain.
func As(err error) (*Error, bool) {
	if target, ok := errors.AsType[*Error](err); ok {
		return target, true
	}
	return nil, false
}
