//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/redisclient"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/service"
)

// fakePerms models LiveKit publish permission per identity and records calls.
type fakePerms struct {
	mu          sync.Mutex
	state       map[string]bool
	calls       []string // "grant:<id>" / "revoke:<id>"
	grantDelay  time.Duration
	grantErr    error
	applyOnFail bool // a failed grant was nevertheless applied (timeout after apply)
	revokeErr   error
}

func newFakePerms() *fakePerms { return &fakePerms{state: map[string]bool{}} }

func (f *fakePerms) GrantPublish(ctx context.Context, room, id string) error {
	f.mu.Lock()
	d, gerr, apply := f.grantDelay, f.grantErr, f.applyOnFail
	f.mu.Unlock()
	if d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "grant:"+id)
	if gerr != nil {
		if apply {
			f.state[id] = true
		}
		return gerr
	}
	f.state[id] = true
	return nil
}

func (f *fakePerms) RevokePublish(_ context.Context, room, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "revoke:"+id)
	if f.revokeErr != nil {
		return f.revokeErr
	}
	f.state[id] = false
	return nil
}

func (f *fakePerms) can(id string) bool { f.mu.Lock(); defer f.mu.Unlock(); return f.state[id] }
func (f *fakePerms) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if len(c) >= len(prefix) && c[:len(prefix)] == prefix {
			n++
		}
	}
	return n
}
func (f *fakePerms) set(fn func(f *fakePerms)) { f.mu.Lock(); fn(f); f.mu.Unlock() }

// pttEnv is one LIVE split-room meeting with a joined User.
type pttEnv struct {
	t        *testing.T
	svc      *service.PTTService
	perms    *fakePerms
	admin    string
	meeting  string
	talkRoom string
	user     string
	part     string
	identity string
}

