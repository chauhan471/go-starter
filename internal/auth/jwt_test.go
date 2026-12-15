package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("Sup3rS3cret!", 4)
	require.NoError(t, err)
	assert.NotEqual(t, "Sup3rS3cret!", hash)

	require.NoError(t, VerifyPassword(hash, "Sup3rS3cret!"))
	require.Error(t, VerifyPassword(hash, "wrong-password"))
}

func TestTokenManager_AccessAndRefresh(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	mgr := NewTokenManager("super-secret-signing-key-32bytes!", "go-starter", 15*time.Minute, 24*time.Hour)
	mgr.nowFn = func() time.Time { return now }

	userID := uuid.New()
	tenantID := uuid.New()

	accessTok, accessClaims, err := mgr.GenerateAccessToken(userID, tenantID, "alice@example.com", true)
	require.NoError(t, err)
	assert.Equal(t, TokenTypeAccess, accessClaims.TokenType)
	assert.Equal(t, tenantID, accessClaims.TenantID)
	assert.True(t, accessClaims.IsPlatformAdmin)

	parsed, err := mgr.ParseAndValidate(accessTok, TokenTypeAccess)
	require.NoError(t, err)
	assert.Equal(t, userID, parsed.Subject)
	assert.Equal(t, tenantID, parsed.TenantID)
	assert.Equal(t, "alice@example.com", parsed.Email)
	assert.True(t, parsed.IsPlatformAdmin)

	// Refresh token must not validate as access token
	refreshID := uuid.New()
	refreshTok, _, err := mgr.GenerateRefreshToken(refreshID, userID, tenantID, "alice@example.com", false)
	require.NoError(t, err)
	_, err = mgr.ParseAndValidate(refreshTok, TokenTypeAccess)
	assert.ErrorIs(t, err, ErrInvalidToken)

	parsedRefresh, err := mgr.ParseAndValidate(refreshTok, TokenTypeRefresh)
	require.NoError(t, err)
	assert.Equal(t, refreshID, parsedRefresh.JWTID)

	// Tampered token fails verification
	_, err = mgr.ParseAndValidate(accessTok+"tamper", TokenTypeAccess)
	assert.ErrorIs(t, err, ErrInvalidToken)

	// Wrong secret fails verification
	otherMgr := NewTokenManager("different-secret-key-32-bytes-long", "go-starter", 15*time.Minute, 24*time.Hour)
	otherMgr.nowFn = func() time.Time { return now }
	_, err = otherMgr.ParseAndValidate(accessTok, TokenTypeAccess)
	assert.ErrorIs(t, err, ErrInvalidToken)

	// Expired token returns ErrExpiredToken
	mgr.nowFn = func() time.Time { return now.Add(16 * time.Minute) }
	_, err = mgr.ParseAndValidate(accessTok, TokenTypeAccess)
	assert.ErrorIs(t, err, ErrExpiredToken)
}

func TestHashToken(t *testing.T) {
	h1 := HashToken("token-abc")
	h2 := HashToken("token-abc")
	h3 := HashToken("token-xyz")
	assert.Len(t, h1, 64)
	assert.Equal(t, h1, h2)
	assert.NotEqual(t, h1, h3)
}
