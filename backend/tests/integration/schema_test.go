//go:build integration

package integration

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"voicemeetingplatform/backend/internal/database"
)

// ---- migrations ----------------------------------------------------------------

func TestMigrations_FullUpDownUpCycleIsClean(t *testing.T) {
	// A full up/down cycle against a hosted database takes longer than ctx()'s 30 s.
	c, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	dbURL, drop, err := createDatabase(c, os.Getenv("DATABASE_URL"))
	requireNoErr(t, err)
	defer drop()

	mg, err := database.NewMigrator(dbURL)
	requireNoErr(t, err)
	defer func() { _ = mg.Close() }()

	requireNoErr(t, mg.Up())
	v, dirty, err := mg.Version()
	requireNoErr(t, err)
	if v != 15 || dirty {
		t.Fatalf("after up: version=%d dirty=%v", v, dirty)
	}

	requireNoErr(t, mg.Down())
	conn, err := pgxConnect(c, dbURL)
	requireNoErr(t, err)
	defer func() { _ = conn.Close(c) }()

	var leftovers int
	requireNoErr(t, conn.QueryRow(c, `
		SELECT (SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename <> 'schema_migrations')
		     + (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public')
		     + (SELECT count(*) FROM pg_class WHERE relkind='S' AND relnamespace='public'::regnamespace)
		     + (SELECT count(*) FROM pg_extension WHERE extname='citext')`).Scan(&leftovers))
	if leftovers != 0 {
		t.Fatalf("down migration left %d objects behind", leftovers)
	}

	requireNoErr(t, mg.Up())
}

// Migration 000015 converts existing hyphenated sign-in IDs (USR-100001 →
// USR100001, ADM-100001 → ADM100001) and its down migration restores them.
func TestMigration15_ConvertsExistingIDsAndRestoresOnDown(t *testing.T) {
	c, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	dbURL, drop, err := createDatabase(c, os.Getenv("DATABASE_URL"))
	requireNoErr(t, err)
	defer drop()

	mg, err := database.NewMigrator(dbURL)
	requireNoErr(t, err)
	defer func() { _ = mg.Close() }()
	requireNoErr(t, mg.Steps(14))

	conn, err := pgxConnect(c, dbURL)
	requireNoErr(t, err)
	defer func() { _ = conn.Close(c) }()
	var adminID, admPub, admUser, usrPub string
	requireNoErr(t, conn.QueryRow(c, `INSERT INTO admins (role, username, display_name, password_hash, status)
		VALUES ('ADMIN', '', 'Host', $1, 'ACTIVE') RETURNING id, public_admin_id, username::text`, testHash).
		Scan(&adminID, &admPub, &admUser))
	requireNoErr(t, conn.QueryRow(c, `INSERT INTO users (admin_id, mobile_number, display_name, password_hash, created_by_admin_id)
		VALUES ($1, '+919876543210', 'U', $2, $1) RETURNING public_user_id`, adminID, testHash).Scan(&usrPub))
	if admPub != "ADM-100001" || admUser != admPub || usrPub != "USR-100001" {
		t.Fatalf("before 000015: admin %q/%q, user %q", admPub, admUser, usrPub)
	}

	requireNoErr(t, mg.Steps(1))
	requireNoErr(t, conn.QueryRow(c, `SELECT public_admin_id, username::text FROM admins WHERE id=$1`, adminID).Scan(&admPub, &admUser))
	requireNoErr(t, conn.QueryRow(c, `SELECT public_user_id FROM users WHERE admin_id=$1`, adminID).Scan(&usrPub))
	if admPub != "ADM100001" || admUser != "ADM100001" || usrPub != "USR100001" {
		t.Fatalf("after 000015: admin %q/%q, user %q", admPub, admUser, usrPub)
	}
	// New rows get the new format; the IDs are immutable again.
	var nextUser string
	requireNoErr(t, conn.QueryRow(c, `INSERT INTO users (admin_id, mobile_number, display_name, password_hash, created_by_admin_id)
		VALUES ($1, '+919876543211', 'V', $2, $1) RETURNING public_user_id`, adminID, testHash).Scan(&nextUser))
	if nextUser != "USR100002" {
		t.Fatalf("next User ID = %q", nextUser)
	}
	_, err = conn.Exec(c, `UPDATE users SET public_user_id='USR999999' WHERE public_user_id='USR100001'`)
	requireViolation(t, err, "users_public_user_id_immutable")
	_, err = conn.Exec(c, `UPDATE users SET mobile_number='+447911123456' WHERE public_user_id='USR100001'`)
	requireViolation(t, err, "users_mobile_india")

	requireNoErr(t, mg.Steps(-1))
	requireNoErr(t, conn.QueryRow(c, `SELECT public_admin_id, username::text FROM admins WHERE id=$1`, adminID).Scan(&admPub, &admUser))
	requireNoErr(t, conn.QueryRow(c, `SELECT public_user_id FROM users WHERE mobile_number='+919876543210'`).Scan(&usrPub))
	if admPub != "ADM-100001" || admUser != "ADM-100001" || usrPub != "USR-100001" {
		t.Fatalf("after down: admin %q/%q, user %q", admPub, admUser, usrPub)
	}
}

