package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func ok() Checker { return CheckerFunc(func(context.Context) error { return nil }) }

func TestReady_AllHealthy(t *testing.T) {
	h := NewHealthHandler(testLogger(), time.Second, map[string]Checker{"postgres": ok(), "redis": ok()})
	rec := httptest.NewRecorder()
	h.Ready(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data struct {
			Dependencies []dependencyStatus `json:"dependencies"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data.Dependencies) != 2 || body.Data.Dependencies[0].Name != "postgres" {
		t.Fatalf("unexpected deps: %+v", body.Data.Dependencies)
	}
}

func TestReady_FailureHidesInternalError(t *testing.T) {
	bad := CheckerFunc(func(context.Context) error { return errors.New("dial tcp 10.1.2.3:6379: refused") })
	h := NewHealthHandler(testLogger(), time.Second, map[string]Checker{"postgres": ok(), "redis": bad})
	rec := httptest.NewRecorder()
	h.Ready(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(body, `"SERVICE_UNAVAILABLE"`) {
		t.Fatalf("unexpected: %d %s", rec.Code, body)
	}
	if strings.Contains(body, "10.1.2.3") {
		t.Fatal("internal error detail leaked")
	}
}

func TestReady_RespectsTimeout(t *testing.T) {
	slow := CheckerFunc(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	h := NewHealthHandler(testLogger(), 50*time.Millisecond, map[string]Checker{"slow": slow})
	start := time.Now()
	rec := httptest.NewRecorder()
	h.Ready(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable || time.Since(start) > time.Second {
		t.Fatalf("timeout not enforced: %d after %v", rec.Code, time.Since(start))
	}
}

func TestLive_NoDependencies(t *testing.T) {
	h := NewHealthHandler(testLogger(), time.Second, nil)
	rec := httptest.NewRecorder()
	h.Live(rec, httptest.NewRequest(http.MethodGet, "/livez", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
}
