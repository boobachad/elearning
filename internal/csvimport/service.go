package csvimport

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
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
}

// NewService constructs a concrete CSV import Service.
func NewService(pool *pgxpool.Pool, academicSvc *academic.Service) *Service {
	return &Service{
		pool:     pool,
		queries:  db.New(pool),
		academic: academicSvc,
	}
}

// ListTemplates returns metadata and dynamic hierarchy headers for all 7 CSV operations.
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

// DownloadTemplate builds a UTF-8 BOM-prefixed CSV header template for op.
func (s *Service) DownloadTemplate(ctx context.Context, actorRole auth.Role, op Operation) (string, string, error) {
	return s.DownloadTemplateWithPinnedTiers(ctx, actorRole, op, nil)
}

// DownloadTemplateWithPinnedTiers builds a UTF-8 BOM-prefixed CSV header template for op,
// omitting any hierarchy tier keys pinned in pinnedTiers.
func (s *Service) DownloadTemplateWithPinnedTiers(ctx context.Context, actorRole auth.Role, op Operation, pinnedTiers map[string]string) (string, string, error) {
	if !op.Valid() {
		return "", "", badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
	}
	if err := ensureOperationCapability(actorRole, op); err != nil {
		return "", "", err
	}

	cfg, err := s.academic.GetHierarchy(ctx)
	if err != nil {
		return "", "", err
	}
	if requiresHierarchy(op) && len(cfg.Levels) == 0 {
		return "", "", badRequestError(ErrCodeHierarchyNotConfigured, "Academic hierarchy levels must be configured before using cohort CSV templates")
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

	content, err := BuildTemplateCSV(headers)
	if err != nil {
		return "", "", err
	}
	filename := strings.ToLower(string(op)) + "_template.csv"
	return filename, content, nil
}

const (
	maxPreflightPreviewValidSkipped = 200
	maxPreflightPreviewInvalid      = 500
)

// Preflight executes Stages 1-3 (header check, per-row validation & intra-file deduplication,
// and missing AcademicGroup discovery) without mutating the database.
func (s *Service) Preflight(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	csvText string,
	academicGroupIDs []uuid.UUID,
) (PreflightResult, error) {
	return s.PreflightWithOptions(ctx, actorRole, op, csvText, academicGroupIDs, ImportOptions{})
}

// PreflightWithOptions executes Stages 1-3 with column mapping, batch defaults, and idempotency options.
func (s *Service) PreflightWithOptions(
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
		Operation:           op,
		Headers:             stage3.headers,
		IgnoredColumns:      stage3.ignoredColumns,
		TotalRows:           len(stage3.rows),
		ValidRows:           validCount,
		SkippedExistingRows: skippedCount,
		InvalidRows:         invalidCount,
		PreviewTruncated:    previewTruncated,
		AutoCreateGroups:    stage3.autoCreateGroups,
		Rows:                rows,
	}, nil
}

// Execute re-runs Stages 1-3, enforces confirmation if missing groups will be auto-created,
// executes each valid row in its own db.WithTx for partial success (Stage 4), and builds a
// UTF-8 BOM formula-safe error CSV for failed rows (Stage 5).
func (s *Service) Execute(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	csvText string,
	academicGroupIDs []uuid.UUID,
	confirmAutoCreate bool,
) (ExecuteResult, error) {
	return s.ExecuteWithOptions(ctx, actorRole, op, csvText, academicGroupIDs, confirmAutoCreate, ImportOptions{})
}

