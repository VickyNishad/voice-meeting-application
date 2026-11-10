// Package phone validates and normalises mobile numbers. Only Indian mobile
// numbers are accepted (product decision 2026-11-10, Users and Admins); they are
// stored in E.164 form, e.g. "+919876543210".
package phone

import (
	"errors"
	"strings"
)

// ErrInvalid is returned for anything that is not an Indian mobile number.
var ErrInvalid = errors.New("must be an Indian mobile number: 10 digits starting with 6, 7, 8 or 9 (e.g. 98765 43210)")

// NormalizeIndianMobile parses a human-entered Indian mobile number and returns
// it in E.164 form ("+91" + 10 digits). Accepted inputs, with optional spaces,
// hyphens, dots or parentheses between digits:
//
//	9876543210, 09876543210, 919876543210, +919876543210, +91 98765 43210
//
// The 10-digit number must start with 6, 7, 8 or 9 (Indian mobile ranges).
// Letters, extensions and any other country code are rejected.
func NormalizeIndianMobile(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 32 {
		return "", ErrInvalid
	}
	plus := strings.HasPrefix(s, "+")
	if plus {
		s = s[1:]
	}
	var d strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			d.WriteRune(r)
		case strings.ContainsRune(" -().", r):
		default:
			return "", ErrInvalid
		}
	}
	digits := d.String()
	switch {
	case plus: // +91XXXXXXXXXX only
		if len(digits) != 12 || !strings.HasPrefix(digits, "91") {
			return "", ErrInvalid
		}
		digits = digits[2:]
	case len(digits) == 12 && strings.HasPrefix(digits, "91"):
		digits = digits[2:]
	case len(digits) == 11 && digits[0] == '0': // national trunk prefix
		digits = digits[1:]
	}
	if len(digits) != 10 || digits[0] < '6' {
		return "", ErrInvalid
	}
	return "+91" + digits, nil
}
