package csvimport

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
)

// Service executes the 5-stage CSV bulk import pipeline over PostgreSQL 17.
type Service struct {
	pool     *pgxpool.Pool
	queries  *db.Queries
	academic *academic.Service
	loc      *time.Location
}

// NewService constructs a concrete CSV import Service with an explicit institution location.
func NewService(pool *pgxpool.Pool, academicSvc *academic.Service, loc *time.Location) (*Service, error) {
	if loc == nil {
		return nil, errors.New("csvimport.NewService: institution location is required")
	}
	return &Service{
		pool:     pool,
		queries:  db.New(pool),
		academic: academicSvc,
		loc:      loc,
	}, nil
}

// ListTemplates returns metadata and dynamic hierarchy headers for all 9 bulk import operations.
func (s *Service) ListTemplates(ctx context.Context, actorRole auth.Role) ([]Template, error) {
	if err := ensureAnyImportCapability(actorRole); err != nil {
		return nil, err
	}

	cfg, err := s.academic.GetHierarchy(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]Template, 0, len(AllOperations))
	for _, op := range AllOperations {
		out = append(out, buildTemplate(op, cfg.Levels))
	}
	return out, nil
}

// ParseSpreadsheet enforces import authorization and parses a bounded .xlsx workbook into normalized CSV text.
func (s *Service) ParseSpreadsheet(_ context.Context, actorRole auth.Role, r io.Reader, sheetName string) (ParseSpreadsheetResult, error) {
	if err := ensureAnyImportCapability(actorRole); err != nil {
		return ParseSpreadsheetResult{}, err
	}
	return ParseSpreadsheet(r, sheetName)
}

// DownloadTemplate builds a UTF-8 BOM-prefixed CSV header template for op,
// omitting any hierarchy tier keys pinned in pinnedTiers.
func (s *Service) DownloadTemplate(ctx context.Context, actorRole auth.Role, op Operation, pinnedTiers map[string]string) (string, string, error) {
	headers, err := s.resolveTemplateHeaders(ctx, actorRole, op, pinnedTiers)
	if err != nil {
		return "", "", err
	}

	content, err := BuildTemplateCSV(headers)
	if err != nil {
		return "", "", err
	}
	filename := strings.ToLower(string(op)) + "_template.csv"
	return filename, content, nil
}

// DownloadTemplateXLSX builds an @ text-formatted .xlsx header template for op,
// omitting any hierarchy tier keys pinned in pinnedTiers.
func (s *Service) DownloadTemplateXLSX(ctx context.Context, actorRole auth.Role, op Operation, pinnedTiers map[string]string) (string, []byte, error) {
	headers, err := s.resolveTemplateHeaders(ctx, actorRole, op, pinnedTiers)
	if err != nil {
		return "", nil, err
	}

	content, err := BuildTemplateXLSX(headers)
	if err != nil {
		return "", nil, err
	}
	filename := strings.ToLower(string(op)) + "_template.xlsx"
	return filename, content, nil
}

func (s *Service) resolveTemplateHeaders(ctx context.Context, actorRole auth.Role, op Operation, pinnedTiers map[string]string) ([]string, error) {
	if !op.Valid() {
		return nil, badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
	}
	if err := ensureOperationCapability(actorRole, op); err != nil {
		return nil, err
	}

	cfg, err := s.academic.GetHierarchy(ctx)
	if err != nil {
		return nil, err
	}
	if requiresHierarchy(op) && len(cfg.Levels) == 0 {
		return nil, badRequestError(ErrCodeHierarchyNotConfigured, "Academic hierarchy levels must be configured before using cohort bulk import templates")
	}

	tmpl := buildTemplate(op, cfg.Levels)
	headers := tmpl.Headers
	if len(pinnedTiers) > 0 {
		pinnedLower := make(map[string]struct{}, len(pinnedTiers))
		for k := range pinnedTiers {
			pinnedLower[strings.ToLower(strings.TrimSpace(k))] = struct{}{}
		}
		tierKeyLower := make(map[string]struct{}, len(cfg.Levels))
		for _, lvl := range cfg.Levels {
			tierKeyLower[strings.ToLower(lvl.Key)] = struct{}{}
		}
		filtered := make([]string, 0, len(tmpl.Headers))
		for _, h := range tmpl.Headers {
			hl := strings.ToLower(h)
			if _, isTier := tierKeyLower[hl]; isTier {
				if _, isPinned := pinnedLower[hl]; isPinned {
					continue
				}
			}
			filtered = append(filtered, h)
		}
		headers = filtered
	}
	return headers, nil
}

