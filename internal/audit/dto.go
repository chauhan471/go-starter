package audit

import (
	"time"

	"github.com/google/uuid"

	"go-starter/internal/response"
)

// RecordInput defines the fields required to append an immutable audit log entry.
type RecordInput struct {
	TenantID   *uuid.UUID
	ActorID    *uuid.UUID
	Action     string
	TargetType string
	TargetID   string
	Metadata   map[string]any
}

// ListQuery binds query parameters for filtering and paginating tenant audit logs.
type ListQuery struct {
	ActorID    string `form:"actor_id" binding:"omitempty,uuid"`
	Action     string `form:"action" binding:"omitempty,max=100"`
	TargetType string `form:"target_type" binding:"omitempty,max=64"`
	TargetID   string `form:"target_id" binding:"omitempty,max=128"`
	From       string `form:"from"`
	To         string `form:"to"`
	response.PaginationQuery
}

// ListFilter represents parsed repository filter criteria for listing audit logs.
type ListFilter struct {
	TenantID   uuid.UUID
	ActorID    *uuid.UUID
	Action     *string
	TargetType *string
	TargetID   *string
	From       *time.Time
	To         *time.Time
	Limit      int32
	Offset     int32
}

// AuditLogDTO is the API representation of an audit log entry.
type AuditLogDTO struct {
	ID         uuid.UUID      `json:"id"`
	TenantID   *uuid.UUID     `json:"tenant_id,omitempty"`
	ActorID    *uuid.UUID     `json:"actor_id,omitempty"`
	ActorEmail string         `json:"actor_email,omitempty"`
	Action     string         `json:"action"`
	TargetType string         `json:"target_type"`
	TargetID   string         `json:"target_id"`
	Metadata   map[string]any `json:"metadata"`
	CreatedAt  time.Time      `json:"created_at"`
}
