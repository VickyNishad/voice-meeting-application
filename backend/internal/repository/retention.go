package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// RetentionPolicy is one immutable policy version.
type RetentionPolicy struct {
	ID               uuid.UUID
	AdminID          uuid.UUID
	RetentionDays    int
	CreatedByAdminID uuid.UUID
	ChangeReason     *string
	CreatedAt        time.Time
}

// RetentionRepo persists retention policy versions.
type RetentionRepo struct{ db DBTX }

const retentionColumns = `id, admin_id, retention_days, created_by_admin_id, change_reason, created_at`

// GetActive returns the ACTIVE version for an admin. With lock=true the row is
// locked FOR UPDATE so concurrent changes serialise.
func (r *RetentionRepo) GetActive(ctx context.Context, adminID uuid.UUID, lock bool) (RetentionPolicy, error) {
	q := `SELECT ` + retentionColumns + ` FROM recording_retention_policies WHERE admin_id = $1 AND status = 'ACTIVE'`
	if lock {
		q += ` FOR UPDATE`
	}
	var p RetentionPolicy
	err := r.db.QueryRow(ctx, q, adminID).
		Scan(&p.ID, &p.AdminID, &p.RetentionDays, &p.CreatedByAdminID, &p.ChangeReason, &p.CreatedAt)
	return p, notFound(err)
}

// Supersede marks the given ACTIVE version SUPERSEDED.
func (r *RetentionRepo) Supersede(ctx context.Context, id uuid.UUID) error {
	return execOne(ctx, r.db, `
		UPDATE recording_retention_policies SET status = 'SUPERSEDED', superseded_at = now()
		 WHERE id = $1 AND status = 'ACTIVE'`, id)
}

// Insert creates a new ACTIVE version.
func (r *RetentionRepo) Insert(ctx context.Context, adminID uuid.UUID, days int, createdBy uuid.UUID, reason *string) (RetentionPolicy, error) {
	var p RetentionPolicy
	err := r.db.QueryRow(ctx, `
		INSERT INTO recording_retention_policies (admin_id, retention_days, created_by_admin_id, change_reason)
		VALUES ($1, $2, $3, $4) RETURNING `+retentionColumns, adminID, days, createdBy, reason).
		Scan(&p.ID, &p.AdminID, &p.RetentionDays, &p.CreatedByAdminID, &p.ChangeReason, &p.CreatedAt)
	return p, err
}

// LockAdvisory serialises policy creation for an admin that has no ACTIVE
// version yet (there is no row to lock FOR UPDATE). Transaction-scoped.
func (r *RetentionRepo) LockAdvisory(ctx context.Context, adminID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('retention:' || $1::text, 0))`, adminID)
	return err
}
