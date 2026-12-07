package person

import (
	"context"
	"encoding/json"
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

// Service manages institutional Person records, affiliations, role grants, and uniform dashboards.
type Service struct {
	pool    *pgxpool.Pool
	queries *db.Queries
	loc     *time.Location
}

// NewService constructs a concrete person Service backed by PostgreSQL and an explicit institution location.
func NewService(pool *pgxpool.Pool, loc *time.Location) *Service {
	if loc == nil {
		panic("person.NewService: institution location is required")
	}
	return &Service{
		pool:    pool,
		queries: db.New(pool),
		loc:     loc,
	}
}

// ListPeople returns the uniform people directory filtered by optional search query and account status.
func (s *Service) ListPeople(ctx context.Context, query, status string) ([]PersonSummary, error) {
	return s.ListPeopleWithRole(ctx, query, status, "")
}

// ListPeopleWithRole returns the uniform people directory filtered by optional search query, account status, and role.
func (s *Service) ListPeopleWithRole(ctx context.Context, query, status, role string) ([]PersonSummary, error) {
	var statusArg *string
	if trimmedStatus := strings.TrimSpace(status); trimmedStatus != "" {
		if trimmedStatus != "ACTIVE" && trimmedStatus != "DEACTIVATED" {
			return nil, badRequestError(ErrCodeInvalidInput, "Invalid account status filter")
		}
		statusArg = &trimmedStatus
	}

	var roleArg *string
	if trimmedRole := strings.TrimSpace(role); trimmedRole != "" {
		switch auth.Role(trimmedRole) {
		case auth.RoleAdmin, auth.RoleManagement, auth.RoleFaculty, auth.RoleGuestInstructor, auth.RoleStudent:
			roleArg = &trimmedRole
		default:
			return nil, badRequestError(ErrCodeInvalidInput, "Invalid role filter")
		}
	}

	var searchArg *string
	if trimmedQuery := strings.TrimSpace(query); trimmedQuery != "" {
		pattern := escapeLikePattern(trimmedQuery)
		searchArg = &pattern
	}

	rows, err := s.queries.ListPeopleDirectory(ctx, db.ListPeopleDirectoryParams{
		Status:     statusArg,
		Role:       roleArg,
		SearchLike: searchArg,
	})
	if err != nil {
		return nil, fmt.Errorf("list people directory: %w", err)
	}

	out := make([]PersonSummary, 0, len(rows))
	for _, row := range rows {
		id, err := uuidFromPG(row.ID)
		if err != nil {
			return nil, fmt.Errorf("decode person id: %w", err)
		}
		roles := make([]auth.Role, 0, len(row.Roles))
		for _, r := range row.Roles {
			roles = append(roles, auth.Role(r))
		}
		out = append(out, PersonSummary{
			ID:               id,
			Name:             row.Name,
			Email:            row.Email,
			Phone:            row.Phone,
			AccountStatus:    row.AccountStatus,
			Roles:            roles,
			GoogleLinked:     row.GoogleLinked,
			EnrollmentNumber: row.EnrollmentNumber,
			EmployeeID:       row.EmployeeID,
			CreatedAt:        row.CreatedAt.Time.UTC(),
		})
	}
	return out, nil
}

// GetPersonDashboard returns the uniform read-only dashboard for targetID.
// SessionActivity is populated strictly when viewerID == targetID and left nil otherwise.
func (s *Service) GetPersonDashboard(ctx context.Context, viewerID, targetID, currentSessionID uuid.UUID) (PersonDashboard, error) {
	details, roles, err := s.loadPersonDetails(ctx, s.queries, targetID)
	if err != nil {
		return PersonDashboard{}, err
	}
	academicGroups, specialGroups, err := s.loadPersonGroups(ctx, targetID)
	if err != nil {
		return PersonDashboard{}, err
	}

	dash := PersonDashboard{
		PersonSummary: PersonSummary{
			ID:               targetID,
			Name:             details.Name,
			Email:            details.Email,
			Phone:            details.Phone,
			AccountStatus:    details.AccountStatus,
			Roles:            roles,
			GoogleLinked:     details.GoogleLinked,
			EnrollmentNumber: details.EnrollmentNumber,
			EmployeeID:       details.EmployeeID,
			CreatedAt:        details.CreatedAt.Time.UTC(),
		},
		AcademicGroupCount: len(academicGroups),
		SpecialGroupCount:  len(specialGroups),
		AcademicGroups:     academicGroups,
		SpecialGroups:      specialGroups,
	}

	if viewerID == targetID {
		activity, err := s.loadSessionActivity(ctx, targetID, currentSessionID)
		if err != nil {
			return PersonDashboard{}, err
		}
		dash.SessionActivity = &activity
	}

	return dash, nil
}

// GetMe returns the authenticated caller's profile, active_role, auth capabilities, and dashboard.
func (s *Service) GetMe(ctx context.Context, session auth.SessionPrincipal) (CurrentPerson, error) {
	details, roles, err := s.loadPersonDetails(ctx, s.queries, session.PersonID)
	if err != nil {
		return CurrentPerson{}, err
	}
	academicGroups, specialGroups, err := s.loadPersonGroups(ctx, session.PersonID)
	if err != nil {
		return CurrentPerson{}, err
	}
	activity, err := s.loadSessionActivity(ctx, session.PersonID, session.SessionID)
	if err != nil {
		return CurrentPerson{}, err
	}

	return CurrentPerson{
		PersonDashboard: PersonDashboard{
			PersonSummary: PersonSummary{
				ID:               session.PersonID,
				Name:             details.Name,
				Email:            details.Email,
				Phone:            details.Phone,
				AccountStatus:    details.AccountStatus,
				Roles:            roles,
				GoogleLinked:     details.GoogleLinked,
				EnrollmentNumber: details.EnrollmentNumber,
				EmployeeID:       details.EmployeeID,
				CreatedAt:        details.CreatedAt.Time.UTC(),
			},
			AcademicGroupCount: len(academicGroups),
			SpecialGroupCount:  len(specialGroups),
			AcademicGroups:     academicGroups,
			SpecialGroups:      specialGroups,
			SessionActivity:    &activity,
		},
		ActiveRole:   session.ActiveRole,
		HasPassword:  details.HasPassword,
		GoogleLinked: details.GoogleLinked,
	}, nil
}

// CreatePerson creates a new ACTIVE Person with optional affiliations and granted roles.
func (s *Service) CreatePerson(ctx context.Context, actorRole auth.Role, input CreatePersonInput) (PersonSummary, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return PersonSummary{}, badRequestError(ErrCodeInvalidInput, "Name is required")
	}
	email, err := normalizeEmail(input.Email)
	if err != nil {
		return PersonSummary{}, err
	}
	roles, err := normalizeRoles(input.Roles)
	if err != nil {
		return PersonSummary{}, err
	}

	if actorRole == auth.RoleManagement {
		for _, r := range roles {
			if isElevatedRole(r) {
				return PersonSummary{}, forbiddenError("MANAGEMENT cannot assign ADMIN or MANAGEMENT roles")
			}
		}
	}

	enrollment := trimOptionalString(input.EnrollmentNumber)
	employeeID := trimOptionalString(input.EmployeeID)
	phone := trimOptionalString(input.Phone)

	for _, r := range roles {
		if r == auth.RoleStudent && enrollment == nil {
			return PersonSummary{}, badRequestError(ErrCodeAffiliationRequired, "Enrollment number is required for STUDENT role")
		}
		if (r == auth.RoleFaculty || r == auth.RoleGuestInstructor) && employeeID == nil {
			return PersonSummary{}, badRequestError(ErrCodeAffiliationRequired, "Employee ID is required for FACULTY or GUEST_INSTRUCTOR role")
		}
	}

	var created PersonSummary
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		row, insertErr := qtx.CreatePersonRecord(ctx, db.CreatePersonRecordParams{
			Name:  name,
			Email: email,
			Phone: phone,
		})
		if insertErr != nil {
			return mapPGConflict(insertErr)
		}

		if enrollment != nil {
			if affErr := qtx.InsertStudentAffiliation(ctx, db.InsertStudentAffiliationParams{
				PersonID:         row.ID,
				EnrollmentNumber: *enrollment,
			}); affErr != nil {
				return mapPGConflict(affErr)
			}
		}

		if employeeID != nil {
			if affErr := qtx.InsertEmployeeAffiliation(ctx, db.InsertEmployeeAffiliationParams{
				PersonID:   row.ID,
				EmployeeID: *employeeID,
			}); affErr != nil {
				return mapPGConflict(affErr)
			}
		}

		for _, r := range roles {
			if roleErr := qtx.GrantPersonRole(ctx, db.GrantPersonRoleParams{
				PersonID: row.ID,
				Role:     string(r),
			}); roleErr != nil {
				return fmt.Errorf("grant person role %s: %w", r, roleErr)
			}
		}

		personID, idErr := uuidFromPG(row.ID)
		if idErr != nil {
			return fmt.Errorf("decode created person id: %w", idErr)
		}

		summary, loadErr := s.loadPersonSummary(ctx, qtx, personID)
		if loadErr != nil {
			return loadErr
		}
		created = summary
		return nil
	})
	if err != nil {
		return PersonSummary{}, err
	}
	return created, nil
}

