package api

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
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
