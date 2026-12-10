package session

import (
	"errors"
	"net/http"
	"time"

	"github.com/boobachad/elearning/internal/storage"
	"github.com/google/uuid"
)

// MaxTextBlockLength is the maximum character count for a GFM Text Block.
const MaxTextBlockLength = 32768

// GroupType values for TeachingSession and SessionGroup.
const (
	GroupTypeAcademic = "ACADEMIC"
	GroupTypeSpecial  = "SPECIAL"
)

// LifecycleState values for TeachingSession.
const (
	LifecycleAll    = "ALL"
	LifecycleLive   = "LIVE"
	LifecycleEnded  = "ENDED"
	LifecycleLocked = "LOCKED"
)

// Domain error codes returned by teaching session operations.
const (
	ErrCodeBadRequest                 = "BAD_REQUEST"
	ErrCodeForbidden                  = "FORBIDDEN"
	ErrCodeNotFound                   = "NOT_FOUND"
	ErrCodeSessionLocked              = "SESSION_LOCKED"
	ErrCodeSessionStillLive           = "SESSION_STILL_LIVE"
	ErrCodeSessionAlreadyEnded        = "SESSION_ALREADY_ENDED"
	ErrCodeGroupTypeMismatch          = "GROUP_TYPE_MISMATCH"
	ErrCodeGroupNotOpen               = "GROUP_NOT_OPEN"
	ErrCodeSubjectRequired            = "SUBJECT_REQUIRED"
	ErrCodeSubjectNotMapped           = "SUBJECT_NOT_MAPPED"
	ErrCodeGroupAlreadyLive           = "GROUP_ALREADY_LIVE"
	ErrCodeCannotRemoveLastGroup      = "CANNOT_REMOVE_LAST_GROUP"
	ErrCodeMaterialSectionExists      = "MATERIAL_SECTION_ALREADY_EXISTS"
)

// Error represents a domain error in session operations mapped to an HTTP status.
type Error struct {
	Status  int
	Code    string
	Message string
	Err     error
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

// AsError extracts a *session.Error from err if present.
func AsError(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

func newError(status int, code, message string, cause error) *Error {
	return &Error{
		Status:  status,
		Code:    code,
		Message: message,
		Err:     cause,
	}
}

func badRequestError(code, message string) *Error {
	return newError(http.StatusBadRequest, code, message, nil)
}

func forbiddenError(code, message string) *Error {
	return newError(http.StatusForbidden, code, message, nil)
}

func notFoundError(message string) *Error {
	return newError(http.StatusNotFound, ErrCodeNotFound, message, nil)
}

func conflictError(code, message string) *Error {
	return newError(http.StatusConflict, code, message, nil)
}

// GroupSummary represents an AcademicGroup or SpecialGroup participating in a TeachingSession.
type GroupSummary struct {
	ID        uuid.UUID
	AnchorID  string
	Slug      string
	Name      string
	GroupType string
}

// SubBatchRef identifies the optional sub-batch bound to a TeachingSession.
type SubBatchRef struct {
	ID   uuid.UUID
	Name string
}

// SessionSummary contains TeachingSession metadata returned in list/timeline views.
type SessionSummary struct {
	ID             uuid.UUID
	AnchorID       string
	Slug           string
	Title          string
	GroupType      string
	SubjectID      *uuid.UUID
	SubjectCode    *string
	SubjectName    *string
	SubBatch       *SubBatchRef
	InstructorID   uuid.UUID
	InstructorName string
	LifecycleState string
	StartedAt      time.Time
	EndedAt        *time.Time
	EditableUntil  *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Groups         []GroupSummary
}

// TextBlock represents an ordered GFM Markdown block within a TeachingSession.
type TextBlock struct {
	ID        uuid.UUID
	SessionID uuid.UUID
	Position  int
	Content   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// MaterialSection represents a flat 1-level file container inside a TeachingSession.
type MaterialSection struct {
	ID        uuid.UUID
	SessionID uuid.UUID
	Name      string
	Files     []storage.FileObject
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SessionDetail contains full TeachingSession contents including TextBlocks and MaterialSections.
type SessionDetail struct {
	SessionSummary
	TextBlocks       []TextBlock
	MaterialSections []MaterialSection
}

// CreateSessionInput holds inputs for creating and starting a new TeachingSession.
type CreateSessionInput struct {
	Title            string
	GroupType        string
	SubjectID        *uuid.UUID
	AcademicGroupIDs []uuid.UUID
	SpecialGroupIDs  []uuid.UUID
	SubBatchID       *uuid.UUID
}

// ListSessionsFilter holds optional filters for listing visible TeachingSessions.
type ListSessionsFilter struct {
	GroupType       string
	AcademicGroupID *uuid.UUID
	SpecialGroupID  *uuid.UUID
	SubBatchID      *uuid.UUID
	SubjectID       *uuid.UUID
	LifecycleState  string
	Query           string
	From            *time.Time
	To              *time.Time
	Limit           int
	Offset          int
}

// ListSessionsResult holds paginated TeachingSession metadata summaries and total matching count.
type ListSessionsResult struct {
	Items      []SessionSummary
	TotalCount int
}

// CalendarSummaryFilter holds parameters for summarizing sessions by calendar date in a timezone.
type CalendarSummaryFilter struct {
	From            time.Time
	To              time.Time
	TZ              string
	GroupType       string
	AcademicGroupID *uuid.UUID
	SpecialGroupID  *uuid.UUID
	SubBatchID      *uuid.UUID
	SubjectID       *uuid.UUID
	LifecycleState  string
	Query           string
}

// CalendarDaySummary represents per-day TeachingSession counts in the requested timezone.
type CalendarDaySummary struct {
	Date       time.Time
	TotalCount int
	LiveCount  int
}

// CalendarSummaryResult holds aggregated per-day session counts.
type CalendarSummaryResult struct {
	Days []CalendarDaySummary
}

// UpdateSessionInput holds editable fields on a non-locked TeachingSession.
type UpdateSessionInput struct {
	Title string
}

// UpdateParticipantsInput holds replacement group IDs for a TeachingSession.
type UpdateParticipantsInput struct {
	AcademicGroupIDs []uuid.UUID
	SpecialGroupIDs  []uuid.UUID
}
