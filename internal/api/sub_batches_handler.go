package api

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
)

func (s *Server) ListAcademicGroupSubBatches(ctx context.Context, request ListAcademicGroupSubBatchesRequestObject) (ListAcademicGroupSubBatchesResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ListAcademicGroupSubBatches401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	res, err := s.academic.ListSubBatches(ctx, session, request.Slug)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return ListAcademicGroupSubBatches403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return ListAcademicGroupSubBatches404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	out := make([]AcademicSubBatch, 0, len(res.Items))
	for _, sb := range res.Items {
		out = append(out, toAPIAcademicSubBatch(sb))
	}
	return ListAcademicGroupSubBatches200JSONResponse{
		Items:                  out,
		UnassignedStudentCount: res.UnassignedStudentCount,
	}, nil
}

func (s *Server) CreateAcademicGroupSubBatch(ctx context.Context, request CreateAcademicGroupSubBatchRequestObject) (CreateAcademicGroupSubBatchResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CreateAcademicGroupSubBatch401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CreateAcademicGroupSubBatch400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}
	created, err := s.academic.CreateSubBatch(ctx, request.Slug, request.Body.Name)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return CreateAcademicGroupSubBatch400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CreateAcademicGroupSubBatch403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return CreateAcademicGroupSubBatch404JSONResponse(errResp), nil
		case http.StatusConflict:
			return CreateAcademicGroupSubBatch409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "academic_sub_batch.create", "academic_sub_batch", created.ID.String(), audit.OutcomeSuccess, map[string]any{
		"academic_group_id": created.AcademicGroupID.String(),
		"name":              created.Name,
	})
	return CreateAcademicGroupSubBatch201JSONResponse(toAPIAcademicSubBatch(created)), nil
}

func (s *Server) UpdateAcademicGroupSubBatch(ctx context.Context, request UpdateAcademicGroupSubBatchRequestObject) (UpdateAcademicGroupSubBatchResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return UpdateAcademicGroupSubBatch401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return UpdateAcademicGroupSubBatch400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}
	updated, err := s.academic.UpdateSubBatch(ctx, request.Slug, uuid.UUID(request.SubBatchId), request.Body.Name)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return UpdateAcademicGroupSubBatch400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return UpdateAcademicGroupSubBatch403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return UpdateAcademicGroupSubBatch404JSONResponse(errResp), nil
		case http.StatusConflict:
			return UpdateAcademicGroupSubBatch409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "academic_sub_batch.update", "academic_sub_batch", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"academic_group_id": updated.AcademicGroupID.String(),
		"name":              updated.Name,
	})
	return UpdateAcademicGroupSubBatch200JSONResponse(toAPIAcademicSubBatch(updated)), nil
}

func (s *Server) AssignAcademicGroupSubBatchMemberships(ctx context.Context, request AssignAcademicGroupSubBatchMembershipsRequestObject) (AssignAcademicGroupSubBatchMembershipsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return AssignAcademicGroupSubBatchMemberships401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return AssignAcademicGroupSubBatchMemberships400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}
	assignments := make([]academic.SubBatchAssignmentItem, 0, len(request.Body.Assignments))
	for _, item := range request.Body.Assignments {
		assignments = append(assignments, academic.SubBatchAssignmentItem{
			StudentID:  uuid.UUID(item.StudentId),
			SubBatchID: (*uuid.UUID)(item.SubBatchId),
		})
	}
	res, err := s.academic.AssignSubBatchMemberships(ctx, request.Slug, assignments, request.Body.EffectiveAt)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return AssignAcademicGroupSubBatchMemberships400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return AssignAcademicGroupSubBatchMemberships403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return AssignAcademicGroupSubBatchMemberships404JSONResponse(errResp), nil
		case http.StatusConflict:
			return AssignAcademicGroupSubBatchMemberships409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "academic_sub_batch.assign", "academic_group", request.Slug, audit.OutcomeSuccess, map[string]any{
		"updated_count": res.UpdatedCount,
		"skipped_count": res.SkippedCount,
	})
	return AssignAcademicGroupSubBatchMemberships200JSONResponse{
		UpdatedCount: res.UpdatedCount,
		SkippedCount: res.SkippedCount,
	}, nil
}

func toAPIAcademicSubBatch(sb academic.AcademicSubBatch) AcademicSubBatch {
	return AcademicSubBatch{
		Id:                 openapi_types.UUID(sb.ID),
		AcademicGroupId:    openapi_types.UUID(sb.AcademicGroupID),
		AnchorId:           sb.AnchorID,
		Name:               sb.Name,
		ActiveStudentCount: sb.ActiveStudentCount,
		CreatedAt:          sb.CreatedAt,
		UpdatedAt:          sb.UpdatedAt,
	}
}

func toAPISubBatchRef(ref *academic.SubBatchRef) *SubBatchRef {
	if ref == nil {
		return nil
	}
	return &SubBatchRef{
		Id:   openapi_types.UUID(ref.ID),
		Name: ref.Name,
	}
}
