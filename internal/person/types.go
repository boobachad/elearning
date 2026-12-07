package person

import (
	"errors"
	"net/http"
	"time"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/google/uuid"
)

// Error codes returned by person management operations.
const (
	ErrCodePersonNotFound           = "PERSON_NOT_FOUND"
	ErrCodeForbidden                = "FORBIDDEN"
	ErrCodeEmailAlreadyExists       = "EMAIL_ALREADY_EXISTS"
	ErrCodeEnrollmentAlreadyExists  = "ENROLLMENT_NUMBER_ALREADY_EXISTS"
	ErrCodeEmployeeIDAlreadyExists  = "EMPLOYEE_ID_ALREADY_EXISTS"
	ErrCodeAffiliationRequired      = "AFFILIATION_REQUIRED"
	ErrCodeInvalidInput             = "BAD_REQUEST"
)

// Error represents a domain error in person operations mapped to an HTTP status.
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

// AsError extracts a *person.Error from err if present.
func AsError(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

func newPersonError(status int, code, message string, cause error) *Error {
	return &Error{
		Status:  status,
		Code:    code,
		Message: message,
		Err:     cause,
	}
}

func badRequestError(code, message string) *Error {
	return newPersonError(http.StatusBadRequest, code, message, nil)
}

func forbiddenError(message string) *Error {
	return newPersonError(http.StatusForbidden, ErrCodeForbidden, message, nil)
}

func notFoundError(message string) *Error {
	return newPersonError(http.StatusNotFound, ErrCodePersonNotFound, message, nil)
}

func conflictError(code, message string) *Error {
	return newPersonError(http.StatusConflict, code, message, nil)
}

// PersonSummary is the canonical directory and mutation response representation of a Person.
type PersonSummary struct {
	ID               uuid.UUID
	Name             string
	Email            string
	Phone            *string
	AccountStatus    string
	Roles            []auth.Role
	GoogleLinked     bool
	EnrollmentNumber *string
	EmployeeID       *string
	CreatedAt        time.Time
}

// AcademicGroupSummary represents a cohort summary on a PersonDashboard.
type AcademicGroupSummary struct {
	ID                  uuid.UUID
	AnchorID            string
	Label               string
	LifecycleState      string
	MembershipStartedAt *time.Time
	MembershipEndedAt   *time.Time
	MembershipIsActive  *bool
}

// SpecialGroupSummary represents a special group summary on a PersonDashboard.
type SpecialGroupSummary struct {
	ID             uuid.UUID
	AnchorID       string
	Name           string
	LifecycleState string
}

// SessionActivityItem represents a session entry shown only to the dashboard owner.
type SessionActivityItem struct {
	ID            uuid.UUID
	ActiveRole    auth.Role
	CreatedAt     time.Time
	LastSeenAt    time.Time
	IdleExpiresAt time.Time
	RevokedAt     *time.Time
	IsCurrent     bool
}

// PersonDashboard is the uniform read-only view for /persons/{id}.
// SessionActivity is nil when viewerID != targetID so JSON serialization omits it completely.
type PersonDashboard struct {
	PersonSummary
	AcademicGroupCount int
	SpecialGroupCount  int
	AcademicGroups     []AcademicGroupSummary
	SpecialGroups      []SpecialGroupSummary
	SessionActivity    *[]SessionActivityItem
}

// CurrentPerson is the authenticated /persons/me and auth session payload.
type CurrentPerson struct {
	PersonDashboard
	ActiveRole   auth.Role
	HasPassword  bool
	GoogleLinked bool
}

// CreatePersonInput carries validated inputs for creating a new ACTIVE Person.
type CreatePersonInput struct {
	Name             string
	Email            string
	Phone            *string
	Roles            []auth.Role
	EnrollmentNumber *string
	EmployeeID       *string
}

// AddRoleInput carries validated inputs for granting an additional Role to a Person.
type AddRoleInput struct {
	Role             auth.Role
	EnrollmentNumber *string
	EmployeeID       *string
}
