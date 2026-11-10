//go:build integration

package integration

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/livekit"
)

// meetingFixture: an Admin with a retention policy, a LIVE meeting and a joined User.
type meetingFixture struct {
	a          *testApp
	sa         string
	adminID    string
	admin      string // access token
	meetingID  string
	listenRoom string
	talkRoom   string
}

func (a *testApp) hostWithPolicy() (adminID, token string) {
	a.t.Helper()
	sa := a.superAdminToken()
	adminID, _, token = a.newAdmin(sa)
	a.do(http.MethodPut, "/retention-policy", token, map[string]any{"retentionDays": 30}).expect(a.t, 200, "")
	return adminID, token
}

func newMeetingFixture(t *testing.T, mutate func(*config.Config)) *meetingFixture {
	t.Helper()
	a := newTestApp(t, mutate)
	f := &meetingFixture{a: a, sa: a.superAdminToken()}
	f.adminID, f.admin = a.hostWithPolicy()
	r := a.do(http.MethodPost, "/meetings", f.admin, nil).expect(t, 201, "")
	f.meetingID = r.str("id")
	f.listenRoom, f.talkRoom = "m-"+f.meetingID+"-l", "m-"+f.meetingID+"-t"
	return f
}

type joined struct {
	token, userID, identity, participantID string
}

// join creates a ready User, joins via the API and "connects" to both rooms.
func (f *meetingFixture) join() joined {
	f.a.t.Helper()
	u, tok := f.a.readyUser(f.admin, mobile())
	r := f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil).expect(f.a.t, 200, "")
	j := joined{token: tok, userID: u.ID, identity: r.str("identity"), participantID: r.str("participantId")}
	f.a.lk.connect(f.listenRoom, j.identity, false)
	f.a.lk.connect(f.talkRoom, j.identity, false)
	return j
}

func (f *meetingFixture) ptt(j joined, action string, seq int) resp {
	return f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/ptt/"+action, j.token, map[string]any{"clientSeq": seq})
}

func TestMeetings_StartRequiresRetentionAndCreatesBothRooms(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, _, tok := a.newAdmin(sa)
	a.do(http.MethodPost, "/meetings", tok, nil).expect(t, 409, "RETENTION_POLICY_REQUIRED")
	a.do(http.MethodPost, "/meetings", sa, nil).expect(t, 403, "")
	a.do(http.MethodPut, "/retention-policy", tok, map[string]any{"retentionDays": 30}).expect(t, 200, "")
	r := a.do(http.MethodPost, "/meetings", tok, nil).expect(t, 201, "")
	id := r.str("id")
	if r.str("status") != "LIVE" || r.Data["retentionDays"].(float64) != 30 {
		t.Fatalf("unexpected meeting %v", r.Data)
	}
	if !a.lk.roomExists("m-"+id+"-l") || !a.lk.roomExists("m-"+id+"-t") {
		t.Fatal("both LiveKit rooms must be created")
	}
	a.do(http.MethodPost, "/meetings", tok, nil).expect(t, 409, "MEETING_ALREADY_ACTIVE")
	cur := a.do(http.MethodGet, "/meetings/current", tok, nil).expect(t, 200, "")
	if cur.str("meeting", "id") != id {
		t.Fatal("current meeting mismatch")
	}
}

func TestMeetings_StartRollsBackWhenLiveKitIsDown(t *testing.T) {
	a := newTestApp(t, nil)
	_, tok := a.hostWithPolicy()
	a.lk.mu.Lock()
	a.lk.failRooms = true
	a.lk.mu.Unlock()
	a.do(http.MethodPost, "/meetings", tok, nil).expect(t, 503, "SERVICE_UNAVAILABLE")
	if m := a.do(http.MethodGet, "/meetings/current", tok, nil).expect(t, 200, "").Data["meeting"]; m != nil {
		t.Fatalf("no meeting may exist after a failed start, got %v", m)
	}
	a.lk.mu.Lock()
	a.lk.failRooms = false
	a.lk.mu.Unlock()
	a.do(http.MethodPost, "/meetings", tok, nil).expect(t, 201, "")
}