const (
	maxPreflightPreviewValidSkipped = 200
	maxPreflightPreviewInvalid      = 500
	csvBatchChunkSize               = 50
)

var errBatchChunkConflict = errors.New("csv batch chunk conflict")

// Preflight executes Stages 1-3 (header check, per-row validation & intra-file deduplication,
// and missing AcademicGroup / AcademicSubBatch discovery) with column mapping, batch defaults, and idempotency options.
func (s *Service) Preflight(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	csvText string,
	academicGroupIDs []uuid.UUID,
	opts ImportOptions,
) (PreflightResult, error) {
	stage3, err := s.runStages1To3(ctx, actorRole, op, csvText, academicGroupIDs, opts)
	if err != nil {
		return PreflightResult{}, err
	}

	rows := make([]PreflightRow, 0, min(len(stage3.rows), maxPreflightPreviewValidSkipped+maxPreflightPreviewInvalid))
	validCount := 0
	skippedCount := 0
	invalidCount := 0
	previewValidSkipped := 0
	previewInvalid := 0
	previewTruncated := false

	for _, r := range stage3.rows {
		switch {
		case r.skippedExisting:
			skippedCount++
			if previewValidSkipped < maxPreflightPreviewValidSkipped {
				previewValidSkipped++
				rows = append(rows, PreflightRow{
					RowNumber: r.rowNumber,
					Status:    PreflightSkippedExisting,
				})
			} else {
				previewTruncated = true
			}
		case r.failure == nil:
			validCount++
			if previewValidSkipped < maxPreflightPreviewValidSkipped {
				previewValidSkipped++
				rows = append(rows, PreflightRow{
					RowNumber: r.rowNumber,
					Status:    PreflightValid,
				})
			} else {
				previewTruncated = true
			}
		default:
			invalidCount++
			if previewInvalid < maxPreflightPreviewInvalid {
				previewInvalid++
				code := r.failure.code
				msg := r.failure.message
				rows = append(rows, PreflightRow{
					RowNumber:    r.rowNumber,
					Status:       PreflightInvalid,
					Values:       r.values,
					ErrorCode:    &code,
					ErrorMessage: &msg,
				})
			} else {
				previewTruncated = true
			}
		}
	}

	return PreflightResult{
		Operation:            op,
		Headers:              stage3.headers,
		IgnoredColumns:       stage3.ignoredColumns,
		TotalRows:            len(stage3.rows),
		ValidRows:            validCount,
		SkippedExistingRows:  skippedCount,
		InvalidRows:          invalidCount,
		PreviewTruncated:     previewTruncated,
		AutoCreateGroups:     stage3.autoCreateGroups,
		AutoCreateSubBatches: stage3.autoCreateSubBatches,
		CohortTransitions:    stage3.cohortTransitions,
		Rows:                 rows,
	}, nil
}

