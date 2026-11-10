package service

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/authorization"
	"voicemeetingplatform/backend/internal/domain/account"
	"voicemeetingplatform/backend/internal/domain/audit"
	"voicemeetingplatform/backend/internal/domain/retention"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/reqctx"
)

// RetentionService manages recording retention policies (ADR-0001 §2/§7,
// ADR-0002 §1/§2).
type RetentionService struct{ d *Deps }

// RetentionState is the policy state for one Admin.
type RetentionState struct {
	AdminID    uuid.UUID
	Configured bool
	Valid      bool   // false when the ACTIVE policy violates current limits
	Violation  string // reason when !Valid
	Policy     *repository.RetentionPolicy
	Limits     retention.Limits
}

// resolveTarget authorizes access to adminID's policy: the owning Admin, or a
// Super Admin for any role=ADMIN account.
func (s *RetentionService) resolveTarget(ctx context.Context, p auth.Principal, adminID uuid.UUID) (account.Admin, error) {
	switch {
	case p.IsAdmin() && p.ID == adminID:
	case p.IsSuperAdmin():
	case p.IsAdmin():
		return account.Admin{}, errNotFound // another tenant: do not disclose existence
	default:
		return account.Admin{}, errForbidden
	}
	a, err := s.d.Store.R().Admins.GetByID(ctx, adminID)
	if err != nil || a.Role != string(auth.RoleAdmin) {
		return account.Admin{}, errNotFound
	}
	return a, nil
}

// State returns the policy state of adminID.
func (s *RetentionService) State(ctx context.Context, p auth.Principal, adminID uuid.UUID) (RetentionState, error) {
	if _, err := s.resolveTarget(ctx, p, adminID); err != nil {
		return RetentionState{}, err
	}
	st := RetentionState{AdminID: adminID, Limits: s.d.Settings.RetentionLimits}
	pol, err := s.d.Store.R().Retention.GetActive(ctx, adminID, false)
	if errors.Is(err, repository.ErrNotFound) {
		return st, nil
	}
	if err != nil {
		return RetentionState{}, err
	}
	st.Configured, st.Policy = true, &pol
	if v := retention.CheckDays(pol.RetentionDays, st.Limits); v != nil {
		st.Violation = v.Reason
	} else {
		st.Valid = true
	}
	return st, nil
}

// Set configures adminID's policy as a new immutable version.
//
//   - The owning Admin may set its own policy (reason optional).
//   - A Super Admin may set any Admin's policy; a reason is mandatory, the
//     change is audited with old/new values and the Admin is notified.
//   - Existing recordings and meetings keep the version they were created
//     under (expiries are never recalculated).
func (s *RetentionService) Set(ctx context.Context, p auth.Principal, adminID uuid.UUID, days int, reason string) (RetentionState, error) {
	if _, err := s.resolveTarget(ctx, p, adminID); err != nil {
		return RetentionState{}, err
	}
	var v validator
	why := v.reason("reason", reason, p.IsSuperAdmin())
	if viol := retention.CheckDays(days, s.d.Settings.RetentionLimits); viol != nil {
		v.add("retentionDays", viol.Reason)
	}
	if err := v.err(); err != nil {
		return RetentionState{}, err
	}

	var oldDays *int
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		// Serialise concurrent changes, including the first-ever configuration
		// (no ACTIVE row exists yet to lock).
		if err := r.Retention.LockAdvisory(ctx, adminID); err != nil {
			return err
		}
		cur, err := r.Retention.GetActive(ctx, adminID, true)
		switch {
		case errors.Is(err, repository.ErrNotFound):
		case err != nil:
			return err
		default:
			if cur.RetentionDays == days {
				return nil // no change; no new version, no audit noise
			}
			oldDays = &cur.RetentionDays
			if err := r.Retention.Supersede(ctx, cur.ID); err != nil {
				return err
			}
		}
		pol, err := r.Retention.Insert(ctx, adminID, days, p.ID, why)
		if err != nil {
			return err
		}
		md := map[string]any{"oldRetentionDays": oldDays, "newRetentionDays": days, "policyId": pol.ID.String()}
		if why != nil {
			md["reason"] = *why
		}
		at, aid := actorOf(p)
		if err := record(ctx, r, audit.Event{ActorType: at, ActorID: aid, TenantID: &adminID,
			Action: audit.RetentionPolicySet, TargetType: "admin", TargetID: adminID.String(),
			Outcome: audit.Success, Metadata: md}); err != nil {
			return err
		}
		if p.IsSuperAdmin() {
			_, err := r.AdminNotifications.Insert(ctx, repository.AdminNotification{
				AdminID: adminID, Type: "RETENTION_POLICY_CHANGED_BY_SUPER_ADMIN",
				Title: "Recording retention policy changed",
				Body:  retentionChangeText(oldDays, days, *why),
				Metadata: map[string]any{"oldRetentionDays": oldDays, "newRetentionDays": days,
					"policyId": pol.ID.String(), "changedBy": p.ID.String()},
			})
			return err
		}
		return nil
	})
	if err != nil {
		return RetentionState{}, err
	}
	// Regular Admins have no email: the in-app notification (committed above) is the
	// only notice.
	return s.State(ctx, p, adminID)
}

