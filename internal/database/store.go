package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-starter/internal/db"
)

// Store exposes sqlc-generated queries together with health checks and transactions.
// Services and handlers should depend on this interface so repositories can be mocked in tests.
type Store interface {
	db.Querier
	HealthCheck(ctx context.Context) error
	ExecTx(ctx context.Context, fn func(db.Querier) error) error
}

// SQLStore is the PostgreSQL-backed implementation of Store.
type SQLStore struct {
	*db.Queries
	pool *pgxpool.Pool
}

// NewStore creates a SQLStore backed by the provided pgxpool.Pool.
func NewStore(pool *pgxpool.Pool) *SQLStore {
	return &SQLStore{
		Queries: db.New(pool),
		pool:    pool,
	}
}

// HealthCheck verifies PostgreSQL connectivity using the pool and sqlc Ping query.
func (s *SQLStore) HealthCheck(ctx context.Context) error {
	if s.pool == nil {
		return errors.New("database pool is nil")
	}
	if err := s.pool.Ping(ctx); err != nil {
		return err
	}
	_, err := s.Queries.Ping(ctx)
	return err
}

// ExecTx runs fn inside a PostgreSQL transaction, committing on nil error or rolling back on failure.
func (s *SQLStore) ExecTx(ctx context.Context, fn func(db.Querier) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}

	q := db.New(tx)
	if err := fn(q); err != nil {
		if rbErr := tx.Rollback(ctx); rbErr != nil {
			return fmt.Errorf("tx err: %w (rollback err: %v)", err, rbErr)
		}
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

var _ Store = (*SQLStore)(nil)