// Execute re-runs Stages 1-3, enforces confirmation if missing groups or sub-batches will be auto-created,
// executes chunked/per-row transactions for partial success (Stage 4), and builds a UTF-8 BOM formula-safe
// error CSV for failed rows (Stage 5).
func (s *Service) Execute(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	csvText string,
	academicGroupIDs []uuid.UUID,
	confirmAutoCreate bool,
	confirmAutoCreateSubBatches bool,
	opts ImportOptions,
) (ExecuteResult, error) {
	stage3, err := s.runStages1To3(ctx, actorRole, op, csvText, academicGroupIDs, opts)
	if err != nil {
		return ExecuteResult{}, err
	}

	if len(stage3.autoCreateGroups) > 0 && !confirmAutoCreate {
		return ExecuteResult{}, conflictError(
			ErrCodeAutoCreateConfirmationRequired,
			fmt.Sprintf("Confirm auto-creation of %d missing academic group(s) before executing import", len(stage3.autoCreateGroups)),
		)
	}
	if len(stage3.autoCreateSubBatches) > 0 && !confirmAutoCreateSubBatches {
		return ExecuteResult{}, conflictError(
			ErrCodeAutoCreateConfirmationRequired,
			fmt.Sprintf("Confirm auto-creation of %d missing sub-batch(es) before executing import", len(stage3.autoCreateSubBatches)),
		)
	}

	results, validIndices, skippedCount, failedCount := partitionStage3RowsForExecution(stage3.rows)

	resolvedGroupsByKey := stage3.resolvedGroupsByKey
	if resolvedGroupsByKey == nil {
		resolvedGroupsByKey = make(map[string]academic.AcademicGroup)
	}
	resolvedSubBatches := stage3.resolvedSubBatches
	if resolvedSubBatches == nil {
		resolvedSubBatches = make(map[subBatchCacheKey]uuid.UUID)
	}

	var createdGroupsOrder []academic.AcademicGroup
	if len(validIndices) > 0 && len(stage3.autoCreateGroups) > 0 {
		createdGroupsOrder, err = s.executeStage4A(ctx, stage3.levels, stage3.autoCreateGroups, resolvedGroupsByKey)
		if err != nil {
			return ExecuteResult{}, err
		}
	}

	if len(validIndices) > 0 && len(stage3.autoCreateSubBatches) > 0 {
		if sbErr := s.executeStage4SubBatches(ctx, stage3.autoCreateSubBatches, resolvedGroupsByKey, resolvedSubBatches); sbErr != nil {
			return ExecuteResult{}, sbErr
		}
	}

	if len(validIndices) > 0 {
		if execErr := s.executeChunked(ctx, actorRole, op, stage3.levels, stage3.targetGroupIDs, stage3.rows, validIndices, resolvedGroupsByKey, resolvedSubBatches, results); execErr != nil {
			return ExecuteResult{}, execErr
		}
	}

	succeededCount, failedCount, failedRows := summarizeExecutionResults(results, failedCount)

	if createdGroupsOrder == nil {
		createdGroupsOrder = make([]academic.AcademicGroup, 0)
	}

	var errorCSV *string
	if failedCount > 0 {
		encoded, csvErr := BuildErrorCSV(stage3.headers, failedRows)
		if csvErr != nil {
			return ExecuteResult{}, csvErr
		}
		errorCSV = &encoded
	}

	return ExecuteResult{
		Operation:           op,
		IgnoredColumns:      stage3.ignoredColumns,
		TotalRows:           len(stage3.rows),
		SucceededRows:       succeededCount,
		SkippedExistingRows: skippedCount,
		FailedRows:          failedCount,
		CreatedGroups:       createdGroupsOrder,
		Results:             results,
		ErrorCSV:            errorCSV,
	}, nil
}

func partitionStage3RowsForExecution(rows []validatedRow) ([]ExecuteRow, []int, int, int) {
	results := make([]ExecuteRow, len(rows))
	validIndices := make([]int, 0, len(rows))
	skippedCount := 0
	failedCount := 0

	for i, row := range rows {
		if row.skippedExisting {
			results[i] = ExecuteRow{
				RowNumber: row.rowNumber,
				Status:    ExecuteSkippedExisting,
			}
			skippedCount++
			continue
		}
		if row.failure != nil {
			code := row.failure.code
			msg := row.failure.message
			results[i] = ExecuteRow{
				RowNumber:    row.rowNumber,
				Status:       ExecuteFailed,
				Values:       row.values,
				ErrorCode:    &code,
				ErrorMessage: &msg,
			}
			failedCount++
			continue
		}
		validIndices = append(validIndices, i)
	}
	return results, validIndices, skippedCount, failedCount
}

func summarizeExecutionResults(results []ExecuteRow, preFailedCap int) (int, int, []ExecuteRow) {
	succeededCount := 0
	failedCount := 0
	failedRows := make([]ExecuteRow, 0, preFailedCap)
	for i := range results {
		switch results[i].Status {
		case ExecuteSucceeded:
			succeededCount++
		case ExecuteFailed:
			failedCount++
			failedRows = append(failedRows, results[i])
		case ExecuteSkippedExisting:
		}
	}
	return succeededCount, failedCount, failedRows
}

