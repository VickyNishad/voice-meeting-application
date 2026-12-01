//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/database"
)

// testDB is a throwaway, fully migrated database shared by the schema tests.
var testDB *pgxpool.Pool

// testBaseURL is the server URL used to create throwaway databases.
var testBaseURL string

func TestMain(m *testing.M) {
	code, err := runWithTestDB(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "integration setup:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func runWithTestDB(m *testing.M) (int, error) {
	if err := config.LoadDotEnv("../../../.env.dev"); err != nil {
		return 0, err
	}
	// Tests create and drop databases, so they never use the application's
	// DATABASE_URL (which may be a hosted database). Precedence:
	// TEST_DATABASE_URL, then LOCAL_DATABASE_URL, then DATABASE_URL.
	baseURL := ""
	for _, k := range []string{"TEST_DATABASE_URL", "LOCAL_DATABASE_URL", "DATABASE_URL"} {
		if v := os.Getenv(k); v != "" {
			baseURL = v
			break
		}
	}
	if baseURL == "" {
		return 0, errors.New("TEST_DATABASE_URL / LOCAL_DATABASE_URL is not set")
	}
	if err := requireLocalDatabase(baseURL); err != nil {
		return 0, err
	}
	testBaseURL = baseURL
	// Everything else in the tests reads DATABASE_URL.
	_ = os.Setenv("DATABASE_URL", baseURL)
	ctx := context.Background()
	dbURL, drop, err := createDatabase(ctx, baseURL)
	if err != nil {
		return 0, err
	}
	defer drop()

	mg, err := database.NewMigrator(dbURL)
	if err != nil {
		return 0, err
	}
	if err := mg.Up(); err != nil {
		return 0, fmt.Errorf("migrate up: %w", err)
	}
	_ = mg.Close()

	pc, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		return 0, err
	}
	pc.ConnConfig.Tracer = database.QueryTracer() // per-request statement counts, as in production
	testDB, err = pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return 0, err
	}
	defer testDB.Close()
	return m.Run(), nil
}

// createDatabase creates a uniquely named database and returns its URL and a drop func.
func createDatabase(ctx context.Context, baseURL string) (string, func(), error) {
	admin, err := pgx.Connect(ctx, baseURL)
	if err != nil {
		return "", nil, fmt.Errorf("connect: %w", err)
	}
	name := "vmtest_" + randHex(6)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		_ = admin.Close(ctx)
		return "", nil, fmt.Errorf("create database: %w", err)
	}
	u, _ := url.Parse(baseURL)
	u.Path = "/" + name
	drop := func() {
		dctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = admin.Exec(dctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		_ = admin.Close(dctx)
	}
	return u.String(), drop, nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var seq atomic.Int64

func uniq(prefix string) string { return fmt.Sprintf("%s%d_%s", prefix, seq.Add(1), randHex(3)) }

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return c
}

// requireViolation asserts err is a PostgreSQL error naming the given constraint.
func requireViolation(t *testing.T, err error, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("expected violation of %q, got %v", constraint, err)
	}
	if pgErr.ConstraintName != constraint {
		t.Fatalf("expected violation of %q, got %s (constraint=%q): %s",
			constraint, pgErr.Code, pgErr.ConstraintName, pgErr.Message)
	}
}

func requireNoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// ---- fixtures ---------------------------------------------------------------

const testHash = "$argon2id$v=19$m=65536,t=3,p=2$c2FsdA$aGFzaA" // shape only; never verified

type fixture struct{ t *testing.T }

func fx(t *testing.T) fixture { return fixture{t: t} }

func (f fixture) admin(role string) string {
	f.t.Helper()
	u := uniq("adm")
	var id string
	requireNoErr(f.t, testDB.QueryRow(ctx(f.t),
		`INSERT INTO admins (role, username, display_name, email, password_hash, status)
		 VALUES ($1, $2, 'Fixture Admin', $3, $4, 'ACTIVE') RETURNING id`,
		role, u, u+"@example.test", testHash).Scan(&id))
	return id
}

func (f fixture) user(adminID, mobile string) (id, publicID string) {
	f.t.Helper()
	requireNoErr(f.t, testDB.QueryRow(ctx(f.t),
		`INSERT INTO users (admin_id, mobile_number, display_name, password_hash, created_by_admin_id)
		 VALUES ($1, $2, 'Test User', $3, $1) RETURNING id, public_user_id`,
		adminID, mobile, testHash).Scan(&id, &publicID))
	return id, publicID
}

func (f fixture) policy(adminID string, days int) string {
	f.t.Helper()
	var id string
	requireNoErr(f.t, testDB.QueryRow(ctx(f.t),
		`INSERT INTO recording_retention_policies (admin_id, retention_days, created_by_admin_id)
		 VALUES ($1, $2, $1) RETURNING id`, adminID, days).Scan(&id))
	return id
}

func insertMeeting(c context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, adminID, policyID string) (string, error) {
	var id string
	err := q.QueryRow(c,
		`INSERT INTO meetings (admin_id, retention_policy_id, livekit_room_name, livekit_talk_room_name)
		 VALUES ($1, $2, $3, $3 || '-talk') RETURNING id`, adminID, policyID, uniq("room_")).Scan(&id)
	return id, err
}

func (f fixture) meeting(adminID, policyID string) string {
	f.t.Helper()
	id, err := insertMeeting(ctx(f.t), testDB, adminID, policyID)
	requireNoErr(f.t, err)
	return id
}

func (f fixture) endMeeting(meetingID string) {
	f.t.Helper()
	_, err := testDB.Exec(ctx(f.t),
		`UPDATE meetings SET status='ENDED', ending_at=now(), ended_at=now(), end_reason='HOST_ENDED' WHERE id=$1`,
		meetingID)
	requireNoErr(f.t, err)
}

func (f fixture) participant(adminID, meetingID, userID string) string {
	f.t.Helper()
	var id string
	requireNoErr(f.t, testDB.QueryRow(ctx(f.t),
		`INSERT INTO meeting_participants (admin_id, meeting_id, user_id, livekit_identity)
		 VALUES ($1, $2, $3, $4) RETURNING id`, adminID, meetingID, userID, uniq("lk_")).Scan(&id))
	return id
}

func (f fixture) ptt(adminID, meetingID, userID, participantID string, clientSeq int) string {
	f.t.Helper()
	var id string
	requireNoErr(f.t, testDB.QueryRow(ctx(f.t),
		`INSERT INTO ptt_events (admin_id, meeting_id, user_id, participant_id, client_seq, started_at, ended_at, end_reason)
		 VALUES ($1, $2, $3, $4, $5, now(), now(), 'RELEASED') RETURNING id`,
		adminID, meetingID, userID, participantID, clientSeq).Scan(&id))
	return id
}

// mobile returns a unique, valid E.164 Indian mobile number.
func mobile() string { return fmt.Sprintf("+9198%08d", seq.Add(1)%100000000) }

func pgxConnect(c context.Context, url string) (*pgx.Conn, error) { return pgx.Connect(c, url) }

// requireLocalDatabase refuses to create/drop test databases anywhere but a
// local server, unless ALLOW_REMOTE_TEST_DB=1 is set explicitly.
func requireLocalDatabase(raw string) error {
	if os.Getenv("ALLOW_REMOTE_TEST_DB") == "1" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("parse test database URL: %w", err)
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1", "postgres":
		return nil
	}
	return fmt.Errorf("refusing to run integration tests against non-local database host %q "+
		"(set TEST_DATABASE_URL to a local server, or ALLOW_REMOTE_TEST_DB=1)", u.Hostname())
}
