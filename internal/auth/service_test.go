package auth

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

type stubAuditRecorder struct {
	events []audit.RecordInput
}

func (s *stubAuditRecorder) Record(_ context.Context, input audit.RecordInput) error {
	s.events = append(s.events, input)
	return nil
}

func (s *stubAuditRecorder) RecordTx(_ context.Context, _ db.Querier, input audit.RecordInput) error {
	s.events = append(s.events, input)
	return nil
}

type stubAuthRepo struct {
	tenant     db.Tenant
	user       db.User
	membership db.TenantUser
	tokens     map[string]db.RefreshToken
	revokedAll bool
}

func (r *stubAuthRepo) ExecTx(_ context.Context, fn func(db.Querier) error) error { return fn(nil) }
func (r *stubAuthRepo) GetTenantByID(_ context.Context, id uuid.UUID) (db.Tenant, error) {
	if r.tenant.ID == id {
		return r.tenant, nil
	}
	return db.Tenant{}, pgx.ErrNoRows
}
func (r *stubAuthRepo) GetTenantByCode(_ context.Context, code string) (db.Tenant, error) {
	if r.tenant.Code == code {
		return r.tenant, nil
	}
	return db.Tenant{}, pgx.ErrNoRows
}
func (r *stubAuthRepo) GetUserByEmail(_ context.Context, email string) (db.User, error) {
	if r.user.Email == email {
		return r.user, nil
	}
	return db.User{}, pgx.ErrNoRows
}
func (r *stubAuthRepo) GetUserByID(_ context.Context, id uuid.UUID) (db.User, error) {
	if r.user.ID == id {
		return r.user, nil
	}
	return db.User{}, pgx.ErrNoRows
}
func (r *stubAuthRepo) GetMembership(_ context.Context, tid, uid uuid.UUID) (db.TenantUser, error) {
	if r.membership.TenantID == tid && r.membership.UserID == uid {
		return r.membership, nil
	}
	return db.TenantUser{}, pgx.ErrNoRows
}
func (r *stubAuthRepo) ListUserRoles(_ context.Context, _, _ uuid.UUID) ([]db.Role, error) {
	return nil, nil
}
func (r *stubAuthRepo) ListUserTenants(_ context.Context, _ uuid.UUID) ([]db.ListUserTenantsRow, error) {
	return nil, nil
}
func (r *stubAuthRepo) CreateRefreshToken(_ context.Context, _ db.Querier, id, tenantID, userID uuid.UUID, tokenHash string, expiresAt time.Time) (db.RefreshToken, error) {
	rt := db.RefreshToken{
		ID:        id,
		TenantID:  tenantID,
		UserID:    userID,
		TokenHash: tokenHash,
		ExpiresAt: expiresAt,
	}
	r.tokens[tokenHash] = rt
	return rt, nil
}
func (r *stubAuthRepo) GetRefreshTokenByHash(_ context.Context, tokenHash string) (db.RefreshToken, error) {
	rt, ok := r.tokens[tokenHash]
	if !ok {
		return db.RefreshToken{}, pgx.ErrNoRows
	}
	return rt, nil
}
func (r *stubAuthRepo) RevokeRefreshToken(_ context.Context, _ db.Querier, id uuid.UUID, replacedByID *uuid.UUID) (int64, error) {
	now := time.Now()
	for h, rt := range r.tokens {
		if rt.ID == id && rt.RevokedAt == nil {
			rt.RevokedAt = &now
			rt.ReplacedByID = replacedByID
			r.tokens[h] = rt
			return 1, nil
		}
	}
	return 0, nil
}
func (r *stubAuthRepo) RevokeRefreshTokenByHash(_ context.Context, _ db.Querier, tokenHash string) (int64, error) {
	rt, ok := r.tokens[tokenHash]
	if !ok || rt.RevokedAt != nil {
		return 0, nil
	}
	now := time.Now()
	rt.RevokedAt = &now
	r.tokens[tokenHash] = rt
	return 1, nil
}
func (r *stubAuthRepo) RevokeUserTenantRefreshTokens(_ context.Context, _ db.Querier, _, _ uuid.UUID) error {
	r.revokedAll = true
	return nil
}

func TestAuthService_LoginRefreshRotationAndReuseDefense(t *testing.T) {
	hash, err := HashPassword("Password@123!", 4)
	require.NoError(t, err)

	tid := uuid.New()
	uid := uuid.New()
	repo := &stubAuthRepo{
		tenant:     db.Tenant{ID: tid, Name: "Acme", Code: "acme", Status: "active"},
		user:       db.User{ID: uid, Email: "alice@acme.test", PasswordHash: hash, FullName: "Alice"},
		membership: db.TenantUser{TenantID: tid, UserID: uid, Status: "active"},
		tokens:     make(map[string]db.RefreshToken),
	}
	aud := &stubAuditRecorder{}
	mgr := NewTokenManager("secret-key-for-auth-service-tests-32b", "go-starter", 15*time.Minute, 24*time.Hour)
	svc := NewService(repo, mgr, nil, aud)

	// Bad password logs auth.login_failed and returns 401
	_, err = svc.Login(context.Background(), LoginRequest{
		Email:      "alice@acme.test",
		Password:   "wrong",
		TenantCode: "acme",
	}, "127.0.0.1", "test-agent")
	require.Error(t, err)
	assert.Equal(t, 401, apperror.FromError(err).Status)
	require.Len(t, aud.events, 1)
	assert.Equal(t, "auth.login_failed", aud.events[0].Action)

	// Valid login issues tenant-scoped token pair and logs auth.login
	loginRes, err := svc.Login(context.Background(), LoginRequest{
		Email:      "alice@acme.test",
		Password:   "Password@123!",
		TenantCode: "acme",
	}, "127.0.0.1", "test-agent")
	require.NoError(t, err)
	assert.NotEmpty(t, loginRes.AccessToken)
	assert.NotEmpty(t, loginRes.RefreshToken)
	assert.Equal(t, "auth.login", aud.events[1].Action)

	// Refresh rotates token pair
	rotated, err := svc.Refresh(context.Background(), RefreshRequest{
		RefreshToken: loginRes.RefreshToken,
	}, "127.0.0.1", "test-agent")
	require.NoError(t, err)
	assert.NotEqual(t, loginRes.RefreshToken, rotated.RefreshToken)
	assert.Equal(t, "auth.refresh", aud.events[2].Action)

	// Reusing old refresh token triggers reuse defense (revokes all tokens + 401)
	_, err = svc.Refresh(context.Background(), RefreshRequest{
		RefreshToken: loginRes.RefreshToken,
	}, "127.0.0.1", "test-agent")
	require.Error(t, err)
	assert.Equal(t, 401, apperror.FromError(err).Status)
	assert.True(t, repo.revokedAll)

	// Logout revokes current refresh token and logs auth.logout
	err = svc.Logout(context.Background(), LogoutRequest{RefreshToken: rotated.RefreshToken}, &uid, &tid)
	require.NoError(t, err)
	assert.Equal(t, "auth.logout", aud.events[3].Action)
}
