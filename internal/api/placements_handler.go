package api

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
)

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
