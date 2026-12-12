package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

func (s *Server) GetAcademicHierarchy(ctx context.Context, _ GetAcademicHierarchyRequestObject) (GetAcademicHierarchyResponseObject, error) {
	if _, ok := auth.SessionFromContext(ctx); !ok {
		return GetAcademicHierarchy401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	cfg, err := s.academic.GetHierarchy(ctx)
	if err != nil {
		return nil, err
	}
	return GetAcademicHierarchy200JSONResponse(toAPIAcademicHierarchyResponse(cfg)), nil
}

func (s *Server) PutAcademicHierarchy(ctx context.Context, request PutAcademicHierarchyRequestObject) (PutAcademicHierarchyResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return PutAcademicHierarchy401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return PutAcademicHierarchy400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	inputs := make([]academic.HierarchyLevelInput, 0, len(request.Body.Levels))
	for _, lvl := range request.Body.Levels {
		tierRole := ""
		if lvl.TierRole != nil {
			tierRole = string(*lvl.TierRole)
		}
		inputs = append(inputs, academic.HierarchyLevelInput{
			Position:   lvl.Position,
			Key:        lvl.Key,
			Label:      lvl.Label,
			IsRequired: lvl.IsRequired,
			TierRole:   tierRole,
		})
	}

	cfg, err := s.academic.PutHierarchy(ctx, inputs)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return PutAcademicHierarchy400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return PutAcademicHierarchy403JSONResponse(errResp), nil
		case http.StatusConflict:
			return PutAcademicHierarchy409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "academic_hierarchy.manage", "academic_hierarchy", "global", audit.OutcomeSuccess, map[string]any{
		"level_count": len(cfg.Levels),
	})
	return PutAcademicHierarchy200JSONResponse(toAPIAcademicHierarchyResponse(cfg)), nil
}

func (s *Server) ListAcademicGroups(ctx context.Context, request ListAcademicGroupsRequestObject) (ListAcademicGroupsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ListAcademicGroups401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	tierFilters, err := extractTierFilters(ctx, request.Params.Tier)
	if err != nil {
		return ListAcademicGroups400JSONResponse{Code: academic.ErrCodeBadRequest, Message: err.Error()}, nil
	}

	lifecycle := ""
	if request.Params.Lifecycle != nil {
		lifecycle = string(*request.Params.Lifecycle)
	}
	q := ""
	if request.Params.Q != nil {
		q = *request.Params.Q
	}
	limit := 200
	if request.Params.Limit != nil {
		if *request.Params.Limit < 1 || *request.Params.Limit > 500 {
			return ListAcademicGroups400JSONResponse{Code: academic.ErrCodeBadRequest, Message: "limit must be between 1 and 500"}, nil
		}
		limit = *request.Params.Limit
	}
	offset := 0
	if request.Params.Offset != nil {
		if *request.Params.Offset < 0 {
			return ListAcademicGroups400JSONResponse{Code: academic.ErrCodeBadRequest, Message: "offset must be >= 0"}, nil
		}
		offset = *request.Params.Offset
	}

	res, err := s.academic.ListAcademicGroups(ctx, session, academic.ListAcademicGroupsFilter{
		Tiers:             tierFilters,
		Lifecycle:         lifecycle,
		HasActiveStudents: request.Params.HasActiveStudents,
		Query:             q,
		Limit:             limit,
		Offset:            offset,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return ListAcademicGroups400JSONResponse(errResp), nil
		}
		return nil, err
	}

	items := make([]AcademicGroup, 0, len(res.Items))
	for _, g := range res.Items {
		items = append(items, toAPIAcademicGroup(g))
	}
	return ListAcademicGroups200JSONResponse{Items: items, TotalCount: res.TotalCount}, nil
}

func (s *Server) ResolveAcademicGroups(ctx context.Context, request ResolveAcademicGroupsRequestObject) (ResolveAcademicGroupsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ResolveAcademicGroups401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return ResolveAcademicGroups400JSONResponse{Code: academic.ErrCodeBadRequest, Message: "Request body is required"}, nil
	}

	res, err := s.academic.ResolveAcademicGroupsByIDs(ctx, session, toUUIDSlice(request.Body.AcademicGroupIds))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return ResolveAcademicGroups400JSONResponse(errResp), nil
		}
		return nil, err
	}

	items := make([]AcademicGroup, 0, len(res.Items))
	for _, g := range res.Items {
		items = append(items, toAPIAcademicGroup(g))
	}
	return ResolveAcademicGroups200JSONResponse{
		Items:      items,
		MissingIds: toAPIUUIDSlice(res.MissingIDs),
	}, nil
}

func (s *Server) CreateAcademicGroup(ctx context.Context, request CreateAcademicGroupRequestObject) (CreateAcademicGroupResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CreateAcademicGroup401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CreateAcademicGroup400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	var effTo *time.Time
	if request.Body.EffectiveTo != nil {
		t := request.Body.EffectiveTo.Time
		effTo = &t
	}

	created, err := s.academic.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string(request.Body.Tiers),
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
			return CreateAcademicGroup400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CreateAcademicGroup403JSONResponse(errResp), nil
		case http.StatusConflict:
			return CreateAcademicGroup409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "academic_group.create", "academic_group", created.ID.String(), audit.OutcomeSuccess, map[string]any{
		"anchor_id":     created.AnchorID,
		"canonical_key": created.CanonicalKey,
	})
	return CreateAcademicGroup201JSONResponse(toAPIAcademicGroup(created)), nil
}

