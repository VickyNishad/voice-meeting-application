//go:build integration

package integration

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"voicemeetingplatform/backend/internal/livekit"
)

// Recovery of LiveKit rooms that the SFU closed while the meeting is still
// LIVE (empty/departure timeout, e.g. the guard left during a backend restart).
// Decision 2026-11-08: recreate the rooms; never end the meeting for it.

func (f *meetingFixture) creates(room string) int { return f.a.lk.count("create:" + room) }

func (f *meetingFixture) recreateAudits() int {
	f.a.t.Helper()
	var n int
	requireNoErr(f.a.t, testDB.QueryRow(ctx(f.a.t), `SELECT count(*) FROM audit_logs
		WHERE action = 'meeting.livekit_rooms_recreated' AND target_id = $1`, f.meetingID).Scan(&n))
	return n
}

func (f *meetingFixture) status() string {
	f.a.t.Helper()
	var s string
	requireNoErr(f.a.t, testDB.QueryRow(ctx(f.a.t), `SELECT status FROM meetings WHERE id = $1`, f.meetingID).Scan(&s))
	return s
}

func (f *meetingFixture) openSessions() int {
	f.a.t.Helper()
	var n int
	requireNoErr(f.a.t, testDB.QueryRow(ctx(f.a.t), `SELECT count(*) FROM meeting_participants
		WHERE meeting_id = $1 AND left_at IS NULL`, f.meetingID).Scan(&n))
	return n
}

func TestMeetingRooms_JoinRecreatesMissingRooms(t *testing.T) {
	f := newMeetingFixture(t, nil)
	f.a.lk.vanish(f.listenRoom, f.talkRoom)

	u, tok := f.a.readyUser(f.admin, mobile())
	r := f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil).expect(t, 200, "")
	if !f.a.lk.roomExists(f.listenRoom) || !f.a.lk.roomExists(f.talkRoom) {
		t.Fatal("a successful join requires both rooms to exist")
	}
	// Same names (tokens issued earlier stay valid), same configuration.
	if videoGrant(t, r.str("listen", "token"))["room"] != f.listenRoom || videoGrant(t, r.str("talk", "token"))["room"] != f.talkRoom {
		t.Fatal("tokens must target the meeting's own rooms")
	}
	f.a.lk.mu.Lock()
	capL, capT := f.a.lk.capacity[f.listenRoom], f.a.lk.capacity[f.talkRoom]
	f.a.lk.mu.Unlock()
	var maxP int
	requireNoErr(t, testDB.QueryRow(ctx(t), `SELECT max_participants FROM meetings WHERE id=$1`, f.meetingID).Scan(&maxP))
	if capL != maxP+3 || capT != maxP+3 {
		t.Fatalf("recreated capacity %d/%d, want %d", capL, capT, maxP+3) // Users + Host, guard, recorder
	}
	// User permissions are unchanged: no publish in either token.
	if videoGrant(t, r.str("talk", "token"))["canPublish"] == true || videoGrant(t, r.str("listen", "token"))["canPublish"] == true {
		t.Fatal("recreation must not widen User permissions")
	}
	if f.status() != "LIVE" || f.recreateAudits() != 1 || f.creates(f.listenRoom) != 2 || f.creates(f.talkRoom) != 2 {
		t.Fatalf("status=%s audits=%d creates=%d/%d", f.status(), f.recreateAudits(), f.creates(f.listenRoom), f.creates(f.talkRoom))
	}
	// Push-to-talk works in the recreated TALK room.
	f.a.lk.connect(f.talkRoom, r.str("identity"), false)
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/ptt/start", tok, map[string]any{"clientSeq": 1}).expect(t, 200, "")
	if !f.a.lk.canPublish(f.talkRoom, r.str("identity")) {
		t.Fatal("PTT grant must apply in the recreated room")
	}
	_ = u

	// Only the missing room is recreated.
	f.a.lk.vanish(f.talkRoom)
	_, tok2 := f.a.readyUser(f.admin, mobile())
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok2, nil).expect(t, 200, "")
	if f.creates(f.listenRoom) != 2 || f.creates(f.talkRoom) != 3 {
		t.Fatalf("only the missing room may be recreated: creates=%d/%d", f.creates(f.listenRoom), f.creates(f.talkRoom))
	}
}

func TestMeetingRooms_HostConnectionRecreatesMissingRooms(t *testing.T) {
	f := newMeetingFixture(t, nil)
	f.a.lk.vanish(f.listenRoom, f.talkRoom)
	r := f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/host-token", f.admin, nil).expect(t, 200, "")
	if !f.a.lk.roomExists(f.listenRoom) || !f.a.lk.roomExists(f.talkRoom) {
		t.Fatal("Host tokens require both rooms to exist")
	}
	if videoGrant(t, r.str("listen", "token"))["canPublish"] != true {
		t.Fatal("Host keeps publish in LISTEN")
	}
}

