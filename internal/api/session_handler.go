package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/storage"
)

func (s *Server) ListSessions(ctx context.Context, request ListSessionsRequestObject) (ListSessionsResponseObject, error) {
	viewer, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ListSessions401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	filter, badMsg := parseListSessionsFilter(request.Params)
	if badMsg != "" {
		return ListSessions400JSONResponse{Code: session.ErrCodeBadRequest, Message: badMsg}, nil
	}

	res, err := s.session.ListSessions(ctx, viewer, filter)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return ListSessions400JSONResponse(errResp), nil
		}
		return nil, err
	}

	out := make([]TeachingSessionSummary, 0, len(res.Items))
	for _, item := range res.Items {
		out = append(out, toAPISessionSummary(item))
	}
	return ListSessions200JSONResponse{Items: out, TotalCount: res.TotalCount}, nil
}

func (s *Server) GetSessionsCalendarSummary(ctx context.Context, request GetSessionsCalendarSummaryRequestObject) (GetSessionsCalendarSummaryResponseObject, error) {
	viewer, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetSessionsCalendarSummary401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	filter := session.CalendarSummaryFilter{
		From: request.Params.From,
		To:   request.Params.To,
	}
	if request.Params.Tz != nil {
		filter.TZ = *request.Params.Tz
	}
	if request.Params.GroupType != nil {
		filter.GroupType = string(*request.Params.GroupType)
	}
	if request.Params.AcademicGroupId != nil {
		id := uuid.UUID(*request.Params.AcademicGroupId)
		filter.AcademicGroupID = &id
	}
	if request.Params.SpecialGroupId != nil {
		id := uuid.UUID(*request.Params.SpecialGroupId)
		filter.SpecialGroupID = &id
	}
	if request.Params.SubBatchId != nil {
		id := uuid.UUID(*request.Params.SubBatchId)
		filter.SubBatchID = &id
	}
	if request.Params.SubjectId != nil {
		id := uuid.UUID(*request.Params.SubjectId)
		filter.SubjectID = &id
	}
	if request.Params.LifecycleState != nil {
		filter.LifecycleState = string(*request.Params.LifecycleState)
	}
	if request.Params.Q != nil {
		filter.Query = *request.Params.Q
	}
	if request.Params.IncludeContent != nil {
		filter.IncludeContent = *request.Params.IncludeContent
	}

	res, err := s.session.GetCalendarSummary(ctx, viewer, filter)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return GetSessionsCalendarSummary400JSONResponse(errResp), nil
		}
		return nil, err
	}

	days := make([]SessionCalendarDaySummary, 0, len(res.Days))
	for _, d := range res.Days {
		days = append(days, SessionCalendarDaySummary{
			Date:       openapi_types.Date{Time: d.Date},
			TotalCount: d.TotalCount,
			LiveCount:  d.LiveCount,
		})
	}
	return GetSessionsCalendarSummary200JSONResponse{Days: days}, nil
}

func (s *Server) CreateSession(ctx context.Context, request CreateSessionRequestObject) (CreateSessionResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CreateSession401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CreateSession400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	var subjectID *uuid.UUID
	if request.Body.SubjectId != nil {
		id := uuid.UUID(*request.Body.SubjectId)
		subjectID = &id
	}
	audiences := toSessionAcademicAudiences(request.Body.Audiences)
	var specialIDs []uuid.UUID
	if request.Body.SpecialGroupIds != nil {
		specialIDs = toUUIDSlice(*request.Body.SpecialGroupIds)
	}

	created, err := s.session.CreateSession(ctx, actor, session.CreateSessionInput{
		Title:           request.Body.Title,
		GroupType:       string(request.Body.GroupType),
		SubjectID:       subjectID,
		Audiences:       audiences,
		SpecialGroupIDs: specialIDs,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return CreateSession400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CreateSession403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return CreateSession404JSONResponse(errResp), nil
		case http.StatusConflict:
			return CreateSession409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.create", "teaching_session", created.ID.String(), audit.OutcomeSuccess, map[string]any{
		"anchor_id":  created.AnchorID,
		"group_type": created.GroupType,
	})
	return CreateSession201JSONResponse(toAPISessionDetail(created)), nil
}