// ExecuteWithOptions re-runs Stages 1-3 with options and executes Stage 4-5.
func (s *Service) ExecuteWithOptions(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	csvText string,
	academicGroupIDs []uuid.UUID,
	confirmAutoCreate bool,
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

	results := make([]ExecuteRow, 0, len(stage3.rows))
	failedRows := make([]ExecuteRow, 0)
	createdGroupsByID := make(map[uuid.UUID]academic.AcademicGroup)
	createdGroupsOrder := make([]academic.AcademicGroup, 0)
	succeededCount := 0
	skippedCount := 0
	failedCount := 0

	for _, row := range stage3.rows {
		if row.skippedExisting {
			results = append(results, ExecuteRow{
				RowNumber: row.rowNumber,
				Status:    ExecuteSkippedExisting,
			})
			skippedCount++
			continue
		}

		if row.failure != nil {
			code := row.failure.code
			msg := row.failure.message
			resRow := ExecuteRow{
				RowNumber:    row.rowNumber,
				Status:       ExecuteFailed,
				Values:       row.values,
				ErrorCode:    &code,
				ErrorMessage: &msg,
			}
			results = append(results, resRow)
			failedRows = append(failedRows, resRow)
			failedCount++
			continue
		}

		createdGroup, execErr := s.executeValidRow(ctx, actorRole, op, stage3.levels, stage3.targetGroupIDs, row)
		if execErr != nil {
			code, msg := classifyRowError(execErr)
			resRow := ExecuteRow{
				RowNumber:    row.rowNumber,
				Status:       ExecuteFailed,
				Values:       row.values,
				ErrorCode:    &code,
				ErrorMessage: &msg,
			}
			results = append(results, resRow)
			failedRows = append(failedRows, resRow)
			failedCount++
			continue
		}

		if createdGroup != nil {
			if _, seen := createdGroupsByID[createdGroup.ID]; !seen {
				createdGroupsByID[createdGroup.ID] = *createdGroup
				createdGroupsOrder = append(createdGroupsOrder, *createdGroup)
			}
		}

		results = append(results, ExecuteRow{
			RowNumber: row.rowNumber,
			Status:    ExecuteSucceeded,
		})
		succeededCount++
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
	levels           []academic.HierarchyLevel
	headers          []string
	ignoredColumns   []string
	targetGroupIDs   []uuid.UUID
	rows             []validatedRow
	autoCreateGroups []AutoCreateGroupPreview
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
		return stage1To3Output{}, badRequestError(ErrCodeHierarchyNotConfigured, "Academic hierarchy levels must be configured before running cohort CSV imports")
	}

	tmpl := buildTemplate(op, cfg.Levels)

	var targetGroupIDs []uuid.UUID
	if op == OpSubjectContextAssignment {
		targetGroupIDs = deduplicateUUIDs(academicGroupIDs)
		if len(targetGroupIDs) == 0 {
			return stage1To3Output{}, badRequestError(ErrCodeBadRequest, "At least one academic_group_id is required for SUBJECT_CONTEXT_ASSIGNMENT")
		}
		existingGroups, grpErr := s.queries.GetAcademicGroupsByIDs(ctx, pgUUIDSlice(targetGroupIDs))
		if grpErr != nil {
			return stage1To3Output{}, fmt.Errorf("lookup target academic groups: %w", grpErr)
		}
		if len(existingGroups) != len(targetGroupIDs) {
			return stage1To3Output{}, notFoundError(ErrCodeAcademicGroupNotFound, "One or more selected academic groups were not found")
		}
	}

	defaultTiers := normalizeDefaultTiers(cfg.Levels, opts.Defaults.DefaultTiers)
	reqHeaders, optHeaders, knownHeaders := headerSpecForOperation(op, cfg.Levels, defaultTiers, opts.Defaults)

	parsedRows, ignoredCols, err := ParseCSVWithMapping(csvText, reqHeaders, optHeaders, knownHeaders, opts.ColumnMapping)
	if err != nil {
		return stage1To3Output{}, err
	}

	validated, autoCreate, err := s.validateRowsStage2And3(ctx, actorRole, op, cfg.Levels, parsedRows, defaultTiers, opts)
	if err != nil {
		return stage1To3Output{}, err
	}

	return stage1To3Output{
		levels:           cfg.Levels,
		headers:          tmpl.Headers,
		ignoredColumns:   ignoredCols,
		targetGroupIDs:   targetGroupIDs,
		rows:             validated,
		autoCreateGroups: autoCreate,
	}, nil
}

func (s *Service) validateRowsStage2And3(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	levels []academic.HierarchyLevel,
	parsedRows []parsedCSVRow,
	defaultTiers map[string]*string,
	opts ImportOptions,
) ([]validatedRow, []AutoCreateGroupPreview, error) {
	today := academic.NormalizeDate(time.Now().UTC())
	seenStrings := make(map[string]struct{})
	seenSecondary := make(map[string]struct{})
	seenStudentIDs := make(map[uuid.UUID]struct{})
	autoCreateMap := make(map[string]AutoCreateGroupPreview)
	autoCreateList := make([]AutoCreateGroupPreview, 0)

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
			vr.parsed, vr.failure, valErr = s.validateAcademicGroupCreateRow(ctx, levels, pr.values, defaultTiers, opts.Defaults, seenStrings)
		case OpStudentOnboarding:
			vr.parsed, vr.autoCreateTarget, vr.skippedExisting, vr.failure, valErr = s.validateStudentOnboardingRow(ctx, levels, pr.values, defaultTiers, opts, today, seenStrings, seenSecondary)
		case OpProgression:
			vr.parsed, vr.autoCreateTarget, vr.failure, valErr = s.validateProgressionRow(ctx, levels, pr.values, defaultTiers, opts.Defaults, today, seenStudentIDs, seenStrings, seenSecondary)
		case OpCorrection:
			vr.parsed, vr.failure, valErr = s.validateCorrectionRow(ctx, levels, pr.values, defaultTiers, seenStudentIDs, seenStrings, seenSecondary)
		case OpStudentConclude:
			vr.parsed, vr.failure, valErr = s.validateStudentConcludeRow(ctx, pr.values, opts.Defaults, seenStudentIDs, seenStrings, seenSecondary)
		case OpSubjectContextAssignment:
			vr.parsed, vr.failure, valErr = s.validateSubjectContextRow(ctx, pr.values, seenStrings)
		case OpSpecialGroupMembership:
			vr.parsed, vr.failure, valErr = s.validateSpecialGroupRow(ctx, pr.values, seenStrings)
		case OpEmployeeOnboarding:
			vr.parsed, vr.failure, valErr = s.validateEmployeeOnboardingRow(ctx, actorRole, pr.values, seenStrings, seenSecondary)
		default:
			return nil, nil, badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
		}
		if valErr != nil {
			return nil, nil, valErr
		}

		if vr.failure == nil && !vr.skippedExisting && vr.autoCreateTarget != nil {
			if existing, ok := autoCreateMap[vr.autoCreateTarget.CanonicalKey]; ok {
				if !sameDateRange(existing.EffectiveFrom, existing.EffectiveTo, vr.autoCreateTarget.EffectiveFrom, vr.autoCreateTarget.EffectiveTo) {
					vr.failure = &rowFailure{
						code:    ErrCodeConflictingAutoCreateDates,
						message: fmt.Sprintf("Conflicting effective_from/effective_to dates for auto-created group %q", vr.autoCreateTarget.Label),
					}
					vr.autoCreateTarget = nil
				}
			} else {
				autoCreateMap[vr.autoCreateTarget.CanonicalKey] = *vr.autoCreateTarget
				autoCreateList = append(autoCreateList, *vr.autoCreateTarget)
			}
		}

		out = append(out, vr)
	}

	return out, autoCreateList, nil
}

