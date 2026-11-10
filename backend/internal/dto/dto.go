// Package dto defines API request/response shapes and maps domain models to
// them. Response DTOs never include password hashes, token hashes, storage
// keys or other internal fields.
package dto

import (
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/domain/account"
	"voicemeetingplatform/backend/internal/domain/retention"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/service"
)

// Admin is the public view of an Admin account.
type Admin struct {
	ID                 uuid.UUID  `json:"id"`
	Role               string     `json:"role"`
	UserID             *string    `json:"userId"` // regular Admins: sign-in User ID (ADM…); null for the Super Admin
	Username           string     `json:"username"`
	DisplayName        string     `json:"displayName"`
	Email              *string    `json:"email"` // Super Admin only; regular Admins have no email
	MobileNumber       *string    `json:"mobileNumber"`
	OrganizationName   *string    `json:"organizationName"`
	Status             string     `json:"status"`
	MustChangePassword bool       `json:"mustChangePassword"`
	LastLoginAt        *time.Time `json:"lastLoginAt"`
	CreatedAt          time.Time  `json:"createdAt"`
}

// FromAdmin maps an Admin.
func FromAdmin(a account.Admin) Admin {
	var email *string
	if a.Role == "SUPER_ADMIN" && a.Email != "" {
		email = &a.Email
	}
	return Admin{ID: a.ID, Role: a.Role, UserID: a.PublicAdminID, Username: a.Username, DisplayName: a.DisplayName, Email: email,
		MobileNumber: a.MobileNumber, OrganizationName: a.OrganizationName, Status: string(a.Status),
		MustChangePassword: a.MustChangePassword, LastLoginAt: a.LastLoginAt, CreatedAt: a.CreatedAt}
}

// User is the public view of a User account.
type User struct {
	ID           uuid.UUID  `json:"id"`
	PublicUserID string     `json:"publicUserId"`
	AdminID      uuid.UUID  `json:"adminId"`
	DisplayName  string     `json:"displayName"`
	MobileNumber *string    `json:"mobileNumber"`
	Email        *string    `json:"email"`
	Status       string     `json:"status"`
	LastLoginAt  *time.Time `json:"lastLoginAt"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// FromUser maps a User.
func FromUser(u account.User) User {
	return User{ID: u.ID, PublicUserID: u.PublicUserID, AdminID: u.AdminID, DisplayName: u.DisplayName,
		MobileNumber: u.MobileNumber, Email: u.Email, Status: string(u.Status), LastLoginAt: u.LastLoginAt,
		CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt}
}

// Users maps a slice.
func Users(in []account.User) []User {
	out := make([]User, 0, len(in))
	for _, u := range in {
		out = append(out, FromUser(u))
	}
	return out
}

// Admins maps a slice.
func Admins(in []account.Admin) []Admin {
	out := make([]Admin, 0, len(in))
	for _, a := range in {
		out = append(out, FromAdmin(a))
	}
	return out
}

// TokenPair is returned by login/refresh.
type TokenPair struct {
	AccessToken           string    `json:"accessToken"`
	AccessTokenExpiresAt  time.Time `json:"accessTokenExpiresAt"`
	RefreshToken          string    `json:"refreshToken,omitempty"` // omitted for Admins (HttpOnly cookie)
	RefreshTokenExpiresAt time.Time `json:"refreshTokenExpiresAt"`
	MustChangePassword    bool      `json:"mustChangePassword"`
}

// FromTokens maps a TokenPair.
func FromTokens(t service.TokenPair) TokenPair {
	return TokenPair{AccessToken: t.AccessToken, AccessTokenExpiresAt: t.AccessTokenExpiresAt,
		RefreshToken: t.RefreshToken, RefreshTokenExpiresAt: t.RefreshTokenExpiresAt, MustChangePassword: t.MustChangePassword}
}

// AdminSession is a TokenPair plus the Admin.
type AdminSession struct {
	TokenPair
	Admin Admin `json:"admin"`
}

// UserSession is a TokenPair plus the User.
type UserSession struct {
	TokenPair
	User User `json:"user"`
}

// Page wraps a list response.
type Page[T any] struct {
	Items    []T `json:"items"`
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
	Total    int `json:"total"`
}

// NewPage builds a page response.
func NewPage[T any](items []T, p repository.Page, total int) Page[T] {
	p = p.Normalize()
	if items == nil {
		items = []T{}
	}
	return Page[T]{Items: items, Page: p.Number, PageSize: p.Size, Total: total}
}

// AccessLink is a permanent access link.
type AccessLink struct {
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"createdAt"`
}