func (s *Server) GetSessionBySlug(ctx context.Context, request GetSessionBySlugRequestObject) (GetSessionBySlugResponseObject, error) {
	viewer, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetSessionBySlug401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	detail, err := s.session.GetSessionBySlug(ctx, viewer, request.Slug)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return GetSessionBySlug403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return GetSessionBySlug404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	return GetSessionBySlug200JSONResponse(toAPISessionDetail(detail)), nil
}

func (s *Server) UpdateSession(ctx context.Context, request UpdateSessionRequestObject) (UpdateSessionResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return UpdateSession401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return UpdateSession400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	updated, err := s.session.UpdateSession(ctx, actor, request.Slug, session.UpdateSessionInput{
		Title: request.Body.Title,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return UpdateSession400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return UpdateSession403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return UpdateSession404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.update", "teaching_session", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"anchor_id": updated.AnchorID,
	})
	return UpdateSession200JSONResponse(toAPISessionDetail(updated)), nil
}

func (s *Server) DeleteSession(ctx context.Context, request DeleteSessionRequestObject) (DeleteSessionResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return DeleteSession401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	if err := s.session.DeleteSession(ctx, actor, request.Slug); err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return DeleteSession400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return DeleteSession403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return DeleteSession404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.delete", "teaching_session", request.Slug, audit.OutcomeSuccess, nil)
	return DeleteSession200JSONResponse{Status: StatusResponseStatusOk}, nil
}

func (s *Server) EndSession(ctx context.Context, request EndSessionRequestObject) (EndSessionResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return EndSession401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	ended, err := s.session.EndSession(ctx, actor, request.Slug)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return EndSession403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return EndSession404JSONResponse(errResp), nil
		case http.StatusConflict:
			return EndSession409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.end", "teaching_session", ended.ID.String(), audit.OutcomeSuccess, map[string]any{
		"anchor_id": ended.AnchorID,
	})
	return EndSession200JSONResponse(toAPISessionDetail(ended)), nil
}

func (s *Server) UpdateSessionGroups(ctx context.Context, request UpdateSessionGroupsRequestObject) (UpdateSessionGroupsResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return UpdateSessionGroups401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return UpdateSessionGroups400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	audiences := toSessionAcademicAudiences(request.Body.Audiences)
	var specialIDs []uuid.UUID
	if request.Body.SpecialGroupIds != nil {
		specialIDs = toUUIDSlice(*request.Body.SpecialGroupIds)
	}

	updated, err := s.session.UpdateParticipants(ctx, actor, request.Slug, session.UpdateParticipantsInput{
		Audiences:       audiences,
		SpecialGroupIDs: specialIDs,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return UpdateSessionGroups400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return UpdateSessionGroups403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return UpdateSessionGroups404JSONResponse(errResp), nil
		case http.StatusConflict:
			return UpdateSessionGroups409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.participants.update", "teaching_session", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"anchor_id": updated.AnchorID,
	})
	return UpdateSessionGroups200JSONResponse(toAPISessionDetail(updated)), nil
}

func (s *Server) RemoveSessionGroup(ctx context.Context, request RemoveSessionGroupRequestObject) (RemoveSessionGroupResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return RemoveSessionGroup401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	updated, err := s.session.RemoveSessionGroup(ctx, actor, request.Slug, uuid.UUID(request.GroupId))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return RemoveSessionGroup400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return RemoveSessionGroup403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return RemoveSessionGroup404JSONResponse(errResp), nil
		case http.StatusConflict:
			return RemoveSessionGroup409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.participants.update", "teaching_session", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"removed_group_id": uuid.UUID(request.GroupId).String(),
	})
	return RemoveSessionGroup200JSONResponse(toAPISessionDetail(updated)), nil
}

func (s *Server) CreateSessionTextBlock(ctx context.Context, request CreateSessionTextBlockRequestObject) (CreateSessionTextBlockResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CreateSessionTextBlock401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CreateSessionTextBlock400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	created, err := s.session.CreateTextBlock(ctx, actor, request.Slug, request.Body.Content)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return CreateSessionTextBlock400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CreateSessionTextBlock403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return CreateSessionTextBlock404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.blocks.create", "session_text_block", created.ID.String(), audit.OutcomeSuccess, map[string]any{
		"session_id": created.SessionID.String(),
	})
	return CreateSessionTextBlock201JSONResponse(toAPITextBlock(created)), nil
}

