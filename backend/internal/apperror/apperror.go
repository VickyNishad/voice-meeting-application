// Package apperror defines the application error model used across services
// and translated to HTTP responses in exactly one place (handler/respond.go).
//
// Services return *Error for expected, client-visible failures. Any other
// error is treated as internal: its message is logged but never exposed.
package apperror

import (
	"errors"
	"fmt"
	"net/http"
)

// Code is a stable, machine-readable error identifier returned to clients.
type Code string

const (
	CodeValidation       Code = "VALIDATION_FAILED"
	CodeBadRequest       Code = "BAD_REQUEST"
	CodeUnauthenticated  Code = "UNAUTHENTICATED"
	CodeForbidden        Code = "FORBIDDEN"
	CodeNotFound         Code = "NOT_FOUND"
	CodeMethodNotAllowed Code = "METHOD_NOT_ALLOWED"
	CodeConflict         Code = "CONFLICT"
	CodeRateLimited      Code = "RATE_LIMITED"
	CodeUnavailable      Code = "SERVICE_UNAVAILABLE"
	CodeInternal         Code = "INTERNAL_ERROR"

	// Domain-specific codes. Clients branch on these to show guided messages.
	CodeRetentionPolicyRequired Code = "RETENTION_POLICY_REQUIRED"
	CodeRetentionPolicyInvalid  Code = "RETENTION_POLICY_INVALID"
	CodeMeetingAlreadyActive    Code = "MEETING_ALREADY_ACTIVE"
	CodeMeetingNotLive          Code = "MEETING_NOT_LIVE"
	CodeMeetingFull             Code = "MEETING_FULL"
	CodePasswordChangeRequired  Code = "PASSWORD_CHANGE_REQUIRED"

	// Server-enforced PTT (ADR-0005).
	CodePTTMuted         Code = "PTT_MUTED"
	CodePTTGlobalMuted   Code = "PTT_GLOBAL_MUTED"
	CodePTTNotInMeeting  Code = "PTT_NOT_IN_MEETING"
	CodePTTSequenceStale Code = "PTT_SEQUENCE_STALE"
	CodePTTNotActive     Code = "PTT_NOT_ACTIVE"
	CodePTTGrantFailed   Code = "PTT_GRANT_FAILED"
)

var statusByCode = map[Code]int{
	CodeValidation:       http.StatusUnprocessableEntity,
	CodeBadRequest:       http.StatusBadRequest,
	CodeUnauthenticated:  http.StatusUnauthorized,
	CodeForbidden:        http.StatusForbidden,
	CodeNotFound:         http.StatusNotFound,
	CodeMethodNotAllowed: http.StatusMethodNotAllowed,
	CodeConflict:         http.StatusConflict,
	CodeRateLimited:      http.StatusTooManyRequests,
	CodeUnavailable:      http.StatusServiceUnavailable,
	CodeInternal:         http.StatusInternalServerError,

	CodeRetentionPolicyRequired: http.StatusConflict,
	CodeRetentionPolicyInvalid:  http.StatusConflict,
	CodeMeetingAlreadyActive:    http.StatusConflict,
	CodeMeetingNotLive:          http.StatusConflict,
	CodeMeetingFull:             http.StatusConflict,
	CodePasswordChangeRequired:  http.StatusForbidden,

	CodePTTMuted:         http.StatusForbidden,
	CodePTTGlobalMuted:   http.StatusForbidden,
	CodePTTNotInMeeting:  http.StatusConflict,
	CodePTTSequenceStale: http.StatusConflict,
	CodePTTNotActive:     http.StatusConflict,
	CodePTTGrantFailed:   http.StatusServiceUnavailable,
}

// FieldError describes a single validation problem.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error is a client-visible application error.
type Error struct {
	Code    Code
	Message string       // safe to show to clients
	Details []FieldError // optional validation details
	cause   error        // internal cause; logged, never exposed
}

func (e *Error) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.cause }

// HTTPStatus maps the error code to an HTTP status.
func (e *Error) HTTPStatus() int {
	if s, ok := statusByCode[e.Code]; ok {
		return s
	}
	return http.StatusInternalServerError
}

// New creates an application error.
func New(code Code, message string) *Error { return &Error{Code: code, Message: message} }

// Wrap creates an application error carrying an internal cause.
func Wrap(cause error, code Code, message string) *Error {
	return &Error{Code: code, Message: message, cause: cause}
}

// Validation creates a validation error with field details.
func Validation(details ...FieldError) *Error {
	return &Error{Code: CodeValidation, Message: "Request validation failed", Details: details}
}

// From converts any error to an *Error. Unknown errors become CodeInternal
// with a generic message so internal details never leak to clients.
func From(err error) *Error {
	var ae *Error
	if errors.As(err, &ae) {
		return ae
	}
	return &Error{Code: CodeInternal, Message: "An unexpected error occurred", cause: err}
}

// AllCodes returns every defined error code (used to keep the OpenAPI
// contract's ErrorCode enum in sync with the backend).
func AllCodes() []Code {
	out := make([]Code, 0, len(statusByCode))
	for c := range statusByCode {
		out = append(out, c)
	}
	return out
}
