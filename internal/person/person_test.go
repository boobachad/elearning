package person_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/api/idtoken"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
)

//go:fix inline

func TestBootstrapAdminIdempotencyAndValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)

	if _, err := person.BootstrapAdmin(ctx, pool, "", "admin@example.edu"); err == nil {
		t.Fatalf("expected error for empty admin name")
	}
	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "not-an-email"); err == nil {
		t.Fatalf("expected error for invalid admin email")
	}

	first, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "Admin@Example.EDU")
	if err != nil {
		t.Fatalf("first BootstrapAdmin failed: %v", err)
	}
	if first.AccountStatus != "ACTIVE" || len(first.Roles) != 1 || first.Roles[0] != auth.RoleAdmin {
		t.Fatalf("unexpected bootstrapped admin: %+v", first)
	}

	// Deactivate, then re-run BootstrapAdmin to verify idempotent upsert reactivates and preserves ID.
	if _, err := pool.Exec(ctx, `UPDATE persons SET account_status = 'DEACTIVATED' WHERE id = $1`, first.ID); err != nil {
		t.Fatalf("deactivate admin: %v", err)
	}
	second, err := person.BootstrapAdmin(ctx, pool, "Root Admin Renamed", "admin@example.edu")
	if err != nil {
		t.Fatalf("second BootstrapAdmin failed: %v", err)
	}
	if second.ID != first.ID || second.AccountStatus != "ACTIVE" || second.Name != "Root Admin Renamed" {
		t.Fatalf("expected idempotent update of same admin, got %+v", second)
	}

	_, err = person.BootstrapAdminWithPassword(ctx, pool, "Root Admin Renamed", "admin@example.edu", "too-short")
	if aErr, ok := auth.AsError(err); !ok || aErr.Code != auth.ErrCodeWeakPassword {
		t.Fatalf("expected WEAK_PASSWORD rejection, got %v", err)
	}
	if _, err := person.BootstrapAdminWithPassword(ctx, pool, "Root Admin Renamed", "admin@example.edu", "correct-horse-battery"); err != nil {
		t.Fatalf("BootstrapAdminWithPassword failed: %v", err)
	}

	var storedHash *string
	if err := pool.QueryRow(ctx, `SELECT password_hash FROM persons WHERE id = $1`, first.ID).Scan(&storedHash); err != nil {
		t.Fatalf("query stored password_hash: %v", err)
	}
	if storedHash == nil {
		t.Fatalf("expected persisted password_hash after BootstrapAdminWithPassword")
	}
	matched, verifyErr := auth.VerifyPassword("correct-horse-battery", *storedHash)
	if verifyErr != nil || !matched {
		t.Fatalf("expected persisted Argon2id hash to verify, matched=%v err=%v", matched, verifyErr)
	}

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin Preserved", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin empty password follow-up failed: %v", err)
	}
	var preservedHash *string
	if err := pool.QueryRow(ctx, `SELECT password_hash FROM persons WHERE id = $1`, first.ID).Scan(&preservedHash); err != nil {
		t.Fatalf("query preserved password_hash: %v", err)
	}
	if preservedHash == nil || *preservedHash != *storedHash {
		t.Fatalf("expected BootstrapAdmin with empty password to preserve existing password_hash")
	}
}