func (s *Service) resolveSubjectContextTargets(
	ctx context.Context,
	academicGroupIDs []uuid.UUID,
	tmplHeaders []string,
	levels []academic.HierarchyLevel,
) ([]uuid.UUID, []string, error) {
	targetGroupIDs := deduplicateUUIDs(academicGroupIDs)
	if len(targetGroupIDs) == 0 {
		inlineHeaders := make([]string, 0, len(tmplHeaders)+len(levels)+1)
		inlineHeaders = append(inlineHeaders, tmplHeaders...)
		for _, lvl := range levels {
			inlineHeaders = append(inlineHeaders, lvl.Key)
		}
		inlineHeaders = append(inlineHeaders, "group_anchor_id")
		return nil, inlineHeaders, nil
	}

	existingGroups, grpErr := s.queries.GetAcademicGroupsByIDs(ctx, db.GetAcademicGroupsByIDsParams{
		InstitutionTz: s.loc.String(),
		Ids:           pgutil.UUIDSlice(targetGroupIDs),
	})
	if grpErr != nil {
		return nil, nil, fmt.Errorf("lookup target academic groups: %w", grpErr)
	}
	if len(existingGroups) != len(targetGroupIDs) {
		return nil, nil, notFoundError(ErrCodeAcademicGroupNotFound, "One or more selected academic groups were not found")
	}
	return targetGroupIDs, tmplHeaders, nil
}

type stage1To3Output struct {
	levels               []academic.HierarchyLevel
	headers              []string
	ignoredColumns       []string
	targetGroupIDs       []uuid.UUID
	rows                 []validatedRow
	autoCreateGroups     []AutoCreateGroupPreview
	autoCreateSubBatches []AutoCreateSubBatchPreview
	cohortTransitions    []CohortTransitionSummary
	resolvedGroupsByKey  map[string]academic.AcademicGroup
	resolvedSubBatches   map[subBatchCacheKey]uuid.UUID
}

func (s *Service) runStages1To3(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	csvText string,
	academicGroupIDs []uuid.UUID,
	opts ImportOptions,
) (stage1To3Output, error) {
	if !op.Valid() {
		return stage1To3Output{}, badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
	}
	if err := ensureOperationCapability(actorRole, op); err != nil {
		return stage1To3Output{}, err
	}

	cfg, err := s.academic.GetHierarchy(ctx)
	if err != nil {
		return stage1To3Output{}, err
	}
	if requiresHierarchy(op) && len(cfg.Levels) == 0 {
		return stage1To3Output{}, badRequestError(ErrCodeHierarchyNotConfigured, "Academic hierarchy levels must be configured before running cohort bulk imports")
	}

	tmpl := buildTemplate(op, cfg.Levels)
	headers := tmpl.Headers

	var targetGroupIDs []uuid.UUID
	if op == OpSubjectContextAssignment {
		var scErr error
		targetGroupIDs, headers, scErr = s.resolveSubjectContextTargets(ctx, academicGroupIDs, tmpl.Headers, cfg.Levels)
		if scErr != nil {
			return stage1To3Output{}, scErr
		}
	}

	defaultTiers := normalizeDefaultTiers(cfg.Levels, opts.Defaults.DefaultTiers)
	reqHeaders, optHeaders, knownHeaders := headerSpecForOperation(op, cfg.Levels, defaultTiers, opts.Defaults)

	parsedRows, ignoredCols, err := ParseCSVWithMapping(csvText, reqHeaders, optHeaders, knownHeaders, opts.ColumnMapping)
	if err != nil {
		return stage1To3Output{}, err
	}

	if op == OpSubjectContextAssignment && len(targetGroupIDs) == 0 {
		if len(defaultTiers) == 0 && !csvHasAnyMappedHeader(csvText, opts.ColumnMapping, inlineSubjectContextCandidateHeaders(cfg.Levels)) {
			return stage1To3Output{}, badRequestError(
				ErrCodeBadRequest,
				"SUBJECT_CONTEXT_ASSIGNMENT requires selected academic_group_ids (Basket Mode) or group_anchor_id / hierarchy tier columns (Inline Curriculum Mode)",
			)
		}
	}

	stage3Out, err := s.validateRowsStage2And3(ctx, actorRole, op, cfg.Levels, parsedRows, defaultTiers, targetGroupIDs, opts)
	if err != nil {
		return stage1To3Output{}, err
	}

	return stage1To3Output{
		levels:               cfg.Levels,
		headers:              headers,
		ignoredColumns:       ignoredCols,
		targetGroupIDs:       targetGroupIDs,
		rows:                 stage3Out.rows,
		autoCreateGroups:     stage3Out.autoCreateGroups,
		autoCreateSubBatches: stage3Out.autoCreateSubBatches,
		cohortTransitions:    stage3Out.cohortTransitions,
		resolvedGroupsByKey:  stage3Out.resolvedGroupsByKey,
		resolvedSubBatches:   stage3Out.resolvedSubBatches,
	}, nil
}

