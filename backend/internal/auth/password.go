// Package auth contains credential primitives: password hashing, token
// issuing/parsing and the authenticated Principal.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2Params configures argon2id. Defaults follow OWASP guidance
// (m=64 MiB, t=3, p=2 is above the OWASP minimum of m=19 MiB, t=2, p=1).
type Argon2Params struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
	SaltLen     uint32
	KeyLen      uint32
}

// DefaultArgon2Params are used in all non-test environments.
var DefaultArgon2Params = Argon2Params{MemoryKiB: 64 * 1024, Iterations: 3, Parallelism: 2, SaltLen: 16, KeyLen: 32}

// PasswordHasher hashes and verifies passwords with argon2id (PHC string format).
type PasswordHasher struct {
	p     Argon2Params
	dummy string // used to equalise timing when an account does not exist
}

// NewPasswordHasher creates a hasher with the given parameters.
func NewPasswordHasher(p Argon2Params) *PasswordHasher {
	h := &PasswordHasher{p: p}
	h.dummy, _ = h.Hash("dummy-password-for-timing-equalisation")
	return h
}

// Password policy (product decision 2026-11-10, all roles): exactly
// PasswordLen ASCII letters or digits, e.g. "Ab12cd". Login does not apply the
// policy, so a password set under an earlier policy keeps working until it is
// changed. Online guessing is limited by the login rate limits.
const PasswordLen = 6

// ValidatePasswordPolicy returns a user-facing problem description, or "".
func ValidatePasswordPolicy(pw string) string {
	if utf8.RuneCountInString(pw) != PasswordLen {
		return fmt.Sprintf("must be exactly %d letters or digits", PasswordLen)
	}
	for _, r := range pw {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return fmt.Sprintf("must be exactly %d letters or digits (no spaces or symbols)", PasswordLen)
		}
	}
	return ""
}

// Hash returns an encoded argon2id hash.
func (h *PasswordHasher) Hash(password string) (string, error) {
	salt := make([]byte, h.p.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, h.p.Iterations, h.p.MemoryKiB, h.p.Parallelism, h.p.KeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, h.p.MemoryKiB, h.p.Iterations, h.p.Parallelism,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// Verify reports whether password matches encoded, in constant time.
func (h *PasswordHasher) Verify(password, encoded string) bool {
	p, salt, key, err := decodeHash(encoded)
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, p.Iterations, p.MemoryKiB, p.Parallelism, uint32(len(key)))
	return subtle.ConstantTimeCompare(got, key) == 1
}

// VerifyDummy performs a full verification against a dummy hash. Call it when
// the account does not exist so response timing does not reveal existence.
func (h *PasswordHasher) VerifyDummy(password string) { _ = h.Verify(password, h.dummy) }

var b64 = base64.RawStdEncoding

func decodeHash(encoded string) (Argon2Params, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return Argon2Params{}, nil, nil, errors.New("unsupported hash format")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return Argon2Params{}, nil, nil, errors.New("unsupported argon2 version")
	}
	var p Argon2Params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.MemoryKiB, &p.Iterations, &p.Parallelism); err != nil {
		return Argon2Params{}, nil, nil, errors.New("invalid argon2 parameters")
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return Argon2Params{}, nil, nil, errors.New("invalid salt")
	}
	key, err := b64.DecodeString(parts[5])
	if err != nil || len(key) == 0 {
		return Argon2Params{}, nil, nil, errors.New("invalid key")
	}
	return p, salt, key, nil
}

// Unambiguous alphabet for temporary passwords (no 0/O, 1/l/I).
const tempAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// GenerateTemporaryPassword returns a random password satisfying the policy.
func GenerateTemporaryPassword() (string, error) {
	const n = PasswordLen
	var b strings.Builder
	max := big.NewInt(int64(len(tempAlphabet)))
	for i := 0; i < n; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(tempAlphabet[idx.Int64()])
	}
	return b.String(), nil
}