// RetentionPolicy is one policy version.
type RetentionPolicy struct {
	ID               uuid.UUID `json:"id"`
	RetentionDays    int       `json:"retentionDays"`
	CreatedByAdminID uuid.UUID `json:"createdByAdminId"`
	ChangeReason     *string   `json:"changeReason"`
	CreatedAt        time.Time `json:"createdAt"`
}

// RetentionLimits are the currently enforced bounds (null = no limit).
type RetentionLimits struct {
	MinDays *int `json:"minDays"`
	MaxDays *int `json:"maxDays"`
}

// RetentionState is the policy state for one Admin.
type RetentionState struct {
	AdminID    uuid.UUID        `json:"adminId"`
	Configured bool             `json:"configured"`
	Valid      bool             `json:"valid"`
	Violation  *string          `json:"violation"`
	Policy     *RetentionPolicy `json:"policy"`
	Limits     RetentionLimits  `json:"limits"`
}

// FromRetention maps a RetentionState.
func FromRetention(s service.RetentionState) RetentionState {
	out := RetentionState{AdminID: s.AdminID, Configured: s.Configured, Valid: s.Valid,
		Limits: limits(s.Limits)}
	if s.Violation != "" {
		v := s.Violation
		out.Violation = &v
	}
	if s.Policy != nil {
		out.Policy = &RetentionPolicy{ID: s.Policy.ID, RetentionDays: s.Policy.RetentionDays,
			CreatedByAdminID: s.Policy.CreatedByAdminID, ChangeReason: s.Policy.ChangeReason, CreatedAt: s.Policy.CreatedAt}
	}
	return out
}

func limits(l retention.Limits) RetentionLimits {
	return RetentionLimits{MinDays: l.MinDays, MaxDays: l.MaxDays}
}

// AuditEvent is a stored audit record.
type AuditEvent struct {
	ID            int64          `json:"id"`
	OccurredAt    time.Time      `json:"occurredAt"`
	ActorType     string         `json:"actorType"`
	ActorID       *uuid.UUID     `json:"actorId"`
	TenantAdminID *uuid.UUID     `json:"tenantAdminId"`
	Action        string         `json:"action"`
	TargetType    *string        `json:"targetType"`
	TargetID      *string        `json:"targetId"`
	Outcome       string         `json:"outcome"`
	RequestID     *string        `json:"requestId"`
	Metadata      map[string]any `json:"metadata"`
}

// AuditEvents maps audit records.
func AuditEvents(in []repository.AuditRecord) []AuditEvent {
	out := make([]AuditEvent, 0, len(in))
	for _, a := range in {
		out = append(out, AuditEvent{ID: a.ID, OccurredAt: a.OccurredAt, ActorType: a.ActorType, ActorID: a.ActorID,
			TenantAdminID: a.TenantID, Action: a.Action, TargetType: a.TargetType, TargetID: a.TargetID,
			Outcome: a.Outcome, RequestID: a.RequestID, Metadata: a.Metadata})
	}
	return out
}

// AdminNotification is an in-app Admin notification.
type AdminNotification struct {
	ID        uuid.UUID      `json:"id"`
	Type      string         `json:"type"`
	Title     string         `json:"title"`
	Body      string         `json:"body"`
	Metadata  map[string]any `json:"metadata"`
	Read      bool           `json:"read"`
	CreatedAt time.Time      `json:"createdAt"`
}

// AdminNotifications maps notifications.
func AdminNotifications(in []repository.AdminNotification) []AdminNotification {
	out := make([]AdminNotification, 0, len(in))
	for _, n := range in {
		out = append(out, AdminNotification{ID: n.ID, Type: n.Type, Title: n.Title, Body: n.Body,
			Metadata: n.Metadata, Read: n.ReadAt != nil, CreatedAt: n.CreatedAt})
	}
	return out
}
