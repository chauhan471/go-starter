package tenant

import (
	"time"

	"github.com/google/uuid"

	"go-starter/internal/response"
)

const (
	StatusActive    = "active"
	StatusSuspended = "suspended"
)

// TenantDTO represents a tenant organization in API responses.
type TenantDTO struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Code      string    `json:"code"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// BootstrapAdminRequest optionally creates or links an initial tenant administrator.
type BootstrapAdminRequest struct {
	Email    string `json:"email" binding:"required,email,max=255"`
	FullName string `json:"full_name" binding:"required,min=2,max=150"`
	Password string `json:"password" binding:"omitempty,min=8,max=72"`
}

// CreateTenantRequest validates payload for creating a new tenant organization.
type CreateTenantRequest struct {
	Name      string                 `json:"name" binding:"required,min=2,max=150"`
	Code      string                 `json:"code" binding:"required,min=3,max=64"`
	Status    string                 `json:"status" binding:"omitempty,oneof=active suspended"`
	AdminUser *BootstrapAdminRequest `json:"admin_user" binding:"omitempty"`
}

// UpdateTenantRequest validates payload for updating a tenant's name or status.
type UpdateTenantRequest struct {
	Name   *string `json:"name" binding:"omitempty,min=2,max=150"`
	Status *string `json:"status" binding:"omitempty,oneof=active suspended"`
}

// ListTenantsQuery binds filter and pagination query params for listing tenants.
type ListTenantsQuery struct {
	Status string `form:"status" binding:"omitempty,oneof=active suspended"`
	Search string `form:"search" binding:"omitempty,max=128"`
	response.PaginationQuery
}

// ListFilter represents normalized repository filter parameters.
type ListFilter struct {
	Status *string
	Search *string
	Limit  int32
	Offset int32
}
