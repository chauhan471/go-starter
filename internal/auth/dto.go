package auth

import (
	"time"

	"github.com/google/uuid"
)

// LoginRequest validates email/password login scoped to a single tenant.
type LoginRequest struct {
	Email      string `json:"email" binding:"required,email,max=255"`
	Password   string `json:"password" binding:"required,min=1,max=72"`
	TenantCode string `json:"tenant_code" binding:"omitempty,max=64"`
	TenantID   string `json:"tenant_id" binding:"omitempty,uuid"`
}

// RefreshRequest validates a refresh token rotation request.
type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

// LogoutRequest validates a refresh token revocation request.
type LogoutRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

// UserSummary represents authenticated user identity fields.
type UserSummary struct {
	ID              uuid.UUID `json:"id"`
	Email           string    `json:"email"`
	FullName        string    `json:"full_name"`
	Status          string    `json:"status"`
	IsPlatformAdmin bool      `json:"is_platform_admin"`
}

// TenantSummary represents the active tenant context of a token.
type TenantSummary struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Code   string    `json:"code"`
	Status string    `json:"status"`
}

// RoleSummary represents an assigned role in the current tenant.
type RoleSummary struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
}

// LoginResponse is returned after successful login.
type LoginResponse struct {
	TokenPair
	User   UserSummary   `json:"user"`
	Tenant TenantSummary `json:"tenant"`
}

// MeResponse returns the authenticated user's profile, tenant, roles, and effective permissions.
type MeResponse struct {
	User        UserSummary   `json:"user"`
	Tenant      TenantSummary `json:"tenant"`
	Roles       []RoleSummary `json:"roles"`
	Permissions []string      `json:"permissions"`
}

// UserTenantDTO represents a tenant membership belonging to the authenticated user.
type UserTenantDTO struct {
	ID               uuid.UUID `json:"id"`
	Name             string    `json:"name"`
	Code             string    `json:"code"`
	TenantStatus     string    `json:"tenant_status"`
	MembershipStatus string    `json:"membership_status"`
	JoinedAt         time.Time `json:"joined_at"`
}
