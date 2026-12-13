package csvimport

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"sort"
	"strings"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Service executes the 5-stage CSV bulk import pipeline over PostgreSQL 17.
type Service struct {
	pool     *pgxpool.Pool
	queries  *db.Queries
	academic *academic.Service
	loc      *time.Location
}

// NewService constructs a concrete CSV import Service with an explicit institution location.
func NewService(pool *pgxpool.Pool, academicSvc *academic.Service, loc *time.Location) *Service {
	if loc == nil {
		panic("csvimport.NewService: institution location is required")
	}
	return &Service{
		pool:     pool,
		queries:  db.New(pool),
		academic: academicSvc,
		loc:      loc,
	}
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

	results := make([]ExecuteRow, len(stage3.rows))
	validIndices := make([]int, 0, len(stage3.rows))
	skippedCount := 0
	failedCount := 0

	for i, row := range stage3.rows {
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

	succeededCount := 0
	failedRows := make([]ExecuteRow, 0, failedCount)
	failedCount = 0
	for i := range results {
		switch results[i].Status {
		case ExecuteSucceeded:
			succeededCount++
		case ExecuteFailed:
			failedCount++
			failedRows = append(failedRows, results[i])
		}
	}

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
		targetGroupIDs = deduplicateUUIDs(academicGroupIDs)
		if len(targetGroupIDs) > 0 {
			existingGroups, grpErr := s.queries.GetAcademicGroupsByIDs(ctx, db.GetAcademicGroupsByIDsParams{
				InstitutionTz: s.loc.String(),
				Ids:           pgUUIDSlice(targetGroupIDs),
			})
			if grpErr != nil {
				return stage1To3Output{}, fmt.Errorf("lookup target academic groups: %w", grpErr)
			}
			if len(existingGroups) != len(targetGroupIDs) {
				return stage1To3Output{}, notFoundError(ErrCodeAcademicGroupNotFound, "One or more selected academic groups were not found")
			}
		} else {
			inlineHeaders := make([]string, 0, len(tmpl.Headers)+len(cfg.Levels)+1)
			inlineHeaders = append(inlineHeaders, tmpl.Headers...)
			for _, lvl := range cfg.Levels {
				inlineHeaders = append(inlineHeaders, lvl.Key)
			}
			inlineHeaders = append(inlineHeaders, "group_anchor_id")
			headers = inlineHeaders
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

type validationCache struct {
	academicGroupsByKey      map[string]db.GetAcademicGroupsByCanonicalKeysRow
	academicGroupsByID       map[uuid.UUID]db.GetAcademicGroupsByIDsRow
	academicGroupsByAnchor   map[string]db.GetAcademicGroupsByAnchorIDsRow
	personsByEmail           map[string]personCacheEntry
	personsByEnrollment      map[string]personCacheEntry
	activeMemberships        map[uuid.UUID]db.GetActiveStudentMembershipsByStudentIDsRow
	subBatchesByGroupAndName map[subBatchCacheKey]uuid.UUID
	employeeIDOwners         map[string]uuid.UUID
	subjectsByCode           map[string]db.Subject
	specialGroupsByAnchor    map[string]pgtype.UUID
	specialGroupsByID        map[uuid.UUID]pgtype.UUID
}

func newValidationCache() validationCache {
	return validationCache{
		academicGroupsByKey:      make(map[string]db.GetAcademicGroupsByCanonicalKeysRow),
		academicGroupsByID:       make(map[uuid.UUID]db.GetAcademicGroupsByIDsRow),
		academicGroupsByAnchor:   make(map[string]db.GetAcademicGroupsByAnchorIDsRow),
		personsByEmail:           make(map[string]personCacheEntry),
		personsByEnrollment:      make(map[string]personCacheEntry),
		activeMemberships:        make(map[uuid.UUID]db.GetActiveStudentMembershipsByStudentIDsRow),
		subBatchesByGroupAndName: make(map[subBatchCacheKey]uuid.UUID),
		employeeIDOwners:         make(map[string]uuid.UUID),
		subjectsByCode:           make(map[string]db.Subject),
		specialGroupsByAnchor:    make(map[string]pgtype.UUID),
		specialGroupsByID:        make(map[uuid.UUID]pgtype.UUID),
	}
}

func appendUniqueString(seen map[string]struct{}, slice []string, val string) []string {
	if val == "" {
		return slice
	}
	if _, ok := seen[val]; ok {
		return slice
	}
	seen[val] = struct{}{}
	return append(slice, val)
}

func (s *Service) prefetchValidationCache(
	ctx context.Context,
	op Operation,
	levels []academic.HierarchyLevel,
	parsedRows []parsedCSVRow,
	defaultTiers map[string]*string,
	targetGroupIDs []uuid.UUID,
	opts ImportOptions,
) (validationCache, error) {
	cache := newValidationCache()

	seenEmails := make(map[string]struct{})
	var emails []string
	seenEnrollments := make(map[string]struct{})
	var enrollments []string
	seenCanonical := make(map[string]struct{})
	var canonicalKeys []string
	seenEmpIDs := make(map[string]struct{})
	var empIDs []string
	seenSubjectCodes := make(map[string]struct{})
	var subjectCodes []string
	seenSGAnchors := make(map[string]struct{})
	var sgAnchors []string
	seenSGUUIDs := make(map[uuid.UUID]struct{})
	var sgUUIDs []pgtype.UUID
	seenGroupAnchors := make(map[string]struct{})
	var groupAnchors []string
	hasSubBatchValues := false

	extractTierCanonicalKey := func(values map[string]string) {
		if len(levels) == 0 {
			return
		}
		rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
		if tierFail != nil {
			return
		}
		_, _, canonicalKey, err := academic.BuildAcademicGroupTiers(levels, rawTiers)
		if err != nil {
			return
		}
		canonicalKeys = appendUniqueString(seenCanonical, canonicalKeys, canonicalKey)
	}

	checkSubBatchValue := func(values map[string]string) {
		if hasSubBatchValues {
			return
		}
		sb := strings.TrimSpace(values["sub_batch"])
		if sb != "" && !strings.EqualFold(sb, academic.NoneTierSentinel) {
			hasSubBatchValues = true
		}
	}

	for _, pr := range parsedRows {
		if pr.colErr != "" {
			continue
		}
		switch op {
		case OpAcademicGroupCreate:
			extractTierCanonicalKey(pr.values)
		case OpStudentOnboarding:
			if email, fail := normalizeEmail(pr.values["email"]); fail == nil {
				emails = appendUniqueString(seenEmails, emails, email)
			}
			enr := strings.ToLower(strings.TrimSpace(pr.values["enrollment_number"]))
			enrollments = appendUniqueString(seenEnrollments, enrollments, enr)
			extractTierCanonicalKey(pr.values)
			checkSubBatchValue(pr.values)
		case OpProgression, OpCorrection:
			if rawEmail := strings.TrimSpace(pr.values["email"]); rawEmail != "" {
				if email, fail := normalizeEmail(rawEmail); fail == nil {
					emails = appendUniqueString(seenEmails, emails, email)
				}
			}
			enr := strings.ToLower(strings.TrimSpace(pr.values["enrollment_number"]))
			enrollments = appendUniqueString(seenEnrollments, enrollments, enr)
			extractTierCanonicalKey(pr.values)
			checkSubBatchValue(pr.values)
		case OpStudentConclude:
			if rawEmail := strings.TrimSpace(pr.values["email"]); rawEmail != "" {
				if email, fail := normalizeEmail(rawEmail); fail == nil {
					emails = appendUniqueString(seenEmails, emails, email)
				}
			}
			enr := strings.ToLower(strings.TrimSpace(pr.values["enrollment_number"]))
			enrollments = appendUniqueString(seenEnrollments, enrollments, enr)
		case OpSubBatchAssignment:
			if rawEmail := strings.TrimSpace(pr.values["email"]); rawEmail != "" {
				if email, fail := normalizeEmail(rawEmail); fail == nil {
					emails = appendUniqueString(seenEmails, emails, email)
				}
			}
			enr := strings.ToLower(strings.TrimSpace(pr.values["enrollment_number"]))
			enrollments = appendUniqueString(seenEnrollments, enrollments, enr)
			checkSubBatchValue(pr.values)
		case OpSubjectContextAssignment:
			code := strings.ToLower(strings.TrimSpace(pr.values["subject_code"]))
			subjectCodes = appendUniqueString(seenSubjectCodes, subjectCodes, code)
			if len(targetGroupIDs) == 0 {
				if rawAnchor := strings.TrimSpace(pr.values["group_anchor_id"]); rawAnchor != "" {
					anchorKey := strings.ToLower(rawAnchor)
					if anchor, ok := academic.ExtractTrailingAnchorID(rawAnchor); ok {
						anchorKey = anchor
					}
					groupAnchors = appendUniqueString(seenGroupAnchors, groupAnchors, anchorKey)
				} else {
					extractTierCanonicalKey(pr.values)
				}
			}
		case OpSpecialGroupMembership:
			if rawGroup := strings.TrimSpace(pr.values["special_group_anchor_id"]); rawGroup != "" {
				if anchor, ok := academic.ExtractTrailingAnchorID(rawGroup); ok {
					sgAnchors = appendUniqueString(seenSGAnchors, sgAnchors, anchor)
				} else if uid, parseErr := uuid.Parse(rawGroup); parseErr == nil {
					if _, seen := seenSGUUIDs[uid]; !seen {
						seenSGUUIDs[uid] = struct{}{}
						sgUUIDs = append(sgUUIDs, pgUUID(uid))
					}
				}
			}
			if email, fail := normalizeEmail(pr.values["email"]); fail == nil {
				emails = appendUniqueString(seenEmails, emails, email)
			}
		case OpEmployeeOnboarding:
			if email, fail := normalizeEmail(pr.values["email"]); fail == nil {
				emails = appendUniqueString(seenEmails, emails, email)
			}
			empID := strings.ToLower(strings.TrimSpace(pr.values["employee_id"]))
			empIDs = appendUniqueString(seenEmpIDs, empIDs, empID)
		}
	}

	if len(emails) > 0 {
		rows, err := s.queries.GetPersonDetailsByEmailsLower(ctx, emails)
		if err != nil {
			return validationCache{}, fmt.Errorf("batch lookup persons by email: %w", err)
		}
		for _, r := range rows {
			id, idErr := uuidFromPG(r.ID)
			if idErr != nil {
				return validationCache{}, fmt.Errorf("decode person id: %w", idErr)
			}
			cache.personsByEmail[strings.ToLower(r.Email)] = personCacheEntry{
				id:               id,
				pgID:             r.ID,
				name:             r.Name,
				email:            r.Email,
				accountStatus:    r.AccountStatus,
				enrollmentNumber: r.EnrollmentNumber,
				employeeID:       r.EmployeeID,
				roles:            r.Roles,
			}
		}
	}

	if len(enrollments) > 0 {
		rows, err := s.queries.GetPersonDetailsByEnrollmentsLower(ctx, enrollments)
		if err != nil {
			return validationCache{}, fmt.Errorf("batch lookup persons by enrollment: %w", err)
		}
		for _, r := range rows {
			id, idErr := uuidFromPG(r.ID)
			if idErr != nil {
				return validationCache{}, fmt.Errorf("decode student person id: %w", idErr)
			}
			enr := r.EnrollmentNumber
			cache.personsByEnrollment[strings.ToLower(enr)] = personCacheEntry{
				id:               id,
				pgID:             r.ID,
				name:             r.Name,
				email:            r.Email,
				accountStatus:    r.AccountStatus,
				enrollmentNumber: &enr,
				employeeID:       r.EmployeeID,
				roles:            r.Roles,
			}
		}
	}

	if op == OpProgression || op == OpCorrection || op == OpStudentConclude || op == OpSubBatchAssignment || (op == OpStudentOnboarding && opts.SkipAlreadyOnboarded) {
		seenStudentPG := make(map[uuid.UUID]struct{})
		var studentPGIDs []pgtype.UUID
		if op == OpStudentOnboarding {
			for _, pr := range parsedRows {
				if pr.colErr != "" {
					continue
				}
				email, fail := normalizeEmail(pr.values["email"])
				if fail != nil {
					continue
				}
				enrKey := strings.ToLower(strings.TrimSpace(pr.values["enrollment_number"]))
				if byEmail, ok1 := cache.personsByEmail[email]; ok1 {
					if byEnroll, ok2 := cache.personsByEnrollment[enrKey]; ok2 && byEmail.id == byEnroll.id {
						if _, seen := seenStudentPG[byEmail.id]; !seen {
							seenStudentPG[byEmail.id] = struct{}{}
							studentPGIDs = append(studentPGIDs, byEmail.pgID)
						}
					}
				}
			}
		} else {
			for _, p := range cache.personsByEmail {
				if _, seen := seenStudentPG[p.id]; !seen {
					seenStudentPG[p.id] = struct{}{}
					studentPGIDs = append(studentPGIDs, p.pgID)
				}
			}
			for _, p := range cache.personsByEnrollment {
				if _, seen := seenStudentPG[p.id]; !seen {
					seenStudentPG[p.id] = struct{}{}
					studentPGIDs = append(studentPGIDs, p.pgID)
				}
			}
		}
		if len(studentPGIDs) > 0 {
			rows, err := s.queries.GetActiveStudentMembershipsByStudentIDs(ctx, studentPGIDs)
			if err != nil {
				return validationCache{}, fmt.Errorf("batch lookup active student memberships: %w", err)
			}
			for _, m := range rows {
				sid, idErr := uuidFromPG(m.StudentID)
				if idErr != nil {
					return validationCache{}, fmt.Errorf("decode membership student_id: %w", idErr)
				}
				cache.activeMemberships[sid] = m
			}
		}
	}

	if len(empIDs) > 0 {
		rows, err := s.queries.GetEmployeeAffiliationsByEmployeeIDsLower(ctx, empIDs)
		if err != nil {
			return validationCache{}, fmt.Errorf("batch lookup employee affiliations: %w", err)
		}
		for _, r := range rows {
			pid, idErr := uuidFromPG(r.PersonID)
			if idErr != nil {
				return validationCache{}, fmt.Errorf("decode employee person_id: %w", idErr)
			}
			cache.employeeIDOwners[strings.ToLower(r.EmployeeID)] = pid
		}
	}

	if len(subjectCodes) > 0 {
		rows, err := s.queries.GetSubjectsByCodesLower(ctx, subjectCodes)
		if err != nil {
			return validationCache{}, fmt.Errorf("batch lookup subjects: %w", err)
		}
		for _, subj := range rows {
			cache.subjectsByCode[strings.ToLower(subj.SubjectCode)] = subj
		}
	}

	if len(sgAnchors) > 0 {
		rows, err := s.queries.GetSpecialGroupsByAnchorIDs(ctx, db.GetSpecialGroupsByAnchorIDsParams{
			InstitutionTz: s.loc.String(),
			AnchorIds:     sgAnchors,
		})
		if err != nil {
			return validationCache{}, fmt.Errorf("batch lookup special groups by anchor: %w", err)
		}
		for _, sg := range rows {
			cache.specialGroupsByAnchor[strings.ToLower(sg.AnchorID)] = sg.ID
		}
	}

	if len(sgUUIDs) > 0 {
		rows, err := s.queries.GetSpecialGroupsByIDs(ctx, db.GetSpecialGroupsByIDsParams{
			InstitutionTz: s.loc.String(),
			Ids:           sgUUIDs,
		})
		if err != nil {
			return validationCache{}, fmt.Errorf("batch lookup special groups by id: %w", err)
		}
		for _, sg := range rows {
			id, idErr := uuidFromPG(sg.ID)
			if idErr != nil {
				return validationCache{}, fmt.Errorf("decode special group id: %w", idErr)
			}
			cache.specialGroupsByID[id] = sg.ID
		}
	}

	if len(groupAnchors) > 0 {
		rows, err := s.queries.GetAcademicGroupsByAnchorIDs(ctx, db.GetAcademicGroupsByAnchorIDsParams{
			InstitutionTz: s.loc.String(),
			AnchorIds:     groupAnchors,
		})
		if err != nil {
			return validationCache{}, fmt.Errorf("batch lookup academic groups by anchor: %w", err)
		}
		for _, ag := range rows {
			cache.academicGroupsByAnchor[strings.ToLower(ag.AnchorID)] = ag
		}
	}

	if len(canonicalKeys) > 0 {
		rows, err := s.queries.GetAcademicGroupsByCanonicalKeys(ctx, db.GetAcademicGroupsByCanonicalKeysParams{
			InstitutionTz: s.loc.String(),
			CanonicalKeys: canonicalKeys,
		})
		if err != nil {
			return validationCache{}, fmt.Errorf("batch lookup academic groups by canonical_key: %w", err)
		}
		for _, ag := range rows {
			cache.academicGroupsByKey[ag.CanonicalKey] = ag
		}
	}

	if (op == OpProgression || op == OpSubBatchAssignment) && len(cache.activeMemberships) > 0 {
		seenGIDs := make(map[uuid.UUID]struct{})
		var activeGroupPGIDs []pgtype.UUID
		for _, m := range cache.activeMemberships {
			gid, gErr := uuidFromPG(m.AcademicGroupID)
			if gErr != nil {
				return validationCache{}, fmt.Errorf("decode active membership academic_group_id: %w", gErr)
			}
			if _, ok := seenGIDs[gid]; !ok {
				seenGIDs[gid] = struct{}{}
				activeGroupPGIDs = append(activeGroupPGIDs, m.AcademicGroupID)
			}
		}
		if len(activeGroupPGIDs) > 0 {
			grpRows, gErr := s.queries.GetAcademicGroupsByIDs(ctx, db.GetAcademicGroupsByIDsParams{
				InstitutionTz: s.loc.String(),
				Ids:           activeGroupPGIDs,
			})
			if gErr != nil {
				return validationCache{}, fmt.Errorf("batch lookup active academic groups by id: %w", gErr)
			}
			for _, ag := range grpRows {
				gid, idErr := uuidFromPG(ag.ID)
				if idErr != nil {
					return validationCache{}, fmt.Errorf("decode academic group id: %w", idErr)
				}
				cache.academicGroupsByID[gid] = ag
			}
		}
	}

	if hasSubBatchValues {
		seenSBGroupIDs := make(map[uuid.UUID]struct{})
		var sbGroupPGIDs []pgtype.UUID
		for _, ag := range cache.academicGroupsByKey {
			gid, gErr := uuidFromPG(ag.ID)
			if gErr != nil {
				return validationCache{}, fmt.Errorf("decode academic group id for sub-batch lookup: %w", gErr)
			}
			if _, ok := seenSBGroupIDs[gid]; !ok {
				seenSBGroupIDs[gid] = struct{}{}
				sbGroupPGIDs = append(sbGroupPGIDs, ag.ID)
			}
		}
		if op == OpSubBatchAssignment {
			for gid, ag := range cache.academicGroupsByID {
				if _, ok := seenSBGroupIDs[gid]; !ok {
					seenSBGroupIDs[gid] = struct{}{}
					sbGroupPGIDs = append(sbGroupPGIDs, ag.ID)
				}
			}
		}
		if len(sbGroupPGIDs) > 0 {
			sbRows, sbErr := s.queries.ListAcademicSubBatchesByGroupIDs(ctx, sbGroupPGIDs)
			if sbErr != nil {
				return validationCache{}, fmt.Errorf("batch lookup academic sub-batches: %w", sbErr)
			}
			for _, sb := range sbRows {
				gid, gErr := uuidFromPG(sb.AcademicGroupID)
				if gErr != nil {
					return validationCache{}, fmt.Errorf("decode sub-batch academic_group_id: %w", gErr)
				}
				sbid, idErr := uuidFromPG(sb.ID)
				if idErr != nil {
					return validationCache{}, fmt.Errorf("decode sub-batch id: %w", idErr)
				}
				cache.subBatchesByGroupAndName[subBatchCacheKey{
					groupID:   gid,
					nameLower: strings.ToLower(sb.Name),
				}] = sbid
			}
		}
	}

	return cache, nil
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

func (s *Service) validateRowsStage2And3(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	levels []academic.HierarchyLevel,
	parsedRows []parsedCSVRow,
	defaultTiers map[string]*string,
	targetGroupIDs []uuid.UUID,
	opts ImportOptions,
) (stage2And3Output, error) {
	cache, err := s.prefetchValidationCache(ctx, op, levels, parsedRows, defaultTiers, targetGroupIDs, opts)
	if err != nil {
		return stage2And3Output{}, err
	}

	resolvedByKey := make(map[string]academic.AcademicGroup, len(cache.academicGroupsByKey))
	for k, row := range cache.academicGroupsByKey {
		grp, mapErr := academic.ToAcademicGroup(levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
		if mapErr != nil {
			return stage2And3Output{}, mapErr
		}
		resolvedByKey[k] = grp
	}

	groupTiersByID := make(map[uuid.UUID]map[string]*string, len(cache.academicGroupsByID))
	groupLabelByID := make(map[uuid.UUID]string, len(cache.academicGroupsByID))
	for gid, row := range cache.academicGroupsByID {
		var tiersMap map[string]*string
		if len(row.Tiers) > 0 {
			if uErr := json.Unmarshal(row.Tiers, &tiersMap); uErr != nil {
				return stage2And3Output{}, fmt.Errorf("decode academic group tiers: %w", uErr)
			}
		}
		groupTiersByID[gid] = tiersMap
		lbl := academic.FormatGroupLabel(levels, tiersMap)
		if lbl == "" {
			lbl = row.CanonicalKey
		}
		groupLabelByID[gid] = lbl
	}

	intakeKey := findIntakeTierKey(levels)

	today := academic.NormalizeDate(time.Now().In(s.loc))
	seenStrings := make(map[string]struct{})
	seenSecondary := make(map[string]struct{})
	seenSubjectNames := make(map[string]string)
	seenStudentIDs := make(map[uuid.UUID]struct{})
	autoCreateMap := make(map[string]AutoCreateGroupPreview)
	autoCreateList := make([]AutoCreateGroupPreview, 0)
	autoCreateSBMap := make(map[subBatchPreviewKey]struct{})
	autoCreateSBList := make([]AutoCreateSubBatchPreview, 0)
	transitionsByKey := make(map[string]*CohortTransitionSummary)

	out := make([]validatedRow, 0, len(parsedRows))

	for _, pr := range parsedRows {
		vr := validatedRow{
			rowNumber: pr.rowNumber,
			values:    pr.values,
		}
		if pr.colErr != "" {
			vr.failure = &rowFailure{code: ErrCodeInvalidColumnCount, message: pr.colErr}
			out = append(out, vr)
			continue
		}

		var valErr error
		switch op {
		case OpAcademicGroupCreate:
			vr.parsed, vr.failure, valErr = validateAcademicGroupCreateRow(levels, pr.values, defaultTiers, opts.Defaults, cache, seenStrings)
		case OpStudentOnboarding:
			vr.parsed, vr.autoCreateTarget, vr.autoCreateSubBatch, vr.skippedExisting, vr.failure, valErr = validateStudentOnboardingRow(levels, pr.values, defaultTiers, opts, today, cache, resolvedByKey, seenStrings, seenSecondary)
		case OpProgression:
			vr.parsed, vr.autoCreateTarget, vr.autoCreateSubBatch, vr.failure, valErr = validateProgressionRow(levels, pr.values, defaultTiers, opts.Defaults, today, cache, resolvedByKey, seenStudentIDs, seenStrings, seenSecondary)
		case OpCorrection:
			vr.parsed, vr.failure, valErr = validateCorrectionRow(levels, pr.values, defaultTiers, cache, seenStudentIDs, seenStrings, seenSecondary)
		case OpStudentConclude:
			vr.parsed, vr.failure, valErr = validateStudentConcludeRow(pr.values, opts.Defaults, cache, seenStudentIDs, seenStrings, seenSecondary)
		case OpSubBatchAssignment:
			vr.parsed, vr.autoCreateSubBatch, vr.skippedExisting, vr.failure, valErr = validateSubBatchAssignmentRow(pr.values, opts.Defaults, cache, groupLabelByID, seenStudentIDs, seenStrings, seenSecondary)
		case OpSubjectContextAssignment:
			vr.parsed, vr.failure, valErr = validateSubjectContextRow(levels, pr.values, defaultTiers, targetGroupIDs, cache, seenSubjectNames, seenStrings)
		case OpSpecialGroupMembership:
			vr.parsed, vr.failure, valErr = validateSpecialGroupRow(pr.values, cache, seenStrings)
		case OpEmployeeOnboarding:
			vr.parsed, vr.failure, valErr = validateEmployeeOnboardingRow(actorRole, pr.values, cache, seenStrings, seenSecondary)
		default:
			return stage2And3Output{}, badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
		}
		if valErr != nil {
			return stage2And3Output{}, valErr
		}

		if vr.failure == nil && !vr.skippedExisting && vr.autoCreateTarget != nil {
			if existing, ok := autoCreateMap[vr.autoCreateTarget.CanonicalKey]; ok {
				if !sameDateRange(existing.EffectiveFrom, existing.EffectiveTo, vr.autoCreateTarget.EffectiveFrom, vr.autoCreateTarget.EffectiveTo) {
					vr.failure = &rowFailure{
						code:    ErrCodeConflictingAutoCreateDates,
						message: fmt.Sprintf("Conflicting effective_from/effective_to dates for auto-created group %q", vr.autoCreateTarget.Label),
					}
					vr.autoCreateTarget = nil
					vr.autoCreateSubBatch = nil
				}
			} else {
				autoCreateMap[vr.autoCreateTarget.CanonicalKey] = *vr.autoCreateTarget
				autoCreateList = append(autoCreateList, *vr.autoCreateTarget)
			}
		}

		if vr.failure == nil && !vr.skippedExisting && vr.autoCreateSubBatch != nil {
			sbKey := subBatchPreviewKey{
				canonicalKey: vr.autoCreateSubBatch.CanonicalKey,
				nameLower:    strings.ToLower(vr.autoCreateSubBatch.SubBatchName),
			}
			if _, ok := autoCreateSBMap[sbKey]; !ok {
				autoCreateSBMap[sbKey] = struct{}{}
				autoCreateSBList = append(autoCreateSBList, *vr.autoCreateSubBatch)
			}
		}

		if op == OpProgression && vr.failure == nil && !vr.skippedExisting {
			pdata := vr.parsed.(progressionData)
			intakeChanged := false
			if intakeKey != "" {
				srcTiers := groupTiersByID[pdata.sourceGroupID]
				intakeChanged = intakeTierDiffers(intakeKey, srcTiers, pdata.tiers)
			}
			summary, exists := transitionsByKey[pdata.canonicalKey]
			if !exists {
				summary = &CohortTransitionSummary{
					TargetGroupID:  pdata.targetGroupID,
					TargetLabel:    pdata.targetLabel,
					StudentCount:   0,
					IsIntakeChange: false,
				}
				transitionsByKey[pdata.canonicalKey] = summary
			}
			summary.StudentCount++
			if intakeChanged {
				summary.IsIntakeChange = true
			}
		}

		out = append(out, vr)
	}

	var cohortTransitions []CohortTransitionSummary
	if op == OpProgression {
		cohortTransitions = make([]CohortTransitionSummary, 0, len(transitionsByKey))
		for _, summary := range transitionsByKey {
			cohortTransitions = append(cohortTransitions, *summary)
		}
		sort.Slice(cohortTransitions, func(i, j int) bool {
			return cohortTransitions[i].TargetLabel < cohortTransitions[j].TargetLabel
		})
	}

	return stage2And3Output{
		rows:                 out,
		autoCreateGroups:     autoCreateList,
		autoCreateSubBatches: autoCreateSBList,
		cohortTransitions:    cohortTransitions,
		resolvedGroupsByKey:  resolvedByKey,
		resolvedSubBatches:   cache.subBatchesByGroupAndName,
	}, nil
}

func findIntakeTierKey(levels []academic.HierarchyLevel) string {
	for _, lvl := range levels {
		if lvl.TierRole == academic.TierRoleIntake {
			return lvl.Key
		}
	}
	return ""
}

func intakeTierDiffers(intakeKey string, srcTiers, dstTiers map[string]*string) bool {
	if intakeKey == "" {
		return false
	}
	var srcVal, dstVal string
	if v := srcTiers[intakeKey]; v != nil {
		srcVal = strings.TrimSpace(*v)
	}
	if v := dstTiers[intakeKey]; v != nil {
		dstVal = strings.TrimSpace(*v)
	}
	return !strings.EqualFold(srcVal, dstVal)
}

func validateAcademicGroupCreateRow(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	defaults ImportDefaults,
	cache validationCache,
	seenCanonical map[string]struct{},
) (academicGroupCreateData, *rowFailure, error) {
	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return academicGroupCreateData{}, tierFail, nil
	}
	tiersDisplay, _, canonicalKey, err := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if err != nil {
		code, msg := classifyRowError(err)
		return academicGroupCreateData{}, &rowFailure{code: code, message: msg}, nil
	}

	var effFrom time.Time
	switch {
	case strings.TrimSpace(values["effective_from"]) != "":
		var fail *rowFailure
		effFrom, fail = parseRequiredDate(values["effective_from"], "effective_from")
		if fail != nil {
			return academicGroupCreateData{}, fail, nil
		}
	case defaults.EffectiveFrom != nil:
		effFrom = academic.NormalizeDate(*defaults.EffectiveFrom)
	default:
		return academicGroupCreateData{}, &rowFailure{code: ErrCodeInvalidDate, message: "effective_from is required (YYYY-MM-DD)"}, nil
	}

	var effTo *time.Time
	if strings.TrimSpace(values["effective_to"]) != "" {
		var fail *rowFailure
		effTo, fail = parseOptionalDate(values["effective_to"], "effective_to")
		if fail != nil {
			return academicGroupCreateData{}, fail, nil
		}
	} else if defaults.EffectiveTo != nil {
		t := academic.NormalizeDate(*defaults.EffectiveTo)
		effTo = &t
	}
	if effTo != nil && effTo.Before(effFrom) {
		return academicGroupCreateData{}, &rowFailure{code: academic.ErrCodeInvalidDateRange, message: "effective_to must be on or after effective_from"}, nil
	}

	if _, dup := seenCanonical[canonicalKey]; dup {
		return academicGroupCreateData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: "Duplicate academic group tiers in CSV"}, nil
	}
	seenCanonical[canonicalKey] = struct{}{}

	if _, exists := cache.academicGroupsByKey[canonicalKey]; exists {
		return academicGroupCreateData{}, &rowFailure{code: academic.ErrCodeAcademicGroupAlreadyExists, message: "An academic group with these tier values already exists"}, nil
	}

	return academicGroupCreateData{
		canonicalKey:  canonicalKey,
		tiers:         tiersDisplay,
		effectiveFrom: effFrom,
		effectiveTo:   effTo,
	}, nil, nil
}

func normalizeOptionalSubBatchName(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, academic.NoneTierSentinel) {
		return nil
	}
	return &trimmed
}

func validateStudentOnboardingRow(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	opts ImportOptions,
	today time.Time,
	cache validationCache,
	resolvedByKey map[string]academic.AcademicGroup,
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (studentOnboardingData, *AutoCreateGroupPreview, *AutoCreateSubBatchPreview, bool, *rowFailure, error) {
	name := strings.TrimSpace(values["name"])
	if name == "" {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeInvalidInput, message: "name is required"}, nil
	}
	email, fail := normalizeEmail(values["email"])
	if fail != nil {
		return studentOnboardingData{}, nil, nil, false, fail, nil
	}
	enrollment := strings.TrimSpace(values["enrollment_number"])
	if enrollment == "" {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeAffiliationRequired, message: "enrollment_number is required"}, nil
	}

	if _, dup := seenEmails[email]; dup {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate email %q in CSV", email)}, nil
	}
	enrKey := strings.ToLower(enrollment)
	if _, dup := seenEnrollments[enrKey]; dup {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate enrollment_number %q in CSV", enrollment)}, nil
	}
	seenEmails[email] = struct{}{}
	seenEnrollments[enrKey] = struct{}{}

	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return studentOnboardingData{}, nil, nil, false, tierFail, nil
	}
	tiersDisplay, _, canonicalKey, err := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if err != nil {
		code, msg := classifyRowError(err)
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: code, message: msg}, nil
	}

	startedAt := time.Now().UTC()
	if rawStarted := strings.TrimSpace(values["started_at"]); rawStarted != "" {
		parsedTS, tsFail := parseTimestampFlexible(rawStarted, "started_at")
		if tsFail != nil {
			return studentOnboardingData{}, nil, nil, false, tsFail, nil
		}
		startedAt = parsedTS
	} else if opts.Defaults.StartedAt != nil {
		startedAt = opts.Defaults.StartedAt.UTC()
	}

	effFrom := today
	if rawFrom := strings.TrimSpace(values["effective_from"]); rawFrom != "" {
		parsedFrom, dateFail := parseRequiredDate(rawFrom, "effective_from")
		if dateFail != nil {
			return studentOnboardingData{}, nil, nil, false, dateFail, nil
		}
		effFrom = parsedFrom
	} else if opts.Defaults.EffectiveFrom != nil {
		effFrom = academic.NormalizeDate(*opts.Defaults.EffectiveFrom)
	}

	var effTo *time.Time
	if strings.TrimSpace(values["effective_to"]) != "" {
		var dateFail *rowFailure
		effTo, dateFail = parseOptionalDate(values["effective_to"], "effective_to")
		if dateFail != nil {
			return studentOnboardingData{}, nil, nil, false, dateFail, nil
		}
	} else if opts.Defaults.EffectiveTo != nil {
		t := academic.NormalizeDate(*opts.Defaults.EffectiveTo)
		effTo = &t
	}
	if effTo != nil && effTo.Before(effFrom) {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: academic.ErrCodeInvalidDateRange, message: "effective_to must be on or after effective_from"}, nil
	}

	byEmail, emailFound := cache.personsByEmail[email]
	byEnroll, enrollFound := cache.personsByEnrollment[enrKey]

	if opts.SkipAlreadyOnboarded && emailFound && enrollFound && byEmail.id == byEnroll.id {
		if existingGrp, grpFound := cache.academicGroupsByKey[canonicalKey]; grpFound {
			if active, actFound := cache.activeMemberships[byEmail.id]; actFound && active.AcademicGroupID == existingGrp.ID {
				return studentOnboardingData{}, nil, nil, true, nil, nil
			}
		}
	}

	if emailFound {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeEmailAlreadyExists, message: fmt.Sprintf("A person with email %q already exists", email)}, nil
	}
	if enrollFound {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeEnrollmentAlreadyExists, message: fmt.Sprintf("Enrollment number %q already exists", enrollment)}, nil
	}

	autoPreview, grpFail := inspectTargetGroupForAutoCreateFromCache(levels, tiersDisplay, canonicalKey, effFrom, effTo, today, cache)
	if grpFail != nil {
		return studentOnboardingData{}, nil, nil, false, grpFail, nil
	}

	subBatchName := normalizeOptionalSubBatchName(values["sub_batch"])
	var autoSBPreview *AutoCreateSubBatchPreview
	if subBatchName != nil {
		if existingGrp, found := resolvedByKey[canonicalKey]; found {
			key := subBatchCacheKey{groupID: existingGrp.ID, nameLower: strings.ToLower(*subBatchName)}
			if _, sbFound := cache.subBatchesByGroupAndName[key]; !sbFound {
				gid := existingGrp.ID
				autoSBPreview = &AutoCreateSubBatchPreview{
					AcademicGroupID:    &gid,
					CanonicalKey:       canonicalKey,
					AcademicGroupLabel: existingGrp.Label,
					SubBatchName:       *subBatchName,
				}
			}
		} else if autoPreview != nil {
			autoSBPreview = &AutoCreateSubBatchPreview{
				AcademicGroupID:    nil,
				CanonicalKey:       canonicalKey,
				AcademicGroupLabel: autoPreview.Label,
				SubBatchName:       *subBatchName,
			}
		}
	}

	return studentOnboardingData{
		name:             name,
		email:            email,
		phone:            trimOptionalString(values["phone"]),
		enrollmentNumber: enrollment,
		canonicalKey:     canonicalKey,
		tiers:            tiersDisplay,
		subBatchName:     subBatchName,
		startedAt:        startedAt,
		effectiveFrom:    effFrom,
		effectiveTo:      effTo,
	}, autoPreview, autoSBPreview, false, nil, nil
}