func pttDeps(t *testing.T, rdb *redis.Client) *service.Deps {
	if rdb == nil {
		rdb = redis.NewClient(&redis.Options{Addr: os.Getenv("REDIS_ADDR"), Password: os.Getenv("REDIS_PASSWORD")})
		t.Cleanup(func() { _ = rdb.Close() })
	}
	return &service.Deps{
		Store:   repository.NewStore(testDB),
		Limiter: redisclient.NewRateLimiter(rdb, "vmtest:"+randHex(4)+":"),
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func newPTTEnv(t *testing.T, mutate func(*service.PTTSettings)) *pttEnv {
	t.Helper()
	f := fx(t)
	e := &pttEnv{t: t, perms: newFakePerms()}
	e.admin = f.admin("ADMIN")
	e.meeting = f.meeting(e.admin, f.policy(e.admin, 30))
	requireNoErr(t, testDB.QueryRow(ctx(t), `SELECT livekit_talk_room_name FROM meetings WHERE id=$1`, e.meeting).Scan(&e.talkRoom))
	e.user, _ = f.user(e.admin, mobile())
	e.part = f.participant(e.admin, e.meeting, e.user)
	requireNoErr(t, testDB.QueryRow(ctx(t), `SELECT livekit_identity FROM meeting_participants WHERE id=$1`, e.part).Scan(&e.identity))
	set := service.DefaultPTTSettings()
	if mutate != nil {
		mutate(&set)
	}
	e.svc = service.NewPTTService(pttDeps(t, nil), e.perms, set)
	return e
}

func userPrincipal(adminID, userID string) auth.Principal {
	return auth.Principal{Kind: auth.KindUser, Role: auth.RoleUser, ID: uuid.MustParse(userID), Tenant: uuid.MustParse(adminID)}
}

func (e *pttEnv) p() auth.Principal { return userPrincipal(e.admin, e.user) }
func (e *pttEnv) mid() uuid.UUID    { return uuid.MustParse(e.meeting) }

func (e *pttEnv) start(seq int64) (service.PTTLease, error) {
	return e.svc.Start(ctx(e.t), e.p(), e.mid(), seq)
}
func (e *pttEnv) stop(seq int64) (service.PTTStopResult, error) {
	return e.svc.Stop(ctx(e.t), e.p(), e.mid(), seq, false)
}

type segRow struct {
	reason              *string
	started, granted    *time.Time
	ended, revoked, exp *time.Time
}

func (e *pttEnv) seg(seq int64) segRow {
	e.t.Helper()
	var s segRow
	var st time.Time
	requireNoErr(e.t, testDB.QueryRow(ctx(e.t),
		`SELECT end_reason, started_at, granted_at, ended_at, revoked_at, lease_expires_at FROM ptt_events
		  WHERE participant_id=$1 AND client_seq=$2`, e.part, seq).Scan(&s.reason, &st, &s.granted, &s.ended, &s.revoked, &s.exp))
	s.started = &st
	return s
}

func requireCode(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	var ae *apperror.Error
	if !errors.As(err, &ae) || ae.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func str(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

// ---------------------------------------------------------------------------

func TestPTT_StartGrantsStopRevokesWithAuthoritativeTimes(t *testing.T) {
	e := newPTTEnv(t, nil)
	if e.perms.can(e.identity) {
		t.Fatal("publish permission must be off before any press")
	}
	l, err := e.start(1)
	requireNoErr(t, err)
	if !e.perms.can(e.identity) {
		t.Fatal("grant not applied")
	}
	if l.LeaseExpiresAt.Sub(l.GrantedAt) != 10*time.Second || l.RenewAfter <= 0 {
		t.Fatalf("unexpected lease %+v", l)
	}
	res, err := e.stop(1)
	requireNoErr(t, err)
	if e.perms.can(e.identity) || res.EndReason != "RELEASED" || res.PTTID == nil || *res.PTTID != l.PTTID {
		t.Fatalf("stop: perm=%v res=%+v", e.perms.can(e.identity), res)
	}
	s := e.seg(1)
	if s.granted == nil || s.ended == nil || s.revoked == nil || s.granted.Before(*s.started) || s.ended.Before(*s.granted) {
		t.Fatalf("authoritative times wrong: %+v", s)
	}
}

func TestPTT_IdempotencyAndOrdering(t *testing.T) {
	e := newPTTEnv(t, nil)
	a, err := e.start(1)
	requireNoErr(t, err)
	b, err := e.start(1) // retried request
	requireNoErr(t, err)
	if a.PTTID != b.PTTID || e.perms.count("grant:") != 1 {
		t.Fatalf("duplicate start not idempotent: %v %v grants=%d", a.PTTID, b.PTTID, e.perms.count("grant:"))
	}
	r1, err := e.stop(1)
	requireNoErr(t, err)
	r2, err := e.stop(1)
	requireNoErr(t, err)
	if *r1.PTTID != *r2.PTTID || *r1.EndedAt != *r2.EndedAt {
		t.Fatal("duplicate stop not idempotent")
	}
	_, err = e.start(1) // late retry after release
	requireCode(t, err, apperror.CodePTTNotActive)
	_, err = e.start(0) // older sequence
	requireCode(t, err, apperror.CodePTTSequenceStale)

	// Stop arrives before its start (client timed out): tombstone, start never granted.
	grants := e.perms.count("grant:")
	r, err := e.stop(5)
	requireNoErr(t, err)
	if r.EndReason != "CANCELLED" {
		t.Fatalf("want CANCELLED, got %+v", r)
	}
	_, err = e.start(5)
	requireCode(t, err, apperror.CodePTTNotActive)
	if e.perms.count("grant:") != grants || e.perms.can(e.identity) {
		t.Fatal("cancelled press must never be granted")
	}
}

func TestPTT_ConcurrentDuplicateStartsGrantOnce(t *testing.T) {
	e := newPTTEnv(t, nil)
	e.perms.set(func(f *fakePerms) { f.grantDelay = 100 * time.Millisecond })
	var wg sync.WaitGroup
	ids := make([]uuid.UUID, 8)
	errs := make([]error, 8)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			l, err := e.start(3)
			ids[i], errs[i] = l.PTTID, err
		}(i)
	}
	wg.Wait()
	for i := range ids {
		if errs[i] != nil || ids[i] != ids[0] {
			t.Fatalf("request %d: id=%v err=%v", i, ids[i], errs[i])
		}
	}
	if n := e.perms.count("grant:"); n != 1 {
		t.Fatalf("grants=%d, want 1", n)
	}
}

func TestPTT_ValidationDeniesGrant(t *testing.T) {
	e := newPTTEnv(t, nil)
	f := fx(t)
	// Admins/Super Admins cannot use PTT.
	_, err := e.svc.Start(ctx(t), auth.Principal{Role: auth.RoleAdmin, ID: uuid.MustParse(e.admin), Tenant: uuid.MustParse(e.admin)}, e.mid(), 1)
	requireCode(t, err, apperror.CodeForbidden)
	// Another tenant's User cannot see the meeting.
	other := f.admin("ADMIN")
	ou, _ := f.user(other, mobile())
	_, err = e.svc.Start(ctx(t), userPrincipal(other, ou), e.mid(), 1)
	requireCode(t, err, apperror.CodeNotFound)
	// Same tenant, but not joined.
	u2, _ := f.user(e.admin, mobile())
	_, err = e.svc.Start(ctx(t), userPrincipal(e.admin, u2), e.mid(), 1)
	requireCode(t, err, apperror.CodePTTNotInMeeting)

	_, err = testDB.Exec(ctx(t), `INSERT INTO meeting_user_mutes (meeting_id, user_id, admin_id, muted_by_admin_id) VALUES ($1,$2,$3,$3)`, e.meeting, e.user, e.admin)
	requireNoErr(t, err)
	_, err = e.start(1)
	requireCode(t, err, apperror.CodePTTMuted)
	_, err = testDB.Exec(ctx(t), `DELETE FROM meeting_user_mutes WHERE meeting_id=$1`, e.meeting)
	requireNoErr(t, err)

	_, err = testDB.Exec(ctx(t), `UPDATE meetings SET global_mute=true WHERE id=$1`, e.meeting)
	requireNoErr(t, err)
	_, err = e.start(2)
	requireCode(t, err, apperror.CodePTTGlobalMuted)
	_, err = testDB.Exec(ctx(t), `UPDATE meetings SET global_mute=false WHERE id=$1`, e.meeting)
	requireNoErr(t, err)

	_, err = testDB.Exec(ctx(t), `UPDATE users SET status='DEACTIVATED', deactivated_at=now() WHERE id=$1`, e.user)
	requireNoErr(t, err)
	_, err = e.start(3)
	requireCode(t, err, apperror.CodeForbidden)
	_, err = testDB.Exec(ctx(t), `UPDATE users SET status='ACTIVE', deactivated_at=NULL WHERE id=$1`, e.user)
	requireNoErr(t, err)

	f.endMeeting(e.meeting)
	_, err = e.start(4)
	requireCode(t, err, apperror.CodeMeetingNotLive)

	if n := e.perms.count("grant:"); n != 0 {
		t.Fatalf("no grant may be issued for denied presses, got %d", n)
	}
}

func TestPTT_TerminatingEventsCloseAndRevoke(t *testing.T) {
	cases := []struct {
		name, sql, reason string
	}{
		{"host mute", `INSERT INTO meeting_user_mutes (meeting_id, user_id, admin_id, muted_by_admin_id) VALUES ($1,$2,$3,$3)`, "HOST_MUTED"},
		{"global mute", `UPDATE meetings SET global_mute=true WHERE id=$1 AND $2::uuid IS NOT NULL AND $3::uuid IS NOT NULL`, "GLOBAL_MUTED"},
		{"meeting end", `UPDATE meetings SET status='ENDED', ending_at=now(), ended_at=now(), end_reason='HOST_ENDED' WHERE id=$1 AND $2::uuid IS NOT NULL AND $3::uuid IS NOT NULL`, "MEETING_ENDED"},
		{"disconnect", `UPDATE meeting_participants SET left_at=now(), leave_reason='DISCONNECTED' WHERE meeting_id=$1 AND user_id=$2 AND $3::uuid IS NOT NULL`, "DISCONNECTED"},
		{"deactivation", `UPDATE users SET status='DEACTIVATED', deactivated_at=now() WHERE id=$2 AND $1::uuid IS NOT NULL AND $3::uuid IS NOT NULL`, "ACCOUNT_DEACTIVATED"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPTTEnv(t, nil)
			_, err := e.start(1)
			requireNoErr(t, err)
			_, err = testDB.Exec(ctx(t), c.sql, e.meeting, e.user, e.admin)
			requireNoErr(t, err)
			s := e.seg(1)
			if s.ended == nil || str(s.reason) != c.reason || s.revoked != nil {
				t.Fatalf("segment not closed into outbox: reason=%s %+v", str(s.reason), s)
			}
			n, err := e.svc.ProcessRevokeOutbox(ctx(t))
			requireNoErr(t, err)
			if n < 1 || e.perms.can(e.identity) || e.seg(1).revoked == nil {
				t.Fatalf("outbox did not revoke: n=%d perm=%v", n, e.perms.can(e.identity))
			}
		})
	}
}

// A Host mute issued while a grant is in flight must win: it waits for the
// start transaction, closes the new segment, and the revoke follows the grant.
func TestPTT_MuteRacingGrantIsSerialised(t *testing.T) {
	e := newPTTEnv(t, nil)
	e.perms.set(func(f *fakePerms) { f.grantDelay = 400 * time.Millisecond })
	done := make(chan error, 1)
	go func() { _, err := e.start(1); done <- err }()
	time.Sleep(150 * time.Millisecond) // start holds its locks, grant in flight
	muteStart := time.Now()
	_, err := testDB.Exec(ctx(t), `INSERT INTO meeting_user_mutes (meeting_id, user_id, admin_id, muted_by_admin_id) VALUES ($1,$2,$3,$3)`, e.meeting, e.user, e.admin)
	requireNoErr(t, err)
	waited := time.Since(muteStart)
	requireNoErr(t, <-done)
	if waited < 150*time.Millisecond {
		t.Fatalf("mute did not wait for the in-flight grant (waited %s)", waited)
	}
	if s := e.seg(1); str(s.reason) != "HOST_MUTED" {
		t.Fatalf("segment not closed by mute: %s", str(s.reason))
	}
	_, err = e.svc.ProcessRevokeOutbox(ctx(t))
	requireNoErr(t, err)
	if e.perms.can(e.identity) {
		t.Fatal("muted user still holds publish permission")
	}
	e.perms.mu.Lock()
	order := fmt.Sprint(e.perms.calls)
	e.perms.mu.Unlock()
	if order != "[grant:"+e.identity+" revoke:"+e.identity+"]" {
		t.Fatalf("call order %s", order)
	}
	_, err = e.start(2)
	requireCode(t, err, apperror.CodePTTMuted)
}

func TestPTT_GrantFailureNeverLeavesPermission(t *testing.T) {
	t.Run("error", func(t *testing.T) {
		e := newPTTEnv(t, nil)
		e.perms.set(func(f *fakePerms) { f.grantErr = errors.New("livekit unavailable") })
		_, err := e.start(1)
		requireCode(t, err, apperror.CodePTTGrantFailed)
		if s := e.seg(1); str(s.reason) != "GRANT_FAILED" || s.revoked == nil || e.perms.can(e.identity) {
			t.Fatalf("reason=%s revoked=%v perm=%v", str(s.reason), s.revoked, e.perms.can(e.identity))
		}
	})
	t.Run("timeout after apply", func(t *testing.T) {
		e := newPTTEnv(t, func(s *service.PTTSettings) { s.GrantTimeout = 100 * time.Millisecond })
		e.perms.set(func(f *fakePerms) { f.grantDelay = time.Second })
		_, err := e.start(1)
		requireCode(t, err, apperror.CodePTTGrantFailed)
		e.perms.set(func(f *fakePerms) { f.grantDelay = 0; f.grantErr = context.DeadlineExceeded; f.applyOnFail = true })
		_, err = e.start(2)
		requireCode(t, err, apperror.CodePTTGrantFailed)
		if e.perms.can(e.identity) {
			t.Fatal("grant applied by LiveKit despite timeout was not revoked")
		}
	})
	t.Run("revoke also fails → outbox", func(t *testing.T) {
		e := newPTTEnv(t, nil)
		e.perms.set(func(f *fakePerms) {
			f.grantErr, f.applyOnFail, f.revokeErr = context.DeadlineExceeded, true, errors.New("down")
		})
		_, err := e.start(1)
		requireCode(t, err, apperror.CodePTTGrantFailed)
		if s := e.seg(1); s.revoked != nil {
			t.Fatal("unconfirmed revoke must stay in the outbox")
		}
		e.perms.set(func(f *fakePerms) { f.revokeErr = nil })
		_, err = e.svc.ProcessRevokeOutbox(ctx(t))
		requireNoErr(t, err)
		if e.perms.can(e.identity) || e.seg(1).revoked == nil {
			t.Fatal("outbox retry did not revoke")
		}
	})
}

func TestPTT_StopRevokeFailureIsRetried(t *testing.T) {
	e := newPTTEnv(t, nil)
	_, err := e.start(1)
	requireNoErr(t, err)
	e.perms.set(func(f *fakePerms) { f.revokeErr = errors.New("down") })
	r, err := e.stop(1)
	requireNoErr(t, err) // the release itself is recorded
	if r.EndReason != "RELEASED" || e.seg(1).revoked != nil {
		t.Fatal("stop must record the end and queue the revoke")
	}
	e.perms.set(func(f *fakePerms) { f.revokeErr = nil })
	_, err = e.svc.ProcessRevokeOutbox(ctx(t))
	requireNoErr(t, err)
	if e.perms.can(e.identity) {
		t.Fatal("permission not revoked by retry")
	}
}

// A delayed revoke of an old press must not cut off a newer, legitimate press.
func TestPTT_OutboxDoesNotRevokeNewerLease(t *testing.T) {
	e := newPTTEnv(t, nil)
	_, err := e.start(1)
	requireNoErr(t, err)
	e.perms.set(func(f *fakePerms) { f.revokeErr = errors.New("down") })
	_, err = e.stop(1)
	requireNoErr(t, err)
	e.perms.set(func(f *fakePerms) { f.revokeErr = nil })
	_, err = e.start(2)
	requireNoErr(t, err)
	revokes := e.perms.count("revoke:")
	_, err = e.svc.ProcessRevokeOutbox(ctx(t))
	requireNoErr(t, err)
	if !e.perms.can(e.identity) || e.perms.count("revoke:") != revokes || e.seg(1).revoked == nil {
		t.Fatal("outbox revoked a newer active lease")
	}
}

func TestPTT_NewPressSupersedesLostRelease(t *testing.T) {
	e := newPTTEnv(t, nil)
	_, err := e.start(1)
	requireNoErr(t, err)
	_, err = e.start(2) // release of 1 was lost
	requireNoErr(t, err)
	if str(e.seg(1).reason) != "SUPERSEDED" || e.seg(2).ended != nil || !e.perms.can(e.identity) {
		t.Fatal("supersede failed")
	}
}

func TestPTT_AbandonedPressExpiresAndRenewExtends(t *testing.T) {
	// Timings are generous: each database call to a hosted database costs ~100 ms.
	e := newPTTEnv(t, func(s *service.PTTSettings) { s.LeaseTTL = 4 * time.Second })
	_, err := e.start(1)
	requireNoErr(t, err)
	time.Sleep(2 * time.Second)
	_, err = e.svc.Renew(ctx(t), e.p(), e.mid(), 1)
	requireNoErr(t, err)
	time.Sleep(2500 * time.Millisecond) // beyond the first lease, within the renewed one
	// ExpireLeases is global (other tests' leases may expire too): assert on this segment.
	_, err = e.svc.ExpireLeases(ctx(t))
	requireNoErr(t, err)
	if e.seg(1).ended != nil || !e.perms.can(e.identity) {
		t.Fatalf("renewed lease expired early: reason=%s can=%v", str(e.seg(1).reason), e.perms.can(e.identity))
	}
	time.Sleep(2500 * time.Millisecond) // no further renew: abandoned
	n, err := e.svc.ExpireLeases(ctx(t))
	requireNoErr(t, err)
	if n < 1 || e.perms.can(e.identity) || str(e.seg(1).reason) != "LEASE_EXPIRED" || e.seg(1).revoked == nil {
		t.Fatalf("abandoned press not recovered: n=%d perm=%v reason=%s", n, e.perms.can(e.identity), str(e.seg(1).reason))
	}
	_, err = e.svc.Renew(ctx(t), e.p(), e.mid(), 1)
	requireCode(t, err, apperror.CodePTTNotActive)
}

func TestPTT_RedisFailureFailsClosed(t *testing.T) {
	e := newPTTEnv(t, nil)
	dead := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond, MaxRetries: -1})
	t.Cleanup(func() { _ = dead.Close() })
	svc := service.NewPTTService(pttDeps(t, dead), e.perms, service.DefaultPTTSettings())
	_, err := svc.Start(ctx(t), e.p(), e.mid(), 1)
	requireCode(t, err, apperror.CodeUnavailable)
	if e.perms.count("grant:") != 0 {
		t.Fatal("grant issued while Redis was unavailable")
	}
}

