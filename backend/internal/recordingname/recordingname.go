// Package recordingname gives every recording a human-readable identifier,
// used consistently for its storage key (file name on disk / in S3), the code
// shown in the Recording Library and the name of a downloaded file:
//
//	PTT      code      PTT-USR100001-20261116-143205        (User ID + time the User started talking)
//	         file      ptt/ADM100001/2026-11-16/MTG-ADM100001-20261116-1430/USR100001_143205_ab12cd34.ogg
//	         download  PTT_USR100001_Uma-User_2026-11-16_14-32-05.ogg
//	COMPLETE code      MTG-ADM100001-20261116-1430          (Admin ID + meeting start time)
//	         file      complete/ADM100001/2026-11-16/MTG-ADM100001-20261116-1430_ab12cd34.ogg
//	         download  MEETING_MTG-ADM100001-20261116-1430.ogg
//
// Times are shown in the configured recording time zone (RECORDING_TIME_ZONE,
// default Asia/Kolkata). Storage keys contain public IDs (USR…, ADM…) but never
// names; the 8-character recording suffix keeps every key unique.
package recordingname

import (
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // time zones also on hosts/images without tzdata

	"github.com/google/uuid"
)

// Info is what a name is built from.
type Info struct {
	ID               uuid.UUID
	Type             string // COMPLETE | PTT
	PublicAdminID    string // ADM100001 ("" if unknown)
	PublicUserID     string // PTT: USR100001
	UserDisplayName  string // PTT: only used for download names
	MeetingStartedAt time.Time
	StartedAt        time.Time // PTT: when the User started talking
}

// Location resolves a time zone name; unknown names fall back to UTC.
func Location(name string) *time.Location {
	if name == "" {
		return time.UTC
	}
	if l, err := time.LoadLocation(name); err == nil {
		return l
	}
	return time.UTC
}

func (i Info) admin() string {
	if i.PublicAdminID != "" {
		return safe(i.PublicAdminID)
	}
	return "ADMIN"
}

func (i Info) user() string {
	if i.PublicUserID != "" {
		return safe(i.PublicUserID)
	}
	return "USER"
}

func (i Info) short() string { return strings.ReplaceAll(i.ID.String(), "-", "")[:8] }

// MeetingCode identifies a meeting: MTG-ADM100001-20261116-1430.
func MeetingCode(publicAdminID string, startedAt time.Time, loc *time.Location) string {
	a := Info{PublicAdminID: publicAdminID}.admin()
	return fmt.Sprintf("MTG-%s-%s", a, startedAt.In(loc).Format("20060102-1504"))
}

// Code is the identifier shown for a recording.
func Code(i Info, loc *time.Location) string {
	if i.Type == "PTT" {
		return fmt.Sprintf("PTT-%s-%s", i.user(), i.StartedAt.In(loc).Format("20060102-150405"))
	}
	return MeetingCode(i.PublicAdminID, i.MeetingStartedAt, loc)
}

// StorageKey is the object key (relative file path) for a new recording.
func StorageKey(i Info, loc *time.Location, ext string) string {
	day := i.MeetingStartedAt.In(loc).Format("2006-01-02")
	mtg := MeetingCode(i.PublicAdminID, i.MeetingStartedAt, loc)
	if i.Type == "PTT" {
		return fmt.Sprintf("ptt/%s/%s/%s/%s_%s_%s%s", i.admin(), day, mtg, i.user(),
			i.StartedAt.In(loc).Format("150405"), i.short(), ext)
	}
	return fmt.Sprintf("complete/%s/%s/%s_%s%s", i.admin(), day, mtg, i.short(), ext)
}

// DownloadName is the file name a browser saves a downloaded recording as.
func DownloadName(i Info, loc *time.Location, ext string) string {
	if i.Type == "PTT" {
		name := safe(i.UserDisplayName)
		if name == "" {
			name = "User"
		}
		return fmt.Sprintf("PTT_%s_%s_%s%s", i.user(), name, i.StartedAt.In(loc).Format("2006-01-02_15-04-05"), ext)
	}
	return fmt.Sprintf("MEETING_%s%s", MeetingCode(i.PublicAdminID, i.MeetingStartedAt, loc), ext)
}

// safe keeps letters, digits and hyphens (spaces become hyphens) so names are
// valid in file names, URLs and storage keys on every platform.
func safe(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r == ' ' || r == '_' || r == '.':
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}