func TestMeetings_TokensNeverCarryUserPublishPermission(t *testing.T) {
	f := newMeetingFixture(t, nil)
	u, tok := f.a.readyUser(f.admin, mobile())
	r := f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil).expect(t, 200, "")
	listen, talk := videoGrant(t, r.str("listen", "token")), videoGrant(t, r.str("talk", "token"))
	if listen["room"] != f.listenRoom || talk["room"] != f.talkRoom {
		t.Fatalf("wrong rooms: %v / %v", listen["room"], talk["room"])
	}
	if listen["canPublish"] != false || listen["canSubscribe"] != true {
		t.Fatalf("LISTEN grant must be subscribe-only: %v", listen)
	}
	if talk["canPublish"] != false || talk["canSubscribe"] != false || talk["canPublishData"] != false {
		t.Fatalf("TALK grant must carry no publish/subscribe: %v", talk)
	}
	ident := r.str("identity")
	if ident != "user:"+r.str("participantId") || listen["_identity"] != ident {
		t.Fatalf("identity must be per participant session: %s", ident)
	}
	// Re-join while connected: same session.
	r2 := f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil).expect(t, 200, "")
	if r2.str("participantId") != r.str("participantId") {
		t.Fatal("re-join must reuse the open session")
	}
	_ = u
	h := f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/host-token", f.admin, nil).expect(t, 200, "")
	hl, ht := videoGrant(t, h.str("listen", "token")), videoGrant(t, h.str("talk", "token"))
	if hl["canPublish"] != true || hl["canSubscribe"] != false || ht["canPublish"] != false || ht["canSubscribe"] != true {
		t.Fatalf("Host grants wrong: listen=%v talk=%v", hl, ht)
	}
	srcs, _ := hl["canPublishSources"].([]any)
	if len(srcs) != 1 || srcs[0] != "microphone" {
		t.Fatalf("Host may publish the microphone only: %v", srcs)
	}
}

func TestMeetings_TenantIsolationAndRoles(t *testing.T) {
	f := newMeetingFixture(t, nil)
	j := f.join()
	// Another Admin and its User cannot see or touch the meeting.
	_, other := f.a.hostWithPolicy()
	_, otherUser := f.a.readyUser(other, mobile())
	base := "/meetings/" + f.meetingID
	f.a.do(http.MethodPost, base+"/join", otherUser, nil).expect(t, 404, "NOT_FOUND")
	for _, p := range []string{"/end", "/host-token", "/mute-all"} {
		f.a.do(http.MethodPost, base+p, other, nil).expect(t, 404, "NOT_FOUND")
	}
	f.a.do(http.MethodGet, base+"/participants", other, nil).expect(t, 404, "NOT_FOUND")
	f.a.do(http.MethodPost, base+"/participants/"+j.userID+"/mute", other, nil).expect(t, 404, "NOT_FOUND")
	f.a.do(http.MethodPost, base+"/ptt/start", otherUser, map[string]any{"clientSeq": 1}).expect(t, 404, "NOT_FOUND")
	// Users cannot use Host endpoints; Admins cannot press PTT.
	f.a.do(http.MethodPost, base+"/end", j.token, nil).expect(t, 403, "")
	f.a.do(http.MethodPost, base+"/participants/"+j.userID+"/mute", j.token, nil).expect(t, 403, "")
	f.a.do(http.MethodPost, base+"/ptt/start", f.admin, map[string]any{"clientSeq": 1}).expect(t, 403, "")
	// Super Admin may view (read-only) but not control.
	r := f.a.do(http.MethodGet, base+"/participants", f.sa, nil).expect(t, 200, "")
	if items, _ := r.Data["items"].([]any); len(items) != 1 {
		t.Fatalf("participants: %v", r.Data)
	}
	f.a.do(http.MethodPost, base+"/end", f.sa, nil).expect(t, 403, "")
}