// DeactivatePerson marks targetID as DEACTIVATED and revokes all active sessions atomically.
func (s *Service) DeactivatePerson(ctx context.Context, actorID uuid.UUID, actorRole auth.Role, targetID uuid.UUID) (PersonSummary, error) {
	if actorID == targetID {
		return PersonSummary{}, forbiddenError("Cannot deactivate your own account")
	}

	var updated PersonSummary
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if _, err := qtx.GetPersonByIDForUpdate(ctx, pgUUID(targetID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Person not found")
			}
			return fmt.Errorf("lock person: %w", err)
		}

		existingRoles, err := qtx.ListPersonRoles(ctx, pgUUID(targetID))
		if err != nil {
			return fmt.Errorf("list person roles: %w", err)
		}
		if actorRole == auth.RoleManagement && hasElevatedRole(existingRoles) {
			return forbiddenError("MANAGEMENT cannot deactivate ADMIN or MANAGEMENT accounts")
		}

		if err := qtx.DeactivatePersonRecord(ctx, pgUUID(targetID)); err != nil {
			return fmt.Errorf("deactivate person: %w", err)
		}
		if err := qtx.RevokeAllActiveSessionsForPerson(ctx, pgUUID(targetID)); err != nil {
			return fmt.Errorf("revoke active sessions: %w", err)
		}

		summary, err := s.loadPersonSummary(ctx, qtx, targetID)
		if err != nil {
			return err
		}
		updated = summary
		return nil
	})
	if err != nil {
		return PersonSummary{}, err
	}
	return updated, nil
}

