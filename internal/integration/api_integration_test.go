//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/auth"
	"go-starter/internal/config"
	"go-starter/internal/database"
	"go-starter/internal/db"
	"go-starter/internal/response"
	"go-starter/internal/server"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func setupIntegrationEnv(t *testing.T) (*gin.Engine, *pgxpool.Pool, uuid.UUID) {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://postgres:postgres@localhost:5432/go_starter_test?sslmode=disable"
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err, "connect to TEST_DATABASE_URL")
	t.Cleanup(pool.Close)

	require.NoError(t, pool.Ping(ctx), "ping test database")

	// Reset schema cleanly for deterministic test runs
	_, err = pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`)
	require.NoError(t, err)

	root := repoRoot(t)
	m1, err := os.ReadFile(filepath.Join(root, "db", "migrations", "000001_init.up.sql"))
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(m1))
	require.NoError(t, err)

	m2, err := os.ReadFile(filepath.Join(root, "db", "migrations", "000002_multi_tenant_rbac.up.sql"))
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(m2))
	require.NoError(t, err)

	store := database.NewStore(pool)

	// Seed initial Acme tenant + platform super-admin
	acme, err := store.CreateTenant(ctx, db.CreateTenantParams{
		Name:   "Acme Corporation",
		Code:   "acme",
		Status: "active",
	})
	require.NoError(t, err)

	hash, err := auth.HashPassword("Password@123!", 4)
	require.NoError(t, err)

	platformAdmin, err := store.CreateUser(ctx, db.CreateUserParams{
		Email:           "super@acme.test",
		PasswordHash:    hash,
		FullName:        "Super Admin",
		IsPlatformAdmin: true,
	})
	require.NoError(t, err)

	_, err = store.UpsertTenantUser(ctx, db.UpsertTenantUserParams{
		TenantID: acme.ID,
		UserID:   platformAdmin.ID,
		Status:   "active",
	})
	require.NoError(t, err)

	adminRole, err := store.CreateRole(ctx, db.CreateRoleParams{
		TenantID:    acme.ID,
		Name:        "admin",
		Description: "Full Acme Admin",
		IsSystem:    true,
	})
	require.NoError(t, err)

	perms, err := store.ListPermissions(ctx, db.ListPermissionsParams{LimitCount: 500})
	require.NoError(t, err)
	for _, p := range perms {
		require.NoError(t, store.GrantRolePermission(ctx, db.GrantRolePermissionParams{
			TenantID:     acme.ID,
			RoleID:       adminRole.ID,
			PermissionID: p.ID,
		}))
	}

	require.NoError(t, store.AssignUserRole(ctx, db.AssignUserRoleParams{
		TenantID: acme.ID,
		UserID:   platformAdmin.ID,
		RoleID:   adminRole.ID,
	}))

	cfg := config.Config{
		App:  config.AppConfig{Name: "mt-ums-test", Env: "test", Port: "8080"},
		CORS: config.CORSConfig{AllowedOrigins: "*"},
		Auth: config.AuthConfig{
			JWTSecret:       "integration-test-jwt-secret-32-bytes!",
			JWTIssuer:       "go-starter",
			AccessTokenTTL:  15 * time.Minute,
			RefreshTokenTTL: 24 * time.Hour,
			BcryptCost:      4,
		},
		Cache: config.CacheConfig{
			PermissionTTL:   60 * time.Second,
			TenantStatusTTL: 30 * time.Second,
		},
	}

	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	engine := server.NewRouter(cfg, discardLog, store)
	return engine, pool, acme.ID
}

func doJSON(t *testing.T, engine *gin.Engine, method, path, token string, body any, extraHeaders ...map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		buf = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, hdr := range extraHeaders {
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

func decodeData[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var env struct {
		Data T `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env), "body: %s", rec.Body.String())
	return env.Data
}