func TestMeetings_ServerEnforcedPTTThroughTheAPI(t *testing.T) {
	f := newMeetingFixture(t, nil)
	j := f.join()
	if f.a.lk.canPublish(f.talkRoom, j.identity) {
		t.Fatal("no publish permission before pressing")
	}
	r := f.ptt(j, "start", 1).expect(t, 200, "")
	if !f.a.lk.canPublish(f.talkRoom, j.identity) || r.Data["renewAfterMs"].(float64) <= 0 {
		t.Fatalf("grant not applied: %v", r.Data)
	}
	f.ptt(j, "start", 1).expect(t, 200, "") // idempotent retry
	if n := f.a.lk.count("grant:" + j.identity); n != 1 {
		t.Fatalf("duplicate start granted %d times", n)
	}
	f.ptt(j, "renew", 1).expect(t, 200, "")
	s := f.ptt(j, "stop", 1).expect(t, 200, "")
	if f.a.lk.canPublish(f.talkRoom, j.identity) || s.str("endReason") != "RELEASED" {
		t.Fatal("stop must revoke")
	}
	f.ptt(j, "renew", 1).expect(t, 409, "PTT_NOT_ACTIVE")
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/ptt/start", j.token, map[string]any{}).expect(t, 422, "VALIDATION_FAILED")

	// A User whose client is not in the TALK room cannot be granted.
	k := f.join()
	f.a.lk.mu.Lock()
	delete(f.a.lk.rooms[f.talkRoom], k.identity)
	f.a.lk.mu.Unlock()
	f.ptt(k, "start", 1).expect(t, 503, "PTT_GRANT_FAILED")
}

func TestMeetings_HostAndGlobalMuteRevokeAndBlock(t *testing.T) {
	f := newMeetingFixture(t, nil)
	j, k := f.join(), f.join()
	base := "/meetings/" + f.meetingID
	f.ptt(j, "start", 1).expect(t, 200, "")
	f.a.do(http.MethodPost, base+"/participants/"+j.userID+"/mute", f.admin, nil).expect(t, 200, "")
	if f.a.lk.canPublish(f.talkRoom, j.identity) {
		t.Fatal("Host mute must revoke immediately")
	}
	f.ptt(j, "start", 2).expect(t, 403, "PTT_MUTED")
	// The muted User sees it without pressing; the other User is not muted.
	if f.a.do(http.MethodGet, "/meetings/current", j.token, nil).expect(t, 200, "").Data["mutedByHost"] != true {
		t.Fatal("current meeting must report the caller's own Host mute")
	}
	if f.a.do(http.MethodGet, "/meetings/current", k.token, nil).expect(t, 200, "").Data["mutedByHost"] != false {
		t.Fatal("mutedByHost must be per User")
	}
	// Mute survives re-join.
	f.a.do(http.MethodPost, base+"/leave", j.token, nil).expect(t, 200, "")
	r := f.a.do(http.MethodPost, base+"/join", j.token, nil).expect(t, 200, "")
	j.identity = r.str("identity")
	f.a.lk.connect(f.talkRoom, j.identity, false)
	f.ptt(j, "start", 1).expect(t, 403, "PTT_MUTED")
	f.a.do(http.MethodPost, base+"/participants/"+j.userID+"/unmute", f.admin, nil).expect(t, 200, "")
	if f.a.lk.canPublish(f.talkRoom, j.identity) {
		t.Fatal("unmute must not grant anything")
	}
	f.ptt(j, "start", 2).expect(t, 200, "")
	if f.a.do(http.MethodGet, "/meetings/current", j.token, nil).expect(t, 200, "").Data["mutedByHost"] != false {
		t.Fatal("mutedByHost must clear after unmute")
	}

	// Global mute: both speakers revoked; nobody can press; Host can unmute all.
	f.ptt(k, "start", 1).expect(t, 200, "")
	f.a.do(http.MethodPost, base+"/mute-all", f.admin, nil).expect(t, 200, "")
	if f.a.lk.canPublish(f.talkRoom, j.identity) || f.a.lk.canPublish(f.talkRoom, k.identity) {
		t.Fatal("global mute must revoke every speaker")
	}
	f.ptt(k, "start", 2).expect(t, 403, "PTT_GLOBAL_MUTED")
	p := f.a.do(http.MethodGet, base+"/participants", f.admin, nil).expect(t, 200, "")
	if p.Data["globalMute"] != true {
		t.Fatal("participants must report global mute")
	}
	f.a.do(http.MethodPost, base+"/unmute-all", f.admin, nil).expect(t, 200, "")
	f.ptt(k, "start", 3).expect(t, 200, "")
}