func (s *Server) UpdateSessionTextBlock(ctx context.Context, request UpdateSessionTextBlockRequestObject) (UpdateSessionTextBlockResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return UpdateSessionTextBlock401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return UpdateSessionTextBlock400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	updated, err := s.session.UpdateTextBlock(ctx, actor, request.Slug, uuid.UUID(request.BlockId), request.Body.Content)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return UpdateSessionTextBlock400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return UpdateSessionTextBlock403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return UpdateSessionTextBlock404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.blocks.update", "session_text_block", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"session_id": updated.SessionID.String(),
	})
	return UpdateSessionTextBlock200JSONResponse(toAPITextBlock(updated)), nil
}

func (s *Server) ReorderSessionTextBlocks(ctx context.Context, request ReorderSessionTextBlocksRequestObject) (ReorderSessionTextBlocksResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ReorderSessionTextBlocks401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return ReorderSessionTextBlocks400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	blocks, err := s.session.ReorderTextBlocks(ctx, actor, request.Slug, toUUIDSlice(request.Body.BlockIds))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return ReorderSessionTextBlocks400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return ReorderSessionTextBlocks403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return ReorderSessionTextBlocks404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	out := make([]SessionTextBlock, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, toAPITextBlock(b))
	}
	s.recordActorAudit(ctx, actor, "session.blocks.reorder", "teaching_session", request.Slug, audit.OutcomeSuccess, map[string]any{
		"block_count": len(blocks),
	})
	return ReorderSessionTextBlocks200JSONResponse{Items: out}, nil
}

func (s *Server) DeleteSessionTextBlock(ctx context.Context, request DeleteSessionTextBlockRequestObject) (DeleteSessionTextBlockResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return DeleteSessionTextBlock401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	if err := s.session.DeleteTextBlock(ctx, actor, request.Slug, uuid.UUID(request.BlockId)); err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return DeleteSessionTextBlock403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return DeleteSessionTextBlock404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.blocks.delete", "session_text_block", uuid.UUID(request.BlockId).String(), audit.OutcomeSuccess, map[string]any{
		"session_slug": request.Slug,
	})
	return DeleteSessionTextBlock200JSONResponse{Status: StatusResponseStatusOk}, nil
}

func (s *Server) CreateMaterialSection(ctx context.Context, request CreateMaterialSectionRequestObject) (CreateMaterialSectionResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CreateMaterialSection401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CreateMaterialSection400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	created, err := s.session.CreateMaterialSection(ctx, actor, request.Slug, request.Body.Name)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return CreateMaterialSection400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CreateMaterialSection403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return CreateMaterialSection404JSONResponse(errResp), nil
		case http.StatusConflict:
			return CreateMaterialSection409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.materials.section.create", "material_section", created.ID.String(), audit.OutcomeSuccess, map[string]any{
		"session_id": created.SessionID.String(),
		"name":       created.Name,
	})
	return CreateMaterialSection201JSONResponse(toAPIMaterialSection(created)), nil
}

func (s *Server) RenameMaterialSection(ctx context.Context, request RenameMaterialSectionRequestObject) (RenameMaterialSectionResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return RenameMaterialSection401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return RenameMaterialSection400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	updated, err := s.session.RenameMaterialSection(ctx, actor, request.Slug, uuid.UUID(request.SectionId), request.Body.Name)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return RenameMaterialSection400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return RenameMaterialSection403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return RenameMaterialSection404JSONResponse(errResp), nil
		case http.StatusConflict:
			return RenameMaterialSection409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.materials.section.rename", "material_section", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"session_id": updated.SessionID.String(),
		"name":       updated.Name,
	})
	return RenameMaterialSection200JSONResponse(toAPIMaterialSection(updated)), nil
}

func (s *Server) DeleteMaterialSection(ctx context.Context, request DeleteMaterialSectionRequestObject) (DeleteMaterialSectionResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return DeleteMaterialSection401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	if err := s.session.DeleteMaterialSection(ctx, actor, request.Slug, uuid.UUID(request.SectionId)); err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return DeleteMaterialSection403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return DeleteMaterialSection404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.materials.section.delete", "material_section", uuid.UUID(request.SectionId).String(), audit.OutcomeSuccess, map[string]any{
		"session_slug": request.Slug,
	})
	return DeleteMaterialSection200JSONResponse{Status: StatusResponseStatusOk}, nil
}

