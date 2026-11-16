//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"voicemeetingplatform/backend/internal/app"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/domain/account"
	"voicemeetingplatform/backend/internal/mailer"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/storage"
	"voicemeetingplatform/backend/internal/storage/s3test"
)

var fastArgon = auth.Argon2Params{MemoryKiB: 1024, Iterations: 1, Parallelism: 1, SaltLen: 16, KeyLen: 32}

type testApp struct {
	t       *testing.T
	h       http.Handler
	mail    *mailer.Capture
	objects storage.RecordingStorage
	cfg     *config.Config
	ip      string
	lk      *fakeLiveKit
	app     *app.App
}

// newTestApp wires the real application against the throwaway database and
// real Redis (isolated by a random key prefix).
func newTestApp(t *testing.T, mutate func(*config.Config)) *testApp {
	t.Helper()
	return newTestAppOn(t, testDB, mutate)
}

// newTestAppOn is newTestApp against a specific database.
func newTestAppOn(t *testing.T, db *pgxpool.Pool, mutate func(*config.Config)) *testApp {
	t.Helper()
	env := map[string]string{
		"APP_ENV": "dev", "DATABASE_URL": os.Getenv("DATABASE_URL"), "REDIS_ADDR": os.Getenv("REDIS_ADDR"),
		"REDIS_PASSWORD": os.Getenv("REDIS_PASSWORD"), "REDIS_DB": os.Getenv("REDIS_DB"),
		"REDIS_KEY_PREFIX": "vmtest:" + randHex(4) + ":",
		"JWT_SIGNING_KEY":  "test-signing-key-0123456789abcdef0123456789",
		"PUBLIC_BASE_URL":  "http://app.test", "ADMIN_DASHBOARD_URL": "http://admin.test",
		"SMTP_FROM": "no-reply@test", "LOGIN_RATE_LIMIT": "1000", "LOGIN_IP_RATE_LIMIT": "100000",
		"API_CORS_ALLOWED_ORIGINS": "http://admin.test", "ADMIN_REFRESH_COOKIE_SECURE": "true",
		"LIVEKIT_URL": "ws://livekit.test", "LIVEKIT_API_KEY": "testkey", "LIVEKIT_API_SECRET": "test-livekit-secret-0123456789abcdef",
		"STORAGE_PROVIDER": "local", "LOCAL_RECORDING_PATH": t.TempDir(),
	}
	cfg, err := config.LoadFrom(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	requireNoErr(t, err)
	if mutate != nil {
		mutate(cfg)
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	t.Cleanup(func() { _ = rdb.Close() })

	objs := testStorage(t, cfg.Storage.LocalPath)
	mail := &mailer.Capture{}
	logOut := io.Discard
	if os.Getenv("VMTEST_LOG") == "1" {
		logOut = os.Stderr
	}
	log := slog.New(slog.NewTextHandler(logOut, nil))
	lk := newFakeLiveKit()
	a, err := app.New(cfg, db, rdb, log, app.Overrides{Mailer: mail, Objects: objs, Argon2Params: &fastArgon,
		LiveKit: lk, Webhooks: lk, DisableGuard: true, DisableRecorder: true})
	requireNoErr(t, err)
	return &testApp{t: t, h: a.Handler, mail: mail, objects: objs, cfg: cfg, lk: lk, app: a,
		ip: fmt.Sprintf("10.%d.%d.%d", seq.Add(1)%250, seq.Add(1)%250, seq.Add(1)%250+1)}
}

// resp is a decoded API envelope.
type resp struct {
	Status  int
	Success bool           `json:"success"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data"`
	Error   struct {
		Code    string `json:"code"`
		Details []struct {
			Field   string `json:"field"`
			Message string `json:"message"`
		} `json:"details"`
	} `json:"error"`
	Raw     string
	Cookies []*http.Cookie
}

// cookie returns a Set-Cookie from the response.
func (r resp) cookie(name string) *http.Cookie {
	for _, c := range r.Cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func (a *testApp) do(method, path, token string, body any) resp {
	a.t.Helper()
	h := map[string]string{}
	if token != "" {
		h["Authorization"] = "Bearer " + token
	}
	return a.doWithHeaders(method, path, h, body)
}

// doWithHeaders sends a request with explicit headers.
func (a *testApp) doWithHeaders(method, path string, headers map[string]string, body any) resp {
	a.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		requireNoErr(a.t, err)
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, "/api/v1"+path, rdr)
	req.RemoteAddr = a.ip + ":40000"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	out := resp{Status: rec.Code, Raw: rec.Body.String()}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		a.t.Fatalf("%s %s: non-JSON response %d: %s", method, path, rec.Code, rec.Body.String())
	}
	out.Status = rec.Code
	out.Cookies = rec.Result().Cookies()
	return out
}

// dashboardOrigin is an allowed CORS origin in the test configuration.
const dashboardOrigin = "http://admin.test"

// adminRefresh calls the cookie-authenticated refresh as the dashboard would.
func (a *testApp) adminRefresh(cookie string) resp {
	a.t.Helper()
	return a.doWithHeaders(http.MethodPost, "/auth/admin/refresh", map[string]string{
		"Cookie": "vm_admin_refresh=" + cookie, "Origin": dashboardOrigin, "X-CSRF-Protection": "1"}, nil)
}

// expect asserts status (and error code when non-empty).
func (r resp) expect(t *testing.T, status int, code string) resp {
	t.Helper()
	if r.Status != status || (code != "" && r.Error.Code != code) {
		t.Fatalf("expected %d %s, got %d %s: %s", status, code, r.Status, r.Error.Code, r.Raw)
	}
	return r
}

func (r resp) str(path ...string) string {
	var cur any = r.Data
	for _, p := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = m[p]
	}
	switch v := cur.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	case nil:
		return ""
	}
	b, _ := json.Marshal(cur)
	return string(b)
}

