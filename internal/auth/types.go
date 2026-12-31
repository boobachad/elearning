package auth

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/apperr"
)

const (
	SessionCookieName    = "elearning_session"
	CSRFCookieName       = "elearning_csrf"
	GoogleCSRFCookieName = "g_csrf_token"
	CSRFHeaderName       = "X-Csrf-Token"

	defaultSessionIdleTTL        = 14 * 24 * time.Hour
	defaultSessionMaxTTL         = 30 * 24 * time.Hour
	defaultActivityTouchInterval = 5 * time.Minute
)

// Role represents a canonical institutional role assigned to a Person.
type Role string

const (
	RoleAdmin           Role = "ADMIN"
	RoleManagement      Role = "MANAGEMENT"
	RoleFaculty         Role = "FACULTY"
	RoleGuestInstructor Role = "GUEST_INSTRUCTOR"
	RoleStudent         Role = "STUDENT"
)

var rolePrecedence = []Role{
	RoleAdmin,
	RoleManagement,
	RoleFaculty,
	RoleGuestInstructor,
	RoleStudent,
}

// Valid reports whether r is one of the five canonical institutional roles.
func (r Role) Valid() bool {
	switch r {
	case RoleAdmin, RoleManagement, RoleFaculty, RoleGuestInstructor, RoleStudent:
		return true
	default:
		return false
	}
}

// ResolveHighestRole deterministically selects the highest-privilege role from granted roles.
// Returns false when no valid roles exist; never falls back to STUDENT.
func ResolveHighestRole(roles []Role) (Role, bool) {
	if len(roles) == 0 {
		return "", false
	}
	granted := make(map[Role]struct{}, len(roles))
	for _, r := range roles {
		if r.Valid() {
			granted[r] = struct{}{}
		}
	}
	for _, candidate := range rolePrecedence {
		if _, ok := granted[candidate]; ok {
			return candidate, true
		}
	}
	return "", false
}

// Capability identifies a discrete authorization action checked strictly against ActiveRole.
type Capability string

const (
	CapPersonRead                     Capability = "person.read"
	CapPeopleDirectoryRead            Capability = "people.directory.read"
	CapPersonCreate                   Capability = "person.create"
	CapPersonDeactivate               Capability = "person.deactivate"
	CapPersonRolesAdd                 Capability = "person.roles.add"
	CapPersonRolesRemove              Capability = "person.roles.remove"
	CapPersonEmployeeCreate           Capability = "person.employee.create"
	CapPersonGoogleUnlink             Capability = "person.google.unlink"
	CapAcademicHierarchyManage        Capability = "academic_hierarchy.manage"
	CapAcademicGroupCreate            Capability = "academic_group.create"
	CapAcademicGroupUpdate            Capability = "academic_group.update"
	CapSpecialGroupCreate             Capability = "special_group.create"
	CapSpecialGroupUpdate             Capability = "special_group.update"
	CapSubjectCreate                  Capability = "subject.create"
	CapSubjectUpdate                  Capability = "subject.update"
	CapSubjectContextAssignmentAdd    Capability = "subject.context_assignment.add"
	CapInstructorGroupAssign          Capability = "instructor.group.assign"
	CapInstructorGroupRevoke          Capability = "instructor.group.revoke"
	CapStudentAcademicGroupTransition Capability = "student.academic_group.transition"
	CapStudentAcademicGroupCorrection Capability = "student.academic_group.correction"
	CapStudentAcademicGroupConclude   Capability = "student.academic_group.conclude"
	CapStudentOnboard                 Capability = "student.onboard"
	CapSessionCreate                  Capability = "session.create"
	CapSessionUpdate                  Capability = "session.update"
	CapSessionEnd                     Capability = "session.end"
	CapSessionDelete                  Capability = "session.delete"
	CapSessionParticipantsUpdate      Capability = "session.participants.update"
	CapSessionMaterials               Capability = "session.materials.*"
	CapSessionBlocks                  Capability = "session.blocks.*"
	CapSessionAdminEnd                Capability = "session.admin.end"
	CapSessionAdminParticipantsUpdate Capability = "session.admin.participants.update"
	CapAuditLogRead                   Capability = "audit_log.read"
)

