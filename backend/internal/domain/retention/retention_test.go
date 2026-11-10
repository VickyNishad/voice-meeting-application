package retention

import (
	"testing"
	"time"
)

func ptr(n int) *int { return &n }

func TestCheckDays_NoConfiguredLimits(t *testing.T) {
	for _, d := range []int{1, 30, 3650, TechnicalMaxDays} {
		if v := CheckDays(d, Limits{}); v != nil {
			t.Errorf("%d: unexpected violation %v", d, v)
		}
	}
	for _, d := range []int{0, -5, TechnicalMaxDays + 1} {
		if CheckDays(d, Limits{}) == nil {
			t.Errorf("%d: expected technical-range violation", d)
		}
	}
}

func TestCheckDays_ConfiguredLimits(t *testing.T) {
	l := Limits{MinDays: ptr(7), MaxDays: ptr(365)}
	cases := map[int]bool{6: false, 7: true, 365: true, 366: false}
	for d, ok := range cases {
		if got := CheckDays(d, l) == nil; got != ok {
			t.Errorf("%d: valid=%v, want %v", d, got, ok)
		}
	}
}

func TestLimits_Validate(t *testing.T) {
	if err := (Limits{}).Validate(); err != nil {
		t.Fatalf("empty limits should be valid: %v", err)
	}
	if err := (Limits{MinDays: ptr(30), MaxDays: ptr(10)}).Validate(); err == nil {
		t.Fatal("min > max should be invalid")
	}
	if err := (Limits{MinDays: ptr(0)}).Validate(); err == nil {
		t.Fatal("min 0 should be invalid")
	}
}

func TestExpiresAt(t *testing.T) {
	c := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	if got := ExpiresAt(c, 30); !got.Equal(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %v", got)
	}
}