type personCacheEntry struct {
	id               uuid.UUID
	pgID             pgtype.UUID
	name             string
	email            string
	accountStatus    string
	enrollmentNumber *string
	employeeID       *string
	roles            []string
}

type subBatchCacheKey struct {
	groupID   uuid.UUID
	nameLower string
}

type stage2And3Output struct {
	rows                 []validatedRow
	autoCreateGroups     []AutoCreateGroupPreview
	autoCreateSubBatches []AutoCreateSubBatchPreview
	cohortTransitions    []CohortTransitionSummary
	resolvedGroupsByKey  map[string]academic.AcademicGroup
	resolvedSubBatches   map[subBatchCacheKey]uuid.UUID
}

type subBatchPreviewKey struct {
	canonicalKey string
	nameLower    string
}

type resolvedActivePlacement struct {
	studentID           uuid.UUID
	membershipID        uuid.UUID
	activeGroupID       uuid.UUID
	startedAt           time.Time
	activeSubBatchID    *uuid.UUID
	activeSubBatchName  *string
	activeSubBatchStart *time.Time
}

func inlineSubjectContextCandidateHeaders(levels []academic.HierarchyLevel) map[string]struct{} {
	candidates := make(map[string]struct{}, len(levels)+1)
	candidates["group_anchor_id"] = struct{}{}
	for _, lvl := range levels {
		candidates[strings.ToLower(lvl.Key)] = struct{}{}
	}
	return candidates
}

func csvHasAnyMappedHeader(csvText string, columnMapping map[string]string, candidates map[string]struct{}) bool {
	cleaned := strings.TrimSpace(StripBOM(csvText))
	if cleaned == "" {
		return false
	}
	r := csv.NewReader(strings.NewReader(cleaned))
	r.FieldsPerRecord = -1
	hdrs, err := r.Read()
	if err != nil || len(hdrs) == 0 {
		return false
	}
	normMap := make(map[string]string, len(columnMapping))
	for raw, target := range columnMapping {
		rk := strings.ToLower(strings.TrimSpace(raw))
		tv := strings.ToLower(strings.TrimSpace(target))
		if rk != "" && tv != "" {
			normMap[rk] = tv
		}
	}
	for _, raw := range hdrs {
		h := strings.ToLower(strings.TrimSpace(StripBOM(raw)))
		if mapped, ok := normMap[h]; ok {
			h = mapped
		}
		if _, match := candidates[h]; match {
			return true
		}
	}
	return false
}