func TestPTT_DatabaseFailureFailsClosed(t *testing.T) {
	e := newPTTEnv(t, nil)
	c, cancel := context.WithCancel(context.Background())
	cancel() // every DB call fails
	if _, err := e.svc.Start(c, e.p(), e.mid(), 1); err == nil {
		t.Fatal("start succeeded without a database")
	}
	if e.perms.count("grant:") != 0 {
		t.Fatal("grant issued without a database")
	}
}

func TestPTT_RapidRepeatedPressesEndRevoked(t *testing.T) {
	e := newPTTEnv(t, func(s *service.PTTSettings) { s.StartLimit = 1000 })
	for i := int64(1); i <= 50; i++ {
		_, err := e.start(i)
		requireNoErr(t, err)
		_, err = e.stop(i)
		requireNoErr(t, err)
	}
	var open, unrevoked int
	requireNoErr(t, testDB.QueryRow(ctx(t),
		`SELECT count(*) FILTER (WHERE ended_at IS NULL), count(*) FILTER (WHERE revoked_at IS NULL)
		   FROM ptt_events WHERE participant_id=$1`, e.part).Scan(&open, &unrevoked))
	if open != 0 || unrevoked != 0 || e.perms.can(e.identity) || e.perms.count("grant:") != 50 {
		t.Fatalf("open=%d unrevoked=%d perm=%v grants=%d", open, unrevoked, e.perms.can(e.identity), e.perms.count("grant:"))
	}
}

