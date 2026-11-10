// Package repository implements PostgreSQL persistence (pgx). Repositories are
// thin: SQL in, domain models out. Business rules live in services; integrity
// invariants are additionally enforced by the schema.
package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a row does not exist or is outside the scope.
var ErrNotFound = errors.New("not found")

// DBTX is satisfied by *pgxpool.Pool and pgx.Tx.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Repos bundles every repository bound to the same connection or transaction.
type Repos struct {
	Admins             *AdminRepo
	Users              *UserRepo
	Sessions           *SessionRepo
	AccessLinks        *AccessLinkRepo
	Credentials        *CredentialRepo
	Retention          *RetentionRepo
	Audit              *AuditRepo
	AdminNotifications *AdminNotificationRepo
	UserData           *UserDataRepo
	PTT                *PTTRepo
	Meetings           *MeetingRepo
	Recordings         *RecordingRepo
}

func newRepos(db DBTX) *Repos {
	return &Repos{
		Admins:             &AdminRepo{db: db},
		Users:              &UserRepo{db: db},
		Sessions:           &SessionRepo{db: db},
		AccessLinks:        &AccessLinkRepo{db: db},
		Credentials:        &CredentialRepo{db: db},
		Retention:          &RetentionRepo{db: db},
		Audit:              &AuditRepo{db: db},
		AdminNotifications: &AdminNotificationRepo{db: db},
		UserData:           &UserDataRepo{db: db},
		PTT:                &PTTRepo{db: db},
		Meetings:           &MeetingRepo{db: db},
		Recordings:         &RecordingRepo{db: db},
	}
}

// Store provides repositories outside or inside a transaction.
type Store struct {
	pool  *pgxpool.Pool
	repos *Repos
}

// NewStore creates a Store over pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool, repos: newRepos(pool)} }

// R returns repositories bound to the pool (no transaction).
func (s *Store) R() *Repos { return s.repos }

// InTx runs fn in a READ COMMITTED transaction, committing on nil error and
// rolling back otherwise (including on panic).
func (s *Store) InTx(ctx context.Context, fn func(r *Repos) error) (err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	if err = fn(newRepos(tx)); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// ConstraintViolated reports whether err is a PostgreSQL error naming constraint.
func ConstraintViolated(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.ConstraintName == constraint
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Page is a 1-based page request.
type Page struct {
	Number int
	Size   int
}

// Normalize clamps page values to sane bounds.
func (p Page) Normalize() Page {
	if p.Number < 1 {
		p.Number = 1
	}
	if p.Size < 1 {
		p.Size = 20
	}
	if p.Size > 100 {
		p.Size = 100
	}
	return p
}

func (p Page) offset() int { return (p.Number - 1) * p.Size }
