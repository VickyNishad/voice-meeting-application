//go:build integration

package integration

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"voicemeetingplatform/backend/internal/storage"
)

// Recording rows are inserted directly: the recording pipeline (Phase 7) does
// not exist yet, so these tests stand in for its output. They exercise only
// the recording library API (visibility, metadata, filters, signed URLs, delete).

type recFixture struct {
	*meetingFixture
	j, k           joined
	segJ, segK     string // ptt_events ids
	complete, pttJ string // recording ids (COMPLETED)
	pttK           string
	audio          []byte
}

func insertRecording(t *testing.T, adminID, meetingID, typ string, userID, segID *string, status string,
	key *string, durMs int64, started time.Time) string {
	t.Helper()
	var size, dur *int64
	var ct *string
	if status == "COMPLETED" {
		s, d, c := int64(4096), durMs, "audio/ogg"
		size, dur, ct = &s, &d, &c
	}
	var id string
	requireNoErr(t, testDB.QueryRow(context.Background(), `
		INSERT INTO recordings (admin_id, meeting_id, type, user_id, ptt_event_id, status, storage_key, content_type,
		                        duration_ms, size_bytes, started_at, ended_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::bigint, $10, $11::timestamptz,
		        $11::timestamptz + make_interval(secs => COALESCE($9::bigint, 0) / 1000.0))
		RETURNING id`, adminID, meetingID, typ, userID, segID, status, key, ct, dur, size, started).Scan(&id))
	return id
}

func segmentOf(t *testing.T, meetingID, userID string) string {
	t.Helper()
	var id string
	requireNoErr(t, testDB.QueryRow(context.Background(),
		`SELECT id FROM ptt_events WHERE meeting_id = $1 AND user_id = $2 ORDER BY started_at LIMIT 1`, meetingID, userID).Scan(&id))
	return id
}

func newRecFixture(t *testing.T) *recFixture {
	t.Helper()
	f := &recFixture{meetingFixture: newMeetingFixture(t, nil), audio: bytes.Repeat([]byte("OggS-sample-"), 342)}
	f.j, f.k = f.join(), f.join()
	f.ptt(f.j, "start", 1).expect(t, 200, "")
	f.ptt(f.j, "stop", 1).expect(t, 200, "")
	f.ptt(f.k, "start", 1).expect(t, 200, "")
	f.ptt(f.k, "stop", 1).expect(t, 200, "")
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/end", f.admin, nil).expect(t, 200, "")
	f.segJ, f.segK = segmentOf(t, f.meetingID, f.j.userID), segmentOf(t, f.meetingID, f.k.userID)

	put := func(key string) *string {
		requireNoErr(t, f.a.objects.Put(context.Background(), key, bytes.NewReader(f.audio), storage.PutOptions{ContentType: "audio/ogg"}))
		return &key
	}
	now := time.Now().UTC().Truncate(time.Second)
	base := "rec/" + randHex(6) + "/"
	f.complete = insertRecording(t, f.adminID, f.meetingID, "COMPLETE", nil, nil, "COMPLETED", put(base+"complete.ogg"), 600_000, now.Add(-time.Hour))
	f.pttJ = insertRecording(t, f.adminID, f.meetingID, "PTT", &f.j.userID, &f.segJ, "COMPLETED", put(base+"j.ogg"), 12_000, now.Add(-50*time.Minute))
	f.pttK = insertRecording(t, f.adminID, f.meetingID, "PTT", &f.k.userID, &f.segK, "COMPLETED", put(base+"k.ogg"), 30_000, now.Add(-40*time.Minute))
	return f
}

func items(t *testing.T, r resp) []map[string]any {
	t.Helper()
	raw, _ := r.Data["items"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, x := range raw {
		out = append(out, x.(map[string]any))
	}
	return out
}

func ids(xs []map[string]any) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x["id"].(string)] = true
	}
	return m
}

// raw fetches audio content without JSON decoding: API paths (local storage)
// go to the test handler; absolute URLs (S3 presigned) are fetched over HTTP
// from the S3 server, exactly as a browser would.
func (a *testApp) raw(method, fullPath string, headers map[string]string) *httptest.ResponseRecorder {
	if strings.HasPrefix(fullPath, "http://") || strings.HasPrefix(fullPath, "https://") {
		req, err := http.NewRequest(method, fullPath, nil)
		requireNoErr(a.t, err)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		requireNoErr(a.t, err)
		defer func() { _ = res.Body.Close() }()
		rec := httptest.NewRecorder()
		for k, v := range res.Header {
			rec.Header()[k] = v
		}
		rec.WriteHeader(res.StatusCode)
		_, _ = io.Copy(rec, res.Body)
		return rec
	}
	req := httptest.NewRequest(method, fullPath, nil)
	req.RemoteAddr = a.ip + ":40000"
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	return rec
}

