package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
)

type csvDownloadResponse struct {
	filename string
	content  string
}

func (r csvDownloadResponse) VisitDownloadImportTemplateResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", r.filename))
	w.Header().Set("Content-Length", strconv.Itoa(len(r.content)))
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

	if request.Params.Format != nil && !request.Params.Format.Valid() {
		return DownloadImportTemplate400JSONResponse{
			Code:    csvimport.ErrCodeBadRequest,
			Message: "Template format must be csv or xlsx",
		}, nil
	}

	pinnedTiers, tierErrMsg := extractTierFilters(ctx, request.Params.Tier)
	if tierErrMsg != "" {
		return DownloadImportTemplate400JSONResponse{Code: "BAD_REQUEST", Message: tierErrMsg}, nil
	}

	if request.Params.Format != nil && *request.Params.Format == Xlsx {
		filename, content, err := s.csvImport.DownloadTemplateXLSX(ctx, session.ActiveRole, csvimport.Operation(request.Operation), pinnedTiers)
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
		disposition := fmt.Sprintf("attachment; filename=%q", filename)
		return DownloadImportTemplate200ApplicationvndOpenxmlformatsOfficedocumentSpreadsheetmlSheetResponse{
			Body: bytes.NewReader(content),
			Headers: DownloadImportTemplate200ResponseHeaders{
				ContentDisposition: &disposition,
			},
			ContentLength: int64(len(content)),
		}, nil
	}

	filename, content, err := s.csvImport.DownloadTemplate(ctx, session.ActiveRole, csvimport.Operation(request.Operation), pinnedTiers)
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

