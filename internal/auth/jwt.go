package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	TokenTypeAccess  = "access"
	TokenTypeRefresh = "refresh"
)

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrExpiredToken = errors.New("token expired")
)

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

// Claims represents the signed JWT payload scoped to a single user and tenant.
type Claims struct {
	Subject         uuid.UUID `json:"sub"`
	TenantID        uuid.UUID `json:"tid"`
	Email           string    `json:"email"`
	IsPlatformAdmin bool      `json:"is_platform_admin,omitempty"`
	TokenType       string    `json:"typ"`
	JWTID           uuid.UUID `json:"jti"`
	Issuer          string    `json:"iss"`
	IssuedAt        int64     `json:"iat"`
	ExpiresAt       int64     `json:"exp"`
}

// TokenPair holds issued access and refresh tokens plus access token TTL in seconds.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
}

// TokenManager signs and verifies HS256 JWT access and refresh tokens.
type TokenManager struct {
	secret     []byte
	issuer     string
	accessTTL  time.Duration
	refreshTTL time.Duration
	nowFn      func() time.Time
}

// NewTokenManager creates a TokenManager configured with secret, issuer, and token lifetimes.
func NewTokenManager(secret, issuer string, accessTTL, refreshTTL time.Duration) *TokenManager {
	return &TokenManager{
		secret:     []byte(secret),
		issuer:     issuer,
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
		nowFn:      time.Now,
	}
}

// AccessTTL returns the configured access token lifetime.
func (m *TokenManager) AccessTTL() time.Duration {
	return m.accessTTL
}

// RefreshTTL returns the configured refresh token lifetime.
func (m *TokenManager) RefreshTTL() time.Duration {
	return m.refreshTTL
}

// GenerateAccessToken signs a tenant-scoped JWT access token.
func (m *TokenManager) GenerateAccessToken(userID, tenantID uuid.UUID, email string, isPlatformAdmin bool) (string, *Claims, error) {
	return m.generate(uuid.New(), userID, tenantID, email, isPlatformAdmin, TokenTypeAccess, m.accessTTL)
}

// GenerateRefreshToken signs a tenant-scoped JWT refresh token with an explicit token ID (jti).
func (m *TokenManager) GenerateRefreshToken(tokenID, userID, tenantID uuid.UUID, email string, isPlatformAdmin bool) (string, *Claims, error) {
	return m.generate(tokenID, userID, tenantID, email, isPlatformAdmin, TokenTypeRefresh, m.refreshTTL)
}

func (m *TokenManager) generate(
	tokenID, userID, tenantID uuid.UUID,
	email string,
	isPlatformAdmin bool,
	tokenType string,
	ttl time.Duration,
) (string, *Claims, error) {
	if len(m.secret) == 0 {
		return "", nil, errors.New("jwt secret is empty")
	}

	now := m.nowFn().UTC()
	claims := &Claims{
		Subject:         userID,
		TenantID:        tenantID,
		Email:           email,
		IsPlatformAdmin: isPlatformAdmin,
		TokenType:       tokenType,
		JWTID:           tokenID,
		Issuer:          m.issuer,
		IssuedAt:        now.Unix(),
		ExpiresAt:       now.Add(ttl).Unix(),
	}

	headerBytes, err := json.Marshal(jwtHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", nil, fmt.Errorf("marshal jwt header: %w", err)
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", nil, fmt.Errorf("marshal jwt claims: %w", err)
	}

	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." +
		base64.RawURLEncoding.EncodeToString(payloadBytes)
	sig := m.sign(signingInput)

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), claims, nil
}

// ParseAndValidate verifies signature, algorithm, expiration, and expected token type.
func (m *TokenManager) ParseAndValidate(tokenStr, expectedType string) (*Claims, error) {
	parts := strings.Split(tokenStr, ".")
	if len(parts) != 3 {
		return nil, ErrInvalidToken
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var hdr jwtHeader
	if err := json.Unmarshal(headerBytes, &hdr); err != nil {
		return nil, ErrInvalidToken
	}
	if hdr.Alg != "HS256" || (hdr.Typ != "" && hdr.Typ != "JWT") {
		return nil, ErrInvalidToken
	}

	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrInvalidToken
	}

	signingInput := parts[0] + "." + parts[1]
	expectedSig := m.sign(signingInput)
	if !hmac.Equal(sig, expectedSig) {
		return nil, ErrInvalidToken
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, ErrInvalidToken
	}

	if claims.Subject == uuid.Nil || claims.TenantID == uuid.Nil || claims.JWTID == uuid.Nil {
		return nil, ErrInvalidToken
	}
	if expectedType != "" && claims.TokenType != expectedType {
		return nil, ErrInvalidToken
	}
	if m.issuer != "" && claims.Issuer != m.issuer {
		return nil, ErrInvalidToken
	}
	if m.nowFn().UTC().Unix() >= claims.ExpiresAt {
		return nil, ErrExpiredToken
	}

	return &claims, nil
}

func (m *TokenManager) sign(input string) []byte {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(input))
	return mac.Sum(nil)
}

// HashToken returns a deterministic SHA-256 hex digest for storing refresh tokens safely.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
