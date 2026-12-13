package csvimport

import (
	"errors"
	"net/http"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/google/uuid"
)

// Operation identifies one of the 9 supported CSV bulk import workflows.
type Operation string

const (
	OpAcademicGroupCreate      Operation = "ACADEMIC_GROUP_CREATE"
	OpStudentOnboarding        Operation = "STUDENT_ONBOARDING"
	OpProgression              Operation = "PROGRESSION"
	OpCorrection               Operation = "CORRECTION"
	OpStudentConclude          Operation = "STUDENT_CONCLUDE"
	OpSubBatchAssignment       Operation = "SUB_BATCH_ASSIGNMENT"
	OpSubjectContextAssignment Operation = "SUBJECT_CONTEXT_ASSIGNMENT"
	OpSpecialGroupMembership   Operation = "SPECIAL_GROUP_MEMBERSHIP"
	OpEmployeeOnboarding       Operation = "EMPLOYEE_ONBOARDING"
)

// AllOperations defines the canonical display order of the 9 CSV templates.
var AllOperations = []Operation{
	OpAcademicGroupCreate,
	OpStudentOnboarding,
	OpProgression,
	OpCorrection,
	OpStudentConclude,
	OpSubBatchAssignment,
	OpSubjectContextAssignment,
	OpSpecialGroupMembership,
	OpEmployeeOnboarding,
}

// Valid reports whether op is one of the 9 canonical CSV operations.
func (op Operation) Valid() bool {
	switch op {
	case OpAcademicGroupCreate,
		OpStudentOnboarding,
		OpProgression,
		OpCorrection,
		OpStudentConclude,
		OpSubBatchAssignment,
		OpSubjectContextAssignment,
		OpSpecialGroupMembership,
		OpEmployeeOnboarding:
		return true
	default:
		return false
	}
}

// Domain error codes returned by CSV import preflight and execution.
const (
	ErrCodeBadRequest                     = "BAD_REQUEST"
	ErrCodeForbidden                      = "FORBIDDEN"
	ErrCodeNotFound                       = "NOT_FOUND"
	ErrCodeConflict                       = "CONFLICT"
	ErrCodeInvalidOperation               = "INVALID_CSV_OPERATION"
	ErrCodeInvalidCSVHeaders              = "INVALID_CSV_HEADERS"
	ErrCodeInvalidCSVFormat               = "INVALID_CSV_FORMAT"
	ErrCodeAutoCreateConfirmationRequired = "AUTO_CREATE_CONFIRMATION_REQUIRED"
	ErrCodeHierarchyNotConfigured         = "HIERARCHY_NOT_CONFIGURED"
	ErrCodeDuplicateInFile                = "DUPLICATE_IN_FILE"
	ErrCodeInvalidColumnCount             = "INVALID_COLUMN_COUNT"
	ErrCodeInvalidInput                   = "INVALID_INPUT"
	ErrCodeInvalidDate                    = "INVALID_DATE"
	ErrCodeInvalidTimestamp               = "INVALID_TIMESTAMP"
	ErrCodeInvalidRole                    = "INVALID_ROLE"
	ErrCodeAffiliationRequired            = "AFFILIATION_REQUIRED"
	ErrCodeEmailAlreadyExists             = "EMAIL_ALREADY_EXISTS"
	ErrCodeEnrollmentAlreadyExists        = "ENROLLMENT_NUMBER_ALREADY_EXISTS"
	ErrCodeEmployeeIDAlreadyExists        = "EMPLOYEE_ID_ALREADY_EXISTS"
	ErrCodeEmployeeIDMismatch             = "EMPLOYEE_ID_MISMATCH"
	ErrCodePersonNotFound                 = "PERSON_NOT_FOUND"
	ErrCodePersonDeactivated              = "PERSON_DEACTIVATED"
	ErrCodeStudentMismatch                = "STUDENT_MISMATCH"
	ErrCodeAcademicGroupNotFound          = "ACADEMIC_GROUP_NOT_FOUND"
	ErrCodeSpecialGroupNotFound           = "SPECIAL_GROUP_NOT_FOUND"
	ErrCodeGroupNotOpen                   = "GROUP_NOT_OPEN"
	ErrCodeSubjectNameMismatch            = "SUBJECT_NAME_MISMATCH"
	ErrCodeNoActivePlacement              = "NO_ACTIVE_PLACEMENT"
	ErrCodeAlreadyInTargetGroup           = "ALREADY_IN_TARGET_GROUP"
	ErrCodeActivePlacementExists          = "ACTIVE_PLACEMENT_EXISTS"
	ErrCodePlacementOverlap               = "PLACEMENT_OVERLAP"
	ErrCodeInvalidPlacementInterval       = "INVALID_PLACEMENT_INTERVAL"
	ErrCodePrefixValueConflict            = "PREFIX_VALUE_CONFLICT"
	ErrCodeConflictingAutoCreateDates     = "CONFLICTING_AUTO_CREATE_DATES"
	ErrCodeCSVLimitExceeded               = "CSV_LIMIT_EXCEEDED"
	ErrCodeInvalidSpreadsheet             = "INVALID_SPREADSHEET"
	ErrCodeAmbiguousWorkbookSheets        = "AMBIGUOUS_WORKBOOK_SHEETS"
)

