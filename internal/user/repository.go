package user

import (
	"context"

	"github.com/google/uuid"

	"go-starter/internal/database"
	"go-starter/internal/db"
)

// Repository defines persistence operations for multi-tenant users and role assignments.
type Repository interface {
	GetGlobalByEmail(ctx context.Context, q db.Querier, email string) (db.User, error)
	CreateGlobal(ctx context.Context, q db.Querier, email, passwordHash, fullName string, isPlatformAdmin bool) (db.User, error)
	UpdateGlobalProfile(ctx context.Context, q db.Querier, userID uuid.UUID, fullName, passwordHash *string) (db.User, error)
	GetMembership(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) (db.TenantUser, error)
	UpsertMembership(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID, status string) (db.TenantUser, error)
	UpdateMembershipStatus(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID, status string) (db.TenantUser, error)
	SoftDeleteMembership(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) (db.TenantUser, error)
	GetByID(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) (UserDTO, error)
	List(ctx context.Context, filter ListFilter) ([]UserDTO, int64, error)
	CountRolesInTenant(ctx context.Context, q db.Querier, tenantID uuid.UUID, roleIDs []uuid.UUID) (int64, error)
	ListUserRoles(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) ([]RoleSummaryDTO, error)
	ClearUserRoles(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) error
	AssignUserRole(ctx context.Context, q db.Querier, tenantID, userID, roleID uuid.UUID) error
	RevokeUserRole(ctx context.Context, q db.Querier, tenantID, userID, roleID uuid.UUID) (int64, error)
	RevokeTenantTokens(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) error
	ExecTx(ctx context.Context, fn func(db.Querier) error) error
}

// PostgresRepository implements Repository using sqlc queries.
type PostgresRepository struct {
	store database.Store
}

// NewRepository constructs a PostgreSQL-backed user repository.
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

func (r *PostgresRepository) GetGlobalByEmail(ctx context.Context, q db.Querier, email string) (db.User, error) {
	return r.querier(q).GetUserByEmail(ctx, email)
}

func (r *PostgresRepository) CreateGlobal(ctx context.Context, q db.Querier, email, passwordHash, fullName string, isPlatformAdmin bool) (db.User, error) {
	return r.querier(q).CreateUser(ctx, db.CreateUserParams{
		Email:           email,
		PasswordHash:    passwordHash,
		FullName:        fullName,
		IsPlatformAdmin: isPlatformAdmin,
	})
}

func (r *PostgresRepository) UpdateGlobalProfile(ctx context.Context, q db.Querier, userID uuid.UUID, fullName, passwordHash *string) (db.User, error) {
	return r.querier(q).UpdateUserProfile(ctx, db.UpdateUserProfileParams{
		FullName:     fullName,
		PasswordHash: passwordHash,
		ID:           userID,
	})
}

func (r *PostgresRepository) GetMembership(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) (db.TenantUser, error) {
	return r.querier(q).GetTenantUserMembership(ctx, db.GetTenantUserMembershipParams{
		TenantID: tenantID,
		UserID:   userID,
	})
}

func (r *PostgresRepository) UpsertMembership(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID, status string) (db.TenantUser, error) {
	return r.querier(q).UpsertTenantUser(ctx, db.UpsertTenantUserParams{
		TenantID: tenantID,
		UserID:   userID,
		Status:   status,
	})
}

func (r *PostgresRepository) UpdateMembershipStatus(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID, status string) (db.TenantUser, error) {
	return r.querier(q).UpdateTenantUserStatus(ctx, db.UpdateTenantUserStatusParams{
		TenantID: tenantID,
		UserID:   userID,
		Status:   status,
	})
}

func (r *PostgresRepository) SoftDeleteMembership(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) (db.TenantUser, error) {
	return r.querier(q).SoftDeleteTenantUser(ctx, db.SoftDeleteTenantUserParams{
		TenantID: tenantID,
		UserID:   userID,
	})
}

func (r *PostgresRepository) GetByID(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) (UserDTO, error) {
	qr := r.querier(q)
	row, err := qr.GetTenantUserByID(ctx, db.GetTenantUserByIDParams{
		TenantID: tenantID,
		UserID:   userID,
	})
	if err != nil {
		return UserDTO{}, err
	}

	roles, err := r.ListUserRoles(ctx, qr, tenantID, userID)
	if err != nil {
		return UserDTO{}, err
	}

	return UserDTO{
		ID:              row.ID,
		TenantID:        row.TenantID,
		Email:           row.Email,
		FullName:        row.FullName,
		Status:          row.Status,
		IsPlatformAdmin: row.IsPlatformAdmin,
		Roles:           roles,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
	}, nil
}

