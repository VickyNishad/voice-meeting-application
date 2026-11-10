// Package handler contains thin HTTP handlers. Handlers decode and validate
// transport input, call services, and write responses via httpx. They contain
// no business logic.
package handler

import (
	"context"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/httpx"
)

// Checker reports whether a dependency is reachable.
type Checker interface {
	Check(ctx context.Context) error
}

// CheckerFunc adapts a function to Checker.
type CheckerFunc func(ctx context.Context) error

func (f CheckerFunc) Check(ctx context.Context) error { return f(ctx) }

// HealthHandler serves liveness and readiness probes.
type HealthHandler struct {
	checkers map[string]Checker
	timeout  time.Duration
	log      *slog.Logger
}

// NewHealthHandler creates a handler checking the named dependencies.
func NewHealthHandler(log *slog.Logger, timeout time.Duration, checkers map[string]Checker) *HealthHandler {
	return &HealthHandler{checkers: checkers, timeout: timeout, log: log}
}

// Live reports that the process is running. It never checks dependencies,
// so a database outage does not cause orchestrators to restart the API.
func (h *HealthHandler) Live(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, r, "alive", map[string]string{"status": "ok"})
}

type dependencyStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// Ready checks every dependency concurrently. Failure details are logged but
// only "ok"/"unavailable" is exposed to callers.
func (h *HealthHandler) Ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	type result struct {
		name string
		err  error
	}
	results := make(chan result, len(h.checkers))
	for name, c := range h.checkers {
		go func() { results <- result{name, c.Check(ctx)} }()
	}

	deps := make([]dependencyStatus, 0, len(h.checkers))
	healthy := true
	for range h.checkers {
		res := <-results
		status := "ok"
		if res.err != nil {
			healthy = false
			status = "unavailable"
			h.log.WarnContext(r.Context(), "readiness check failed",
				slog.String("dependency", res.name), slog.Any("error", res.err))
		}
		deps = append(deps, dependencyStatus{Name: res.name, Status: status})
	}
	sort.Slice(deps, func(i, j int) bool { return deps[i].Name < deps[j].Name })

	if !healthy {
		httpx.Error(w, r, nil, &apperror.Error{
			Code:    apperror.CodeUnavailable,
			Message: "One or more dependencies are unavailable",
			Details: toFieldErrors(deps),
		})
		return
	}
	httpx.OK(w, r, "ready", map[string]any{"status": "ok", "dependencies": deps})
}

func toFieldErrors(deps []dependencyStatus) []apperror.FieldError {
	out := make([]apperror.FieldError, 0, len(deps))
	for _, d := range deps {
		out = append(out, apperror.FieldError{Field: d.Name, Message: d.Status})
	}
	return out
}