func TestPersonCreateDirectoryDashboardAndVerticalGuards(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)

	svc, svcErr1 := person.NewService(pool, time.UTC)
	if svcErr1 != nil {
		panic(svcErr1)
	}

	// MANAGEMENT cannot create ADMIN or MANAGEMENT accounts.
	_, err := svc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:  "Unauthorized Admin",
		Email: "unauth-admin@example.edu",
		Roles: []auth.Role{auth.RoleAdmin},
	})
	if pErr, ok := person.AsError(err); !ok || pErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 FORBIDDEN when MANAGEMENT creates ADMIN, got %v", err)
	}

	// STUDENT role requires enrollment_number; FACULTY requires employee_id.
	_, err = svc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:  "Missing Enrollment",
		Email: "miss-enr@example.edu",
		Roles: []auth.Role{auth.RoleStudent},
	})
	if pErr, ok := person.AsError(err); !ok || pErr.Status != http.StatusBadRequest || pErr.Code != person.ErrCodeAffiliationRequired {
		t.Fatalf("expected 400 AFFILIATION_REQUIRED for student, got %v", err)
	}

	_, err = svc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:  "Missing Employee",
		Email: "miss-emp@example.edu",
		Roles: []auth.Role{auth.RoleFaculty},
	})
	if pErr, ok := person.AsError(err); !ok || pErr.Status != http.StatusBadRequest || pErr.Code != person.ErrCodeAffiliationRequired {
		t.Fatalf("expected 400 AFFILIATION_REQUIRED for faculty, got %v", err)
	}

	// ADMIN creates a MANAGEMENT account, a STUDENT, and a dual-role STUDENT+GUEST_INSTRUCTOR.
	mgmt, err := svc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name:       "Manager One",
		Email:      "manager@example.edu",
		Roles:      []auth.Role{auth.RoleManagement},
		EmployeeID: new("EMP-MGR-1"),
	})
	if err != nil {
		t.Fatalf("create management: %v", err)
	}

	student, err := svc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:             "Student One",
		Email:            "student@example.edu",
		Roles:            []auth.Role{auth.RoleStudent},
		EnrollmentNumber: new("ENR-001"),
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}

	// Case-insensitive duplicate email and enrollment_number return 409.
	_, err = svc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:             "Dup Email",
		Email:            "STUDENT@EXAMPLE.EDU",
		Roles:            []auth.Role{auth.RoleStudent},
		EnrollmentNumber: new("ENR-002"),
	})
	if pErr, ok := person.AsError(err); !ok || pErr.Status != http.StatusConflict || pErr.Code != person.ErrCodeEmailAlreadyExists {
		t.Fatalf("expected 409 EMAIL_ALREADY_EXISTS, got %v", err)
	}

	_, err = svc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:             "Dup Enrollment",
		Email:            "student2@example.edu",
		Roles:            []auth.Role{auth.RoleStudent},
		EnrollmentNumber: new("enr-001"),
	})
	if pErr, ok := person.AsError(err); !ok || pErr.Status != http.StatusConflict || pErr.Code != person.ErrCodeEnrollmentAlreadyExists {
		t.Fatalf("expected 409 ENROLLMENT_NUMBER_ALREADY_EXISTS, got %v", err)
	}

	// Directory lists all persons with search and status filters.
	all, err := svc.ListPeople(ctx, "", "")
	if err != nil || len(all) != 2 {
		t.Fatalf("expected 2 people in directory, got %d err=%v", len(all), err)
	}
	filtered, err := svc.ListPeople(ctx, "enr-001", "ACTIVE")
	if err != nil || len(filtered) != 1 || filtered[0].ID != student.ID {
		t.Fatalf("expected filtered student match, got %+v err=%v", filtered, err)
	}

	// Sign student in via auth.Service to generate a session_activity row.
	authSvc := auth.NewService(pool, auth.Config{
		GoogleClientID: "test-client-id",
		SessionIdleTTL: 14 * 24 * time.Hour,
		SessionMaxTTL:  30 * 24 * time.Hour,
	})
	authSvc.ValidateIDToken = func(_ context.Context, _ string, _ string) (*idtoken.Payload, error) {
		return &idtoken.Payload{
			Subject: "sub-student-1",
			Claims: map[string]any{
				"email":          "student@example.edu",
				"email_verified": true,
			},
		}, nil
	}
	issued, err := authSvc.AuthenticateGoogle(ctx, "tok", "c1", "c1", false)
	if err != nil {
		t.Fatalf("authenticate student: %v", err)
	}

	// Owner sees session_activity populated.
	ownerDash, err := svc.GetPersonDashboard(ctx, student.ID, student.ID, issued.Principal.SessionID)
	if err != nil {
		t.Fatalf("owner dashboard: %v", err)
	}
	if ownerDash.SessionActivity == nil || len(*ownerDash.SessionActivity) != 1 || !(*ownerDash.SessionActivity)[0].IsCurrent {
		t.Fatalf("expected 1 current session_activity for owner, got %+v", ownerDash.SessionActivity)
	}

	// Non-owner (even ADMIN/MANAGEMENT) gets SessionActivity == nil (omitted from JSON).
	nonOwnerDash, err := svc.GetPersonDashboard(ctx, mgmt.ID, student.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("non-owner dashboard: %v", err)
	}
	if nonOwnerDash.SessionActivity != nil {
		t.Fatalf("expected nil session_activity for non-owner, got %+v", nonOwnerDash.SessionActivity)
	}
}