// ---- admins ---------------------------------------------------------------------

func TestAdmins_UsernameCaseInsensitiveUniqueAndRoleImmutable(t *testing.T) {
	f := fx(t)
	id := f.admin("ADMIN")
	var username string
	requireNoErr(t, testDB.QueryRow(ctx(t), `SELECT username FROM admins WHERE id=$1`, id).Scan(&username))

	_, err := testDB.Exec(ctx(t), `INSERT INTO admins (role, username, display_name, email, password_hash, status)
		VALUES ('ADMIN', upper($1), 'X', $2, $3, 'ACTIVE')`, username, uniq("e")+"@example.test", testHash)
	requireViolation(t, err, "admins_username_key")

	_, err = testDB.Exec(ctx(t), `UPDATE admins SET role='SUPER_ADMIN' WHERE id=$1`, id)
	requireViolation(t, err, "admins_role_immutable")
}

func TestAdmins_ActiveAccountRequiresPassword(t *testing.T) {
	u := uniq("adm")
	_, err := testDB.Exec(ctx(t), `INSERT INTO admins (role, username, display_name, email, status) VALUES ('ADMIN', $1, 'X', $2, 'ACTIVE')`,
		u, u+"@example.test")
	requireViolation(t, err, "admins_password_required")

	_, err = testDB.Exec(ctx(t), `INSERT INTO admins (role, username, display_name, email, status) VALUES ('ADMIN', $1, 'X', $2, 'PENDING_INVITATION')`,
		u, u+"@example.test")
	requireNoErr(t, err)
}

// ---- users ----------------------------------------------------------------------

func TestUsers_MobileUniquePerAdminOnly(t *testing.T) {
	f := fx(t)
	adminA, adminB := f.admin("ADMIN"), f.admin("ADMIN")
	m := mobile()
	f.user(adminA, m)

	_, err := testDB.Exec(ctx(t), `INSERT INTO users (admin_id, mobile_number, display_name, password_hash, created_by_admin_id)
		VALUES ($1, $2, 'Dup', $3, $1)`, adminA, m, testHash)
	requireViolation(t, err, "users_admin_mobile_key")

	f.user(adminB, m) // same number under a different Admin is allowed
}

func TestUsers_PublicIDGeneratedSequentialAndImmutable(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	id1, pub1 := f.user(a, mobile())
	_, pub2 := f.user(a, mobile())
	if !userIDRe.MatchString(pub1) || pub2 <= pub1 {
		t.Fatalf("unexpected public ids %q, %q", pub1, pub2)
	}
	_, err := testDB.Exec(ctx(t), `UPDATE users SET public_user_id='USR999999' WHERE id=$1`, id1)
	requireViolation(t, err, "users_public_user_id_immutable")

	other := f.admin("ADMIN")
	_, err = testDB.Exec(ctx(t), `UPDATE users SET admin_id=$2 WHERE id=$1`, id1, other)
	requireViolation(t, err, "users_admin_id_immutable")
}

