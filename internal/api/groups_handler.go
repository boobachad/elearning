package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
)

func (s *Server) ListAcademicGroups(ctx context.Context, request ListAcademicGroupsRequestObject) (ListAcademicGroupsResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ListAcademicGroups401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	tierFilters, tierErrMsg := extractTierFilters(ctx, request.Params.Tier)
	if tierErrMsg != "" {
		return ListAcademicGroups400JSONResponse{Code: academic.ErrCodeBadRequest, Message: tierErrMsg}, nil
	}

	lifecycle := ""
	if request.Params.Lifecycle != nil {
		lifecycle = string(*request.Params.Lifecycle)
	}
	var subjectID *uuid.UUID
	if request.Params.SubjectId != nil {
		id := uuid.UUID(*request.Params.SubjectId)
		subjectID = &id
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
		SubjectID:         subjectID,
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

	tierFilters, tierErrMsg := extractTierFilters(ctx, request.Params.Tier)
	if tierErrMsg != "" {
		return GetAcademicGroupTierOptions400JSONResponse{Code: academic.ErrCodeBadRequest, Message: tierErrMsg}, nil
	}

	lifecycle := ""
	if request.Params.Lifecycle != nil {
		lifecycle = string(*request.Params.Lifecycle)
	}
	var subjectID *uuid.UUID
	if request.Params.SubjectId != nil {
		id := uuid.UUID(*request.Params.SubjectId)
		subjectID = &id
	}

	opts, err := s.academic.GetAcademicGroupTierOptions(ctx, session, academic.ListAcademicGroupsFilter{
		Tiers:     tierFilters,
		Lifecycle: lifecycle,
		SubjectID: subjectID,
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
		Id:                     base.Id,
		AnchorId:               base.AnchorId,
		Slug:                   base.Slug,
		Label:                  base.Label,
		CanonicalKey:           base.CanonicalKey,
		Tiers:                  base.Tiers,
		EffectiveFrom:          base.EffectiveFrom,
		EffectiveTo:            base.EffectiveTo,
		ClosedAt:               base.ClosedAt,
		ActiveStudentCount:     base.ActiveStudentCount,
		UnassignedStudentCount: base.UnassignedStudentCount,
		LifecycleState:         base.LifecycleState,
		CreatedAt:              base.CreatedAt,
		UpdatedAt:              base.UpdatedAt,
		Instructors:            instructors,
		Subjects:               subjects,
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

type rosterCSVDownloadResponse struct {
	filename string
	content  string
}

func (r rosterCSVDownloadResponse) writeCSV(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", r.filename))
	w.Header().Set("Content-Length", strconv.Itoa(len(r.content)))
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

func extractTierFilters(ctx context.Context, rawParams *[]string) (map[string]string, string) {
	filters := make(map[string]string)
	if rawParams != nil {
		for _, entry := range *rawParams {
			sep := strings.IndexAny(entry, ":=")
			if sep <= 0 {
				return nil, fmt.Sprintf("invalid tier filter %q: expected key:value", entry)
			}
			key := strings.TrimSpace(entry[:sep])
			val := strings.TrimSpace(entry[sep+1:])
			if key == "" {
				return nil, fmt.Sprintf("invalid tier filter %q: expected key:value", entry)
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
	return filters, ""
}

func toAPIAcademicGroup(g academic.AcademicGroup) AcademicGroup {
	var effTo *openapi_types.Date
	if g.EffectiveTo != nil {
		d := openapi_types.Date{Time: *g.EffectiveTo}
		effTo = &d
	}
	return AcademicGroup{
		Id:                     openapi_types.UUID(g.ID),
		AnchorId:               g.AnchorID,
		Slug:                   g.Slug,
		Label:                  g.Label,
		CanonicalKey:           g.CanonicalKey,
		Tiers:                  TierValueMap(g.Tiers),
		EffectiveFrom:          openapi_types.Date{Time: g.EffectiveFrom},
		EffectiveTo:            effTo,
		ClosedAt:               g.ClosedAt,
		ActiveStudentCount:     g.ActiveStudentCount,
		UnassignedStudentCount: g.UnassignedStudentCount,
		LifecycleState:         GroupLifecycleState(g.LifecycleState),
		CreatedAt:              g.CreatedAt,
		UpdatedAt:              g.UpdatedAt,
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