func TestRolesDeactivateAndGoogleUnlinkRevocation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)

	svc, svcErr2 := person.NewService(pool, time.UTC)
	if svcErr2 != nil {
		panic(svcErr2)
	}
	admin, err := person.BootstrapAdmin(ctx, pool, "Admin", "admin@example.edu")
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	mgmt, err := svc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name:       "Manager",
		Email:      "mgr@example.edu",
		Roles:      []auth.Role{auth.RoleManagement},
		EmployeeID: new("EMP-M1"),
	})
	if err != nil {
		t.Fatalf("create mgmt: %v", err)
	}
	instructor, err := svc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:       "Instructor",
		Email:      "inst@example.edu",
		Roles:      []auth.Role{auth.RoleFaculty},
		EmployeeID: new("EMP-I1"),
	})
	if err != nil {
		t.Fatalf("create instructor: %v", err)
	}

	// Self-deactivation is forbidden even for ADMIN.
	if _, err := svc.DeactivatePerson(ctx, admin.ID, auth.RoleAdmin, admin.ID); err == nil {
		t.Fatalf("expected ADMIN self-deactivation to fail 403")
	}

	// MANAGEMENT cannot deactivate ADMIN or MANAGEMENT or mutate their roles.
	if _, err := svc.DeactivatePerson(ctx, mgmt.ID, auth.RoleManagement, admin.ID); err == nil {
		t.Fatalf("expected MANAGEMENT deactivate ADMIN to fail 403")
	}
	if _, err := svc.DeactivatePerson(ctx, mgmt.ID, auth.RoleManagement, mgmt.ID); err == nil {
		t.Fatalf("expected MANAGEMENT deactivate MANAGEMENT to fail 403")
	}
	if _, err := svc.AddRole(ctx, auth.RoleManagement, instructor.ID, person.AddRoleInput{Role: auth.RoleManagement}); err == nil {
		t.Fatalf("expected MANAGEMENT granting MANAGEMENT role to fail 403")
	}

	// Add STUDENT role requires enrollment_number when no student_affiliation exists yet.
	if _, err := svc.AddRole(ctx, auth.RoleManagement, instructor.ID, person.AddRoleInput{Role: auth.RoleStudent}); err == nil {
		t.Fatalf("expected AFFILIATION_REQUIRED when adding STUDENT without enrollment_number")
	}
	updated, err := svc.AddRole(ctx, auth.RoleManagement, instructor.ID, person.AddRoleInput{
		Role:             auth.RoleStudent,
		EnrollmentNumber: new("ENR-INST-1"),
	})
	if err != nil || len(updated.Roles) != 2 {
		t.Fatalf("expected FACULTY + STUDENT roles, got %+v err=%v", updated, err)
	}

	// Authenticate instructor (active_role = FACULTY > STUDENT) and bind google_sub.
	authSvc := auth.NewService(pool, auth.Config{GoogleClientID: "test-client-id"})
	authSvc.ValidateIDToken = func(_ context.Context, _ string, _ string) (*idtoken.Payload, error) {
		return &idtoken.Payload{
			Subject: "sub-inst",
			Claims: map[string]any{
				"email":          "inst@example.edu",
				"email_verified": true,
			},
		}, nil
	}
	issued, err := authSvc.AuthenticateGoogle(ctx, "tok", "c1", "c1", false)
	if err != nil {
		t.Fatalf("google login: %v", err)
	}
	if issued.Principal.ActiveRole != auth.RoleFaculty {
		t.Fatalf("expected FACULTY active_role, got %s", issued.Principal.ActiveRole)
	}

	// Removing FACULTY revokes active session immediately.
	if _, err := svc.RemoveRole(ctx, auth.RoleManagement, instructor.ID, auth.RoleFaculty); err != nil {
		t.Fatalf("RemoveRole FACULTY failed: %v", err)
	}
	if _, err := authSvc.ValidateSession(ctx, issued.SessionToken); err == nil {
		t.Fatalf("expected session to be immediately revoked when active_role FACULTY removed")
	}

	// UnlinkGoogle clears google_sub so a different google_sub can bind on next login, and sets GoogleLinked=false.
	unlinked, err := svc.UnlinkGoogle(ctx, instructor.ID)
	if err != nil {
		t.Fatalf("UnlinkGoogle failed: %v", err)
	}
	if unlinked.GoogleLinked {
		t.Fatalf("expected GoogleLinked=false after UnlinkGoogle")
	}
	var googleSub *string
	if err := pool.QueryRow(ctx, `SELECT google_sub FROM persons WHERE id = $1`, instructor.ID).Scan(&googleSub); err != nil {
		t.Fatalf("query google_sub: %v", err)
	}
	if googleSub != nil {
		t.Fatalf("expected google_sub to be NULL after unlink, got %v", *googleSub)
	}

	// Re-login with new sub works, then DeactivatePerson revokes session immediately.
	authSvc.ValidateIDToken = func(_ context.Context, _ string, _ string) (*idtoken.Payload, error) {
		return &idtoken.Payload{
			Subject: "sub-inst-new",
			Claims: map[string]any{
				"email":          "inst@example.edu",
				"email_verified": true,
			},
		}, nil
	}
	issued2, err := authSvc.AuthenticateGoogle(ctx, "tok2", "c1", "c1", false)
	if err != nil {
		t.Fatalf("re-login after unlink failed: %v", err)
	}
	deactivated, err := svc.DeactivatePerson(ctx, mgmt.ID, auth.RoleManagement, instructor.ID)
	if err != nil || deactivated.AccountStatus != "DEACTIVATED" {
		t.Fatalf("DeactivatePerson failed: %+v err=%v", deactivated, err)
	}
	if _, err := authSvc.ValidateSession(ctx, issued2.SessionToken); err == nil {
		t.Fatalf("expected session to be immediately revoked on DeactivatePerson")
	}
}

func TestListPeopleRolePushdownAndValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc, svcErr3 := person.NewService(pool, time.UTC)
	if svcErr3 != nil {
		panic(svcErr3)
	}

	if _, err := svc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:       "Visiting Prof",
		Email:      "guest@example.edu",
		Roles:      []auth.Role{auth.RoleGuestInstructor},
		EmployeeID: new("EMP-G1"),
	}); err != nil {
		t.Fatalf("create guest: %v", err)
	}
	if _, err := svc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:             "Student One",
		Email:            "stu1@example.edu",
		Roles:            []auth.Role{auth.RoleStudent},
		EnrollmentNumber: new("ENR-S1"),
	}); err != nil {
		t.Fatalf("create student: %v", err)
	}

	guests, err := svc.ListPeopleWithRole(ctx, "", "ACTIVE", string(auth.RoleGuestInstructor))
	if err != nil || len(guests) != 1 || guests[0].Email != "guest@example.edu" {
		t.Fatalf("expected 1 GUEST_INSTRUCTOR, got %+v err=%v", guests, err)
	}

	if _, err := svc.ListPeopleWithRole(ctx, "", "ACTIVE", "NOT_A_ROLE"); err == nil {
		t.Fatalf("expected 400 error on invalid role filter")
	} else if pErr, ok := person.AsError(err); !ok || pErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 status, got %v", err)
	}
}

