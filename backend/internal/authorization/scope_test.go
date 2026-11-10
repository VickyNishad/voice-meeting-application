package authorization

import (
	"testing"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/auth"
)

func TestForPrincipal(t *testing.T) {
	tenant := uuid.New()
	admin := ForPrincipal(auth.Principal{Role: auth.RoleAdmin, Tenant: tenant})
	if admin.IsPlatform() || *admin.TenantFilter() != tenant {
		t.Fatal("admin must be tenant-scoped to itself")
	}
	user := ForPrincipal(auth.Principal{Role: auth.RoleUser, Tenant: tenant})
	if user.IsPlatform() || *user.TenantFilter() != tenant {
		t.Fatal("user must be scoped to owning admin")
	}
	sa := ForPrincipal(auth.Principal{Role: auth.RoleSuperAdmin})
	if !sa.IsPlatform() || sa.TenantFilter() != nil {
		t.Fatal("super admin must be platform-scoped")
	}
	// A zero Scope is a tenant scope for uuid.Nil: it matches nothing, never everything.
	var zero Scope
	if zero.IsPlatform() || *zero.TenantFilter() != uuid.Nil {
		t.Fatal("zero scope must not be platform-wide")
	}
}

func TestNarrow(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	sa := ForPrincipal(auth.Principal{Role: auth.RoleSuperAdmin})
	n, err := sa.Narrow(&b)
	if err != nil || *n.TenantFilter() != b {
		t.Fatal("super admin may narrow to any tenant")
	}
	admin := ForPrincipal(auth.Principal{Role: auth.RoleAdmin, Tenant: a})
	if _, err := admin.Narrow(&b); err == nil {
		t.Fatal("admin must not narrow to another tenant")
	}
	if n, err := admin.Narrow(&a); err != nil || *n.TenantFilter() != a {
		t.Fatal("admin may narrow to itself")
	}
}

func TestRequireRole(t *testing.T) {
	p := auth.Principal{Role: auth.RoleAdmin}
	if RequireRole(p, auth.RoleSuperAdmin) == nil || RequireRole(p, auth.RoleUser, auth.RoleAdmin) != nil {
		t.Fatal("role check mismatch")
	}
}