func TestPTT_StartRateLimited(t *testing.T) {
	e := newPTTEnv(t, func(s *service.PTTSettings) { s.StartLimit = 3; s.StartWindow = time.Minute })
	for i := int64(1); i <= 3; i++ {
		_, err := e.start(i)
		requireNoErr(t, err)
	}
	_, err := e.start(4)
	requireCode(t, err, apperror.CodeRateLimited)
}

func TestPTT_SimultaneousUsers(t *testing.T) {
	e := newPTTEnv(t, nil)
	e.perms.set(func(f *fakePerms) { f.grantDelay = 20 * time.Millisecond })
	f := fx(t)
	const n = 20
	type u struct{ id, ident string }
	us := make([]u, n)
	for i := range us {
		id, _ := f.user(e.admin, mobile())
		p := f.participant(e.admin, e.meeting, id)
		var ident string
		requireNoErr(t, testDB.QueryRow(ctx(t), `SELECT livekit_identity FROM meeting_participants WHERE id=$1`, p).Scan(&ident))
		us[i] = u{id, ident}
	}
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range us {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = e.svc.Start(ctx(t), userPrincipal(e.admin, us[i].id), e.mid(), 1)
		}(i)
	}
	wg.Wait()
	for i := range us {
		if errs[i] != nil || !e.perms.can(us[i].ident) {
			t.Fatalf("user %d: err=%v", i, errs[i])
		}
	}
	// Global mute closes all of them; the outbox revokes all.
	_, err := testDB.Exec(ctx(t), `UPDATE meetings SET global_mute=true WHERE id=$1`, e.meeting)
	requireNoErr(t, err)
	_, err = e.svc.ProcessRevokeOutbox(ctx(t))
	requireNoErr(t, err)
	for i := range us {
		if e.perms.can(us[i].ident) {
			t.Fatalf("user %d still holds permission after global mute", i)
		}
	}
}

