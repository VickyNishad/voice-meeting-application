package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Kind distinguishes Admin-table principals from User-table principals.
type Kind string

const (
	KindAdmin Kind = "ADMIN"
	KindUser  Kind = "USER"
)

// Role is the authorization role.
type Role string

const (
	RoleSuperAdmin Role = "SUPER_ADMIN"
	RoleAdmin      Role = "ADMIN"
	RoleUser       Role = "USER"
)

// AccessClaims are the claims carried by an access token.
type AccessClaims struct {
	Kind                   Kind      `json:"typ"`
	Role                   Role      `json:"role"`
	Tenant                 uuid.UUID `json:"tid"` // owning Admin; uuid.Nil for Super Admin
	SessionID              uuid.UUID `json:"sid"`
	PasswordChangeRequired bool      `json:"pwc"`
	jwt.RegisteredClaims
}

// TokenIssuer issues and verifies access tokens (HS256).
type TokenIssuer struct {
	key       []byte
	issuer    string
	accessTTL time.Duration
	now       func() time.Time
}

const tokenAudience = "voicemeeting-api"

// NewTokenIssuer creates an issuer. key must be at least 32 bytes.
func NewTokenIssuer(key []byte, issuer string, accessTTL time.Duration) (*TokenIssuer, error) {
	if len(key) < 32 {
		return nil, errors.New("JWT signing key must be at least 32 bytes")
	}
	return &TokenIssuer{key: key, issuer: issuer, accessTTL: accessTTL, now: time.Now}, nil
}

// AccessTTL returns the access-token lifetime.
func (t *TokenIssuer) AccessTTL() time.Duration { return t.accessTTL }

// IssueAccess signs an access token for subject.
func (t *TokenIssuer) IssueAccess(subject uuid.UUID, c AccessClaims) (string, time.Time, error) {
	now := t.now()
	exp := now.Add(t.accessTTL)
	c.RegisteredClaims = jwt.RegisteredClaims{
		Subject:   subject.String(),
		Issuer:    t.issuer,
		Audience:  jwt.ClaimStrings{tokenAudience},
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(exp),
		ID:        uuid.NewString(),
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(t.key)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign access token: %w", err)
	}
	return s, exp, nil
}

// ParseAccess verifies signature, algorithm, issuer, audience and expiry.
func (t *TokenIssuer) ParseAccess(token string) (*AccessClaims, uuid.UUID, error) {
	c := &AccessClaims{}
	_, err := jwt.ParseWithClaims(token, c, func(*jwt.Token) (any, error) { return t.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(t.issuer),
		jwt.WithAudience(tokenAudience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(t.now),
	)
	if err != nil {
		return nil, uuid.Nil, err
	}
	sub, err := uuid.Parse(c.Subject)
	if err != nil {
		return nil, uuid.Nil, errors.New("invalid subject")
	}
	switch {
	case c.Kind == KindAdmin && (c.Role == RoleAdmin || c.Role == RoleSuperAdmin):
	case c.Kind == KindUser && c.Role == RoleUser:
	default:
		return nil, uuid.Nil, errors.New("inconsistent kind/role claims")
	}
	if c.SessionID == uuid.Nil {
		return nil, uuid.Nil, errors.New("missing session id")
	}
	return c, sub, nil
}

// NewOpaqueToken returns a URL-safe random token (256 bits) and its SHA-256 hash.
// Only the hash is ever stored.
func NewOpaqueToken() (raw string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, HashOpaqueToken(raw), nil
}

// HashOpaqueToken hashes a presented opaque token for lookup.
func HashOpaqueToken(raw string) []byte {
	h := sha256.Sum256([]byte(raw))
	return h[:]
}

// NewLinkCode returns a 128-bit URL-safe random code for permanent access links.
func NewLinkCode() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil // 22 chars
}