func (s *Server) BatchCreateAcademicGroups(ctx context.Context, request BatchCreateAcademicGroupsRequestObject) (BatchCreateAcademicGroupsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return BatchCreateAcademicGroups401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return BatchCreateAcademicGroups400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	var effTo *time.Time
	if request.Body.EffectiveTo != nil {
		t := request.Body.EffectiveTo.Time
		effTo = &t
	}

	res, err := s.academic.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers:    map[string]*string(request.Body.FixedTiers),
		VaryingTiers:  request.Body.VaryingTiers,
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
			return BatchCreateAcademicGroups400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return BatchCreateAcademicGroups403JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	createdAPI := make([]AcademicGroup, 0, len(res.Created))
	for _, g := range res.Created {
		createdAPI = append(createdAPI, toAPIAcademicGroup(g))
	}
	existingAPI := make([]AcademicGroup, 0, len(res.Existing))
	for _, g := range res.Existing {
		existingAPI = append(existingAPI, toAPIAcademicGroup(g))
	}

	s.recordActorAudit(ctx, session, "academic_group.batch_create", "academic_group", "batch", audit.OutcomeSuccess, map[string]any{
		"total_combinations": res.TotalCombinations,
		"created_count":      len(res.Created),
		"existing_count":     len(res.Existing),
	})

	return BatchCreateAcademicGroups200JSONResponse{
		Created:           createdAPI,
		Existing:          existingAPI,
		TotalCombinations: res.TotalCombinations,
	}, nil
}

func (s *Server) GetAcademicGroupTierOptions(ctx context.Context, request GetAcademicGroupTierOptionsRequestObject) (GetAcademicGroupTierOptionsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetAcademicGroupTierOptions401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	tierFilters, err := extractTierFilters(ctx, request.Params.Tier)
	if err != nil {
		return GetAcademicGroupTierOptions400JSONResponse{Code: academic.ErrCodeBadRequest, Message: err.Error()}, nil
	}

	lifecycle := ""
	if request.Params.Lifecycle != nil {
		lifecycle = string(*request.Params.Lifecycle)
	}

	opts, err := s.academic.GetAcademicGroupTierOptions(ctx, session, academic.ListAcademicGroupsFilter{
		Tiers:     tierFilters,
		Lifecycle: lifecycle,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return GetAcademicGroupTierOptions400JSONResponse(errResp), nil
		}
		return nil, err
	}

	levels := make([]TierLevelOptions, 0, len(opts))
	for _, o := range opts {
		noneCount := o.NoneCount
		valueCounts := o.ValueCounts
		levels = append(levels, TierLevelOptions{
			Key:         o.Key,
			Label:       o.Label,
			Position:    o.Position,
			IsRequired:  o.IsRequired,
			HasNone:     o.HasNone,
			NoneCount:   &noneCount,
			Values:      o.Values,
			ValueCounts: &valueCounts,
		})
	}
	return GetAcademicGroupTierOptions200JSONResponse{Levels: levels}, nil
}

func (s *Server) BulkCloseAcademicGroups(ctx context.Context, request BulkCloseAcademicGroupsRequestObject) (BulkCloseAcademicGroupsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return BulkCloseAcademicGroups401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return BulkCloseAcademicGroups400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	var effTo *time.Time
	if request.Body.EffectiveTo != nil {
		t := request.Body.EffectiveTo.Time
		effTo = &t
	}
	res, err := s.academic.BulkCloseAcademicGroups(ctx, toUUIDSlice(request.Body.AcademicGroupIds), request.Body.CloseNow, effTo)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return BulkCloseAcademicGroups400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return BulkCloseAcademicGroups403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return BulkCloseAcademicGroups404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "academic_group.bulk_close", "academic_group", "bulk", audit.OutcomeSuccess, map[string]any{
		"academic_group_ids": apiUUIDStrings(request.Body.AcademicGroupIds),
		"updated_count":      res.UpdatedCount,
	})
	return BulkCloseAcademicGroups200JSONResponse{
		UpdatedCount: res.UpdatedCount,
		SkippedIds:   toAPIUUIDSlice(res.SkippedIDs),
	}, nil
}

func (s *Server) UpdateAcademicGroup(ctx context.Context, request UpdateAcademicGroupRequestObject) (UpdateAcademicGroupResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return UpdateAcademicGroup401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return UpdateAcademicGroup400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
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

	updated, err := s.academic.UpdateAcademicGroup(ctx, request.Slug, academic.UpdateAcademicGroupInput{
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
			return UpdateAcademicGroup400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return UpdateAcademicGroup403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return UpdateAcademicGroup404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "academic_group.update", "academic_group", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"anchor_id": updated.AnchorID,
	})
	return UpdateAcademicGroup200JSONResponse(toAPIAcademicGroup(updated)), nil
}