var capabilityMatrix = map[Role]map[Capability]bool{
	RoleAdmin: {
		CapPersonRead:                     true,
		CapPeopleDirectoryRead:            true,
		CapPersonCreate:                   true,
		CapPersonDeactivate:               true,
		CapPersonRolesAdd:                 true,
		CapPersonRolesRemove:              true,
		CapPersonEmployeeCreate:           true,
		CapPersonGoogleUnlink:             true,
		CapAcademicHierarchyManage:        true,
		CapAcademicGroupCreate:            true,
		CapAcademicGroupUpdate:            true,
		CapSpecialGroupCreate:             true,
		CapSpecialGroupUpdate:             true,
		CapSubjectCreate:                  true,
		CapSubjectUpdate:                  true,
		CapSubjectContextAssignmentAdd:    true,
		CapInstructorGroupAssign:          true,
		CapInstructorGroupRevoke:          true,
		CapStudentAcademicGroupTransition: true,
		CapStudentAcademicGroupCorrection: true,
		CapStudentAcademicGroupConclude:   true,
		CapStudentOnboard:                 true,
		CapSessionCreate:                  true,
		CapSessionUpdate:                  true,
		CapSessionEnd:                     true,
		CapSessionDelete:                  true,
		CapSessionParticipantsUpdate:      true,
		CapSessionMaterials:               true,
		CapSessionBlocks:                  true,
		CapSessionAdminEnd:                true,
		CapSessionAdminParticipantsUpdate: true,
		CapAuditLogRead:                   true,
	},
	RoleManagement: {
		CapPersonRead:                     true,
		CapPeopleDirectoryRead:            true,
		CapPersonCreate:                   true,
		CapPersonDeactivate:               true,
		CapPersonRolesAdd:                 true,
		CapPersonRolesRemove:              true,
		CapPersonEmployeeCreate:           true,
		CapAcademicHierarchyManage:        true,
		CapAcademicGroupCreate:            true,
		CapAcademicGroupUpdate:            true,
		CapSpecialGroupCreate:             true,
		CapSpecialGroupUpdate:             true,
		CapSubjectCreate:                  true,
		CapSubjectUpdate:                  true,
		CapSubjectContextAssignmentAdd:    true,
		CapInstructorGroupAssign:          true,
		CapInstructorGroupRevoke:          true,
		CapStudentAcademicGroupTransition: true,
		CapStudentAcademicGroupCorrection: true,
		CapStudentAcademicGroupConclude:   true,
		CapStudentOnboard:                 true,
		CapSessionCreate:                  true,
		CapSessionUpdate:                  true,
		CapSessionEnd:                     true,
		CapSessionDelete:                  true,
		CapSessionParticipantsUpdate:      true,
		CapSessionMaterials:               true,
		CapSessionBlocks:                  true,
		CapSessionAdminEnd:                true,
		CapSessionAdminParticipantsUpdate: true,
		CapAuditLogRead:                   true,
	},
	RoleFaculty: {
		CapPersonRead:                true,
		CapPeopleDirectoryRead:       true,
		CapSessionCreate:             true,
		CapSessionUpdate:             true,
		CapSessionEnd:                true,
		CapSessionDelete:             true,
		CapSessionParticipantsUpdate: true,
		CapSessionMaterials:          true,
		CapSessionBlocks:             true,
	},
	RoleGuestInstructor: {
		CapPersonRead:                true,
		CapPeopleDirectoryRead:       true,
		CapSessionCreate:             true,
		CapSessionUpdate:             true,
		CapSessionEnd:                true,
		CapSessionDelete:             true,
		CapSessionParticipantsUpdate: true,
		CapSessionMaterials:          true,
		CapSessionBlocks:             true,
	},
	RoleStudent: {
		CapPersonRead: true,
	},
}

// HasCapability checks whether role strictly grants cap (zero role blending).
func HasCapability(role Role, cap Capability) bool {
	caps, ok := capabilityMatrix[role]
	if !ok {
		return false
	}
	return caps[cap]
}

// Config configures session lifetimes, cookie flags, and Google SSO audience verification.
type Config struct {
	GoogleClientID        string
	SessionCookieSecure   bool
	SessionIdleTTL        time.Duration
	SessionMaxTTL         time.Duration
	ActivityTouchInterval time.Duration
}

