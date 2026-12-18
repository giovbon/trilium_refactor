// Package service implements the backend's business logic: authentication,
// notes, branches, attributes, revisions, attachments, search and options.
package service

import "fmt"

// Error is an application error with an HTTP status and a client-facing message.
type Error struct {
	Status  int
	Message string
	// Details, when non-nil, are merged into the JSON error body after "message".
	Details map[string]any
}

func (e *Error) Error() string {
	return e.Message
}

// Validation builds a 400 error.
func Validation(format string, args ...any) *Error {
	return &Error{Status: 400, Message: fmt.Sprintf(format, args...)}
}

// NotFound builds a 404 error.
func NotFound(format string, args ...any) *Error {
	return &Error{Status: 404, Message: fmt.Sprintf(format, args...)}
}

// Conflict builds a 409 error.
func Conflict(format string, args ...any) *Error {
	return &Error{Status: 409, Message: fmt.Sprintf(format, args...)}
}

// Forbidden builds a 403 error.
func Forbidden(format string, args ...any) *Error {
	return &Error{Status: 403, Message: fmt.Sprintf(format, args...)}
}

// Unauthorized builds a 401 error.
func Unauthorized(format string, args ...any) *Error {
	return &Error{Status: 401, Message: fmt.Sprintf(format, args...)}
}
