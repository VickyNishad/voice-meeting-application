// Package account holds Admin and User domain models and lifecycle rules.
package account

import (
	"time"

	"github.com/google/uuid"
)

// AdminStatus is an Admin account's lifecycle state.
type AdminStatus string

const (
	AdminPendingInvitation AdminStatus = "PENDING_INVITATION"
	AdminActive            AdminStatus = "ACTIVE"
	AdminDeactivated       AdminStatus = "DEACTIVATED"
)

// UserStatus is a User account's lifecycle state.
type UserStatus string

const (
	UserActive      UserStatus = "ACTIVE"
	UserDeactivated UserStatus = "DEACTIVATED"
	UserDeleted     UserStatus = "DELETED"
)

// DeletedUserDisplayName replaces the display name of permanently deleted
// (anonymised) Users (ADR-0002 §4).
const DeletedUserDisplayName = "Deleted User"

// Admin is a Super Admin or Admin/Host account.
type Admin struct {
	ID                 uuid.UUID
	Role               string  // SUPER_ADMIN | ADMIN
	PublicAdminID      *string // ADMIN only: sign-in User ID (ADM100001); nil for the Super Admin
	Username           string
	DisplayName        string
	Email              string
	MobileNumber       *string // optional, E.164
	OrganizationName   *string // optional
	PasswordHash       *string
	Status             AdminStatus
	MustChangePassword bool
	LastLoginAt        *time.Time
	CreatedByAdminID   *uuid.UUID
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// User is an end user owned by exactly one Admin.
type User struct {
	ID                 uuid.UUID
	AdminID            uuid.UUID
	PublicUserID       string
	MobileNumber       *string // nil only when DELETED
	DisplayName        string
	Email              *string
	PasswordHash       *string // nil only when DELETED
	Status             UserStatus
	MustChangePassword bool
	LastLoginAt        *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}
