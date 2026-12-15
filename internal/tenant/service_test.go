package tenant

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/apperror"
	"go-starter/internal/audit"
	"go-starter/internal/db"
	"go-starter/internal/middleware"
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

type stubRepo struct {
	tenants map[uuid.UUID]TenantDTO
}

func newStubRepo() *stubRepo {
	return &stubRepo{tenants: make(map[uuid.UUID]TenantDTO)}
}

func (r *stubRepo) ExecTx(_ context.Context, fn func(db.Querier) error) error {
	return fn(nil)
}

func (r *stubRepo) Create(_ context.Context, _ db.Querier, name, code, status string) (TenantDTO, error) {
	t := TenantDTO{
		ID:        uuid.New(),
		Name:      name,
		Code:      code,
		Status:    status,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	r.tenants[t.ID] = t
	return t, nil
}

func (r *stubRepo) GetByID(_ context.Context, id uuid.UUID) (TenantDTO, error) {
	t, ok := r.tenants[id]
	if !ok {
		return TenantDTO{}, apperror.NotFound("tenant not found")
	}
	return t, nil
}

func (r *stubRepo) GetByCode(_ context.Context, code string) (TenantDTO, error) {
	for _, t := range r.tenants {
		if t.Code == code {
			return t, nil
		}
	}
	return TenantDTO{}, apperror.NotFound("tenant not found")
}

func (r *stubRepo) GetStatusByID(ctx context.Context, id uuid.UUID) (string, error) {
	t, err := r.GetByID(ctx, id)
	if err != nil {
		return "", err
	}
	return t.Status, nil
}

func (r *stubRepo) List(_ context.Context, _ ListFilter) ([]TenantDTO, int64, error) {
	out := make([]TenantDTO, 0, len(r.tenants))
	for _, t := range r.tenants {
		out = append(out, t)
	}
	return out, int64(len(out)), nil
}

func (r *stubRepo) Update(_ context.Context, _ db.Querier, id uuid.UUID, name, status *string) (TenantDTO, error) {
	t, ok := r.tenants[id]
	if !ok {
		return TenantDTO{}, apperror.NotFound("tenant not found")
	}
	if name != nil {
		t.Name = *name
	}
	if status != nil {
		t.Status = *status
	}
	r.tenants[id] = t
	return t, nil
}

func (r *stubRepo) SeedDefaultRoles(_ context.Context, _ db.Querier, _ uuid.UUID) (uuid.UUID, error) {
	return uuid.New(), nil
}

func TestTenantService_CreateAndCrossTenantIsolation(t *testing.T) {
	repo := newStubRepo()
	aud := &stubAudit{}
	statusCache := middleware.NewTenantStatusCache(time.Minute, repo.GetStatusByID)
	svc := NewService(repo, aud, statusCache, 4)

	platformAdmin := middleware.AuthContext{
		UserID:          uuid.New(),
		TenantID:        uuid.New(),
		IsPlatformAdmin: true,
	}

	// Reject invalid code
	_, err := svc.Create(context.Background(), platformAdmin, CreateTenantRequest{
		Name: "Bad Code Co",
		Code: "Invalid Code!",
	})
	require.Error(t, err)
	assert.Equal(t, 400, apperror.FromError(err).Status)

	// Create valid tenant
	tenantB, err := svc.Create(context.Background(), platformAdmin, CreateTenantRequest{
		Name: "Globex Corp",
		Code: "Globex-Co",
	})
	require.NoError(t, err)
	assert.Equal(t, "globex-co", tenantB.Code)
	assert.Equal(t, StatusActive, tenantB.Status)
	require.Len(t, aud.events, 1)
	assert.Equal(t, "tenant.create", aud.events[0].Action)

	// Non-platform-admin from Tenant A accessing Tenant B returns 404
	tenantAUser := middleware.AuthContext{
		UserID:          uuid.New(),
		TenantID:        uuid.New(),
		IsPlatformAdmin: false,
	}
	_, err = svc.GetByID(context.Background(), tenantAUser, tenantB.ID)
	require.Error(t, err)
	assert.Equal(t, 404, apperror.FromError(err).Status)

	suspended := StatusSuspended
	_, err = svc.Update(context.Background(), tenantAUser, tenantB.ID, UpdateTenantRequest{Status: &suspended})
	require.Error(t, err)
	assert.Equal(t, 404, apperror.FromError(err).Status)

	// Platform admin suspends Tenant B and cache is updated/invalidated
	ts, err := statusCache.CheckTenantStatus(context.Background(), tenantB.ID)
	require.NoError(t, err)
	assert.True(t, ts.Active)

	updated, err := svc.Update(context.Background(), platformAdmin, tenantB.ID, UpdateTenantRequest{Status: &suspended})
	require.NoError(t, err)
	assert.Equal(t, StatusSuspended, updated.Status)

	ts, err = statusCache.CheckTenantStatus(context.Background(), tenantB.ID)
	require.NoError(t, err)
	assert.False(t, ts.Active)
}