// ---- seeding helpers ------------------------------------------------------------

const strongPW = "Hrse01"

// seedSuperAdmin inserts a Super Admin directly (bootstrap equivalent).
func seedSuperAdmin(t *testing.T, mustChange bool) (username string) {
	t.Helper()
	username = uniq("sa")
	hash, err := auth.NewPasswordHasher(fastArgon).Hash(strongPW)
	requireNoErr(t, err)
	_, err = repository.NewStore(testDB).R().Admins.Create(ctx(t), repository.NewAdmin{Role: "SUPER_ADMIN",
		Username: username, DisplayName: "Seed Super Admin", Email: username + "@example.test", PasswordHash: &hash, Status: account.AdminActive,
		MustChangePassword: mustChange})
	requireNoErr(t, err)
	return username
}

// adminLogin signs in by username (the Super Admin's method).
func (a *testApp) adminLogin(username, pw string) resp {
	return a.do(http.MethodPost, "/auth/admin/login", "", map[string]string{"username": username, "password": pw})
}

// adminLoginID signs in by User ID (the only method for regular Admins).
func (a *testApp) adminLoginID(userID, pw string) resp {
	return a.do(http.MethodPost, "/auth/admin/login", "", map[string]string{"userId": userID, "password": pw})
}

// superAdminToken seeds a ready-to-use Super Admin and returns its access token.
func (a *testApp) superAdminToken() string {
	a.t.Helper()
	u := seedSuperAdmin(a.t, false)
	return a.adminLogin(u, strongPW).expect(a.t, 200, "").str("accessToken")
}

// newAdmin creates an Admin via the Super Admin API (the User ID is generated),
// completes the forced password change and returns (adminID, userID, accessToken).
func (a *testApp) newAdmin(saToken string) (id, userID, token string) {
	a.t.Helper()
	r := a.do(http.MethodPost, "/admins", saToken, map[string]string{
		"displayName": "Host " + uniq("adm"), "temporaryPassword": "Temp12"}).
		expect(a.t, 201, "")
	id, userID = r.str("id"), r.str("userId")
	if !adminIDRe.MatchString(userID) {
		a.t.Fatalf("no generated User ID: %s", r.Raw)
	}
	tmp := a.adminLoginID(userID, "Temp12").expect(a.t, 200, "").str("accessToken")
	token = a.do(http.MethodPost, "/auth/admin/change-password", tmp, map[string]string{
		"currentPassword": "Temp12", "newPassword": strongPW}).expect(a.t, 200, "").str("accessToken")
	return id, userID, token
}