// AddRole grants input.Role to targetID, creating required student/employee affiliations if absent.
func (s *Service) AddRole(ctx context.Context, actorRole auth.Role, targetID uuid.UUID, input AddRoleInput) (PersonSummary, error) {
	if !input.Role.Valid() {
		return PersonSummary{}, badRequestError(ErrCodeInvalidInput, "Invalid role")
	}
	if actorRole == auth.RoleManagement && isElevatedRole(input.Role) {
		return PersonSummary{}, forbiddenError("MANAGEMENT cannot assign ADMIN or MANAGEMENT roles")
	}

	enrollment := trimOptionalString(input.EnrollmentNumber)
	employeeID := trimOptionalString(input.EmployeeID)

	var updated PersonSummary
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if _, err := qtx.GetPersonByIDForUpdate(ctx, pgUUID(targetID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Person not found")
			}
			return fmt.Errorf("lock person: %w", err)
		}

		existingRoles, err := qtx.ListPersonRoles(ctx, pgUUID(targetID))
		if err != nil {
			return fmt.Errorf("list person roles: %w", err)
		}
		if actorRole == auth.RoleManagement && hasElevatedRole(existingRoles) {
			return forbiddenError("MANAGEMENT cannot modify ADMIN or MANAGEMENT accounts")
		}

		if input.Role == auth.RoleStudent {
			if _, affErr := qtx.GetStudentAffiliationByPersonID(ctx, pgUUID(targetID)); errors.Is(affErr, pgx.ErrNoRows) {
				if enrollment == nil {
					return badRequestError(ErrCodeAffiliationRequired, "Enrollment number is required for STUDENT role")
				}
				if insErr := qtx.InsertStudentAffiliation(ctx, db.InsertStudentAffiliationParams{
					PersonID:         pgUUID(targetID),
					EnrollmentNumber: *enrollment,
				}); insErr != nil {
					return mapPGConflict(insErr)
				}
			} else if affErr != nil {
				return fmt.Errorf("lookup student affiliation: %w", affErr)
			}
		}

		if input.Role == auth.RoleFaculty || input.Role == auth.RoleGuestInstructor {
			if _, affErr := qtx.GetEmployeeAffiliationByPersonID(ctx, pgUUID(targetID)); errors.Is(affErr, pgx.ErrNoRows) {
				if employeeID == nil {
					return badRequestError(ErrCodeAffiliationRequired, "Employee ID is required for FACULTY or GUEST_INSTRUCTOR role")
				}
				if insErr := qtx.InsertEmployeeAffiliation(ctx, db.InsertEmployeeAffiliationParams{
					PersonID:   pgUUID(targetID),
					EmployeeID: *employeeID,
				}); insErr != nil {
					return mapPGConflict(insErr)
				}
			} else if affErr != nil {
				return fmt.Errorf("lookup employee affiliation: %w", affErr)
			}
		}

		if err := qtx.GrantPersonRole(ctx, db.GrantPersonRoleParams{
			PersonID: pgUUID(targetID),
			Role:     string(input.Role),
		}); err != nil {
			return fmt.Errorf("grant role: %w", err)
		}

		summary, err := s.loadPersonSummary(ctx, qtx, targetID)
		if err != nil {
			return err
		}
		updated = summary
		return nil
	})
	if err != nil {
		return PersonSummary{}, err
	}
	return updated, nil
}

