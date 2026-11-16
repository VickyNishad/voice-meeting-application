package recordingname

import (
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	ist      = Location("Asia/Kolkata")
	meeting  = time.Date(2026, 11, 16, 9, 0, 30, 0, time.UTC) // 14:30:30 IST
	talking  = time.Date(2026, 11, 16, 9, 2, 5, 0, time.UTC)  // 14:32:05 IST
	recID    = uuid.MustParse("ab12cd34-5678-4abc-8def-0123456789ab")
	validKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9/_.-]{0,511}$`) // storage.checkKey
)

func ptt() Info {
	return Info{ID: recID, Type: "PTT", PublicAdminID: "ADM100001", PublicUserID: "USR100001",
		UserDisplayName: "Uma User", MeetingStartedAt: meeting, StartedAt: talking}
}

func complete() Info {
	return Info{ID: recID, Type: "COMPLETE", PublicAdminID: "ADM100001", MeetingStartedAt: meeting}
}

func TestCodes(t *testing.T) {
	if got := Code(ptt(), ist); got != "PTT-USR100001-20261116-143205" {
		t.Errorf("PTT code %q", got)
	}
	if got := Code(complete(), ist); got != "MTG-ADM100001-20261116-1430" {
		t.Errorf("COMPLETE code %q", got)
	}
}

func TestStorageKeys(t *testing.T) {
	p := StorageKey(ptt(), ist, ".ogg")
	if p != "ptt/ADM100001/2026-11-16/MTG-ADM100001-20261116-1430/USR100001_143205_ab12cd34.ogg" {
		t.Errorf("PTT key %q", p)
	}
	c := StorageKey(complete(), ist, ".ogg")
	if c != "complete/ADM100001/2026-11-16/MTG-ADM100001-20261116-1430_ab12cd34.ogg" {
		t.Errorf("COMPLETE key %q", c)
	}
	for _, k := range []string{p, c} {
		if !validKey.MatchString(k) {
			t.Errorf("key %q would be rejected by storage", k)
		}
	}
}

func TestKeysNeverContainNames(t *testing.T) {
	i := ptt()
	i.UserDisplayName = "Secret Name"
	if k := StorageKey(i, ist, ".ogg"); regexp.MustCompile(`(?i)secret|name`).MatchString(k) {
		t.Fatalf("storage key contains the display name: %q", k)
	}
}

func TestDownloadNames(t *testing.T) {
	if got := DownloadName(ptt(), ist, ".ogg"); got != "PTT_USR100001_Uma-User_2026-11-16_14-32-05.ogg" {
		t.Errorf("PTT download %q", got)
	}
	if got := DownloadName(complete(), ist, ".ogg"); got != "MEETING_MTG-ADM100001-20261116-1430.ogg" {
		t.Errorf("COMPLETE download %q", got)
	}
	i := ptt()
	i.UserDisplayName = `Rāj / "Kumar" <x>`
	if got := DownloadName(i, ist, ".ogg"); !regexp.MustCompile(`^PTT_USR100001_[A-Za-z0-9-]+_2026`).MatchString(got) {
		t.Errorf("unsafe characters kept: %q", got)
	}
}

func TestFallbacksAndTimeZones(t *testing.T) {
	i := ptt()
	i.PublicAdminID, i.PublicUserID = "", ""
	if k := StorageKey(i, ist, ".ogg"); !validKey.MatchString(k) || !regexp.MustCompile(`^ptt/ADMIN/.*/USER_`).MatchString(k) {
		t.Errorf("fallback key %q", k)
	}
	if Location("Not/AZone") != time.UTC || Location("") != time.UTC {
		t.Error("unknown zones must fall back to UTC")
	}
	if got := Code(ptt(), time.UTC); got != "PTT-USR100001-20261116-090205" {
		t.Errorf("UTC code %q", got)
	}
}
