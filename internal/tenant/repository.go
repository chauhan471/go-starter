package tenant

import (
	"context"

	"github.com/google/uuid"

	"go-starter/internal/database"
	"go-starter/internal/db"
)

// Repository defines persistence operations for tenant organizations.
type Repository interface {
	Create(ctx context.Context, q db.Querier, name, code, status string) (TenantDTO, error)
	GetByID(ctx context.Context, id uuid.UUID) (TenantDTO, error)
	GetByCode(ctx context.Context, code string) (TenantDTO, error)
	GetStatusByID(ctx context.Context, id uuid.UUID) (string, error)
	List(ctx context.Context, filter ListFilter) ([]TenantDTO, int64, error)
	Update(ctx context.Context, q db.Querier, id uuid.UUID, name, status *string) (TenantDTO, error)
	SeedDefaultRoles(ctx context.Context, q db.Querier, tenantID uuid.UUID) (adminRoleID uuid.UUID, err error)
	ExecTx(ctx context.Context, fn func(db.Querier) error) error
}

// PostgresRepository implements Repository using sqlc queries.
type PostgresRepository struct {
	store database.Store
}

// NewRepository constructs a PostgreSQL-backed tenant repository.
func NewRepository(store database.Store) *PostgresRepository {
	return &PostgresRepository{store: store}
}

func (r *PostgresRepository) ExecTx(ctx context.Context, fn func(db.Querier) error) error {
	return r.store.ExecTx(ctx, fn)
}

func (r *PostgresRepository) Create(ctx context.Context, q db.Querier, name, code, status string) (TenantDTO, error) {
	if q == nil {
		q = r.store
	}
	row, err := q.CreateTenant(ctx, db.CreateTenantParams{
		Name:   name,
		Code:   code,
		Status: status,
	})
	if err != nil {
		return TenantDTO{}, err
	}
	return toDTO(row), nil
}

func (r *PostgresRepository) GetByID(ctx context.Context, id uuid.UUID) (TenantDTO, error) {
	row, err := r.store.GetTenantByID(ctx, id)
	if err != nil {
		return TenantDTO{}, err
	}
	return toDTO(row), nil
}

func (r *PostgresRepository) GetByCode(ctx context.Context, code string) (TenantDTO, error) {
	row, err := r.store.GetTenantByCode(ctx, code)
	if err != nil {
		return TenantDTO{}, err
	}
	return toDTO(row), nil
}

func (r *PostgresRepository) GetStatusByID(ctx context.Context, id uuid.UUID) (string, error) {
	row, err := r.store.GetTenantByID(ctx, id)
	if err != nil {
		return "", err
	}
	return row.Status, nil
}

func (r *PostgresRepository) List(ctx context.Context, filter ListFilter) ([]TenantDTO, int64, error) {
	total, err := r.store.CountTenants(ctx, db.CountTenantsParams{
		Status: filter.Status,
		Search: filter.Search,
	})
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.store.ListTenants(ctx, db.ListTenantsParams{
		Status:      filter.Status,
		Search:      filter.Search,
		LimitCount:  filter.Limit,
		OffsetCount: filter.Offset,
	})
	if err != nil {
		return nil, 0, err
	}

	items := make([]TenantDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, toDTO(row))
	}
	return items, total, nil
}

func (r *PostgresRepository) Update(ctx context.Context, q db.Querier, id uuid.UUID, name, status *string) (TenantDTO, error) {
	if q == nil {
		q = r.store
	}
	row, err := q.UpdateTenant(ctx, db.UpdateTenantParams{
		Name:   name,
		Status: status,
		ID:     id,
	})
	if err != nil {
		return TenantDTO{}, err
	}
	return toDTO(row), nil
}

// SeedDefaultRoles creates default admin and viewer roles in a new tenant and grants permissions.
func (r *PostgresRepository) SeedDefaultRoles(ctx context.Context, q db.Querier, tenantID uuid.UUID) (uuid.UUID, error) {
	if q == nil {
		q = r.store
	}
	adminRole, err := q.CreateRole(ctx, db.CreateRoleParams{
		TenantID:    tenantID,
		Name:        "admin",
		Description: "Full tenant administrator",
		IsSystem:    true,
	})
	if err != nil {
		return uuid.Nil, err
	}

	viewerRole, err := q.CreateRole(ctx, db.CreateRoleParams{
		TenantID:    tenantID,
		Name:        "viewer",
		Description: "Read-only tenant viewer",
		IsSystem:    false,
	})
	if err != nil {
		return uuid.Nil, err
	}

	perms, err := q.ListPermissions(ctx, db.ListPermissionsParams{
		LimitCount:  500,
		OffsetCount: 0,
	})
	if err != nil {
		return uuid.Nil, err
	}

	for _, p := range perms {
		if p.Code == "tenant:create" {
			continue
		}
		if err := q.GrantRolePermission(ctx, db.GrantRolePermissionParams{
			TenantID:     tenantID,
			RoleID:       adminRole.ID,
			PermissionID: p.ID,
		}); err != nil {
			return uuid.Nil, err
		}
		if p.Action == "read" {
			if err := q.GrantRolePermission(ctx, db.GrantRolePermissionParams{
				TenantID:     tenantID,
				RoleID:       viewerRole.ID,
				PermissionID: p.ID,
			}); err != nil {
				return uuid.Nil, err
			}
		}
	}

	return adminRole.ID, nil
}

func toDTO(t db.Tenant) TenantDTO {
	return TenantDTO{
		ID:        t.ID,
		Name:      t.Name,
		Code:      t.Code,
		Status:    t.Status,
		CreatedAt: t.CreatedAt,
		UpdatedAt: t.UpdatedAt,
	}
}