func (s *Service) validateAcademicGroupCreateRow(
	ctx context.Context,
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	defaults ImportDefaults,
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

	if _, dbErr := s.queries.GetAcademicGroupByCanonicalKey(ctx, canonicalKey); dbErr == nil {
		return academicGroupCreateData{}, &rowFailure{code: academic.ErrCodeAcademicGroupAlreadyExists, message: "An academic group with these tier values already exists"}, nil
	} else if !errors.Is(dbErr, pgx.ErrNoRows) {
		return academicGroupCreateData{}, nil, fmt.Errorf("check academic group canonical_key: %w", dbErr)
	}

	return academicGroupCreateData{
		tiers:         tiersDisplay,
		effectiveFrom: effFrom,
		effectiveTo:   effTo,
	}, nil, nil
}

func (s *Service) validateStudentOnboardingRow(
	ctx context.Context,
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	opts ImportOptions,
	today time.Time,
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (studentOnboardingData, *AutoCreateGroupPreview, bool, *rowFailure, error) {
	name := strings.TrimSpace(values["name"])
	if name == "" {
		return studentOnboardingData{}, nil, false, &rowFailure{code: ErrCodeInvalidInput, message: "name is required"}, nil
	}
	email, fail := normalizeEmail(values["email"])
	if fail != nil {
		return studentOnboardingData{}, nil, false, fail, nil
	}
	enrollment := strings.TrimSpace(values["enrollment_number"])
	if enrollment == "" {
		return studentOnboardingData{}, nil, false, &rowFailure{code: ErrCodeAffiliationRequired, message: "enrollment_number is required"}, nil
	}

	if _, dup := seenEmails[email]; dup {
		return studentOnboardingData{}, nil, false, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate email %q in CSV", email)}, nil
	}
	enrKey := strings.ToLower(enrollment)
	if _, dup := seenEnrollments[enrKey]; dup {
		return studentOnboardingData{}, nil, false, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate enrollment_number %q in CSV", enrollment)}, nil
	}
	seenEmails[email] = struct{}{}
	seenEnrollments[enrKey] = struct{}{}

	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return studentOnboardingData{}, nil, false, tierFail, nil
	}
	tiersDisplay, _, canonicalKey, err := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if err != nil {
		code, msg := classifyRowError(err)
		return studentOnboardingData{}, nil, false, &rowFailure{code: code, message: msg}, nil
	}

	startedAt := time.Now().UTC()
	if rawStarted := strings.TrimSpace(values["started_at"]); rawStarted != "" {
		parsedTS, tsFail := parseTimestampFlexible(rawStarted, "started_at")
		if tsFail != nil {
			return studentOnboardingData{}, nil, false, tsFail, nil
		}
		startedAt = parsedTS
	} else if opts.Defaults.StartedAt != nil {
		startedAt = opts.Defaults.StartedAt.UTC()
	}

	effFrom := today
	if rawFrom := strings.TrimSpace(values["effective_from"]); rawFrom != "" {
		parsedFrom, dateFail := parseRequiredDate(rawFrom, "effective_from")
		if dateFail != nil {
			return studentOnboardingData{}, nil, false, dateFail, nil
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
			return studentOnboardingData{}, nil, false, dateFail, nil
		}
	} else if opts.Defaults.EffectiveTo != nil {
		t := academic.NormalizeDate(*opts.Defaults.EffectiveTo)
		effTo = &t
	}
	if effTo != nil && effTo.Before(effFrom) {
		return studentOnboardingData{}, nil, false, &rowFailure{code: academic.ErrCodeInvalidDateRange, message: "effective_to must be on or after effective_from"}, nil
	}

	byEmail, emailErr := s.queries.GetPersonDetailsByEmailLower(ctx, email)
	if emailErr != nil && !errors.Is(emailErr, pgx.ErrNoRows) {
		return studentOnboardingData{}, nil, false, nil, fmt.Errorf("check person email: %w", emailErr)
	}
	byEnroll, enrollErr := s.queries.GetPersonDetailsByEnrollmentLower(ctx, enrollment)
	if enrollErr != nil && !errors.Is(enrollErr, pgx.ErrNoRows) {
		return studentOnboardingData{}, nil, false, nil, fmt.Errorf("check enrollment number: %w", enrollErr)
	}

	if opts.SkipAlreadyOnboarded && emailErr == nil && enrollErr == nil {
		emailPersonID, idErr1 := uuidFromPG(byEmail.ID)
		enrollPersonID, idErr2 := uuidFromPG(byEnroll.ID)
		if idErr1 != nil || idErr2 != nil {
			return studentOnboardingData{}, nil, false, nil, fmt.Errorf("decode person id")
		}
		if emailPersonID == enrollPersonID {
			if existingGrp, grpErr := s.queries.GetAcademicGroupByCanonicalKey(ctx, canonicalKey); grpErr == nil {
				if active, actErr := s.queries.GetActiveStudentMembershipReadOnly(ctx, byEmail.ID); actErr == nil {
					if active.AcademicGroupID == existingGrp.ID {
						return studentOnboardingData{}, nil, true, nil, nil
					}
				} else if !errors.Is(actErr, pgx.ErrNoRows) {
					return studentOnboardingData{}, nil, false, nil, fmt.Errorf("check active membership for skip_already_onboarded: %w", actErr)
				}
			} else if !errors.Is(grpErr, pgx.ErrNoRows) {
				return studentOnboardingData{}, nil, false, nil, fmt.Errorf("check target group for skip_already_onboarded: %w", grpErr)
			}
		}
	}

	if emailErr == nil {
		return studentOnboardingData{}, nil, false, &rowFailure{code: ErrCodeEmailAlreadyExists, message: fmt.Sprintf("A person with email %q already exists", email)}, nil
	}
	if enrollErr == nil {
		return studentOnboardingData{}, nil, false, &rowFailure{code: ErrCodeEnrollmentAlreadyExists, message: fmt.Sprintf("Enrollment number %q already exists", enrollment)}, nil
	}

	autoPreview, grpFail, grpErr := s.inspectTargetGroupForAutoCreate(ctx, levels, tiersDisplay, canonicalKey, effFrom, effTo, today)
	if grpErr != nil {
		return studentOnboardingData{}, nil, false, nil, grpErr
	}
	if grpFail != nil {
		return studentOnboardingData{}, nil, false, grpFail, nil
	}

	return studentOnboardingData{
		name:             name,
		email:            email,
		phone:            trimOptionalString(values["phone"]),
		enrollmentNumber: enrollment,
		tiers:            tiersDisplay,
		startedAt:        startedAt,
		effectiveFrom:    effFrom,
		effectiveTo:      effTo,
	}, autoPreview, false, nil, nil
}