func TestUsers_SuperAdminCannotOwnUsers(t *testing.T) {
	sa := fx(t).admin("SUPER_ADMIN")
	_, err := testDB.Exec(ctx(t), `INSERT INTO users (admin_id, mobile_number, display_name, password_hash, created_by_admin_id)
		VALUES ($1, $2, 'X', $3, $1)`, sa, mobile(), testHash)
	requireViolation(t, err, "users_owner_is_admin")
}

func TestUsers_DeletedUsersMustBeAnonymised(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	id, _ := f.user(a, mobile())
	_, err := testDB.Exec(ctx(t), `UPDATE users SET status='DELETED', deleted_at=now(), deleted_by_admin_id=$2 WHERE id=$1`, id, a)
	requireViolation(t, err, "users_deleted_anonymised")

	_, err = testDB.Exec(ctx(t), `UPDATE users SET status='DELETED', deleted_at=now(), deleted_by_admin_id=$2,
		mobile_number=NULL, password_hash=NULL, display_name='Deleted User' WHERE id=$1`, id, a)
	requireNoErr(t, err)
}

func TestAccessLinks_OnePerUserAndCodeFormat(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	u, _ := f.user(a, mobile())
	code := "abcdefghijklmnopqrstuv" + randHex(2)
	_, err := testDB.Exec(ctx(t), `INSERT INTO user_access_links (admin_id, user_id, link_code) VALUES ($1,$2,$3)`, a, u, code)
	requireNoErr(t, err)
	_, err = testDB.Exec(ctx(t), `INSERT INTO user_access_links (admin_id, user_id, link_code) VALUES ($1,$2,$3)`, a, u, code+"x")
	requireViolation(t, err, "user_access_links_user_key")

	u2, _ := f.user(a, mobile())
	_, err = testDB.Exec(ctx(t), `INSERT INTO user_access_links (admin_id, user_id, link_code) VALUES ($1,$2,'short')`, a, u2)
	requireViolation(t, err, "user_access_links_code_format")

	b := f.admin("ADMIN")
	_, err = testDB.Exec(ctx(t), `INSERT INTO user_access_links (admin_id, user_id, link_code) VALUES ($1,$2,$3)`, b, u2, code+"y")
	requireViolation(t, err, "user_access_links_user_fk")
}

// ---- retention policies -----------------------------------------------------------

func TestRetention_OneActivePolicyImmutableNoDelete(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	p := f.policy(a, 30)

	_, err := testDB.Exec(ctx(t), `INSERT INTO recording_retention_policies (admin_id, retention_days, created_by_admin_id) VALUES ($1, 60, $1)`, a)
	requireViolation(t, err, "recording_retention_policies_one_active")

	_, err = testDB.Exec(ctx(t), `UPDATE recording_retention_policies SET retention_days=90 WHERE id=$1`, p)
	requireViolation(t, err, "recording_retention_policies_immutable")

	_, err = testDB.Exec(ctx(t), `DELETE FROM recording_retention_policies WHERE id=$1`, p)
	requireViolation(t, err, "recording_retention_policies_no_delete")

	_, err = testDB.Exec(ctx(t), `UPDATE recording_retention_policies SET status='SUPERSEDED', superseded_at=now() WHERE id=$1`, p)
	requireNoErr(t, err)
	_, err = testDB.Exec(ctx(t), `UPDATE recording_retention_policies SET status='ACTIVE', superseded_at=NULL WHERE id=$1`, p)
	requireViolation(t, err, "recording_retention_policies_immutable")
	f.policy(a, 60) // new active version allowed after supersede
}

func TestRetention_ValueAndOwnerValidation(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	for _, days := range []int{0, -1, 1000001} {
		_, err := testDB.Exec(ctx(t), `INSERT INTO recording_retention_policies (admin_id, retention_days, created_by_admin_id) VALUES ($1,$2,$1)`, a, days)
		requireViolation(t, err, "recording_retention_policies_days_range")
	}
	sa := f.admin("SUPER_ADMIN")
	_, err := testDB.Exec(ctx(t), `INSERT INTO recording_retention_policies (admin_id, retention_days, created_by_admin_id) VALUES ($1,30,$1)`, sa)
	requireViolation(t, err, "recording_retention_policies_owner_is_admin")
}

