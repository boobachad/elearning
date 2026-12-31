package attendance

import (
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/apperr"
)

const (
	StateNotTaken = "NOT_TAKEN"
	StateTaken    = "TAKEN"

	TonePositive = "positive"
	ToneNegative = "negative"
	ToneWarning  = "warning"
	ToneNeutral  = "neutral"

	ErrCodeBadRequest             = "BAD_REQUEST"
	ErrCodeForbidden              = "FORBIDDEN"
	ErrCodeNotFound               = "NOT_FOUND"
	ErrCodeConflict               = "CONFLICT"
	ErrCodeStatusAlreadyExists    = "ATTENDANCE_STATUS_ALREADY_EXISTS"
	ErrCodeSystemStatusProtected  = "SYSTEM_STATUS_PROTECTED"
	ErrCodeSessionLocked          = "SESSION_LOCKED"
	ErrCodeOverrideReasonRequired = "OVERRIDE_REASON_REQUIRED"
	ErrCodeStudentNotEligible     = "STUDENT_NOT_ELIGIBLE"
	ErrCodeStatusInactive         = "ATTENDANCE_STATUS_INACTIVE"

	minOverrideReasonChars = 10
	maxOverrideReasonChars = 500
	maxNoteChars           = 240
	defaultCohortLimit     = 50
	maxCohortLimit         = 200
)

func badRequestError(code, msg string) error {
	return &apperr.Error{Status: http.StatusBadRequest, Code: code, Message: msg}
}

func forbiddenError(msg string) error {
	return &apperr.Error{Status: http.StatusForbidden, Code: ErrCodeForbidden, Message: msg}
}

func notFoundError(msg string) error {
	return &apperr.Error{Status: http.StatusNotFound, Code: ErrCodeNotFound, Message: msg}
}

func conflictError(code, msg string) error {
	return &apperr.Error{Status: http.StatusConflict, Code: code, Message: msg}
}

