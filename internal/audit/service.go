package audit

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"go-starter/internal/apperror"
	"go-starter/internal/db"
	"go-starter/internal/response"
)

// Recorder records audit events both standalone and inside SQL transactions.
type Recorder interface {
	Record(ctx context.Context, input RecordInput) error
	RecordTx(ctx context.Context, q db.Querier, input RecordInput) error
}

// Service exposes audit logging and tenant-scoped audit log querying.
type Service interface {
	Recorder
	List(ctx context.Context, tenantID uuid.UUID, query ListQuery) ([]AuditLogDTO, response.PageMeta, error)
}

type service struct {
	repo Repository
}

// NewService constructs an audit Service.
func NewService(repo Repository) Service {
	return &service{repo: repo}
}

func (s *service) Record(ctx context.Context, input RecordInput) error {
	_, err := s.repo.Create(ctx, input)
	return err
}

func (s *service) RecordTx(ctx context.Context, q db.Querier, input RecordInput) error {
	_, err := s.repo.CreateWithQuerier(ctx, q, input)
	return err
}

func (s *service) List(ctx context.Context, tenantID uuid.UUID, query ListQuery) ([]AuditLogDTO, response.PageMeta, error) {
	page, pageSize, limit, offset := query.Normalize()
	filter := ListFilter{
		TenantID: tenantID,
		Limit:    limit,
		Offset:   offset,
	}

	if strings.TrimSpace(query.ActorID) != "" {
		id, err := uuid.Parse(strings.TrimSpace(query.ActorID))
		if err != nil {
			return nil, response.PageMeta{}, apperror.BadRequest("actor_id must be a valid UUID")
		}
		filter.ActorID = &id
	}
	if v := strings.TrimSpace(query.Action); v != "" {
		filter.Action = &v
	}
	if v := strings.TrimSpace(query.TargetType); v != "" {
		filter.TargetType = &v
	}
	if v := strings.TrimSpace(query.TargetID); v != "" {
		filter.TargetID = &v
	}
	if v := strings.TrimSpace(query.From); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return nil, response.PageMeta{}, apperror.BadRequest("from must be an RFC3339 timestamp")
		}
		filter.From = &t
	}
	if v := strings.TrimSpace(query.To); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return nil, response.PageMeta{}, apperror.BadRequest("to must be an RFC3339 timestamp")
		}
		filter.To = &t
	}

	items, total, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, response.PageMeta{}, err
	}

	return items, response.NewPageMeta(page, pageSize, total), nil
}