func validateProgressionRow(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	defaults ImportDefaults,
	today time.Time,
	cache validationCache,
	resolvedByKey map[string]academic.AcademicGroup,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (progressionData, *AutoCreateGroupPreview, *AutoCreateSubBatchPreview, *rowFailure, error) {
	active, fail, err := resolveStudentWithActivePlacementFromCache(values, cache, seenStudentIDs, seenEmails, seenEnrollments)
	if err != nil {
		return progressionData{}, nil, nil, nil, err
	}
	if fail != nil {
		return progressionData{}, nil, nil, fail, nil
	}

	var effectiveAt time.Time
	if rawEffAt := strings.TrimSpace(values["effective_at"]); rawEffAt != "" {
		var tsFail *rowFailure
		effectiveAt, tsFail = parseTimestampFlexible(rawEffAt, "effective_at")
		if tsFail != nil {
			return progressionData{}, nil, nil, tsFail, nil
		}
	} else if defaults.EffectiveAt != nil {
		effectiveAt = defaults.EffectiveAt.UTC()
	} else {
		return progressionData{}, nil, nil, &rowFailure{code: ErrCodeInvalidTimestamp, message: "effective_at is required"}, nil
	}
	if !effectiveAt.After(active.startedAt) {
		return progressionData{}, nil, nil, &rowFailure{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the current placement started_at"}, nil
	}
	if active.activeSubBatchStart != nil && !effectiveAt.After(*active.activeSubBatchStart) {
		return progressionData{}, nil, nil, &rowFailure{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the active sub-batch membership started_at"}, nil
	}

	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return progressionData{}, nil, nil, tierFail, nil
	}
	tiersDisplay, _, canonicalKey, tierErr := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if tierErr != nil {
		code, msg := classifyRowError(tierErr)
		return progressionData{}, nil, nil, &rowFailure{code: code, message: msg}, nil
	}

	effFrom := today
	if rawFrom := strings.TrimSpace(values["effective_from"]); rawFrom != "" {
		parsedFrom, dateFail := parseRequiredDate(rawFrom, "effective_from")
		if dateFail != nil {
			return progressionData{}, nil, nil, dateFail, nil
		}
		effFrom = parsedFrom
	} else if defaults.EffectiveFrom != nil {
		effFrom = academic.NormalizeDate(*defaults.EffectiveFrom)
	}
	var effTo *time.Time
	if strings.TrimSpace(values["effective_to"]) != "" {
		var dateFail *rowFailure
		effTo, dateFail = parseOptionalDate(values["effective_to"], "effective_to")
		if dateFail != nil {
			return progressionData{}, nil, nil, dateFail, nil
		}
	} else if defaults.EffectiveTo != nil {
		t := academic.NormalizeDate(*defaults.EffectiveTo)
		effTo = &t
	}
	if effTo != nil && effTo.Before(effFrom) {
		return progressionData{}, nil, nil, &rowFailure{code: academic.ErrCodeInvalidDateRange, message: "effective_to must be on or after effective_from"}, nil
	}

	subBatchName := normalizeOptionalSubBatchName(values["sub_batch"])

	if existingGrp, found := resolvedByKey[canonicalKey]; found {
		if existingGrp.ID == active.activeGroupID {
			return progressionData{}, nil, nil, &rowFailure{code: ErrCodeAlreadyInTargetGroup, message: "Student is already placed in the target academic group"}, nil
		}
		if existingGrp.LifecycleState != academic.LifecycleOpen {
			return progressionData{}, nil, nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}, nil
		}

		var autoSBPreview *AutoCreateSubBatchPreview
		if subBatchName != nil {
			key := subBatchCacheKey{groupID: existingGrp.ID, nameLower: strings.ToLower(*subBatchName)}
			if _, sbFound := cache.subBatchesByGroupAndName[key]; !sbFound {
				gid := existingGrp.ID
				autoSBPreview = &AutoCreateSubBatchPreview{
					AcademicGroupID:    &gid,
					CanonicalKey:       canonicalKey,
					AcademicGroupLabel: existingGrp.Label,
					SubBatchName:       *subBatchName,
				}
			}
		}

		targetGID := existingGrp.ID
		return progressionData{
			studentID:          active.studentID,
			activeMembershipID: active.membershipID,
			sourceGroupID:      active.activeGroupID,
			targetGroupID:      &targetGID,
			canonicalKey:       canonicalKey,
			targetLabel:        existingGrp.Label,
			tiers:              tiersDisplay,
			subBatchName:       subBatchName,
			effectiveAt:        effectiveAt,
			effectiveFrom:      effFrom,
			effectiveTo:        effTo,
		}, nil, autoSBPreview, nil, nil
	}

	if deriveLifecycle(effFrom, effTo, today) != academic.LifecycleOpen {
		return progressionData{}, nil, nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Auto-created target academic group must be OPEN"}, nil
	}

	label := academic.FormatGroupLabel(levels, tiersDisplay)
	if label == "" {
		label = canonicalKey
	}
	preview := &AutoCreateGroupPreview{
		CanonicalKey:  canonicalKey,
		Label:         label,
		Tiers:         tiersDisplay,
		EffectiveFrom: effFrom,
		EffectiveTo:   effTo,
	}

	var autoSBPreview *AutoCreateSubBatchPreview
	if subBatchName != nil {
		autoSBPreview = &AutoCreateSubBatchPreview{
			AcademicGroupID:    nil,
			CanonicalKey:       canonicalKey,
			AcademicGroupLabel: label,
			SubBatchName:       *subBatchName,
		}
	}

	return progressionData{
		studentID:          active.studentID,
		activeMembershipID: active.membershipID,
		sourceGroupID:      active.activeGroupID,
		targetGroupID:      nil,
		canonicalKey:       canonicalKey,
		targetLabel:        label,
		tiers:              tiersDisplay,
		subBatchName:       subBatchName,
		effectiveAt:        effectiveAt,
		effectiveFrom:      effFrom,
		effectiveTo:        effTo,
	}, preview, autoSBPreview, nil, nil
}

func validateCorrectionRow(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	cache validationCache,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (correctionData, *rowFailure, error) {
	active, fail, err := resolveStudentWithActivePlacementFromCache(values, cache, seenStudentIDs, seenEmails, seenEnrollments)
	if err != nil {
		return correctionData{}, nil, err
	}
	if fail != nil {
		return correctionData{}, fail, nil
	}

	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return correctionData{}, tierFail, nil
	}
	_, _, canonicalKey, tierErr := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if tierErr != nil {
		code, msg := classifyRowError(tierErr)
		return correctionData{}, &rowFailure{code: code, message: msg}, nil
	}

	grp, found := cache.academicGroupsByKey[canonicalKey]
	if !found {
		return correctionData{}, &rowFailure{code: ErrCodeAcademicGroupNotFound, message: "Target academic group does not exist (correction does not auto-create groups)"}, nil
	}
	if grp.LifecycleState != academic.LifecycleOpen {
		return correctionData{}, &rowFailure{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}, nil
	}
	targetGroupID, idErr := uuidFromPG(grp.ID)
	if idErr != nil {
		return correctionData{}, nil, fmt.Errorf("decode target group id: %w", idErr)
	}

	var subBatchID *uuid.UUID
	clearSubBatch := false
	rawSB := strings.TrimSpace(values["sub_batch"])
	if strings.EqualFold(rawSB, academic.NoneTierSentinel) {
		clearSubBatch = true
	} else if rawSB != "" {
		sbID, sbFound := cache.subBatchesByGroupAndName[subBatchCacheKey{
			groupID:   targetGroupID,
			nameLower: strings.ToLower(rawSB),
		}]
		if !sbFound {
			return correctionData{}, &rowFailure{
				code:    ErrCodeNotFound,
				message: fmt.Sprintf("Sub-batch %q does not exist in target academic group (correction does not auto-create sub-batches)", rawSB),
			}, nil
		}
		subBatchID = &sbID
	}

	return correctionData{
		studentID:          active.studentID,
		activeMembershipID: active.membershipID,
		targetGroupID:      targetGroupID,
		subBatchID:         subBatchID,
		clearSubBatch:      clearSubBatch,
	}, nil, nil
}

func validateStudentConcludeRow(
	values map[string]string,
	defaults ImportDefaults,
	cache validationCache,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (studentConcludeData, *rowFailure, error) {
	active, fail, err := resolveStudentWithActivePlacementFromCache(values, cache, seenStudentIDs, seenEmails, seenEnrollments)
	if err != nil {
		return studentConcludeData{}, nil, err
	}
	if fail != nil {
		return studentConcludeData{}, fail, nil
	}

	var effectiveAt time.Time
	if rawEffAt := strings.TrimSpace(values["effective_at"]); rawEffAt != "" {
		var tsFail *rowFailure
		effectiveAt, tsFail = parseTimestampFlexible(rawEffAt, "effective_at")
		if tsFail != nil {
			return studentConcludeData{}, tsFail, nil
		}
	} else if defaults.EffectiveAt != nil {
		effectiveAt = defaults.EffectiveAt.UTC()
	} else {
		return studentConcludeData{}, &rowFailure{code: ErrCodeInvalidTimestamp, message: "effective_at is required"}, nil
	}

	if !effectiveAt.After(active.startedAt) {
		return studentConcludeData{}, &rowFailure{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the current placement started_at"}, nil
	}
	if active.activeSubBatchStart != nil && !effectiveAt.After(*active.activeSubBatchStart) {
		return studentConcludeData{}, &rowFailure{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the active sub-batch membership started_at"}, nil
	}

	return studentConcludeData{
		studentID:          active.studentID,
		activeMembershipID: active.membershipID,
		effectiveAt:        effectiveAt,
	}, nil, nil
}

func validateSubBatchAssignmentRow(
	values map[string]string,
	defaults ImportDefaults,
	cache validationCache,
	groupLabelByID map[uuid.UUID]string,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (subBatchAssignmentData, *AutoCreateSubBatchPreview, bool, *rowFailure, error) {
	active, fail, err := resolveStudentWithActivePlacementFromCache(values, cache, seenStudentIDs, seenEmails, seenEnrollments)
	if err != nil {
		return subBatchAssignmentData{}, nil, false, nil, err
	}
	if fail != nil {
		return subBatchAssignmentData{}, nil, false, fail, nil
	}

	rawSB := strings.TrimSpace(values["sub_batch"])
	if rawSB == "" {
		return subBatchAssignmentData{}, nil, false, &rowFailure{
			code:    ErrCodeInvalidInput,
			message: "sub_batch is required (use __none__ to clear an active sub-batch)",
		}, nil
	}

	var effectiveAt time.Time
	if rawEffAt := strings.TrimSpace(values["effective_at"]); rawEffAt != "" {
		var tsFail *rowFailure
		effectiveAt, tsFail = parseTimestampFlexible(rawEffAt, "effective_at")
		if tsFail != nil {
			return subBatchAssignmentData{}, nil, false, tsFail, nil
		}
	} else if defaults.EffectiveAt != nil {
		effectiveAt = defaults.EffectiveAt.UTC()
	} else {
		return subBatchAssignmentData{}, nil, false, &rowFailure{code: ErrCodeInvalidTimestamp, message: "effective_at is required"}, nil
	}

	if effectiveAt.Before(active.startedAt) {
		return subBatchAssignmentData{}, nil, false, &rowFailure{
			code:    ErrCodeInvalidPlacementInterval,
			message: "effective_at cannot be before the parent placement started_at",
		}, nil
	}

	if strings.EqualFold(rawSB, academic.NoneTierSentinel) {
		if active.activeSubBatchID == nil {
			return subBatchAssignmentData{}, nil, true, nil, nil
		}
		if active.activeSubBatchStart != nil && !effectiveAt.After(*active.activeSubBatchStart) {
			return subBatchAssignmentData{}, nil, false, &rowFailure{
				code:    ErrCodeInvalidPlacementInterval,
				message: "effective_at must be strictly after the active sub-batch membership started_at",
			}, nil
		}
		return subBatchAssignmentData{
			studentID:          active.studentID,
			activeMembershipID: active.membershipID,
			activeGroupID:      active.activeGroupID,
			clearSubBatch:      true,
			effectiveAt:        effectiveAt,
		}, nil, false, nil, nil
	}

	if active.activeSubBatchName != nil && strings.EqualFold(*active.activeSubBatchName, rawSB) {
		return subBatchAssignmentData{}, nil, true, nil, nil
	}
	if active.activeSubBatchStart != nil && !effectiveAt.After(*active.activeSubBatchStart) {
		return subBatchAssignmentData{}, nil, false, &rowFailure{
			code:    ErrCodeInvalidPlacementInterval,
			message: "effective_at must be strictly after the active sub-batch membership started_at",
		}, nil
	}

	var autoSBPreview *AutoCreateSubBatchPreview
	key := subBatchCacheKey{groupID: active.activeGroupID, nameLower: strings.ToLower(rawSB)}
	if _, found := cache.subBatchesByGroupAndName[key]; !found {
		grp := cache.academicGroupsByID[active.activeGroupID]
		gid := active.activeGroupID
		lbl := groupLabelByID[active.activeGroupID]
		if lbl == "" {
			lbl = grp.CanonicalKey
		}
		autoSBPreview = &AutoCreateSubBatchPreview{
			AcademicGroupID:    &gid,
			CanonicalKey:       grp.CanonicalKey,
			AcademicGroupLabel: lbl,
			SubBatchName:       rawSB,
		}
	}

	sbNameCopy := rawSB
	return subBatchAssignmentData{
		studentID:          active.studentID,
		activeMembershipID: active.membershipID,
		activeGroupID:      active.activeGroupID,
		subBatchName:       &sbNameCopy,
		clearSubBatch:      false,
		effectiveAt:        effectiveAt,
	}, autoSBPreview, false, nil, nil
}

func validateSubjectContextRow(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	targetGroupIDs []uuid.UUID,
	cache validationCache,
	seenSubjectNames map[string]string,
	seenPairs map[string]struct{},
) (subjectContextData, *rowFailure, error) {
	code := strings.TrimSpace(values["subject_code"])
	name := strings.TrimSpace(values["subject_name"])
	if code == "" {
		return subjectContextData{}, &rowFailure{code: ErrCodeInvalidInput, message: "subject_code is required"}, nil
	}
	if name == "" {
		return subjectContextData{}, &rowFailure{code: ErrCodeInvalidInput, message: "subject_name is required"}, nil
	}

	codeKey := strings.ToLower(code)
	if existing, found := cache.subjectsByCode[codeKey]; found {
		if strings.TrimSpace(existing.Name) != name {
			return subjectContextData{}, &rowFailure{
				code:    ErrCodeSubjectNameMismatch,
				message: fmt.Sprintf("Subject code %q already exists with title %q", existing.SubjectCode, existing.Name),
			}, nil
		}
	}
	if prevName, seen := seenSubjectNames[codeKey]; seen && prevName != name {
		return subjectContextData{}, &rowFailure{
			code:    ErrCodeSubjectNameMismatch,
			message: fmt.Sprintf("Conflicting subject_name %q for subject_code %q (expected %q)", name, code, prevName),
		}, nil
	}

	var rowTargetGroupID uuid.UUID
	pairKey := codeKey
	if len(targetGroupIDs) == 0 {
		rawAnchor := strings.TrimSpace(values["group_anchor_id"])
		if rawAnchor != "" {
			anchorKey := strings.ToLower(rawAnchor)
			if anchor, ok := academic.ExtractTrailingAnchorID(rawAnchor); ok {
				anchorKey = anchor
			}
			grp, found := cache.academicGroupsByAnchor[anchorKey]
			if !found {
				return subjectContextData{}, &rowFailure{code: ErrCodeAcademicGroupNotFound, message: fmt.Sprintf("Academic group %q not found", rawAnchor)}, nil
			}
			uid, idErr := uuidFromPG(grp.ID)
			if idErr != nil {
				return subjectContextData{}, nil, fmt.Errorf("decode academic group id: %w", idErr)
			}
			rowTargetGroupID = uid
		} else {
			if len(levels) == 0 {
				return subjectContextData{}, &rowFailure{code: ErrCodeAcademicGroupNotFound, message: "Academic hierarchy levels must be configured for tier-based subject assignment"}, nil
			}
			rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
			if tierFail != nil {
				return subjectContextData{}, tierFail, nil
			}
			_, _, canonicalKey, tierErr := academic.BuildAcademicGroupTiers(levels, rawTiers)
			if tierErr != nil {
				code, msg := classifyRowError(tierErr)
				return subjectContextData{}, &rowFailure{code: code, message: msg}, nil
			}
			grp, found := cache.academicGroupsByKey[canonicalKey]
			if !found {
				return subjectContextData{}, &rowFailure{code: ErrCodeAcademicGroupNotFound, message: "Target academic group does not exist"}, nil
			}
			uid, idErr := uuidFromPG(grp.ID)
			if idErr != nil {
				return subjectContextData{}, nil, fmt.Errorf("decode academic group id: %w", idErr)
			}
			rowTargetGroupID = uid
		}
		pairKey = codeKey + "|" + rowTargetGroupID.String()
	}

	if _, dup := seenPairs[pairKey]; dup {
		if len(targetGroupIDs) == 0 {
			return subjectContextData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate subject_code %q for target academic group in CSV", code)}, nil
		}
		return subjectContextData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate subject_code %q in CSV", code)}, nil
	}
	seenSubjectNames[codeKey] = name
	seenPairs[pairKey] = struct{}{}

	return subjectContextData{
		subjectCode:   code,
		subjectName:   name,
		targetGroupID: rowTargetGroupID,
	}, nil, nil
}

func validateSpecialGroupRow(
	values map[string]string,
	cache validationCache,
	seenPairs map[string]struct{},
) (specialGroupMembershipData, *rowFailure, error) {
	rawGroup := strings.TrimSpace(values["special_group_anchor_id"])
	if rawGroup == "" {
		return specialGroupMembershipData{}, &rowFailure{code: ErrCodeInvalidInput, message: "special_group_anchor_id is required"}, nil
	}
	email, fail := normalizeEmail(values["email"])
	if fail != nil {
		return specialGroupMembershipData{}, fail, nil
	}

	sgID, sgFail, err := resolveSpecialGroupIDFromCache(rawGroup, cache)
	if err != nil {
		return specialGroupMembershipData{}, nil, err
	}

	pairKey := strings.ToLower(rawGroup) + "|" + email
	if sgID != uuid.Nil {
		pairKey = sgID.String() + "|" + email
	}
	if _, dup := seenPairs[pairKey]; dup {
		return specialGroupMembershipData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: "Duplicate special group membership in CSV"}, nil
	}
	seenPairs[pairKey] = struct{}{}

	if sgFail != nil {
		return specialGroupMembershipData{}, sgFail, nil
	}

	personRow, found := cache.personsByEmail[email]
	if !found {
		return specialGroupMembershipData{}, &rowFailure{code: ErrCodePersonNotFound, message: fmt.Sprintf("Person with email %q not found", email)}, nil
	}
	if personRow.accountStatus != "ACTIVE" {
		return specialGroupMembershipData{}, &rowFailure{code: ErrCodePersonDeactivated, message: "Person account is deactivated"}, nil
	}

	return specialGroupMembershipData{
		specialGroupID: sgID,
		personID:       personRow.id,
	}, nil, nil
}

func validateEmployeeOnboardingRow(
	actorRole auth.Role,
	values map[string]string,
	cache validationCache,
	seenEmails map[string]struct{},
	seenEmployeeIDs map[string]struct{},
) (employeeOnboardingData, *rowFailure, error) {
	name := strings.TrimSpace(values["name"])
	if name == "" {
		return employeeOnboardingData{}, &rowFailure{code: ErrCodeInvalidInput, message: "name is required"}, nil
	}
	email, fail := normalizeEmail(values["email"])
	if fail != nil {
		return employeeOnboardingData{}, fail, nil
	}

	roleStr := strings.ToUpper(strings.TrimSpace(values["role"]))
	if !isAllowedEmployeeCSVRole(auth.Role(roleStr)) {
		return employeeOnboardingData{}, &rowFailure{
			code:    ErrCodeInvalidRole,
			message: fmt.Sprintf("Role %q is invalid for EMPLOYEE_ONBOARDING (allowed: FACULTY, GUEST_INSTRUCTOR, MANAGEMENT)", values["role"]),
		}, nil
	}
	if actorRole == auth.RoleManagement && isElevatedRole(roleStr) {
		return employeeOnboardingData{}, &rowFailure{
			code:    ErrCodeForbidden,
			message: "MANAGEMENT cannot onboard or modify ADMIN or MANAGEMENT accounts",
		}, nil
	}

	empID := trimOptionalString(values["employee_id"])
	if (auth.Role(roleStr) == auth.RoleFaculty || auth.Role(roleStr) == auth.RoleGuestInstructor) && empID == nil {
		return employeeOnboardingData{}, &rowFailure{
			code:    ErrCodeAffiliationRequired,
			message: "employee_id is required for FACULTY or GUEST_INSTRUCTOR",
		}, nil
	}

	if _, dup := seenEmails[email]; dup {
		return employeeOnboardingData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate email %q in CSV", email)}, nil
	}
	if empID != nil {
		empKey := strings.ToLower(*empID)
		if _, dup := seenEmployeeIDs[empKey]; dup {
			return employeeOnboardingData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate employee_id %q in CSV", *empID)}, nil
		}
		seenEmployeeIDs[empKey] = struct{}{}
	}
	seenEmails[email] = struct{}{}

	if existingPerson, found := cache.personsByEmail[email]; found {
		if existingPerson.accountStatus != "ACTIVE" {
			return employeeOnboardingData{}, &rowFailure{code: ErrCodePersonDeactivated, message: "Person account is deactivated"}, nil
		}
		if actorRole == auth.RoleManagement && hasElevatedRole(existingPerson.roles) {
			return employeeOnboardingData{}, &rowFailure{
				code:    ErrCodeForbidden,
				message: "MANAGEMENT cannot modify ADMIN or MANAGEMENT accounts",
			}, nil
		}
		if existingPerson.employeeID != nil {
			if empID != nil && !strings.EqualFold(strings.TrimSpace(*existingPerson.employeeID), *empID) {
				return employeeOnboardingData{}, &rowFailure{
					code:    ErrCodeEmployeeIDMismatch,
					message: fmt.Sprintf("Person already holds employee_id %q", *existingPerson.employeeID),
				}, nil
			}
		} else if empID != nil {
			if ownerID, taken := cache.employeeIDOwners[strings.ToLower(*empID)]; taken && ownerID != existingPerson.id {
				return employeeOnboardingData{}, &rowFailure{
					code:    ErrCodeEmployeeIDAlreadyExists,
					message: fmt.Sprintf("Employee ID %q already belongs to another person", *empID),
				}, nil
			}
		}
	} else if empID != nil {
		if _, taken := cache.employeeIDOwners[strings.ToLower(*empID)]; taken {
			return employeeOnboardingData{}, &rowFailure{
				code:    ErrCodeEmployeeIDAlreadyExists,
				message: fmt.Sprintf("Employee ID %q already belongs to another person", *empID),
			}, nil
		}
	}

	return employeeOnboardingData{
		name:       name,
		email:      email,
		phone:      trimOptionalString(values["phone"]),
		employeeID: empID,
		role:       roleStr,
	}, nil, nil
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

func resolveStudentWithActivePlacementFromCache(
	values map[string]string,
	cache validationCache,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (resolvedActivePlacement, *rowFailure, error) {
	rawEnrollment := strings.TrimSpace(values["enrollment_number"])
	rawEmail := strings.TrimSpace(values["email"])
	if rawEnrollment == "" && rawEmail == "" {
		return resolvedActivePlacement{}, &rowFailure{code: ErrCodeInvalidInput, message: "enrollment_number or email is required"}, nil
	}

	var normEmail string
	if rawEmail != "" {
		var fail *rowFailure
		normEmail, fail = normalizeEmail(rawEmail)
		if fail != nil {
			return resolvedActivePlacement{}, fail, nil
		}
		if _, dup := seenEmails[normEmail]; dup {
			return resolvedActivePlacement{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate student email %q in CSV", normEmail)}, nil
		}
		seenEmails[normEmail] = struct{}{}
	}
	if rawEnrollment != "" {
		enrKey := strings.ToLower(rawEnrollment)
		if _, dup := seenEnrollments[enrKey]; dup {
			return resolvedActivePlacement{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate student enrollment_number %q in CSV", rawEnrollment)}, nil
		}
		seenEnrollments[enrKey] = struct{}{}
	}

	var byEnroll personCacheEntry
	var hasEnroll bool
	if rawEnrollment != "" {
		entry, ok := cache.personsByEnrollment[strings.ToLower(rawEnrollment)]
		if !ok {
			return resolvedActivePlacement{}, &rowFailure{code: ErrCodePersonNotFound, message: fmt.Sprintf("Student with enrollment_number %q not found", rawEnrollment)}, nil
		}
		byEnroll = entry
		hasEnroll = true
	}

	var byEmail personCacheEntry
	var hasEmail bool
	if normEmail != "" {
		entry, ok := cache.personsByEmail[normEmail]
		if !ok {
			return resolvedActivePlacement{}, &rowFailure{code: ErrCodePersonNotFound, message: fmt.Sprintf("Student with email %q not found", normEmail)}, nil
		}
		byEmail = entry
		hasEmail = true
	}

	var resolved personCacheEntry
	switch {
	case hasEnroll && hasEmail:
		if byEnroll.id != byEmail.id {
			return resolvedActivePlacement{}, &rowFailure{code: ErrCodeStudentMismatch, message: "enrollment_number and email refer to different persons"}, nil
		}
		resolved = byEnroll
	case hasEnroll:
		resolved = byEnroll
	default:
		resolved = byEmail
	}

	if _, dup := seenStudentIDs[resolved.id]; dup {
		return resolvedActivePlacement{}, &rowFailure{code: ErrCodeDuplicateInFile, message: "Duplicate student in CSV"}, nil
	}
	seenStudentIDs[resolved.id] = struct{}{}

	if resolved.accountStatus != "ACTIVE" {
		return resolvedActivePlacement{}, &rowFailure{code: ErrCodePersonDeactivated, message: "Student account is deactivated"}, nil
	}
	if !hasRole(resolved.roles, auth.RoleStudent) {
		return resolvedActivePlacement{}, &rowFailure{code: ErrCodeInvalidRole, message: "Person does not hold STUDENT role"}, nil
	}

	active, hasActive := cache.activeMemberships[resolved.id]
	if !hasActive {
		return resolvedActivePlacement{}, &rowFailure{code: ErrCodeNoActivePlacement, message: "Student does not have an active academic group placement"}, nil
	}
	membershipID, err := uuidFromPG(active.ID)
	if err != nil {
		return resolvedActivePlacement{}, nil, fmt.Errorf("decode membership id: %w", err)
	}
	activeGroupID, err := uuidFromPG(active.AcademicGroupID)
	if err != nil {
		return resolvedActivePlacement{}, nil, fmt.Errorf("decode active academic_group_id: %w", err)
	}

	var activeSBID *uuid.UUID
	var activeSBStart *time.Time
	if active.SubBatchID.Valid {
		sbID, sbErr := uuidFromPG(active.SubBatchID)
		if sbErr != nil {
			return resolvedActivePlacement{}, nil, fmt.Errorf("decode active sub_batch_id: %w", sbErr)
		}
		activeSBID = &sbID
	}
	if active.SubBatchStartedAt.Valid {
		t := active.SubBatchStartedAt.Time.UTC()
		activeSBStart = &t
	}

	return resolvedActivePlacement{
		studentID:           resolved.id,
		membershipID:        membershipID,
		activeGroupID:       activeGroupID,
		startedAt:           active.StartedAt.Time.UTC(),
		activeSubBatchID:    activeSBID,
		activeSubBatchName:  active.SubBatchName,
		activeSubBatchStart: activeSBStart,
	}, nil, nil
}

func inspectTargetGroupForAutoCreateFromCache(
	levels []academic.HierarchyLevel,
	tiersDisplay map[string]*string,
	canonicalKey string,
	effFrom time.Time,
	effTo *time.Time,
	today time.Time,
	cache validationCache,
) (*AutoCreateGroupPreview, *rowFailure) {
	if existingGrp, found := cache.academicGroupsByKey[canonicalKey]; found {
		if existingGrp.LifecycleState != academic.LifecycleOpen {
			return nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}
		}
		return nil, nil
	}

	if deriveLifecycle(effFrom, effTo, today) != academic.LifecycleOpen {
		return nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Auto-created academic group must be OPEN"}
	}

	label := academic.FormatGroupLabel(levels, tiersDisplay)
	if label == "" {
		label = canonicalKey
	}
	return &AutoCreateGroupPreview{
		CanonicalKey:  canonicalKey,
		Label:         label,
		Tiers:         tiersDisplay,
		EffectiveFrom: effFrom,
		EffectiveTo:   effTo,
	}, nil
}

func resolveSpecialGroupIDFromCache(raw string, cache validationCache) (uuid.UUID, *rowFailure, error) {
	if anchor, ok := academic.ExtractTrailingAnchorID(raw); ok {
		if pgID, found := cache.specialGroupsByAnchor[anchor]; found {
			id, idErr := uuidFromPG(pgID)
			return id, nil, idErr
		}
	}
	if uid, parseErr := uuid.Parse(strings.TrimSpace(raw)); parseErr == nil {
		if pgID, found := cache.specialGroupsByID[uid]; found {
			id, idErr := uuidFromPG(pgID)
			return id, nil, idErr
		}
	}
	return uuid.Nil, &rowFailure{code: ErrCodeSpecialGroupNotFound, message: fmt.Sprintf("Special group %q not found", raw)}, nil
}

type rowFailureError struct {
	code    string
	message string
}

func (e *rowFailureError) Error() string {
	return e.code + ": " + e.message
}

func (s *Service) executeStage4A(
	ctx context.Context,
	levels []academic.HierarchyLevel,
	autoCreate []AutoCreateGroupPreview,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
) ([]academic.AcademicGroup, error) {
	createdGroups := make([]academic.AcademicGroup, 0, len(autoCreate))
	missingKeys := make([]string, 0, len(autoCreate))
	for _, ac := range autoCreate {
		if _, ok := resolvedGroupsByKey[ac.CanonicalKey]; !ok {
			missingKeys = append(missingKeys, ac.CanonicalKey)
		}
	}
	if len(missingKeys) == 0 {
		return createdGroups, nil
	}

	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('academic_hierarchy_levels'))`); lockErr != nil {
			return fmt.Errorf("acquire hierarchy lock: %w", lockErr)
		}
		qtx := s.queries.WithTx(tx)

		existingRows, lookupErr := qtx.GetAcademicGroupsByCanonicalKeys(ctx, db.GetAcademicGroupsByCanonicalKeysParams{
			InstitutionTz: s.loc.String(),
			CanonicalKeys: missingKeys,
		})
		if lookupErr != nil {
			return fmt.Errorf("lookup missing academic groups in Stage 4A: %w", lookupErr)
		}
		for _, row := range existingRows {
			grp, mapErr := academic.ToAcademicGroup(levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
			if mapErr != nil {
				return mapErr
			}
			resolvedGroupsByKey[row.CanonicalKey] = grp
		}

		for _, ac := range autoCreate {
			if _, ok := resolvedGroupsByKey[ac.CanonicalKey]; ok {
				continue
			}

			tiersDisplay, tiersLower, canonicalKey, valErr := academic.BuildAcademicGroupTiers(levels, ac.Tiers)
			if valErr != nil {
				return valErr
			}
			effFrom := academic.NormalizeDate(ac.EffectiveFrom)
			var effTo *time.Time
			if ac.EffectiveTo != nil {
				d := academic.NormalizeDate(*ac.EffectiveTo)
				if d.Before(effFrom) {
					return badRequestError(academic.ErrCodeInvalidDateRange, "effective_to must be on or after effective_from")
				}
				effTo = &d
			}
			tiersJSON, mErr := json.Marshal(tiersDisplay)
			if mErr != nil {
				return fmt.Errorf("marshal tiers: %w", mErr)
			}
			tiersLowerJSON, mErr := json.Marshal(tiersLower)
			if mErr != nil {
				return fmt.Errorf("marshal tiers_lower: %w", mErr)
			}

			var createdGrp *academic.AcademicGroup
			for attempt := 0; attempt < 5; attempt++ {
				anchorID, genErr := academic.GenerateAnchorID()
				if genErr != nil {
					return genErr
				}
				searchText := academic.BuildAcademicGroupSearchText(levels, tiersDisplay, anchorID)
				row, insErr := qtx.CreateAcademicGroup(ctx, db.CreateAcademicGroupParams{
					AnchorID:      anchorID,
					CanonicalKey:  canonicalKey,
					SearchText:    searchText,
					Tiers:         tiersJSON,
					TiersLower:    tiersLowerJSON,
					EffectiveFrom: pgDate(effFrom),
					EffectiveTo:   pgOptionalDate(effTo),
					InstitutionTz: s.loc.String(),
				})
				if insErr != nil {
					var pgErr *pgconn.PgError
					if errors.As(insErr, &pgErr) && pgErr.Code == "23505" {
						if pgErr.ConstraintName == "academic_groups_anchor_id_key" {
							continue
						}
						if pgErr.ConstraintName == "academic_groups_canonical_key_key" {
							existingRow, raceErr := qtx.GetAcademicGroupByCanonicalKey(ctx, db.GetAcademicGroupByCanonicalKeyParams{
								CanonicalKey:  canonicalKey,
								InstitutionTz: s.loc.String(),
							})
							if raceErr != nil {
								return fmt.Errorf("lookup academic group after race: %w", raceErr)
							}
							grp, mapErr := academic.ToAcademicGroup(levels, existingRow.ID, existingRow.AnchorID, existingRow.CanonicalKey, existingRow.Tiers, existingRow.EffectiveFrom, existingRow.EffectiveTo, existingRow.ClosedAt, existingRow.ActiveStudentCount, existingRow.LifecycleState, existingRow.CreatedAt, existingRow.UpdatedAt)
							if mapErr != nil {
								return mapErr
							}
							resolvedGroupsByKey[canonicalKey] = grp
							createdGrp = &grp
							break
						}
					}
					return fmt.Errorf("auto-create academic group: %w", insErr)
				}

				grp, mapErr := academic.ToAcademicGroup(levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
				if mapErr != nil {
					return mapErr
				}
				resolvedGroupsByKey[canonicalKey] = grp
				createdGroups = append(createdGroups, grp)
				createdGrp = &grp
				break
			}
			if createdGrp == nil {
				return fmt.Errorf("failed to generate unique academic group anchor_id")
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return createdGroups, nil
}

func (s *Service) executeStage4SubBatches(
	ctx context.Context,
	autoCreate []AutoCreateSubBatchPreview,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	type pendingSB struct {
		groupID uuid.UUID
		name    string
		key     subBatchCacheKey
	}

	seenGroupIDs := make(map[uuid.UUID]struct{})
	groupUUIDs := make([]uuid.UUID, 0, len(autoCreate))
	seenSBKeys := make(map[subBatchCacheKey]struct{})
	pending := make([]pendingSB, 0, len(autoCreate))

	for _, ac := range autoCreate {
		var groupID uuid.UUID
		if ac.AcademicGroupID != nil {
			groupID = *ac.AcademicGroupID
		} else if grp, ok := resolvedGroupsByKey[ac.CanonicalKey]; ok {
			groupID = grp.ID
		} else {
			continue
		}
		key := subBatchCacheKey{
			groupID:   groupID,
			nameLower: strings.ToLower(ac.SubBatchName),
		}
		if _, exists := resolvedSubBatches[key]; exists {
			continue
		}
		if _, dup := seenSBKeys[key]; dup {
			continue
		}
		seenSBKeys[key] = struct{}{}
		pending = append(pending, pendingSB{
			groupID: groupID,
			name:    ac.SubBatchName,
			key:     key,
		})
		if _, gSeen := seenGroupIDs[groupID]; !gSeen {
			seenGroupIDs[groupID] = struct{}{}
			groupUUIDs = append(groupUUIDs, groupID)
		}
	}

	if len(pending) == 0 {
		return nil
	}
	sort.Slice(groupUUIDs, func(i, j int) bool {
		return groupUUIDs[i].String() < groupUUIDs[j].String()
	})

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		groupPGIDs := pgUUIDSlice(groupUUIDs)
		locked, lockErr := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.loc.String(),
			Ids:           groupPGIDs,
		})
		if lockErr != nil {
			return fmt.Errorf("lock academic groups for sub-batch creation: %w", lockErr)
		}
		if len(locked) != len(groupUUIDs) {
			return notFoundError(ErrCodeAcademicGroupNotFound, "One or more target academic groups for sub-batches were not found")
		}

		existingRows, listErr := qtx.ListAcademicSubBatchesByGroupIDs(ctx, groupPGIDs)
		if listErr != nil {
			return fmt.Errorf("lookup existing sub-batches in Stage 4: %w", listErr)
		}
		for _, sb := range existingRows {
			gid, gErr := uuidFromPG(sb.AcademicGroupID)
			if gErr != nil {
				return fmt.Errorf("decode sub-batch group id: %w", gErr)
			}
			sbid, idErr := uuidFromPG(sb.ID)
			if idErr != nil {
				return fmt.Errorf("decode sub-batch id: %w", idErr)
			}
			resolvedSubBatches[subBatchCacheKey{
				groupID:   gid,
				nameLower: strings.ToLower(sb.Name),
			}] = sbid
		}

		for _, item := range pending {
			if _, ok := resolvedSubBatches[item.key]; ok {
				continue
			}
			var createdID uuid.UUID
			created := false
			for attempt := 0; attempt < 5; attempt++ {
				anchorID, genErr := academic.GenerateAnchorID()
				if genErr != nil {
					return genErr
				}
				row, insErr := qtx.CreateAcademicSubBatch(ctx, db.CreateAcademicSubBatchParams{
					AcademicGroupID: pgUUID(item.groupID),
					AnchorID:        anchorID,
					Name:            item.name,
				})
				if insErr != nil {
					var pgErr *pgconn.PgError
					if errors.As(insErr, &pgErr) && pgErr.Code == "23505" {
						if pgErr.ConstraintName == "academic_sub_batches_anchor_id_key" {
							continue
						}
						if pgErr.ConstraintName == "uq_academic_sub_batches_group_name_lower" {
							existingRow, raceErr := qtx.GetAcademicSubBatchByGroupAndNameLower(ctx, db.GetAcademicSubBatchByGroupAndNameLowerParams{
								AcademicGroupID: pgUUID(item.groupID),
								Lower:           item.name,
							})
							if raceErr != nil {
								return fmt.Errorf("lookup sub-batch after race: %w", raceErr)
							}
							id, idErr := uuidFromPG(existingRow.ID)
							if idErr != nil {
								return fmt.Errorf("decode raced sub-batch id: %w", idErr)
							}
							createdID = id
							created = true
							break
						}
					}
					return fmt.Errorf("auto-create academic sub-batch: %w", insErr)
				}
				id, idErr := uuidFromPG(row.ID)
				if idErr != nil {
					return fmt.Errorf("decode created sub-batch id: %w", idErr)
				}
				createdID = id
				created = true
				break
			}
			if !created {
				return fmt.Errorf("failed to generate unique academic sub-batch anchor_id")
			}
			resolvedSubBatches[item.key] = createdID
		}
		return nil
	})
}

func (s *Service) executeChunked(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	levels []academic.HierarchyLevel,
	targetGroupIDs []uuid.UUID,
	rows []validatedRow,
	validIndices []int,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
	results []ExecuteRow,
) error {
	markSucceeded := func(indices []int) {
		for _, idx := range indices {
			results[idx] = ExecuteRow{
				RowNumber: rows[idx].rowNumber,
				Status:    ExecuteSucceeded,
			}
		}
	}
	markFailed := func(idx int, err error) {
		code, msg := classifyRowError(err)
		results[idx] = ExecuteRow{
			RowNumber:    rows[idx].rowNumber,
			Status:       ExecuteFailed,
			Values:       rows[idx].values,
			ErrorCode:    &code,
			ErrorMessage: &msg,
		}
	}

	activeIndices := validIndices
	if op == OpStudentOnboarding || op == OpProgression {
		filtered := make([]int, 0, len(validIndices))
		for _, idx := range validIndices {
			var canonicalKey string
			if op == OpStudentOnboarding {
				canonicalKey = rows[idx].parsed.(studentOnboardingData).canonicalKey
			} else {
				canonicalKey = rows[idx].parsed.(progressionData).canonicalKey
			}
			grp, ok := resolvedGroupsByKey[canonicalKey]
			if !ok {
				markFailed(idx, &rowFailureError{code: ErrCodeAcademicGroupNotFound, message: "Target academic group was not resolved"})
				continue
			}
			if grp.LifecycleState != academic.LifecycleOpen {
				markFailed(idx, &rowFailureError{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"})
				continue
			}
			filtered = append(filtered, idx)
		}
		activeIndices = filtered
	}

	for start := 0; start < len(activeIndices); start += csvBatchChunkSize {
		end := start + csvBatchChunkSize
		if end > len(activeIndices) {
			end = len(activeIndices)
		}
		chunkIdx := activeIndices[start:end]

		var chunkErr error
		switch op {
		case OpAcademicGroupCreate:
			chunkErr = s.executeAcademicGroupCreateChunk(ctx, levels, rows, chunkIdx)
		case OpStudentOnboarding:
			chunkErr = s.executeStudentOnboardingChunk(ctx, rows, chunkIdx, resolvedGroupsByKey, resolvedSubBatches)
		case OpProgression:
			chunkErr = s.executeProgressionChunk(ctx, rows, chunkIdx, resolvedGroupsByKey, resolvedSubBatches)
		case OpStudentConclude:
			chunkErr = s.executeStudentConcludeChunk(ctx, rows, chunkIdx)
		case OpCorrection:
			chunkErr = s.executeCorrectionChunk(ctx, rows, chunkIdx)
		case OpSubBatchAssignment:
			chunkErr = s.executeSubBatchAssignmentChunk(ctx, rows, chunkIdx, resolvedSubBatches)
		case OpSubjectContextAssignment:
			chunkErr = s.executeSubjectContextChunk(ctx, targetGroupIDs, rows, chunkIdx)
		case OpSpecialGroupMembership:
			chunkErr = s.executeSpecialGroupChunk(ctx, rows, chunkIdx)
		case OpEmployeeOnboarding:
			chunkErr = s.executeEmployeeOnboardingChunk(ctx, actorRole, rows, chunkIdx)
		default:
			return badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
		}

		if chunkErr == nil {
			markSucceeded(chunkIdx)
			continue
		}
		if !isBatchChunkFallbackError(chunkErr) {
			return chunkErr
		}

		// Replay failed 50-row chunk as independent per-row short TXs (0 SAVEPOINTs).
		for _, idx := range chunkIdx {
			rowErr := s.executeValidRowFallback(ctx, actorRole, op, targetGroupIDs, rows[idx], resolvedGroupsByKey, resolvedSubBatches)
			if rowErr != nil {
				markFailed(idx, rowErr)
				continue
			}
			results[idx] = ExecuteRow{
				RowNumber: rows[idx].rowNumber,
				Status:    ExecuteSucceeded,
			}
		}
	}

	return nil
}

func (s *Service) executeAcademicGroupCreateChunk(
	ctx context.Context,
	levels []academic.HierarchyLevel,
	rows []validatedRow,
	chunkIdx []int,
) error {
	anchorIDs := make([]string, len(chunkIdx))
	canonicalKeys := make([]string, len(chunkIdx))
	searchTexts := make([]string, len(chunkIdx))
	tiersList := make([][]byte, len(chunkIdx))
	tiersLowerList := make([][]byte, len(chunkIdx))
	effFroms := make([]pgtype.Date, len(chunkIdx))
	effTos := make([]pgtype.Date, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(academicGroupCreateData)
		tiersDisplay, tiersLower, canonicalKey, valErr := academic.BuildAcademicGroupTiers(levels, data.tiers)
		if valErr != nil {
			return valErr
		}
		anchorID, genErr := academic.GenerateAnchorID()
		if genErr != nil {
			return genErr
		}
		tiersJSON, mErr := json.Marshal(tiersDisplay)
		if mErr != nil {
			return fmt.Errorf("marshal tiers: %w", mErr)
		}
		tiersLowerJSON, mErr := json.Marshal(tiersLower)
		if mErr != nil {
			return fmt.Errorf("marshal tiers_lower: %w", mErr)
		}
		anchorIDs[i] = anchorID
		canonicalKeys[i] = canonicalKey
		searchTexts[i] = academic.BuildAcademicGroupSearchText(levels, tiersDisplay, anchorID)
		tiersList[i] = tiersJSON
		tiersLowerList[i] = tiersLowerJSON
		effFroms[i] = pgDate(data.effectiveFrom)
		effTos[i] = pgOptionalDate(data.effectiveTo)
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('academic_hierarchy_levels'))`); lockErr != nil {
			return fmt.Errorf("acquire hierarchy lock: %w", lockErr)
		}
		qtx := s.queries.WithTx(tx)
		_, err := qtx.CreateAcademicGroupsBatch(ctx, db.CreateAcademicGroupsBatchParams{
			AnchorIds:      anchorIDs,
			CanonicalKeys:  canonicalKeys,
			SearchTexts:    searchTexts,
			TiersList:      tiersList,
			TiersLowerList: tiersLowerList,
			EffectiveFroms: effFroms,
			EffectiveTos:   effTos,
			InstitutionTz:  s.loc.String(),
		})
		return err
	})
}

func resolveSubBatchPGUUID(groupID uuid.UUID, subBatchName *string, resolvedSubBatches map[subBatchCacheKey]uuid.UUID) (pgtype.UUID, error) {
	if subBatchName == nil {
		return pgtype.UUID{Valid: false}, nil
	}
	sbID, ok := resolvedSubBatches[subBatchCacheKey{
		groupID:   groupID,
		nameLower: strings.ToLower(*subBatchName),
	}]
	if !ok {
		return pgtype.UUID{}, &rowFailureError{
			code:    ErrCodeNotFound,
			message: fmt.Sprintf("Sub-batch %q was not resolved for target academic group", *subBatchName),
		}
	}
	return pgUUID(sbID), nil
}

func (s *Service) executeStudentOnboardingChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	names := make([]string, len(chunkIdx))
	emails := make([]string, len(chunkIdx))
	phones := make([]string, len(chunkIdx))
	enrollments := make([]string, len(chunkIdx))
	groupIDs := make([]pgtype.UUID, len(chunkIdx))
	startedAts := make([]pgtype.Timestamptz, len(chunkIdx))
	subBatchIDs := make([]pgtype.UUID, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(studentOnboardingData)
		grp := resolvedGroupsByKey[data.canonicalKey]
		names[i] = data.name
		emails[i] = data.email
		if data.phone != nil {
			phones[i] = *data.phone
		}
		enrollments[i] = data.enrollmentNumber
		groupIDs[i] = pgUUID(grp.ID)
		startedAts[i] = pgTimestamptz(data.startedAt)
		sbPG, sbErr := resolveSubBatchPGUUID(grp.ID, data.subBatchName, resolvedSubBatches)
		if sbErr != nil {
			return sbErr
		}
		subBatchIDs[i] = sbPG
	}

	return s.queries.CreateStudentOnboardingBatch(ctx, db.CreateStudentOnboardingBatchParams{
		Names:             names,
		Emails:            emails,
		Phones:            phones,
		EnrollmentNumbers: enrollments,
		AcademicGroupIds:  groupIDs,
		StartedAts:        startedAts,
		SubBatchIds:       subBatchIDs,
	})
}

func (s *Service) executeProgressionChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	memIDs := make([]pgtype.UUID, len(chunkIdx))
	studentIDs := make([]pgtype.UUID, len(chunkIdx))
	targetIDs := make([]pgtype.UUID, len(chunkIdx))
	effectiveAts := make([]pgtype.Timestamptz, len(chunkIdx))
	subBatchIDs := make([]pgtype.UUID, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(progressionData)
		grp := resolvedGroupsByKey[data.canonicalKey]
		memIDs[i] = pgUUID(data.activeMembershipID)
		studentIDs[i] = pgUUID(data.studentID)
		targetIDs[i] = pgUUID(grp.ID)
		effectiveAts[i] = pgTimestamptz(data.effectiveAt)
		sbPG, sbErr := resolveSubBatchPGUUID(grp.ID, data.subBatchName, resolvedSubBatches)
		if sbErr != nil {
			return sbErr
		}
		subBatchIDs[i] = sbPG
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		if closeSBErr := qtx.CloseSubBatchMembershipsPerRowBatch(ctx, db.CloseSubBatchMembershipsPerRowBatchParams{
			ParentMembershipIds: memIDs,
			EffectiveAts:        effectiveAts,
		}); closeSBErr != nil {
			return closeSBErr
		}
		closedIDs, err := qtx.CloseStudentMembershipsPerRowBatch(ctx, db.CloseStudentMembershipsPerRowBatchParams{
			MembershipIds:  memIDs,
			StudentIds:     studentIDs,
			TargetGroupIds: targetIDs,
			EffectiveAts:   effectiveAts,
		})
		if err != nil {
			return err
		}
		if len(closedIDs) != len(chunkIdx) {
			return errBatchChunkConflict
		}
		return qtx.CreateStudentMembershipsPerRowBatch(ctx, db.CreateStudentMembershipsPerRowBatchParams{
			AcademicGroupIds: targetIDs,
			StudentIds:       studentIDs,
			StartedAts:       effectiveAts,
			SubBatchIds:      subBatchIDs,
		})
	})
}

