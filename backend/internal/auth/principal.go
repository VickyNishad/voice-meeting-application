package auth

import (
	"context"

	"github.com/google/uuid"
)

// Principal is the authenticated caller. It is built only from a verified
// access token — never from request input.
type Principal struct {
	Kind                   Kind
	Role                   Role
	ID                     uuid.UUID // admins.id or users.id
	Tenant                 uuid.UUID // owning Admin ID; self for ADMIN; uuid.Nil for SUPER_ADMIN
	SessionID              uuid.UUID
	PasswordChangeRequired bool
}

func (p Principal) IsSuperAdmin() bool { return p.Role == RoleSuperAdmin }
func (p Principal) IsAdmin() bool      { return p.Role == RoleAdmin }
func (p Principal) IsUser() bool       { return p.Role == RoleUser }

type principalKey struct{}

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the principal stored in ctx.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