func buildTemplate(op Operation, levels []academic.HierarchyLevel) Template {
	tierKeys := make([]string, 0, len(levels))
	for _, lvl := range levels {
		tierKeys = append(tierKeys, lvl.Key)
	}

	switch op {
	case OpAcademicGroupCreate:
		headers := make([]string, 0, len(tierKeys)+2)
		headers = append(headers, tierKeys...)
		headers = append(headers, "effective_from", "effective_to")
		return Template{
			Operation:               op,
			Label:                   "Academic Group Create",
			Description:             "Create academic cohorts across configured hierarchy tiers with effective dates.",
			Headers:                 headers,
			RequiresAcademicGroups:  false,
			SupportsAutoCreateGroup: false,
		}
	case OpStudentOnboarding:
		headers := make([]string, 0, len(tierKeys)+8)
		headers = append(headers, "name", "email", "phone", "enrollment_number")
		headers = append(headers, tierKeys...)
		headers = append(headers, "sub_batch", "started_at", "effective_from", "effective_to")
		return Template{
			Operation:               op,
			Label:                   "Student Onboarding",
			Description:             "Onboard active students, assign permanent enrollment numbers, and place them into cohorts (auto-creating missing open groups and sub-batches).",
			Headers:                 headers,
			RequiresAcademicGroups:  false,
			SupportsAutoCreateGroup: true,
		}
	case OpProgression:
		headers := make([]string, 0, len(tierKeys)+6)
		headers = append(headers, "enrollment_number", "email")
		headers = append(headers, tierKeys...)
		headers = append(headers, "sub_batch", "effective_at", "effective_from", "effective_to")
		return Template{
			Operation:               op,
			Label:                   "Student Progression",
			Description:             "Advance or transfer students into a new cohort at effective_at (auto-creating missing open groups and sub-batches).",
			Headers:                 headers,
			RequiresAcademicGroups:  false,
			SupportsAutoCreateGroup: true,
		}
	case OpCorrection:
		headers := make([]string, 0, len(tierKeys)+3)
		headers = append(headers, "enrollment_number", "email")
		headers = append(headers, tierKeys...)
		headers = append(headers, "sub_batch")
		return Template{
			Operation:               op,
			Label:                   "Placement Correction",
			Description:             "Fix a student's active academic group or sub-batch in-place while preserving started_at (existing open groups and sub-batches only).",
			Headers:                 headers,
			RequiresAcademicGroups:  false,
			SupportsAutoCreateGroup: false,
		}
	case OpStudentConclude:
		return Template{
			Operation:               op,
			Label:                   "Student Conclude",
			Description:             "Conclude active student cohort placements at effective_at (graduations, withdrawals, exits).",
			Headers:                 []string{"enrollment_number", "email", "effective_at"},
			RequiresAcademicGroups:  false,
			SupportsAutoCreateGroup: false,
		}
	case OpSubBatchAssignment:
		return Template{
			Operation:               op,
			Label:                   "Sub-Batch Assignment",
			Description:             "Assign, switch, or clear intra-cohort sub-batches (e.g., A1, A2) for active students at effective_at (auto-creating missing sub-batches).",
			Headers:                 []string{"enrollment_number", "email", "sub_batch", "effective_at"},
			RequiresAcademicGroups:  false,
			SupportsAutoCreateGroup: false,
		}
	case OpSubjectContextAssignment:
		return Template{
			Operation:               op,
			Label:                   "Subject Context Assignment",
			Description:             "Create or match global subjects by code and map them idempotently to selected academic groups.",
			Headers:                 []string{"subject_code", "subject_name"},
			RequiresAcademicGroups:  true,
			SupportsAutoCreateGroup: false,
		}
	case OpSpecialGroupMembership:
		return Template{
			Operation:               op,
			Label:                   "Special Group Membership",
			Description:             "Add existing active persons to special groups by anchor ID or slug.",
			Headers:                 []string{"special_group_anchor_id", "email"},
			RequiresAcademicGroups:  false,
			SupportsAutoCreateGroup: false,
		}
	case OpEmployeeOnboarding:
		return Template{
			Operation:               op,
			Label:                   "Employee Onboarding",
			Description:             "Onboard faculty, guest instructors, or management (ADMIN only), or attach employee affiliations to existing persons.",
			Headers:                 []string{"name", "email", "phone", "employee_id", "role"},
			RequiresAcademicGroups:  false,
			SupportsAutoCreateGroup: false,
		}
	default:
		return Template{Operation: op, Headers: []string{}}
	}
}

func requiresHierarchy(op Operation) bool {
	switch op {
	case OpAcademicGroupCreate, OpStudentOnboarding, OpProgression, OpCorrection:
		return true
	default:
		return false
	}
}

func ensureAnyImportCapability(role auth.Role) error {
	for _, op := range AllOperations {
		if auth.HasCapability(role, capabilityForOperation(op)) {
			return nil
		}
	}
	return forbiddenError("Current active role cannot access bulk imports")
}

func ensureOperationCapability(role auth.Role, op Operation) error {
	capName := capabilityForOperation(op)
	if !auth.HasCapability(role, capName) {
		return forbiddenError(fmt.Sprintf("Active role %s lacks %s capability", role, capName))
	}
	return nil
}

