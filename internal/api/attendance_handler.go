package api

import (
	"context"
	"math"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/boobachad/elearning/internal/attendance"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
)

func (s *Server) ListAttendanceStatuses(ctx context.Context, request ListAttendanceStatusesRequestObject) (ListAttendanceStatusesResponseObject, error) {
	viewer, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ListAttendanceStatuses401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	includeInactive := request.Params.IncludeInactive != nil && *request.Params.IncludeInactive
	items, err := s.attendance.ListStatuses(ctx, viewer, includeInactive)
	if err != nil {
		return nil, err
	}
	return ListAttendanceStatuses200JSONResponse{
		Items: toAPIAttendanceStatuses(items),
	}, nil
}

func (s *Server) CreateAttendanceStatus(ctx context.Context, request CreateAttendanceStatusRequestObject) (CreateAttendanceStatusResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CreateAttendanceStatus401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CreateAttendanceStatus400JSONResponse{Code: attendance.ErrCodeBadRequest, Message: "Request body is required"}, nil
	}
	created, err := s.attendance.CreateStatus(ctx, actor, attendance.CreateStatusInput{
		Code:         request.Body.Code,
		Label:        request.Body.Label,
		Tone:         string(request.Body.Tone),
		DisplayOrder: request.Body.DisplayOrder,
	})
	if err != nil {
		return nil, err
	}
	s.recordActorAudit(ctx, actor, "attendance.status.create", "attendance_status", created.ID.String(), audit.OutcomeSuccess, map[string]any{
		"code":          created.Code,
		"label":         created.Label,
		"tone":          created.Tone,
		"display_order": created.DisplayOrder,
	})
	return CreateAttendanceStatus201JSONResponse(toAPIAttendanceStatus(created)), nil
}

func (s *Server) UpdateAttendanceStatus(ctx context.Context, request UpdateAttendanceStatusRequestObject) (UpdateAttendanceStatusResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return UpdateAttendanceStatus401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return UpdateAttendanceStatus400JSONResponse{Code: attendance.ErrCodeBadRequest, Message: "Request body is required"}, nil
	}
	updated, err := s.attendance.UpdateStatus(ctx, actor, uuid.UUID(request.Id), attendance.UpdateStatusInput{
		Label:        request.Body.Label,
		Tone:         string(request.Body.Tone),
		DisplayOrder: request.Body.DisplayOrder,
		IsActive:     request.Body.IsActive,
	})
	if err != nil {
		return nil, err
	}
	s.recordActorAudit(ctx, actor, "attendance.status.update", "attendance_status", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"code":          updated.Code,
		"label":         updated.Label,
		"tone":          updated.Tone,
		"display_order": updated.DisplayOrder,
		"is_active":     updated.IsActive,
	})
	return UpdateAttendanceStatus200JSONResponse(toAPIAttendanceStatus(updated)), nil
}

func (s *Server) GetSessionAttendance(ctx context.Context, request GetSessionAttendanceRequestObject) (GetSessionAttendanceResponseObject, error) {
	viewer, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetSessionAttendance401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	sheet, err := s.attendance.GetSessionAttendance(ctx, viewer, uuid.UUID(request.Id))
	if err != nil {
		return nil, err
	}
	return GetSessionAttendance200JSONResponse(toAPISessionAttendance(sheet)), nil
}

func (s *Server) SaveSessionAttendance(ctx context.Context, request SaveSessionAttendanceRequestObject) (SaveSessionAttendanceResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return SaveSessionAttendance401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return SaveSessionAttendance400JSONResponse{Code: attendance.ErrCodeBadRequest, Message: "Request body is required"}, nil
	}

	marks := make([]attendance.MarkInput, 0, len(request.Body.Marks))
	for _, m := range request.Body.Marks {
		note := ""
		if m.Note != nil {
			note = *m.Note
		}
		marks = append(marks, attendance.MarkInput{
			StudentID: uuid.UUID(m.StudentId),
			StatusID:  uuid.UUID(m.StatusId),
			Note:      note,
		})
	}
	var removeIDs []uuid.UUID
	if request.Body.RemoveStudentIds != nil {
		removeIDs = make([]uuid.UUID, 0, len(*request.Body.RemoveStudentIds))
		for _, id := range *request.Body.RemoveStudentIds {
			removeIDs = append(removeIDs, uuid.UUID(id))
		}
	}

	sessionID := uuid.UUID(request.Id)
	res, err := s.attendance.SaveSessionAttendance(ctx, actor, sessionID, attendance.SaveSessionAttendanceInput{
		Marks:            marks,
		RemoveStudentIDs: removeIDs,
		OverrideReason:   request.Body.OverrideReason,
	})
	if err != nil {
		return nil, err
	}

	if res.SavedCount > 0 || res.RemovedCount > 0 {
		op := "attendance.record.save"
		meta := map[string]any{
			"saved_count":   res.SavedCount,
			"removed_count": res.RemovedCount,
			"state":         res.Attendance.State,
		}
		if res.WasOverride {
			op = "attendance.record.override"
			meta["override_reason"] = res.OverrideReason
		}
		s.recordActorAudit(ctx, actor, op, "teaching_session", sessionID.String(), audit.OutcomeSuccess, meta)
	}
	return SaveSessionAttendance200JSONResponse(toAPISessionAttendance(res.Attendance)), nil
}