func TestMeetingRooms_ConcurrentJoinsRecreateOnce(t *testing.T) {
	f := newMeetingFixture(t, nil)
	const n = 12
	toks := make([]string, n)
	for i := range toks {
		_, toks[i] = f.a.readyUser(f.admin, mobile())
	}
	f.a.lk.vanish(f.listenRoom, f.talkRoom)
	statuses := make([]int, n)
	var wg sync.WaitGroup
	for i, tok := range toks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil).Status
		}()
	}
	wg.Wait()
	for i, s := range statuses {
		if s != 200 {
			t.Fatalf("join %d: status %d", i, s)
		}
	}
	if c1, c2 := f.creates(f.listenRoom), f.creates(f.talkRoom); c1 != 2 || c2 != 2 {
		t.Fatalf("each room must be recreated exactly once, creates=%d/%d", c1, c2)
	}
	if f.recreateAudits() != 1 || f.openSessions() != n || f.status() != "LIVE" {
		t.Fatalf("audits=%d sessions=%d status=%s", f.recreateAudits(), f.openSessions(), f.status())
	}
}

func TestMeetingRooms_RecreationFailureIsRetryableAndAdmitsNobody(t *testing.T) {
	f := newMeetingFixture(t, nil)
	_, tok := f.a.readyUser(f.admin, mobile())
	f.a.lk.vanish(f.listenRoom, f.talkRoom)

	f.a.lk.set(func(l *fakeLiveKit) { l.failRooms = true })
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil).expect(t, 503, "SERVICE_UNAVAILABLE")
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/host-token", f.admin, nil).expect(t, 503, "SERVICE_UNAVAILABLE")
	f.a.lk.set(func(l *fakeLiveKit) { l.failRooms, l.failExists = false, true })
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil).expect(t, 503, "SERVICE_UNAVAILABLE")
	if f.openSessions() != 0 || f.recreateAudits() != 0 {
		t.Fatalf("a failed join must not admit anyone: sessions=%d audits=%d", f.openSessions(), f.recreateAudits())
	}
	if f.status() != "LIVE" {
		t.Fatal("a LiveKit failure must not end the meeting")
	}
	// The reconciler also fails safely and leaves the meeting LIVE.
	requireNoErr(t, f.a.app.Services.Meetings.Reconcile(ctx(t)))
	if f.status() != "LIVE" {
		t.Fatal("reconcile must not end the meeting")
	}
	// Retry succeeds once LiveKit is back.
	f.a.lk.set(func(l *fakeLiveKit) { l.failExists = false })
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil).expect(t, 200, "")
	if f.openSessions() != 1 || f.recreateAudits() != 1 {
		t.Fatalf("sessions=%d audits=%d", f.openSessions(), f.recreateAudits())
	}
}

// End while a recovery holds the meeting: End waits, then deletes the rooms the
// recovery created — no orphaned rooms, no LIVE meeting without rooms.
func TestMeetingRooms_EndDuringRecovery(t *testing.T) {
	f := newMeetingFixture(t, nil)
	_, tok := f.a.readyUser(f.admin, mobile())
	f.a.lk.vanish(f.listenRoom, f.talkRoom)

	inCreate, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	f.a.lk.set(func(l *fakeLiveKit) {
		l.beforeCreate = func(string) {
			once.Do(func() { close(inCreate); <-release })
		}
	})
	joinDone := make(chan resp, 1)
	go func() { joinDone <- f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil) }()
	<-inCreate // the recovery is inside CreateRoom, holding the meeting lock

	endDone := make(chan resp, 1)
	go func() { endDone <- f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/end", f.admin, nil) }()
	select {
	case r := <-endDone:
		t.Fatalf("End must wait for the in-flight recovery, returned %d", r.Status)
	case <-time.After(400 * time.Millisecond):
	}
	close(release)
	jr, er := <-joinDone, <-endDone
	er.expect(t, 200, "")
	// The join either completed before End (then End closed its session) or saw
	// the ended meeting; it never reports success for a meeting that is gone.
	if jr.Status != 200 && jr.Error.Code != "MEETING_NOT_LIVE" {
		t.Fatalf("join during end: %d %s", jr.Status, jr.Raw)
	}
	if f.status() != "ENDED" || f.a.lk.roomExists(f.listenRoom) || f.a.lk.roomExists(f.talkRoom) || f.openSessions() != 0 {
		t.Fatalf("after end: status=%s rooms=%v/%v sessions=%d", f.status(),
			f.a.lk.roomExists(f.listenRoom), f.a.lk.roomExists(f.talkRoom), f.openSessions())
	}
	// Nothing brings the rooms back for an ENDED meeting.
	f.a.lk.set(func(l *fakeLiveKit) { l.beforeCreate = nil })
	before := f.creates(f.listenRoom)
	requireNoErr(t, f.a.app.Services.Meetings.Reconcile(ctx(t)))
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil).expect(t, 409, "MEETING_NOT_LIVE")
	f.a.lk.set(func(l *fakeLiveKit) { l.nextEvent = &livekit.Event{Name: "room_finished", Room: f.listenRoom} })
	f.a.doWithHeaders(http.MethodPost, "/webhooks/livekit", map[string]string{"Authorization": "valid-signature"}, map[string]any{}).expect(t, 200, "")
	if f.creates(f.listenRoom) != before || f.a.lk.roomExists(f.listenRoom) {
		t.Fatal("rooms of an ENDED meeting must never be recreated")
	}
}

