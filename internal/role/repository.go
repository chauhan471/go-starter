package role

import (
	"context"

	"github.com/google/uuid"

	"go-starter/internal/database"
	"go-starter/internal/db"
	"go-starter/internal/permission"
)

// Repository defines persistence operations for tenant-scoped roles and role permissions.
type Repository interface {
	Create(ctx context.Context, q db.Querier, tenantID uuid.UUID, name, description string) (RoleDTO, error)
	GetByID(ctx context.Context, q db.Querier, tenantID, roleID uuid.UUID) (RoleDTO, error)
	List(ctx context.Context, filter ListFilter) ([]RoleDTO, int64, error)
	Update(ctx context.Context, q db.Querier, tenantID, roleID uuid.UUID, name, description *string) (RoleDTO, error)
	Delete(ctx context.Context, q db.Querier, tenantID, roleID uuid.UUID) (int64, error)
	CountPermissionsByIDs(ctx context.Context, q db.Querier, ids []uuid.UUID) (int64, error)
	ClearPermissions(ctx context.Context, q db.Querier, tenantID, roleID uuid.UUID) error
	GrantPermission(ctx context.Context, q db.Querier, tenantID, roleID, permID uuid.UUID) error
	RevokePermission(ctx context.Context, q db.Querier, tenantID, roleID, permID uuid.UUID) (int64, error)
	ListPermissions(ctx context.Context, q db.Querier, tenantID, roleID uuid.UUID) ([]permission.PermissionDTO, error)
	ExecTx(ctx context.Context, fn func(db.Querier) error) error
}

// PostgresRepository implements Repository using sqlc queries.
type PostgresRepository struct {
	store database.Store
}

// NewRepository constructs a PostgreSQL-backed role repository.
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

func (r *PostgresRepository) Create(ctx context.Context, q db.Querier, tenantID uuid.UUID, name, description string) (RoleDTO, error) {
	row, err := r.querier(q).CreateRole(ctx, db.CreateRoleParams{
		TenantID:    tenantID,
		Name:        name,
		Description: description,
		IsSystem:    false,
	})
	if err != nil {
		return RoleDTO{}, err
	}
	return toDTO(row), nil
}

func (r *PostgresRepository) GetByID(ctx context.Context, q db.Querier, tenantID, roleID uuid.UUID) (RoleDTO, error) {
	row, err := r.querier(q).GetRoleByID(ctx, db.GetRoleByIDParams{
		ID:       roleID,
		TenantID: tenantID,
	})
	if err != nil {
		return RoleDTO{}, err
	}
	return toDTO(row), nil
}

func (r *PostgresRepository) List(ctx context.Context, filter ListFilter) ([]RoleDTO, int64, error) {
	total, err := r.store.CountRoles(ctx, db.CountRolesParams{
		TenantID: filter.TenantID,
		Search:   filter.Search,
	})
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.store.ListRoles(ctx, db.ListRolesParams{
		TenantID:    filter.TenantID,
		Search:      filter.Search,
		LimitCount:  filter.Limit,
		OffsetCount: filter.Offset,
	})
	if err != nil {
		return nil, 0, err
	}

	items := make([]RoleDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, toDTO(row))
	}
	return items, total, nil
}

func (r *PostgresRepository) Update(ctx context.Context, q db.Querier, tenantID, roleID uuid.UUID, name, description *string) (RoleDTO, error) {
	row, err := r.querier(q).UpdateRole(ctx, db.UpdateRoleParams{
		Name:        name,
		Description: description,
		ID:          roleID,
		TenantID:    tenantID,
	})
	if err != nil {
		return RoleDTO{}, err
	}
	return toDTO(row), nil
}

func (r *PostgresRepository) Delete(ctx context.Context, q db.Querier, tenantID, roleID uuid.UUID) (int64, error) {
	return r.querier(q).DeleteRole(ctx, db.DeleteRoleParams{
		ID:       roleID,
		TenantID: tenantID,
	})
}

func (r *PostgresRepository) CountPermissionsByIDs(ctx context.Context, q db.Querier, ids []uuid.UUID) (int64, error) {
	return r.querier(q).CountPermissionsByIDs(ctx, ids)
}

func (r *PostgresRepository) ClearPermissions(ctx context.Context, q db.Querier, tenantID, roleID uuid.UUID) error {
	return r.querier(q).ClearRolePermissions(ctx, db.ClearRolePermissionsParams{
		TenantID: tenantID,
		RoleID:   roleID,
	})
}

func (r *PostgresRepository) GrantPermission(ctx context.Context, q db.Querier, tenantID, roleID, permID uuid.UUID) error {
	return r.querier(q).GrantRolePermission(ctx, db.GrantRolePermissionParams{
		TenantID:     tenantID,
		RoleID:       roleID,
		PermissionID: permID,
	})
}

func (r *PostgresRepository) RevokePermission(ctx context.Context, q db.Querier, tenantID, roleID, permID uuid.UUID) (int64, error) {
	return r.querier(q).RevokeRolePermission(ctx, db.RevokeRolePermissionParams{
		TenantID:     tenantID,
		RoleID:       roleID,
		PermissionID: permID,
	})
}

func (r *PostgresRepository) ListPermissions(ctx context.Context, q db.Querier, tenantID, roleID uuid.UUID) ([]permission.PermissionDTO, error) {
	rows, err := r.querier(q).ListRolePermissions(ctx, db.ListRolePermissionsParams{
		TenantID: tenantID,
		RoleID:   roleID,
	})
	if err != nil {
		return nil, err
	}

	items := make([]permission.PermissionDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, permission.PermissionDTO{
			ID:          row.ID,
			Resource:    row.Resource,
			Action:      row.Action,
			Code:        row.Code,
			Description: row.Description,
			CreatedAt:   row.CreatedAt,
		})
	}
	return items, nil
}

func toDTO(r db.Role) RoleDTO {
	return RoleDTO{
		ID:          r.ID,
		TenantID:    r.TenantID,
		Name:        r.Name,
		Description: r.Description,
		IsSystem:    r.IsSystem,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}