func (c Config) withDefaults() Config {
	if c.SessionIdleTTL <= 0 {
		c.SessionIdleTTL = defaultSessionIdleTTL
	}
	if c.SessionMaxTTL <= 0 {
		c.SessionMaxTTL = defaultSessionMaxTTL
	}
	if c.SessionIdleTTL > c.SessionMaxTTL {
		c.SessionIdleTTL = c.SessionMaxTTL
	}
	if c.ActivityTouchInterval <= 0 {
		c.ActivityTouchInterval = defaultActivityTouchInterval
	}
	return c
}

// SessionPrincipal holds the verified server-authoritative session attached to request contexts.
type SessionPrincipal struct {
	SessionID     uuid.UUID
	PersonID      uuid.UUID
	ActiveRole    Role
	Name          string
	Email         string
	CreatedAt     time.Time
	LastSeenAt    time.Time
	IdleExpiresAt time.Time
}

// IssuedSession contains the authenticated session metadata and raw tokens for cookie issuance.
type IssuedSession struct {
	Principal    SessionPrincipal
	SessionToken string
	CSRFToken    string
}

type contextKey string

const sessionContextKey contextKey = "auth_session_principal"

// WithSession attaches a verified SessionPrincipal to ctx.
func WithSession(ctx context.Context, principal SessionPrincipal) context.Context {
	return context.WithValue(ctx, sessionContextKey, principal)
}

// SessionFromContext extracts the verified SessionPrincipal from ctx if present.
func SessionFromContext(ctx context.Context) (SessionPrincipal, bool) {
	principal, ok := ctx.Value(sessionContextKey).(SessionPrincipal)
	return principal, ok
}

// Error codes returned by auth operations.
const (
	ErrCodeUnauthorized         = "UNAUTHORIZED"
	ErrCodeForbidden            = "FORBIDDEN"
	ErrCodeCSRFMismatch         = "CSRF_MISMATCH"
	ErrCodeAccountNotRegistered = "ACCOUNT_NOT_REGISTERED"
	ErrCodeAccountDeactivated   = "ACCOUNT_DEACTIVATED"
	ErrCodeGoogleSubMismatch    = "GOOGLE_SUB_MISMATCH"
	ErrCodeInvalidIDToken       = "INVALID_ID_TOKEN"
	ErrCodeInvalidLogin         = "INVALID_CREDENTIALS"
	ErrCodeNoRolesAssigned      = "NO_ROLES_ASSIGNED"
	ErrCodeSessionAlreadyActive = "SESSION_ALREADY_ACTIVE"
	ErrCodeRoleNotGranted       = "ROLE_NOT_GRANTED"
	ErrCodeWeakPassword         = "WEAK_PASSWORD"
	ErrCodeInvalidRole          = "INVALID_ROLE"
)

// Error represents a domain authentication or authorization failure mapped to an HTTP status.
type Error = apperr.Error

// AsError extracts an *auth.Error from err if present.
func AsError(err error) (*Error, bool) {
	return apperr.As(err)
}

func newAuthError(status int, code, message string, cause error) *Error {
	return &Error{
		Status:  status,
		Code:    code,
		Message: message,
		Err:     cause,
	}
}

func unauthorizedError(code, message string, cause error) *Error {
	return newAuthError(http.StatusUnauthorized, code, message, cause)
}

func forbiddenError(code, message string) *Error {
	return newAuthError(http.StatusForbidden, code, message, nil)
}

func conflictError(code, message string) *Error {
	return newAuthError(http.StatusConflict, code, message, nil)
}

func badRequestError(code, message string) *Error {
	return newAuthError(http.StatusBadRequest, code, message, nil)
}

// IsElevatedRole reports whether r is an elevated institutional role (ADMIN or MANAGEMENT).
func IsElevatedRole(r Role) bool {
	return r == RoleAdmin || r == RoleManagement
}

// HasElevatedRole reports whether any role string in roles is ADMIN or MANAGEMENT.
func HasElevatedRole(roles []string) bool {
	for _, r := range roles {
		if IsElevatedRole(Role(r)) {
			return true
		}
	}
	return false
}