func capabilityForOperation(op Operation) auth.Capability {
	switch op {
	case OpAcademicGroupCreate:
		return auth.CapAcademicGroupCreate
	case OpStudentOnboarding:
		return auth.CapStudentOnboard
	case OpProgression, OpSubBatchAssignment:
		return auth.CapStudentAcademicGroupTransition
	case OpCorrection:
		return auth.CapStudentAcademicGroupCorrection
	case OpStudentConclude:
		return auth.CapStudentAcademicGroupConclude
	case OpSubjectContextAssignment:
		return auth.CapSubjectContextAssignmentAdd
	case OpSpecialGroupMembership:
		return auth.CapSpecialGroupUpdate
	case OpEmployeeOnboarding:
		return auth.CapPersonEmployeeCreate
	default:
		return auth.CapStudentOnboard
	}
}

func normalizeDefaultTiers(levels []academic.HierarchyLevel, raw map[string]*string) map[string]*string {
	if len(raw) == 0 {
		return nil
	}
	levelByLower := make(map[string]string, len(levels))
	for _, lvl := range levels {
		levelByLower[strings.ToLower(lvl.Key)] = lvl.Key
	}
	out := make(map[string]*string, len(raw))
	for k, v := range raw {
		canonicalKey := strings.TrimSpace(k)
		if mapped, ok := levelByLower[strings.ToLower(canonicalKey)]; ok {
			canonicalKey = mapped
		}
		if v == nil {
			out[canonicalKey] = nil
			continue
		}
		trimmed := strings.TrimSpace(*v)
		if trimmed == "" || strings.EqualFold(trimmed, "__none__") {
			out[canonicalKey] = nil
			continue
		}
		valCopy := trimmed
		out[canonicalKey] = &valCopy
	}
	return out
}

func headerSpecForOperation(
	op Operation,
	levels []academic.HierarchyLevel,
	defaultTiers map[string]*string,
	defaults ImportDefaults,
) (required []string, optional []string, known []string) {
	splitTiers := func() (reqTiers, optTiers []string) {
		for _, lvl := range levels {
			if _, pinned := defaultTiers[lvl.Key]; pinned || !lvl.IsRequired {
				optTiers = append(optTiers, lvl.Key)
			} else {
				reqTiers = append(reqTiers, lvl.Key)
			}
		}
		return reqTiers, optTiers
	}

	switch op {
	case OpAcademicGroupCreate:
		reqTiers, optTiers := splitTiers()
		required = append(required, reqTiers...)
		optional = append(optional, optTiers...)
		optional = append(optional, "effective_to")
		if defaults.EffectiveFrom != nil {
			optional = append(optional, "effective_from")
		} else {
			required = append(required, "effective_from")
		}
	case OpStudentOnboarding:
		reqTiers, optTiers := splitTiers()
		required = append(required, "name", "email", "enrollment_number")
		required = append(required, reqTiers...)
		optional = append(optional, "phone", "sub_batch", "started_at", "effective_from", "effective_to")
		optional = append(optional, optTiers...)
	case OpProgression:
		reqTiers, optTiers := splitTiers()
		required = append(required, reqTiers...)
		optional = append(optional, "enrollment_number", "email", "sub_batch", "effective_from", "effective_to")
		optional = append(optional, optTiers...)
		if defaults.EffectiveAt != nil {
			optional = append(optional, "effective_at")
		} else {
			required = append(required, "effective_at")
		}
	case OpCorrection:
		reqTiers, optTiers := splitTiers()
		required = append(required, reqTiers...)
		optional = append(optional, "enrollment_number", "email", "sub_batch")
		optional = append(optional, optTiers...)
	case OpStudentConclude:
		optional = append(optional, "enrollment_number", "email")
		if defaults.EffectiveAt != nil {
			optional = append(optional, "effective_at")
		} else {
			required = append(required, "effective_at")
		}
	case OpSubBatchAssignment:
		required = append(required, "sub_batch")
		optional = append(optional, "enrollment_number", "email")
		if defaults.EffectiveAt != nil {
			optional = append(optional, "effective_at")
		} else {
			required = append(required, "effective_at")
		}
	case OpSubjectContextAssignment:
		required = append(required, "subject_code", "subject_name")
		optional = append(optional, "group_anchor_id")
		for _, lvl := range levels {
			optional = append(optional, lvl.Key)
		}
	case OpSpecialGroupMembership:
		required = append(required, "special_group_anchor_id", "email")
	case OpEmployeeOnboarding:
		required = append(required, "name", "email", "role")
		optional = append(optional, "phone", "employee_id")
	}

	known = make([]string, 0, len(required)+len(optional))
	known = append(known, required...)
	known = append(known, optional...)
	return required, optional, known
}