type createdUser struct {
	ID, PublicID, LinkCode, Mobile string
}

var linkRe = regexp.MustCompile(`/link/([A-Za-z0-9_-]{22,64})$`)

// newUser creates a User for the Admin and returns its identifiers.
func (a *testApp) newUser(adminToken, mobile string) createdUser {
	a.t.Helper()
	r := a.do(http.MethodPost, "/users", adminToken, map[string]any{
		"mobileNumber": mobile, "displayName": "Test User", "temporaryPassword": "UTmp01"}).
		expect(a.t, 201, "")
	m := linkRe.FindStringSubmatch(r.str("accessLink"))
	if m == nil {
		a.t.Fatalf("no link code in %q", r.str("accessLink"))
	}
	return createdUser{ID: r.str("id"), PublicID: r.str("publicUserId"), LinkCode: m[1], Mobile: r.str("mobileNumber")}
}

func (a *testApp) userLoginByID(publicID, pw string) resp {
	return a.do(http.MethodPost, "/auth/user/login", "", map[string]string{"method": "USER_ID", "userId": publicID, "password": pw})
}

// readyUser creates a User and completes its forced password change.
func (a *testApp) readyUser(adminToken, mobile string) (createdUser, string) {
	a.t.Helper()
	u := a.newUser(adminToken, mobile)
	tmp := a.userLoginByID(u.PublicID, "UTmp01").expect(a.t, 200, "").str("accessToken")
	tok := a.do(http.MethodPost, "/auth/user/change-password", tmp, map[string]string{
		"currentPassword": "UTmp01", "newPassword": strongPW}).expect(a.t, 200, "").str("accessToken")
	return u, tok
}

var tokenInLink = regexp.MustCompile(`#token=([A-Za-z0-9_-]+)`)

func (a *testApp) mailToken(addr string) string {
	a.t.Helper()
	m, ok := a.mail.Last(addr)
	if !ok {
		a.t.Fatalf("no email to %s", addr)
	}
	t := tokenInLink.FindStringSubmatch(m.Body)
	if t == nil {
		a.t.Fatalf("no token in email body")
	}
	return t[1]
}

func auditCount(t *testing.T, action, targetID string) int {
	t.Helper()
	var n int
	requireNoErr(t, testDB.QueryRow(context.Background(),
		`SELECT count(*) FROM audit_logs WHERE action=$1 AND target_id=$2`, action, targetID).Scan(&n))
	return n
}

// Generated sign-in IDs: letters and digits only (no hyphen).
var (
	adminIDRe = regexp.MustCompile(`^ADM[0-9]{6,}$`)
	userIDRe  = regexp.MustCompile(`^USR[0-9]{6,}$`)
)

func e164(local string) string { return "+91" + strings.ReplaceAll(local, " ", "") }

// testStorage returns the recording storage for a test app: local files by
// default, or S3 (an in-process, signature-checking S3 server) when
// VMTEST_STORAGE=s3 — so the recording API runs against both backends.
func testStorage(t *testing.T, localRoot string) storage.RecordingStorage {
	t.Helper()
	if os.Getenv("VMTEST_STORAGE") != "s3" {
		s, err := storage.NewLocal(localRoot)
		requireNoErr(t, err)
		return s
	}
	srv := s3test.New("vmtest-recordings")
	t.Cleanup(srv.Close)
	s, err := storage.NewS3(context.Background(), storage.S3Config{Bucket: srv.Bucket, Region: s3test.Region,
		Prefix: "vmtest/", Endpoint: srv.URL, UsePathStyle: true, Credentials: s3test.Credentials()})
	requireNoErr(t, err)
	return s
}