func (s *Server) BulkAssignAcademicInstructors(ctx context.Context, request BulkAssignAcademicInstructorsRequestObject) (BulkAssignAcademicInstructorsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return BulkAssignAcademicInstructors401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return BulkAssignAcademicInstructors400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	count, err := s.academic.BulkAssignInstructors(
		ctx,
		toUUIDSlice(request.Body.AcademicGroupIds),
		toUUIDSlice(request.Body.InstructorIds),
	)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return BulkAssignAcademicInstructors400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return BulkAssignAcademicInstructors403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return BulkAssignAcademicInstructors404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "instructor.group.assign", "academic_group", "bulk", audit.OutcomeSuccess, map[string]any{
		"academic_group_ids": apiUUIDStrings(request.Body.AcademicGroupIds),
		"instructor_ids":     apiUUIDStrings(request.Body.InstructorIds),
		"assigned_count":     count,
	})
	return BulkAssignAcademicInstructors200JSONResponse{AssignedCount: count}, nil
}

func (s *Server) GetAcademicGroupBySlug(ctx context.Context, request GetAcademicGroupBySlugRequestObject) (GetAcademicGroupBySlugResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetAcademicGroupBySlug401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	detail, err := s.academic.GetAcademicGroupBySlug(ctx, session, request.Slug)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return GetAcademicGroupBySlug403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return GetAcademicGroupBySlug404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	instructors := toAPIAllocatedInstructors(detail.Instructors)
	subjects := make([]GroupSubjectSummary, 0, len(detail.Subjects))
	for _, subj := range detail.Subjects {
		subjects = append(subjects, GroupSubjectSummary{
			Id:          openapi_types.UUID(subj.ID),
			SubjectCode: subj.SubjectCode,
			Name:        subj.Name,
			MappedAt:    subj.MappedAt,
		})
	}

	base := toAPIAcademicGroup(detail.AcademicGroup)
	return GetAcademicGroupBySlug200JSONResponse{
		Id:                 base.Id,
		AnchorId:           base.AnchorId,
		Slug:               base.Slug,
		Label:              base.Label,
		CanonicalKey:       base.CanonicalKey,
		Tiers:              base.Tiers,
		EffectiveFrom:      base.EffectiveFrom,
		EffectiveTo:        base.EffectiveTo,
		ClosedAt:           base.ClosedAt,
		ActiveStudentCount: base.ActiveStudentCount,
		LifecycleState:     base.LifecycleState,
		CreatedAt:          base.CreatedAt,
		UpdatedAt:          base.UpdatedAt,
		Instructors:        instructors,
		Subjects:           subjects,
	}, nil
}

func (s *Server) GetAcademicGroupRoster(ctx context.Context, request GetAcademicGroupRosterRequestObject) (GetAcademicGroupRosterResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetAcademicGroupRoster401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	roster, err := s.academic.GetAcademicGroupRoster(ctx, session, request.Slug)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return GetAcademicGroupRoster403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return GetAcademicGroupRoster404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	members := make([]RosterMember, 0, len(roster.Members))
	for _, m := range roster.Members {
		members = append(members, RosterMember{
			MembershipId:     openapi_types.UUID(m.MembershipID),
			StudentId:        openapi_types.UUID(m.StudentID),
			Name:             m.Name,
			Email:            openapi_types.Email(m.Email),
			EnrollmentNumber: m.EnrollmentNumber,
			StartedAt:        m.StartedAt,
			EndedAt:          m.EndedAt,
			IsActive:         m.IsActive,
			OriginIntake:     m.OriginIntake,
			SubBatch:         toAPISubBatchRef(m.SubBatch),
		})
	}

	return GetAcademicGroupRoster200JSONResponse{
		AcademicGroup: toAPIAcademicGroup(roster.Group),
		Members:       members,
	}, nil
}

func (s *Server) AddAcademicGroupRosterMember(ctx context.Context, request AddAcademicGroupRosterMemberRequestObject) (AddAcademicGroupRosterMemberResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return AddAcademicGroupRosterMember401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return AddAcademicGroupRosterMember400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	groupID, err := s.academic.ResolveAcademicGroupIDBySlug(ctx, request.Slug)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return AddAcademicGroupRosterMember403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return AddAcademicGroupRosterMember404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	startedAt := time.Now().UTC()
	if request.Body.StartedAt != nil {
		startedAt = *request.Body.StartedAt
	}

	placement, err := s.academic.CreateInitialPlacement(ctx, uuid.UUID(request.Body.StudentId), groupID, startedAt, (*uuid.UUID)(request.Body.SubBatchId))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return AddAcademicGroupRosterMember400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return AddAcademicGroupRosterMember403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return AddAcademicGroupRosterMember404JSONResponse(errResp), nil
		case http.StatusConflict:
			return AddAcademicGroupRosterMember409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "student.academic_group.place", "academic_group_membership", placement.ID.String(), audit.OutcomeSuccess, map[string]any{
		"student_id":        placement.StudentID.String(),
		"academic_group_id": placement.AcademicGroupID.String(),
	})
	return AddAcademicGroupRosterMember201JSONResponse(toAPIStudentPlacement(placement)), nil
}

