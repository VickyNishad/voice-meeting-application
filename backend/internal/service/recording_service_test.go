package service

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
)

// Signature checks happen before any database access, so a nil Deps is safe here.
func TestRecordingURL_ExpiredOrTamperedLinksAreRejected(t *testing.T) {
	s := NewRecordingService(nil, []byte("test-key"), time.Minute)
	now := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return now }
	id := uuid.New()
	exp := now.Add(-time.Second).Unix() // already expired
	cases := map[string]struct {
		exp, sig string
		dl       bool
	}{
		"expired":       {exp: itoa(exp), sig: s.sign(id, exp, false)},
		"bad signature": {exp: itoa(now.Add(time.Minute).Unix()), sig: "00"},
		"flag flipped":  {exp: itoa(now.Add(time.Minute).Unix()), sig: s.sign(id, now.Add(time.Minute).Unix(), false), dl: true},
		"other id":      {exp: itoa(now.Add(time.Minute).Unix()), sig: s.sign(uuid.New(), now.Add(time.Minute).Unix(), false)},
		"bad expiry":    {exp: "soon", sig: s.sign(id, 0, false)},
		"no signature":  {exp: itoa(now.Add(time.Minute).Unix())},
	}
	for name, c := range cases {
		_, err := s.Content(context.Background(), id, c.exp, c.sig, c.dl)
		var ae *apperror.Error
		if !errors.As(err, &ae) || ae.Code != apperror.CodeForbidden {
			t.Errorf("%s: want FORBIDDEN, got %v", name, err)
		}
	}
}

func TestRecordingURL_KeyIsDomainSeparated(t *testing.T) {
	a := NewRecordingService(nil, []byte("k1"), time.Minute)
	b := NewRecordingService(nil, []byte("k2"), time.Minute)
	id := uuid.New()
	if a.sign(id, 1, false) == b.sign(id, 1, false) {
		t.Fatal("different signing keys must give different signatures")
	}
	if string(a.key) == "k1" {
		t.Fatal("the JWT key must not be used directly for URL signatures")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
