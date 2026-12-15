package user

import (
	"time"

	"github.com/google/uuid"

	"go-starter/internal/response"
)

const (
	StatusActive    = "active"
	StatusSuspended = "suspended"
)

// RoleSummaryDTO represents a role assigned to a user within a tenant.
type RoleSummaryDTO struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	IsSystem    bool      `json:"is_system"`
}

// UserDTO represents a tenant-scoped user membership combined with user identity.
type UserDTO struct {
	ID              uuid.UUID        `json:"id"`
	TenantID        uuid.UUID        `json:"tenant_id"`
	Email           string           `json:"email"`
	FullName        string           `json:"full_name"`
	Status          string           `json:"status"`
	IsPlatformAdmin bool             `json:"is_platform_admin"`
	Roles           []RoleSummaryDTO `json:"roles"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
}

// CreateUserRequest validates input for creating a user or linking an existing user to the tenant.
type CreateUserRequest struct {
	Email    string      `json:"email" binding:"required,email,max=255"`
	FullName string      `json:"full_name" binding:"required,min=2,max=150"`
	Password string      `json:"password" binding:"omitempty,min=8,max=72"`
	Status   string      `json:"status" binding:"omitempty,oneof=active suspended"`
	RoleIDs  []uuid.UUID `json:"role_ids" binding:"omitempty,dive,required"`
}

// UpdateUserRequest validates input for updating a user within the current tenant.
type UpdateUserRequest struct {
	FullName *string `json:"full_name" binding:"omitempty,min=2,max=150"`
	Password *string `json:"password" binding:"omitempty,min=8,max=72"`
	Status   *string `json:"status" binding:"omitempty,oneof=active suspended"`
}

// SetUserRolesRequest replaces a user's roles within the tenant.
type SetUserRolesRequest struct {
	RoleIDs []uuid.UUID `json:"role_ids" binding:"required,dive,required"`
}

// AssignUserRolesRequest adds one or more roles to a user within the tenant.
type AssignUserRolesRequest struct {
	RoleIDs []uuid.UUID `json:"role_ids" binding:"required,min=1,dive,required"`
}

// ListUsersQuery binds filter and pagination query params for listing tenant users.
type ListUsersQuery struct {
	Status string `form:"status" binding:"omitempty,oneof=active suspended"`
	Search string `form:"search" binding:"omitempty,max=128"`
	RoleID string `form:"role_id" binding:"omitempty,uuid"`
	response.PaginationQuery
}

// ListFilter represents normalized repository filter params.
type ListFilter struct {
	TenantID uuid.UUID
	Status   *string
	Search   *string
	RoleID   *uuid.UUID
	Limit    int32
	Offset   int32
}