func (s *Server) RevokeAcademicGroupInstructor(ctx context.Context, request RevokeAcademicGroupInstructorRequestObject) (RevokeAcademicGroupInstructorResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return RevokeAcademicGroupInstructor401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	if err := s.academic.RevokeAcademicGroupInstructor(ctx, request.Slug, uuid.UUID(request.InstructorId)); err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return RevokeAcademicGroupInstructor400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return RevokeAcademicGroupInstructor403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return RevokeAcademicGroupInstructor404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "instructor.group.revoke", "academic_group", request.Slug, audit.OutcomeSuccess, map[string]any{
		"instructor_id": uuid.UUID(request.InstructorId).String(),
	})
	return RevokeAcademicGroupInstructor200JSONResponse{Status: StatusResponseStatusOk}, nil
}

func (s *Server) CreateInitialPlacement(ctx context.Context, request CreateInitialPlacementRequestObject) (CreateInitialPlacementResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CreateInitialPlacement401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CreateInitialPlacement400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	startedAt := time.Now().UTC()
	if request.Body.StartedAt != nil {
		startedAt = *request.Body.StartedAt
	}

	placement, err := s.academic.CreateInitialPlacement(
		ctx,
		uuid.UUID(request.Body.StudentId),
		uuid.UUID(request.Body.AcademicGroupId),
		startedAt,
		(*uuid.UUID)(request.Body.SubBatchId),
	)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return CreateInitialPlacement400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CreateInitialPlacement403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return CreateInitialPlacement404JSONResponse(errResp), nil
		case http.StatusConflict:
			return CreateInitialPlacement409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "student.academic_group.place", "academic_group_membership", placement.ID.String(), audit.OutcomeSuccess, map[string]any{
		"student_id":        placement.StudentID.String(),
		"academic_group_id": placement.AcademicGroupID.String(),
	})
	return CreateInitialPlacement201JSONResponse(toAPIStudentPlacement(placement)), nil
}

func (s *Server) TransitionPlacement(ctx context.Context, request TransitionPlacementRequestObject) (TransitionPlacementResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return TransitionPlacement401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return TransitionPlacement400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	placement, err := s.academic.TransitionPlacement(
		ctx,
		uuid.UUID(request.Body.StudentId),
		uuid.UUID(request.Body.TargetAcademicGroupId),
		request.Body.EffectiveAt,
		(*uuid.UUID)(request.Body.SubBatchId),
	)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return TransitionPlacement400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return TransitionPlacement403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return TransitionPlacement404JSONResponse(errResp), nil
		case http.StatusConflict:
			return TransitionPlacement409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "student.academic_group.transition", "academic_group_membership", placement.ID.String(), audit.OutcomeSuccess, map[string]any{
		"student_id":               placement.StudentID.String(),
		"target_academic_group_id": placement.AcademicGroupID.String(),
	})
	return TransitionPlacement200JSONResponse(toAPIStudentPlacement(placement)), nil
}

func (s *Server) CorrectionPlacement(ctx context.Context, request CorrectionPlacementRequestObject) (CorrectionPlacementResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CorrectionPlacement401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CorrectionPlacement400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	clearSubBatch := false
	if request.Body.ClearSubBatch != nil {
		clearSubBatch = *request.Body.ClearSubBatch
	}
	placement, err := s.academic.CorrectionPlacement(
		ctx,
		uuid.UUID(request.Body.StudentId),
		uuid.UUID(request.Body.TargetAcademicGroupId),
		academic.CorrectionPlacementOptions{
			SubBatchID:    (*uuid.UUID)(request.Body.SubBatchId),
			ClearSubBatch: clearSubBatch,
		},
	)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return CorrectionPlacement400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CorrectionPlacement403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return CorrectionPlacement404JSONResponse(errResp), nil
		case http.StatusConflict:
			return CorrectionPlacement409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "student.academic_group.correction", "academic_group_membership", placement.ID.String(), audit.OutcomeSuccess, map[string]any{
		"student_id":               placement.StudentID.String(),
		"target_academic_group_id": placement.AcademicGroupID.String(),
	})
	return CorrectionPlacement200JSONResponse(toAPIStudentPlacement(placement)), nil
}

func (s *Server) ConcludePlacement(ctx context.Context, request ConcludePlacementRequestObject) (ConcludePlacementResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ConcludePlacement401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return ConcludePlacement400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	placement, err := s.academic.ConcludePlacement(ctx, uuid.UUID(request.Body.StudentId), request.Body.EffectiveAt)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return ConcludePlacement400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return ConcludePlacement403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return ConcludePlacement404JSONResponse(errResp), nil
		case http.StatusConflict:
			return ConcludePlacement409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "student.academic_group.conclude", "academic_group_membership", placement.ID.String(), audit.OutcomeSuccess, map[string]any{
		"student_id":        placement.StudentID.String(),
		"academic_group_id": placement.AcademicGroupID.String(),
	})
	return ConcludePlacement200JSONResponse(toAPIStudentPlacement(placement)), nil
}