func (s *Server) GetMySessionAttendance(ctx context.Context, request GetMySessionAttendanceRequestObject) (GetMySessionAttendanceResponseObject, error) {
	viewer, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetMySessionAttendance401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	res, err := s.attendance.GetMySessionAttendance(ctx, viewer, uuid.UUID(request.Id))
	if err != nil {
		return nil, err
	}
	return GetMySessionAttendance200JSONResponse{
		Taken:    res.Taken,
		Status:   toAPIAttendanceStatusRef(res.Status),
		Note:     res.Note,
		MarkedAt: res.MarkedAt,
	}, nil
}

func (s *Server) GetMyAttendanceSummary(ctx context.Context, request GetMyAttendanceSummaryRequestObject) (GetMyAttendanceSummaryResponseObject, error) {
	viewer, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetMyAttendanceSummary401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	var subjectID, groupID *uuid.UUID
	if request.Params.SubjectId != nil {
		id := uuid.UUID(*request.Params.SubjectId)
		subjectID = &id
	}
	if request.Params.AcademicGroupId != nil {
		id := uuid.UUID(*request.Params.AcademicGroupId)
		groupID = &id
	}
	summary, err := s.attendance.GetMyAttendanceSummary(ctx, viewer, attendance.StudentAttendanceFilter{
		SubjectID:       subjectID,
		AcademicGroupID: groupID,
	})
	if err != nil {
		return nil, err
	}

	sessions := make([]StudentAttendanceHistoryItem, 0, len(summary.Sessions))
	for _, item := range summary.Sessions {
		var subUUID *openapi_types.UUID
		if item.SubjectID != nil {
			u := openapi_types.UUID(*item.SubjectID)
			subUUID = &u
		}
		sessions = append(sessions, StudentAttendanceHistoryItem{
			SessionId:       openapi_types.UUID(item.SessionID),
			SessionAnchorId: item.SessionAnchorID,
			SessionSlug:     item.SessionSlug,
			SessionTitle:    item.SessionTitle,
			GroupType:       SessionGroupType(item.GroupType),
			SubjectId:       subUUID,
			SubjectCode:     item.SubjectCode,
			SubjectName:     item.SubjectName,
			StartedAt:       item.StartedAt,
			EndedAt:         item.EndedAt,
			Status:          toAPIAttendanceStatusRef(item.Status),
			Note:            item.Note,
			MarkedAt:        item.MarkedAt,
		})
	}
	return GetMyAttendanceSummary200JSONResponse{
		SessionsConducted: summary.SessionsConducted,
		StatusCounts:      toAPIAttendanceStatusCounts(summary.StatusCounts),
		Sessions:          sessions,
	}, nil
}

