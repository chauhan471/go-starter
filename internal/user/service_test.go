package user

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/apperror"
	"go-starter/internal/audit"
	"go-starter/internal/db"
)

type stubAudit struct {
	events []audit.RecordInput
}

func (s *stubAudit) Record(_ context.Context, input audit.RecordInput) error {
	s.events = append(s.events, input)
	return nil
}

func (s *stubAudit) RecordTx(_ context.Context, _ db.Querier, input audit.RecordInput) error {
	s.events = append(s.events, input)
	return nil
}

type stubUserInvalidator struct {
	calls []string
}

func (s *stubUserInvalidator) InvalidateUser(tid, uid uuid.UUID) {
	s.calls = append(s.calls, tid.String()+":"+uid.String())
}

type stubUserRepo struct {
	usersByEmail map[string]db.User
	usersByID    map[uuid.UUID]db.User
	memberships  map[string]db.TenantUser
	tenantRoles  map[uuid.UUID]map[uuid.UUID]RoleSummaryDTO
	userRoles    map[string][]uuid.UUID
}

func newStubUserRepo() *stubUserRepo {
	return &stubUserRepo{
		usersByEmail: make(map[string]db.User),
		usersByID:    make(map[uuid.UUID]db.User),
		memberships:  make(map[string]db.TenantUser),
		tenantRoles:  make(map[uuid.UUID]map[uuid.UUID]RoleSummaryDTO),
		userRoles:    make(map[string][]uuid.UUID),
	}
}

func memKey(tid, uid uuid.UUID) string { return tid.String() + ":" + uid.String() }