func (s *Server) ListAcademicGroupSubBatches(ctx context.Context, request ListAcademicGroupSubBatchesRequestObject) (ListAcademicGroupSubBatchesResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ListAcademicGroupSubBatches401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	items, err := s.academic.ListSubBatches(ctx, session, request.Slug)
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
	out := make([]AcademicSubBatch, 0, len(items))
	for _, sb := range items {
		out = append(out, toAPIAcademicSubBatch(sb))
	}
	return ListAcademicGroupSubBatches200JSONResponse{Items: out}, nil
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

	groups, err := s.academic.ListSpecialGroups(ctx, session, lifecycle, q)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return ListSpecialGroups400JSONResponse(errResp), nil
		}
		return nil, err
	}

	items := make([]SpecialGroup, 0, len(groups))
	for _, g := range groups {
		items = append(items, toAPISpecialGroup(g))
	}
	return ListSpecialGroups200JSONResponse{Items: items}, nil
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
		if acErr, isAC := academic.AsError(err); isAC && len(acErr.RowErrors) > 0 {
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

	subjects, err := s.academic.ListSubjects(ctx, session, academic.ListSubjectsFilter{
		Query:           q,
		AcademicGroupID: groupID,
		IncludeGroupIDs: includeGroupIDs,
		ForSessionStart: forSessionStart,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return ListSubjects400JSONResponse(errResp), nil
		}
		return nil, err
	}

	items := make([]Subject, 0, len(subjects))
	for _, subj := range subjects {
		items = append(items, toAPISubject(subj))
	}
	return ListSubjects200JSONResponse{Items: items}, nil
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

	updated, err := s.academic.UpdateSubject(ctx, uuid.UUID(request.Id), request.Body.Name)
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
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, session, "subject.update", "subject", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"subject_code": updated.SubjectCode,
	})
	return UpdateSubject200JSONResponse(toAPISubject(updated)), nil
}

func (s *Server) MapSubjectToGroups(ctx context.Context, request MapSubjectToGroupsRequestObject) (MapSubjectToGroupsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return MapSubjectToGroups401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return MapSubjectToGroups400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	res, err := s.academic.MapSubjectToGroups(ctx, uuid.UUID(request.Id), toUUIDSlice(request.Body.AcademicGroupIds))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return MapSubjectToGroups400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return MapSubjectToGroups403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return MapSubjectToGroups404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "subject.context_assignment.add", "subject", res.SubjectID.String(), audit.OutcomeSuccess, map[string]any{
		"academic_group_ids": apiUUIDStrings(request.Body.AcademicGroupIds),
		"mapped_count":       res.MappedCount,
		"total_group_count":  res.TotalGroupCount,
	})
	return MapSubjectToGroups200JSONResponse{
		SubjectId:       openapi_types.UUID(res.SubjectID),
		MappedCount:     res.MappedCount,
		TotalGroupCount: res.TotalGroupCount,
	}, nil
}

func extractTierFilters(ctx context.Context, rawParams *[]string) (map[string]string, error) {
	filters := make(map[string]string)
	if rawParams != nil {
		for _, entry := range *rawParams {
			sep := strings.IndexAny(entry, ":=")
			if sep <= 0 {
				return nil, fmt.Errorf("invalid tier filter %q: expected key:value", entry)
			}
			key := strings.TrimSpace(entry[:sep])
			val := strings.TrimSpace(entry[sep+1:])
			if key == "" {
				return nil, fmt.Errorf("invalid tier filter %q: expected key:value", entry)
			}
			filters[key] = val
		}
	}

	if req, ok := httpRequestFromContext(ctx); ok {
		for paramKey, vals := range req.URL.Query() {
			if strings.HasPrefix(paramKey, "tiers[") && strings.HasSuffix(paramKey, "]") && len(vals) > 0 {
				tierKey := strings.TrimSpace(paramKey[len("tiers[") : len(paramKey)-1])
				if tierKey != "" {
					filters[tierKey] = strings.TrimSpace(vals[0])
				}
			}
		}
	}
	return filters, nil
}

func toAPIAcademicHierarchyResponse(cfg academic.HierarchyConfig) AcademicHierarchyResponse {
	levels := make([]AcademicHierarchyLevel, 0, len(cfg.Levels))
	for _, l := range cfg.Levels {
		role := AcademicTierRole(l.TierRole)
		inUse := l.InUseCount
		levels = append(levels, AcademicHierarchyLevel{
			Id:         openapi_types.UUID(l.ID),
			Position:   l.Position,
			Key:        l.Key,
			Label:      l.Label,
			IsRequired: l.IsRequired,
			TierRole:   &role,
			InUseCount: &inUse,
			CreatedAt:  l.CreatedAt,
		})
	}
	return AcademicHierarchyResponse{
		Locked: cfg.Locked,
		Levels: levels,
	}
}

