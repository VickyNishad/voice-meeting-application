// Package httpx contains the single, centralized HTTP response contract used
// by every handler and middleware:
//
//	success: {"success":true,  "message":..., "data":...,  "requestId":...}
//	failure: {"success":false, "message":..., "error":{"code":...,"details":[...]}, "requestId":...}
package httpx

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"voicemeetingplatform/backend/internal/apperror"
)

type ctxKey int

const requestIDKey ctxKey = iota

// WithRequestID stores the request ID in ctx.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

// RequestID returns the request ID stored in ctx, or "".
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// SuccessEnvelope is the success response body.
type SuccessEnvelope struct {
	Success   bool   `json:"success"`
	Message   string `json:"message"`
	Data      any    `json:"data"`
	RequestID string `json:"requestId"`
}

// ErrorBody is the "error" member of a failure response.
type ErrorBody struct {
	Code    apperror.Code         `json:"code"`
	Details []apperror.FieldError `json:"details"`
}

// ErrorEnvelope is the failure response body.
type ErrorEnvelope struct {
	Success   bool      `json:"success"`
	Message   string    `json:"message"`
	Error     ErrorBody `json:"error"`
	RequestID string    `json:"requestId"`
}

// OK writes a 200 success response.
func OK(w http.ResponseWriter, r *http.Request, message string, data any) {
	JSON(w, r, http.StatusOK, message, data)
}

// JSON writes a success response with the given status.
func JSON(w http.ResponseWriter, r *http.Request, status int, message string, data any) {
	if data == nil {
		data = struct{}{}
	}
	write(w, status, SuccessEnvelope{Success: true, Message: message, Data: data, RequestID: RequestID(r.Context())})
}

// Error converts err to the failure envelope. Internal errors are logged with
// their cause; clients receive only the safe message and code.
func Error(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	ae := apperror.From(err)
	status := ae.HTTPStatus()
	if status >= http.StatusInternalServerError && log != nil {
		log.ErrorContext(r.Context(), "request failed",
			slog.String("request_id", RequestID(r.Context())),
			slog.String("code", string(ae.Code)),
			slog.Any("error", err),
		)
	}
	details := ae.Details
	if details == nil {
		details = []apperror.FieldError{}
	}
	write(w, status, ErrorEnvelope{
		Success:   false,
		Message:   ae.Message,
		Error:     ErrorBody{Code: ae.Code, Details: details},
		RequestID: RequestID(r.Context()),
	})
}

func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