// RemoveRole revokes role from targetID and immediately revokes any active session using that role.
func (s *Service) RemoveRole(ctx context.Context, actorRole auth.Role, targetID uuid.UUID, role auth.Role) (PersonSummary, error) {
	if !role.Valid() {
		return PersonSummary{}, badRequestError(ErrCodeInvalidInput, "Invalid role")
	}
	if actorRole == auth.RoleManagement && isElevatedRole(role) {
		return PersonSummary{}, forbiddenError("MANAGEMENT cannot revoke ADMIN or MANAGEMENT roles")
	}

	var updated PersonSummary
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if _, err := qtx.GetPersonByIDForUpdate(ctx, pgUUID(targetID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Person not found")
			}
			return fmt.Errorf("lock person: %w", err)
		}

		existingRoles, err := qtx.ListPersonRoles(ctx, pgUUID(targetID))
		if err != nil {
			return fmt.Errorf("list person roles: %w", err)
		}
		if actorRole == auth.RoleManagement && hasElevatedRole(existingRoles) {
			return forbiddenError("MANAGEMENT cannot modify ADMIN or MANAGEMENT accounts")
		}

		if err := qtx.RevokePersonRole(ctx, db.RevokePersonRoleParams{
			PersonID: pgUUID(targetID),
			Role:     string(role),
		}); err != nil {
			return fmt.Errorf("revoke person role: %w", err)
		}

		if err := qtx.RevokeActiveSessionsByPersonAndRole(ctx, db.RevokeActiveSessionsByPersonAndRoleParams{
			PersonID:   pgUUID(targetID),
			ActiveRole: string(role),
		}); err != nil {
			return fmt.Errorf("revoke active sessions for role: %w", err)
		}

		summary, err := s.loadPersonSummary(ctx, qtx, targetID)
		if err != nil {
			return err
		}
		updated = summary
		return nil
	})
	if err != nil {
		return PersonSummary{}, err
	}
	return updated, nil
}

// UnlinkGoogle clears google_sub for targetID so a new Google identity can be linked on next SSO login.
func (s *Service) UnlinkGoogle(ctx context.Context, targetID uuid.UUID) (PersonSummary, error) {
	var updated PersonSummary
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if _, err := qtx.UnlinkPersonGoogleSub(ctx, pgUUID(targetID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Person not found")
			}
			return fmt.Errorf("unlink google_sub: %w", err)
		}

		summary, err := s.loadPersonSummary(ctx, qtx, targetID)
		if err != nil {
			return err
		}
		updated = summary
		return nil
	})
	if err != nil {
		return PersonSummary{}, err
	}
	return updated, nil
}