func TestRecordings_TenantIsolation(t *testing.T) {
	f := newRecFixture(t)
	// Admin B with its own meeting and recording.
	otherID, other := f.a.hostWithPolicy()
	m := f.a.do(http.MethodPost, "/meetings", other, nil).expect(t, 201, "")
	otherMeeting := m.str("id")
	f.a.do(http.MethodPost, "/meetings/"+otherMeeting+"/end", other, nil).expect(t, 200, "")
	key := "rec/" + randHex(6) + "/b.ogg"
	requireNoErr(t, f.a.objects.Put(context.Background(), key, bytes.NewReader(f.audio), storage.PutOptions{ContentType: "audio/ogg"}))
	otherRec := insertRecording(t, otherID, otherMeeting, "COMPLETE", nil, nil, "COMPLETED", &key, 1000, time.Now())

	a := ids(items(t, f.a.do(http.MethodGet, "/recordings?pageSize=100", f.admin, nil).expect(t, 200, "")))
	if len(a) != 3 || !a[f.complete] || !a[f.pttJ] || !a[f.pttK] || a[otherRec] {
		t.Fatalf("Admin A must see exactly its 3 recordings: %v", a)
	}
	b := ids(items(t, f.a.do(http.MethodGet, "/recordings", other, nil).expect(t, 200, "")))
	if len(b) != 1 || !b[otherRec] {
		t.Fatalf("Admin B must see only its own: %v", b)
	}
	// Direct access to another tenant's recording is "not found", never forbidden-with-details.
	f.a.do(http.MethodGet, "/recordings/"+otherRec, f.admin, nil).expect(t, 404, "NOT_FOUND")
	f.a.do(http.MethodPost, "/recordings/"+otherRec+"/download-url", f.admin, nil).expect(t, 404, "NOT_FOUND")
	f.a.do(http.MethodDelete, "/recordings/"+otherRec, f.admin, map[string]any{"confirm": true}).expect(t, 404, "NOT_FOUND")
	f.a.do(http.MethodGet, "/recordings?meetingId="+otherMeeting, f.admin, nil).expect(t, 200, "")
	if n := len(items(t, f.a.do(http.MethodGet, "/recordings?meetingId="+otherMeeting, f.admin, nil))); n != 0 {
		t.Fatalf("filtering by another tenant's meeting must return nothing, got %d", n)
	}
	// Super Admin: platform-wide.
	sa := ids(items(t, f.a.do(http.MethodGet, "/recordings?meetingId="+otherMeeting, f.sa, nil).expect(t, 200, "")))
	if !sa[otherRec] {
		t.Fatalf("Super Admin must see every tenant: %v", sa)
	}
	f.a.do(http.MethodGet, "/recordings/"+f.pttJ, f.sa, nil).expect(t, 200, "")
}

func TestRecordings_UsersSeeOnlyTheirOwnPTTAndCannotDelete(t *testing.T) {
	f := newRecFixture(t)
	// Even when asking for COMPLETE recordings, a User only gets its own PTT.
	for _, q := range []string{"", "?type=COMPLETE", "?userId=" + f.k.userID} {
		got := items(t, f.a.do(http.MethodGet, "/recordings"+q, f.j.token, nil).expect(t, 200, ""))
		if len(got) != 1 || got[0]["id"] != f.pttJ || got[0]["type"] != "PTT" {
			t.Fatalf("User list %q: %v", q, got)
		}
	}
	f.a.do(http.MethodGet, "/recordings/"+f.complete, f.j.token, nil).expect(t, 404, "NOT_FOUND")
	f.a.do(http.MethodGet, "/recordings/"+f.pttK, f.j.token, nil).expect(t, 404, "NOT_FOUND")
	f.a.do(http.MethodPost, "/recordings/"+f.complete+"/download-url", f.j.token, nil).expect(t, 404, "NOT_FOUND")
	f.a.do(http.MethodPost, "/recordings/"+f.pttJ+"/download-url", f.j.token, nil).expect(t, 200, "")
	f.a.do(http.MethodDelete, "/recordings/"+f.pttJ, f.j.token, map[string]any{"confirm": true}).expect(t, 403, "")
	f.a.do(http.MethodGet, "/recordings/"+f.pttJ, f.admin, nil).expect(t, 200, "")
}