func TestMeetings_EndClosesSessionsLeasesAndRooms(t *testing.T) {
	f := newMeetingFixture(t, nil)
	j := f.join()
	f.ptt(j, "start", 1).expect(t, 200, "")
	r := f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/end", f.admin, nil).expect(t, 200, "")
	if r.str("status") != "ENDED" || f.a.lk.roomExists(f.listenRoom) || f.a.lk.roomExists(f.talkRoom) {
		t.Fatal("end must delete both rooms")
	}
	var open, leases int
	requireNoErr(t, testDB.QueryRow(ctx(t), `SELECT
		(SELECT count(*) FROM meeting_participants WHERE meeting_id=$1 AND left_at IS NULL),
		(SELECT count(*) FROM ptt_events WHERE meeting_id=$1 AND (ended_at IS NULL OR revoked_at IS NULL))`, f.meetingID).Scan(&open, &leases))
	if open != 0 || leases != 0 {
		t.Fatalf("open sessions=%d unresolved leases=%d", open, leases)
	}
	f.ptt(j, "start", 2).expect(t, 409, "")
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", j.token, nil).expect(t, 409, "MEETING_NOT_LIVE")
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/end", f.admin, nil).expect(t, 409, "CONFLICT")
	if m := f.a.do(http.MethodGet, "/meetings/current", j.token, nil).expect(t, 200, "").Data["meeting"]; m != nil {
		t.Fatal("ended meeting must not be current for Users")
	}
}

func TestMeetings_DeactivationDisconnectsFromLiveKit(t *testing.T) {
	f := newMeetingFixture(t, nil)
	j := f.join()
	f.ptt(j, "start", 1).expect(t, 200, "")
	f.a.do(http.MethodPost, "/users/"+j.userID+"/deactivate", f.admin, nil).expect(t, 200, "")
	if f.a.lk.present(f.talkRoom, j.identity) || f.a.lk.present(f.listenRoom, j.identity) {
		t.Fatal("deactivated User must be removed from both rooms")
	}
	var reason string
	requireNoErr(t, testDB.QueryRow(ctx(t), `SELECT end_reason FROM ptt_events WHERE participant_id=$1`, j.participantID).Scan(&reason))
	if reason != "ACCOUNT_DEACTIVATED" {
		t.Fatalf("lease end reason %s", reason)
	}
}