// Status represents a configurable attendance status (system or institution custom).
type Status struct {
	ID           uuid.UUID
	Code         string
	Label        string
	Tone         string
	DisplayOrder int
	IsSystem     bool
	IsActive     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// StatusRef is a compact status reference embedded in student attendance views.
type StatusRef struct {
	ID    uuid.UUID
	Code  string
	Label string
	Tone  string
}

// StatusCount holds a raw count and Largest-Remainder integer percentage for a single status.
type StatusCount struct {
	StatusID     uuid.UUID
	Code         string
	Label        string
	Tone         string
	DisplayOrder int
	Count        int
	Percentage   int
}

// CreateStatusInput holds input fields for creating a custom attendance status.
type CreateStatusInput struct {
	Code         string
	Label        string
	Tone         string
	DisplayOrder *int
}

// UpdateStatusInput holds input fields for updating an attendance status.
type UpdateStatusInput struct {
	Label        string
	Tone         string
	DisplayOrder int
	IsActive     bool
}

// MarkInput represents a single student's mark in a bulk roll-call save request.
type MarkInput struct {
	StudentID uuid.UUID
	StatusID  uuid.UUID
	Note      string
}

// SaveSessionAttendanceInput holds the bulk roll-call payload for PUT /sessions/{id}/attendance.
type SaveSessionAttendanceInput struct {
	Marks            []MarkInput
	RemoveStudentIDs []uuid.UUID
	OverrideReason   *string
}

// SaveSessionAttendanceResult contains the updated attendance sheet plus audit metadata.
type SaveSessionAttendanceResult struct {
	Attendance     SessionAttendance
	WasOverride    bool
	OverrideReason string
	SavedCount     int
	RemovedCount   int
}

// SessionStudentRow represents one point-in-time eligible student on a session's roll-call sheet.
type SessionStudentRow struct {
	StudentID          uuid.UUID
	Name               string
	Email              string
	EnrollmentNumber   string
	AcademicGroupID    *uuid.UUID
	AcademicGroupLabel *string
	SubBatchID         *uuid.UUID
	SubBatchName       *string
	SpecialGroupID     *uuid.UUID
	SpecialGroupName   *string
	StatusID           *uuid.UUID
	StatusCode         *string
	StatusLabel        *string
	StatusTone         *string
	Note               string
	MarkedAt           *time.Time
}

// SessionAttendance represents the full staff roll-call sheet for a session.
type SessionAttendance struct {
	SessionID      uuid.UUID
	LifecycleState string
	State          string
	TakenAt        *time.Time
	LastUpdatedAt  *time.Time
	Statuses       []Status
	Students       []SessionStudentRow
}

// StudentSessionAttendance represents a student's own attendance record for a single session.
type StudentSessionAttendance struct {
	Taken    bool
	Status   *StatusRef
	Note     *string
	MarkedAt *time.Time
}

// StudentAttendanceFilter scopes GET /students/me/attendance.
type StudentAttendanceFilter struct {
	SubjectID       *uuid.UUID
	AcademicGroupID *uuid.UUID
}

// StudentAttendanceHistoryItem represents one taken eligible session in a student's log.
type StudentAttendanceHistoryItem struct {
	SessionID       uuid.UUID
	SessionAnchorID string
	SessionSlug     string
	SessionTitle    string
	GroupType       string
	SubjectID       *uuid.UUID
	SubjectCode     *string
	SubjectName     *string
	StartedAt       time.Time
	EndedAt         *time.Time
	Status          *StatusRef
	Note            *string
	MarkedAt        *time.Time
}

// StudentAttendanceSummary holds a student's self-only raw counts, percentages, and taken session log.
type StudentAttendanceSummary struct {
	SessionsConducted int
	StatusCounts      []StatusCount
	Sessions          []StudentAttendanceHistoryItem
}

// CohortAttendanceFilter scopes GET /academic-groups/{slug}/attendance.
type CohortAttendanceFilter struct {
	SubjectID  *uuid.UUID
	SubBatchID *uuid.UUID
	Search     string
	Limit      int
	Offset     int
}

// CohortAttendanceStudentRow holds one student's aggregated attendance across taken cohort sessions.
type CohortAttendanceStudentRow struct {
	StudentID         uuid.UUID
	Name              string
	Email             string
	EnrollmentNumber  string
	SubBatchID        *uuid.UUID
	SubBatchName      *string
	SessionsConducted int
	StatusCounts      []StatusCount
}

// CohortAttendanceResult holds the paginated cohort attendance matrix.
type CohortAttendanceResult struct {
	AcademicGroupID        uuid.UUID
	AcademicGroupLabel     string
	AcademicGroupSlug      string
	UnassignedStudentCount int
	Statuses               []Status
	Items                  []CohortAttendanceStudentRow
	TotalCount             int
	Limit                  int
	Offset                 int
}

// ComputeStatusPercentages computes integer percentages using the Largest Remainder (Hamilton's) method
// with deterministic tie-breaking by DisplayOrder ASC then Code ASC.
// When sum(Count) == denominator (> 0), percentages sum cleanly to 100.
func ComputeStatusPercentages(counts []StatusCount, denominator int) []StatusCount {
	out := make([]StatusCount, len(counts))
	copy(out, counts)
	if denominator <= 0 || len(out) == 0 {
		for i := range out {
			out[i].Percentage = 0
		}
		return out
	}

	type remEntry struct {
		idx          int
		rem          int
		displayOrder int
		code         string
	}

	totalCount := 0
	floorSum := 0
	entries := make([]remEntry, len(out))
	for i := range out {
		totalCount += out[i].Count
		scaled := out[i].Count * 100
		floorPct := scaled / denominator
		out[i].Percentage = floorPct
		floorSum += floorPct
		entries[i] = remEntry{
			idx:          i,
			rem:          scaled % denominator,
			displayOrder: out[i].DisplayOrder,
			code:         out[i].Code,
		}
	}

	targetTotal := (totalCount*100 + denominator/2) / denominator
	if totalCount == denominator {
		targetTotal = 100
	}
	remaining := targetTotal - floorSum
	if remaining <= 0 {
		return out
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].rem != entries[j].rem {
			return entries[i].rem > entries[j].rem
		}
		if entries[i].displayOrder != entries[j].displayOrder {
			return entries[i].displayOrder < entries[j].displayOrder
		}
		return entries[i].code < entries[j].code
	})

	for i := 0; i < remaining && i < len(entries); i++ {
		out[entries[i].idx].Percentage++
	}
	return out
}