func (s *Server) PresignFileUpload(ctx context.Context, request PresignFileUploadRequestObject) (PresignFileUploadResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return PresignFileUpload401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return PresignFileUpload400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	var sectionID *uuid.UUID
	if request.Body.MaterialSectionId != nil {
		id := uuid.UUID(*request.Body.MaterialSectionId)
		sectionID = &id
	}
	var replaceFileID *uuid.UUID
	if request.Body.ReplaceFileId != nil {
		id := uuid.UUID(*request.Body.ReplaceFileId)
		replaceFileID = &id
	}

	res, err := s.storage.PresignUpload(ctx, actor, storage.PresignUploadInput{
		SessionID:         uuid.UUID(request.Body.SessionId),
		MaterialSectionID: sectionID,
		SectionName:       request.Body.SectionName,
		Filename:          request.Body.Filename,
		ContentType:       request.Body.ContentType,
		SizeBytes:         request.Body.SizeBytes,
		SHA256Hex:         request.Body.Sha256Hex,
		ReplaceFileID:     replaceFileID,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			s.metrics.incUpload("failed")
			return nil, err
		}
		s.metrics.incUpload("rejected")
		switch status {
		case http.StatusBadRequest:
			return PresignFileUpload400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return PresignFileUpload403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return PresignFileUpload404JSONResponse(errResp), nil
		case http.StatusConflict:
			return PresignFileUpload409JSONResponse(errResp), nil
		case http.StatusServiceUnavailable:
			return PresignFileUpload503JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.metrics.incUpload("presigned")
	s.recordActorAudit(ctx, actor, "session.materials.file.presign", "file_object", res.FileID.String(), audit.OutcomeSuccess, map[string]any{
		"material_section_id": res.MaterialSectionID.String(),
		"filename":            request.Body.Filename,
	})
	return PresignFileUpload200JSONResponse{
		FileId:            openapi_types.UUID(res.FileID),
		MaterialSectionId: openapi_types.UUID(res.MaterialSectionID),
		ObjectKey:         res.ObjectKey,
		UploadUrl:         res.UploadURL,
		Method:            res.Method,
		ExpiresAt:         res.ExpiresAt,
	}, nil
}

func (s *Server) CompleteFileUpload(ctx context.Context, request CompleteFileUploadRequestObject) (CompleteFileUploadResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CompleteFileUpload401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CompleteFileUpload400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}
	if w, hasWriter := responseWriterFromContext(ctx); hasWriter {
		// Extend write deadline so streaming SHA-256 verification on large S3 objects does not time out mid-request.
		if deadlineErr := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute)); deadlineErr != nil && !errors.Is(deadlineErr, http.ErrNotSupported) {
			slog.WarnContext(ctx, "extend upload verification write deadline failed", "error", deadlineErr)
		}
	}

	completed, err := s.storage.CompleteUpload(ctx, actor, uuid.UUID(request.Body.FileId))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			s.metrics.incUpload("failed")
			return nil, err
		}
		s.metrics.incUpload("rejected")
		switch status {
		case http.StatusBadRequest:
			return CompleteFileUpload400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CompleteFileUpload403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return CompleteFileUpload404JSONResponse(errResp), nil
		case http.StatusConflict:
			return CompleteFileUpload409JSONResponse(errResp), nil
		case http.StatusServiceUnavailable:
			return CompleteFileUpload503JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.metrics.incUpload("completed")
	s.recordActorAudit(ctx, actor, "session.materials.file.complete", "file_object", completed.ID.String(), audit.OutcomeSuccess, map[string]any{
		"session_id": completed.SessionID.String(),
		"filename":   completed.Filename,
	})
	return CompleteFileUpload200JSONResponse(toAPIFileObject(completed)), nil
}