func toAPIAcademicGroup(g academic.AcademicGroup) AcademicGroup {
	var effTo *openapi_types.Date
	if g.EffectiveTo != nil {
		d := openapi_types.Date{Time: *g.EffectiveTo}
		effTo = &d
	}
	return AcademicGroup{
		Id:                 openapi_types.UUID(g.ID),
		AnchorId:           g.AnchorID,
		Slug:               g.Slug,
		Label:              g.Label,
		CanonicalKey:       g.CanonicalKey,
		Tiers:              TierValueMap(g.Tiers),
		EffectiveFrom:      openapi_types.Date{Time: g.EffectiveFrom},
		EffectiveTo:        effTo,
		ClosedAt:           g.ClosedAt,
		ActiveStudentCount: g.ActiveStudentCount,
		LifecycleState:     GroupLifecycleState(g.LifecycleState),
		CreatedAt:          g.CreatedAt,
		UpdatedAt:          g.UpdatedAt,
	}
}

func toAPIAllocatedInstructors(items []academic.AllocatedInstructor) []AllocatedInstructor {
	out := make([]AllocatedInstructor, 0, len(items))
	for _, item := range items {
		out = append(out, AllocatedInstructor{
			Id:          openapi_types.UUID(item.ID),
			Name:        item.Name,
			Email:       openapi_types.Email(item.Email),
			EmployeeId:  item.EmployeeID,
			AllocatedAt: item.AllocatedAt,
		})
	}
	return out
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

func toAPIStudentPlacement(p academic.StudentPlacement) StudentPlacement {
	return StudentPlacement{
		Id:              openapi_types.UUID(p.ID),
		AcademicGroupId: openapi_types.UUID(p.AcademicGroupID),
		StudentId:       openapi_types.UUID(p.StudentID),
		StartedAt:       p.StartedAt,
		EndedAt:         p.EndedAt,
		CreatedAt:       p.CreatedAt,
		SubBatch:        toAPISubBatchRef(p.SubBatch),
	}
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

func toUUIDSlice(in []openapi_types.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(in))
	for _, id := range in {
		out = append(out, uuid.UUID(id))
	}
	return out
}

func toAPIUUIDSlice(in []uuid.UUID) []openapi_types.UUID {
	out := make([]openapi_types.UUID, 0, len(in))
	for _, id := range in {
		out = append(out, openapi_types.UUID(id))
	}
	return out
}

type rosterCSVDownloadResponse struct {
	filename string
	content  string
}

func (r rosterCSVDownloadResponse) writeCSV(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", r.filename))
	w.Header().Set("Content-Length", fmt.Sprint(len(r.content)))
	w.WriteHeader(http.StatusOK)
	_, err := io.WriteString(w, r.content)
	return err
}

func (r rosterCSVDownloadResponse) VisitExportCombinedRostersCsvResponse(w http.ResponseWriter) error {
	return r.writeCSV(w)
}

func (r rosterCSVDownloadResponse) VisitExportAcademicGroupRosterCsvResponse(w http.ResponseWriter) error {
	return r.writeCSV(w)
}

func toBulkPromoteInput(body *BulkPromoteCohortsRequest) academic.BulkPromoteInput {
	var tierOverrides map[string]*string
	if body.TierOverrides != nil {
		tierOverrides = *body.TierOverrides
	}
	var tierValueMap *academic.TierValueMapRule
	if body.TierValueMap != nil {
		tierValueMap = &academic.TierValueMapRule{
			TierKey: body.TierValueMap.TierKey,
			Mapping: body.TierValueMap.Mapping,
		}
	}
	var targetEffFrom *time.Time
	if body.TargetEffectiveFrom != nil {
		t := body.TargetEffectiveFrom.Time
		targetEffFrom = &t
	}
	var targetEffTo *time.Time
	if body.TargetEffectiveTo != nil {
		t := body.TargetEffectiveTo.Time
		targetEffTo = &t
	}
	var excluded []uuid.UUID
	if body.ExcludedStudentIds != nil {
		excluded = toUUIDSlice(*body.ExcludedStudentIds)
	}
	closeSources := false
	if body.CloseSourceGroups != nil {
		closeSources = *body.CloseSourceGroups
	}
	var sourceCloseDate *time.Time
	if body.SourceCloseDate != nil {
		t := body.SourceCloseDate.Time
		sourceCloseDate = &t
	}
	confirmAutoCreate := false
	if body.ConfirmAutoCreateGroups != nil {
		confirmAutoCreate = *body.ConfirmAutoCreateGroups
	}

	return academic.BulkPromoteInput{
		SourceGroupIDs:          toUUIDSlice(body.SourceGroupIds),
		TierOverrides:           tierOverrides,
		TierValueMap:            tierValueMap,
		EffectiveAt:             body.EffectiveAt,
		TargetEffectiveFrom:     targetEffFrom,
		TargetEffectiveTo:       targetEffTo,
		ExcludedStudentIDs:      excluded,
		CloseSourceGroups:       closeSources,
		SourceCloseDate:         sourceCloseDate,
		ConfirmAutoCreateGroups: confirmAutoCreate,
	}
}

func (s *Server) PreviewBulkPromoteCohorts(ctx context.Context, request PreviewBulkPromoteCohortsRequestObject) (PreviewBulkPromoteCohortsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return PreviewBulkPromoteCohorts401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return PreviewBulkPromoteCohorts400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	res, err := s.academic.PreviewBulkPromote(ctx, session, toBulkPromoteInput(request.Body))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return PreviewBulkPromoteCohorts400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return PreviewBulkPromoteCohorts403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return PreviewBulkPromoteCohorts404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	cohorts := make([]BulkPromoteCohortPreview, 0, len(res.Cohorts))
	for _, c := range res.Cohorts {
		cohorts = append(cohorts, BulkPromoteCohortPreview{
			SourceGroup:        toAPIAcademicGroup(c.SourceGroup),
			TargetCanonicalKey: c.TargetCanonicalKey,
			TargetLabel:        c.TargetLabel,
			TargetStatus:       BulkPromoteTargetStatus(c.TargetStatus),
			ActiveStudentCount: c.ActiveStudentCount,
			EligibleCount:      c.EligibleCount,
			ExcludedCount:      c.ExcludedCount,
			ErrorCode:          c.ErrorCode,
		})
	}

	autoCreate := make([]AutoCreateGroupPreview, 0, len(res.AutoCreateGroups))
	for _, ac := range res.AutoCreateGroups {
		var effTo *openapi_types.Date
		if ac.EffectiveTo != nil {
			d := openapi_types.Date{Time: *ac.EffectiveTo}
			effTo = &d
		}
		autoCreate = append(autoCreate, AutoCreateGroupPreview{
			CanonicalKey:  ac.CanonicalKey,
			Label:         ac.Label,
			Tiers:         ac.Tiers,
			EffectiveFrom: openapi_types.Date{Time: ac.EffectiveFrom},
			EffectiveTo:   effTo,
		})
	}

	return PreviewBulkPromoteCohorts200JSONResponse{
		Cohorts:            cohorts,
		AutoCreateGroups:   autoCreate,
		IneligibleStudents: toAPIBulkIneligibleStudents(res.IneligibleStudents),
		Totals: BulkOperationPreviewTotals{
			Cohorts:    res.Totals.Cohorts,
			Eligible:   res.Totals.Eligible,
			Excluded:   res.Totals.Excluded,
			Ineligible: res.Totals.Ineligible,
		},
	}, nil
}

func (s *Server) BulkPromoteCohorts(ctx context.Context, request BulkPromoteCohortsRequestObject) (BulkPromoteCohortsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return BulkPromoteCohorts401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return BulkPromoteCohorts400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	res, err := s.academic.BulkPromoteCohorts(ctx, session, toBulkPromoteInput(request.Body))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return BulkPromoteCohorts400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return BulkPromoteCohorts403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return BulkPromoteCohorts404JSONResponse(errResp), nil
		case http.StatusConflict:
			return BulkPromoteCohorts409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "academic_group.bulk_promote", "academic_group", "bulk", audit.OutcomeSuccess, map[string]any{
		"source_group_ids":    apiUUIDStrings(request.Body.SourceGroupIds),
		"promoted_count":      res.PromotedCount,
		"excluded_count":      res.ExcludedCount,
		"failed_count":        res.FailedCount,
		"closed_source_count": res.ClosedSourceCount,
		"created_group_count": len(res.CreatedGroups),
	})

	created := make([]AcademicGroup, 0, len(res.CreatedGroups))
	for _, g := range res.CreatedGroups {
		created = append(created, toAPIAcademicGroup(g))
	}
	targets := make([]AcademicGroup, 0, len(res.TargetGroups))
	for _, g := range res.TargetGroups {
		targets = append(targets, toAPIAcademicGroup(g))
	}

	return BulkPromoteCohorts200JSONResponse{
		PromotedCount:     res.PromotedCount,
		ExcludedCount:     res.ExcludedCount,
		FailedCount:       res.FailedCount,
		ClosedSourceCount: res.ClosedSourceCount,
		CreatedGroups:     created,
		TargetGroups:      targets,
		Failures:          toAPIBulkPlacementFailures(res.Failures),
	}, nil
}

