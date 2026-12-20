package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
)

type requestIDContextKey struct{}

// WithRequestID returns a derived context carrying requestID for audit correlation.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDContextKey{}, strings.TrimSpace(requestID))
}

func requestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDContextKey{}).(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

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
		requestID = requestIDFromContext(ctx)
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
	return toLogItem(
		row.ID,
		row.ActorID,
		row.ActorName,
		row.ActorEmail,
		row.ActorActiveRole,
		row.Operation,
		row.TargetType,
		row.TargetID,
		row.Outcome,
		row.Metadata,
		row.RequestID,
		row.CreatedAt,
	)
}

// List returns reverse-chronological audit log entries matching filter along with the total count.
func (r *Recorder) List(ctx context.Context, filter ListFilter) (ListResult, error) {
	if r == nil || r.pool == nil {
		return ListResult{}, errors.New("audit recorder pool is nil")
	}

	params, err := buildAuditListParams(filter)
	if err != nil {
		return ListResult{}, err
	}

	rows, err := r.queries.ListAuditLogs(ctx, params)
	if err != nil {
		return ListResult{}, fmt.Errorf("list audit logs: %w", err)
	}

	total := int64(len(rows))
	if params.PageOffset > 0 || len(rows) >= int(params.PageLimit) {
		total, err = r.queries.CountAuditLogs(ctx, db.CountAuditLogsParams{
			Outcome:       params.Outcome,
			OperationLike: params.OperationLike,
			SearchLike:    params.SearchLike,
			FromTs:        params.FromTs,
			ToTs:          params.ToTs,
		})
		if err != nil {
			return ListResult{}, fmt.Errorf("count audit logs: %w", err)
		}
	}

	items := make([]LogItem, 0, len(rows))
	for _, row := range rows {
		item, mapErr := toLogItem(
			row.ID,
			row.ActorID,
			row.ActorName,
			row.ActorEmail,
			row.ActorActiveRole,
			row.Operation,
			row.TargetType,
			row.TargetID,
			row.Outcome,
			row.Metadata,
			row.RequestID,
			row.CreatedAt,
		)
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

func toLogItem(
	rawID pgtype.UUID,
	rawActorID pgtype.UUID,
	actorName string,
	actorEmail string,
	actorActiveRole string,
	operation string,
	targetType string,
	targetID string,
	outcome string,
	rawMetadata []byte,
	requestID string,
	createdAt pgtype.Timestamptz,
) (LogItem, error) {
	id, err := pgutil.UUIDFromPG(rawID)
	if err != nil {
		return LogItem{}, fmt.Errorf("decode audit log id: %w", err)
	}

	var actorID *uuid.UUID
	if rawActorID.Valid {
		parsed := uuid.UUID(rawActorID.Bytes)
		actorID = &parsed
	}

	meta := map[string]any{}
	if len(rawMetadata) > 0 {
		if decErr := json.Unmarshal(rawMetadata, &meta); decErr != nil {
			return LogItem{}, fmt.Errorf("decode audit metadata: %w", decErr)
		}
		if meta == nil {
			meta = map[string]any{}
		}
	}

	return LogItem{
		ID:              id,
		ActorID:         actorID,
		ActorName:       actorName,
		ActorEmail:      actorEmail,
		ActorActiveRole: actorActiveRole,
		Operation:       operation,
		TargetType:      targetType,
		TargetID:        targetID,
		Outcome:         outcome,
		Metadata:        meta,
		RequestID:       requestID,
		CreatedAt:       createdAt.Time.UTC(),
	}, nil
}

func escapeLikePrefix(s string) string {
	return pgutil.EscapeLike(s) + "%"
}

func escapeLikeContains(s string) string {
	return "%" + pgutil.EscapeLike(s) + "%"
}

func buildAuditListParams(filter ListFilter) (db.ListAuditLogsParams, error) {
	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		return db.ListAuditLogsParams{}, badRequestError("from timestamp must not be after to timestamp")
	}

	var outcomeArg *string
	if trimmed := strings.ToUpper(strings.TrimSpace(filter.Outcome)); trimmed != "" && trimmed != OutcomeFilterAll {
		if trimmed != OutcomeSuccess && trimmed != OutcomeFailure {
			return db.ListAuditLogsParams{}, badRequestError("Invalid outcome filter: must be ALL, SUCCESS, or FAILURE")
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
	limit = min(limit, maxListLimit)
	offset := min(max(filter.Offset, 0), math.MaxInt32)

	return db.ListAuditLogsParams{
		Outcome:       outcomeArg,
		OperationLike: opLikeArg,
		SearchLike:    searchArg,
		FromTs:        fromArg,
		ToTs:          toArg,
		PageLimit:     int32(limit),
		PageOffset:    int32(offset),
	}, nil
}