func (s *Service) executeStudentConcludeChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
) error {
	memIDs := make([]pgtype.UUID, len(chunkIdx))
	studentIDs := make([]pgtype.UUID, len(chunkIdx))
	effectiveAts := make([]pgtype.Timestamptz, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(studentConcludeData)
		memIDs[i] = pgUUID(data.activeMembershipID)
		studentIDs[i] = pgUUID(data.studentID)
		effectiveAts[i] = pgTimestamptz(data.effectiveAt)
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		if closeSBErr := qtx.CloseSubBatchMembershipsPerRowBatch(ctx, db.CloseSubBatchMembershipsPerRowBatchParams{
			ParentMembershipIds: memIDs,
			EffectiveAts:        effectiveAts,
		}); closeSBErr != nil {
			return closeSBErr
		}
		closedIDs, err := qtx.CloseStudentMembershipsConcludeBatch(ctx, db.CloseStudentMembershipsConcludeBatchParams{
			MembershipIds: memIDs,
			StudentIds:    studentIDs,
			EffectiveAts:  effectiveAts,
		})
		if err != nil {
			return err
		}
		if len(closedIDs) != len(chunkIdx) {
			return errBatchChunkConflict
		}
		return nil
	})
}

func (s *Service) executeCorrectionChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
) error {
	memIDs := make([]pgtype.UUID, len(chunkIdx))
	studentIDs := make([]pgtype.UUID, len(chunkIdx))
	targetIDs := make([]pgtype.UUID, len(chunkIdx))
	dataByMemID := make(map[uuid.UUID]correctionData, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(correctionData)
		memIDs[i] = pgUUID(data.activeMembershipID)
		studentIDs[i] = pgUUID(data.studentID)
		targetIDs[i] = pgUUID(data.targetGroupID)
		dataByMemID[data.activeMembershipID] = data
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		lockedRows, err := qtx.LockCorrectionMembershipsBatch(ctx, db.LockCorrectionMembershipsBatchParams{
			MembershipIds:  memIDs,
			StudentIds:     studentIDs,
			TargetGroupIds: targetIDs,
			InstitutionTz:  s.loc.String(),
		})
		if err != nil {
			return err
		}
		if len(lockedRows) != len(chunkIdx) {
			return errBatchChunkConflict
		}

		var (
			crossParentPGIDs   []pgtype.UUID
			crossStudentPGIDs  []pgtype.UUID
			crossTargetPGIDs   []pgtype.UUID
			crossSetGroupIDs   []pgtype.UUID
			crossSetSBIDs      []pgtype.UUID
			crossSetParentIDs  []pgtype.UUID
			crossSetStudentIDs []pgtype.UUID
			crossSetStartedAts []pgtype.Timestamptz

			sameClearParentIDs []pgtype.UUID
			sameSetParentIDs   []pgtype.UUID
			sameSetSBIDs       []pgtype.UUID
			sameSetByParent    = make(map[uuid.UUID]db.LockCorrectionMembershipsBatchRow)
		)

		for _, lr := range lockedRows {
			mid, mErr := uuidFromPG(lr.ID)
			if mErr != nil {
				return fmt.Errorf("decode locked membership id: %w", mErr)
			}
			curGroupID, gErr := uuidFromPG(lr.AcademicGroupID)
			if gErr != nil {
				return fmt.Errorf("decode locked academic_group_id: %w", gErr)
			}
			data := dataByMemID[mid]
			if curGroupID != data.targetGroupID {
				crossParentPGIDs = append(crossParentPGIDs, lr.ID)
				crossStudentPGIDs = append(crossStudentPGIDs, lr.StudentID)
				crossTargetPGIDs = append(crossTargetPGIDs, pgUUID(data.targetGroupID))
				if data.subBatchID != nil {
					crossSetGroupIDs = append(crossSetGroupIDs, pgUUID(data.targetGroupID))
					crossSetSBIDs = append(crossSetSBIDs, pgUUID(*data.subBatchID))
					crossSetParentIDs = append(crossSetParentIDs, lr.ID)
					crossSetStudentIDs = append(crossSetStudentIDs, lr.StudentID)
					crossSetStartedAts = append(crossSetStartedAts, lr.StartedAt)
				}
			} else {
				switch {
				case data.clearSubBatch:
					sameClearParentIDs = append(sameClearParentIDs, lr.ID)
				case data.subBatchID != nil:
					sameSetParentIDs = append(sameSetParentIDs, lr.ID)
					sameSetSBIDs = append(sameSetSBIDs, pgUUID(*data.subBatchID))
					sameSetByParent[mid] = lr
				}
			}
		}

		if len(crossParentPGIDs) > 0 {
			if delErr := qtx.DeleteAllSubBatchMembershipsByParentIDsBatch(ctx, crossParentPGIDs); delErr != nil {
				return delErr
			}
			updatedIDs, updErr := qtx.CorrectStudentMembershipsBatch(ctx, db.CorrectStudentMembershipsBatchParams{
				MembershipIds:  crossParentPGIDs,
				StudentIds:     crossStudentPGIDs,
				TargetGroupIds: crossTargetPGIDs,
				InstitutionTz:  s.loc.String(),
			})
			if updErr != nil {
				return updErr
			}
			if len(updatedIDs) != len(crossParentPGIDs) {
				return errBatchChunkConflict
			}
			if len(crossSetParentIDs) > 0 {
				if insErr := qtx.CreateSubBatchMembershipsBatch(ctx, db.CreateSubBatchMembershipsBatchParams{
					AcademicGroupIds:    crossSetGroupIDs,
					SubBatchIds:         crossSetSBIDs,
					ParentMembershipIds: crossSetParentIDs,
					StudentIds:          crossSetStudentIDs,
					StartedAts:          crossSetStartedAts,
				}); insErr != nil {
					return insErr
				}
			}
		}

		if len(sameClearParentIDs) > 0 {
			if delErr := qtx.DeleteActiveSubBatchMembershipsByParentIDsBatch(ctx, sameClearParentIDs); delErr != nil {
				return delErr
			}
		}

		if len(sameSetParentIDs) > 0 {
			updatedParents, updErr := qtx.UpdateActiveSubBatchMembershipsBatch(ctx, db.UpdateActiveSubBatchMembershipsBatchParams{
				ParentMembershipIds: sameSetParentIDs,
				SubBatchIds:         sameSetSBIDs,
			})
			if updErr != nil {
				return updErr
			}
			updatedSet := make(map[uuid.UUID]struct{}, len(updatedParents))
			for _, pidPG := range updatedParents {
				pid, idErr := uuidFromPG(pidPG)
				if idErr != nil {
					return fmt.Errorf("decode updated parent membership id: %w", idErr)
				}
				updatedSet[pid] = struct{}{}
			}
			var (
				insGroupIDs   []pgtype.UUID
				insSBIDs      []pgtype.UUID
				insParentIDs  []pgtype.UUID
				insStudentIDs []pgtype.UUID
				insFallbacks  []pgtype.Timestamptz
			)
			for mid, lr := range sameSetByParent {
				if _, ok := updatedSet[mid]; ok {
					continue
				}
				data := dataByMemID[mid]
				insGroupIDs = append(insGroupIDs, pgUUID(data.targetGroupID))
				insSBIDs = append(insSBIDs, pgUUID(*data.subBatchID))
				insParentIDs = append(insParentIDs, lr.ID)
				insStudentIDs = append(insStudentIDs, lr.StudentID)
				insFallbacks = append(insFallbacks, lr.StartedAt)
			}
			if len(insParentIDs) > 0 {
				if insErr := qtx.CreateCorrectedSubBatchMembershipsBatch(ctx, db.CreateCorrectedSubBatchMembershipsBatchParams{
					AcademicGroupIds:    insGroupIDs,
					SubBatchIds:         insSBIDs,
					ParentMembershipIds: insParentIDs,
					StudentIds:          insStudentIDs,
					FallbackStartedAts:  insFallbacks,
				}); insErr != nil {
					return insErr
				}
			}
		}

		return nil
	})
}

func (s *Service) executeSubBatchAssignmentChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	memIDs := make([]pgtype.UUID, len(chunkIdx))
	studentIDs := make([]pgtype.UUID, len(chunkIdx))
	dataByMemID := make(map[uuid.UUID]subBatchAssignmentData, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(subBatchAssignmentData)
		memIDs[i] = pgUUID(data.activeMembershipID)
		studentIDs[i] = pgUUID(data.studentID)
		dataByMemID[data.activeMembershipID] = data
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		lockedParents, lockErr := qtx.LockActivePlacementsForSubBatchBatch(ctx, db.LockActivePlacementsForSubBatchBatchParams{
			MembershipIds: memIDs,
			StudentIds:    studentIDs,
		})
		if lockErr != nil {
			return lockErr
		}
		if len(lockedParents) != len(chunkIdx) {
			return errBatchChunkConflict
		}

		activeSBRows, sbLockErr := qtx.LockActiveSubBatchMembershipsByParentIDs(ctx, memIDs)
		if sbLockErr != nil {
			return sbLockErr
		}
		type activeSBInfo struct {
			id         pgtype.UUID
			subBatchID uuid.UUID
			startedAt  time.Time
		}
		activeSBByParent := make(map[uuid.UUID]activeSBInfo, len(activeSBRows))
		for _, ar := range activeSBRows {
			pid, pErr := uuidFromPG(ar.ParentMembershipID)
			if pErr != nil {
				return fmt.Errorf("decode active sub-batch parent_membership_id: %w", pErr)
			}
			sbid, bErr := uuidFromPG(ar.SubBatchID)
			if bErr != nil {
				return fmt.Errorf("decode active sub-batch sub_batch_id: %w", bErr)
			}
			activeSBByParent[pid] = activeSBInfo{
				id:         ar.ID,
				subBatchID: sbid,
				startedAt:  ar.StartedAt.Time.UTC(),
			}
		}

		var (
			closeIDs      []pgtype.UUID
			closeEndedAts []pgtype.Timestamptz

			insGroupIDs   []pgtype.UUID
			insSBIDs      []pgtype.UUID
			insParentIDs  []pgtype.UUID
			insStudentIDs []pgtype.UUID
			insStartedAts []pgtype.Timestamptz
		)

		for _, lp := range lockedParents {
			mid, mErr := uuidFromPG(lp.ID)
			if mErr != nil {
				return fmt.Errorf("decode parent membership id: %w", mErr)
			}
			curGroupID, gErr := uuidFromPG(lp.AcademicGroupID)
			if gErr != nil {
				return fmt.Errorf("decode parent academic_group_id: %w", gErr)
			}
			data := dataByMemID[mid]
			if curGroupID != data.activeGroupID {
				return errBatchChunkConflict
			}
			if data.effectiveAt.Before(lp.StartedAt.Time.UTC()) {
				return errBatchChunkConflict
			}

			var targetSBID *uuid.UUID
			if !data.clearSubBatch && data.subBatchName != nil {
				resolvedID, ok := resolvedSubBatches[subBatchCacheKey{
					groupID:   curGroupID,
					nameLower: strings.ToLower(*data.subBatchName),
				}]
				if !ok {
					return errBatchChunkConflict
				}
				targetSBID = &resolvedID
			}

			activeSB, hasActiveSB := activeSBByParent[mid]
			if !hasActiveSB && targetSBID == nil {
				continue
			}
			if hasActiveSB && targetSBID != nil && activeSB.subBatchID == *targetSBID {
				continue
			}

			if hasActiveSB {
				if !data.effectiveAt.After(activeSB.startedAt) {
					return errBatchChunkConflict
				}
				closeIDs = append(closeIDs, activeSB.id)
				closeEndedAts = append(closeEndedAts, pgTimestamptz(data.effectiveAt))
			}

			if targetSBID != nil {
				insGroupIDs = append(insGroupIDs, pgUUID(curGroupID))
				insSBIDs = append(insSBIDs, pgUUID(*targetSBID))
				insParentIDs = append(insParentIDs, lp.ID)
				insStudentIDs = append(insStudentIDs, lp.StudentID)
				insStartedAts = append(insStartedAts, pgTimestamptz(data.effectiveAt))
			}
		}

		if len(closeIDs) > 0 {
			closedIDs, closeErr := qtx.CloseSubBatchMembershipsByIDsBatch(ctx, db.CloseSubBatchMembershipsByIDsBatchParams{
				Ids:      closeIDs,
				EndedAts: closeEndedAts,
			})
			if closeErr != nil {
				return closeErr
			}
			if len(closedIDs) != len(closeIDs) {
				return errBatchChunkConflict
			}
		}

		if len(insParentIDs) > 0 {
			if insErr := qtx.CreateSubBatchMembershipsBatch(ctx, db.CreateSubBatchMembershipsBatchParams{
				AcademicGroupIds:    insGroupIDs,
				SubBatchIds:         insSBIDs,
				ParentMembershipIds: insParentIDs,
				StudentIds:          insStudentIDs,
				StartedAts:          insStartedAts,
			}); insErr != nil {
				return insErr
			}
		}

		return nil
	})
}

