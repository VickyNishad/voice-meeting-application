package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"voicemeetingplatform/backend/internal/apperror"
)

func newReq() *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	return r.WithContext(WithRequestID(r.Context(), "req-123"))
}

func TestOK_Envelope(t *testing.T) {
	rec := httptest.NewRecorder()
	OK(rec, newReq(), "done", map[string]int{"n": 1})

	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 200 || got["success"] != true || got["message"] != "done" || got["requestId"] != "req-123" {
		t.Fatalf("bad envelope: %d %v", rec.Code, got)
	}
	if got["data"].(map[string]any)["n"].(float64) != 1 {
		t.Fatalf("bad data: %v", got["data"])
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("expected no-store")
	}
}

func TestOK_NilDataIsEmptyObject(t *testing.T) {
	rec := httptest.NewRecorder()
	OK(rec, newReq(), "ok", nil)
	if !strings.Contains(rec.Body.String(), `"data":{}`) {
		t.Fatalf("expected empty object data, got %s", rec.Body.String())
	}
}

func TestError_ValidationEnvelope(t *testing.T) {
	rec := httptest.NewRecorder()
	Error(rec, newReq(), nil, apperror.Validation(apperror.FieldError{Field: "username", Message: "required"}))

	var got ErrorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusUnprocessableEntity || got.Success || got.Error.Code != apperror.CodeValidation ||
		len(got.Error.Details) != 1 || got.RequestID != "req-123" {
		t.Fatalf("bad envelope: %d %+v", rec.Code, got)
	}
}

func TestError_InternalDoesNotLeak(t *testing.T) {
	rec := httptest.NewRecorder()
	Error(rec, newReq(), nil, errors.New("dial tcp 10.0.0.5:5432: secret internal detail"))
	body := rec.Body.String()
	if rec.Code != 500 || strings.Contains(body, "10.0.0.5") || strings.Contains(body, "secret") {
		t.Fatalf("internal detail leaked: %d %s", rec.Code, body)
	}
	if !strings.Contains(body, `"details":[]`) {
		t.Fatalf("details should be an empty array: %s", body)
	}
}
