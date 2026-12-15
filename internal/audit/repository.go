package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"go-starter/internal/database"
	"go-starter/internal/db"
)

// Repository defines persistence operations for audit logs.
type Repository interface {
	Create(ctx context.Context, input RecordInput) (AuditLogDTO, error)
	CreateWithQuerier(ctx context.Context, q db.Querier, input RecordInput) (AuditLogDTO, error)
	List(ctx context.Context, filter ListFilter) ([]AuditLogDTO, int64, error)
}

// PostgresRepository implements Repository using sqlc queries and database.Store.
type PostgresRepository struct {
	store database.Store
}

// NewRepository creates a PostgreSQL-backed audit repository.
func NewRepository(store database.Store) *PostgresRepository {
	return &PostgresRepository{store: store}
}

// Create inserts a new audit log entry using the root database pool.
func (r *PostgresRepository) Create(ctx context.Context, input RecordInput) (AuditLogDTO, error) {
	return r.CreateWithQuerier(ctx, r.store, input)
}

// CreateWithQuerier inserts a new audit log entry using the provided Querier (e.g. inside a tx).
func (r *PostgresRepository) CreateWithQuerier(ctx context.Context, q db.Querier, input RecordInput) (AuditLogDTO, error) {
	metaBytes := []byte("{}")
	if len(input.Metadata) > 0 {
		b, err := json.Marshal(input.Metadata)
		if err != nil {
			return AuditLogDTO{}, fmt.Errorf("marshal audit metadata: %w", err)
		}
		metaBytes = b
	}

	row, err := q.CreateAuditLog(ctx, db.CreateAuditLogParams{
		TenantID:   input.TenantID,
		ActorID:    input.ActorID,
		Action:     input.Action,
		TargetType: input.TargetType,
		TargetID:   input.TargetID,
		Metadata:   metaBytes,
	})
	if err != nil {
		return AuditLogDTO{}, err
	}

	return AuditLogDTO{
		ID:         row.ID,
		TenantID:   row.TenantID,
		ActorID:    row.ActorID,
		Action:     row.Action,
		TargetType: row.TargetType,
		TargetID:   row.TargetID,
		Metadata:   decodeMetadata(row.Metadata),
		CreatedAt:  row.CreatedAt,
	}, nil
}

// List returns paginated audit logs strictly filtered by filter.TenantID.
func (r *PostgresRepository) List(ctx context.Context, filter ListFilter) ([]AuditLogDTO, int64, error) {
	total, err := r.store.CountAuditLogs(ctx, db.CountAuditLogsParams{
		TenantID:   filter.TenantID,
		ActorID:    filter.ActorID,
		Action:     filter.Action,
		TargetType: filter.TargetType,
		TargetID:   filter.TargetID,
		FromTime:   filter.From,
		ToTime:     filter.To,
	})
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.store.ListAuditLogs(ctx, db.ListAuditLogsParams{
		TenantID:    filter.TenantID,
		ActorID:     filter.ActorID,
		Action:      filter.Action,
		TargetType:  filter.TargetType,
		TargetID:    filter.TargetID,
		FromTime:    filter.From,
		ToTime:      filter.To,
		LimitCount:  filter.Limit,
		OffsetCount: filter.Offset,
	})
	if err != nil {
		return nil, 0, err
	}

	items := make([]AuditLogDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, AuditLogDTO{
			ID:         row.ID,
			TenantID:   row.TenantID,
			ActorID:    row.ActorID,
			ActorEmail: row.ActorEmail,
			Action:     row.Action,
			TargetType: row.TargetType,
			TargetID:   row.TargetID,
			Metadata:   decodeMetadata(row.Metadata),
			CreatedAt:  row.CreatedAt,
		})
	}
	return items, total, nil
}

func decodeMetadata(raw []byte) map[string]any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}
