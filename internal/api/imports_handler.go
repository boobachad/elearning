package api

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

type csvDownloadResponse struct {
	filename string
	content  string
}

func (r csvDownloadResponse) VisitDownloadImportTemplateResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", r.filename))
	w.Header().Set("Content-Length", fmt.Sprint(len(r.content)))
	w.WriteHeader(http.StatusOK)
	_, err := io.WriteString(w, r.content)
	return err
}

func (s *Server) ListImportTemplates(ctx context.Context, _ ListImportTemplatesRequestObject) (ListImportTemplatesResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ListImportTemplates401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	templates, err := s.csvImport.ListTemplates(ctx, session.ActiveRole)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusForbidden {
			return ListImportTemplates403JSONResponse(errResp), nil
		}
		return nil, err
	}

	items := make([]ImportTemplate, 0, len(templates))
	for _, t := range templates {
		items = append(items, ImportTemplate{
			Operation:                CsvOperation(t.Operation),
			Label:                    t.Label,
			Description:              t.Description,
			Headers:                  t.Headers,
			RequiresAcademicGroupIds: t.RequiresAcademicGroups,
			SupportsAutoCreateGroups: t.SupportsAutoCreateGroup,
		})
	}
	return ListImportTemplates200JSONResponse{Items: items}, nil
}

func (s *Server) DownloadImportTemplate(ctx context.Context, request DownloadImportTemplateRequestObject) (DownloadImportTemplateResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return DownloadImportTemplate401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	filename, content, err := s.csvImport.DownloadTemplate(ctx, session.ActiveRole, csvimport.Operation(request.Operation))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return DownloadImportTemplate400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return DownloadImportTemplate403JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	return csvDownloadResponse{
		filename: filename,
		content:  content,
	}, nil
}

func (s *Server) PreflightImport(ctx context.Context, request PreflightImportRequestObject) (PreflightImportResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return PreflightImport401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return PreflightImport400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	var groupIDs []uuid.UUID
	if request.Body.AcademicGroupIds != nil {
		groupIDs = toUUIDSlice(*request.Body.AcademicGroupIds)
	}

	res, err := s.csvImport.Preflight(ctx, session.ActiveRole, csvimport.Operation(request.Body.Operation), request.Body.CsvText, groupIDs)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return PreflightImport400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return PreflightImport403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return PreflightImport404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	return PreflightImport200JSONResponse(toAPIImportPreflightResponse(res)), nil
}

func (s *Server) ExecuteImport(ctx context.Context, request ExecuteImportRequestObject) (ExecuteImportResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ExecuteImport401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return ExecuteImport400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	var groupIDs []uuid.UUID
	if request.Body.AcademicGroupIds != nil {
		groupIDs = toUUIDSlice(*request.Body.AcademicGroupIds)
	}

	res, err := s.csvImport.Execute(
		ctx,
		session.ActiveRole,
		csvimport.Operation(request.Body.Operation),
		request.Body.CsvText,
		groupIDs,
		request.Body.ConfirmAutoCreateGroups,
	)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return ExecuteImport400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return ExecuteImport403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return ExecuteImport404JSONResponse(errResp), nil
		case http.StatusConflict:
			return ExecuteImport409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "csv_import.execute", "csv_import", string(res.Operation), audit.OutcomeSuccess, map[string]any{
		"operation":            string(res.Operation),
		"total_rows":           res.TotalRows,
		"succeeded_rows":       res.SucceededRows,
		"failed_rows":          res.FailedRows,
		"created_groups_count": len(res.CreatedGroups),
	})
	return ExecuteImport200JSONResponse(toAPIImportExecuteResponse(res)), nil
}

func toAPIImportPreflightResponse(res csvimport.PreflightResult) ImportPreflightResponse {
	previews := make([]AutoCreateGroupPreview, 0, len(res.AutoCreateGroups))
	for _, g := range res.AutoCreateGroups {
		var effTo *openapi_types.Date
		if g.EffectiveTo != nil {
			d := openapi_types.Date{Time: *g.EffectiveTo}
			effTo = &d
		}
		previews = append(previews, AutoCreateGroupPreview{
			CanonicalKey:  g.CanonicalKey,
			Label:         g.Label,
			Tiers:         TierValueMap(g.Tiers),
			EffectiveFrom: openapi_types.Date{Time: g.EffectiveFrom},
			EffectiveTo:   effTo,
		})
	}

	rows := make([]ImportPreflightRow, 0, len(res.Rows))
	for _, r := range res.Rows {
		rows = append(rows, ImportPreflightRow{
			RowNumber:    r.RowNumber,
			Status:       ImportPreflightRowStatus(r.Status),
			Values:       r.Values,
			ErrorCode:    r.ErrorCode,
			ErrorMessage: r.ErrorMessage,
		})
	}

	return ImportPreflightResponse{
		Operation:        CsvOperation(res.Operation),
		Headers:          res.Headers,
		TotalRows:        res.TotalRows,
		ValidRows:        res.ValidRows,
		InvalidRows:      res.InvalidRows,
		AutoCreateGroups: previews,
		Rows:             rows,
	}
}

func toAPIImportExecuteResponse(res csvimport.ExecuteResult) ImportExecuteResponse {
	createdGroups := make([]AcademicGroup, 0, len(res.CreatedGroups))
	for _, g := range res.CreatedGroups {
		createdGroups = append(createdGroups, toAPIAcademicGroup(g))
	}

	results := make([]ImportExecuteRow, 0, len(res.Results))
	for _, r := range res.Results {
		results = append(results, ImportExecuteRow{
			RowNumber:    r.RowNumber,
			Status:       ImportExecuteRowStatus(r.Status),
			Values:       r.Values,
			ErrorCode:    r.ErrorCode,
			ErrorMessage: r.ErrorMessage,
		})
	}

	return ImportExecuteResponse{
		Operation:     CsvOperation(res.Operation),
		TotalRows:     res.TotalRows,
		SucceededRows: res.SucceededRows,
		FailedRows:    res.FailedRows,
		CreatedGroups: createdGroups,
		Results:       results,
		ErrorCsv:      res.ErrorCSV,
	}
}