func toBulkConcludeInput(body *BulkConcludeCohortsRequest) academic.BulkConcludeInput {
	var excluded []uuid.UUID
	if body.ExcludedStudentIds != nil {
		excluded = toUUIDSlice(*body.ExcludedStudentIds)
	}
	closeSources := false
	if body.CloseSourceGroups != nil {
		closeSources = *body.CloseSourceGroups
	}
	var sourceCloseDate *time.Time
	if body.SourceCloseDate != nil {
		t := body.SourceCloseDate.Time
		sourceCloseDate = &t
	}

	return academic.BulkConcludeInput{
		SourceGroupIDs:     toUUIDSlice(body.SourceGroupIds),
		EffectiveAt:        body.EffectiveAt,
		ExcludedStudentIDs: excluded,
		CloseSourceGroups:  closeSources,
		SourceCloseDate:    sourceCloseDate,
	}
}

func (s *Server) PreviewBulkConcludeCohorts(ctx context.Context, request PreviewBulkConcludeCohortsRequestObject) (PreviewBulkConcludeCohortsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return PreviewBulkConcludeCohorts401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return PreviewBulkConcludeCohorts400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	res, err := s.academic.PreviewBulkConclude(ctx, session, toBulkConcludeInput(request.Body))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return PreviewBulkConcludeCohorts400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return PreviewBulkConcludeCohorts403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return PreviewBulkConcludeCohorts404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	cohorts := make([]BulkConcludeCohortPreview, 0, len(res.Cohorts))
	for _, c := range res.Cohorts {
		cohorts = append(cohorts, BulkConcludeCohortPreview{
			SourceGroup:        toAPIAcademicGroup(c.SourceGroup),
			ActiveStudentCount: c.ActiveStudentCount,
			EligibleCount:      c.EligibleCount,
			ExcludedCount:      c.ExcludedCount,
			ErrorCode:          c.ErrorCode,
		})
	}

	return PreviewBulkConcludeCohorts200JSONResponse{
		Cohorts:            cohorts,
		IneligibleStudents: toAPIBulkIneligibleStudents(res.IneligibleStudents),
		Totals: BulkOperationPreviewTotals{
			Cohorts:    res.Totals.Cohorts,
			Eligible:   res.Totals.Eligible,
			Excluded:   res.Totals.Excluded,
			Ineligible: res.Totals.Ineligible,
		},
	}, nil
}

