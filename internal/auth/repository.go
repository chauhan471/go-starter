package auth

import (
	"context"
	"time"

	"github.com/google/uuid"

	"go-starter/internal/database"
	"go-starter/internal/db"
)

// Repository defines persistence operations needed for authentication and token management.
type Repository interface {
	GetTenantByID(ctx context.Context, id uuid.UUID) (db.Tenant, error)
	GetTenantByCode(ctx context.Context, code string) (db.Tenant, error)
	GetUserByEmail(ctx context.Context, email string) (db.User, error)
	GetUserByID(ctx context.Context, id uuid.UUID) (db.User, error)
	GetMembership(ctx context.Context, tenantID, userID uuid.UUID) (db.TenantUser, error)
	ListUserRoles(ctx context.Context, tenantID, userID uuid.UUID) ([]db.Role, error)
	ListUserTenants(ctx context.Context, userID uuid.UUID) ([]db.ListUserTenantsRow, error)
	CreateRefreshToken(ctx context.Context, q db.Querier, id, tenantID, userID uuid.UUID, tokenHash string, expiresAt time.Time) (db.RefreshToken, error)
	GetRefreshTokenByHash(ctx context.Context, tokenHash string) (db.RefreshToken, error)
	RevokeRefreshToken(ctx context.Context, q db.Querier, id uuid.UUID, replacedByID *uuid.UUID) (int64, error)
	RevokeRefreshTokenByHash(ctx context.Context, q db.Querier, tokenHash string) (int64, error)
	RevokeUserTenantRefreshTokens(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) error
	ExecTx(ctx context.Context, fn func(db.Querier) error) error
}

// PostgresRepository implements Repository using sqlc queries.
type PostgresRepository struct {
	store database.Store
}

// NewRepository constructs a PostgreSQL-backed auth repository.
func NewRepository(store database.Store) *PostgresRepository {
	return &PostgresRepository{store: store}
}

func (r *PostgresRepository) ExecTx(ctx context.Context, fn func(db.Querier) error) error {
	return r.store.ExecTx(ctx, fn)
}

func (r *PostgresRepository) querier(q db.Querier) db.Querier {
	if q != nil {
		return q
	}
	return r.store
}

func (r *PostgresRepository) GetTenantByID(ctx context.Context, id uuid.UUID) (db.Tenant, error) {
	return r.store.GetTenantByID(ctx, id)
}

func (r *PostgresRepository) GetTenantByCode(ctx context.Context, code string) (db.Tenant, error) {
	return r.store.GetTenantByCode(ctx, code)
}

func (r *PostgresRepository) GetUserByEmail(ctx context.Context, email string) (db.User, error) {
	return r.store.GetUserByEmail(ctx, email)
}

func (r *PostgresRepository) GetUserByID(ctx context.Context, id uuid.UUID) (db.User, error) {
	return r.store.GetUserByIDGlobal(ctx, id)
}

func (r *PostgresRepository) GetMembership(ctx context.Context, tenantID, userID uuid.UUID) (db.TenantUser, error) {
	return r.store.GetTenantUserMembership(ctx, db.GetTenantUserMembershipParams{
		TenantID: tenantID,
		UserID:   userID,
	})
}

func (r *PostgresRepository) ListUserRoles(ctx context.Context, tenantID, userID uuid.UUID) ([]db.Role, error) {
	return r.store.ListUserRoles(ctx, db.ListUserRolesParams{
		TenantID: tenantID,
		UserID:   userID,
	})
}

func (r *PostgresRepository) ListUserTenants(ctx context.Context, userID uuid.UUID) ([]db.ListUserTenantsRow, error) {
	return r.store.ListUserTenants(ctx, userID)
}

func (r *PostgresRepository) CreateRefreshToken(ctx context.Context, q db.Querier, id, tenantID, userID uuid.UUID, tokenHash string, expiresAt time.Time) (db.RefreshToken, error) {
	return r.querier(q).CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		ID:        id,
		TenantID:  tenantID,
		UserID:    userID,
		TokenHash: tokenHash,
		ExpiresAt: expiresAt,
	})
}

func (r *PostgresRepository) GetRefreshTokenByHash(ctx context.Context, tokenHash string) (db.RefreshToken, error) {
	return r.store.GetRefreshTokenByHash(ctx, tokenHash)
}

func (r *PostgresRepository) RevokeRefreshToken(ctx context.Context, q db.Querier, id uuid.UUID, replacedByID *uuid.UUID) (int64, error) {
	return r.querier(q).RevokeRefreshToken(ctx, db.RevokeRefreshTokenParams{
		ReplacedByID: replacedByID,
		ID:           id,
	})
}

func (r *PostgresRepository) RevokeRefreshTokenByHash(ctx context.Context, q db.Querier, tokenHash string) (int64, error) {
	return r.querier(q).RevokeRefreshTokenByHash(ctx, tokenHash)
}

func (r *PostgresRepository) RevokeUserTenantRefreshTokens(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) error {
	return r.querier(q).RevokeUserTenantRefreshTokens(ctx, db.RevokeUserTenantRefreshTokensParams{
		TenantID: tenantID,
		UserID:   userID,
	})
}