func (r *PostgresRepository) List(ctx context.Context, filter ListFilter) ([]UserDTO, int64, error) {
	total, err := r.store.CountTenantUsers(ctx, db.CountTenantUsersParams{
		TenantID: filter.TenantID,
		Status:   filter.Status,
		Search:   filter.Search,
		RoleID:   filter.RoleID,
	})
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.store.ListTenantUsers(ctx, db.ListTenantUsersParams{
		TenantID:    filter.TenantID,
		Status:      filter.Status,
		Search:      filter.Search,
		RoleID:      filter.RoleID,
		LimitCount:  filter.Limit,
		OffsetCount: filter.Offset,
	})
	if err != nil {
		return nil, 0, err
	}

	if len(rows) == 0 {
		return []UserDTO{}, total, nil
	}

	userIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		userIDs = append(userIDs, row.ID)
	}

	roleRows, err := r.store.ListUsersRolesInTenant(ctx, db.ListUsersRolesInTenantParams{
		TenantID: filter.TenantID,
		Column2:  userIDs,
	})
	if err != nil {
		return nil, 0, err
	}

	roleMap := make(map[uuid.UUID][]RoleSummaryDTO, len(userIDs))
	for _, rr := range roleRows {
		roleMap[rr.UserID] = append(roleMap[rr.UserID], RoleSummaryDTO{
			ID:          rr.ID,
			Name:        rr.Name,
			Description: rr.Description,
			IsSystem:    rr.IsSystem,
		})
	}

	items := make([]UserDTO, 0, len(rows))
	for _, row := range rows {
		roles := roleMap[row.ID]
		if roles == nil {
			roles = []RoleSummaryDTO{}
		}
		items = append(items, UserDTO{
			ID:              row.ID,
			TenantID:        row.TenantID,
			Email:           row.Email,
			FullName:        row.FullName,
			Status:          row.Status,
			IsPlatformAdmin: row.IsPlatformAdmin,
			Roles:           roles,
			CreatedAt:       row.CreatedAt,
			UpdatedAt:       row.UpdatedAt,
		})
	}

	return items, total, nil
}

func (r *PostgresRepository) CountRolesInTenant(ctx context.Context, q db.Querier, tenantID uuid.UUID, roleIDs []uuid.UUID) (int64, error) {
	return r.querier(q).CountRolesByIDsInTenant(ctx, db.CountRolesByIDsInTenantParams{
		TenantID: tenantID,
		Column2:  roleIDs,
	})
}

func (r *PostgresRepository) ListUserRoles(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) ([]RoleSummaryDTO, error) {
	rows, err := r.querier(q).ListUserRoles(ctx, db.ListUserRolesParams{
		TenantID: tenantID,
		UserID:   userID,
	})
	if err != nil {
		return nil, err
	}

	out := make([]RoleSummaryDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, RoleSummaryDTO{
			ID:          row.ID,
			Name:        row.Name,
			Description: row.Description,
			IsSystem:    row.IsSystem,
		})
	}
	return out, nil
}

func (r *PostgresRepository) ClearUserRoles(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) error {
	return r.querier(q).ClearUserRoles(ctx, db.ClearUserRolesParams{
		TenantID: tenantID,
		UserID:   userID,
	})
}

func (r *PostgresRepository) AssignUserRole(ctx context.Context, q db.Querier, tenantID, userID, roleID uuid.UUID) error {
	return r.querier(q).AssignUserRole(ctx, db.AssignUserRoleParams{
		TenantID: tenantID,
		UserID:   userID,
		RoleID:   roleID,
	})
}

func (r *PostgresRepository) RevokeUserRole(ctx context.Context, q db.Querier, tenantID, userID, roleID uuid.UUID) (int64, error) {
	return r.querier(q).RevokeUserRole(ctx, db.RevokeUserRoleParams{
		TenantID: tenantID,
		UserID:   userID,
		RoleID:   roleID,
	})
}

func (r *PostgresRepository) RevokeTenantTokens(ctx context.Context, q db.Querier, tenantID, userID uuid.UUID) error {
	return r.querier(q).RevokeUserTenantRefreshTokens(ctx, db.RevokeUserTenantRefreshTokensParams{
		TenantID: tenantID,
		UserID:   userID,
	})
}
