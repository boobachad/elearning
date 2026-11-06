package academic_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func strPtr(s string) *string { return &s }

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

func TestHierarchyValidationAndLockInvariant(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool)

	// Missing batch tier must fail.
	_, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Code != academic.ErrCodeBatchTierRequired {
		t.Fatalf("expected BATCH_TIER_REQUIRED, got %v", err)
	}

	// Optional batch tier must fail.
	_, err = svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: false},
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Code != academic.ErrCodeBatchTierRequired {
		t.Fatalf("expected BATCH_TIER_REQUIRED when batch is optional, got %v", err)
	}

	seedHierarchy(t, svc)

	cfg, err := svc.GetHierarchy(ctx)
	if err != nil {
		t.Fatalf("GetHierarchy failed: %v", err)
	}
	if cfg.Locked || len(cfg.Levels) != 6 {
		t.Fatalf("expected unlocked 6-level hierarchy, got locked=%v len=%d", cfg.Locked, len(cfg.Levels))
	}

	// Create one academic group -> locks structural hierarchy.
	today := time.Now().UTC()
	_, err = svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"degree":   strPtr("B.Tech"),
			"branch":   strPtr("CSE"),
			"batch":    strPtr("2023-2027"),
			"semester": strPtr("S3"),
		},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup failed: %v", err)
	}

	cfg, err = svc.GetHierarchy(ctx)
	if err != nil || !cfg.Locked {
		t.Fatalf("expected locked hierarchy after creating group, got locked=%v err=%v", cfg.Locked, err)
	}

	// Structural change must return 409 HIERARCHY_LOCKED.
	_, err = svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "degree", Label: "Degree", IsRequired: true},
		{Position: 3, Key: "branch", Label: "Branch", IsRequired: true},
		{Position: 4, Key: "batch", Label: "Batch", IsRequired: true},
		{Position: 5, Key: "semester", Label: "Semester", IsRequired: true},
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeHierarchyLocked {
		t.Fatalf("expected 409 HIERARCHY_LOCKED, got %v", err)
	}

	// Label-only rename must succeed when locked.
	renamed, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "Institute", IsRequired: true},
		{Position: 2, Key: "degree", Label: "Program", IsRequired: true},
		{Position: 3, Key: "branch", Label: "Department", IsRequired: true},
		{Position: 4, Key: "specialization", Label: "Track", IsRequired: false},
		{Position: 5, Key: "batch", Label: "Cohort Batch", IsRequired: true},
		{Position: 6, Key: "semester", Label: "Term", IsRequired: true},
	})
	if err != nil {
		t.Fatalf("label-only rename failed: %v", err)
	}
	if renamed.Levels[0].Label != "Institute" || renamed.Levels[3].Label != "Track" {
		t.Fatalf("expected updated labels, got %+v", renamed.Levels)
	}
}

