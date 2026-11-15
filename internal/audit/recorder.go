package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/boobachad/elearning/internal/db"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Recorder persists and queries append-only audit_logs entries over PostgreSQL.
type Recorder struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

// NewRecorder constructs a concrete audit Recorder backed by PostgreSQL.
func NewRecorder(pool *pgxpool.Pool) *Recorder {
	return &Recorder{
		pool:    pool,
		queries: db.New(pool),
	}
}

// Record appends a single immutable audit log entry with sensitive metadata keys redacted.
func (r *Recorder) Record(ctx context.Context, entry Entry) (LogItem, error) {
	if r == nil || r.pool == nil {
		return LogItem{}, errors.New("audit recorder pool is nil")
	}

	outcome := strings.ToUpper(strings.TrimSpace(entry.Outcome))
	if outcome != OutcomeSuccess && outcome != OutcomeFailure {
		return LogItem{}, badRequestError("Audit outcome must be SUCCESS or FAILURE")
	}

	requestID := strings.TrimSpace(entry.RequestID)
	if requestID == "" {
		requestID = strings.TrimSpace(middleware.GetReqID(ctx))
	}

	redactedMeta := RedactMetadata(entry.Metadata)
	metaBytes, err := json.Marshal(redactedMeta)
	if err != nil {
		return LogItem{}, fmt.Errorf("marshal audit metadata: %w", err)
	}

	var actorPG pgtype.UUID
	if entry.ActorID != nil && *entry.ActorID != uuid.Nil {
		actorPG = pgtype.UUID{Bytes: *entry.ActorID, Valid: true}
	}

	row, err := r.queries.InsertAuditLog(ctx, db.InsertAuditLogParams{
		ActorID:         actorPG,
		ActorName:       strings.TrimSpace(entry.ActorName),
		ActorEmail:      strings.TrimSpace(entry.ActorEmail),
		ActorActiveRole: strings.TrimSpace(entry.ActorActiveRole),
		Operation:       strings.TrimSpace(entry.Operation),
		TargetType:      strings.TrimSpace(entry.TargetType),
		TargetID:        strings.TrimSpace(entry.TargetID),
		Outcome:         outcome,
		Metadata:        metaBytes,
		RequestID:       requestID,
	})
	if err != nil {
		return LogItem{}, fmt.Errorf("insert audit log: %w", err)
	}
	return toLogItem(row)
}

// List returns reverse-chronological audit log entries matching filter along with the total count.
func (r *Recorder) List(ctx context.Context, filter ListFilter) (ListResult, error) {
	if r == nil || r.pool == nil {
		return ListResult{}, errors.New("audit recorder pool is nil")
	}

	var outcomeArg *string
	if trimmed := strings.ToUpper(strings.TrimSpace(filter.Outcome)); trimmed != "" && trimmed != OutcomeFilterAll {
		if trimmed != OutcomeSuccess && trimmed != OutcomeFailure {
			return ListResult{}, badRequestError("Invalid outcome filter: must be ALL, SUCCESS, or FAILURE")
		}
		outcomeArg = &trimmed
	}

	var opLikeArg *string
	if trimmed := strings.ToLower(strings.TrimSpace(filter.Operation)); trimmed != "" {
		pattern := escapeLikePrefix(trimmed)
		opLikeArg = &pattern
	}

	var searchArg *string
	if trimmed := strings.TrimSpace(filter.Query); trimmed != "" {
		pattern := escapeLikeContains(trimmed)
		searchArg = &pattern
	}

	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		return ListResult{}, badRequestError("from timestamp must not be after to timestamp")
	}

	var fromArg, toArg pgtype.Timestamptz
	if filter.From != nil {
		fromArg = pgtype.Timestamptz{Time: filter.From.UTC(), Valid: true}
	}
	if filter.To != nil {
		toArg = pgtype.Timestamptz{Time: filter.To.UTC(), Valid: true}
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > maxListLimit {
		limit = maxListLimit
	}
	offset := max(filter.Offset, 0)

	total, err := r.queries.CountAuditLogs(ctx, db.CountAuditLogsParams{
		Outcome:       outcomeArg,
		OperationLike: opLikeArg,
		SearchLike:    searchArg,
		FromTs:        fromArg,
		ToTs:          toArg,
	})
	if err != nil {
		return ListResult{}, fmt.Errorf("count audit logs: %w", err)
	}

	rows, err := r.queries.ListAuditLogs(ctx, db.ListAuditLogsParams{
		Outcome:       outcomeArg,
		OperationLike: opLikeArg,
		SearchLike:    searchArg,
		FromTs:        fromArg,
		ToTs:          toArg,
		PageLimit:     int32(limit),
		PageOffset:    int32(offset),
	})
	if err != nil {
		return ListResult{}, fmt.Errorf("list audit logs: %w", err)
	}

	items := make([]LogItem, 0, len(rows))
	for _, row := range rows {
		item, mapErr := toLogItem(row)
		if mapErr != nil {
			return ListResult{}, mapErr
		}
		items = append(items, item)
	}

	return ListResult{
		Items: items,
		Total: total,
	}, nil
}

func toLogItem(row db.AuditLog) (LogItem, error) {
	id, err := uuidFromPG(row.ID)
	if err != nil {
		return LogItem{}, fmt.Errorf("decode audit log id: %w", err)
	}

	var actorID *uuid.UUID
	if row.ActorID.Valid {
		parsed := uuid.UUID(row.ActorID.Bytes)
		actorID = &parsed
	}

	meta := map[string]any{}
	if len(row.Metadata) > 0 {
		if decErr := json.Unmarshal(row.Metadata, &meta); decErr != nil {
			return LogItem{}, fmt.Errorf("decode audit metadata: %w", decErr)
		}
		if meta == nil {
			meta = map[string]any{}
		}
	}

	return LogItem{
		ID:              id,
		ActorID:         actorID,
		ActorName:       row.ActorName,
		ActorEmail:      row.ActorEmail,
		ActorActiveRole: row.ActorActiveRole,
		Operation:       row.Operation,
		TargetType:      row.TargetType,
		TargetID:        row.TargetID,
		Outcome:         row.Outcome,
		Metadata:        meta,
		RequestID:       row.RequestID,
		CreatedAt:       row.CreatedAt.Time.UTC(),
	}, nil
}

func uuidFromPG(id pgtype.UUID) (uuid.UUID, error) {
	if !id.Valid {
		return uuid.Nil, errors.New("null uuid")
	}
	return uuid.UUID(id.Bytes), nil
}

func escapeLikePrefix(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(s) + "%"
}

func escapeLikeContains(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(s) + "%"
}
