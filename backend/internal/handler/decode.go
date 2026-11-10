package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/repository"
)

// decodeJSON strictly decodes a JSON body: unknown fields, trailing data and
// non-JSON content types are rejected.
func decodeJSON(r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		return apperror.New(apperror.CodeBadRequest, "Content-Type must be application/json")
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		switch {
		case errors.As(err, &maxErr):
			return apperror.New(apperror.CodeBadRequest, "Request body is too large")
		case errors.Is(err, io.EOF):
			return apperror.New(apperror.CodeBadRequest, "Request body is required")
		default:
			var ute *json.UnmarshalTypeError
			if errors.As(err, &ute) && ute.Field != "" {
				return apperror.Validation(apperror.FieldError{Field: ute.Field, Message: "has an invalid type"})
			}
			if f, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
				return apperror.Validation(apperror.FieldError{Field: strings.Trim(f, `"`), Message: "is not allowed"})
			}
			return apperror.New(apperror.CodeBadRequest, "Request body is not valid JSON")
		}
	}
	if dec.More() {
		return apperror.New(apperror.CodeBadRequest, "Request body must contain a single JSON object")
	}
	return nil
}

// Optional distinguishes "absent", "null" and a value in JSON PATCH bodies.
type Optional[T any] struct {
	Set   bool
	Null  bool
	Value T
}

// UnmarshalJSON implements json.Unmarshaler.
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Null = true
		return nil
	}
	return json.Unmarshal(b, &o.Value)
}

func pathUUID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		// Malformed IDs are indistinguishable from missing resources.
		return uuid.Nil, apperror.New(apperror.CodeNotFound, "Resource not found")
	}
	return id, nil
}

func queryUUID(r *http.Request, name string) (*uuid.UUID, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, apperror.Validation(apperror.FieldError{Field: name, Message: "must be a UUID"})
	}
	return &id, nil
}

func queryTime(r *http.Request, name string) (*time.Time, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, apperror.Validation(apperror.FieldError{Field: name, Message: "must be an RFC 3339 timestamp"})
	}
	return &t, nil
}

func queryPage(r *http.Request) (repository.Page, error) {
	q := r.URL.Query()
	p := repository.Page{Number: 1, Size: 20}
	var v []apperror.FieldError
	if s := q.Get("page"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			v = append(v, apperror.FieldError{Field: "page", Message: "must be a positive integer"})
		}
		p.Number = n
	}
	if s := q.Get("pageSize"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 100 {
			v = append(v, apperror.FieldError{Field: "pageSize", Message: "must be between 1 and 100"})
		}
		p.Size = n
	}
	if len(v) > 0 {
		return p, apperror.Validation(v...)
	}
	return p, nil
}

func principal(r *http.Request) auth.Principal {
	p, _ := auth.PrincipalFrom(r.Context())
	return p
}