// ---- meetings: retention gate (ADR-0001 §7) --------------------------------------

func TestMeetings_RequireRetentionPolicy(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")

	// Missing policy: the gate trigger runs before the NOT NULL check, so a
	// missing and an inactive policy produce the same named violation.
	_, err := testDB.Exec(ctx(t), `INSERT INTO meetings (admin_id, livekit_room_name, livekit_talk_room_name) VALUES ($1, $2, $2 || '-t')`, a, uniq("room"))
	requireViolation(t, err, "meetings_retention_policy_active")

	p := f.policy(a, 30)
	_, err = testDB.Exec(ctx(t), `UPDATE recording_retention_policies SET status='SUPERSEDED', superseded_at=now() WHERE id=$1`, p)
	requireNoErr(t, err)
	_, err = insertMeeting(ctx(t), testDB, a, p)
	requireViolation(t, err, "meetings_retention_policy_active")
}

func TestMeetings_CannotUseAnotherAdminsPolicy(t *testing.T) {
	f := fx(t)
	a, b := f.admin("ADMIN"), f.admin("ADMIN")
	pb := f.policy(b, 30)
	_, err := insertMeeting(ctx(t), testDB, a, pb)
	// The trigger runs before the FK check and does not find an ACTIVE policy for (a, pb).
	requireViolation(t, err, "meetings_retention_policy_active")
}

func TestMeetings_SuperAdminCannotBypassAndInactiveAdminCannotStart(t *testing.T) {
	f := fx(t)
	sa := f.admin("SUPER_ADMIN")
	a := f.admin("ADMIN")
	p := f.policy(a, 30)

	_, err := insertMeeting(ctx(t), testDB, sa, p)
	requireViolation(t, err, "meetings_owner_is_admin")

	_, err = testDB.Exec(ctx(t), `UPDATE admins SET status='DEACTIVATED', deactivated_at=now() WHERE id=$1`, a)
	requireNoErr(t, err)
	_, err = insertMeeting(ctx(t), testDB, a, p)
	requireViolation(t, err, "meetings_owner_active")
}

// A meeting insert that races a policy change must wait for it and then fail on
// the superseded version rather than slipping through.
func TestMeetings_RetentionGateIsAtomicUnderConcurrentPolicyChange(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	p := f.policy(a, 30)
	c := ctx(t)

	tx, err := testDB.Begin(c)
	requireNoErr(t, err)
	defer func() { _ = tx.Rollback(c) }()
	_, err = tx.Exec(c, `UPDATE recording_retention_policies SET status='SUPERSEDED', superseded_at=now() WHERE id=$1`, p)
	requireNoErr(t, err)

	result := make(chan error, 1)
	go func() {
		_, err := insertMeeting(c, testDB, a, p)
		result <- err
	}()

	select {
	case err := <-result:
		t.Fatalf("meeting insert did not wait for the concurrent policy change (err=%v)", err)
	case <-time.After(300 * time.Millisecond):
	}

	_, err = tx.Exec(c, `INSERT INTO recording_retention_policies (admin_id, retention_days, created_by_admin_id) VALUES ($1, 60, $1)`, a)
	requireNoErr(t, err)
	requireNoErr(t, tx.Commit(c))

	requireViolation(t, <-result, "meetings_retention_policy_active")
}

