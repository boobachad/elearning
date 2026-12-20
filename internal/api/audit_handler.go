package api

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
)

func (s *Server) ListAuditLogs(ctx context.Context, request ListAuditLogsRequestObject) (ListAuditLogsResponseObject, error) {
	if _, ok := auth.SessionFromContext(ctx); !ok {
		return ListAuditLogs401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	var filter audit.ListFilter
	if request.Params.Outcome != nil {
		filter.Outcome = string(*request.Params.Outcome)
	}
	if request.Params.Operation != nil {
		filter.Operation = *request.Params.Operation
	}
	if request.Params.Q != nil {
		filter.Query = *request.Params.Q
	}
	if request.Params.From != nil {
		t := request.Params.From.UTC()
		filter.From = &t
	}
	if request.Params.To != nil {
		t := request.Params.To.UTC()
		filter.To = &t
	}
	if request.Params.Limit != nil {
		filter.Limit = *request.Params.Limit
	}
	if request.Params.Offset != nil {
		filter.Offset = *request.Params.Offset
	}

	res, err := s.audit.List(ctx, filter)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return ListAuditLogs400JSONResponse(errResp), nil
		}
		return nil, err
	}

	items := make([]AuditLogEntry, 0, len(res.Items))
	for _, item := range res.Items {
		var actorID *openapi_types.UUID
		if item.ActorID != nil {
			uid := openapi_types.UUID(*item.ActorID)
			actorID = &uid
		}
		items = append(items, AuditLogEntry{
			Id:              openapi_types.UUID(item.ID),
			ActorId:         actorID,
			ActorName:       item.ActorName,
			ActorEmail:      item.ActorEmail,
			ActorActiveRole: item.ActorActiveRole,
			Operation:       item.Operation,
			TargetType:      item.TargetType,
			TargetId:        item.TargetID,
			Outcome:         AuditOutcome(item.Outcome),
			Metadata:        item.Metadata,
			RequestId:       item.RequestID,
			CreatedAt:       item.CreatedAt,
		})
	}

	return ListAuditLogs200JSONResponse{
		Items: items,
		Total: int(res.Total),
	}, nil
}

func (s *Server) recordActorAudit(
	ctx context.Context,
	actor auth.SessionPrincipal,
	operation string,
	targetType string,
	targetID string,
	outcome string,
	metadata map[string]any,
) {
	actorID := actor.PersonID
	s.recordAudit(ctx, audit.Entry{
		ActorID:         &actorID,
		ActorName:       actor.Name,
		ActorEmail:      actor.Email,
		ActorActiveRole: string(actor.ActiveRole),
		Operation:       operation,
		TargetType:      targetType,
		TargetID:        targetID,
		Outcome:         outcome,
		Metadata:        metadata,
	})
}

func (s *Server) recordAuditFromContext(
	ctx context.Context,
	operation string,
	targetType string,
	targetID string,
	outcome string,
	metadata map[string]any,
) {
	if actor, ok := auth.SessionFromContext(ctx); ok {
		s.recordActorAudit(ctx, actor, operation, targetType, targetID, outcome, metadata)
		return
	}
	s.recordAudit(ctx, audit.Entry{
		ActorActiveRole: "ANONYMOUS",
		Operation:       operation,
		TargetType:      targetType,
		TargetID:        targetID,
		Outcome:         outcome,
		Metadata:        metadata,
	})
}

func (s *Server) recordAudit(ctx context.Context, entry audit.Entry) {
	if s.audit == nil {
		return
	}
	if _, err := s.audit.Record(ctx, entry); err != nil {
		s.logger.Error("record audit log failed", "operation", entry.Operation, "error", err)
	}
}

func apiUUIDStrings(ids []openapi_types.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, uuid.UUID(id).String())
	}
	return out
}
