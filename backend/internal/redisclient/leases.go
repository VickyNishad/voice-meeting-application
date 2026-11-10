package redisclient

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// LeaseCache is a fast, fail-closed index of identities that currently hold a
// granted PTT lease (ADR-0005 §4). It lets the in-room guard revoke an
// unauthorised publisher with a local Redis lookup instead of several database
// round trips. The database stays authoritative: an entry only ever delays a
// revoke until the database check; a missing entry causes an immediate revoke.
type LeaseCache struct {
	rdb    *redis.Client
	prefix string
}

// NewLeaseCache creates the cache.
func NewLeaseCache(rdb *redis.Client, prefix string) *LeaseCache {
	return &LeaseCache{rdb: rdb, prefix: prefix + "ptt:lease:"}
}

// Set marks identity as holding a lease until ttl (set BEFORE the grant).
func (c *LeaseCache) Set(ctx context.Context, identity string, ttl time.Duration) error {
	return c.rdb.Set(ctx, c.prefix+identity, "1", ttl).Err()
}

// Delete removes the mark (lease ended or revoked).
func (c *LeaseCache) Delete(ctx context.Context, identity string) error {
	return c.rdb.Del(ctx, c.prefix+identity).Err()
}

// Has reports whether identity is marked.
func (c *LeaseCache) Has(ctx context.Context, identity string) (bool, error) {
	n, err := c.rdb.Exists(ctx, c.prefix+identity).Result()
	return n == 1, err
}

// RegisterRoom marks a TALK room as owned by this deployment (set at meeting
// start). The guard fast path only acts on registered rooms, so a deployment
// never revokes participants of another deployment sharing the same SFU.
func (c *LeaseCache) RegisterRoom(ctx context.Context, room string) error {
	return c.rdb.Set(ctx, c.prefix+"room:"+room, "1", 0).Err()
}

// UnregisterRoom removes the mark (meeting ended).
func (c *LeaseCache) UnregisterRoom(ctx context.Context, room string) error {
	return c.rdb.Del(ctx, c.prefix+"room:"+room).Err()
}

// RoomRegistered reports whether this deployment owns the room.
func (c *LeaseCache) RoomRegistered(ctx context.Context, room string) (bool, error) {
	n, err := c.rdb.Exists(ctx, c.prefix+"room:"+room).Result()
	return n == 1, err
}