func (s *Server) BulkConcludeCohorts(ctx context.Context, request BulkConcludeCohortsRequestObject) (BulkConcludeCohortsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return BulkConcludeCohorts401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return BulkConcludeCohorts400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	res, err := s.academic.BulkConcludeCohorts(ctx, session, toBulkConcludeInput(request.Body))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return BulkConcludeCohorts400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return BulkConcludeCohorts403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return BulkConcludeCohorts404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "academic_group.bulk_conclude", "academic_group", "bulk", audit.OutcomeSuccess, map[string]any{
		"source_group_ids":    apiUUIDStrings(request.Body.SourceGroupIds),
		"concluded_count":     res.ConcludedCount,
		"excluded_count":      res.ExcludedCount,
		"failed_count":        res.FailedCount,
		"closed_source_count": res.ClosedSourceCount,
	})

	return BulkConcludeCohorts200JSONResponse{
		ConcludedCount:    res.ConcludedCount,
		ExcludedCount:     res.ExcludedCount,
		FailedCount:       res.FailedCount,
		ClosedSourceCount: res.ClosedSourceCount,
		Failures:          toAPIBulkPlacementFailures(res.Failures),
	}, nil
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

func (s *Server) ExportCombinedRostersCsv(ctx context.Context, request ExportCombinedRostersCsvRequestObject) (ExportCombinedRostersCsvResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ExportCombinedRostersCsv401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return ExportCombinedRostersCsv400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	csvBody, err := s.academic.ExportRostersCSV(ctx, session, toUUIDSlice(request.Body.AcademicGroupIds))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return ExportCombinedRostersCsv400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return ExportCombinedRostersCsv403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return ExportCombinedRostersCsv404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	return rosterCSVDownloadResponse{
		filename: "combined-roster.csv",
		content:  csvBody,
	}, nil
}

func (s *Server) ExportAcademicGroupRosterCsv(ctx context.Context, request ExportAcademicGroupRosterCsvRequestObject) (ExportAcademicGroupRosterCsvResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ExportAcademicGroupRosterCsv401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	filename, csvBody, err := s.academic.ExportAcademicGroupRosterCSV(ctx, session, request.Slug)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return ExportAcademicGroupRosterCsv403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return ExportAcademicGroupRosterCsv404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	return rosterCSVDownloadResponse{
		filename: filename,
		content:  csvBody,
	}, nil
}

func toAPIBulkIneligibleStudents(in []academic.BulkIneligibleStudent) []BulkIneligibleStudent {
	out := make([]BulkIneligibleStudent, 0, len(in))
	for _, s := range in {
		out = append(out, BulkIneligibleStudent{
			StudentId:        openapi_types.UUID(s.StudentID),
			Name:             s.Name,
			EnrollmentNumber: s.EnrollmentNumber,
			SourceGroupId:    openapi_types.UUID(s.SourceGroupID),
			ErrorCode:        s.ErrorCode,
			ErrorMessage:     s.ErrorMessage,
		})
	}
	return out
}

func toAPIBulkPlacementFailures(in []academic.BulkPlacementFailure) []BulkPlacementFailure {
	out := make([]BulkPlacementFailure, 0, len(in))
	for _, f := range in {
		out = append(out, BulkPlacementFailure{
			StudentId:        openapi_types.UUID(f.StudentID),
			EnrollmentNumber: f.EnrollmentNumber,
			ErrorCode:        f.ErrorCode,
			ErrorMessage:     f.ErrorMessage,
		})
	}
	return out
}