// Error represents a request-level domain failure mapped to an HTTP status.
type Error struct {
	Status     int
	Code       string
	Message    string
	SheetNames []string
	Err        error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Message + ": " + e.Err.Error()
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error {
	return e.Err
}

// AsError extracts a *csvimport.Error from err if present.
func AsError(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

func badRequestError(code, message string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: code, Message: message}
}

func forbiddenError(message string) *Error {
	return &Error{Status: http.StatusForbidden, Code: ErrCodeForbidden, Message: message}
}

func notFoundError(code, message string) *Error {
	return &Error{Status: http.StatusNotFound, Code: code, Message: message}
}

func conflictError(code, message string) *Error {
	return &Error{Status: http.StatusConflict, Code: code, Message: message}
}

// Template describes one downloadable bulk import template.
type Template struct {
	Operation               Operation
	Label                   string
	Description             string
	Headers                 []string
	RequiresAcademicGroups  bool
	SupportsAutoCreateGroup bool
}

// ParseSpreadsheetResult contains normalized CSV text and worksheet metadata from parsing an .xlsx workbook.
type ParseSpreadsheetResult struct {
	SheetNames    []string
	SelectedSheet string
	CSVText       string
}

// AutoCreateGroupPreview represents a missing AcademicGroup that will be created upon confirmation.
type AutoCreateGroupPreview struct {
	CanonicalKey  string
	Label         string
	Tiers         map[string]*string
	EffectiveFrom time.Time
	EffectiveTo   *time.Time
}

// AutoCreateSubBatchPreview represents a missing AcademicSubBatch that will be created upon confirmation.
type AutoCreateSubBatchPreview struct {
	AcademicGroupID    *uuid.UUID
	CanonicalKey       string
	AcademicGroupLabel string
	SubBatchName       string
}

// CohortTransitionSummary aggregates student progression counts per target cohort.
type CohortTransitionSummary struct {
	TargetGroupID  *uuid.UUID
	TargetLabel    string
	StudentCount   int
	IsIntakeChange bool
}

// ImportDefaults supplies batch-level defaults (pinned tiers and dates/timestamps) for CSV imports.
type ImportDefaults struct {
	DefaultTiers  map[string]*string
	StartedAt     *time.Time
	EffectiveAt   *time.Time
	EffectiveFrom *time.Time
	EffectiveTo   *time.Time
}

// ImportOptions configures column mapping, batch defaults, and idempotency behavior for Preflight and Execute.
type ImportOptions struct {
	ColumnMapping        map[string]string
	Defaults             ImportDefaults
	SkipAlreadyOnboarded bool
}

// PreflightRowStatus represents Stage 2 validation status for one CSV row.
type PreflightRowStatus string

const (
	PreflightValid           PreflightRowStatus = "VALID"
	PreflightSkippedExisting PreflightRowStatus = "SKIPPED_EXISTING"
	PreflightInvalid         PreflightRowStatus = "INVALID"
)

// PreflightRow describes a single validated CSV data row.
type PreflightRow struct {
	RowNumber    int
	Status       PreflightRowStatus
	Values       map[string]string
	ErrorCode    *string
	ErrorMessage *string
}

// PreflightResult contains Stage 1-3 outputs prior to confirmed Stage 4 execution.
type PreflightResult struct {
	Operation            Operation
	Headers              []string
	IgnoredColumns       []string
	TotalRows            int
	ValidRows            int
	SkippedExistingRows  int
	InvalidRows          int
	PreviewTruncated     bool
	AutoCreateGroups     []AutoCreateGroupPreview
	AutoCreateSubBatches []AutoCreateSubBatchPreview
	CohortTransitions    []CohortTransitionSummary
	Rows                 []PreflightRow
}

// ExecuteRowStatus represents Stage 4 execution status for one CSV row.
type ExecuteRowStatus string

const (
	ExecuteSucceeded       ExecuteRowStatus = "SUCCEEDED"
	ExecuteSkippedExisting ExecuteRowStatus = "SKIPPED_EXISTING"
	ExecuteFailed          ExecuteRowStatus = "FAILED"
)

// ExecuteRow describes the Stage 4 result for a single CSV data row.
type ExecuteRow struct {
	RowNumber    int
	Status       ExecuteRowStatus
	Values       map[string]string
	ErrorCode    *string
	ErrorMessage *string
}

// ExecuteResult contains Stage 4-5 outputs including per-row outcomes and formula-safe error CSV.
type ExecuteResult struct {
	Operation           Operation
	IgnoredColumns      []string
	TotalRows           int
	SucceededRows       int
	SkippedExistingRows int
	FailedRows          int
	CreatedGroups       []academic.AcademicGroup
	Results             []ExecuteRow
	ErrorCSV            *string
}

type parsedCSVRow struct {
	rowNumber int
	values    map[string]string
	colErr    string
}

type rowFailure struct {
	code    string
	message string
}

type validatedRow struct {
	rowNumber          int
	values             map[string]string
	skippedExisting    bool
	failure            *rowFailure
	autoCreateTarget   *AutoCreateGroupPreview
	autoCreateSubBatch *AutoCreateSubBatchPreview
	parsed             any
}

type academicGroupCreateData struct {
	canonicalKey  string
	tiers         map[string]*string
	effectiveFrom time.Time
	effectiveTo   *time.Time
}

type studentOnboardingData struct {
	name             string
	email            string
	phone            *string
	enrollmentNumber string
	canonicalKey     string
	tiers            map[string]*string
	subBatchName     *string
	startedAt        time.Time
	effectiveFrom    time.Time
	effectiveTo      *time.Time
}

type progressionData struct {
	studentID          uuid.UUID
	activeMembershipID uuid.UUID
	sourceGroupID      uuid.UUID
	targetGroupID      *uuid.UUID
	canonicalKey       string
	targetLabel        string
	tiers              map[string]*string
	subBatchName       *string
	effectiveAt        time.Time
	effectiveFrom      time.Time
	effectiveTo        *time.Time
}

type correctionData struct {
	studentID          uuid.UUID
	activeMembershipID uuid.UUID
	targetGroupID      uuid.UUID
	subBatchID         *uuid.UUID
	clearSubBatch      bool
}

type studentConcludeData struct {
	studentID          uuid.UUID
	activeMembershipID uuid.UUID
	effectiveAt        time.Time
}

type subBatchAssignmentData struct {
	studentID          uuid.UUID
	activeMembershipID uuid.UUID
	activeGroupID      uuid.UUID
	subBatchName       *string
	clearSubBatch      bool
	effectiveAt        time.Time
}

type subjectContextData struct {
	subjectCode   string
	subjectName   string
	targetGroupID uuid.UUID
}

type specialGroupMembershipData struct {
	specialGroupID uuid.UUID
	personID       uuid.UUID
}

type employeeOnboardingData struct {
	name       string
	email      string
	phone      *string
	employeeID *string
	role       string
}