func (s *Service) loadPersonDetails(ctx context.Context, q *db.Queries, personID uuid.UUID) (db.GetPersonDetailsByIDRow, []auth.Role, error) {
	details, err := q.GetPersonDetailsByID(ctx, pgUUID(personID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.GetPersonDetailsByIDRow{}, nil, notFoundError("Person not found")
		}
		return db.GetPersonDetailsByIDRow{}, nil, fmt.Errorf("get person details: %w", err)
	}

	rawRoles, err := q.ListPersonRoles(ctx, pgUUID(personID))
	if err != nil {
		return db.GetPersonDetailsByIDRow{}, nil, fmt.Errorf("list person roles: %w", err)
	}
	roles := make([]auth.Role, 0, len(rawRoles))
	for _, r := range rawRoles {
		roles = append(roles, auth.Role(r))
	}
	return details, roles, nil
}

func (s *Service) loadPersonSummary(ctx context.Context, q *db.Queries, personID uuid.UUID) (PersonSummary, error) {
	details, roles, err := s.loadPersonDetails(ctx, q, personID)
	if err != nil {
		return PersonSummary{}, err
	}
	return PersonSummary{
		ID:               personID,
		Name:             details.Name,
		Email:            details.Email,
		Phone:            details.Phone,
		AccountStatus:    details.AccountStatus,
		Roles:            roles,
		GoogleLinked:     details.GoogleLinked,
		EnrollmentNumber: details.EnrollmentNumber,
		EmployeeID:       details.EmployeeID,
		CreatedAt:        details.CreatedAt.Time.UTC(),
	}, nil
}

