package apperror

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestFrom_UnknownErrorBecomesInternalWithoutLeaking(t *testing.T) {
	cause := errors.New("pq: password authentication failed for user secret")
	ae := From(cause)
	if ae.Code != CodeInternal || ae.HTTPStatus() != http.StatusInternalServerError {
		t.Fatalf("got %v / %d", ae.Code, ae.HTTPStatus())
	}
	if ae.Message != "An unexpected error occurred" {
		t.Fatalf("message leaked internal detail: %q", ae.Message)
	}
	if !errors.Is(ae, cause) {
		t.Fatal("cause should be preserved for logging")
	}
}

func TestFrom_PreservesWrappedAppError(t *testing.T) {
	orig := New(CodeNotFound, "User not found")
	ae := From(fmt.Errorf("service: %w", orig))
	if ae != orig || ae.HTTPStatus() != http.StatusNotFound {
		t.Fatalf("expected original app error, got %v", ae)
	}
}

func TestStatusMapping(t *testing.T) {
	for code, want := range statusByCode {
		if got := New(code, "x").HTTPStatus(); got != want {
			t.Errorf("%s: got %d want %d", code, got, want)
		}
	}
	if got := New(Code("UNKNOWN"), "x").HTTPStatus(); got != http.StatusInternalServerError {
		t.Errorf("unknown code: got %d", got)
	}
}