func (s *Server) GetAcademicGroupAttendance(ctx context.Context, request GetAcademicGroupAttendanceRequestObject) (GetAcademicGroupAttendanceResponseObject, error) {
	viewer, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetAcademicGroupAttendance401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	var subjectID, subBatchID *uuid.UUID
	if request.Params.SubjectId != nil {
		id := uuid.UUID(*request.Params.SubjectId)
		subjectID = &id
	}
	if request.Params.SubBatchId != nil {
		id := uuid.UUID(*request.Params.SubBatchId)
		subBatchID = &id
	}
	search := ""
	if request.Params.Search != nil {
		search = *request.Params.Search
	}
	limit := 0
	if request.Params.Limit != nil {
		if *request.Params.Limit < 1 || *request.Params.Limit > 200 {
			return GetAcademicGroupAttendance400JSONResponse{Code: attendance.ErrCodeBadRequest, Message: "limit must be between 1 and 200"}, nil
		}
		limit = *request.Params.Limit
	}
	offset := 0
	if request.Params.Offset != nil {
		if *request.Params.Offset < 0 || *request.Params.Offset > math.MaxInt32 {
			return GetAcademicGroupAttendance400JSONResponse{Code: attendance.ErrCodeBadRequest, Message: "offset must be between 0 and 2147483647"}, nil
		}
		offset = *request.Params.Offset
	}

	res, err := s.attendance.GetCohortAttendance(ctx, viewer, request.Slug, attendance.CohortAttendanceFilter{
		SubjectID:  subjectID,
		SubBatchID: subBatchID,
		Search:     search,
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		return nil, err
	}

	items := make([]CohortAttendanceStudentRow, 0, len(res.Items))
	for _, r := range res.Items {
		var sbUUID *openapi_types.UUID
		if r.SubBatchID != nil {
			u := openapi_types.UUID(*r.SubBatchID)
			sbUUID = &u
		}
		items = append(items, CohortAttendanceStudentRow{
			StudentId:         openapi_types.UUID(r.StudentID),
			Name:              r.Name,
			Email:             r.Email,
			EnrollmentNumber:  r.EnrollmentNumber,
			SubBatchId:        sbUUID,
			SubBatchName:      r.SubBatchName,
			SessionsConducted: r.SessionsConducted,
			StatusCounts:      toAPIAttendanceStatusCounts(r.StatusCounts),
		})
	}
	return GetAcademicGroupAttendance200JSONResponse{
		AcademicGroupId:        openapi_types.UUID(res.AcademicGroupID),
		AcademicGroupLabel:     res.AcademicGroupLabel,
		AcademicGroupSlug:      res.AcademicGroupSlug,
		UnassignedStudentCount: res.UnassignedStudentCount,
		Statuses:               toAPIAttendanceStatuses(res.Statuses),
		Items:                  items,
		TotalCount:             res.TotalCount,
		Limit:                  res.Limit,
		Offset:                 res.Offset,
	}, nil
}

func toAPIAttendanceStatus(st attendance.Status) AttendanceStatus {
	return AttendanceStatus{
		Id:           openapi_types.UUID(st.ID),
		Code:         st.Code,
		Label:        st.Label,
		Tone:         AttendanceStatusTone(st.Tone),
		DisplayOrder: st.DisplayOrder,
		IsSystem:     st.IsSystem,
		IsActive:     st.IsActive,
		CreatedAt:    st.CreatedAt,
		UpdatedAt:    st.UpdatedAt,
	}
}

func toAPIAttendanceStatuses(items []attendance.Status) []AttendanceStatus {
	out := make([]AttendanceStatus, 0, len(items))
	for _, st := range items {
		out = append(out, toAPIAttendanceStatus(st))
	}
	return out
}

func toAPIAttendanceStatusRef(ref *attendance.StatusRef) *AttendanceStatusRef {
	if ref == nil {
		return nil
	}
	return &AttendanceStatusRef{
		Id:    openapi_types.UUID(ref.ID),
		Code:  ref.Code,
		Label: ref.Label,
		Tone:  AttendanceStatusTone(ref.Tone),
	}
}

func toAPIAttendanceStatusCounts(counts []attendance.StatusCount) []AttendanceStatusCount {
	out := make([]AttendanceStatusCount, 0, len(counts))
	for _, c := range counts {
		out = append(out, AttendanceStatusCount{
			StatusId:     openapi_types.UUID(c.StatusID),
			Code:         c.Code,
			Label:        c.Label,
			Tone:         AttendanceStatusTone(c.Tone),
			DisplayOrder: c.DisplayOrder,
			Count:        c.Count,
			Percentage:   c.Percentage,
		})
	}
	return out
}

func toAPISessionAttendance(sheet attendance.SessionAttendance) SessionAttendanceResponse {
	students := make([]SessionAttendanceStudentRow, 0, len(sheet.Students))
	for _, r := range sheet.Students {
		var agID, sbID, sgID, stID *openapi_types.UUID
		if r.AcademicGroupID != nil {
			u := openapi_types.UUID(*r.AcademicGroupID)
			agID = &u
		}
		if r.SubBatchID != nil {
			u := openapi_types.UUID(*r.SubBatchID)
			sbID = &u
		}
		if r.SpecialGroupID != nil {
			u := openapi_types.UUID(*r.SpecialGroupID)
			sgID = &u
		}
		if r.StatusID != nil {
			u := openapi_types.UUID(*r.StatusID)
			stID = &u
		}
		var tone *AttendanceStatusTone
		if r.StatusTone != nil {
			t := AttendanceStatusTone(*r.StatusTone)
			tone = &t
		}
		students = append(students, SessionAttendanceStudentRow{
			StudentId:          openapi_types.UUID(r.StudentID),
			Name:               r.Name,
			Email:              r.Email,
			EnrollmentNumber:   r.EnrollmentNumber,
			AcademicGroupId:    agID,
			AcademicGroupLabel: r.AcademicGroupLabel,
			SubBatchId:         sbID,
			SubBatchName:       r.SubBatchName,
			SpecialGroupId:     sgID,
			SpecialGroupName:   r.SpecialGroupName,
			StatusId:           stID,
			StatusCode:         r.StatusCode,
			StatusLabel:        r.StatusLabel,
			StatusTone:         tone,
			Note:               r.Note,
			MarkedAt:           r.MarkedAt,
		})
	}
	return SessionAttendanceResponse{
		SessionId:      openapi_types.UUID(sheet.SessionID),
		LifecycleState: SessionLifecycleState(sheet.LifecycleState),
		State:          SessionAttendanceState(sheet.State),
		TakenAt:        sheet.TakenAt,
		LastUpdatedAt:  sheet.LastUpdatedAt,
		Statuses:       toAPIAttendanceStatuses(sheet.Statuses),
		Students:       students,
	}
}