func (s *Service) executeSubjectContextChunk(
	ctx context.Context,
	targetGroupIDs []uuid.UUID,
	rows []validatedRow,
	chunkIdx []int,
) error {
	expectedNames := make(map[string]string, len(chunkIdx))
	subjectCodes := make([]string, 0, len(chunkIdx))
	subjectNames := make([]string, 0, len(chunkIdx))
	seenGroups := make(map[uuid.UUID]struct{})
	distinctGroupIDs := make([]uuid.UUID, 0, len(targetGroupIDs)+len(chunkIdx))

	for _, gid := range targetGroupIDs {
		if _, ok := seenGroups[gid]; !ok {
			seenGroups[gid] = struct{}{}
			distinctGroupIDs = append(distinctGroupIDs, gid)
		}
	}

	for _, idx := range chunkIdx {
		data := rows[idx].parsed.(subjectContextData)
		codeKey := strings.ToLower(data.subjectCode)
		if prevName, exists := expectedNames[codeKey]; !exists {
			expectedNames[codeKey] = data.subjectName
			subjectCodes = append(subjectCodes, data.subjectCode)
			subjectNames = append(subjectNames, data.subjectName)
		} else if prevName != data.subjectName {
			return errBatchChunkConflict
		}
		if data.targetGroupID != uuid.Nil {
			if _, ok := seenGroups[data.targetGroupID]; !ok {
				seenGroups[data.targetGroupID] = struct{}{}
				distinctGroupIDs = append(distinctGroupIDs, data.targetGroupID)
			}
		}
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		upserted, err := qtx.UpsertSubjectsBatch(ctx, db.UpsertSubjectsBatchParams{
			SubjectCodes: subjectCodes,
			Names:        subjectNames,
		})
		if err != nil {
			return err
		}

		subjectIDByCode := make(map[string]pgtype.UUID, len(upserted))
		for _, sub := range upserted {
			codeKey := strings.ToLower(sub.SubjectCode)
			if strings.TrimSpace(sub.Name) != expectedNames[codeKey] {
				return errBatchChunkConflict
			}
			subjectIDByCode[codeKey] = sub.ID
		}

		locked, lockErr := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.loc.String(),
			Ids:           pgUUIDSlice(distinctGroupIDs),
		})
		if lockErr != nil {
			return fmt.Errorf("lock academic groups: %w", lockErr)
		}
		if len(locked) != len(distinctGroupIDs) {
			return errBatchChunkConflict
		}

		var pairSubjIDs []pgtype.UUID
		var pairGrpIDs []pgtype.UUID
		for _, idx := range chunkIdx {
			data := rows[idx].parsed.(subjectContextData)
			subjPGID := subjectIDByCode[strings.ToLower(data.subjectCode)]
			if data.targetGroupID != uuid.Nil {
				pairSubjIDs = append(pairSubjIDs, subjPGID)
				pairGrpIDs = append(pairGrpIDs, pgUUID(data.targetGroupID))
			} else {
				for _, gid := range targetGroupIDs {
					pairSubjIDs = append(pairSubjIDs, subjPGID)
					pairGrpIDs = append(pairGrpIDs, pgUUID(gid))
				}
			}
		}

		return qtx.MapSubjectGroupPairsBatch(ctx, db.MapSubjectGroupPairsBatchParams{
			SubjectIds:       pairSubjIDs,
			AcademicGroupIds: pairGrpIDs,
		})
	})
}