func TestMeetings_OneActiveMeetingPerAdminUnderConcurrency(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	p := f.policy(a, 30)

	const workers = 12
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes, uniqueViolations := 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := insertMeeting(context.Background(), testDB, a, p)
			mu.Lock()
			defer mu.Unlock()
			var pgErr *pgconn.PgError
			switch {
			case err == nil:
				successes++
			case errors.As(err, &pgErr) && pgErr.ConstraintName == "meetings_one_active_per_admin":
				uniqueViolations++
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if successes != 1 || uniqueViolations != workers-1 {
		t.Fatalf("successes=%d uniqueViolations=%d", successes, uniqueViolations)
	}
}

func TestMeetings_StatusOnlyMovesForwardAndNewMeetingAfterEnd(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	p := f.policy(a, 30)
	m := f.meeting(a, p)
	f.endMeeting(m)

	_, err := testDB.Exec(ctx(t), `UPDATE meetings SET status='LIVE' WHERE id=$1`, m)
	requireViolation(t, err, "meetings_status_transition")

	f.meeting(a, p) // a new meeting is allowed once the previous one has ended
}

// ---- cross-tenant integrity --------------------------------------------------------

func TestTenantIsolation_CompositeForeignKeys(t *testing.T) {
	f := fx(t)
	a, b := f.admin("ADMIN"), f.admin("ADMIN")
	ma := f.meeting(a, f.policy(a, 30))
	mb := f.meeting(b, f.policy(b, 30))
	ua, _ := f.user(a, mobile())
	ub, _ := f.user(b, mobile())

	// Admin A's meeting cannot contain Admin B's user, whichever admin_id is claimed.
	_, err := testDB.Exec(ctx(t), `INSERT INTO meeting_participants (admin_id, meeting_id, user_id, livekit_identity) VALUES ($1,$2,$3,'x')`, a, ma, ub)
	requireViolation(t, err, "meeting_participants_user_fk")
	_, err = testDB.Exec(ctx(t), `INSERT INTO meeting_participants (admin_id, meeting_id, user_id, livekit_identity) VALUES ($1,$2,$3,'x')`, b, ma, ub)
	requireViolation(t, err, "meeting_participants_meeting_fk")

	_, err = testDB.Exec(ctx(t), `INSERT INTO notifications (admin_id, user_id, type, meeting_id, title, body) VALUES ($1,$2,'MEETING_STARTED',$3,'t','b')`, a, ua, mb)
	requireViolation(t, err, "notifications_meeting_fk")

	_, err = testDB.Exec(ctx(t), `INSERT INTO meeting_user_mutes (meeting_id, user_id, admin_id, muted_by_admin_id) VALUES ($1,$2,$3,$3)`, ma, ub, a)
	requireViolation(t, err, "meeting_user_mutes_user_fk")

	_, err = testDB.Exec(ctx(t), `INSERT INTO device_tokens (admin_id, user_id, platform, channel, token) VALUES ($1,$2,'ANDROID','FCM',$3)`, a, ub, uniq("tok"))
	requireViolation(t, err, "device_tokens_user_fk")
}

func TestPTT_EventsBoundToParticipantAndDeduplicated(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	m := f.meeting(a, f.policy(a, 30))
	u1, _ := f.user(a, mobile())
	u2, _ := f.user(a, mobile())
	p1 := f.participant(a, m, u1)
	f.ptt(a, m, u1, p1, 1)

	_, err := testDB.Exec(ctx(t), `INSERT INTO ptt_events (admin_id, meeting_id, user_id, participant_id, client_seq, started_at, ended_at, end_reason)
		VALUES ($1,$2,$3,$4,1,now(),now(),'RELEASED')`, a, m, u1, p1)
	requireViolation(t, err, "ptt_events_participant_seq_key")

	// User 2 cannot record PTT against User 1's participant session.
	_, err = testDB.Exec(ctx(t), `INSERT INTO ptt_events (admin_id, meeting_id, user_id, participant_id, client_seq, started_at, ended_at, end_reason)
		VALUES ($1,$2,$3,$4,2,now(),now(),'RELEASED')`, a, m, u2, p1)
	requireViolation(t, err, "ptt_events_participant_fk")

	_, err = testDB.Exec(ctx(t), `INSERT INTO meeting_participants (admin_id, meeting_id, user_id, livekit_identity) VALUES ($1,$2,$3,'dup')`, a, m, u1)
	requireViolation(t, err, "meeting_participants_one_open_session")
}

// ADR-0005: the database refuses open PTT segments that violate the rules,
// independent of the service layer.
func TestPTT_DatabaseRefusesInvalidOpenSegments(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	m := f.meeting(a, f.policy(a, 30))
	u, _ := f.user(a, mobile())
	p := f.participant(a, m, u)
	open := func(seq int, lease string) error {
		_, err := testDB.Exec(ctx(t), `INSERT INTO ptt_events (admin_id, meeting_id, user_id, participant_id, client_seq, started_at, lease_expires_at)
			VALUES ($1,$2,$3,$4,$5,clock_timestamp(),clock_timestamp() + $6::interval)`, a, m, u, p, seq, lease)
		return err
	}
	requireViolation(t, open(1, "-1 second"), "ptt_events_open_has_lease")

	_, err := testDB.Exec(ctx(t), `INSERT INTO meeting_user_mutes (meeting_id, user_id, admin_id, muted_by_admin_id) VALUES ($1,$2,$3,$3)`, m, u, a)
	requireNoErr(t, err)
	requireViolation(t, open(2, "10 seconds"), "ptt_not_muted")
	_, err = testDB.Exec(ctx(t), `DELETE FROM meeting_user_mutes WHERE meeting_id=$1`, m)
	requireNoErr(t, err)

	_, err = testDB.Exec(ctx(t), `UPDATE meetings SET global_mute=true WHERE id=$1`, m)
	requireNoErr(t, err)
	requireViolation(t, open(3, "10 seconds"), "ptt_not_global_muted")
	_, err = testDB.Exec(ctx(t), `UPDATE meetings SET global_mute=false WHERE id=$1`, m)
	requireNoErr(t, err)

	requireNoErr(t, open(4, "10 seconds"))
	requireViolation(t, open(5, "10 seconds"), "ptt_events_one_open_per_participant")

	// Ended segments are immutable (no reopening, no rewriting of times).
	_, err = testDB.Exec(ctx(t), `UPDATE ptt_events SET ended_at=clock_timestamp(), end_reason='RELEASED' WHERE participant_id=$1 AND client_seq=4`, p)
	requireNoErr(t, err)
	_, err = testDB.Exec(ctx(t), `UPDATE ptt_events SET ended_at=NULL, end_reason=NULL WHERE participant_id=$1 AND client_seq=4`, p)
	requireViolation(t, err, "ptt_events_ended_immutable")

	_, err = testDB.Exec(ctx(t), `UPDATE meeting_participants SET left_at=now(), leave_reason='LEFT' WHERE id=$1`, p)
	requireNoErr(t, err)
	requireViolation(t, open(6, "10 seconds"), "ptt_participant_open")

	f.endMeeting(m)
	requireViolation(t, open(7, "10 seconds"), "ptt_meeting_live")
}

// ---- recordings ----------------------------------------------------------------------

func TestRecordings_ExpiryDerivedFromMeetingPolicyAndImmutable(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	p30 := f.policy(a, 30)
	m := f.meeting(a, p30)

	var recID string
	var days int
	var expiryDays float64
	// Caller-supplied retention/expiry values are ignored; the DB derives them.
	requireNoErr(t, testDB.QueryRow(ctx(t), `
		INSERT INTO recordings (admin_id, meeting_id, type, retention_policy_id, retention_days, expires_at)
		VALUES ($1, $2, 'COMPLETE', $3, 9999, now() + interval '1 day')
		RETURNING id, retention_days, extract(epoch FROM expires_at - created_at) / 86400`,
		a, m, p30).Scan(&recID, &days, &expiryDays))
	if days != 30 || expiryDays != 30 {
		t.Fatalf("retention_days=%d expiry=%v days, want 30/30", days, expiryDays)
	}

	// Policy changes mid-meeting: new recordings in this meeting keep the meeting's
	// policy; the existing recording's expiry is unchanged.
	_, err := testDB.Exec(ctx(t), `UPDATE recording_retention_policies SET status='SUPERSEDED', superseded_at=now() WHERE id=$1`, p30)
	requireNoErr(t, err)
	f.policy(a, 7)

	u, _ := f.user(a, mobile())
	part := f.participant(a, m, u)
	ev := f.ptt(a, m, u, part, 1)
	requireNoErr(t, testDB.QueryRow(ctx(t), `
		INSERT INTO recordings (admin_id, meeting_id, type, user_id, ptt_event_id, retention_policy_id, retention_days, expires_at)
		VALUES ($1,$2,'PTT',$3,$4,$5,0,now()) RETURNING retention_days`, a, m, u, ev, p30).Scan(&days))
	if days != 30 {
		t.Fatalf("PTT recording in existing meeting got retention_days=%d, want 30", days)
	}

	_, err = testDB.Exec(ctx(t), `UPDATE recordings SET expires_at = expires_at + interval '1 day' WHERE id=$1`, recID)
	requireViolation(t, err, "recordings_expiry_immutable")
}

func TestRecordings_TypeRulesUniquenessAndTerminalDeletion(t *testing.T) {
	f := fx(t)
	a, b := f.admin("ADMIN"), f.admin("ADMIN")
	pa := f.policy(a, 30)
	m := f.meeting(a, pa)
	ua, _ := f.user(a, mobile())
	ub, _ := f.user(b, mobile())
	ev := f.ptt(a, m, ua, f.participant(a, m, ua), 1)

	ins := `INSERT INTO recordings (admin_id, meeting_id, type, user_id, ptt_event_id, retention_policy_id, retention_days, expires_at)
	        VALUES ($1,$2,$3,$4,$5,$6,1,now()) RETURNING id`
	var id string

	err := testDB.QueryRow(ctx(t), ins, a, m, "PTT", nil, nil, pa).Scan(&id)
	requireViolation(t, err, "recordings_ptt_fields")

	err = testDB.QueryRow(ctx(t), ins, a, m, "PTT", ub, ev, pa).Scan(&id)
	requireViolation(t, err, "recordings_user_fk")

	requireNoErr(t, testDB.QueryRow(ctx(t), ins, a, m, "COMPLETE", nil, nil, pa).Scan(&id))
	err = testDB.QueryRow(ctx(t), ins, a, m, "COMPLETE", nil, nil, pa).Scan(&id)
	requireViolation(t, err, "recordings_one_complete_per_meeting")

	_, err = testDB.Exec(ctx(t), `UPDATE recordings SET status='COMPLETED' WHERE id=$1`, id)
	requireViolation(t, err, "recordings_completed_fields")

	_, err = testDB.Exec(ctx(t), `UPDATE recordings SET status='DELETED', deleted_at=now(), deletion_reason='MANUAL' WHERE id=$1`, id)
	requireViolation(t, err, "recordings_deletion_actor")
	_, err = testDB.Exec(ctx(t), `UPDATE recordings SET status='DELETED', deleted_at=now(), deletion_reason='MANUAL', deleted_by_admin_id=$2 WHERE id=$1`, id, a)
	requireNoErr(t, err)
	_, err = testDB.Exec(ctx(t), `UPDATE recordings SET status='FAILED' WHERE id=$1`, id)
	requireViolation(t, err, "recordings_deleted_terminal")
}

// ---- sessions & audit -----------------------------------------------------------------

func TestSessions_SubjectConsistency(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	u, _ := f.user(a, mobile())
	_, err := testDB.Exec(ctx(t), `INSERT INTO sessions (subject_type, admin_id, user_id, family_id, token_hash, expires_at)
		VALUES ('USER', $1, $2, gen_random_uuid(), $3, now() + interval '1 day')`, a, u, []byte(randHex(16)))
	requireViolation(t, err, "sessions_subject_fk_check")
}

func TestAuditLogs_AppendOnly(t *testing.T) {
	var id int64
	requireNoErr(t, testDB.QueryRow(ctx(t), `INSERT INTO audit_logs (actor_type, action, outcome) VALUES ('SYSTEM', 'retention.cleanup', 'SUCCESS') RETURNING id`).Scan(&id))

	_, err := testDB.Exec(ctx(t), `UPDATE audit_logs SET outcome='FAILURE' WHERE id=$1`, id)
	requireViolation(t, err, "audit_logs_append_only")
	_, err = testDB.Exec(ctx(t), `DELETE FROM audit_logs WHERE id=$1`, id)
	requireViolation(t, err, "audit_logs_append_only")
	_, err = testDB.Exec(ctx(t), `TRUNCATE audit_logs`)
	requireViolation(t, err, "audit_logs_append_only")

	_, err = testDB.Exec(ctx(t), `INSERT INTO audit_logs (actor_type, actor_user_id, action, outcome) VALUES ('ADMIN', gen_random_uuid(), 'user.login', 'SUCCESS')`)
	requireViolation(t, err, "audit_logs_actor_fields")
}

// ---- Phase 3 decisions (ADR-0002) ------------------------------------------------

func TestUsers_MobileMustBeIndian(t *testing.T) {
	a := fx(t).admin("ADMIN")
	for _, bad := range []string{"9876543210", "+0123456789", "+91 98765 43210", "+1234", "+447911123456", "+915876543210"} {
		_, err := testDB.Exec(ctx(t), `INSERT INTO users (admin_id, mobile_number, display_name, password_hash, created_by_admin_id)
			VALUES ($1, $2, 'X', $3, $1)`, a, bad, testHash)
		requireViolation(t, err, "users_mobile_india")
	}
}

func TestUsers_DeletedRequiresPlaceholderAndNoEmail(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	id, _ := f.user(a, mobile())
	_, err := testDB.Exec(ctx(t), `UPDATE users SET email='x@example.test' WHERE id=$1`, id)
	requireNoErr(t, err)
	_, err = testDB.Exec(ctx(t), `UPDATE users SET status='DELETED', deleted_at=now(), deleted_by_admin_id=$2,
		mobile_number=NULL, password_hash=NULL, display_name='Deleted User' WHERE id=$1`, id, a)
	requireViolation(t, err, "users_deleted_anonymised") // email not cleared
}

func TestRetention_SuperAdminChangeRequiresReason(t *testing.T) {
	f := fx(t)
	a, sa := f.admin("ADMIN"), f.admin("SUPER_ADMIN")
	_, err := testDB.Exec(ctx(t), `INSERT INTO recording_retention_policies (admin_id, retention_days, created_by_admin_id)
		VALUES ($1, 30, $2)`, a, sa)
	requireViolation(t, err, "recording_retention_policies_reason_required")
	_, err = testDB.Exec(ctx(t), `INSERT INTO recording_retention_policies (admin_id, retention_days, created_by_admin_id, change_reason)
		VALUES ($1, 30, $2, 'Legal hold request #42')`, a, sa)
	requireNoErr(t, err)
}

func TestRecordings_LegalRequestDeletionRequiresNote(t *testing.T) {
	f := fx(t)
	a := f.admin("ADMIN")
	m := f.meeting(a, f.policy(a, 30))
	var id string
	requireNoErr(t, testDB.QueryRow(ctx(t), `INSERT INTO recordings (admin_id, meeting_id, type, retention_policy_id, retention_days, expires_at)
		SELECT $1, $2, 'COMPLETE', retention_policy_id, 1, now() FROM meetings WHERE id=$2 RETURNING id`, a, m).Scan(&id))
	_, err := testDB.Exec(ctx(t), `UPDATE recordings SET status='DELETED', deleted_at=now(), deletion_reason='LEGAL_REQUEST', deleted_by_admin_id=$2 WHERE id=$1`, id, a)
	requireViolation(t, err, "recordings_legal_request_note")
	_, err = testDB.Exec(ctx(t), `UPDATE recordings SET storage_deleted_at=now() WHERE id=$1`, id)
	requireViolation(t, err, "recordings_storage_deleted_only_when_deleted")
}

func TestAdmins_ProfileConstraints(t *testing.T) {
	u := uniq("adm")
	_, err := testDB.Exec(ctx(t), `INSERT INTO admins (role, username, email, password_hash, status) VALUES ('ADMIN', $1, $2, $3, 'ACTIVE')`,
		u, u+"@example.test", testHash)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23502" {
		t.Fatalf("display_name must be mandatory, got %v", err)
	}
	id := fx(t).admin("ADMIN")
	_, err = testDB.Exec(ctx(t), `UPDATE admins SET mobile_number='9876543210' WHERE id=$1`, id)
	requireViolation(t, err, "admins_mobile_india")
	_, err = testDB.Exec(ctx(t), `UPDATE admins SET display_name='' WHERE id=$1`, id)
	requireViolation(t, err, "admins_display_name_length")
}
