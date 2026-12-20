package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
)

func (s *Server) ListSpecialGroups(ctx context.Context, request ListSpecialGroupsRequestObject) (ListSpecialGroupsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ListSpecialGroups401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	lifecycle := ""
	if request.Params.Lifecycle != nil {
		lifecycle = string(*request.Params.Lifecycle)
	}
	q := ""
	if request.Params.Q != nil {
		q = *request.Params.Q
	}
	offset := 0
	if request.Params.Offset != nil {
		offset = *request.Params.Offset
	}

	res, err := s.academic.ListSpecialGroups(ctx, session, academic.ListSpecialGroupsFilter{
		Lifecycle: lifecycle,
		Query:     q,
		Limit:     request.Params.Limit,
		Offset:    offset,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return ListSpecialGroups400JSONResponse(errResp), nil
		}
		return nil, err
	}

	items := make([]SpecialGroup, 0, len(res.Items))
	for _, g := range res.Items {
		items = append(items, toAPISpecialGroup(g))
	}
	return ListSpecialGroups200JSONResponse{Items: items, TotalCount: res.TotalCount}, nil
}

func (s *Server) CreateSpecialGroup(ctx context.Context, request CreateSpecialGroupRequestObject) (CreateSpecialGroupResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CreateSpecialGroup401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CreateSpecialGroup400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	var effTo *time.Time
	if request.Body.EffectiveTo != nil {
		t := request.Body.EffectiveTo.Time
		effTo = &t
	}

	created, err := s.academic.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          request.Body.Name,
		Description:   request.Body.Description,
		EffectiveFrom: request.Body.EffectiveFrom.Time,
		EffectiveTo:   effTo,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return CreateSpecialGroup400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CreateSpecialGroup403JSONResponse(errResp), nil
		case http.StatusConflict:
			return CreateSpecialGroup409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "special_group.create", "special_group", created.ID.String(), audit.OutcomeSuccess, map[string]any{
		"anchor_id": created.AnchorID,
		"name":      created.Name,
	})
	return CreateSpecialGroup201JSONResponse(toAPISpecialGroup(created)), nil
}

func (s *Server) GetSpecialGroupBySlug(ctx context.Context, request GetSpecialGroupBySlugRequestObject) (GetSpecialGroupBySlugResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetSpecialGroupBySlug401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	detail, err := s.academic.GetSpecialGroupBySlug(ctx, session, request.Slug)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return GetSpecialGroupBySlug403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return GetSpecialGroupBySlug404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	return GetSpecialGroupBySlug200JSONResponse(toAPISpecialGroupDetail(detail)), nil
}

func (s *Server) UpdateSpecialGroup(ctx context.Context, request UpdateSpecialGroupRequestObject) (UpdateSpecialGroupResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return UpdateSpecialGroup401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return UpdateSpecialGroup400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	var effFrom, effTo *time.Time
	if request.Body.EffectiveFrom != nil {
		t := request.Body.EffectiveFrom.Time
		effFrom = &t
	}
	if request.Body.EffectiveTo != nil {
		t := request.Body.EffectiveTo.Time
		effTo = &t
	}

	updated, err := s.academic.UpdateSpecialGroup(ctx, request.Slug, academic.UpdateSpecialGroupInput{
		Name:             request.Body.Name,
		Description:      request.Body.Description,
		ClearDescription: request.Body.ClearDescription != nil && *request.Body.ClearDescription,
		EffectiveFrom:    effFrom,
		EffectiveTo:      effTo,
		ClearEffectiveTo: request.Body.ClearEffectiveTo != nil && *request.Body.ClearEffectiveTo,
		ClearClosedAt:    request.Body.ClearClosedAt != nil && *request.Body.ClearClosedAt,
		CloseNow:         request.Body.CloseNow != nil && *request.Body.CloseNow,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return UpdateSpecialGroup400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return UpdateSpecialGroup403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return UpdateSpecialGroup404JSONResponse(errResp), nil
		case http.StatusConflict:
			return UpdateSpecialGroup409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "special_group.update", "special_group", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"anchor_id": updated.AnchorID,
	})
	return UpdateSpecialGroup200JSONResponse(toAPISpecialGroup(updated)), nil
}