func TestMultiTenantUMS_EndToEnd(t *testing.T) {
	engine, _, acmeID := setupIntegrationEnv(t)

	// 1. Health & Readiness
	rec := doJSON(t, engine, http.MethodGet, "/health/ready", "", nil)
	assert.Equal(t, http.StatusOK, rec.Code)

	// 2. Unauthenticated access returns 401
	rec = doJSON(t, engine, http.MethodGet, "/api/v1/users", "", nil)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// 3. Platform admin logs into Acme
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email":       "super@acme.test",
		"password":    "Password@123!",
		"tenant_code": "acme",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	acmeAdminLogin := decodeData[auth.LoginResponse](t, rec)
	acmeToken := acmeAdminLogin.AccessToken
	require.NotEmpty(t, acmeToken)

	// 4. Platform admin creates Tenant B (Globex) with bootstrap admin Bob
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/tenants", acmeToken, map[string]any{
		"name": "Globex Inc",
		"code": "globex",
		"admin_user": map[string]any{
			"email":     "bob@globex.test",
			"full_name": "Bob Globex",
			"password":  "Password@123!",
		},
	})
	require.Equal(t, http.StatusCreated, rec.Code)
	globexTenant := decodeData[map[string]any](t, rec)
	globexID := globexTenant["id"].(string)

	// 5. Bob logs into Globex
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email":       "bob@globex.test",
		"password":    "Password@123!",
		"tenant_code": "globex",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	globexAdminLogin := decodeData[auth.LoginResponse](t, rec)
	globexToken := globexAdminLogin.AccessToken
	bobID := globexAdminLogin.User.ID.String()

	// Non-platform-admin cannot create tenants (403)
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/tenants", globexToken, map[string]any{
		"name": "Unauthorized Co",
		"code": "unauth-co",
	})
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// 6. Fetch permissions catalog and create custom roles in Acme & Globex
	rec = doJSON(t, engine, http.MethodGet, "/api/v1/permissions?page_size=50", acmeToken, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var permResp struct {
		Data []struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		} `json:"data"`
		Meta response.PageMeta `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &permResp))
	permByCode := map[string]string{}
	for _, p := range permResp.Data {
		permByCode[p.Code] = p.ID
	}

	// Create 'manager' role in Acme with user:read, user:create
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/roles", acmeToken, map[string]any{
		"name":        "manager",
		"description": "Manages users",
		"permission_ids": []string{permByCode["user:read"], permByCode["user:create"],
			permByCode["role:assign"], permByCode["permission:assign"], permByCode["role:create"],
			permByCode["user:update"], permByCode["user:delete"]},
	})
	require.Equal(t, http.StatusCreated, rec.Code)
	acmeManagerRole := decodeData[map[string]any](t, rec)
	acmeManagerRoleID := acmeManagerRole["id"].(string)

	// Find Globex 'viewer' role
	rec = doJSON(t, engine, http.MethodGet, "/api/v1/roles?search=viewer", globexToken, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	globexRoles := decodeData[[]map[string]any](t, rec)
	require.Len(t, globexRoles, 1)
	globexViewerRoleID := globexRoles[0]["id"].(string)

	// 7. Create Alice in Acme (with manager role), and link SAME Alice into Globex (with viewer role)
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/users", acmeToken, map[string]any{
		"email":     "alice@example.com",
		"full_name": "Alice MultiTenant",
		"password":  "Password@123!",
		"role_ids":  []string{acmeManagerRoleID},
	})
	require.Equal(t, http.StatusCreated, rec.Code)
	aliceAcme := decodeData[map[string]any](t, rec)
	aliceID := aliceAcme["id"].(string)

	rec = doJSON(t, engine, http.MethodPost, "/api/v1/users", globexToken, map[string]any{
		"email":     "alice@example.com",
		"full_name": "Alice MultiTenant",
		"role_ids":  []string{globexViewerRoleID},
	})
	require.Equal(t, http.StatusCreated, rec.Code)
	aliceGlobex := decodeData[map[string]any](t, rec)
	assert.Equal(t, aliceID, aliceGlobex["id"].(string))

	// Alice logs into Acme -> can create user (201)
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email":       "alice@example.com",
		"password":    "Password@123!",
		"tenant_code": "acme",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	aliceAcmeLogin := decodeData[auth.LoginResponse](t, rec)

	t.Run("delegation and administrator safeguards", func(t *testing.T) {
		rec := doJSON(t, engine, "GET", "/api/v1/roles?search=admin", acmeToken, nil)
		adminRole := decodeData[[]map[string]any](t, rec)[0]["id"].(string)
		admin := "/api/v1/users/" + acmeAdminLogin.User.ID.String()
		alice := "/api/v1/users/" + aliceID
		system := "/api/v1/roles/" + adminRole
		manager := "/api/v1/roles/" + acmeManagerRoleID
		elevated := map[string]any{"role_ids": []string{adminRole}}
		clear := map[string]any{"role_ids": []string{}}
		audit := map[string]any{"permission_ids": []string{permByCode["user:read"], permByCode["audit:read"]}}
		suspend := map[string]string{"status": "suspended"}
		token := aliceAcmeLogin.AccessToken
		for _, tc := range []struct {
			token, method, path string
			body                any
			want                int
		}{
			{token, "POST", alice + "/roles", elevated, 403},
			{token, "PUT", admin + "/roles", elevated, 403},
			{token, "POST", "/api/v1/users", map[string]any{"email": "eve@example.com", "full_name": "Eve", "password": "Password@123!", "role_ids": []string{adminRole}}, 403},
			{token, "POST", "/api/v1/roles", map[string]any{"name": "elevated", "permission_ids": audit["permission_ids"]}, 403},
			{token, "POST", manager + "/permissions", audit, 403},
			{token, "PUT", manager + "/permissions", audit, 403},
			{token, "GET", "/api/v1/audit-logs", nil, 403},
			{token, "PATCH", admin, map[string]string{"password": "Changed@123!"}, 403},
			{token, "DELETE", admin + "/roles/" + adminRole, nil, 409},
			{token, "PUT", admin + "/roles", clear, 409},
			{token, "PATCH", admin, suspend, 409},
			{token, "DELETE", admin, nil, 409},
			{acmeToken, "DELETE", admin + "/roles/" + adminRole, nil, 403},
			{acmeToken, "PUT", admin + "/roles", clear, 403},
			{acmeToken, "PATCH", admin, suspend, 403},
			{acmeToken, "DELETE", admin, nil, 403},
			{acmeToken, "DELETE", system, nil, 403},
			{acmeToken, "PUT", system + "/permissions", audit, 403},
			{acmeToken, "DELETE", system + "/permissions/" + permByCode["role:assign"], nil, 403},
			{acmeToken, "GET", "/api/v1/audit-logs", nil, 200},
			{acmeToken, "POST", alice + "/roles", elevated, 200},
			{acmeToken, "DELETE", alice + "/roles/" + adminRole, nil, 204},
			{token, "GET", "/api/v1/audit-logs", nil, 403},
		} {
			r := doJSON(t, engine, tc.method, tc.path, tc.token, tc.body)
			require.Equal(t, tc.want, r.Code, "%s %s %s", tc.method, tc.path, r.Body.String())
		}
	})

	// Alice lists her tenants -> sees both Acme and Globex
	rec = doJSON(t, engine, http.MethodGet, "/api/v1/auth/tenants", aliceAcmeLogin.AccessToken, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	aliceTenants := decodeData[[]auth.UserTenantDTO](t, rec)
	assert.Len(t, aliceTenants, 2)

	rec = doJSON(t, engine, http.MethodPost, "/api/v1/users", aliceAcmeLogin.AccessToken, map[string]any{
		"email":     "dan@acme.test",
		"full_name": "Dan Acme",
		"password":  "Password@123!",
	})
	assert.Equal(t, http.StatusCreated, rec.Code)

	// Alice logs into Globex -> viewer can list users (200), CANNOT create users (403)
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email":       "alice@example.com",
		"password":    "Password@123!",
		"tenant_code": "globex",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	aliceGlobexLogin := decodeData[auth.LoginResponse](t, rec)

	rec = doJSON(t, engine, http.MethodGet, "/api/v1/users", aliceGlobexLogin.AccessToken, nil)
	assert.Equal(t, http.StatusOK, rec.Code)

	rec = doJSON(t, engine, http.MethodPost, "/api/v1/users", aliceGlobexLogin.AccessToken, map[string]any{
		"email":     "eve@globex.test",
		"full_name": "Eve Globex",
		"password":  "Password@123!",
	})
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Grant user:create to Globex viewer role -> cache is invalidated immediately -> Alice can now create in Globex!
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/roles/"+globexViewerRoleID+"/permissions", globexToken, map[string]any{
		"permission_ids": []string{permByCode["user:create"]},
	})
	require.Equal(t, http.StatusOK, rec.Code)

	rec = doJSON(t, engine, http.MethodPost, "/api/v1/users", aliceGlobexLogin.AccessToken, map[string]any{
		"email":     "eve@globex.test",
		"full_name": "Eve Globex",
		"password":  "Password@123!",
	})
	assert.Equal(t, http.StatusCreated, rec.Code)

	// 8. Cross-tenant isolation: Acme admin accessing Globex resources returns 404 (and ignores X-Tenant-ID)
	crossChecks := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/users/" + bobID, nil},
		{http.MethodPatch, "/api/v1/users/" + bobID, map[string]any{"full_name": "Hacked"}},
		{http.MethodDelete, "/api/v1/users/" + bobID, nil},
		{http.MethodGet, "/api/v1/roles/" + globexViewerRoleID, nil},
		{http.MethodPatch, "/api/v1/roles/" + globexViewerRoleID, map[string]any{"name": "hacked"}},
		{http.MethodDelete, "/api/v1/roles/" + globexViewerRoleID, nil},
		{http.MethodPut, "/api/v1/users/" + aliceID + "/roles", map[string]any{"role_ids": []string{globexViewerRoleID}}},
	}
	for _, tc := range crossChecks {
		rec = doJSON(t, engine, tc.method, tc.path, acmeToken, tc.body, map[string]string{"X-Tenant-ID": globexID})
		assert.Equal(t, http.StatusNotFound, rec.Code, "expected 404 for %s %s", tc.method, tc.path)
	}

	// Non-platform-admin in Globex accessing Acme tenant returns 404
	rec = doJSON(t, engine, http.MethodGet, "/api/v1/tenants/"+acmeID.String(), globexToken, nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	// 9. Soft-delete Alice in Acme: Alice disappears in Acme, stays active in Globex
	rec = doJSON(t, engine, http.MethodDelete, "/api/v1/users/"+aliceID, acmeToken, nil)
	assert.Equal(t, http.StatusNoContent, rec.Code)

	rec = doJSON(t, engine, http.MethodGet, "/api/v1/users/"+aliceID, acmeToken, nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	rec = doJSON(t, engine, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email":       "alice@example.com",
		"password":    "Password@123!",
		"tenant_code": "acme",
	})
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	rec = doJSON(t, engine, http.MethodGet, "/api/v1/users", aliceGlobexLogin.AccessToken, nil)
	assert.Equal(t, http.StatusOK, rec.Code)

	// 10. Tenant suspension blocks login & active tokens immediately
	rec = doJSON(t, engine, http.MethodPatch, "/api/v1/tenants/"+globexID, acmeToken, map[string]any{
		"status": "suspended",
	})
	require.Equal(t, http.StatusOK, rec.Code)

	rec = doJSON(t, engine, http.MethodGet, "/api/v1/users", globexToken, nil)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	rec = doJSON(t, engine, http.MethodPatch, "/api/v1/tenants/"+globexID, acmeToken, map[string]any{
		"status": "active",
	})
	require.Equal(t, http.StatusOK, rec.Code)

	// 11. Refresh token rotation & logout
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/auth/refresh", "", map[string]any{
		"refresh_token": globexAdminLogin.RefreshToken,
	})
	require.Equal(t, http.StatusOK, rec.Code)
	rotated := decodeData[auth.TokenPair](t, rec)
	assert.NotEqual(t, globexAdminLogin.RefreshToken, rotated.RefreshToken)

	// Reusing old refresh token fails with 401 and revokes rotated session
	rec = doJSON(t, engine, http.MethodPost, "/api/v1/auth/refresh", "", map[string]any{
		"refresh_token": globexAdminLogin.RefreshToken,
	})
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	rec = doJSON(t, engine, http.MethodPost, "/api/v1/auth/refresh", "", map[string]any{
		"refresh_token": rotated.RefreshToken,
	})
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// 12. Pagination, filtering & tenant-isolated audit logs
	rec = doJSON(t, engine, http.MethodGet, "/api/v1/users?page=1&page_size=1&search=bob", globexToken, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var usersPage struct {
		Data []map[string]any  `json:"data"`
		Meta response.PageMeta `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &usersPage))
	assert.Len(t, usersPage.Data, 1)
	assert.Equal(t, int64(1), usersPage.Meta.Total)

	rec = doJSON(t, engine, http.MethodGet, "/api/v1/audit-logs?page=1&page_size=50", acmeToken, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var auditPage struct {
		Data []struct {
			TenantID uuid.UUID `json:"tenant_id"`
			Action   string    `json:"action"`
		} `json:"data"`
		Meta response.PageMeta `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &auditPage))
	assert.NotEmpty(t, auditPage.Data)
	for _, entry := range auditPage.Data {
		assert.Equal(t, acmeID, entry.TenantID, "audit log leaked cross-tenant entry")
	}
}

func TestConcurrentAdminRevocation(t *testing.T) {
	engine, pool, tenant := setupIntegrationEnv(t)
	login := func(email string) auth.LoginResponse {
		rec := doJSON(t, engine, "POST", "/api/v1/auth/login", "", map[string]string{"email": email, "password": "Password@123!", "tenant_code": "acme"})
		require.Equal(t, 200, rec.Code)
		return decodeData[auth.LoginResponse](t, rec)
	}
	first := login("super@acme.test")
	rec := doJSON(t, engine, "GET", "/api/v1/roles?search=admin", first.AccessToken, nil)
	roleID := decodeData[[]map[string]any](t, rec)[0]["id"].(string)
	rec = doJSON(t, engine, "POST", "/api/v1/users", first.AccessToken, map[string]any{"email": "second@acme.test", "full_name": "Second Admin", "password": "Password@123!", "role_ids": []string{roleID}})
	require.Equal(t, 201, rec.Code)
	second := login("second@acme.test")
	start := make(chan struct{})
	results := make(chan int, 2)
	revoke := func(actor, target auth.LoginResponse) {
		<-start
		results <- doJSON(t, engine, "DELETE", "/api/v1/users/"+target.User.ID.String()+"/roles/"+roleID, actor.AccessToken, nil).Code
	}
	go revoke(first, second)
	go revoke(second, first)
	close(start)
	// The loser may hit middleware after cache invalidation or the transaction guard.
	codes := []int{<-results, <-results}
	require.Contains(t, codes, 204)
	require.True(t, codes[0] == 403 || codes[0] == 409 || codes[1] == 403 || codes[1] == 409, "responses: %v", codes)
	ok, err := db.New(pool).HasActiveAdmin(context.Background(), tenant)
	require.NoError(t, err)
	require.True(t, ok)
}