func (s *Server) PresignFileDownload(ctx context.Context, request PresignFileDownloadRequestObject) (PresignFileDownloadResponseObject, error) {
	viewer, ok := auth.SessionFromContext(ctx)
	if !ok {
		return PresignFileDownload401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	res, err := s.storage.PresignDownload(ctx, viewer, uuid.UUID(request.Id))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return PresignFileDownload403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return PresignFileDownload404JSONResponse(errResp), nil
		case http.StatusServiceUnavailable:
			return PresignFileDownload503JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	return PresignFileDownload200JSONResponse{
		FileId:      openapi_types.UUID(res.FileID),
		Filename:    res.Filename,
		ContentType: res.ContentType,
		SizeBytes:   res.SizeBytes,
		DownloadUrl: res.DownloadURL,
		ExpiresAt:   res.ExpiresAt,
	}, nil
}

func (s *Server) MoveFileObject(ctx context.Context, request MoveFileObjectRequestObject) (MoveFileObjectResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return MoveFileObject401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return MoveFileObject400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	moved, err := s.storage.MoveFile(ctx, actor, uuid.UUID(request.Id), uuid.UUID(request.Body.TargetSectionId))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return MoveFileObject400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return MoveFileObject403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return MoveFileObject404JSONResponse(errResp), nil
		case http.StatusConflict:
			return MoveFileObject409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.materials.file.move", "file_object", moved.ID.String(), audit.OutcomeSuccess, map[string]any{
		"target_section_id": moved.MaterialSectionID.String(),
	})
	return MoveFileObject200JSONResponse(toAPIFileObject(moved)), nil
}

func (s *Server) DeleteFileObject(ctx context.Context, request DeleteFileObjectRequestObject) (DeleteFileObjectResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return DeleteFileObject401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	if err := s.storage.DeleteFile(ctx, actor, uuid.UUID(request.Id)); err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusForbidden:
			return DeleteFileObject403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return DeleteFileObject404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}
	s.recordActorAudit(ctx, actor, "session.materials.file.delete", "file_object", uuid.UUID(request.Id).String(), audit.OutcomeSuccess, nil)
	return DeleteFileObject200JSONResponse{Status: StatusResponseStatusOk}, nil
}

func toAPISessionSummary(s session.SessionSummary) TeachingSessionSummary {
	var subID *openapi_types.UUID
	if s.SubjectID != nil {
		id := openapi_types.UUID(*s.SubjectID)
		subID = &id
	}
	groups := make([]SessionGroupSummary, 0, len(s.Groups))
	for _, g := range s.Groups {
		var sbRef *SubBatchRef
		if g.SubBatch != nil {
			sbRef = &SubBatchRef{
				Id:   openapi_types.UUID(g.SubBatch.ID),
				Name: g.SubBatch.Name,
			}
		}
		groups = append(groups, SessionGroupSummary{
			Id:        openapi_types.UUID(g.ID),
			AnchorId:  g.AnchorID,
			Slug:      g.Slug,
			Name:      g.Name,
			GroupType: SessionGroupType(g.GroupType),
			SubBatch:  sbRef,
		})
	}
	return TeachingSessionSummary{
		Id:             openapi_types.UUID(s.ID),
		AnchorId:       s.AnchorID,
		Slug:           s.Slug,
		Title:          s.Title,
		GroupType:      SessionGroupType(s.GroupType),
		SubjectId:      subID,
		SubjectCode:    s.SubjectCode,
		SubjectName:    s.SubjectName,
		InstructorId:   openapi_types.UUID(s.InstructorID),
		InstructorName: s.InstructorName,
		LifecycleState: SessionLifecycleState(s.LifecycleState),
		StartedAt:      s.StartedAt,
		EndedAt:        s.EndedAt,
		EditableUntil:  s.EditableUntil,
		CreatedAt:      s.CreatedAt,
		UpdatedAt:      s.UpdatedAt,
		Groups:         groups,
	}
}

func toAPITextBlock(b session.TextBlock) SessionTextBlock {
	return SessionTextBlock{
		Id:        openapi_types.UUID(b.ID),
		SessionId: openapi_types.UUID(b.SessionID),
		Position:  b.Position,
		Content:   b.Content,
		CreatedAt: b.CreatedAt,
		UpdatedAt: b.UpdatedAt,
	}
}

func toAPIFileObject(f storage.FileObject) FileObject {
	return FileObject{
		Id:                openapi_types.UUID(f.ID),
		MaterialSectionId: openapi_types.UUID(f.MaterialSectionID),
		SessionId:         openapi_types.UUID(f.SessionID),
		Filename:          f.Filename,
		ContentType:       f.ContentType,
		SizeBytes:         f.SizeBytes,
		Sha256Hex:         f.SHA256Hex,
		UploadStatus:      FileUploadStatus(f.UploadStatus),
		UploadedBy:        openapi_types.UUID(f.UploadedBy),
		CreatedAt:         f.CreatedAt,
		CompletedAt:       f.CompletedAt,
	}
}