func (s *Service) executeSpecialGroupChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
) error {
	seenGroups := make(map[uuid.UUID]struct{})
	distinctGroups := make([]uuid.UUID, 0, len(chunkIdx))
	seenPersons := make(map[uuid.UUID]struct{})
	distinctPersons := make([]uuid.UUID, 0, len(chunkIdx))

	sgIDs := make([]pgtype.UUID, len(chunkIdx))
	personIDs := make([]pgtype.UUID, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(specialGroupMembershipData)
		sgIDs[i] = pgUUID(data.specialGroupID)
		personIDs[i] = pgUUID(data.personID)
		if _, ok := seenGroups[data.specialGroupID]; !ok {
			seenGroups[data.specialGroupID] = struct{}{}
			distinctGroups = append(distinctGroups, data.specialGroupID)
		}
		if _, ok := seenPersons[data.personID]; !ok {
			seenPersons[data.personID] = struct{}{}
			distinctPersons = append(distinctPersons, data.personID)
		}
	}

	sort.Slice(distinctGroups, func(i, j int) bool { return distinctGroups[i].String() < distinctGroups[j].String() })
	sort.Slice(distinctPersons, func(i, j int) bool { return distinctPersons[i].String() < distinctPersons[j].String() })

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		lockedSG, err := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
			InstitutionTz: s.loc.String(),
			Ids:           pgUUIDSlice(distinctGroups),
		})
		if err != nil {
			return fmt.Errorf("lock special groups: %w", err)
		}
		if len(lockedSG) != len(distinctGroups) {
			return errBatchChunkConflict
		}
		lockedPersons, err := qtx.LockActivePersonsByIDs(ctx, pgUUIDSlice(distinctPersons))
		if err != nil {
			return fmt.Errorf("lock active persons: %w", err)
		}
		if len(lockedPersons) != len(distinctPersons) {
			return errBatchChunkConflict
		}
		return qtx.AddSpecialGroupMembersBatch(ctx, db.AddSpecialGroupMembersBatchParams{
			SpecialGroupIds: sgIDs,
			PersonIds:       personIDs,
		})
	})
}