func TestPTT_GuardRevokesPublishWithoutLease(t *testing.T) {
	e := newPTTEnv(t, nil)
	// Replayed refreshed token: LiveKit shows publish permission, no lease exists.
	e.perms.set(func(f *fakePerms) { f.state[e.identity] = true })
	revoked, err := e.svc.EnforcePublishLease(ctx(t), e.talkRoom, e.identity)
	requireNoErr(t, err)
	if !revoked || e.perms.can(e.identity) {
		t.Fatal("guard did not revoke a publisher without a lease")
	}
	_, err = e.start(1)
	requireNoErr(t, err)
	revoked, err = e.svc.EnforcePublishLease(ctx(t), e.talkRoom, e.identity)
	requireNoErr(t, err)
	if revoked || !e.perms.can(e.identity) {
		t.Fatal("guard revoked a legitimate lease")
	}
	revoked, err = e.svc.EnforcePublishLease(ctx(t), e.talkRoom, "user:"+strconv.Itoa(42))
	requireNoErr(t, err)
	if !revoked {
		t.Fatal("unknown identity must be revoked")
	}
}

func leaseCache(t *testing.T) *redisclient.LeaseCache {
	rdb := redis.NewClient(&redis.Options{Addr: os.Getenv("REDIS_ADDR"), Password: os.Getenv("REDIS_PASSWORD")})
	t.Cleanup(func() { _ = rdb.Close() })
	return redisclient.NewLeaseCache(rdb, "vmtest:"+randHex(4)+":")
}