func toAPIMaterialSection(sec session.MaterialSection) MaterialSection {
	files := make([]FileObject, 0, len(sec.Files))
	for _, f := range sec.Files {
		files = append(files, toAPIFileObject(f))
	}
	return MaterialSection{
		Id:        openapi_types.UUID(sec.ID),
		SessionId: openapi_types.UUID(sec.SessionID),
		Name:      sec.Name,
		Files:     files,
		CreatedAt: sec.CreatedAt,
		UpdatedAt: sec.UpdatedAt,
	}
}

func toAPISessionDetail(d session.SessionDetail) TeachingSessionDetail {
	sum := toAPISessionSummary(d.SessionSummary)
	blocks := make([]SessionTextBlock, 0, len(d.TextBlocks))
	for _, b := range d.TextBlocks {
		blocks = append(blocks, toAPITextBlock(b))
	}
	sections := make([]MaterialSection, 0, len(d.MaterialSections))
	for _, sec := range d.MaterialSections {
		sections = append(sections, toAPIMaterialSection(sec))
	}
	return TeachingSessionDetail{
		Id:               sum.Id,
		AnchorId:         sum.AnchorId,
		Slug:             sum.Slug,
		Title:            sum.Title,
		GroupType:        sum.GroupType,
		SubjectId:        sum.SubjectId,
		SubjectCode:      sum.SubjectCode,
		SubjectName:      sum.SubjectName,
		InstructorId:     sum.InstructorId,
		InstructorName:   sum.InstructorName,
		LifecycleState:   sum.LifecycleState,
		StartedAt:        sum.StartedAt,
		EndedAt:          sum.EndedAt,
		EditableUntil:    sum.EditableUntil,
		CreatedAt:        sum.CreatedAt,
		UpdatedAt:        sum.UpdatedAt,
		Groups:           sum.Groups,
		TextBlocks:       blocks,
		MaterialSections: sections,
	}
}

func parseListSessionsFilter(params ListSessionsParams) (session.ListSessionsFilter, string) {
	filter := session.ListSessionsFilter{
		AcademicGroupID: uuidPtrFromOpenAPI(params.AcademicGroupId),
		SpecialGroupID:  uuidPtrFromOpenAPI(params.SpecialGroupId),
		SubBatchID:      uuidPtrFromOpenAPI(params.SubBatchId),
		SubjectID:       uuidPtrFromOpenAPI(params.SubjectId),
		From:            params.From,
		To:              params.To,
		Limit:           100,
	}
	if params.GroupType != nil {
		filter.GroupType = string(*params.GroupType)
	}
	if params.LifecycleState != nil {
		filter.LifecycleState = string(*params.LifecycleState)
	}
	if params.Q != nil {
		filter.Query = *params.Q
	}
	if params.IncludeContent != nil {
		filter.IncludeContent = *params.IncludeContent
	}
	if params.Limit != nil {
		if *params.Limit < 1 || *params.Limit > 200 {
			return session.ListSessionsFilter{}, "limit must be between 1 and 200"
		}
		filter.Limit = *params.Limit
	}
	if params.Offset != nil {
		if *params.Offset < 0 {
			return session.ListSessionsFilter{}, "offset must be >= 0"
		}
		filter.Offset = *params.Offset
	}
	return filter, ""
}

func uuidPtrFromOpenAPI(raw *openapi_types.UUID) *uuid.UUID {
	if raw == nil {
		return nil
	}
	id := uuid.UUID(*raw)
	return &id
}

func toSessionAcademicAudiences(raw *[]SessionAcademicAudienceInput) []session.AcademicAudienceInput {
	if raw == nil || len(*raw) == 0 {
		return nil
	}
	out := make([]session.AcademicAudienceInput, 0, len(*raw))
	for _, item := range *raw {
		out = append(out, session.AcademicAudienceInput{
			AcademicGroupID: uuid.UUID(item.AcademicGroupId),
			SubBatchID:      uuidPtrFromOpenAPI(item.SubBatchId),
		})
	}
	return out
}
