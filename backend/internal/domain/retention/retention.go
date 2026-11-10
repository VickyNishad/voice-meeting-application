// Package retention holds the recording-retention business rules
// (ADR-0001 §2 and §7). It is pure domain logic with no I/O.
package retention

import (
	"fmt"
	"time"
)

// TechnicalMaxDays is the database's technical ceiling (keeps expiry timestamps
// representable). It is not a legal or business limit.
const TechnicalMaxDays = 1_000_000

// Limits are optional business bounds configured after legal review.
// A nil bound means "not configured" — no limit is applied.
type Limits struct {
	MinDays *int
	MaxDays *int
}

// Validate checks that Limits are internally consistent.
func (l Limits) Validate() error {
	if l.MinDays != nil && (*l.MinDays < 1 || *l.MinDays > TechnicalMaxDays) {
		return fmt.Errorf("retention minimum must be between 1 and %d days", TechnicalMaxDays)
	}
	if l.MaxDays != nil && (*l.MaxDays < 1 || *l.MaxDays > TechnicalMaxDays) {
		return fmt.Errorf("retention maximum must be between 1 and %d days", TechnicalMaxDays)
	}
	if l.MinDays != nil && l.MaxDays != nil && *l.MinDays > *l.MaxDays {
		return fmt.Errorf("retention minimum (%d) exceeds maximum (%d)", *l.MinDays, *l.MaxDays)
	}
	return nil
}

// Violation describes why a retention value is not acceptable.
type Violation struct {
	Reason string
}

func (v *Violation) Error() string { return v.Reason }

// CheckDays validates a retention value against the technical range and any
// configured limits. It returns nil when the value is acceptable.
//
// It is used both when an Admin submits a policy and again when a meeting is
// started, so an existing policy that falls outside newly introduced limits is
// reported as invalid rather than silently honoured.
func CheckDays(days int, l Limits) *Violation {
	if days < 1 || days > TechnicalMaxDays {
		return &Violation{Reason: fmt.Sprintf("retention_days must be between 1 and %d", TechnicalMaxDays)}
	}
	if l.MinDays != nil && days < *l.MinDays {
		return &Violation{Reason: fmt.Sprintf("retention_days must be at least %d", *l.MinDays)}
	}
	if l.MaxDays != nil && days > *l.MaxDays {
		return &Violation{Reason: fmt.Sprintf("retention_days must be at most %d", *l.MaxDays)}
	}
	return nil
}

// ExpiresAt computes a recording's expiry. Mirrors the database trigger
// (recordings_before_insert), which remains the source of truth.
func ExpiresAt(createdAt time.Time, days int) time.Time {
	return createdAt.AddDate(0, 0, days)
}