func (s *Service) loadPersonGroups(ctx context.Context, personID uuid.UUID) ([]AcademicGroupSummary, []SpecialGroupSummary, error) {
	agRows, err := s.queries.ListPersonDashboardAcademicGroups(ctx, db.ListPersonDashboardAcademicGroupsParams{
		InstitutionTz: s.loc.String(),
		PersonID:      pgUUID(personID),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list person academic groups: %w", err)
	}

	var levels []academic.HierarchyLevel
	if len(agRows) > 0 {
		lvlRows, lvlErr := s.queries.ListAcademicHierarchyLevels(ctx)
		if lvlErr != nil {
			return nil, nil, fmt.Errorf("list academic hierarchy levels: %w", lvlErr)
		}
		levels = make([]academic.HierarchyLevel, 0, len(lvlRows))
		for _, lr := range lvlRows {
			levels = append(levels, academic.HierarchyLevel{
				Position:   int(lr.Position),
				Key:        lr.Key,
				Label:      lr.Label,
				IsRequired: lr.IsRequired,
			})
		}
	}

	academicGroups := make([]AcademicGroupSummary, 0, len(agRows))
	for _, row := range agRows {
		id, idErr := uuidFromPG(row.ID)
		if idErr != nil {
			return nil, nil, fmt.Errorf("decode academic group id: %w", idErr)
		}
		var tiers map[string]*string
		if len(row.Tiers) > 0 {
			if decErr := json.Unmarshal(row.Tiers, &tiers); decErr != nil {
				return nil, nil, fmt.Errorf("decode academic group tiers: %w", decErr)
			}
		}
		label := academic.FormatGroupLabel(levels, tiers)
		if label == "" {
			label = row.CanonicalKey
		}
		var membershipStartedAt *time.Time
		var membershipEndedAt *time.Time
		var membershipIsActive *bool
		if row.MembershipStartedAt.Valid {
			t := row.MembershipStartedAt.Time.UTC()
			membershipStartedAt = &t
			if row.MembershipEndedAt.Valid {
				e := row.MembershipEndedAt.Time.UTC()
				membershipEndedAt = &e
			}
			active := row.MembershipIsActive
			membershipIsActive = &active
		}
		academicGroups = append(academicGroups, AcademicGroupSummary{
			ID:                  id,
			AnchorID:            row.AnchorID,
			Label:               label,
			LifecycleState:      row.LifecycleState,
			MembershipStartedAt: membershipStartedAt,
			MembershipEndedAt:   membershipEndedAt,
			MembershipIsActive:  membershipIsActive,
		})
	}

	sgRows, err := s.queries.ListPersonDashboardSpecialGroups(ctx, db.ListPersonDashboardSpecialGroupsParams{
		InstitutionTz: s.loc.String(),
		PersonID:      pgUUID(personID),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list person special groups: %w", err)
	}
	specialGroups := make([]SpecialGroupSummary, 0, len(sgRows))
	for _, row := range sgRows {
		id, idErr := uuidFromPG(row.ID)
		if idErr != nil {
			return nil, nil, fmt.Errorf("decode special group id: %w", idErr)
		}
		specialGroups = append(specialGroups, SpecialGroupSummary{
			ID:             id,
			AnchorID:       row.AnchorID,
			Name:           row.Name,
			LifecycleState: row.LifecycleState,
		})
	}

	return academicGroups, specialGroups, nil
}

func (s *Service) loadSessionActivity(ctx context.Context, personID, currentSessionID uuid.UUID) ([]SessionActivityItem, error) {
	rows, err := s.queries.ListPersonSessions(ctx, pgUUID(personID))
	if err != nil {
		return nil, fmt.Errorf("list person sessions: %w", err)
	}
	items := make([]SessionActivityItem, 0, len(rows))
	for _, row := range rows {
		id, err := uuidFromPG(row.ID)
		if err != nil {
			return nil, fmt.Errorf("decode session id: %w", err)
		}
		items = append(items, SessionActivityItem{
			ID:            id,
			ActiveRole:    auth.Role(row.ActiveRole),
			CreatedAt:     row.CreatedAt.Time.UTC(),
			LastSeenAt:    row.LastSeenAt.Time.UTC(),
			IdleExpiresAt: row.IdleExpiresAt.Time.UTC(),
			RevokedAt:     nullableUTC(row.RevokedAt),
			IsCurrent:     currentSessionID != uuid.Nil && id == currentSessionID,
		})
	}
	return items, nil
}

func normalizeEmail(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", badRequestError(ErrCodeInvalidInput, "Email is required")
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed || !strings.Contains(addr.Address, "@") {
		return "", badRequestError(ErrCodeInvalidInput, "Invalid email address")
	}
	return strings.ToLower(trimmed), nil
}

func normalizeRoles(roles []auth.Role) ([]auth.Role, error) {
	if len(roles) == 0 {
		return nil, badRequestError(ErrCodeInvalidInput, "At least one role is required")
	}
	seen := make(map[auth.Role]struct{}, len(roles))
	unique := make([]auth.Role, 0, len(roles))
	for _, r := range roles {
		if !r.Valid() {
			return nil, badRequestError(ErrCodeInvalidInput, fmt.Sprintf("Invalid role %q", r))
		}
		if _, ok := seen[r]; ok {
			continue
		}
		seen[r] = struct{}{}
		unique = append(unique, r)
	}
	return unique, nil
}

func trimOptionalString(v *string) *string {
	if v == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*v)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func isElevatedRole(r auth.Role) bool {
	return r == auth.RoleAdmin || r == auth.RoleManagement
}

func hasElevatedRole(roles []string) bool {
	for _, r := range roles {
		if isElevatedRole(auth.Role(r)) {
			return true
		}
	}
	return false
}

func escapeLikePattern(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(s) + "%"
}

func mapPGConflict(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "uq_persons_email_lower":
			return conflictError(ErrCodeEmailAlreadyExists, "A person with this email already exists")
		case "uq_student_enrollment_lower":
			return conflictError(ErrCodeEnrollmentAlreadyExists, "A student with this enrollment number already exists")
		case "uq_employee_id_lower":
			return conflictError(ErrCodeEmployeeIDAlreadyExists, "An employee with this ID already exists")
		default:
			return conflictError("CONFLICT", "Record already exists")
		}
	}
	return fmt.Errorf("database write failed: %w", err)
}

func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func uuidFromPG(id pgtype.UUID) (uuid.UUID, error) {
	if !id.Valid {
		return uuid.Nil, errors.New("null uuid")
	}
	return uuid.UUID(id.Bytes), nil
}