func TestRecordings_Metadata(t *testing.T) {
	f := newRecFixture(t)
	c := f.a.do(http.MethodGet, "/recordings/"+f.complete, f.admin, nil).expect(t, 200, "")
	if c.Data["participantCount"].(float64) != 2 || c.Data["type"] != "COMPLETE" || c.Data["userDisplayName"] != nil {
		t.Fatalf("complete metadata: %v", c.Data)
	}
	p := f.a.do(http.MethodGet, "/recordings/"+f.pttJ, f.admin, nil).expect(t, 200, "")
	u := f.a.do(http.MethodGet, "/users/"+f.j.userID, f.admin, nil).expect(t, 200, "")
	if p.Data["pttSegmentId"] != f.segJ || p.Data["publicUserId"] != u.str("publicUserId") ||
		p.Data["userDisplayName"] != u.str("displayName") || p.Data["participantCount"] != nil {
		t.Fatalf("PTT metadata: %v (user %v)", p.Data, u.Data)
	}
	if strings.Contains(p.Raw, "storage") || strings.Contains(p.Raw, ".ogg") {
		t.Fatal("storage keys must never be exposed")
	}
}

func TestRecordings_SearchFilterSortPaging(t *testing.T) {
	f := newRecFixture(t)
	u := f.a.do(http.MethodGet, "/users/"+f.k.userID, f.admin, nil).expect(t, 200, "")
	byID := items(t, f.a.do(http.MethodGet, "/recordings?q="+url.QueryEscape(u.str("publicUserId")), f.admin, nil).expect(t, 200, ""))
	if len(byID) != 1 || byID[0]["id"] != f.pttK {
		t.Fatalf("search by User ID: %v", byID)
	}
	bySeg := items(t, f.a.do(http.MethodGet, "/recordings?q="+f.segJ[:8], f.admin, nil).expect(t, 200, ""))
	if len(bySeg) != 1 || bySeg[0]["id"] != f.pttJ {
		t.Fatalf("search by segment ID: %v", bySeg)
	}
	// LIKE wildcards are literal.
	if n := len(items(t, f.a.do(http.MethodGet, "/recordings?q=%25", f.admin, nil).expect(t, 200, ""))); n != 0 {
		t.Fatalf("'%%' must not match everything: %d", n)
	}
	typ := items(t, f.a.do(http.MethodGet, "/recordings?type=PTT&sort=longest", f.admin, nil).expect(t, 200, ""))
	if len(typ) != 2 || typ[0]["id"] != f.pttK || typ[1]["id"] != f.pttJ {
		t.Fatalf("type=PTT sorted longest first: %v", typ)
	}
	old := items(t, f.a.do(http.MethodGet, "/recordings?sort=oldest", f.admin, nil).expect(t, 200, ""))
	if old[0]["id"] != f.complete {
		t.Fatalf("oldest first: %v", old)
	}
	if n := len(items(t, f.a.do(http.MethodGet, "/recordings?status=FAILED", f.admin, nil).expect(t, 200, ""))); n != 0 {
		t.Fatalf("status filter: %d", n)
	}
	from := url.QueryEscape(time.Now().Add(-45 * time.Minute).Format(time.RFC3339))
	if n := len(items(t, f.a.do(http.MethodGet, "/recordings?from="+from, f.admin, nil).expect(t, 200, ""))); n != 1 {
		t.Fatalf("date range: %d", n)
	}
	pg := f.a.do(http.MethodGet, "/recordings?page=2&pageSize=2", f.admin, nil).expect(t, 200, "")
	if pg.Data["total"].(float64) != 3 || len(items(t, pg)) != 1 {
		t.Fatalf("paging: %v", pg.Data)
	}
	for _, q := range []string{"?sort=random", "?status=DELETED", "?type=VIDEO", "?q=" + strings.Repeat("x", 101)} {
		f.a.do(http.MethodGet, "/recordings"+q, f.admin, nil).expect(t, 422, "VALIDATION_FAILED")
	}
}