func TestAcademicGroupsPrefixQueryNoneAndBulkClose(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool)
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	past := today.AddDate(0, -6, 0)
	closedEnd := today.AddDate(0, -1, 0)
	future := today.AddDate(0, 1, 0)

	g1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"degree":   strPtr("B.Tech"),
			"branch":   strPtr("CS-A"),
			"batch":    strPtr("2023-2027"),
			"semester": strPtr("S3"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create g1: %v", err)
	}
	if len(g1.AnchorID) != 8 {
		t.Fatalf("expected 8-char anchor_id, got %q", g1.AnchorID)
	}

	// Distinct punctuation ("CS A" vs "CS-A") must not collide.
	g2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":        strPtr("LIT"),
			"degree":         strPtr("B.Tech"),
			"branch":         strPtr("CS A"),
			"specialization": strPtr("AI & ML"),
			"batch":          strPtr("2023-2027"),
			"semester":       strPtr("S3"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create g2: %v", err)
	}

	// Case-insensitive duplicate must fail with 409.
	_, err = svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr(" lit "),
			"degree":   strPtr("b.tech"),
			"branch":   strPtr("cs-a"),
			"batch":    strPtr("2023-2027"),
			"semester": strPtr("s3"),
		},
		EffectiveFrom: past,
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusConflict {
		t.Fatalf("expected 409 duplicate group, got %v", err)
	}

	// Closed group & NOT_STARTED group.
	gClosed, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("SOE"),
			"degree":   strPtr("B.Tech"),
			"branch":   strPtr("ME"),
			"batch":    strPtr("2022-2026"),
			"semester": strPtr("S2"),
		},
		EffectiveFrom: past,
		EffectiveTo:   &closedEnd,
	})
	if err != nil || gClosed.LifecycleState != academic.LifecycleClosed {
		t.Fatalf("expected CLOSED gClosed, got state=%s err=%v", gClosed.LifecycleState, err)
	}

	gFuture, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"degree":   strPtr("B.Tech"),
			"branch":   strPtr("CSE"),
			"batch":    strPtr("2026-2030"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: future,
	})
	if err != nil || gFuture.LifecycleState != academic.LifecycleNotStarted {
		t.Fatalf("expected NOT_STARTED gFuture, got state=%s err=%v", gFuture.LifecycleState, err)
	}

	viewer := adminPrincipal(uuid.New())

	// Sparse filter: college=lit + batch=2023-2027 + specialization=__none__ -> matches only g1.
	noneRes, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{
		Tiers: map[string]string{
			"college":        "LIT",
			"batch":          "2023-2027",
			"specialization": "(None)",
		},
	})
	if err != nil {
		t.Fatalf("ListAcademicGroups sparse none query: %v", err)
	}
	if len(noneRes) != 1 || noneRes[0].ID != g1.ID {
		t.Fatalf("expected only g1 for (None) specialization filter, got %+v", noneRes)
	}

	// Tier options with college=LIT & batch=2023-2027 should report specialization has_none=true & ["AI & ML"].
	opts, err := svc.GetAcademicGroupTierOptions(ctx, viewer, academic.ListAcademicGroupsFilter{
		Tiers: map[string]string{
			"college": "LIT",
			"batch":   "2023-2027",
		},
	})
	if err != nil {
		t.Fatalf("GetAcademicGroupTierOptions failed: %v", err)
	}
	var specOpt academic.TierLevelOptions
	for _, o := range opts {
		if o.Key == "specialization" {
			specOpt = o
		}
	}
	if !specOpt.HasNone || len(specOpt.Values) != 1 || specOpt.Values[0] != "AI & ML" {
		t.Fatalf("unexpected specialization tier options: %+v", specOpt)
	}

	// Resolve by canonical slug.
	fetched, err := svc.GetAcademicGroupBySlug(ctx, viewer, g2.Slug)
	if err != nil || fetched.ID != g2.ID {
		t.Fatalf("expected GetAcademicGroupBySlug(%s) to return g2, got err=%v id=%v", g2.Slug, err, fetched.ID)
	}

	// Bulk close g1 (OPEN), gClosed (CLOSED), gFuture (NOT_STARTED) -> updates 1, skips 2.
	bulkRes, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID, gClosed.ID, gFuture.ID}, today)
	if err != nil {
		t.Fatalf("BulkCloseAcademicGroups failed: %v", err)
	}
	if bulkRes.UpdatedCount != 1 || len(bulkRes.SkippedIDs) != 2 {
		t.Fatalf("expected 1 updated and 2 skipped, got %+v", bulkRes)
	}
}