func TestPTT_LeaseIndexFastPathAndRecovery(t *testing.T) {
	e := newPTTEnv(t, nil)
	cache := leaseCache(t)
	e.svc.WithLeaseIndex(cache)

	// Grant indexes the identity before granting; stop removes it.
	_, err := e.start(1)
	requireNoErr(t, err)
	if has, _ := cache.Has(ctx(t), e.identity); !has {
		t.Fatal("granted identity must be indexed")
	}
	_, err = e.stop(1)
	requireNoErr(t, err)
	if has, _ := cache.Has(ctx(t), e.identity); has {
		t.Fatal("ended lease must be unindexed")
	}

	// Replayed token: no index entry → revoked on the fast path.
	e.perms.set(func(f *fakePerms) { f.state[e.identity] = true })
	revoked, err := e.svc.EnforcePublishLease(ctx(t), e.talkRoom, e.identity)
	requireNoErr(t, err)
	if !revoked || e.perms.can(e.identity) {
		t.Fatal("unindexed publisher must be revoked")
	}

	// Stale index (Redis lost the key) while a real lease is open: the fast
	// revoke is followed by restoring the grant.
	_, err = e.start(2)
	requireNoErr(t, err)
	requireNoErr(t, cache.Delete(ctx(t), e.identity))
	revoked, err = e.svc.EnforcePublishLease(ctx(t), e.talkRoom, e.identity)
	requireNoErr(t, err)
	if revoked || !e.perms.can(e.identity) {
		t.Fatalf("legitimate lease must be restored (revoked=%v can=%v)", revoked, e.perms.can(e.identity))
	}
	if has, _ := cache.Has(ctx(t), e.identity); !has {
		t.Fatal("restored lease must be re-indexed")
	}
}