func TestRecordings_SignedURLsServeAudioAndRejectTampering(t *testing.T) {
	f := newRecFixture(t)
	r := f.a.do(http.MethodPost, "/recordings/"+f.complete+"/download-url", f.admin, nil).expect(t, 200, "")
	u := r.str("url")
	exp, err := time.Parse(time.RFC3339, r.str("expiresAt"))
	requireNoErr(t, err)
	s3 := os.Getenv("VMTEST_STORAGE") == "s3"
	wantPrefix := "/api/v1/recordings/" + f.complete + "/content?"
	if s3 {
		wantPrefix = "http://" // presigned URL on the S3 endpoint
	}
	if !strings.HasPrefix(u, wantPrefix) || time.Until(exp) > 6*time.Minute ||
		strings.Contains(u, "/api/v1/") == s3 {
		t.Fatalf("url %q expires %v", u, exp)
	}
	// No Authorization header: the signature is the credential.
	ok := f.a.raw(http.MethodGet, u, nil)
	if ok.Code != 200 || !bytes.Equal(ok.Body.Bytes(), f.audio) || ok.Header().Get("Content-Type") != "audio/ogg" ||
		!strings.HasPrefix(ok.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("play: %d %v", ok.Code, ok.Header())
	}
	rg := f.a.raw(http.MethodGet, u, map[string]string{"Range": "bytes=10-19"})
	if rg.Code != http.StatusPartialContent || !bytes.Equal(rg.Body.Bytes(), f.audio[10:20]) {
		t.Fatalf("range (seeking): %d", rg.Code)
	}
	d := f.a.do(http.MethodPost, "/recordings/"+f.complete+"/download-url?download=true", f.admin, nil).expect(t, 200, "")
	if dl := f.a.raw(http.MethodGet, d.str("url"), nil); dl.Code != 200 ||
		!strings.HasPrefix(dl.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download: %d %v", dl.Code, dl.Header())
	}
	// Tampering: other recording, changed expiry, dropped/flipped download flag, no signature.
	tampered := []string{
		strings.Replace(u, f.complete, f.pttK, 1),
		strings.Replace(u, "exp=", "exp=9", 1),
		strings.Replace(d.str("url"), "dl=1&", "", 1),
		strings.Split(u, "sig=")[0] + "sig=",
	}
	if s3 {
		tampered = []string{
			strings.Replace(u, "complete.ogg", "j.ogg", 1),
			strings.Replace(u, "X-Amz-Expires=300", "X-Amz-Expires=3600", 1),
			strings.Replace(d.str("url"), "attachment", "inline", 1),
			strings.Split(u, "X-Amz-Signature=")[0] + "X-Amz-Signature=00",
		}
	}
	for _, x := range tampered {
		if c := f.a.raw(http.MethodGet, x, nil).Code; c != http.StatusForbidden {
			t.Fatalf("tampered URL %q answered %d", x, c)
		}
	}
}

func TestRecordings_UnavailableStates(t *testing.T) {
	f := newRecFixture(t)
	// A segment still processing cannot be played or downloaded.
	_, err := testDB.Exec(context.Background(), `UPDATE recordings SET status = 'PROCESSING' WHERE id = $1`, f.pttK)
	requireNoErr(t, err)
	f.a.do(http.MethodPost, "/recordings/"+f.pttK+"/download-url", f.admin, nil).expect(t, 409, "CONFLICT")

	// A link issued while ready stops working once the file is missing.
	r := f.a.do(http.MethodPost, "/recordings/"+f.pttJ+"/download-url", f.admin, nil).expect(t, 200, "")
	var key string
	requireNoErr(t, testDB.QueryRow(context.Background(), `SELECT storage_key FROM recordings WHERE id = $1`, f.pttJ).Scan(&key))
	requireNoErr(t, f.a.objects.Delete(context.Background(), key))
	if c := f.a.raw(http.MethodGet, r.str("url"), nil).Code; c != http.StatusNotFound {
		t.Fatalf("missing file: %d", c)
	}
}

func TestRecordings_DeleteIsConfirmedAuditedAndRevokesAccess(t *testing.T) {
	f := newRecFixture(t)
	r := f.a.do(http.MethodPost, "/recordings/"+f.complete+"/download-url", f.admin, nil).expect(t, 200, "")
	f.a.do(http.MethodDelete, "/recordings/"+f.complete, f.admin, map[string]any{"confirm": false}).expect(t, 422, "VALIDATION_FAILED")
	f.a.do(http.MethodDelete, "/recordings/"+f.complete, f.admin, map[string]any{"confirm": true}).expect(t, 200, "")

	f.a.do(http.MethodGet, "/recordings/"+f.complete, f.admin, nil).expect(t, 404, "NOT_FOUND")
	f.a.do(http.MethodDelete, "/recordings/"+f.complete, f.admin, map[string]any{"confirm": true}).expect(t, 404, "NOT_FOUND")
	if c := f.a.raw(http.MethodGet, r.str("url"), nil).Code; c != http.StatusNotFound {
		t.Fatalf("a link issued before deletion must stop working: %d", c)
	}
	var status, reason, by string
	var key *string
	var purged *time.Time
	requireNoErr(t, testDB.QueryRow(context.Background(), `
		SELECT status, deletion_reason, deleted_by_admin_id::text, storage_key, storage_deleted_at FROM recordings WHERE id = $1`,
		f.complete).Scan(&status, &reason, &by, &key, &purged))
	if status != "DELETED" || reason != "MANUAL" || by != f.adminID || purged == nil {
		t.Fatalf("row after delete: %s %s %s %v", status, reason, by, purged)
	}
	if _, err := f.a.objects.Open(context.Background(), *key); err == nil {
		t.Fatal("storage object must be removed")
	}
	if n := auditCount(t, "recording.delete", f.complete); n != 1 {
		t.Fatalf("audit entries: %d", n)
	}
	// Super Admin may delete any tenant's recording.
	f.a.do(http.MethodDelete, "/recordings/"+f.pttK, f.sa, map[string]any{"confirm": true}).expect(t, 200, "")
}