func (s *Server) AddSpecialGroupMembers(ctx context.Context, request AddSpecialGroupMembersRequestObject) (AddSpecialGroupMembersResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return AddSpecialGroupMembers401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return AddSpecialGroupMembers400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	detail, err := s.academic.AddSpecialGroupMembers(ctx, request.Slug, toUUIDSlice(request.Body.PersonIds))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return AddSpecialGroupMembers400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return AddSpecialGroupMembers403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return AddSpecialGroupMembers404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "special_group.members.add", "special_group", detail.ID.String(), audit.OutcomeSuccess, map[string]any{
		"person_ids": apiUUIDStrings(request.Body.PersonIds),
	})
	return AddSpecialGroupMembers200JSONResponse(toAPISpecialGroupDetail(detail)), nil
}

func (s *Server) RemoveSpecialGroupMember(ctx context.Context, request RemoveSpecialGroupMemberRequestObject) (RemoveSpecialGroupMemberResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return RemoveSpecialGroupMember401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	if err := s.academic.RemoveSpecialGroupMember(ctx, request.Slug, uuid.UUID(request.PersonId)); err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return RemoveSpecialGroupMember400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return RemoveSpecialGroupMember403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return RemoveSpecialGroupMember404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "special_group.members.remove", "special_group", request.Slug, audit.OutcomeSuccess, map[string]any{
		"person_id": uuid.UUID(request.PersonId).String(),
	})
	return RemoveSpecialGroupMember200JSONResponse{Status: StatusResponseStatusOk}, nil
}

