package person

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/auth"
)

// Error codes returned by person management operations.
const (
	ErrCodePersonNotFound          = "PERSON_NOT_FOUND"
	ErrCodeForbidden               = "FORBIDDEN"
	ErrCodeEmailAlreadyExists      = "EMAIL_ALREADY_EXISTS"
	ErrCodeEnrollmentAlreadyExists = "ENROLLMENT_NUMBER_ALREADY_EXISTS"
	ErrCodeEmployeeIDAlreadyExists = "EMPLOYEE_ID_ALREADY_EXISTS"
	ErrCodeAffiliationRequired     = "AFFILIATION_REQUIRED"
	ErrCodeInvalidInput            = "BAD_REQUEST"
)

// Error represents a domain error in person operations mapped to an HTTP status.
type Error = apperr.Error

// AsError extracts a *person.Error from err if present.
func AsError(err error) (*Error, bool) {
	return apperr.As(err)
}

func newPersonError(status int, code, message string) *Error {
	return &Error{
		Status:  status,
		Code:    code,
		Message: message,
	}
}

func badRequestError(code, message string) *Error {
	return newPersonError(http.StatusBadRequest, code, message)
}

func forbiddenError(message string) *Error {
	return newPersonError(http.StatusForbidden, ErrCodeForbidden, message)
}

func notFoundError(message string) *Error {
	return newPersonError(http.StatusNotFound, ErrCodePersonNotFound, message)
}

func conflictError(code, message string) *Error {
	return newPersonError(http.StatusConflict, code, message)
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

// UpdatePersonInput carries validated inputs for updating a Person profile and affiliations.
type UpdatePersonInput struct {
	Name             string
	Email            string
	Phone            *string
	EnrollmentNumber *string
	EmployeeID       *string
}

// ListPeopleFilter carries pagination and filter parameters for the people directory.
type ListPeopleFilter struct {
	Query  string
	Status string
	Role   string
	Limit  int
	Offset int
}

// ListPeopleResult holds a paginated slice of PersonSummary and total matching count.
type ListPeopleResult struct {
	Items      []PersonSummary
	TotalCount int
	Limit      int
	Offset     int
}
