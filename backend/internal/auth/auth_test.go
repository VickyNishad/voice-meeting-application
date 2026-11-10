package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

var fastParams = Argon2Params{MemoryKiB: 1024, Iterations: 1, Parallelism: 1, SaltLen: 16, KeyLen: 32}

func TestPasswordHasher_RoundTripAndUniqueSalts(t *testing.T) {
	h := NewPasswordHasher(fastParams)
	a, err := h.Hash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := h.Hash("correct horse battery staple")
	if a == b {
		t.Fatal("hashes must use unique salts")
	}
	if !strings.HasPrefix(a, "$argon2id$v=19$m=1024,t=1,p=1$") {
		t.Fatalf("unexpected encoding %q", a)
	}
	if !h.Verify("correct horse battery staple", a) || h.Verify("wrong password!!", a) {
		t.Fatal("verify mismatch")
	}
	for _, bad := range []string{"", "$2a$10$bcrypt", "$argon2id$v=19$m=x$salt$key", a[:len(a)-5] + "!!!!!"} {
		if h.Verify("correct horse battery staple", bad) {
			t.Errorf("malformed hash %q verified", bad)
		}
	}
}

func TestPasswordHasher_VerifiesHashesMadeWithOtherParams(t *testing.T) {
	// Parameters are encoded in the hash, so changing defaults keeps old hashes valid.
	old := NewPasswordHasher(fastParams)
	enc, _ := old.Hash("a very long password")
	newer := NewPasswordHasher(Argon2Params{MemoryKiB: 2048, Iterations: 2, Parallelism: 1, SaltLen: 16, KeyLen: 32})
	if !newer.Verify("a very long password", enc) {
		t.Fatal("hash with older parameters must still verify")
	}
}

func TestPasswordPolicy(t *testing.T) {
	for _, bad := range []string{"", "Ab12c", "Ab12cd7", "twelve chars", "Ab 12c", "Ab12c!", "Ab12cé", "      "} {
		if ValidatePasswordPolicy(bad) == "" {
			t.Errorf("%q: expected a policy violation", bad)
		}
	}
	for _, ok := range []string{"Ab12cd", "abcdef", "123456", "ZZ99zz"} {
		if p := ValidatePasswordPolicy(ok); p != "" {
			t.Errorf("%q: unexpected violation: %s", ok, p)
		}
	}
	tmp, err := GenerateTemporaryPassword()
	if err != nil || ValidatePasswordPolicy(tmp) != "" || strings.ContainsAny(tmp, "0O1lI") {
		t.Fatalf("bad temporary password %q: %v", tmp, err)
	}
}

func newIssuer(t *testing.T) *TokenIssuer {
	t.Helper()
	ti, err := NewTokenIssuer([]byte(strings.Repeat("k", 32)), "test", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return ti
}

func TestTokens_RoundTrip(t *testing.T) {
	ti := newIssuer(t)
	sub, tenant, sid := uuid.New(), uuid.New(), uuid.New()
	tok, exp, err := ti.IssueAccess(sub, AccessClaims{Kind: KindUser, Role: RoleUser, Tenant: tenant, SessionID: sid})
	if err != nil || time.Until(exp) > 15*time.Minute {
		t.Fatalf("issue: %v %v", err, exp)
	}
	c, gotSub, err := ti.ParseAccess(tok)
	if err != nil || gotSub != sub || c.Tenant != tenant || c.SessionID != sid || c.Role != RoleUser {
		t.Fatalf("parse: %v %+v", err, c)
	}
}

func TestTokens_Rejections(t *testing.T) {
	ti := newIssuer(t)
	sub, sid := uuid.New(), uuid.New()
	good := AccessClaims{Kind: KindAdmin, Role: RoleAdmin, Tenant: sub, SessionID: sid}

	// Expired.
	ti.now = func() time.Time { return time.Now().Add(-time.Hour) }
	expired, _, _ := ti.IssueAccess(sub, good)
	ti.now = time.Now
	if _, _, err := ti.ParseAccess(expired); err == nil {
		t.Error("expired token accepted")
	}

	// Wrong key.
	other, _ := NewTokenIssuer([]byte(strings.Repeat("x", 32)), "test", time.Minute)
	forged, _, _ := other.IssueAccess(sub, good)
	if _, _, err := ti.ParseAccess(forged); err == nil {
		t.Error("token signed with another key accepted")
	}

	// alg=none.
	none := jwt.NewWithClaims(jwt.SigningMethodNone, good)
	noneTok, _ := none.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, _, err := ti.ParseAccess(noneTok); err == nil {
		t.Error("alg=none accepted")
	}

	// Inconsistent role/kind (a USER token claiming ADMIN role).
	bad, _, _ := ti.IssueAccess(sub, AccessClaims{Kind: KindUser, Role: RoleAdmin, SessionID: sid})
	if _, _, err := ti.ParseAccess(bad); err == nil {
		t.Error("inconsistent claims accepted")
	}

	// Missing session.
	nosid, _, _ := ti.IssueAccess(sub, AccessClaims{Kind: KindAdmin, Role: RoleAdmin})
	if _, _, err := ti.ParseAccess(nosid); err == nil {
		t.Error("token without session accepted")
	}

	if _, err := NewTokenIssuer([]byte("short"), "x", time.Minute); err == nil {
		t.Error("short key accepted")
	}
}

func TestOpaqueTokensAndLinkCodes(t *testing.T) {
	raw, hash, err := NewOpaqueToken()
	if err != nil || len(raw) != 43 || len(hash) != 32 || string(HashOpaqueToken(raw)) != string(hash) {
		t.Fatalf("opaque token: %q %v", raw, err)
	}
	code, err := NewLinkCode()
	if err != nil || len(code) != 22 || strings.ContainsAny(code, "+/=") {
		t.Fatalf("link code %q: %v", code, err)
	}
}