func retentionChangeText(oldDays *int, newDays int, reason string) string {
	from := "not configured"
	if oldDays != nil {
		from = strconv.Itoa(*oldDays) + " days"
	}
	return "A Super Admin changed your recording retention from " + from + " to " +
		strconv.Itoa(newDays) + " days. Reason: " + reason
}

// ---- read-only queries -----------------------------------------------------------

// QueryService serves read-only views (profile, link resolution, audit,
// admin notifications).
type QueryService struct{ d *Deps }

// Me returns the caller's own account.
func (q *QueryService) Me(ctx context.Context, p auth.Principal) (*account.Admin, *account.User, error) {
	if p.Kind == auth.KindAdmin {
		a, err := q.d.Store.R().Admins.GetByID(ctx, p.ID)
		if err != nil {
			return nil, nil, mapNotFound(err)
		}
		return &a, nil, nil
	}
	u, err := q.d.Store.R().Users.Get(ctx, authorization.Tenant(p.Tenant), p.ID)
	if err != nil {
		return nil, nil, mapNotFound(err)
	}
	return nil, &u, nil
}

// ResolveLink reports whether an access link exists. It reveals nothing else.
func (q *QueryService) ResolveLink(ctx context.Context, code string) error {
	if err := q.d.rateLimit(ctx, "link:ip:"+metaIP(ctx), q.d.Settings.LoginIPLimit*2); err != nil {
		return err
	}
	if _, err := q.d.Store.R().AccessLinks.GetByCode(ctx, code); err != nil {
		return mapNotFound(err)
	}
	return nil
}

// AuditLog lists audit events within the caller's scope.
func (q *QueryService) AuditLog(ctx context.Context, p auth.Principal, f repository.AuditFilter, pg repository.Page) ([]repository.AuditRecord, int, error) {
	if err := authorization.RequireRole(p, auth.RoleAdmin, auth.RoleSuperAdmin); err != nil {
		return nil, 0, err
	}
	return q.d.Store.R().Audit.List(ctx, authorization.ForPrincipal(p), f, pg)
}

// AdminNotifications lists the calling Admin's notifications.
func (q *QueryService) AdminNotifications(ctx context.Context, p auth.Principal, pg repository.Page) ([]repository.AdminNotification, int, int, error) {
	if err := authorization.RequireRole(p, auth.RoleAdmin); err != nil {
		return nil, 0, 0, err
	}
	return q.d.Store.R().AdminNotifications.List(ctx, p.ID, pg)
}

// SetAdminNotificationRead marks an Admin notification read/unread.
func (q *QueryService) SetAdminNotificationRead(ctx context.Context, p auth.Principal, id uuid.UUID, read bool) error {
	if err := authorization.RequireRole(p, auth.RoleAdmin); err != nil {
		return err
	}
	return mapNotFound(q.d.Store.R().AdminNotifications.SetRead(ctx, p.ID, id, read))
}

func metaIP(ctx context.Context) string { return reqctx.From(ctx).IPString() }

// ErrRetention maps a database retention-gate violation to API errors (used by
// the meeting service in Phase 6).
func ErrRetention(err error) error {
	if repository.ConstraintViolated(err, "meetings_retention_policy_active") {
		return apperror.New(apperror.CodeRetentionPolicyRequired,
			"Configure a recording retention policy before starting a meeting")
	}
	return err
}