func (s *Service) executeEmployeeOnboardingChunk(
	ctx context.Context,
	actorRole auth.Role,
	rows []validatedRow,
	chunkIdx []int,
) error {
	seenEmails := make(map[string]struct{}, len(chunkIdx))
	distinctEmails := make([]string, 0, len(chunkIdx))
	for _, idx := range chunkIdx {
		email := rows[idx].parsed.(employeeOnboardingData).email
		if _, ok := seenEmails[email]; !ok {
			seenEmails[email] = struct{}{}
			distinctEmails = append(distinctEmails, email)
		}
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		existingRows, err := qtx.GetPersonsForEmployeeBatchUpdate(ctx, distinctEmails)
		if err != nil {
			return fmt.Errorf("lock persons for employee batch: %w", err)
		}

		existingByEmail := make(map[string]db.GetPersonsForEmployeeBatchUpdateRow, len(existingRows))
		for _, er := range existingRows {
			existingByEmail[strings.ToLower(er.Email)] = er
		}

		var newNames, newEmails, newPhones []string
		var newIndices []int
		for _, idx := range chunkIdx {
			data := rows[idx].parsed.(employeeOnboardingData)
			if existing, found := existingByEmail[data.email]; found {
				if existing.AccountStatus != "ACTIVE" {
					return errBatchChunkConflict
				}
				if actorRole == auth.RoleManagement && hasElevatedRole(existing.Roles) {
					return errBatchChunkConflict
				}
				if existing.EmployeeID != nil && data.employeeID != nil && !strings.EqualFold(strings.TrimSpace(*existing.EmployeeID), *data.employeeID) {
					return errBatchChunkConflict
				}
				continue
			}
			newNames = append(newNames, data.name)
			newEmails = append(newEmails, data.email)
			if data.phone != nil {
				newPhones = append(newPhones, *data.phone)
			} else {
				newPhones = append(newPhones, "")
			}
			newIndices = append(newIndices, idx)
		}

		personIDByEmail := make(map[string]pgtype.UUID, len(chunkIdx))
		for email, er := range existingByEmail {
			personIDByEmail[email] = er.ID
		}

		if len(newIndices) > 0 {
			createdRows, insErr := qtx.CreatePersonsBatch(ctx, db.CreatePersonsBatchParams{
				Names:  newNames,
				Emails: newEmails,
				Phones: newPhones,
			})
			if insErr != nil {
				return insErr
			}
			for _, cr := range createdRows {
				personIDByEmail[strings.ToLower(cr.Email)] = cr.ID
			}
		}

		var affPersonIDs []pgtype.UUID
		var affEmpIDs []string
		rolePersonIDs := make([]pgtype.UUID, len(chunkIdx))
		roleNames := make([]string, len(chunkIdx))

		for i, idx := range chunkIdx {
			data := rows[idx].parsed.(employeeOnboardingData)
			pid := personIDByEmail[data.email]
			rolePersonIDs[i] = pid
			roleNames[i] = data.role

			existing, wasExisting := existingByEmail[data.email]
			if data.employeeID != nil && (!wasExisting || existing.EmployeeID == nil) {
				affPersonIDs = append(affPersonIDs, pid)
				affEmpIDs = append(affEmpIDs, *data.employeeID)
			}
		}

		if len(affPersonIDs) > 0 {
			if affErr := qtx.InsertEmployeeAffiliationsBatch(ctx, db.InsertEmployeeAffiliationsBatchParams{
				PersonIds:   affPersonIDs,
				EmployeeIds: affEmpIDs,
			}); affErr != nil {
				return affErr
			}
		}

		return qtx.GrantPersonRolesBatch(ctx, db.GrantPersonRolesBatchParams{
			PersonIds: rolePersonIDs,
			Roles:     roleNames,
		})
	})
}

func (s *Service) executeValidRowFallback(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	targetGroupIDs []uuid.UUID,
	row validatedRow,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	switch op {
	case OpAcademicGroupCreate:
		data := row.parsed.(academicGroupCreateData)
		_, err := s.academic.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
			Tiers:         data.tiers,
			EffectiveFrom: data.effectiveFrom,
			EffectiveTo:   data.effectiveTo,
		})
		return err

	case OpStudentOnboarding:
		data := row.parsed.(studentOnboardingData)
		grp, ok := resolvedGroupsByKey[data.canonicalKey]
		if !ok {
			return &rowFailureError{code: ErrCodeAcademicGroupNotFound, message: "Target academic group was not resolved"}
		}
		if grp.LifecycleState != academic.LifecycleOpen {
			return &rowFailureError{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}
		}
		sbPG, sbErr := resolveSubBatchPGUUID(grp.ID, data.subBatchName, resolvedSubBatches)
		if sbErr != nil {
			return sbErr
		}
		return s.executeStudentOnboardingRow(ctx, grp.ID, sbPG, data)

	case OpProgression:
		data := row.parsed.(progressionData)
		grp, ok := resolvedGroupsByKey[data.canonicalKey]
		if !ok {
			return &rowFailureError{code: ErrCodeAcademicGroupNotFound, message: "Target academic group was not resolved"}
		}
		if grp.LifecycleState != academic.LifecycleOpen {
			return &rowFailureError{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}
		}
		sbPG, sbErr := resolveSubBatchPGUUID(grp.ID, data.subBatchName, resolvedSubBatches)
		if sbErr != nil {
			return sbErr
		}
		return s.executeProgressionRow(ctx, grp.ID, sbPG, data)

	case OpCorrection:
		data := row.parsed.(correctionData)
		_, err := s.academic.CorrectionPlacement(ctx, data.studentID, data.targetGroupID, academic.CorrectionPlacementOptions{
			SubBatchID:    data.subBatchID,
			ClearSubBatch: data.clearSubBatch,
		})
		return err

	case OpStudentConclude:
		data := row.parsed.(studentConcludeData)
		_, err := s.academic.ConcludePlacement(ctx, data.studentID, data.effectiveAt)
		return err

	case OpSubBatchAssignment:
		data := row.parsed.(subBatchAssignmentData)
		return s.executeSubBatchAssignmentRow(ctx, data, resolvedSubBatches)

	case OpSubjectContextAssignment:
		data := row.parsed.(subjectContextData)
		effectiveGroupIDs := targetGroupIDs
		if data.targetGroupID != uuid.Nil {
			effectiveGroupIDs = []uuid.UUID{data.targetGroupID}
		}
		return s.executeSubjectContextRow(ctx, effectiveGroupIDs, data)

	case OpSpecialGroupMembership:
		data := row.parsed.(specialGroupMembershipData)
		return s.executeSpecialGroupRow(ctx, data)

	case OpEmployeeOnboarding:
		data := row.parsed.(employeeOnboardingData)
		return s.executeEmployeeOnboardingRow(ctx, actorRole, data)

	default:
		return badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
	}
}

func (s *Service) executeStudentOnboardingRow(ctx context.Context, groupID uuid.UUID, subBatchPG pgtype.UUID, data studentOnboardingData) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		personRow, insErr := qtx.CreatePersonRecord(ctx, db.CreatePersonRecordParams{
			Name:  data.name,
			Email: data.email,
			Phone: data.phone,
		})
		if insErr != nil {
			return mapPGWriteError(insErr)
		}
		if affErr := qtx.InsertStudentAffiliation(ctx, db.InsertStudentAffiliationParams{
			PersonID:         personRow.ID,
			EnrollmentNumber: data.enrollmentNumber,
		}); affErr != nil {
			return mapPGWriteError(affErr)
		}
		if roleErr := qtx.GrantPersonRole(ctx, db.GrantPersonRoleParams{
			PersonID: personRow.ID,
			Role:     string(auth.RoleStudent),
		}); roleErr != nil {
			return fmt.Errorf("grant STUDENT role: %w", roleErr)
		}
		memRow, memErr := qtx.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
			AcademicGroupID: pgUUID(groupID),
			StudentID:       personRow.ID,
			StartedAt:       pgTimestamptz(data.startedAt),
		})
		if memErr != nil {
			return mapPGWriteError(memErr)
		}
		if subBatchPG.Valid {
			if _, sbErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
				AcademicGroupID:    pgUUID(groupID),
				SubBatchID:         subBatchPG,
				ParentMembershipID: memRow.ID,
				StudentID:          personRow.ID,
				StartedAt:          pgTimestamptz(data.startedAt),
			}); sbErr != nil {
				return mapPGWriteError(sbErr)
			}
		}
		return nil
	})
}

