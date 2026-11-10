package realtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// ErrTicketInvalid covers missing, malformed, expired and already used tickets.
var ErrTicketInvalid = errors.New("invalid event stream ticket")

// DefaultTicketTTL is how long an unused ticket stays redeemable.
const DefaultTicketTTL = 60 * time.Second

const ticketBytes = 32 // 256 bits

// Ticket is what a redeemed ticket proves: which User session asked for it.
type Ticket struct {
	SessionID uuid.UUID `json:"s"`
	UserID    uuid.UUID `json:"u"`
	TenantID  uuid.UUID `json:"t"` // owning Admin
	ExpiresAt time.Time `json:"e"`
}

// KV is the storage the ticket store needs (Redis in production).
type KV interface {
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	// GetDel atomically reads and deletes key; ok is false when it is absent.
	GetDel(ctx context.Context, key string) (value string, ok bool, err error)
}

// RedisKV adapts a Redis client to KV.
type RedisKV struct{ RDB *redis.Client }

func (k RedisKV) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	return k.RDB.Set(ctx, key, value, ttl).Err()
}

func (k RedisKV) GetDel(ctx context.Context, key string) (string, bool, error) {
	v, err := k.RDB.GetDel(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// TicketStore issues single-use stream tickets. Only a SHA-256 of the ticket is
// used as the key, so the stored data cannot be turned back into a ticket.
type TicketStore struct {
	kv     KV
	prefix string
	ttl    time.Duration
	now    func() time.Time
}

// NewTicketStore creates a store. keyPrefix is REDIS_KEY_PREFIX.
func NewTicketStore(kv KV, keyPrefix string, ttl time.Duration) *TicketStore {
	if ttl <= 0 {
		ttl = DefaultTicketTTL
	}
	return &TicketStore{kv: kv, prefix: keyPrefix + "evt-ticket:", ttl: ttl, now: time.Now}
}

func (s *TicketStore) key(ticket string) string {
	sum := sha256.Sum256([]byte(ticket))
	return s.prefix + hex.EncodeToString(sum[:])
}

// Issue creates a ticket bound to the given session. The ticket value is a
// credential: never log it.
func (s *TicketStore) Issue(ctx context.Context, sessionID, userID, tenantID uuid.UUID) (string, time.Time, error) {
	if sessionID == uuid.Nil || userID == uuid.Nil || tenantID == uuid.Nil {
		return "", time.Time{}, errors.New("realtime: ticket requires session, user and tenant")
	}
	raw := make([]byte, ticketBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	ticket := base64.RawURLEncoding.EncodeToString(raw)
	exp := s.now().Add(s.ttl).UTC().Truncate(time.Millisecond)
	val, err := json.Marshal(Ticket{SessionID: sessionID, UserID: userID, TenantID: tenantID, ExpiresAt: exp})
	if err != nil {
		return "", time.Time{}, err
	}
	if err := s.kv.Set(ctx, s.key(ticket), string(val), s.ttl); err != nil {
		return "", time.Time{}, err
	}
	return ticket, exp, nil
}

// Redeem consumes a ticket atomically: a ticket can be redeemed once, before it
// expires. Storage failures are returned as-is (not ErrTicketInvalid).
func (s *TicketStore) Redeem(ctx context.Context, ticket string) (Ticket, error) {
	if !wellFormed(ticket) {
		return Ticket{}, ErrTicketInvalid
	}
	val, ok, err := s.kv.GetDel(ctx, s.key(ticket))
	if err != nil {
		return Ticket{}, err
	}
	if !ok {
		return Ticket{}, ErrTicketInvalid
	}
	var t Ticket
	if err := json.Unmarshal([]byte(val), &t); err != nil || t.SessionID == uuid.Nil || t.TenantID == uuid.Nil {
		return Ticket{}, ErrTicketInvalid
	}
	// Redis expires the key too; this also bounds clock skew between instances.
	if !s.now().Before(t.ExpiresAt) {
		return Ticket{}, ErrTicketInvalid
	}
	return t, nil
}

func wellFormed(ticket string) bool {
	if len(ticket) != base64.RawURLEncoding.EncodedLen(ticketBytes) {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(ticket)
	return err == nil
}