func TestStudentPlacementsProgressionCorrectionConcludeAndBtreeGist(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool)
	pSvc := person.NewService(pool)
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	past := today.AddDate(0, -3, 0)

	gS3, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"degree":   strPtr("B.Tech"),
			"branch":   strPtr("CSE"),
			"batch":    strPtr("2023-2027"),
			"semester": strPtr("S3"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create gS3: %v", err)
	}
	gS3TypoFix, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"degree":   strPtr("B.Tech"),
			"branch":   strPtr("IT"),
			"batch":    strPtr("2023-2027"),
			"semester": strPtr("S3"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create gS3TypoFix: %v", err)
	}
	gS4, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"degree":   strPtr("B.Tech"),
			"branch":   strPtr("IT"),
			"batch":    strPtr("2023-2027"),
			"semester": strPtr("S4"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create gS4: %v", err)
	}

	student := seedPerson(t, pSvc, "Alice Student", "alice@example.edu", auth.RoleStudent, "ENR-001")

	t1 := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	initial, err := svc.CreateInitialPlacement(ctx, student.ID, gS3.ID, t1)
	if err != nil {
		t.Fatalf("CreateInitialPlacement failed: %v", err)
	}
	if !initial.StartedAt.Equal(t1) || initial.EndedAt != nil {
		t.Fatalf("unexpected initial placement: %+v", initial)
	}

	// Correction preserves started_at in-place.
	corrected, err := svc.CorrectionPlacement(ctx, student.ID, gS3TypoFix.ID)
	if err != nil {
		t.Fatalf("CorrectionPlacement failed: %v", err)
	}
	if corrected.ID != initial.ID || corrected.AcademicGroupID != gS3TypoFix.ID || !corrected.StartedAt.Equal(t1) {
		t.Fatalf("expected correction in-place preserving started_at=%v, got %+v", t1, corrected)
	}

	// Equal-timestamp transition [t1, t1) must be rejected by CHECK constraint.
	_, err = svc.TransitionPlacement(ctx, student.ID, gS4.ID, t1)
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL for equal timestamp, got %v", err)
	}

	// Progression at exact handoff timestamp t2: [t1, t2) -> [t2, NULL).
	progressed, err := svc.TransitionPlacement(ctx, student.ID, gS4.ID, t2)
	if err != nil {
		t.Fatalf("TransitionPlacement failed: %v", err)
	}
	if progressed.AcademicGroupID != gS4.ID || !progressed.StartedAt.Equal(t2) || progressed.EndedAt != nil {
		t.Fatalf("unexpected progressed placement: %+v", progressed)
	}

	// Historical overlap insertion into PostgreSQL must trigger 23P01 exclusion violation -> 409 PLACEMENT_OVERLAP.
	if err := testInsertOverlappingMembership(ctx, pool, student.ID, gS3.ID, t1.Add(24*time.Hour)); err != nil {
		t.Fatalf("overlap check helper failed: %v", err)
	}

	// Conclude at t3.
	concluded, err := svc.ConcludePlacement(ctx, student.ID, t3)
	if err != nil {
		t.Fatalf("ConcludePlacement failed: %v", err)
	}
	if concluded.EndedAt == nil || !concluded.EndedAt.Equal(t3) {
		t.Fatalf("expected concluded ended_at=%v, got %+v", t3, concluded)
	}

	// Overlapping new placement inside [t1, t3) must fail with 409 PLACEMENT_OVERLAP.
	_, err = svc.CreateInitialPlacement(ctx, student.ID, gS3.ID, t2.Add(time.Hour))
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodePlacementOverlap {
		t.Fatalf("expected 409 PLACEMENT_OVERLAP, got %v", err)
	}

	// Student still sees both historical gS3TypoFix and gS4 via dashboard!
	dash, err := pSvc.GetPersonDashboard(ctx, student.ID, student.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("GetPersonDashboard failed: %v", err)
	}
	if dash.AcademicGroupCount != 2 || len(dash.AcademicGroups) != 2 {
		t.Fatalf("expected 2 academic groups on student dashboard, got count=%d groups=%+v", dash.AcademicGroupCount, dash.AcademicGroups)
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
	if !errors.As(err, &pgErr) || pgErr.Code != "23P01" {
		return fmt.Errorf("expected PG 23P01 exclusion_violation, got %w", err)
	}
	return nil
}

