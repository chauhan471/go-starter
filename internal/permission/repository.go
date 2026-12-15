package permission

import (
	"context"

	"github.com/google/uuid"

	"go-starter/internal/database"
	"go-starter/internal/db"
)

// Repository defines persistence operations for permissions.
type Repository interface {
	Create(ctx context.Context, q db.Querier, resource, action, code, description string) (PermissionDTO, error)
	List(ctx context.Context, filter ListFilter) ([]PermissionDTO, int64, error)
	ListUserEffectiveCodes(ctx context.Context, tenantID, userID uuid.UUID) ([]string, error)
	ExecTx(ctx context.Context, fn func(db.Querier) error) error
}

// PostgresRepository implements Repository using sqlc queries.
type PostgresRepository struct {
	store database.Store
}

// NewRepository constructs a PostgreSQL-backed permission repository.
func NewRepository(store database.Store) *PostgresRepository {
	return &PostgresRepository{store: store}
}

func (r *PostgresRepository) ExecTx(ctx context.Context, fn func(db.Querier) error) error {
	return r.store.ExecTx(ctx, fn)
}

func (r *PostgresRepository) Create(ctx context.Context, q db.Querier, resource, action, code, description string) (PermissionDTO, error) {
	if q == nil {
		q = r.store
	}
	row, err := q.CreatePermission(ctx, db.CreatePermissionParams{
		Resource:    resource,
		Action:      action,
		Code:        code,
		Description: description,
	})
	if err != nil {
		return PermissionDTO{}, err
	}
	return toDTO(row), nil
}

func (r *PostgresRepository) List(ctx context.Context, filter ListFilter) ([]PermissionDTO, int64, error) {
	total, err := r.store.CountPermissions(ctx, db.CountPermissionsParams{
		Resource: filter.Resource,
		Action:   filter.Action,
		Search:   filter.Search,
	})
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.store.ListPermissions(ctx, db.ListPermissionsParams{
		Resource:    filter.Resource,
		Action:      filter.Action,
		Search:      filter.Search,
		LimitCount:  filter.Limit,
		OffsetCount: filter.Offset,
	})
	if err != nil {
		return nil, 0, err
	}

	items := make([]PermissionDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, toDTO(row))
	}
	return items, total, nil
}

func (r *PostgresRepository) ListUserEffectiveCodes(ctx context.Context, tenantID, userID uuid.UUID) ([]string, error) {
	return r.store.ListUserEffectivePermissions(ctx, db.ListUserEffectivePermissionsParams{
		TenantID: tenantID,
		UserID:   userID,
	})
}

func toDTO(p db.Permission) PermissionDTO {
	return PermissionDTO{
		ID:          p.ID,
		Resource:    p.Resource,
		Action:      p.Action,
		Code:        p.Code,
		Description: p.Description,
		CreatedAt:   p.CreatedAt,
	}
}
