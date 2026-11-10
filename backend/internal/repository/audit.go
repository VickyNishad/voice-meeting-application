package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/authorization"
	"voicemeetingplatform/backend/internal/domain/audit"
)

// AuditRepo appends audit events.
type AuditRepo struct{ db DBTX }

// RequestMeta carries request context recorded with audit events.
type RequestMeta struct {
	RequestID string
	IP        *netip.Addr
	UserAgent string
}

// Insert appends an event.
func (r *AuditRepo) Insert(ctx context.Context, e audit.Event, m RequestMeta) error {
	var actorAdmin, actorUser *uuid.UUID
	switch e.ActorType {
	case audit.ActorSuperAdmin, audit.ActorAdmin:
		actorAdmin = e.ActorID
	case audit.ActorUser:
		actorUser = e.ActorID
	}
	meta := e.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("marshal audit metadata: %w", err)
	}
	_, err = r.db.Exec(ctx, `
		INSERT INTO audit_logs (actor_type, actor_admin_id, actor_user_id, tenant_admin_id, action, target_type,
		                        target_id, outcome, request_id, ip_address, user_agent, metadata)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), NULLIF($7, ''), $8, NULLIF($9, ''), $10, NULLIF($11, ''), $12)`,
		e.ActorType, actorAdmin, actorUser, e.TenantID, e.Action, e.TargetType, e.TargetID, e.Outcome,
		m.RequestID, m.IP, truncate(m.UserAgent, 512), b)
	return err
}

// AuditRecord is a stored audit event.
type AuditRecord struct {
	ID         int64
	OccurredAt time.Time
	ActorType  string
	ActorID    *uuid.UUID
	TenantID   *uuid.UUID
	Action     string
	TargetType *string
	TargetID   *string
	Outcome    string
	RequestID  *string
	Metadata   map[string]any
}

// AuditFilter narrows audit queries.
type AuditFilter struct {
	Action   string
	From, To *time.Time
}

// List returns audit events within scope, newest first.
func (r *AuditRepo) List(ctx context.Context, s authorization.Scope, f AuditFilter, p Page) ([]AuditRecord, int, error) {
	p = p.Normalize()
	rows, err := r.db.Query(ctx, `
		SELECT id, occurred_at, actor_type, COALESCE(actor_admin_id, actor_user_id), tenant_admin_id, action,
		       target_type, target_id, outcome, request_id, metadata, count(*) OVER ()
		  FROM audit_logs
		 WHERE ($1::uuid IS NULL OR tenant_admin_id = $1)
		   AND ($2 = '' OR action = $2)
		   AND ($3::timestamptz IS NULL OR occurred_at >= $3)
		   AND ($4::timestamptz IS NULL OR occurred_at < $4)
		 ORDER BY occurred_at DESC, id DESC
		 LIMIT $5 OFFSET $6`, s.TenantFilter(), f.Action, f.From, f.To, p.Size, p.offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []AuditRecord
	total := 0
	for rows.Next() {
		var a AuditRecord
		if err := rows.Scan(&a.ID, &a.OccurredAt, &a.ActorType, &a.ActorID, &a.TenantID, &a.Action, &a.TargetType,
			&a.TargetID, &a.Outcome, &a.RequestID, &a.Metadata, &total); err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}