func (s *Service) validateProgressionRow(
	ctx context.Context,
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	defaults ImportDefaults,
	today time.Time,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (progressionData, *AutoCreateGroupPreview, *rowFailure, error) {
	studentID, activeGroupID, activeStartedAt, fail, err := s.resolveStudentWithActivePlacement(ctx, values, seenStudentIDs, seenEmails, seenEnrollments)
	if err != nil {
		return progressionData{}, nil, nil, err
	}
	if fail != nil {
		return progressionData{}, nil, fail, nil
	}

	var effectiveAt time.Time
	if rawEffAt := strings.TrimSpace(values["effective_at"]); rawEffAt != "" {
		var tsFail *rowFailure
		effectiveAt, tsFail = parseTimestampFlexible(rawEffAt, "effective_at")
		if tsFail != nil {
			return progressionData{}, nil, tsFail, nil
		}
	} else if defaults.EffectiveAt != nil {
		effectiveAt = defaults.EffectiveAt.UTC()
	} else {
		return progressionData{}, nil, &rowFailure{code: ErrCodeInvalidTimestamp, message: "effective_at is required"}, nil
	}
	if !effectiveAt.After(activeStartedAt) {
		return progressionData{}, nil, &rowFailure{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the current placement started_at"}, nil
	}

	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return progressionData{}, nil, tierFail, nil
	}
	tiersDisplay, _, canonicalKey, tierErr := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if tierErr != nil {
		code, msg := classifyRowError(tierErr)
		return progressionData{}, nil, &rowFailure{code: code, message: msg}, nil
	}

	effFrom := today
	if rawFrom := strings.TrimSpace(values["effective_from"]); rawFrom != "" {
		parsedFrom, dateFail := parseRequiredDate(rawFrom, "effective_from")
		if dateFail != nil {
			return progressionData{}, nil, dateFail, nil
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
			return progressionData{}, nil, dateFail, nil
		}
	} else if defaults.EffectiveTo != nil {
		t := academic.NormalizeDate(*defaults.EffectiveTo)
		effTo = &t
	}
	if effTo != nil && effTo.Before(effFrom) {
		return progressionData{}, nil, &rowFailure{code: academic.ErrCodeInvalidDateRange, message: "effective_to must be on or after effective_from"}, nil
	}

	existingGrp, grpLookupErr := s.queries.GetAcademicGroupByCanonicalKey(ctx, canonicalKey)
	if grpLookupErr == nil {
		targetGroupID, idErr := uuidFromPG(existingGrp.ID)
		if idErr != nil {
			return progressionData{}, nil, nil, fmt.Errorf("decode target group id: %w", idErr)
		}
		if targetGroupID == activeGroupID {
			return progressionData{}, nil, &rowFailure{code: ErrCodeAlreadyInTargetGroup, message: "Student is already placed in the target academic group"}, nil
		}
		if existingGrp.LifecycleState != academic.LifecycleOpen {
			return progressionData{}, nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}, nil
		}
		return progressionData{
			studentID:     studentID,
			tiers:         tiersDisplay,
			effectiveAt:   effectiveAt,
			effectiveFrom: effFrom,
			effectiveTo:   effTo,
		}, nil, nil, nil
	}
	if !errors.Is(grpLookupErr, pgx.ErrNoRows) {
		return progressionData{}, nil, nil, fmt.Errorf("lookup progression academic group: %w", grpLookupErr)
	}

	if deriveLifecycle(effFrom, effTo, today) != academic.LifecycleOpen {
		return progressionData{}, nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Auto-created target academic group must be OPEN"}, nil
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

	return progressionData{
		studentID:     studentID,
		tiers:         tiersDisplay,
		effectiveAt:   effectiveAt,
		effectiveFrom: effFrom,
		effectiveTo:   effTo,
	}, preview, nil, nil
}

func (s *Service) validateCorrectionRow(
	ctx context.Context,
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (correctionData, *rowFailure, error) {
	studentID, _, _, fail, err := s.resolveStudentWithActivePlacement(ctx, values, seenStudentIDs, seenEmails, seenEnrollments)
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

	grp, grpErr := s.queries.GetAcademicGroupByCanonicalKey(ctx, canonicalKey)
	if grpErr != nil {
		if errors.Is(grpErr, pgx.ErrNoRows) {
			return correctionData{}, &rowFailure{code: ErrCodeAcademicGroupNotFound, message: "Target academic group does not exist (correction does not auto-create groups)"}, nil
		}
		return correctionData{}, nil, fmt.Errorf("lookup correction academic group: %w", grpErr)
	}
	if grp.LifecycleState != academic.LifecycleOpen {
		return correctionData{}, &rowFailure{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}, nil
	}
	targetGroupID, idErr := uuidFromPG(grp.ID)
	if idErr != nil {
		return correctionData{}, nil, fmt.Errorf("decode target group id: %w", idErr)
	}

	return correctionData{
		studentID:     studentID,
		targetGroupID: targetGroupID,
	}, nil, nil
}

func (s *Service) validateStudentConcludeRow(
	ctx context.Context,
	values map[string]string,
	defaults ImportDefaults,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (studentConcludeData, *rowFailure, error) {
	studentID, _, activeStartedAt, fail, err := s.resolveStudentWithActivePlacement(ctx, values, seenStudentIDs, seenEmails, seenEnrollments)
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

	if !effectiveAt.After(activeStartedAt) {
		return studentConcludeData{}, &rowFailure{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the current placement started_at"}, nil
	}

	return studentConcludeData{
		studentID:   studentID,
		effectiveAt: effectiveAt,
	}, nil, nil
}

func (s *Service) validateSubjectContextRow(
	ctx context.Context,
	values map[string]string,
	seenCodes map[string]struct{},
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
	if _, dup := seenCodes[codeKey]; dup {
		return subjectContextData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate subject_code %q in CSV", code)}, nil
	}
	seenCodes[codeKey] = struct{}{}

	existing, err := s.queries.GetSubjectByCodeLower(ctx, code)
	if err == nil {
		if strings.TrimSpace(existing.Name) != name {
			return subjectContextData{}, &rowFailure{
				code:    ErrCodeSubjectNameMismatch,
				message: fmt.Sprintf("Subject code %q already exists with title %q", existing.SubjectCode, existing.Name),
			}, nil
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return subjectContextData{}, nil, fmt.Errorf("lookup subject by code: %w", err)
	}

	return subjectContextData{
		subjectCode: code,
		subjectName: name,
	}, nil, nil
}

func (s *Service) validateSpecialGroupRow(
	ctx context.Context,
	values map[string]string,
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

	sgID, sgFail, err := s.resolveSpecialGroupID(ctx, rawGroup)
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

	personRow, err := s.queries.GetPersonDetailsByEmailLower(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return specialGroupMembershipData{}, &rowFailure{code: ErrCodePersonNotFound, message: fmt.Sprintf("Person with email %q not found", email)}, nil
		}
		return specialGroupMembershipData{}, nil, fmt.Errorf("lookup person by email: %w", err)
	}
	if personRow.AccountStatus != "ACTIVE" {
		return specialGroupMembershipData{}, &rowFailure{code: ErrCodePersonDeactivated, message: "Person account is deactivated"}, nil
	}
	personID, idErr := uuidFromPG(personRow.ID)
	if idErr != nil {
		return specialGroupMembershipData{}, nil, fmt.Errorf("decode person id: %w", idErr)
	}

	return specialGroupMembershipData{
		specialGroupID: sgID,
		personID:       personID,
	}, nil, nil
}

func (s *Service) validateEmployeeOnboardingRow(
	ctx context.Context,
	actorRole auth.Role,
	values map[string]string,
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

	existingPerson, err := s.queries.GetPersonDetailsByEmailLower(ctx, email)
	switch {
	case err == nil:
		if existingPerson.AccountStatus != "ACTIVE" {
			return employeeOnboardingData{}, &rowFailure{code: ErrCodePersonDeactivated, message: "Person account is deactivated"}, nil
		}
		if actorRole == auth.RoleManagement && hasElevatedRole(existingPerson.Roles) {
			return employeeOnboardingData{}, &rowFailure{
				code:    ErrCodeForbidden,
				message: "MANAGEMENT cannot modify ADMIN or MANAGEMENT accounts",
			}, nil
		}
		personID, idErr := uuidFromPG(existingPerson.ID)
		if idErr != nil {
			return employeeOnboardingData{}, nil, fmt.Errorf("decode existing person id: %w", idErr)
		}
		if existingPerson.EmployeeID != nil {
			if empID != nil && !strings.EqualFold(strings.TrimSpace(*existingPerson.EmployeeID), *empID) {
				return employeeOnboardingData{}, &rowFailure{
					code:    ErrCodeEmployeeIDMismatch,
					message: fmt.Sprintf("Person already holds employee_id %q", *existingPerson.EmployeeID),
				}, nil
			}
		} else if empID != nil {
			if affErr := s.checkEmployeeIDAvailable(ctx, *empID, personID); affErr != nil {
				var affFail *rowFailureError
				if errors.As(affErr, &affFail) {
					return employeeOnboardingData{}, &rowFailure{code: affFail.code, message: affFail.message}, nil
				}
				return employeeOnboardingData{}, nil, affErr
			}
		}
	case errors.Is(err, pgx.ErrNoRows):
		if empID != nil {
			if affErr := s.checkEmployeeIDAvailable(ctx, *empID, uuid.Nil); affErr != nil {
				var affFail *rowFailureError
				if errors.As(affErr, &affFail) {
					return employeeOnboardingData{}, &rowFailure{code: affFail.code, message: affFail.message}, nil
				}
				return employeeOnboardingData{}, nil, affErr
			}
		}
	default:
		return employeeOnboardingData{}, nil, fmt.Errorf("lookup person for employee onboarding: %w", err)
	}

	return employeeOnboardingData{
		name:       name,
		email:      email,
		phone:      trimOptionalString(values["phone"]),
		employeeID: empID,
		role:       roleStr,
	}, nil, nil
}

func (s *Service) resolveStudentWithActivePlacement(
	ctx context.Context,
	values map[string]string,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (uuid.UUID, uuid.UUID, time.Time, *rowFailure, error) {
	rawEnrollment := strings.TrimSpace(values["enrollment_number"])
	rawEmail := strings.TrimSpace(values["email"])
	if rawEnrollment == "" && rawEmail == "" {
		return uuid.Nil, uuid.Nil, time.Time{}, &rowFailure{code: ErrCodeInvalidInput, message: "enrollment_number or email is required"}, nil
	}

	var normEmail string
	if rawEmail != "" {
		var fail *rowFailure
		normEmail, fail = normalizeEmail(rawEmail)
		if fail != nil {
			return uuid.Nil, uuid.Nil, time.Time{}, fail, nil
		}
		if _, dup := seenEmails[normEmail]; dup {
			return uuid.Nil, uuid.Nil, time.Time{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate student email %q in CSV", normEmail)}, nil
		}
		seenEmails[normEmail] = struct{}{}
	}
	if rawEnrollment != "" {
		enrKey := strings.ToLower(rawEnrollment)
		if _, dup := seenEnrollments[enrKey]; dup {
			return uuid.Nil, uuid.Nil, time.Time{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate student enrollment_number %q in CSV", rawEnrollment)}, nil
		}
		seenEnrollments[enrKey] = struct{}{}
	}

	var byEnroll db.GetPersonDetailsByEnrollmentLowerRow
	var hasEnroll bool
	if rawEnrollment != "" {
		row, err := s.queries.GetPersonDetailsByEnrollmentLower(ctx, rawEnrollment)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return uuid.Nil, uuid.Nil, time.Time{}, &rowFailure{code: ErrCodePersonNotFound, message: fmt.Sprintf("Student with enrollment_number %q not found", rawEnrollment)}, nil
			}
			return uuid.Nil, uuid.Nil, time.Time{}, nil, fmt.Errorf("lookup student by enrollment: %w", err)
		}
		byEnroll = row
		hasEnroll = true
	}

	var byEmail db.GetPersonDetailsByEmailLowerRow
	var hasEmail bool
	if normEmail != "" {
		row, err := s.queries.GetPersonDetailsByEmailLower(ctx, normEmail)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return uuid.Nil, uuid.Nil, time.Time{}, &rowFailure{code: ErrCodePersonNotFound, message: fmt.Sprintf("Student with email %q not found", normEmail)}, nil
			}
			return uuid.Nil, uuid.Nil, time.Time{}, nil, fmt.Errorf("lookup student by email: %w", err)
		}
		byEmail = row
		hasEmail = true
	}

	var pgID pgtype.UUID
	var accountStatus string
	var roles []string
	switch {
	case hasEnroll && hasEmail:
		id1, err := uuidFromPG(byEnroll.ID)
		if err != nil {
			return uuid.Nil, uuid.Nil, time.Time{}, nil, err
		}
		id2, err := uuidFromPG(byEmail.ID)
		if err != nil {
			return uuid.Nil, uuid.Nil, time.Time{}, nil, err
		}
		if id1 != id2 {
			return uuid.Nil, uuid.Nil, time.Time{}, &rowFailure{code: ErrCodeStudentMismatch, message: "enrollment_number and email refer to different persons"}, nil
		}
		pgID = byEnroll.ID
		accountStatus = byEnroll.AccountStatus
		roles = byEnroll.Roles
	case hasEnroll:
		pgID = byEnroll.ID
		accountStatus = byEnroll.AccountStatus
		roles = byEnroll.Roles
	default:
		pgID = byEmail.ID
		accountStatus = byEmail.AccountStatus
		roles = byEmail.Roles
	}

	studentID, err := uuidFromPG(pgID)
	if err != nil {
		return uuid.Nil, uuid.Nil, time.Time{}, nil, fmt.Errorf("decode student id: %w", err)
	}
	if _, dup := seenStudentIDs[studentID]; dup {
		return uuid.Nil, uuid.Nil, time.Time{}, &rowFailure{code: ErrCodeDuplicateInFile, message: "Duplicate student in CSV"}, nil
	}
	seenStudentIDs[studentID] = struct{}{}

	if accountStatus != "ACTIVE" {
		return uuid.Nil, uuid.Nil, time.Time{}, &rowFailure{code: ErrCodePersonDeactivated, message: "Student account is deactivated"}, nil
	}
	if !hasRole(roles, auth.RoleStudent) {
		return uuid.Nil, uuid.Nil, time.Time{}, &rowFailure{code: ErrCodeInvalidRole, message: "Person does not hold STUDENT role"}, nil
	}

	active, err := s.queries.GetActiveStudentMembershipReadOnly(ctx, pgUUID(studentID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, uuid.Nil, time.Time{}, &rowFailure{code: ErrCodeNoActivePlacement, message: "Student does not have an active academic group placement"}, nil
		}
		return uuid.Nil, uuid.Nil, time.Time{}, nil, fmt.Errorf("lookup active placement: %w", err)
	}
	activeGroupID, err := uuidFromPG(active.AcademicGroupID)
	if err != nil {
		return uuid.Nil, uuid.Nil, time.Time{}, nil, fmt.Errorf("decode active academic_group_id: %w", err)
	}

	return studentID, activeGroupID, active.StartedAt.Time.UTC(), nil, nil
}

func (s *Service) inspectTargetGroupForAutoCreate(
	ctx context.Context,
	levels []academic.HierarchyLevel,
	tiersDisplay map[string]*string,
	canonicalKey string,
	effFrom time.Time,
	effTo *time.Time,
	today time.Time,
) (*AutoCreateGroupPreview, *rowFailure, error) {
	existingGrp, err := s.queries.GetAcademicGroupByCanonicalKey(ctx, canonicalKey)
	if err == nil {
		if existingGrp.LifecycleState != academic.LifecycleOpen {
			return nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}, nil
		}
		return nil, nil, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, fmt.Errorf("lookup academic group: %w", err)
	}

	if deriveLifecycle(effFrom, effTo, today) != academic.LifecycleOpen {
		return nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Auto-created academic group must be OPEN"}, nil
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
	}, nil, nil
}

func (s *Service) resolveSpecialGroupID(ctx context.Context, raw string) (uuid.UUID, *rowFailure, error) {
	if anchor, ok := academic.ExtractTrailingAnchorID(raw); ok {
		row, err := s.queries.GetSpecialGroupByAnchorID(ctx, anchor)
		if err == nil {
			id, idErr := uuidFromPG(row.ID)
			return id, nil, idErr
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, nil, fmt.Errorf("lookup special group by anchor_id: %w", err)
		}
	}
	if uid, parseErr := uuid.Parse(strings.TrimSpace(raw)); parseErr == nil {
		row, err := s.queries.GetSpecialGroupByID(ctx, pgUUID(uid))
		if err == nil {
			id, idErr := uuidFromPG(row.ID)
			return id, nil, idErr
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, nil, fmt.Errorf("lookup special group by id: %w", err)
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

func (s *Service) checkEmployeeIDAvailable(ctx context.Context, employeeID string, excludePersonID uuid.UUID) error {
	row, err := s.queries.GetEmployeeAffiliationByEmployeeIDLower(ctx, employeeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("check employee_id availability: %w", err)
	}
	ownerID, err := uuidFromPG(row.PersonID)
	if err != nil {
		return err
	}
	if ownerID != excludePersonID {
		return &rowFailureError{
			code:    ErrCodeEmployeeIDAlreadyExists,
			message: fmt.Sprintf("Employee ID %q already belongs to another person", employeeID),
		}
	}
	return nil
}

func (s *Service) executeValidRow(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	levels []academic.HierarchyLevel,
	targetGroupIDs []uuid.UUID,
	row validatedRow,
) (*academic.AcademicGroup, error) {
	switch op {
	case OpAcademicGroupCreate:
		data := row.parsed.(academicGroupCreateData)
		_, err := s.academic.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
			Tiers:         data.tiers,
			EffectiveFrom: data.effectiveFrom,
			EffectiveTo:   data.effectiveTo,
		})
		return nil, err

	case OpStudentOnboarding:
		data := row.parsed.(studentOnboardingData)
		var createdGroup *academic.AcademicGroup
		err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
			grp, created, grpErr := s.academic.EnsureAcademicGroupByTiersTx(ctx, tx, levels, data.tiers, data.effectiveFrom, data.effectiveTo)
			if grpErr != nil {
				return grpErr
			}
			if grp.LifecycleState != academic.LifecycleOpen {
				return &rowFailureError{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}
			}
			if created {
				createdGroup = &grp
			}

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
			if _, memErr := qtx.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
				AcademicGroupID: pgUUID(grp.ID),
				StudentID:       personRow.ID,
				StartedAt:       pgTimestamptz(data.startedAt),
			}); memErr != nil {
				return mapPGWriteError(memErr)
			}
			return nil
		})
		return createdGroup, err

	case OpProgression:
		data := row.parsed.(progressionData)
		var createdGroup *academic.AcademicGroup
		err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
			grp, created, grpErr := s.academic.EnsureAcademicGroupByTiersTx(ctx, tx, levels, data.tiers, data.effectiveFrom, data.effectiveTo)
			if grpErr != nil {
				return grpErr
			}
			if grp.LifecycleState != academic.LifecycleOpen {
				return &rowFailureError{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}
			}
			if created {
				createdGroup = &grp
			}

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
			if currentGroupID == grp.ID {
				return &rowFailureError{code: ErrCodeAlreadyInTargetGroup, message: "Student is already placed in the target academic group"}
			}

			if _, closeErr := qtx.CloseStudentMembership(ctx, db.CloseStudentMembershipParams{
				ID:      active.ID,
				EndedAt: pgTimestamptz(data.effectiveAt),
			}); closeErr != nil {
				return mapPGWriteError(closeErr)
			}
			if _, openErr := qtx.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
				AcademicGroupID: pgUUID(grp.ID),
				StudentID:       pgUUID(data.studentID),
				StartedAt:       pgTimestamptz(data.effectiveAt),
			}); openErr != nil {
				return mapPGWriteError(openErr)
			}
			return nil
		})
		return createdGroup, err

	case OpCorrection:
		data := row.parsed.(correctionData)
		_, err := s.academic.CorrectionPlacement(ctx, data.studentID, data.targetGroupID)
		return nil, err

	case OpStudentConclude:
		data := row.parsed.(studentConcludeData)
		_, err := s.academic.ConcludePlacement(ctx, data.studentID, data.effectiveAt)
		return nil, err

	case OpSubjectContextAssignment:
		data := row.parsed.(subjectContextData)
		err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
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

			locked, lockErr := qtx.LockAcademicGroupsByIDs(ctx, pgUUIDSlice(targetGroupIDs))
			if lockErr != nil {
				return fmt.Errorf("lock academic groups: %w", lockErr)
			}
			if len(locked) != len(targetGroupIDs) {
				return &rowFailureError{code: ErrCodeAcademicGroupNotFound, message: "One or more target academic groups were not found"}
			}
			for _, gid := range targetGroupIDs {
				if _, mapErr := qtx.MapSubjectToAcademicGroup(ctx, db.MapSubjectToAcademicGroupParams{
					SubjectID:       subjectID,
					AcademicGroupID: pgUUID(gid),
				}); mapErr != nil && !errors.Is(mapErr, pgx.ErrNoRows) {
					return fmt.Errorf("map subject to group: %w", mapErr)
				}
			}
			return nil
		})
		return nil, err

	case OpSpecialGroupMembership:
		data := row.parsed.(specialGroupMembershipData)
		err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
			qtx := s.queries.WithTx(tx)
			if _, sgErr := qtx.GetSpecialGroupByID(ctx, pgUUID(data.specialGroupID)); sgErr != nil {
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
		return nil, err

	case OpEmployeeOnboarding:
		data := row.parsed.(employeeOnboardingData)
		err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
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
		return nil, err

	default:
		return nil, badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
	}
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
		headers := make([]string, 0, len(tierKeys)+7)
		headers = append(headers, "name", "email", "phone", "enrollment_number")
		headers = append(headers, tierKeys...)
		headers = append(headers, "started_at", "effective_from", "effective_to")
		return Template{
			Operation:               op,
			Label:                   "Student Onboarding",
			Description:             "Onboard active students, assign permanent enrollment numbers, and place them into cohorts (auto-creating missing open groups).",
			Headers:                 headers,
			RequiresAcademicGroups:  false,
			SupportsAutoCreateGroup: true,
		}
	case OpProgression:
		headers := make([]string, 0, len(tierKeys)+5)
		headers = append(headers, "enrollment_number", "email")
		headers = append(headers, tierKeys...)
		headers = append(headers, "effective_at", "effective_from", "effective_to")
		return Template{
			Operation:               op,
			Label:                   "Student Progression",
			Description:             "Advance or transfer students into a new cohort at effective_at (auto-creating missing open groups).",
			Headers:                 headers,
			RequiresAcademicGroups:  false,
			SupportsAutoCreateGroup: true,
		}
	case OpCorrection:
		headers := make([]string, 0, len(tierKeys)+2)
		headers = append(headers, "enrollment_number", "email")
		headers = append(headers, tierKeys...)
		return Template{
			Operation:               op,
			Label:                   "Placement Correction",
			Description:             "Fix a student's active academic group in-place while preserving started_at (existing open groups only).",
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
	return forbiddenError("Current active role cannot access CSV bulk imports")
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
	case OpProgression:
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
		optional = append(optional, "phone", "started_at", "effective_from", "effective_to")
		optional = append(optional, optTiers...)
	case OpProgression:
		reqTiers, optTiers := splitTiers()
		required = append(required, reqTiers...)
		optional = append(optional, "enrollment_number", "email", "effective_from", "effective_to")
		optional = append(optional, optTiers...)
		if defaults.EffectiveAt != nil {
			optional = append(optional, "effective_at")
		} else {
			required = append(required, "effective_at")
		}
	case OpCorrection:
		reqTiers, optTiers := splitTiers()
		required = append(required, reqTiers...)
		optional = append(optional, "enrollment_number", "email")
		optional = append(optional, optTiers...)
	case OpStudentConclude:
		optional = append(optional, "enrollment_number", "email")
		if defaults.EffectiveAt != nil {
			optional = append(optional, "effective_at")
		} else {
			required = append(required, "effective_at")
		}
	case OpSubjectContextAssignment:
		required = append(required, "subject_code", "subject_name")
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
