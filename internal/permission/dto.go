package permission

import (
	"time"

	"github.com/google/uuid"

	"go-starter/internal/response"
)

// PermissionDTO represents a resource:action permission in API responses.
type PermissionDTO struct {
	ID          uuid.UUID `json:"id"`
	Resource    string    `json:"resource"`
	Action      string    `json:"action"`
	Code        string    `json:"code"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

// CreatePermissionRequest validates input for creating a new resource:action permission.
type CreatePermissionRequest struct {
	Resource    string `json:"resource" binding:"required,min=2,max=64"`
	Action      string `json:"action" binding:"required,min=2,max=64"`
	Description string `json:"description" binding:"max=255"`
}

// ListPermissionsQuery binds filter and pagination query params for listing permissions.
type ListPermissionsQuery struct {
	Resource string `form:"resource" binding:"omitempty,max=64"`
	Action   string `form:"action" binding:"omitempty,max=64"`
	Search   string `form:"search" binding:"omitempty,max=128"`
	response.PaginationQuery
}

// ListFilter holds normalized repository filter parameters.
type ListFilter struct {
	Resource *string
	Action   *string
	Search   *string
	Limit    int32
	Offset   int32
}