// End first: a later recovery attempt sees the ENDED meeting and creates nothing.
func TestMeetingRooms_NoRecoveryAfterEnd(t *testing.T) {
	f := newMeetingFixture(t, nil)
	_, tok := f.a.readyUser(f.admin, mobile())
	f.a.lk.vanish(f.listenRoom, f.talkRoom)
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/end", f.admin, nil).expect(t, 200, "")
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", tok, nil).expect(t, 409, "MEETING_NOT_LIVE")
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/host-token", f.admin, nil).expect(t, 409, "MEETING_NOT_LIVE")
	if f.creates(f.listenRoom) != 1 || f.creates(f.talkRoom) != 1 || f.recreateAudits() != 0 {
		t.Fatal("no room may be created for an ENDED meeting")
	}
}

// Root cause: the reconciler used to skip missing rooms of LIVE meetings. It
// now recreates them, and room_finished triggers recovery immediately.
func TestMeetingRooms_ReconcilerAndRoomFinishedRecover(t *testing.T) {
	f := newMeetingFixture(t, nil)
	f.a.lk.vanish(f.listenRoom, f.talkRoom)
	requireNoErr(t, f.a.app.Services.Meetings.Reconcile(ctx(t)))
	if !f.a.lk.roomExists(f.listenRoom) || !f.a.lk.roomExists(f.talkRoom) {
		t.Fatal("reconciler must recreate missing rooms of a LIVE meeting")
	}
	requireNoErr(t, f.a.app.Services.Meetings.Reconcile(ctx(t)))
	if f.creates(f.listenRoom) != 2 || f.recreateAudits() != 1 {
		t.Fatal("reconcile is idempotent once rooms exist")
	}

	f.a.lk.vanish(f.talkRoom)
	f.a.lk.set(func(l *fakeLiveKit) { l.nextEvent = &livekit.Event{Name: "room_finished", Room: f.talkRoom} })
	f.a.doWithHeaders(http.MethodPost, "/webhooks/livekit", map[string]string{"Authorization": "valid-signature"}, map[string]any{}).expect(t, 200, "")
	if !f.a.lk.roomExists(f.talkRoom) || f.creates(f.talkRoom) != 3 {
		t.Fatal("room_finished for a LIVE meeting must recreate the room")
	}
	if f.status() != "LIVE" {
		t.Fatal("the meeting stays LIVE")
	}
}

// Meeting identity, ownership, tenant scope, sessions and recordings are not
// changed by a recovery; another tenant's User cannot trigger one.
func TestMeetingRooms_StateConsistency(t *testing.T) {
	f := newMeetingFixture(t, nil)
	j := f.join()
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/mute-all", f.admin, nil).expect(t, 200, "")
	var recID string
	requireNoErr(t, testDB.QueryRow(ctx(t), `INSERT INTO recordings (admin_id, meeting_id, type, status, started_at)
		VALUES ($1, $2, 'COMPLETE', 'PROCESSING', now()) RETURNING id`, f.adminID, f.meetingID).Scan(&recID))
	snapshot := func() string {
		var s string
		requireNoErr(t, testDB.QueryRow(ctx(t), `SELECT concat_ws('|', m.id, m.admin_id, m.status, m.global_mute,
			m.retention_policy_id, m.started_at, m.livekit_room_name, m.livekit_talk_room_name,
			r.status, r.ended_at, r.updated_at, r.storage_key, r.retention_policy_id, r.expires_at)
			FROM meetings m JOIN recordings r ON r.meeting_id = m.id WHERE m.id = $1 AND r.id = $2`, f.meetingID, recID).Scan(&s))
		return s
	}
	before := snapshot()

	// Another Admin's User cannot see the meeting, so cannot trigger a recovery.
	f.a.lk.vanish(f.listenRoom, f.talkRoom)
	_, otherAdmin := f.a.hostWithPolicy()
	_, otherTok := f.a.readyUser(otherAdmin, mobile())
	f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", otherTok, nil).expect(t, 404, "NOT_FOUND")
	if f.a.lk.roomExists(f.listenRoom) || f.recreateAudits() != 0 {
		t.Fatal("a foreign User must not trigger a recovery")
	}

	// The joined User reconnects after the recovery: same session, same identity.
	r := f.a.do(http.MethodPost, "/meetings/"+f.meetingID+"/join", j.token, nil).expect(t, 200, "")
	if r.str("participantId") != j.participantID || r.str("identity") != j.identity {
		t.Fatalf("rejoin after recovery must reuse the session: %s", r.Raw)
	}
	if after := snapshot(); after != before {
		t.Fatalf("recovery changed meeting/recording state:\nbefore %s\nafter  %s", before, after)
	}
	if f.openSessions() != 1 {
		t.Fatalf("open sessions %d", f.openSessions())
	}
	// Global mute still applies after the recovery.
	f.a.lk.connect(f.talkRoom, j.identity, false)
	f.ptt(j, "start", 1).expect(t, 403, "PTT_GLOBAL_MUTED")
}
