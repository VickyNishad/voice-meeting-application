package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"voicemeetingplatform/backend/internal/handler"
)

func newTestRouter() http.Handler {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ok := handler.CheckerFunc(func(context.Context) error { return nil })
	return NewRouter(Deps{
		Log:                log,
		CORSAllowedOrigins: []string{"http://localhost:58100"},
		Health:             handler.NewHealthHandler(log, time.Second, map[string]handler.Checker{"postgres": ok}),
	})
}

func TestRouter_ProbesAndVersionedHealth(t *testing.T) {
	r := newTestRouter()
	for _, path := range []string{"/livez", "/readyz", "/api/v1/health"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || rec.Header().Get("X-Request-ID") == "" {
			t.Errorf("%s: status %d, request id %q", path, rec.Code, rec.Header().Get("X-Request-ID"))
		}
	}
}

func TestRouter_NotFoundAndMethodNotAllowedUseEnvelope(t *testing.T) {
	r := newTestRouter()

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nope", nil))
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), `"code":"NOT_FOUND"`) {
		t.Fatalf("404: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/livez", nil))
	if rec.Code != 405 || !strings.Contains(rec.Body.String(), `"code":"METHOD_NOT_ALLOWED"`) {
		t.Fatalf("405: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRouter_CORS(t *testing.T) {
	r := newTestRouter()
	preflight := func(origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodOptions, "/api/v1/health", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", http.MethodGet)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	if got := preflight("http://localhost:58100").Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:58100" {
		t.Errorf("allowed origin not echoed: %q", got)
	}
	if got := preflight("https://evil.example").Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("disallowed origin was allowed: %q", got)
	}
}