func (s *Server) PreviewSpecialGroupRosterOverhaul(ctx context.Context, request PreviewSpecialGroupRosterOverhaulRequestObject) (PreviewSpecialGroupRosterOverhaulResponseObject, error) {
	if _, ok := auth.SessionFromContext(ctx); !ok {
		return PreviewSpecialGroupRosterOverhaul401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return PreviewSpecialGroupRosterOverhaul400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	input := toAcademicRosterOverhaulInput(
		request.Body.Adds,
		request.Body.Removes,
		request.Body.Moves,
		request.Body.TargetRosters,
		"",
	)
	preview, err := s.academic.PreviewSpecialGroupRosterOverhaul(ctx, input)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return PreviewSpecialGroupRosterOverhaul400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return PreviewSpecialGroupRosterOverhaul403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return PreviewSpecialGroupRosterOverhaul404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	groups := make([]SpecialGroupRosterGroupDiff, 0, len(preview.Groups))
	for _, g := range preview.Groups {
		groups = append(groups, SpecialGroupRosterGroupDiff{
			SpecialGroupId: openapi_types.UUID(g.SpecialGroupID),
			Name:           g.Name,
			AnchorId:       g.AnchorID,
			Added:          g.Added,
			Removed:        g.Removed,
			MovedIn:        g.MovedIn,
			MovedOut:       g.MovedOut,
			Unchanged:      g.Unchanged,
			FinalCount:     g.FinalCount,
		})
	}
	return PreviewSpecialGroupRosterOverhaul200JSONResponse{
		Revision:  preview.Revision,
		Groups:    groups,
		RowErrors: toAPISpecialGroupRosterRowErrors(preview.RowErrors),
	}, nil
}

func (s *Server) ApplySpecialGroupRosterOverhaul(ctx context.Context, request ApplySpecialGroupRosterOverhaulRequestObject) (ApplySpecialGroupRosterOverhaulResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ApplySpecialGroupRosterOverhaul401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return ApplySpecialGroupRosterOverhaul400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	input := toAcademicRosterOverhaulInput(
		request.Body.Adds,
		request.Body.Removes,
		request.Body.Moves,
		request.Body.TargetRosters,
		request.Body.ExpectedRevision,
	)
	res, err := s.academic.ApplySpecialGroupRosterOverhaul(ctx, input)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		if acErr, isAC := errors.AsType[*academic.RosterValidationError](err); isAC && len(acErr.RowErrors) > 0 {
			details := map[string]any{
				"row_errors": toAPISpecialGroupRosterRowErrors(acErr.RowErrors),
			}
			errResp.Details = &details
		}
		switch status {
		case http.StatusBadRequest:
			return ApplySpecialGroupRosterOverhaul400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return ApplySpecialGroupRosterOverhaul403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return ApplySpecialGroupRosterOverhaul404JSONResponse(errResp), nil
		case http.StatusConflict:
			return ApplySpecialGroupRosterOverhaul409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "special_group.roster_overhaul", "special_group", "bulk", audit.OutcomeSuccess, map[string]any{
		"revision":        res.Revision,
		"applied_adds":    res.AppliedAdds,
		"applied_removes": res.AppliedRemoves,
		"applied_moves":   res.AppliedMoves,
	})
	return ApplySpecialGroupRosterOverhaul200JSONResponse{
		Revision:       res.Revision,
		AppliedAdds:    res.AppliedAdds,
		AppliedRemoves: res.AppliedRemoves,
		AppliedMoves:   res.AppliedMoves,
	}, nil
}

func toAcademicRosterOverhaulInput(
	addsPtr *[]SpecialGroupRosterMemberOp,
	removesPtr *[]SpecialGroupRosterMemberOp,
	movesPtr *[]SpecialGroupRosterMoveOp,
	targetsPtr *[]SpecialGroupTargetRosterInput,
	expectedRevision string,
) academic.SpecialGroupRosterOverhaulInput {
	out := academic.SpecialGroupRosterOverhaulInput{
		ExpectedRevision: expectedRevision,
	}
	if addsPtr != nil {
		out.Adds = make([]academic.SpecialGroupRosterMemberOp, 0, len(*addsPtr))
		for _, op := range *addsPtr {
			out.Adds = append(out.Adds, academic.SpecialGroupRosterMemberOp{
				SpecialGroupID: uuid.UUID(op.SpecialGroupId),
				PersonID:       uuid.UUID(op.PersonId),
			})
		}
	}
	if removesPtr != nil {
		out.Removes = make([]academic.SpecialGroupRosterMemberOp, 0, len(*removesPtr))
		for _, op := range *removesPtr {
			out.Removes = append(out.Removes, academic.SpecialGroupRosterMemberOp{
				SpecialGroupID: uuid.UUID(op.SpecialGroupId),
				PersonID:       uuid.UUID(op.PersonId),
			})
		}
	}
	if movesPtr != nil {
		out.Moves = make([]academic.SpecialGroupRosterMoveOp, 0, len(*movesPtr))
		for _, op := range *movesPtr {
			out.Moves = append(out.Moves, academic.SpecialGroupRosterMoveOp{
				PersonID:           uuid.UUID(op.PersonId),
				FromSpecialGroupID: uuid.UUID(op.FromSpecialGroupId),
				ToSpecialGroupID:   uuid.UUID(op.ToSpecialGroupId),
			})
		}
	}
	if targetsPtr != nil {
		out.TargetRosters = make([]academic.SpecialGroupTargetRosterInput, 0, len(*targetsPtr))
		for _, tr := range *targetsPtr {
			out.TargetRosters = append(out.TargetRosters, academic.SpecialGroupTargetRosterInput{
				SpecialGroupID: uuid.UUID(tr.SpecialGroupId),
				Identifiers:    tr.Identifiers,
			})
		}
	}
	return out
}

func toAPISpecialGroupRosterRowErrors(in []academic.SpecialGroupRosterRowError) []SpecialGroupRosterRowError {
	out := make([]SpecialGroupRosterRowError, 0, len(in))
	for _, re := range in {
		var sgID *openapi_types.UUID
		if re.SpecialGroupID != nil {
			u := openapi_types.UUID(*re.SpecialGroupID)
			sgID = &u
		}
		out = append(out, SpecialGroupRosterRowError{
			SpecialGroupId: sgID,
			Identifier:     re.Identifier,
			RowIndex:       re.RowIndex,
			ErrorCode:      re.ErrorCode,
			ErrorMessage:   re.ErrorMessage,
		})
	}
	return out
}

func (s *Server) AddSpecialGroupInstructors(ctx context.Context, request AddSpecialGroupInstructorsRequestObject) (AddSpecialGroupInstructorsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return AddSpecialGroupInstructors401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return AddSpecialGroupInstructors400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	detail, err := s.academic.AddSpecialGroupInstructors(ctx, request.Slug, toUUIDSlice(request.Body.InstructorIds))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return AddSpecialGroupInstructors400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return AddSpecialGroupInstructors403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return AddSpecialGroupInstructors404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "instructor.group.assign", "special_group", detail.ID.String(), audit.OutcomeSuccess, map[string]any{
		"instructor_ids": apiUUIDStrings(request.Body.InstructorIds),
	})
	return AddSpecialGroupInstructors200JSONResponse(toAPISpecialGroupDetail(detail)), nil
}