func TestMeetings_WebhooksAndReconcilerRemoveStaleAccess(t *testing.T) {
	f := newMeetingFixture(t, nil)
	j := f.join()
	hook := func(ev livekit.Event, sig string) resp {
		f.a.lk.mu.Lock()
		f.a.lk.nextEvent = &ev
		f.a.lk.mu.Unlock()
		return f.a.doWithHeaders(http.MethodPost, "/webhooks/livekit", map[string]string{"Authorization": sig}, map[string]any{})
	}
	hook(livekit.Event{Name: "participant_joined", Room: f.talkRoom, Identity: "user:x"}, "forged").expect(t, 401, "UNAUTHENTICATED")

	// Replayed token of a closed/unknown session connects with publish rights → removed.
	stale := "user:" + uuid.NewString()
	f.a.lk.connect(f.talkRoom, stale, true)
	hook(livekit.Event{Name: "participant_joined", Room: f.talkRoom, Identity: stale}, "valid-signature").expect(t, 200, "")
	if f.a.lk.present(f.talkRoom, stale) {
		t.Fatal("unknown identity must be removed")
	}
	// A real participant publishing without a lease (refreshed-token replay) → revoked.
	f.a.lk.connect(f.talkRoom, j.identity, true)
	hook(livekit.Event{Name: "track_published", Room: f.talkRoom, Identity: j.identity}, "valid-signature").expect(t, 200, "")
	if f.a.lk.canPublish(f.talkRoom, j.identity) {
		t.Fatal("publishing without a lease must be revoked")
	}
	var audits int
	requireNoErr(t, testDB.QueryRow(ctx(t), `SELECT count(*) FROM audit_logs WHERE action = 'ptt.unauthorized_publish_revoked'`).Scan(&audits))
	if audits == 0 {
		t.Fatal("unauthorized publish must be audited")
	}
	// Reconciler catches what webhooks missed.
	f.a.lk.connect(f.talkRoom, j.identity, true)
	f.a.lk.connect(f.listenRoom, "user:"+uuid.NewString(), false)
	requireNoErr(t, f.a.app.Services.Meetings.Reconcile(ctx(t)))
	if f.a.lk.canPublish(f.talkRoom, j.identity) {
		t.Fatal("reconciler must revoke a publisher without a lease")
	}
	ps, _ := f.a.lk.ListParticipants(ctx(t), f.listenRoom)
	if len(ps) != 1 {
		t.Fatalf("reconciler must remove unknown LISTEN identities, left %v", ps)
	}
	// participant_left closes the session; PTT then requires re-joining.
	hook(livekit.Event{Name: "participant_left", Room: f.listenRoom, Identity: j.identity}, "valid-signature").expect(t, 200, "")
	f.ptt(j, "start", 1).expect(t, 409, "PTT_NOT_IN_MEETING")
}

func TestMeetings_CapacityIsEnforcedUnderConcurrency(t *testing.T) {
	f := newMeetingFixture(t, func(c *config.Config) { c.Meetings.MaxParticipants = 3 })
	const n = 8
	toks := make([]string, n)
	for i := range toks {
		_, toks[i] = f.a.readyUser(f.admin, mobile())
	}
	var ok, full atomic.Int32
	var wg sync.WaitGroup
	for _, tok := range toks {
		wg.Add(1)
		go func(tok string) {
			defer wg.Done()
			r := f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil)
			switch {
			case r.Status == 200:
				ok.Add(1)
			case r.Error.Code == "MEETING_FULL":
				full.Add(1)
			}
		}(tok)
	}
	wg.Wait()
	if ok.Load() != 3 || full.Load() != n-3 {
		t.Fatalf("admitted=%d full=%d (max 3)", ok.Load(), full.Load())
	}
}

func TestMeetings_LeaseExpiryWorkerRevokesAbandonedPress(t *testing.T) {
	f := newMeetingFixture(t, func(c *config.Config) {
		c.PTT.LeaseTTL = 2 * time.Second
		c.PTT.WorkerInterval = 200 * time.Millisecond
	})
	c, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); f.a.app.Run(c) }()
	defer func() { cancel(); <-done }()
	j := f.join()
	f.ptt(j, "start", 1).expect(t, 200, "")
	deadline := time.Now().Add(5 * time.Second)
	for f.a.lk.canPublish(f.talkRoom, j.identity) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if f.a.lk.canPublish(f.talkRoom, j.identity) {
		t.Fatal("abandoned press was not revoked by the worker")
	}
	var reason string
	requireNoErr(t, testDB.QueryRow(ctx(t), `SELECT end_reason FROM ptt_events WHERE participant_id=$1`, j.participantID).Scan(&reason))
	if reason != "LEASE_EXPIRED" {
		t.Fatalf("end reason %s", reason)
	}
}