func TestPersonDashboardAcademicTimelineAndClosedSpecialGroups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	pSvc, svcErr4 := person.NewService(pool, time.UTC)
	if svcErr4 != nil {
		panic(svcErr4)
	}

	stu, err := pSvc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:             "Timeline Student",
		Email:            "timeline-stu@example.edu",
		Roles:            []auth.Role{auth.RoleStudent},
		EnrollmentNumber: new("ENR-TL-1"),
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}
	inst, err := pSvc.CreatePerson(ctx, auth.RoleManagement, person.CreatePersonInput{
		Name:       "Timeline Instructor",
		Email:      "timeline-inst@example.edu",
		Roles:      []auth.Role{auth.RoleGuestInstructor},
		EmployeeID: new("EMP-TL-1"),
	})
	if err != nil {
		t.Fatalf("create instructor: %v", err)
	}

	var lvlID, agHistID, agCurrID, sgOpenID, sgClosedID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO academic_hierarchy_levels (position, key, label, is_required, tier_role)
		VALUES (1, 'batch', 'Batch', true, 'INTAKE') RETURNING id
	`).Scan(&lvlID); err != nil {
		t.Fatalf("insert level: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO academic_groups (anchor_id, canonical_key, search_text, tiers, tiers_lower, effective_from)
		VALUES ('tl000001', 'batch=2025', '2025 tl000001', '{"batch":"2025"}', '{"batch":"2025"}', (now() AT TIME ZONE 'UTC')::date - 30)
		RETURNING id
	`).Scan(&agHistID); err != nil {
		t.Fatalf("insert agHist: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO academic_groups (anchor_id, canonical_key, search_text, tiers, tiers_lower, effective_from)
		VALUES ('tl000002', 'batch=2026', '2026 tl000002', '{"batch":"2026"}', '{"batch":"2026"}', (now() AT TIME ZONE 'UTC')::date - 30)
		RETURNING id
	`).Scan(&agCurrID); err != nil {
		t.Fatalf("insert agCurr: %v", err)
	}

	t1 := time.Now().UTC().Add(-72 * time.Hour).Truncate(time.Second)
	t2 := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second)
	if _, err := pool.Exec(ctx, `
		INSERT INTO academic_group_memberships (academic_group_id, student_id, started_at, ended_at)
		VALUES ($1, $3, $4, $5), ($2, $3, $5, NULL)
	`, agHistID, agCurrID, stu.ID, t1, t2); err != nil {
		t.Fatalf("insert memberships: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO academic_group_instructor_allocations (academic_group_id, instructor_id)
		VALUES ($1, $2)
	`, agCurrID, inst.ID); err != nil {
		t.Fatalf("insert allocation: %v", err)
	}

	if err := pool.QueryRow(ctx, `
		INSERT INTO special_groups (anchor_id, name, effective_from, closed_at)
		VALUES ('sg000001', 'Active Club', (now() AT TIME ZONE 'UTC')::date - 10, NULL) RETURNING id
	`).Scan(&sgOpenID); err != nil {
		t.Fatalf("insert open sg: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO special_groups (anchor_id, name, effective_from, closed_at)
		VALUES ('sg000002', 'Closed Now Club', (now() AT TIME ZONE 'UTC')::date - 10, now()) RETURNING id
	`).Scan(&sgClosedID); err != nil {
		t.Fatalf("insert closed sg: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO special_group_memberships (special_group_id, person_id)
		VALUES ($1, $3), ($2, $3)
	`, sgOpenID, sgClosedID, stu.ID); err != nil {
		t.Fatalf("insert sg memberships: %v", err)
	}

	stuDash, err := pSvc.GetPersonDashboard(ctx, stu.ID, stu.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("student dashboard: %v", err)
	}
	if len(stuDash.AcademicGroups) != 2 {
		t.Fatalf("expected 2 student academic groups, got %d", len(stuDash.AcademicGroups))
	}
	byID := map[uuid.UUID]person.AcademicGroupSummary{}
	for _, g := range stuDash.AcademicGroups {
		byID[g.ID] = g
	}
	hist := byID[agHistID]
	curr := byID[agCurrID]
	if hist.MembershipStartedAt == nil || hist.MembershipEndedAt == nil || hist.MembershipIsActive == nil || *hist.MembershipIsActive {
		t.Fatalf("expected ended membership timeline for hist group, got %+v", hist)
	}
	if curr.MembershipStartedAt == nil || curr.MembershipEndedAt != nil || curr.MembershipIsActive == nil || !*curr.MembershipIsActive {
		t.Fatalf("expected active membership timeline for curr group, got %+v", curr)
	}
	if stuDash.SpecialGroupCount != 1 || len(stuDash.SpecialGroups) != 1 || stuDash.SpecialGroups[0].ID != sgOpenID {
		t.Fatalf("expected closed_at special group excluded from dashboard, got count=%d groups=%+v", stuDash.SpecialGroupCount, stuDash.SpecialGroups)
	}

	instDash, err := pSvc.GetPersonDashboard(ctx, inst.ID, inst.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("instructor dashboard: %v", err)
	}
	if len(instDash.AcademicGroups) != 1 {
		t.Fatalf("expected 1 instructor academic group, got %d", len(instDash.AcademicGroups))
	}
	alloc := instDash.AcademicGroups[0]
	if alloc.MembershipStartedAt != nil || alloc.MembershipEndedAt != nil || alloc.MembershipIsActive != nil {
		t.Fatalf("expected nil membership timeline fields for pure instructor allocation, got %+v", alloc)
	}
}

func TestUpdatePersonGoogleUnlinkOnEmailChangeAndReactivate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc, svcErr5 := person.NewService(pool, time.UTC)
	if svcErr5 != nil {
		panic(svcErr5)
	}

	admin, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "upd-admin@example.edu")
	if err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	mgmt, err := svc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Mgmt", Email: "upd-mgmt@example.edu", Roles: []auth.Role{auth.RoleManagement},
	})
	if err != nil {
		t.Fatalf("create mgmt: %v", err)
	}
	enr1 := "ENR-U1"
	stu, err := svc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student One", Email: "upd-stu@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enr1,
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE persons SET google_sub = 'sub-upd-stu' WHERE id = $1`, stu.ID); err != nil {
		t.Fatalf("bind google_sub: %v", err)
	}

	// Hierarchy enforcement: MANAGEMENT cannot update ADMIN.
	if _, err := svc.UpdatePerson(ctx, auth.RoleManagement, admin.ID, person.UpdatePersonInput{
		Name: "Hijack Admin", Email: admin.Email,
	}); err == nil {
		t.Fatalf("expected MANAGEMENT updating ADMIN to fail")
	}

	// Same email preserves google_sub; changing email clears google_sub; updating affiliation persists.
	newEnr := "ENR-U2"
	sameEmail, err := svc.UpdatePerson(ctx, auth.RoleManagement, stu.ID, person.UpdatePersonInput{
		Name: "Student Renamed", Email: "upd-stu@example.edu", Phone: new("+919876543210"), EnrollmentNumber: &newEnr,
	})
	if err != nil || !sameEmail.GoogleLinked || sameEmail.Name != "Student Renamed" || sameEmail.EnrollmentNumber == nil || *sameEmail.EnrollmentNumber != "ENR-U2" {
		t.Fatalf("unexpected same-email update result: %+v err=%v", sameEmail, err)
	}

	changedEmail, err := svc.UpdatePerson(ctx, auth.RoleManagement, stu.ID, person.UpdatePersonInput{
		Name: "Student Renamed", Email: "upd-stu-new@example.edu", EnrollmentNumber: &newEnr,
	})
	if err != nil || changedEmail.GoogleLinked || changedEmail.Email != "upd-stu-new@example.edu" {
		t.Fatalf("expected google_sub cleared on email change, got %+v err=%v", changedEmail, err)
	}

	// Deactivate -> Reactivate restores ACTIVE account_status.
	deactivated, err := svc.DeactivatePerson(ctx, mgmt.ID, auth.RoleManagement, stu.ID)
	if err != nil || deactivated.AccountStatus != "DEACTIVATED" {
		t.Fatalf("DeactivatePerson failed: %+v err=%v", deactivated, err)
	}
	reactivated, err := svc.ReactivatePerson(ctx, auth.RoleManagement, stu.ID)
	if err != nil || reactivated.AccountStatus != "ACTIVE" {
		t.Fatalf("ReactivatePerson failed: %+v err=%v", reactivated, err)
	}
}
