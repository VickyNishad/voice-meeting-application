// Package authorization implements tenant scoping and role checks.
//
// Every tenant-scoped repository method takes a Scope. A platform-wide Scope
// can only be obtained from a verified SUPER_ADMIN principal, so no code path
// can query across tenants by accident.
package authorization

import (
	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
)

// Scope restricts queries to one tenant (owning Admin) or, for Super Admin,
// the whole platform.
type Scope struct {
	tenant   uuid.UUID
	platform bool
}

// TenantFilter returns the tenant to filter by, or nil for platform scope.
func (s Scope) TenantFilter() *uuid.UUID {
	if s.platform {
		return nil
	}
	t := s.tenant
	return &t
}

// IsPlatform reports whether the scope is platform-wide.
func (s Scope) IsPlatform() bool { return s.platform }

// Tenant returns the scoped tenant (uuid.Nil for platform scope).
func (s Scope) Tenant() uuid.UUID { return s.tenant }

// Tenant creates a single-tenant scope (used by Admins, Users and system jobs).
func Tenant(adminID uuid.UUID) Scope { return Scope{tenant: adminID} }

// ForPrincipal returns the widest scope p is entitled to.
func ForPrincipal(p auth.Principal) Scope {
	if p.IsSuperAdmin() {
		return Scope{platform: true}
	}
	return Scope{tenant: p.Tenant}
}

// Narrow applies an optional tenant filter requested by the caller. Only a
// platform scope may narrow to an arbitrary tenant; a tenant scope may only
// "narrow" to itself — any other value is rejected.
func (s Scope) Narrow(requested *uuid.UUID) (Scope, error) {
	if requested == nil {
		return s, nil
	}
	if s.platform {
		return Tenant(*requested), nil
	}
	if *requested != s.tenant {
		return Scope{}, apperror.New(apperror.CodeForbidden, "You can only access your own resources")
	}
	return s, nil
}

// RequireRole returns a FORBIDDEN error unless p has one of roles.
func RequireRole(p auth.Principal, roles ...auth.Role) error {
	for _, r := range roles {
		if p.Role == r {
			return nil
		}
	}
	return apperror.New(apperror.CodeForbidden, "You do not have permission to perform this action")
}