func (r *stubUserRepo) ExecTx(_ context.Context, fn func(db.Querier) error) error {
	return fn(testGrants{})
}
func (r *stubUserRepo) GetGlobalByEmail(_ context.Context, _ db.Querier, email string) (db.User, error) {
	u, ok := r.usersByEmail[email]
	if !ok {
		return db.User{}, pgx.ErrNoRows
	}
	return u, nil
}
func (r *stubUserRepo) CreateGlobal(_ context.Context, _ db.Querier, email, passwordHash, fullName string, isPlatformAdmin bool) (db.User, error) {
	u := db.User{
		ID:              uuid.New(),
		Email:           email,
		PasswordHash:    passwordHash,
		FullName:        fullName,
		IsPlatformAdmin: isPlatformAdmin,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	r.usersByEmail[email] = u
	r.usersByID[u.ID] = u
	return u, nil
}
func (r *stubUserRepo) UpdateGlobalProfile(_ context.Context, _ db.Querier, userID uuid.UUID, fullName, passwordHash *string) (db.User, error) {
	u := r.usersByID[userID]
	if fullName != nil {
		u.FullName = *fullName
	}
	if passwordHash != nil {
		u.PasswordHash = *passwordHash
	}
	r.usersByID[userID] = u
	r.usersByEmail[u.Email] = u
	return u, nil
}
func (r *stubUserRepo) GetMembership(_ context.Context, _ db.Querier, tenantID, userID uuid.UUID) (db.TenantUser, error) {
	m, ok := r.memberships[memKey(tenantID, userID)]
	if !ok || m.DeletedAt != nil {
		return db.TenantUser{}, pgx.ErrNoRows
	}
	return m, nil
}
func (r *stubUserRepo) UpsertMembership(_ context.Context, _ db.Querier, tenantID, userID uuid.UUID, status string) (db.TenantUser, error) {
	m := db.TenantUser{
		ID:        uuid.New(),
		TenantID:  tenantID,
		UserID:    userID,
		Status:    status,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	r.memberships[memKey(tenantID, userID)] = m
	return m, nil
}
func (r *stubUserRepo) UpdateMembershipStatus(_ context.Context, _ db.Querier, tenantID, userID uuid.UUID, status string) (db.TenantUser, error) {
	k := memKey(tenantID, userID)
	m := r.memberships[k]
	m.Status = status
	r.memberships[k] = m
	return m, nil
}
func (r *stubUserRepo) SoftDeleteMembership(_ context.Context, _ db.Querier, tenantID, userID uuid.UUID) (db.TenantUser, error) {
	k := memKey(tenantID, userID)
	m, ok := r.memberships[k]
	if !ok || m.DeletedAt != nil {
		return db.TenantUser{}, pgx.ErrNoRows
	}
	now := time.Now()
	m.DeletedAt = &now
	r.memberships[k] = m
	return m, nil
}
func (r *stubUserRepo) GetByID(_ context.Context, _ db.Querier, tenantID, userID uuid.UUID) (UserDTO, error) {
	m, ok := r.memberships[memKey(tenantID, userID)]
	if !ok || m.DeletedAt != nil {
		return UserDTO{}, pgx.ErrNoRows
	}
	u := r.usersByID[userID]
	roles, _ := r.ListUserRoles(context.Background(), nil, tenantID, userID)
	return UserDTO{
		ID:        u.ID,
		TenantID:  tenantID,
		Email:     u.Email,
		FullName:  u.FullName,
		Status:    m.Status,
		Roles:     roles,
		CreatedAt: m.CreatedAt,
		UpdatedAt: m.UpdatedAt,
	}, nil
}
func (r *stubUserRepo) List(_ context.Context, _ ListFilter) ([]UserDTO, int64, error) {
	return nil, 0, nil
}
func (r *stubUserRepo) CountRolesInTenant(_ context.Context, _ db.Querier, tenantID uuid.UUID, roleIDs []uuid.UUID) (int64, error) {
	var n int64
	for _, rid := range roleIDs {
		if _, ok := r.tenantRoles[tenantID][rid]; ok {
			n++
		}
	}
	return n, nil
}
func (r *stubUserRepo) ListUserRoles(_ context.Context, _ db.Querier, tenantID, userID uuid.UUID) ([]RoleSummaryDTO, error) {
	var out []RoleSummaryDTO
	for _, rid := range r.userRoles[memKey(tenantID, userID)] {
		if roleDTO, ok := r.tenantRoles[tenantID][rid]; ok {
			out = append(out, roleDTO)
		}
	}
	return out, nil
}
func (r *stubUserRepo) ClearUserRoles(_ context.Context, _ db.Querier, tenantID, userID uuid.UUID) error {
	r.userRoles[memKey(tenantID, userID)] = nil
	return nil
}
func (r *stubUserRepo) AssignUserRole(_ context.Context, _ db.Querier, tenantID, userID, roleID uuid.UUID) error {
	k := memKey(tenantID, userID)
	r.userRoles[k] = append(r.userRoles[k], roleID)
	return nil
}
func (r *stubUserRepo) RevokeUserRole(_ context.Context, _ db.Querier, tenantID, userID, roleID uuid.UUID) (int64, error) {
	k := memKey(tenantID, userID)
	var kept []uuid.UUID
	var removed int64
	for _, id := range r.userRoles[k] {
		if id == roleID {
			removed++
			continue
		}
		kept = append(kept, id)
	}
	r.userRoles[k] = kept
	return removed, nil
}
func (r *stubUserRepo) RevokeTenantTokens(_ context.Context, _ db.Querier, _, _ uuid.UUID) error {
	return nil
}

func TestUserService_MultiTenantLinkingAndSoftDeleteIsolation(t *testing.T) {
	repo := newStubUserRepo()
	tenantA := uuid.New()
	tenantB := uuid.New()
	roleA := uuid.New()
	roleB := uuid.New()
	repo.tenantRoles[tenantA] = map[uuid.UUID]RoleSummaryDTO{roleA: {ID: roleA, Name: "member"}}
	repo.tenantRoles[tenantB] = map[uuid.UUID]RoleSummaryDTO{roleB: {ID: roleB, Name: "viewer"}}

	aud := &stubAudit{}
	inv := &stubUserInvalidator{}
	svc := NewService(repo, aud, inv, 4)
	actor := uuid.New()

	// Create user in Tenant A
	uA, err := svc.Create(context.Background(), tenantA, actor, CreateUserRequest{
		Email:    "Alice@Example.com",
		FullName: "Alice",
		Password: "Password@123!",
		RoleIDs:  []uuid.UUID{roleA},
	})
	require.NoError(t, err)
	assert.Equal(t, "alice@example.com", uA.Email)

	// Link SAME user into Tenant B without password
	uB, err := svc.Create(context.Background(), tenantB, actor, CreateUserRequest{
		Email:    "alice@example.com",
		FullName: "Alice",
		RoleIDs:  []uuid.UUID{roleB},
	})
	require.NoError(t, err)
	assert.Equal(t, uA.ID, uB.ID)
	assert.Equal(t, tenantB, uB.TenantID)

	// Assigning Tenant B's role inside Tenant A returns 404
	_, err = svc.SetRoles(context.Background(), tenantA, actor, uA.ID, SetUserRolesRequest{
		RoleIDs: []uuid.UUID{roleB},
	})
	require.Error(t, err)
	assert.Equal(t, 404, apperror.FromError(err).Status)

	// Soft-deleting Alice in Tenant A leaves Alice active in Tenant B
	require.NoError(t, svc.Delete(context.Background(), tenantA, actor, uA.ID))
	_, err = svc.GetByID(context.Background(), tenantA, uA.ID)
	require.Error(t, err)
	assert.Equal(t, 404, apperror.FromError(err).Status)

	stillInB, err := svc.GetByID(context.Background(), tenantB, uB.ID)
	require.NoError(t, err)
	assert.Equal(t, "alice@example.com", stillInB.Email)
}

type testGrants struct{ db.Querier }

func (testGrants) LockTenantRBAC(context.Context, uuid.UUID) error { return nil }
func (testGrants) CanDelegate(context.Context, db.CanDelegateParams) (*bool, error) {
	ok := true
	return &ok, nil
}
func (testGrants) HasActiveAdmin(context.Context, uuid.UUID) (bool, error) { return true, nil }
