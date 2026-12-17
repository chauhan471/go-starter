package role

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
	"go-starter/internal/permission"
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

type stubInvalidator struct {
	invalidated []uuid.UUID
}

func (s *stubInvalidator) InvalidateTenant(tid uuid.UUID) {
	s.invalidated = append(s.invalidated, tid)
}

type stubRoleRepo struct {
	roles       map[uuid.UUID]RoleDTO
	validPerms  map[uuid.UUID]permission.PermissionDTO
	rolePermIDs map[uuid.UUID][]uuid.UUID
}

func (r *stubRoleRepo) ExecTx(_ context.Context, fn func(db.Querier) error) error {
	return fn(testGrants{})
}
func (r *stubRoleRepo) Create(_ context.Context, _ db.Querier, tenantID uuid.UUID, name, description string) (RoleDTO, error) {
	dto := RoleDTO{
		ID:          uuid.New(),
		TenantID:    tenantID,
		Name:        name,
		Description: description,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	r.roles[dto.ID] = dto
	return dto, nil
}
func (r *stubRoleRepo) GetByID(_ context.Context, _ db.Querier, tenantID, roleID uuid.UUID) (RoleDTO, error) {
	dto, ok := r.roles[roleID]
	if !ok || dto.TenantID != tenantID {
		return RoleDTO{}, pgx.ErrNoRows
	}
	return dto, nil
}
func (r *stubRoleRepo) List(_ context.Context, filter ListFilter) ([]RoleDTO, int64, error) {
	var out []RoleDTO
	for _, dto := range r.roles {
		if dto.TenantID == filter.TenantID {
			out = append(out, dto)
		}
	}
	return out, int64(len(out)), nil
}
func (r *stubRoleRepo) Update(_ context.Context, _ db.Querier, tenantID, roleID uuid.UUID, name, description *string) (RoleDTO, error) {
	dto, ok := r.roles[roleID]
	if !ok || dto.TenantID != tenantID {
		return RoleDTO{}, pgx.ErrNoRows
	}
	if name != nil {
		dto.Name = *name
	}
	if description != nil {
		dto.Description = *description
	}
	r.roles[roleID] = dto
	return dto, nil
}
func (r *stubRoleRepo) Delete(_ context.Context, _ db.Querier, tenantID, roleID uuid.UUID) (int64, error) {
	dto, ok := r.roles[roleID]
	if !ok || dto.TenantID != tenantID {
		return 0, nil
	}
	delete(r.roles, roleID)
	return 1, nil
}
func (r *stubRoleRepo) CountPermissionsByIDs(_ context.Context, _ db.Querier, ids []uuid.UUID) (int64, error) {
	var n int64
	for _, id := range ids {
		if _, ok := r.validPerms[id]; ok {
			n++
		}
	}
	return n, nil
}
func (r *stubRoleRepo) ClearPermissions(_ context.Context, _ db.Querier, _, roleID uuid.UUID) error {
	r.rolePermIDs[roleID] = nil
	return nil
}
func (r *stubRoleRepo) GrantPermission(_ context.Context, _ db.Querier, _, roleID, permID uuid.UUID) error {
	r.rolePermIDs[roleID] = append(r.rolePermIDs[roleID], permID)
	return nil
}
func (r *stubRoleRepo) RevokePermission(_ context.Context, _ db.Querier, _, roleID, permID uuid.UUID) (int64, error) {
	var kept []uuid.UUID
	var removed int64
	for _, id := range r.rolePermIDs[roleID] {
		if id == permID {
			removed++
			continue
		}
		kept = append(kept, id)
	}
	r.rolePermIDs[roleID] = kept
	return removed, nil
}
func (r *stubRoleRepo) ListPermissions(_ context.Context, _ db.Querier, _, roleID uuid.UUID) ([]permission.PermissionDTO, error) {
	var out []permission.PermissionDTO
	for _, id := range r.rolePermIDs[roleID] {
		if p, ok := r.validPerms[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func TestRoleService_SetPermissionsInvalidatesCacheAndEnforcesIsolation(t *testing.T) {
	permID := uuid.New()
	repo := &stubRoleRepo{
		roles: make(map[uuid.UUID]RoleDTO),
		validPerms: map[uuid.UUID]permission.PermissionDTO{
			permID: {ID: permID, Resource: "user", Action: "read", Code: "user:read"},
		},
		rolePermIDs: make(map[uuid.UUID][]uuid.UUID),
	}
	aud := &stubAudit{}
	inv := &stubInvalidator{}
	svc := NewService(repo, aud, inv)

	tenantA := uuid.New()
	tenantB := uuid.New()
	actorID := uuid.New()

	created, err := svc.Create(context.Background(), tenantA, actorID, CreateRoleRequest{
		Name:          "auditor",
		Description:   "Read only",
		PermissionIDs: []uuid.UUID{permID},
	})
	require.NoError(t, err)
	assert.Len(t, created.Permissions, 1)

	// Cross-tenant lookup returns 404
	_, err = svc.GetByID(context.Background(), tenantB, created.ID)
	require.Error(t, err)
	assert.Equal(t, 404, apperror.FromError(err).Status)

	// SetPermissions invalidates tenantA cache and records audit event
	_, err = svc.SetPermissions(context.Background(), tenantA, actorID, created.ID, RolePermissionsRequest{
		PermissionIDs: []uuid.UUID{},
	})
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{tenantA}, inv.invalidated)
	assert.Equal(t, "role_permission.set", aud.events[len(aud.events)-1].Action)
}

type testGrants struct{ db.Querier }

func (testGrants) LockTenantRBAC(context.Context, uuid.UUID) error { return nil }
func (testGrants) CanDelegate(context.Context, db.CanDelegateParams) (*bool, error) {
	ok := true
	return &ok, nil
}
func (testGrants) HasActiveAdmin(context.Context, uuid.UUID) (bool, error) { return true, nil }
