package role

import (
	"time"

	"github.com/google/uuid"

	"go-starter/internal/permission"
	"go-starter/internal/response"
)

// RoleDTO represents a tenant-specific role and its mapped permissions.
type RoleDTO struct {
	ID          uuid.UUID                  `json:"id"`
	TenantID    uuid.UUID                  `json:"tenant_id"`
	Name        string                     `json:"name"`
	Description string                     `json:"description"`
	IsSystem    bool                       `json:"is_system"`
	Permissions []permission.PermissionDTO `json:"permissions,omitempty"`
	CreatedAt   time.Time                  `json:"created_at"`
	UpdatedAt   time.Time                  `json:"updated_at"`
}

// CreateRoleRequest validates input for creating a tenant-specific role.
type CreateRoleRequest struct {
	Name          string      `json:"name" binding:"required,min=2,max=100"`
	Description   string      `json:"description" binding:"max=500"`
	PermissionIDs []uuid.UUID `json:"permission_ids" binding:"omitempty,dive,required"`
}

// UpdateRoleRequest validates input for updating a tenant-specific role.
type UpdateRoleRequest struct {
	Name        *string `json:"name" binding:"omitempty,min=2,max=100"`
	Description *string `json:"description" binding:"omitempty,max=500"`
}

// RolePermissionsRequest validates a set or grant list of permission IDs.
type RolePermissionsRequest struct {
	PermissionIDs []uuid.UUID `json:"permission_ids" binding:"required,dive,required"`
}

// ListRolesQuery binds filter and pagination query params for listing tenant roles.
type ListRolesQuery struct {
	Search string `form:"search" binding:"omitempty,max=128"`
	response.PaginationQuery
}

// ListFilter holds normalized repository filter params.
type ListFilter struct {
	TenantID uuid.UUID
	Search   *string
	Limit    int32
	Offset   int32
}