func (s *Server) ParseSpreadsheetImport(ctx context.Context, request ParseSpreadsheetImportRequestObject) (ParseSpreadsheetImportResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ParseSpreadsheetImport401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return ParseSpreadsheetImport400JSONResponse{
			Code:    csvimport.ErrCodeBadRequest,
			Message: "Multipart form body is required",
		}, nil
	}

	select {
	case s.spreadsheetParseCh <- struct{}{}:
		defer func() { <-s.spreadsheetParseCh }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	const maxSpreadsheetInMemoryBytes = 1 << 20 // 1 MiB in RAM; remainder spills to temp file.
	form, err := request.Body.ReadForm(maxSpreadsheetInMemoryBytes)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return ParseSpreadsheetImport400JSONResponse{
				Code:    csvimport.ErrCodeCSVLimitExceeded,
				Message: "Uploaded spreadsheet exceeds 5 MiB size limit",
			}, nil
		}
		return ParseSpreadsheetImport400JSONResponse{
			Code:    csvimport.ErrCodeInvalidSpreadsheet,
			Message: "Invalid multipart spreadsheet upload",
		}, nil
	}
	defer func() {
		if remErr := form.RemoveAll(); remErr != nil {
			s.logger.Warn("remove temporary multipart spreadsheet files", "error", remErr)
		}
	}()

	fileHeader, sheetName, badResp := extractSpreadsheetUpload(form)
	if badResp != nil {
		return *badResp, nil
	}

	uploadedFile, openErr := fileHeader.Open()
	if openErr != nil {
		return ParseSpreadsheetImport400JSONResponse{
			Code:    csvimport.ErrCodeInvalidSpreadsheet,
			Message: "Unable to open uploaded spreadsheet",
		}, nil
	}
	defer func() {
		if closeErr := uploadedFile.Close(); closeErr != nil {
			s.logger.Warn("close uploaded spreadsheet part", "error", closeErr)
		}
	}()

	res, parseErr := s.csvImport.ParseSpreadsheet(ctx, session.ActiveRole, uploadedFile, sheetName)
	if parseErr != nil {
		s.metrics.incImport("parse", "error")
		return mapSpreadsheetParseError(parseErr)
	}

	s.metrics.incImport("parse", "success")
	return ParseSpreadsheetImport200JSONResponse{
		SheetNames:    res.SheetNames,
		SelectedSheet: res.SelectedSheet,
		CsvText:       res.CSVText,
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

	opts := toImportOptions(request.Body.ColumnMapping, request.Body.Defaults, request.Body.SkipAlreadyOnboarded)
	res, err := s.csvImport.Preflight(ctx, session.ActiveRole, csvimport.Operation(request.Body.Operation), request.Body.CsvText, groupIDs, opts)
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

	opts := toImportOptions(request.Body.ColumnMapping, request.Body.Defaults, request.Body.SkipAlreadyOnboarded)
	confirmAutoCreateSubBatches := false
	if request.Body.ConfirmAutoCreateSubBatches != nil {
		confirmAutoCreateSubBatches = *request.Body.ConfirmAutoCreateSubBatches
	}
	res, err := s.csvImport.Execute(
		ctx,
		session.ActiveRole,
		csvimport.Operation(request.Body.Operation),
		request.Body.CsvText,
		groupIDs,
		request.Body.ConfirmAutoCreateGroups,
		confirmAutoCreateSubBatches,
		opts,
	)
	if err != nil {
		s.metrics.incImport("commit", "error")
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

	s.metrics.incImport("commit", "success")
	s.recordActorAudit(ctx, session, "csv_import.execute", "csv_import", string(res.Operation), audit.OutcomeSuccess, map[string]any{
		"operation":             string(res.Operation),
		"total_rows":            res.TotalRows,
		"succeeded_rows":        res.SucceededRows,
		"skipped_existing_rows": res.SkippedExistingRows,
		"failed_rows":           res.FailedRows,
		"created_groups_count":  len(res.CreatedGroups),
	})
	return ExecuteImport200JSONResponse(toAPIImportExecuteResponse(res)), nil
}

func toImportOptions(colMap *map[string]string, defaults *ImportDefaults, skipExisting *bool) csvimport.ImportOptions {
	var opts csvimport.ImportOptions
	if colMap != nil {
		opts.ColumnMapping = *colMap
	}
	if skipExisting != nil {
		opts.SkipAlreadyOnboarded = *skipExisting
	}
	if defaults != nil {
		if defaults.DefaultTiers != nil {
			opts.Defaults.DefaultTiers = map[string]*string(*defaults.DefaultTiers)
		}
		opts.Defaults.StartedAt = defaults.StartedAt
		opts.Defaults.EffectiveAt = defaults.EffectiveAt
		if defaults.EffectiveFrom != nil {
			t := time.Time(defaults.EffectiveFrom.Time)
			opts.Defaults.EffectiveFrom = &t
		}
		if defaults.EffectiveTo != nil {
			t := time.Time(defaults.EffectiveTo.Time)
			opts.Defaults.EffectiveTo = &t
		}
	}
	return opts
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

	sbPreviews := make([]AutoCreateSubBatchPreview, 0, len(res.AutoCreateSubBatches))
	for _, sb := range res.AutoCreateSubBatches {
		sbPreviews = append(sbPreviews, AutoCreateSubBatchPreview{
			AcademicGroupId:    sb.AcademicGroupID,
			CanonicalKey:       sb.CanonicalKey,
			AcademicGroupLabel: sb.AcademicGroupLabel,
			SubBatchName:       sb.SubBatchName,
		})
	}

	var transitionsPtr *[]CohortTransitionSummary
	if res.Operation == csvimport.OpProgression {
		transitions := make([]CohortTransitionSummary, 0, len(res.CohortTransitions))
		for _, ct := range res.CohortTransitions {
			transitions = append(transitions, CohortTransitionSummary{
				TargetGroupId:  ct.TargetGroupID,
				TargetLabel:    ct.TargetLabel,
				StudentCount:   ct.StudentCount,
				IsIntakeChange: ct.IsIntakeChange,
			})
		}
		transitionsPtr = &transitions
	}

	rows := make([]ImportPreflightRow, 0, len(res.Rows))
	for _, r := range res.Rows {
		var vals *map[string]string
		if r.Values != nil {
			v := r.Values
			vals = &v
		}
		rows = append(rows, ImportPreflightRow{
			RowNumber:    r.RowNumber,
			Status:       ImportPreflightRowStatus(r.Status),
			Values:       vals,
			ErrorCode:    r.ErrorCode,
			ErrorMessage: r.ErrorMessage,
		})
	}

	ignored := res.IgnoredColumns
	if ignored == nil {
		ignored = []string{}
	}

	return ImportPreflightResponse{
		Operation:            CsvOperation(res.Operation),
		Headers:              res.Headers,
		IgnoredColumns:       ignored,
		TotalRows:            res.TotalRows,
		ValidRows:            res.ValidRows,
		SkippedExistingRows:  res.SkippedExistingRows,
		InvalidRows:          res.InvalidRows,
		PreviewTruncated:     res.PreviewTruncated,
		AutoCreateGroups:     previews,
		AutoCreateSubBatches: &sbPreviews,
		CohortTransitions:    transitionsPtr,
		Rows:                 rows,
	}
}

func toAPIImportExecuteResponse(res csvimport.ExecuteResult) ImportExecuteResponse {
	createdGroups := make([]AcademicGroup, 0, len(res.CreatedGroups))
	for _, g := range res.CreatedGroups {
		createdGroups = append(createdGroups, toAPIAcademicGroup(g))
	}

	results := make([]ImportExecuteRow, 0, len(res.Results))
	for _, r := range res.Results {
		var vals *map[string]string
		if r.Values != nil {
			v := r.Values
			vals = &v
		}
		results = append(results, ImportExecuteRow{
			RowNumber:    r.RowNumber,
			Status:       ImportExecuteRowStatus(r.Status),
			Values:       vals,
			ErrorCode:    r.ErrorCode,
			ErrorMessage: r.ErrorMessage,
		})
	}

	ignored := res.IgnoredColumns
	if ignored == nil {
		ignored = []string{}
	}

	return ImportExecuteResponse{
		Operation:           CsvOperation(res.Operation),
		IgnoredColumns:      ignored,
		TotalRows:           res.TotalRows,
		SucceededRows:       res.SucceededRows,
		SkippedExistingRows: res.SkippedExistingRows,
		FailedRows:          res.FailedRows,
		CreatedGroups:       createdGroups,
		Results:             results,
		ErrorCsv:            res.ErrorCSV,
	}
}

func extractSpreadsheetUpload(form *multipart.Form) (*multipart.FileHeader, string, *ParseSpreadsheetImport400JSONResponse) {
	files := form.File["file"]
	if len(files) == 0 {
		return nil, "", &ParseSpreadsheetImport400JSONResponse{
			Code:    csvimport.ErrCodeInvalidSpreadsheet,
			Message: "Multipart field 'file' is required",
		}
	}
	fileHeader := files[0]
	if ext := filepath.Ext(strings.TrimSpace(fileHeader.Filename)); !strings.EqualFold(ext, ".xlsx") {
		return nil, "", &ParseSpreadsheetImport400JSONResponse{
			Code:    csvimport.ErrCodeInvalidSpreadsheet,
			Message: "Only .xlsx spreadsheets are supported",
		}
	}
	if fileHeader.Size > csvimport.MaxCSVBytes {
		return nil, "", &ParseSpreadsheetImport400JSONResponse{
			Code:    csvimport.ErrCodeCSVLimitExceeded,
			Message: fmt.Sprintf("Spreadsheet exceeds %d bytes (5 MiB) limit", csvimport.MaxCSVBytes),
		}
	}
	sheetName := ""
	if vals := form.Value["sheet_name"]; len(vals) > 0 {
		sheetName = vals[0]
	}
	return fileHeader, sheetName, nil
}

func mapSpreadsheetParseError(parseErr error) (ParseSpreadsheetImportResponseObject, error) {
	status, errResp, handled := mapDomainError(parseErr)
	if !handled {
		return nil, parseErr
	}
	if csvErr, ok := errors.AsType[*csvimport.AmbiguousWorkbookSheetsError](parseErr); ok && len(csvErr.SheetNames) > 0 {
		details := map[string]any{"sheet_names": csvErr.SheetNames}
		errResp.Details = &details
	}
	switch status {
	case http.StatusBadRequest:
		return ParseSpreadsheetImport400JSONResponse(errResp), nil
	case http.StatusForbidden:
		return ParseSpreadsheetImport403JSONResponse(errResp), nil
	default:
		return nil, parseErr
	}
}
