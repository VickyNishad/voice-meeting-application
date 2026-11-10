package phone

import "testing"

func TestNormalizeIndianMobile(t *testing.T) {
	valid := map[string]string{
		"+91 98765 43210": "+919876543210",
		"+91-98765-43210": "+919876543210",
		"+919876543210":   "+919876543210",
		"9876543210":      "+919876543210",
		" 98765 43210 ":   "+919876543210",
		"09876543210":     "+919876543210",
		"919876543210":    "+919876543210",
		"+91 60000 00000": "+916000000000",
		"7012345678":      "+917012345678",
		"8012345678":      "+918012345678",
	}
	for in, want := range valid {
		got, err := NormalizeIndianMobile(in)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	invalid := []string{
		"",
		"+44 7911 123456",   // not India
		"+1 (415) 555-2671", // not India
		"+9198765432",       // too short
		"+9198765432101",    // too long
		"5876543210",        // Indian mobiles start with 6-9
		"0123456789",        // landline-like / starts with 0
		"98765 4321",        // 9 digits
		"0091 9876543210",   // international prefix instead of '+'
		"+91 98765 43210x",  // garbage
		"98765-43210 ext 1", // extension
		"+ 91",
	}
	for _, in := range invalid {
		if got, err := NormalizeIndianMobile(in); err == nil {
			t.Errorf("%q: expected error, got %q", in, got)
		}
	}
}