func mergeRowTiersWithDefaults(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
) (map[string]*string, *rowFailure) {
	out := make(map[string]*string, len(levels))
	for _, lvl := range levels {
		csvVal := strings.TrimSpace(values[lvl.Key])
		if defVal, pinned := defaultTiers[lvl.Key]; pinned {
			if csvVal != "" {
				if defVal == nil {
					return nil, &rowFailure{
						code:    ErrCodePrefixValueConflict,
						message: fmt.Sprintf("Column %q has value %q, which conflicts with pinned (None) default", lvl.Key, csvVal),
					}
				}
				if !strings.EqualFold(csvVal, *defVal) {
					return nil, &rowFailure{
						code:    ErrCodePrefixValueConflict,
						message: fmt.Sprintf("Column %q has value %q, which conflicts with pinned default %q", lvl.Key, csvVal, *defVal),
					}
				}
			}
			out[lvl.Key] = defVal
			continue
		}
		if csvVal == "" || strings.EqualFold(csvVal, "__none__") {
			out[lvl.Key] = nil
		} else {
			v := csvVal
			out[lvl.Key] = &v
		}
	}
	return out, nil
}

func sameDateRange(aFrom time.Time, aTo *time.Time, bFrom time.Time, bTo *time.Time) bool {
	if !aFrom.Equal(bFrom) {
		return false
	}
	if (aTo == nil) != (bTo == nil) {
		return false
	}
	if aTo != nil && !aTo.Equal(*bTo) {
		return false
	}
	return true
}

func parseRequiredDate(raw, field string) (time.Time, *rowFailure) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, &rowFailure{code: ErrCodeInvalidDate, message: field + " is required (YYYY-MM-DD)"}
	}
	t, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return time.Time{}, &rowFailure{code: ErrCodeInvalidDate, message: field + " must be a valid YYYY-MM-DD date"}
	}
	return academic.NormalizeDate(t), nil
}

func parseOptionalDate(raw, field string) (*time.Time, *rowFailure) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	t, fail := parseRequiredDate(trimmed, field)
	if fail != nil {
		return nil, fail
	}
	return &t, nil
}

func parseTimestampFlexible(raw, field string) (time.Time, *rowFailure) {
	trimmed := strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, &rowFailure{
		code:    ErrCodeInvalidTimestamp,
		message: field + " must be RFC3339 or YYYY-MM-DD",
	}
}

func normalizeEmail(raw string) (string, *rowFailure) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", &rowFailure{code: ErrCodeInvalidInput, message: "email is required"}
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed || !strings.Contains(addr.Address, "@") {
		return "", &rowFailure{code: ErrCodeInvalidInput, message: fmt.Sprintf("Invalid email address %q", trimmed)}
	}
	return strings.ToLower(trimmed), nil
}

func trimOptionalString(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func deriveLifecycle(effFrom time.Time, effTo *time.Time, today time.Time) string {
	if today.Before(effFrom) {
		return academic.LifecycleNotStarted
	}
	if effTo != nil && today.After(*effTo) {
		return academic.LifecycleClosed
	}
	return academic.LifecycleOpen
}

func isAllowedEmployeeCSVRole(r auth.Role) bool {
	switch r {
	case auth.RoleFaculty, auth.RoleGuestInstructor, auth.RoleManagement:
		return true
	default:
		return false
	}
}

func hasRole(roles []string, want auth.Role) bool {
	for _, r := range roles {
		if auth.Role(r) == want {
			return true
		}
	}
	return false
}

func deduplicateUUIDs(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func pgOptionalDate(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{Valid: false}
	}
	return pgutil.Date(*t)
}
