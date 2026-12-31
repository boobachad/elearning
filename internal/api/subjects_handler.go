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

func (s *Server) ListSubjects(ctx context.Context, request ListSubjectsRequestObject) (ListSubjectsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ListSubjects401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	q := ""
	if request.Params.Q != nil {
		q = *request.Params.Q
	}
	var groupID *uuid.UUID
	if request.Params.AcademicGroupId != nil {
		id := uuid.UUID(*request.Params.AcademicGroupId)
		groupID = &id
	}
	includeGroupIDs := request.Params.IncludeGroupIds != nil && *request.Params.IncludeGroupIds
	forSessionStart := request.Params.ForSessionStart != nil && *request.Params.ForSessionStart
	offset := 0
	if request.Params.Offset != nil {
		offset = *request.Params.Offset
	}

	res, err := s.academic.ListSubjects(ctx, session, academic.ListSubjectsFilter{
		Query:           q,
		AcademicGroupID: groupID,
		IncludeGroupIDs: includeGroupIDs,
		ForSessionStart: forSessionStart,
		Limit:           request.Params.Limit,
		Offset:          offset,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return ListSubjects400JSONResponse(errResp), nil
		}
		return nil, err
	}

	items := make([]Subject, 0, len(res.Items))
	for _, subj := range res.Items {
		items = append(items, toAPISubject(subj))
	}
	return ListSubjects200JSONResponse{Items: items, TotalCount: res.TotalCount}, nil
}

func (s *Server) CreateSubject(ctx context.Context, request CreateSubjectRequestObject) (CreateSubjectResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CreateSubject401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CreateSubject400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	created, err := s.academic.CreateSubject(ctx, request.Body.SubjectCode, request.Body.Name)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return CreateSubject400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CreateSubject403JSONResponse(errResp), nil
		case http.StatusConflict:
			return CreateSubject409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "subject.create", "subject", created.ID.String(), audit.OutcomeSuccess, map[string]any{
		"subject_code": created.SubjectCode,
	})
	return CreateSubject201JSONResponse(toAPISubject(created)), nil
}

func (s *Server) UpdateSubject(ctx context.Context, request UpdateSubjectRequestObject) (UpdateSubjectResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return UpdateSubject401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return UpdateSubject400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	updated, err := s.academic.UpdateSubject(ctx, uuid.UUID(request.Id), request.Body.SubjectCode, request.Body.Name)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return UpdateSubject400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return UpdateSubject403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return UpdateSubject404JSONResponse(errResp), nil
		case http.StatusConflict:
			return UpdateSubject409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "subject.update", "subject", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"subject_code": updated.SubjectCode,
	})
	return UpdateSubject200JSONResponse(toAPISubject(updated)), nil
}

func (s *Server) BulkMapSubjectsToGroups(ctx context.Context, request BulkMapSubjectsToGroupsRequestObject) (BulkMapSubjectsToGroupsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return BulkMapSubjectsToGroups401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return BulkMapSubjectsToGroups400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	res, err := s.academic.BulkMapSubjectsToGroups(ctx, toUUIDSlice(request.Body.SubjectIds), toUUIDSlice(request.Body.AcademicGroupIds))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return BulkMapSubjectsToGroups400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return BulkMapSubjectsToGroups403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return BulkMapSubjectsToGroups404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "subject.bulk_context_assignment.add", "subject", "bulk", audit.OutcomeSuccess, map[string]any{
		"subject_ids":        apiUUIDStrings(request.Body.SubjectIds),
		"academic_group_ids": apiUUIDStrings(request.Body.AcademicGroupIds),
		"newly_mapped_count": res.NewlyMappedCount,
		"total_pairs":        res.TotalPairs,
	})

	return BulkMapSubjectsToGroups200JSONResponse{
		NewlyMappedCount: res.NewlyMappedCount,
		TotalPairs:       res.TotalPairs,
	}, nil
}

func toAPISubject(s academic.Subject) Subject {
	out := Subject{
		Id:               openapi_types.UUID(s.ID),
		SubjectCode:      s.SubjectCode,
		Name:             s.Name,
		MappedGroupCount: s.MappedGroupCount,
		CreatedAt:        s.CreatedAt,
		UpdatedAt:        s.UpdatedAt,
	}
	if s.AcademicGroupIDs != nil {
		ids := toAPIUUIDSlice(s.AcademicGroupIDs)
		out.AcademicGroupIds = &ids
	}
	return out
}
