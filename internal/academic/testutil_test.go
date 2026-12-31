package academic_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/pgutil"
)

func seedHierarchy(t *testing.T, svc *academic.Service) {
	t.Helper()
	ctx := context.Background()
	_, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "degree", Label: "Degree", IsRequired: true},
		{Position: 3, Key: "branch", Label: "Branch", IsRequired: true},
		{Position: 4, Key: "specialization", Label: "Specialization", IsRequired: false},
		{Position: 5, Key: "batch", Label: "Batch", IsRequired: true},
		{Position: 6, Key: "semester", Label: "Semester", IsRequired: true},
	})
	if err != nil {
		t.Fatalf("seedHierarchy failed: %v", err)
	}
}

func seedPerson(t *testing.T, pSvc *person.Service, name, email string, role auth.Role, affil string) person.PersonSummary {
	t.Helper()
	in := person.CreatePersonInput{
		Name:  name,
		Email: email,
		Roles: []auth.Role{role},
	}
	switch role {
	case auth.RoleStudent:
		in.EnrollmentNumber = &affil
	case auth.RoleFaculty, auth.RoleGuestInstructor:
		in.EmployeeID = &affil
	case auth.RoleAdmin, auth.RoleManagement:
	}
	created, err := pSvc.CreatePerson(context.Background(), auth.RoleAdmin, in)
	if err != nil {
		t.Fatalf("seedPerson %s failed: %v", email, err)
	}
	return created
}

func adminPrincipal(id uuid.UUID) auth.SessionPrincipal {
	return auth.SessionPrincipal{
		PersonID:   id,
		ActiveRole: auth.RoleAdmin,
	}
}

func testInsertOverlappingMembership(ctx context.Context, pool *pgxpool.Pool, studentID, groupID uuid.UUID, overlapStart time.Time) error {
	_, err := pool.Exec(
		ctx,
		`INSERT INTO academic_group_memberships (academic_group_id, student_id, started_at, ended_at) VALUES ($1, $2, $3, $4)`,
		groupID, studentID, overlapStart, overlapStart.Add(2*time.Hour),
	)
	if err == nil {
		return errors.New("expected PG 23P01 exclusion error, insert succeeded")
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != pgutil.ErrCodeExclusionViolation {
		return fmt.Errorf("expected PG 23P01 exclusion_violation, got %w", err)
	}
	return nil
}