func TestSubjectsSpecialGroupsAndPersonCounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool)
	pSvc := person.NewService(pool)
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	g1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"degree":   strPtr("B.Tech"),
			"branch":   strPtr("CSE"),
			"batch":    strPtr("2024-2028"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create g1: %v", err)
	}
	g2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"degree":   strPtr("B.Tech"),
			"branch":   strPtr("ECE"),
			"batch":    strPtr("2024-2028"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create g2: %v", err)
	}

	// Subject global uniqueness + SUBJECT_NAME_MISMATCH + Update + Idempotent Map.
	subj, err := svc.CreateSubject(ctx, "CS101", "Data Structures")
	if err != nil {
		t.Fatalf("CreateSubject failed: %v", err)
	}
	_, err = svc.CreateSubject(ctx, "cs101", "Algorithms")
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeSubjectNameMismatch {
		t.Fatalf("expected 409 SUBJECT_NAME_MISMATCH, got %v", err)
	}
	updatedSubj, err := svc.UpdateSubject(ctx, subj.ID, "Data Structures & Algorithms")
	if err != nil || updatedSubj.Name != "Data Structures & Algorithms" {
		t.Fatalf("UpdateSubject failed: %v", err)
	}
	mapRes, err := svc.MapSubjectToGroups(ctx, subj.ID, []uuid.UUID{g1.ID, g2.ID})
	if err != nil || mapRes.MappedCount != 2 || mapRes.TotalGroupCount != 2 {
		t.Fatalf("MapSubjectToGroups first call unexpected: %+v err=%v", mapRes, err)
	}
	mapRes2, err := svc.MapSubjectToGroups(ctx, subj.ID, []uuid.UUID{g1.ID, g2.ID})
	if err != nil || mapRes2.MappedCount != 0 || mapRes2.TotalGroupCount != 2 {
		t.Fatalf("MapSubjectToGroups idempotent call unexpected: %+v err=%v", mapRes2, err)
	}

	// Special group + allocations + immediate member removal.
	sg, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Competitive Programming Club",
		Description:   strPtr("ICPC prep"),
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateSpecialGroup failed: %v", err)
	}

	guest := seedPerson(t, pSvc, "Bob Guest", "bob@example.edu", auth.RoleGuestInstructor, "EMP-101")
	faculty := seedPerson(t, pSvc, "Carol Faculty", "carol@example.edu", auth.RoleFaculty, "EMP-102")
	student := seedPerson(t, pSvc, "Dan Student", "dan@example.edu", auth.RoleStudent, "ENR-103")

	if _, err := svc.BulkAssignInstructors(ctx, []uuid.UUID{g1.ID, g2.ID}, []uuid.UUID{guest.ID}); err != nil {
		t.Fatalf("BulkAssignInstructors failed: %v", err)
	}
	if err := svc.RevokeAcademicGroupInstructor(ctx, g2.Slug, guest.ID); err != nil {
		t.Fatalf("RevokeAcademicGroupInstructor failed: %v", err)
	}

	if _, err := svc.AddSpecialGroupInstructors(ctx, sg.Slug, []uuid.UUID{guest.ID, faculty.ID}); err != nil {
		t.Fatalf("AddSpecialGroupInstructors failed: %v", err)
	}
	if _, err := svc.AddSpecialGroupMembers(ctx, sg.Slug, []uuid.UUID{student.ID}); err != nil {
		t.Fatalf("AddSpecialGroupMembers failed: %v", err)
	}

	// Verify guest dashboard has 1 active AcademicGroup + 1 SpecialGroup.
	guestDash, err := pSvc.GetPersonDashboard(ctx, guest.ID, guest.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("guest GetPersonDashboard failed: %v", err)
	}
	if guestDash.AcademicGroupCount != 1 || guestDash.SpecialGroupCount != 1 {
		t.Fatalf("expected guest counts (1, 1), got (%d, %d)", guestDash.AcademicGroupCount, guestDash.SpecialGroupCount)
	}

	// Removing student from special group revokes access immediately.
	if err := svc.RemoveSpecialGroupMember(ctx, sg.Slug, student.ID); err != nil {
		t.Fatalf("RemoveSpecialGroupMember failed: %v", err)
	}
	_, err = svc.GetSpecialGroupBySlug(ctx, auth.SessionPrincipal{PersonID: student.ID, ActiveRole: auth.RoleStudent}, sg.Slug)
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 after immediate special group removal, got %v", err)
	}

	// Special group search matches description as well as name.
	descMatches, err := svc.ListSpecialGroups(ctx, auth.SessionPrincipal{PersonID: guest.ID, ActiveRole: auth.RoleAdmin}, "", "ICPC prep")
	if err != nil || len(descMatches) != 1 || descMatches[0].ID != sg.ID {
		t.Fatalf("expected ListSpecialGroups to match description, got %+v err=%v", descMatches, err)
	}

	// Closed special groups must be excluded from person dashboard Active Special Groups count/list.
	yesterday := today.AddDate(0, 0, -1)
	closedSG, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Past Workshop",
		EffectiveFrom: today.AddDate(0, -2, 0),
		EffectiveTo:   &yesterday,
	})
	if err != nil {
		t.Fatalf("create closed special group: %v", err)
	}
	if _, err := svc.AddSpecialGroupMembers(ctx, closedSG.Slug, []uuid.UUID{student.ID}); err != nil {
		t.Fatalf("add student to closed special group: %v", err)
	}
	studentDash, err := pSvc.GetPersonDashboard(ctx, student.ID, student.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("student GetPersonDashboard failed: %v", err)
	}
	if studentDash.SpecialGroupCount != 0 || len(studentDash.SpecialGroups) != 0 {
		t.Fatalf("expected 0 active special groups for student in closed group, got count=%d groups=%+v", studentDash.SpecialGroupCount, studentDash.SpecialGroups)
	}
}
