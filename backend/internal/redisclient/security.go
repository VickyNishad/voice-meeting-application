package redisclient

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// SessionDenylist marks revoked sessions so their still-valid access tokens are
// rejected immediately rather than at natural expiry.
type SessionDenylist struct {
	rdb    *redis.Client
	prefix string
	ttl    time.Duration // >= access token TTL
}

// NewSessionDenylist creates a deny-list. ttl must be at least the access-token TTL.
func NewSessionDenylist(rdb *redis.Client, prefix string, ttl time.Duration) *SessionDenylist {
	return &SessionDenylist{rdb: rdb, prefix: prefix + "sess:revoked:", ttl: ttl}
}

// Revoke deny-lists the given sessions.
func (d *SessionDenylist) Revoke(ctx context.Context, ids ...uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	pipe := d.rdb.Pipeline()
	for _, id := range ids {
		pipe.Set(ctx, d.prefix+id.String(), 1, d.ttl)
	}
	_, err := pipe.Exec(ctx)
	return err
}

// IsRevoked reports whether a session is deny-listed. Errors must be treated
// as "cannot verify" (fail closed) by callers.
func (d *SessionDenylist) IsRevoked(ctx context.Context, id uuid.UUID) (bool, error) {
	n, err := d.rdb.Exists(ctx, d.prefix+id.String()).Result()
	return n > 0, err
}

// RateLimiter is a fixed-window counter limiter implemented atomically in Lua.
type RateLimiter struct {
	rdb    *redis.Client
	prefix string
}

// NewRateLimiter creates a limiter.
func NewRateLimiter(rdb *redis.Client, prefix string) *RateLimiter {
	return &RateLimiter{rdb: rdb, prefix: prefix + "rl:"}
}

// INCR and set expiry on first hit in one atomic step, so a crash cannot leave
// a counter without a TTL.
var hitScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
local ttl = redis.call('PTTL', KEYS[1])
return {n, ttl}
`)

// Allow records a hit for key and reports whether it is within limit per
// window, plus the time until the window resets.
func (l *RateLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	res, err := hitScript.Run(ctx, l.rdb, []string{l.prefix + key}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return false, 0, fmt.Errorf("rate limiter: %w", err)
	}
	return res[0] <= int64(limit), time.Duration(res[1]) * time.Millisecond, nil
}