func TestPTT_LeaseIndexUnavailableFailsClosed(t *testing.T) {
	e := newPTTEnv(t, nil)
	dead := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond, MaxRetries: -1})
	t.Cleanup(func() { _ = dead.Close() })
	e.svc.WithLeaseIndex(redisclient.NewLeaseCache(dead, "x:"))
	_, err := e.start(1)
	requireCode(t, err, apperror.CodeUnavailable)
	if e.perms.count("grant:") != 0 || e.perms.can(e.identity) {
		t.Fatal("no grant may be issued when the lease index is unavailable")
	}
}

// A deployment must never fast-revoke participants of rooms it does not own
// (another deployment may share the SFU).
func TestPTT_FastPathOnlyForOwnedRooms(t *testing.T) {
	e := newPTTEnv(t, nil)
	cache := leaseCache(t)
	e.svc.WithLeaseIndex(cache)
	e.perms.set(func(f *fakePerms) { f.state[e.identity] = true })
	if e.svc.FastRevokeIfUnleased(ctx(t), e.talkRoom, e.identity) || !e.perms.can(e.identity) {
		t.Fatal("unregistered (foreign) room must not be fast-revoked")
	}
	e.svc.RegisterTalkRoom(ctx(t), e.talkRoom)
	if !e.svc.FastRevokeIfUnleased(ctx(t), e.talkRoom, e.identity) || e.perms.can(e.identity) {
		t.Fatal("owned room: unleased publisher must be fast-revoked")
	}
	e.svc.UnregisterTalkRoom(ctx(t), e.talkRoom)
	e.perms.set(func(f *fakePerms) { f.state[e.identity] = true })
	if e.svc.FastRevokeIfUnleased(ctx(t), e.talkRoom, e.identity) {
		t.Fatal("unregistered room after meeting end must not be fast-revoked")
	}
}