func (s *Server) RevokeSpecialGroupInstructor(ctx context.Context, request RevokeSpecialGroupInstructorRequestObject) (RevokeSpecialGroupInstructorResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return RevokeSpecialGroupInstructor401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	if err := s.academic.RevokeSpecialGroupInstructor(ctx, request.Slug, uuid.UUID(request.InstructorId)); err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return RevokeSpecialGroupInstructor400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return RevokeSpecialGroupInstructor403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return RevokeSpecialGroupInstructor404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "instructor.group.revoke", "special_group", request.Slug, audit.OutcomeSuccess, map[string]any{
		"instructor_id": uuid.UUID(request.InstructorId).String(),
	})
	return RevokeSpecialGroupInstructor200JSONResponse{Status: StatusResponseStatusOk}, nil
}

func toAPISpecialGroup(g academic.SpecialGroup) SpecialGroup {
	var effTo *openapi_types.Date
	if g.EffectiveTo != nil {
		d := openapi_types.Date{Time: *g.EffectiveTo}
		effTo = &d
	}
	return SpecialGroup{
		Id:             openapi_types.UUID(g.ID),
		AnchorId:       g.AnchorID,
		Slug:           g.Slug,
		Name:           g.Name,
		Description:    g.Description,
		EffectiveFrom:  openapi_types.Date{Time: g.EffectiveFrom},
		EffectiveTo:    effTo,
		ClosedAt:       g.ClosedAt,
		LifecycleState: GroupLifecycleState(g.LifecycleState),
		CreatedAt:      g.CreatedAt,
		UpdatedAt:      g.UpdatedAt,
	}
}

func toAPISpecialGroupDetail(d academic.SpecialGroupDetail) SpecialGroupDetail {
	base := toAPISpecialGroup(d.SpecialGroup)
	members := make([]SpecialGroupMember, 0, len(d.Members))
	for _, m := range d.Members {
		members = append(members, SpecialGroupMember{
			PersonId:         openapi_types.UUID(m.PersonID),
			Name:             m.Name,
			Email:            openapi_types.Email(m.Email),
			EnrollmentNumber: m.EnrollmentNumber,
			EmployeeId:       m.EmployeeID,
			JoinedAt:         m.JoinedAt,
		})
	}
	return SpecialGroupDetail{
		Id:             base.Id,
		AnchorId:       base.AnchorId,
		Slug:           base.Slug,
		Name:           base.Name,
		Description:    base.Description,
		EffectiveFrom:  base.EffectiveFrom,
		EffectiveTo:    base.EffectiveTo,
		ClosedAt:       base.ClosedAt,
		LifecycleState: base.LifecycleState,
		CreatedAt:      base.CreatedAt,
		UpdatedAt:      base.UpdatedAt,
		Members:        members,
		Instructors:    toAPIAllocatedInstructors(d.Instructors),
	}
}