func (s *Service) executeProgressionRow(ctx context.Context, targetGroupID uuid.UUID, subBatchPG pgtype.UUID, data progressionData) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		personRow, lockErr := qtx.GetPersonByIDForUpdate(ctx, pgUUID(data.studentID))
		if lockErr != nil {
			if errors.Is(lockErr, pgx.ErrNoRows) {
				return &rowFailureError{code: ErrCodePersonNotFound, message: "Student not found"}
			}
			return fmt.Errorf("lock student: %w", lockErr)
		}
		if personRow.AccountStatus != "ACTIVE" {
			return &rowFailureError{code: ErrCodePersonDeactivated, message: "Student account is deactivated"}
		}

		active, activeErr := qtx.GetActiveStudentMembershipForUpdate(ctx, pgUUID(data.studentID))
		if activeErr != nil {
			if errors.Is(activeErr, pgx.ErrNoRows) {
				return &rowFailureError{code: ErrCodeNoActivePlacement, message: "Student does not have an active academic group placement"}
			}
			return fmt.Errorf("lock active placement: %w", activeErr)
		}
		currentGroupID, idErr := uuidFromPG(active.AcademicGroupID)
		if idErr != nil {
			return idErr
		}
		if currentGroupID == targetGroupID {
			return &rowFailureError{code: ErrCodeAlreadyInTargetGroup, message: "Student is already placed in the target academic group"}
		}

		childSB, childErr := qtx.GetActiveSubBatchMembershipByParentForUpdate(ctx, active.ID)
		switch {
		case childErr == nil:
			if !data.effectiveAt.After(childSB.StartedAt.Time.UTC()) {
				return &rowFailureError{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the active sub-batch membership started_at"}
			}
			if _, closeSBErr := qtx.CloseSubBatchMembershipByID(ctx, db.CloseSubBatchMembershipByIDParams{
				ID:      childSB.ID,
				EndedAt: pgTimestamptz(data.effectiveAt),
			}); closeSBErr != nil {
				return mapPGWriteError(closeSBErr)
			}
		case !errors.Is(childErr, pgx.ErrNoRows):
			return fmt.Errorf("lock active child sub-batch: %w", childErr)
		}

		if _, closeErr := qtx.CloseStudentMembership(ctx, db.CloseStudentMembershipParams{
			ID:      active.ID,
			EndedAt: pgTimestamptz(data.effectiveAt),
		}); closeErr != nil {
			return mapPGWriteError(closeErr)
		}
		newMem, openErr := qtx.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
			AcademicGroupID: pgUUID(targetGroupID),
			StudentID:       pgUUID(data.studentID),
			StartedAt:       pgTimestamptz(data.effectiveAt),
		})
		if openErr != nil {
			return mapPGWriteError(openErr)
		}
		if subBatchPG.Valid {
			if _, sbErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
				AcademicGroupID:    pgUUID(targetGroupID),
				SubBatchID:         subBatchPG,
				ParentMembershipID: newMem.ID,
				StudentID:          pgUUID(data.studentID),
				StartedAt:          pgTimestamptz(data.effectiveAt),
			}); sbErr != nil {
				return mapPGWriteError(sbErr)
			}
		}
		return nil
	})
}

func (s *Service) executeSubBatchAssignmentRow(
	ctx context.Context,
	data subBatchAssignmentData,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		personRow, lockErr := qtx.GetPersonByIDForUpdate(ctx, pgUUID(data.studentID))
		if lockErr != nil {
			if errors.Is(lockErr, pgx.ErrNoRows) {
				return &rowFailureError{code: ErrCodePersonNotFound, message: "Student not found"}
			}
			return fmt.Errorf("lock student: %w", lockErr)
		}
		if personRow.AccountStatus != "ACTIVE" {
			return &rowFailureError{code: ErrCodePersonDeactivated, message: "Student account is deactivated"}
		}

		active, activeErr := qtx.GetActiveStudentMembershipForUpdate(ctx, pgUUID(data.studentID))
		if activeErr != nil {
			if errors.Is(activeErr, pgx.ErrNoRows) {
				return &rowFailureError{code: ErrCodeNoActivePlacement, message: "Student does not have an active academic group placement"}
			}
			return fmt.Errorf("lock active placement: %w", activeErr)
		}
		curGroupID, idErr := uuidFromPG(active.AcademicGroupID)
		if idErr != nil {
			return idErr
		}
		if data.effectiveAt.Before(active.StartedAt.Time.UTC()) {
			return &rowFailureError{code: ErrCodeInvalidPlacementInterval, message: "effective_at cannot be before the parent placement started_at"}
		}

		var targetSBID *uuid.UUID
		if !data.clearSubBatch && data.subBatchName != nil {
			sbID, ok := resolvedSubBatches[subBatchCacheKey{
				groupID:   curGroupID,
				nameLower: strings.ToLower(*data.subBatchName),
			}]
			if !ok {
				return &rowFailureError{code: ErrCodeNotFound, message: fmt.Sprintf("Sub-batch %q was not resolved for active academic group", *data.subBatchName)}
			}
			targetSBID = &sbID
		}

		childSB, childErr := qtx.GetActiveSubBatchMembershipByParentForUpdate(ctx, active.ID)
		switch {
		case childErr == nil:
			curSBID, sbIDErr := uuidFromPG(childSB.SubBatchID)
			if sbIDErr != nil {
				return fmt.Errorf("decode active sub_batch_id: %w", sbIDErr)
			}
			if targetSBID != nil && curSBID == *targetSBID {
				return nil
			}
			if !data.effectiveAt.After(childSB.StartedAt.Time.UTC()) {
				return &rowFailureError{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the active sub-batch membership started_at"}
			}
			if _, closeErr := qtx.CloseSubBatchMembershipByID(ctx, db.CloseSubBatchMembershipByIDParams{
				ID:      childSB.ID,
				EndedAt: pgTimestamptz(data.effectiveAt),
			}); closeErr != nil {
				return mapPGWriteError(closeErr)
			}
		case errors.Is(childErr, pgx.ErrNoRows):
			if targetSBID == nil {
				return nil
			}
		default:
			return fmt.Errorf("lock active child sub-batch: %w", childErr)
		}

		if targetSBID != nil {
			if _, insErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
				AcademicGroupID:    pgUUID(curGroupID),
				SubBatchID:         pgUUID(*targetSBID),
				ParentMembershipID: active.ID,
				StudentID:          pgUUID(data.studentID),
				StartedAt:          pgTimestamptz(data.effectiveAt),
			}); insErr != nil {
				return mapPGWriteError(insErr)
			}
		}
		return nil
	})
}

func (s *Service) executeSubjectContextRow(ctx context.Context, effectiveGroupIDs []uuid.UUID, data subjectContextData) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		var subjectID pgtype.UUID
		existing, lookupErr := qtx.GetSubjectByCodeLower(ctx, data.subjectCode)
		switch {
		case lookupErr == nil:
			if strings.TrimSpace(existing.Name) != data.subjectName {
				return &rowFailureError{
					code:    ErrCodeSubjectNameMismatch,
					message: fmt.Sprintf("Subject code %q already exists with title %q", existing.SubjectCode, existing.Name),
				}
			}
			subjectID = existing.ID
		case errors.Is(lookupErr, pgx.ErrNoRows):
			created, insErr := qtx.CreateSubject(ctx, db.CreateSubjectParams{
				SubjectCode: data.subjectCode,
				Name:        data.subjectName,
			})
			if insErr != nil {
				return mapPGWriteError(insErr)
			}
			subjectID = created.ID
		default:
			return fmt.Errorf("lookup subject: %w", lookupErr)
		}

		locked, lockErr := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.loc.String(),
			Ids:           pgUUIDSlice(effectiveGroupIDs),
		})
		if lockErr != nil {
			return fmt.Errorf("lock academic groups: %w", lockErr)
		}
		if len(locked) != len(effectiveGroupIDs) {
			return &rowFailureError{code: ErrCodeAcademicGroupNotFound, message: "One or more target academic groups were not found"}
		}
		for _, gid := range effectiveGroupIDs {
			if _, mapErr := qtx.MapSubjectToAcademicGroup(ctx, db.MapSubjectToAcademicGroupParams{
				SubjectID:       subjectID,
				AcademicGroupID: pgUUID(gid),
			}); mapErr != nil && !errors.Is(mapErr, pgx.ErrNoRows) {
				return fmt.Errorf("map subject to group: %w", mapErr)
			}
		}
		return nil
	})
}

func (s *Service) executeSpecialGroupRow(ctx context.Context, data specialGroupMembershipData) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		if _, sgErr := qtx.GetSpecialGroupByID(ctx, db.GetSpecialGroupByIDParams{
			InstitutionTz: s.loc.String(),
			ID:            pgUUID(data.specialGroupID),
		}); sgErr != nil {
			if errors.Is(sgErr, pgx.ErrNoRows) {
				return &rowFailureError{code: ErrCodeSpecialGroupNotFound, message: "Special group not found"}
			}
			return fmt.Errorf("lookup special group: %w", sgErr)
		}
		personRow, pErr := qtx.GetPersonByIDForUpdate(ctx, pgUUID(data.personID))
		if pErr != nil {
			if errors.Is(pErr, pgx.ErrNoRows) {
				return &rowFailureError{code: ErrCodePersonNotFound, message: "Person not found"}
			}
			return fmt.Errorf("lock person: %w", pErr)
		}
		if personRow.AccountStatus != "ACTIVE" {
			return &rowFailureError{code: ErrCodePersonDeactivated, message: "Person account is deactivated"}
		}
		if addErr := qtx.AddSpecialGroupMember(ctx, db.AddSpecialGroupMemberParams{
			SpecialGroupID: pgUUID(data.specialGroupID),
			PersonID:       pgUUID(data.personID),
		}); addErr != nil {
			return fmt.Errorf("add special group member: %w", addErr)
		}
		return nil
	})
}

func (s *Service) executeEmployeeOnboardingRow(ctx context.Context, actorRole auth.Role, data employeeOnboardingData) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		existing, lookupErr := qtx.GetPersonByEmailForUpdate(ctx, data.email)
		var personPGID pgtype.UUID
		switch {
		case errors.Is(lookupErr, pgx.ErrNoRows):
			created, insErr := qtx.CreatePersonRecord(ctx, db.CreatePersonRecordParams{
				Name:  data.name,
				Email: data.email,
				Phone: data.phone,
			})
			if insErr != nil {
				return mapPGWriteError(insErr)
			}
			personPGID = created.ID
			if data.employeeID != nil {
				if affErr := qtx.InsertEmployeeAffiliation(ctx, db.InsertEmployeeAffiliationParams{
					PersonID:   personPGID,
					EmployeeID: *data.employeeID,
				}); affErr != nil {
					return mapPGWriteError(affErr)
				}
			}
		case lookupErr == nil:
			if existing.AccountStatus != "ACTIVE" {
				return &rowFailureError{code: ErrCodePersonDeactivated, message: "Person account is deactivated"}
			}
			roles, rolesErr := qtx.ListPersonRoles(ctx, existing.ID)
			if rolesErr != nil {
				return fmt.Errorf("list person roles: %w", rolesErr)
			}
			if actorRole == auth.RoleManagement && hasElevatedRole(roles) {
				return &rowFailureError{code: ErrCodeForbidden, message: "MANAGEMENT cannot modify ADMIN or MANAGEMENT accounts"}
			}
			personPGID = existing.ID

			existingAff, affLookupErr := qtx.GetEmployeeAffiliationByPersonID(ctx, personPGID)
			switch {
			case affLookupErr == nil:
				if data.employeeID != nil && !strings.EqualFold(strings.TrimSpace(existingAff.EmployeeID), *data.employeeID) {
					return &rowFailureError{
						code:    ErrCodeEmployeeIDMismatch,
						message: fmt.Sprintf("Person already holds employee_id %q", existingAff.EmployeeID),
					}
				}
			case errors.Is(affLookupErr, pgx.ErrNoRows):
				if data.employeeID != nil {
					if affErr := qtx.InsertEmployeeAffiliation(ctx, db.InsertEmployeeAffiliationParams{
						PersonID:   personPGID,
						EmployeeID: *data.employeeID,
					}); affErr != nil {
						return mapPGWriteError(affErr)
					}
				}
			default:
				return fmt.Errorf("lookup employee affiliation: %w", affLookupErr)
			}
		default:
			return fmt.Errorf("lock person by email: %w", lookupErr)
		}

		if roleErr := qtx.GrantPersonRole(ctx, db.GrantPersonRoleParams{
			PersonID: personPGID,
			Role:     data.role,
		}); roleErr != nil {
			return fmt.Errorf("grant role %s: %w", data.role, roleErr)
		}
		return nil
	})
}

func isBatchChunkFallbackError(err error) bool {
	if errors.Is(err, errBatchChunkConflict) {
		return true
	}
	var rf *rowFailureError
	if errors.As(err, &rf) {
		return true
	}
	if _, ok := academic.AsError(err); ok {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505", "23P01", "23514", "23503":
			return true
		}
	}
	return false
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
		return time.Time{}, &rowFailure{code: ErrCodeInvalidDate, message: fmt.Sprintf("%s is required (YYYY-MM-DD)", field)}
	}
	t, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return time.Time{}, &rowFailure{code: ErrCodeInvalidDate, message: fmt.Sprintf("%s must be a valid YYYY-MM-DD date", field)}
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
		message: fmt.Sprintf("%s must be RFC3339 or YYYY-MM-DD", field),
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

func isElevatedRole(role string) bool {
	return auth.Role(role) == auth.RoleAdmin || auth.Role(role) == auth.RoleManagement
}

func hasElevatedRole(roles []string) bool {
	for _, r := range roles {
		if isElevatedRole(r) {
			return true
		}
	}
	return false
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

func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func pgUUIDSlice(ids []uuid.UUID) []pgtype.UUID {
	out := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, pgUUID(id))
	}
	return out
}

func uuidFromPG(id pgtype.UUID) (uuid.UUID, error) {
	if !id.Valid {
		return uuid.Nil, errors.New("null uuid")
	}
	return uuid.UUID(id.Bytes), nil
}

func pgTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func pgDate(t time.Time) pgtype.Date {
	return pgtype.Date{Time: academic.NormalizeDate(t), Valid: true}
}

func pgOptionalDate(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{Valid: false}
	}
	return pgDate(*t)
}

func mapPGWriteError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case "23505":
		switch pgErr.ConstraintName {
		case "uq_persons_email_lower":
			return &rowFailureError{code: ErrCodeEmailAlreadyExists, message: "A person with this email already exists"}
		case "uq_student_enrollment_lower":
			return &rowFailureError{code: ErrCodeEnrollmentAlreadyExists, message: "A student with this enrollment number already exists"}
		case "uq_employee_id_lower":
			return &rowFailureError{code: ErrCodeEmployeeIDAlreadyExists, message: "An employee with this ID already exists"}
		case "uq_academic_group_memberships_active_student":
			return &rowFailureError{code: ErrCodeActivePlacementExists, message: "Student already has an active academic group placement"}
		case "academic_groups_canonical_key_key":
			return &rowFailureError{code: academic.ErrCodeAcademicGroupAlreadyExists, message: "An academic group with these tier values already exists"}
		default:
			return &rowFailureError{code: ErrCodeConflict, message: "Record already exists"}
		}
	case "23P01":
		return &rowFailureError{code: ErrCodePlacementOverlap, message: "Placement interval overlaps an existing academic group membership"}
	case "23514":
		return &rowFailureError{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the current placement started_at"}
	default:
		return err
	}
}

func classifyRowError(err error) (string, string) {
	var rf *rowFailureError
	if errors.As(err, &rf) {
		return rf.code, rf.message
	}
	if acErr, ok := academic.AsError(err); ok {
		return acErr.Code, acErr.Message
	}
	if csvErr, ok := AsError(err); ok {
		return csvErr.Code, csvErr.Message
	}
	return "INTERNAL_ERROR", "Row processing failed"
}
