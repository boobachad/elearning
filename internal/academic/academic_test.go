package academic_test

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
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
	svc := academic.NewService(pool, time.UTC)

	// Missing INTAKE tier must fail.
	_, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeIntakeTierRequired {
		t.Fatalf("expected 400 INTAKE_TIER_REQUIRED, got %v", err)
	}

	// Optional INTAKE tier must fail.
	_, err = svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: false, TierRole: academic.TierRoleIntake},
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeIntakeTierRequired {
		t.Fatalf("expected 400 INTAKE_TIER_REQUIRED when intake is optional, got %v", err)
	}

	// Multiple TERM tiers must fail.
	_, err = svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 2, Key: "semester", Label: "Semester", IsRequired: true, TierRole: academic.TierRoleTerm},
		{Position: 3, Key: "trimester", Label: "Trimester", IsRequired: false, TierRole: academic.TierRoleTerm},
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeMultipleTermTiers {
		t.Fatalf("expected 400 MULTIPLE_TERM_TIERS, got %v", err)
	}

	// Reserved tier key "sub_batch" must fail with 400 INVALID_TIER_KEY.
	_, err = svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 2, Key: "sub_batch", Label: "Sub Batch", IsRequired: false},
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidTierKey {
		t.Fatalf("expected 400 INVALID_TIER_KEY for reserved sub_batch key, got %v", err)
	}

	seedHierarchy(t, svc)

	cfg, err := svc.GetHierarchy(ctx)
	if err != nil {
		t.Fatalf("GetHierarchy failed: %v", err)
	}
	if cfg.Locked || len(cfg.Levels) != 6 {
		t.Fatalf("expected unlocked 6-level hierarchy, got locked=%v len=%d", cfg.Locked, len(cfg.Levels))
	}
	if cfg.Levels[4].TierRole != academic.TierRoleIntake || cfg.Levels[0].TierRole != academic.TierRoleStructural {
		t.Fatalf("unexpected default tier_roles: %+v", cfg.Levels)
	}

	// Create one academic group (specialization left nil).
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
	if cfg.Levels[0].InUseCount != 1 || cfg.Levels[3].InUseCount != 0 {
		t.Fatalf("expected InUseCount college=1 specialization=0, got %d, %d", cfg.Levels[0].InUseCount, cfg.Levels[3].InUseCount)
	}

	// Removing a tier key that has non-null groups must return 409 HIERARCHY_TIER_IN_USE.
	_, err = svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "degree", Label: "Degree", IsRequired: true},
		{Position: 3, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 4, Key: "semester", Label: "Semester", IsRequired: true},
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeHierarchyTierInUse {
		t.Fatalf("expected 409 HIERARCHY_TIER_IN_USE, got %v", err)
	}

	// Tightening optional tier with existing nulls must return 409 HIERARCHY_TIER_HAS_NULLS.
	_, err = svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "degree", Label: "Degree", IsRequired: true},
		{Position: 3, Key: "branch", Label: "Branch", IsRequired: true},
		{Position: 4, Key: "specialization", Label: "Specialization", IsRequired: true},
		{Position: 5, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 6, Key: "semester", Label: "Semester", IsRequired: true},
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeHierarchyTierHasNulls {
		t.Fatalf("expected 409 HIERARCHY_TIER_HAS_NULLS, got %v", err)
	}

	// Label rename + designating TERM + adding optional tier must succeed even with existing groups.
	renamed, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "Institute", IsRequired: true},
		{Position: 2, Key: "degree", Label: "Program", IsRequired: true},
		{Position: 3, Key: "branch", Label: "Department", IsRequired: true},
		{Position: 4, Key: "specialization", Label: "Track", IsRequired: false},
		{Position: 5, Key: "batch", Label: "Cohort Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 6, Key: "semester", Label: "Term", IsRequired: true, TierRole: academic.TierRoleTerm},
		{Position: 7, Key: "division", Label: "Division", IsRequired: false},
	})
	if err != nil {
		t.Fatalf("additive hierarchy evolution failed: %v", err)
	}
	if renamed.Levels[0].Label != "Institute" || renamed.Levels[3].Label != "Track" || renamed.Levels[5].TierRole != academic.TierRoleTerm || len(renamed.Levels) != 7 {
		t.Fatalf("expected updated labels/term/division, got %+v", renamed.Levels)
	}
}

func TestAcademicGroupsPrefixQueryNoneAndBulkClose(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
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
	if len(noneRes.Items) != 1 || noneRes.Items[0].ID != g1.ID || noneRes.TotalCount != 1 {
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
	if !specOpt.HasNone || specOpt.NoneCount != 1 || len(specOpt.Values) != 1 || specOpt.Values[0] != "AI & ML" || specOpt.ValueCounts["AI & ML"] != 1 {
		t.Fatalf("unexpected specialization tier options: %+v", specOpt)
	}

	// Resolve by canonical slug.
	fetched, err := svc.GetAcademicGroupBySlug(ctx, viewer, g2.Slug)
	if err != nil || fetched.ID != g2.ID {
		t.Fatalf("expected GetAcademicGroupBySlug(%s) to return g2, got err=%v id=%v", g2.Slug, err, fetched.ID)
	}

	// Lossless key-sorted canonical_key + search_text query with '&'.
	wantG1CK := "batch=2023-2027|branch=cs-a|college=lit|degree=b.tech|semester=s3"
	if g1.CanonicalKey != wantG1CK {
		t.Fatalf("expected lossless canonical_key %q, got %q", wantG1CK, g1.CanonicalKey)
	}
	searchMatches, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{
		Query:     "AI & ML",
		Lifecycle: academic.LifecycleOpen,
	})
	if err != nil {
		t.Fatalf("ListAcademicGroups search query failed: %v", err)
	}
	if len(searchMatches.Items) != 1 || searchMatches.Items[0].ID != g2.ID || searchMatches.TotalCount != 1 {
		t.Fatalf("expected only g2 for q='AI & ML', got %+v", searchMatches)
	}

	// Bulk close g1 (OPEN), gClosed (CLOSED), gFuture (NOT_STARTED) -> updates 1, skips 2.
	todayNorm := academic.NormalizeDate(today)
	tomorrow := todayNorm.AddDate(0, 0, 1)
	yesterday := todayNorm.AddDate(0, 0, -1)
	beforeG1From := academic.NormalizeDate(g1.EffectiveFrom).AddDate(0, 0, -1)

	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID}, false, &todayNorm); err == nil {
		t.Fatalf("expected 400 BAD_REQUEST when close_now=false with today")
	} else if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST, got %v", err)
	}
	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID}, false, &yesterday); err == nil {
		t.Fatalf("expected 400 BAD_REQUEST when close_now=false with yesterday")
	} else if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST, got %v", err)
	}
	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID}, true, &tomorrow); err == nil {
		t.Fatalf("expected 400 BAD_REQUEST when close_now=true with future effective_to")
	} else if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST, got %v", err)
	}
	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID}, true, &beforeG1From); err == nil {
		t.Fatalf("expected 400 INVALID_DATE_RANGE when effective_to < effective_from")
	} else if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidDateRange {
		t.Fatalf("expected 400 INVALID_DATE_RANGE, got %v", err)
	}

	bulkRes, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID, gClosed.ID, gFuture.ID}, false, &tomorrow)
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
	svc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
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

	initial, err := svc.CreateInitialPlacement(ctx, student.ID, gS3.ID, t1, nil)
	if err != nil {
		t.Fatalf("CreateInitialPlacement failed: %v", err)
	}
	if !initial.StartedAt.Equal(t1) || initial.EndedAt != nil {
		t.Fatalf("unexpected initial placement: %+v", initial)
	}

	// Correction preserves started_at in-place.
	corrected, err := svc.CorrectionPlacement(ctx, student.ID, gS3TypoFix.ID, academic.CorrectionPlacementOptions{})
	if err != nil {
		t.Fatalf("CorrectionPlacement failed: %v", err)
	}
	if corrected.ID != initial.ID || corrected.AcademicGroupID != gS3TypoFix.ID || !corrected.StartedAt.Equal(t1) {
		t.Fatalf("expected correction in-place preserving started_at=%v, got %+v", t1, corrected)
	}

	// Equal-timestamp transition [t1, t1) must be rejected by CHECK constraint.
	_, err = svc.TransitionPlacement(ctx, student.ID, gS4.ID, t1, nil)
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL for equal timestamp, got %v", err)
	}

	// Progression at exact handoff timestamp t2: [t1, t2) -> [t2, NULL).
	progressed, err := svc.TransitionPlacement(ctx, student.ID, gS4.ID, t2, nil)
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
	_, err = svc.CreateInitialPlacement(ctx, student.ID, gS3.ID, t2.Add(time.Hour), nil)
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
	svc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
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

	// Closed special groups must be excluded from person dashboard Active Special Groups count/list,
	// and AddSpecialGroupMembers must reject CLOSED groups with 400 GROUP_NOT_OPEN.
	closedSG, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Past Workshop",
		EffectiveFrom: today.AddDate(0, -2, 0),
	})
	if err != nil {
		t.Fatalf("create special group: %v", err)
	}
	if _, err := svc.AddSpecialGroupMembers(ctx, closedSG.Slug, []uuid.UUID{student.ID}); err != nil {
		t.Fatalf("add student to open special group: %v", err)
	}
	closedSG, err = svc.UpdateSpecialGroup(ctx, closedSG.Slug, academic.UpdateSpecialGroupInput{
		CloseNow: true,
	})
	if err != nil || closedSG.LifecycleState != academic.LifecycleClosed {
		t.Fatalf("close special group: %+v err=%v", closedSG, err)
	}
	student2 := seedPerson(t, pSvc, "Eve Student", "eve@example.edu", auth.RoleStudent, "ENR-104")
	_, err = svc.AddSpecialGroupMembers(ctx, closedSG.Slug, []uuid.UUID{student2.ID})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeGroupNotOpen {
		t.Fatalf("expected 400 GROUP_NOT_OPEN adding to closed special group, got %v", err)
	}
	studentDash, err := pSvc.GetPersonDashboard(ctx, student.ID, student.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("student GetPersonDashboard failed: %v", err)
	}
	if studentDash.SpecialGroupCount != 0 || len(studentDash.SpecialGroups) != 0 {
		t.Fatalf("expected 0 active special groups for student in closed group, got count=%d groups=%+v", studentDash.SpecialGroupCount, studentDash.SpecialGroups)
	}
}

func TestBatchCreateAcademicGroups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, svc)

	today := academic.NormalizeDate(time.Now().UTC())
	yesterday := today.AddDate(0, 0, -1)

	// Invalid date range.
	_, err := svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers:    map[string]*string{"college": strPtr("LIT"), "degree": strPtr("B.Tech"), "batch": strPtr("2023-2027")},
		VaryingTiers:  map[string][]string{"branch": {"CSE"}, "semester": {"S1"}},
		EffectiveFrom: today,
		EffectiveTo:   &yesterday,
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidDateRange {
		t.Fatalf("expected 400 INVALID_DATE_RANGE, got %v", err)
	}

	// Empty varying combinations -> 400 BAD_REQUEST.
	_, err = svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers:    map[string]*string{"college": strPtr("LIT"), "degree": strPtr("B.Tech"), "batch": strPtr("2023-2027")},
		VaryingTiers:  map[string][]string{},
		EffectiveFrom: today,
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST for empty varying_tiers, got %v", err)
	}

	// Overlapping key in fixed_tiers and varying_tiers -> 400 BAD_REQUEST.
	_, err = svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers:    map[string]*string{"college": strPtr("LIT"), "degree": strPtr("B.Tech"), "branch": strPtr("CSE"), "batch": strPtr("2023-2027")},
		VaryingTiers:  map[string][]string{"branch": {"ECE"}, "semester": {"S1"}},
		EffectiveFrom: today,
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST for overlapping key, got %v", err)
	}

	// > 200 combinations -> 400 BATCH_LIMIT_EXCEEDED prior to DB write.
	over := make([]string, 201)
	for i := range over {
		over[i] = fmt.Sprintf("S%03d", i+1)
	}
	_, err = svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers:    map[string]*string{"college": strPtr("LIT"), "degree": strPtr("B.Tech"), "branch": strPtr("CSE"), "batch": strPtr("2023-2027")},
		VaryingTiers:  map[string][]string{"semester": over},
		EffectiveFrom: today,
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBatchLimitExceeded {
		t.Fatalf("expected 400 BATCH_LIMIT_EXCEEDED, got %v", err)
	}

	// Create 2x3 = 6 combinations.
	res1, err := svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers: map[string]*string{
			"college": strPtr("LIT"),
			"degree":  strPtr("B.Tech"),
			"batch":   strPtr("2024-2028"),
		},
		VaryingTiers: map[string][]string{
			"branch":   {"CSE", "ECE"},
			"semester": {"S1", "S2", "S3"},
		},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("first BatchCreateAcademicGroups failed: %v", err)
	}
	if res1.TotalCombinations != 6 || len(res1.Created) != 6 || len(res1.Existing) != 0 {
		t.Fatalf("expected 6 created / 0 existing, got total=%d created=%d existing=%d", res1.TotalCombinations, len(res1.Created), len(res1.Existing))
	}

	// Idempotent overlap: 2x4 = 8 combinations -> 6 existing, 2 newly created.
	res2, err := svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers: map[string]*string{
			"college": strPtr("LIT"),
			"degree":  strPtr("B.Tech"),
			"batch":   strPtr("2024-2028"),
		},
		VaryingTiers: map[string][]string{
			"branch":   {"cse", "ECE"},
			"semester": {"S1", "S2", "S3", "S4"},
		},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("second BatchCreateAcademicGroups failed: %v", err)
	}
	if res2.TotalCombinations != 8 || len(res2.Created) != 2 || len(res2.Existing) != 6 {
		t.Fatalf("expected 2 created / 6 existing / 8 total, got total=%d created=%d existing=%d", res2.TotalCombinations, len(res2.Created), len(res2.Existing))
	}
}

func TestHierarchyEvolutionRaggedUniversity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, svc)

	today := academic.NormalizeDate(time.Now().UTC())

	// Seed 500 B.Tech groups across 3 batches (5 batches * 5 branches * 5 specs * 4 semesters = 500, split across 3 batch-create calls <= 200 each).
	batches := []string{"2022-2026", "2023-2027", "2024-2028", "2025-2029", "2026-2030"}
	for i, b := range batches {
		res, err := svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
			FixedTiers: map[string]*string{
				"college": strPtr("LIT"),
				"degree":  strPtr("B.Tech"),
				"batch":   strPtr(b),
			},
			VaryingTiers: map[string][]string{
				"branch":         {"CSE", "ECE", "ME", "CE", "EE"},
				"specialization": {"AI & ML", "Data Science", "Core", "Robotics", "VLSI"},
				"semester":       {"S1", "S2", "S3", "S4"},
			},
			EffectiveFrom: today,
		})
		if err != nil {
			t.Fatalf("seed batch %d (%s): %v", i, b, err)
		}
		if len(res.Created) != 100 {
			t.Fatalf("expected 100 created for batch %s, got %d", b, len(res.Created))
		}
	}

	beforeKeys := make(map[uuid.UUID]string, 500)
	rows, err := pool.Query(ctx, `SELECT id, canonical_key FROM academic_groups`)
	if err != nil {
		t.Fatalf("query before canonical_keys: %v", err)
	}
	for rows.Next() {
		var id uuid.UUID
		var ck string
		if sErr := rows.Scan(&id, &ck); sErr != nil {
			rows.Close()
			t.Fatalf("scan before canonical_key: %v", sErr)
		}
		beforeKeys[id] = ck
	}
	rows.Close()
	if len(beforeKeys) != 500 {
		t.Fatalf("expected 500 seeded groups, got %d", len(beforeKeys))
	}

	// Evolve hierarchy: relax branch & semester, add optional department, and reorder position (batch before branch/specialization).
	evolved, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "department", Label: "Department", IsRequired: false},
		{Position: 3, Key: "degree", Label: "Degree", IsRequired: true},
		{Position: 4, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 5, Key: "branch", Label: "Branch", IsRequired: false},
		{Position: 6, Key: "specialization", Label: "Specialization", IsRequired: false},
		{Position: 7, Key: "semester", Label: "Semester", IsRequired: false, TierRole: academic.TierRoleTerm},
	})
	if err != nil {
		t.Fatalf("PutHierarchy evolution failed: %v", err)
	}
	if len(evolved.Levels) != 7 || evolved.Levels[3].Key != "batch" || evolved.Levels[6].TierRole != academic.TierRoleTerm {
		t.Fatalf("unexpected evolved levels: %+v", evolved.Levels)
	}

	// Verify 0 canonical_key mutations and updated position-ordered search_text.
	afterRows, err := pool.Query(ctx, `SELECT id, canonical_key, search_text, anchor_id FROM academic_groups`)
	if err != nil {
		t.Fatalf("query after canonical_keys: %v", err)
	}
	checked := 0
	for afterRows.Next() {
		var id uuid.UUID
		var ck, st, anchor string
		if sErr := afterRows.Scan(&id, &ck, &st, &anchor); sErr != nil {
			afterRows.Close()
			t.Fatalf("scan after row: %v", sErr)
		}
		if beforeKeys[id] != ck {
			afterRows.Close()
			t.Fatalf("canonical_key mutated for %s: before=%q after=%q", id, beforeKeys[id], ck)
		}
		if !strings.HasPrefix(st, "lit b.tech 202") || !strings.HasSuffix(st, " "+anchor) {
			afterRows.Close()
			t.Fatalf("expected position-ordered search_text starting with 'lit b.tech 202...' and ending with anchor %q, got %q", anchor, st)
		}
		checked++
	}
	afterRows.Close()
	if checked != 500 {
		t.Fatalf("expected 500 checked groups, got %d", checked)
	}

	// Ragged MBA/PhD cohorts omitting branch/specialization/semester succeed cleanly.
	mba, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":    strPtr("SOM"),
			"department": strPtr("Management"),
			"degree":     strPtr("MBA"),
			"batch":      strPtr("2025-2027"),
		},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("create ragged MBA cohort failed: %v", err)
	}
	if strings.Contains(mba.CanonicalKey, "branch=") || strings.Contains(mba.CanonicalKey, "semester=") {
		t.Fatalf("expected omitted optional tiers to be absent from canonical_key, got %q", mba.CanonicalKey)
	}

	// 10-goroutine -race contention test: PutHierarchy vs BatchCreateAcademicGroups deadlock-free.
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for g := 0; g < 10; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%2 == 0 {
				_, pErr := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
					{Position: 1, Key: "college", Label: "College", IsRequired: true},
					{Position: 2, Key: "department", Label: "Department", IsRequired: false},
					{Position: 3, Key: "degree", Label: "Degree", IsRequired: true},
					{Position: 4, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
					{Position: 5, Key: "branch", Label: "Branch", IsRequired: false},
					{Position: 6, Key: "specialization", Label: "Specialization", IsRequired: false},
					{Position: 7, Key: "semester", Label: "Semester", IsRequired: false, TierRole: academic.TierRoleTerm},
				})
				if pErr != nil {
					errs <- fmt.Errorf("goroutine %d PutHierarchy: %w", idx, pErr)
				}
			} else {
				_, bErr := svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
					FixedTiers: map[string]*string{
						"college": strPtr("SOE"),
						"degree":  strPtr("PhD"),
						"batch":   strPtr("2026-2031"),
					},
					VaryingTiers: map[string][]string{
						"department": {fmt.Sprintf("Dept-%d", idx)},
					},
					EffectiveFrom: today,
				})
				if bErr != nil {
					errs <- fmt.Errorf("goroutine %d BatchCreate: %w", idx, bErr)
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for cErr := range errs {
		t.Fatal(cErr)
	}
}

func TestNoneSentinelNormalizedToNilOnWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	created, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":        strPtr("LIT"),
			"degree":         strPtr("B.Tech"),
			"branch":         strPtr("CSE"),
			"specialization": strPtr("__NONE__"),
			"batch":          strPtr("2026-2030"),
			"semester":       strPtr("S1"),
		},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup with __NONE__ failed: %v", err)
	}
	if created.Tiers["specialization"] != nil {
		t.Fatalf("expected specialization to normalize to nil, got %v", *created.Tiers["specialization"])
	}
	if strings.Contains(created.CanonicalKey, "__none__") {
		t.Fatalf("expected canonical_key to omit __none__, got %q", created.CanonicalKey)
	}

	batchRes, err := svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers: map[string]*string{
			"college":        strPtr("LIT"),
			"degree":         strPtr("B.Tech"),
			"specialization": strPtr("__none__"),
			"batch":          strPtr("2026-2030"),
			"semester":       strPtr("S2"),
		},
		VaryingTiers: map[string][]string{
			"branch": {"ECE", "__none__"},
		},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("BatchCreateAcademicGroups with __none__ failed: %v", err)
	}
	if len(batchRes.Created) != 1 || batchRes.Created[0].Tiers["specialization"] != nil || strings.Contains(batchRes.Created[0].CanonicalKey, "__none__") {
		t.Fatalf("unexpected batch result for __none__: %+v", batchRes)
	}
}

func TestPaginationResolveTierCountsAndSubjectsLightweight(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)

	svc := academic.NewService(pool, time.UTC)
	viewer := auth.SessionPrincipal{PersonID: uuid.New(), ActiveRole: auth.RoleManagement}
	student := auth.SessionPrincipal{PersonID: uuid.New(), ActiveRole: auth.RoleStudent}
	today := time.Now().UTC().Truncate(24 * time.Hour)

	if _, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true, TierRole: academic.TierRoleStructural},
		{Position: 2, Key: "branch", Label: "Branch", IsRequired: false, TierRole: academic.TierRoleStructural},
		{Position: 3, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}

	g1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": strPtr("LIT"), "branch": strPtr("CSE"), "batch": strPtr("2026")},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup g1: %v", err)
	}
	g2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": strPtr("LIT"), "branch": nil, "batch": strPtr("2026")},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup g2: %v", err)
	}
	g3, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": strPtr("SOE"), "branch": strPtr("ECE"), "batch": strPtr("2026")},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup g3: %v", err)
	}

	// Pagination: limit=2 offset=0, limit=2 offset=2, limit=2 offset=10 (beyond end).
	p1, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{Limit: 2, Offset: 0})
	if err != nil || p1.TotalCount != 3 || len(p1.Items) != 2 {
		t.Fatalf("expected total=3 len=2, got %+v err=%v", p1, err)
	}
	p2, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{Limit: 2, Offset: 2})
	if err != nil || p2.TotalCount != 3 || len(p2.Items) != 1 {
		t.Fatalf("expected total=3 len=1, got %+v err=%v", p2, err)
	}
	p3, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{Limit: 2, Offset: 10})
	if err != nil || p3.TotalCount != 3 || len(p3.Items) != 0 {
		t.Fatalf("expected total=3 len=0 for offset beyond end, got %+v err=%v", p3, err)
	}

	// Tier options: value_counts & none_count.
	opts, err := svc.GetAcademicGroupTierOptions(ctx, viewer, academic.ListAcademicGroupsFilter{
		Tiers: map[string]string{"college": "LIT"},
	})
	if err != nil {
		t.Fatalf("GetAcademicGroupTierOptions: %v", err)
	}
	if opts[1].Key != "branch" || !opts[1].HasNone || opts[1].NoneCount != 1 || opts[1].ValueCounts["CSE"] != 1 {
		t.Fatalf("unexpected branch tier options: %+v", opts[1])
	}

	// ResolveAcademicGroupsByIDs: empty input, mixed valid + missing, and student visibility enforcement.
	emptyRes, err := svc.ResolveAcademicGroupsByIDs(ctx, viewer, nil)
	if err != nil || len(emptyRes.Items) != 0 || len(emptyRes.MissingIDs) != 0 {
		t.Fatalf("expected empty resolve result, got %+v err=%v", emptyRes, err)
	}
	missingID := uuid.New()
	resAdmin, err := svc.ResolveAcademicGroupsByIDs(ctx, viewer, []uuid.UUID{g1.ID, missingID, g2.ID, g1.ID})
	if err != nil || len(resAdmin.Items) != 2 || len(resAdmin.MissingIDs) != 1 || resAdmin.MissingIDs[0] != missingID {
		t.Fatalf("unexpected admin resolve result: %+v err=%v", resAdmin, err)
	}
	resStu, err := svc.ResolveAcademicGroupsByIDs(ctx, student, []uuid.UUID{g1.ID, g3.ID})
	if err != nil || len(resStu.Items) != 0 || len(resStu.MissingIDs) != 2 {
		t.Fatalf("expected unallocated student to see 0 items and 2 missing_ids, got %+v err=%v", resStu, err)
	}

	// Subjects lightweight vs include_group_ids=true.
	subj, err := svc.CreateSubject(ctx, "CS101", "Algorithms")
	if err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}
	if _, err := svc.MapSubjectToGroups(ctx, subj.ID, []uuid.UUID{g1.ID, g2.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups: %v", err)
	}
	light, err := svc.ListSubjects(ctx, viewer, academic.ListSubjectsFilter{})
	if err != nil || len(light) != 1 || light[0].MappedGroupCount != 2 || light[0].AcademicGroupIDs != nil {
		t.Fatalf("expected mapped_group_count=2 and nil academic_group_ids, got %+v err=%v", light, err)
	}
	full, err := svc.ListSubjects(ctx, viewer, academic.ListSubjectsFilter{IncludeGroupIDs: true})
	if err != nil || len(full) != 1 || full[0].MappedGroupCount != 2 || len(full[0].AcademicGroupIDs) != 2 {
		t.Fatalf("expected mapped_group_count=2 and 2 academic_group_ids, got %+v err=%v", full, err)
	}
}

func TestBulkPromoteConcludeMapAndRosterExportService(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	ctx := context.Background()
	svc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)

	_, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true, TierRole: academic.TierRoleStructural},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 3, Key: "semester", Label: "Semester", IsRequired: true, TierRole: academic.TierRoleTerm},
	})
	if err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}

	admin := seedPerson(t, pSvc, "Admin", "admin-bulk@test.edu", auth.RoleAdmin, "EMP-B01")
	viewer := auth.SessionPrincipal{PersonID: admin.ID, ActiveRole: auth.RoleAdmin}

	effFrom := time.Now().UTC().AddDate(0, -1, 0)
	s1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"batch":    strPtr("2025-2029"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: effFrom,
	})
	if err != nil {
		t.Fatalf("create S1: %v", err)
	}
	s3, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"batch":    strPtr("2024-2028"),
			"semester": strPtr("S3"),
		},
		EffectiveFrom: effFrom,
	})
	if err != nil {
		t.Fatalf("create S3: %v", err)
	}

	// Seed 55 students in S1 so chunking (50 + 5) and mid-chunk fallback are exercised.
	startedAt := time.Now().UTC().Add(-48 * time.Hour)
	promoteAt := time.Now().UTC().Add(-24 * time.Hour)
	students := make([]person.PersonSummary, 55)
	for i := 0; i < 55; i++ {
		name := fmt.Sprintf("Student %02d", i)
		if i == 0 {
			name = "=CMD('calc')"
		}
		stu := seedPerson(t, pSvc, name, fmt.Sprintf("stu-%02d@test.edu", i), auth.RoleStudent, fmt.Sprintf("ENR-%03d", i))
		students[i] = stu
		stuStart := startedAt
		if i == 54 {
			// Make student 54 ineligible for promoteAt (startedAt >= promoteAt).
			stuStart = promoteAt.Add(1 * time.Hour)
		}
		if _, pErr := svc.CreateInitialPlacement(ctx, stu.ID, s1.ID, stuStart, nil); pErr != nil {
			t.Fatalf("place student %d: %v", i, pErr)
		}
	}

	// Negative preview: TARGET_MAPPING_MISSING when S3 is omitted or mapped to blank "".
	prevMissing, err := svc.PreviewBulkPromote(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{s1.ID, s3.ID},
		TierValueMap: &academic.TierValueMapRule{
			TierKey: "semester",
			Mapping: map[string]string{"S1": "", "S3": "S4"},
		},
		EffectiveAt: promoteAt,
	})
	if err != nil {
		t.Fatalf("PreviewBulkPromote missing/blank: %v", err)
	}
	if prevMissing.Cohorts[0].TargetStatus != academic.BulkPromoteTargetInvalid ||
		prevMissing.Cohorts[0].ErrorCode == nil || *prevMissing.Cohorts[0].ErrorCode != academic.ErrCodeTargetMappingMissing {
		t.Fatalf("expected TARGET_MAPPING_MISSING on blank S1 mapping, got %+v", prevMissing.Cohorts[0])
	}
	prevOmitted, err := svc.PreviewBulkPromote(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{s1.ID, s3.ID},
		TierValueMap: &academic.TierValueMapRule{
			TierKey: "semester",
			Mapping: map[string]string{"S1": "S2"},
		},
		EffectiveAt: promoteAt,
	})
	if err != nil {
		t.Fatalf("PreviewBulkPromote missing: %v", err)
	}
	if prevOmitted.Cohorts[1].TargetStatus != academic.BulkPromoteTargetInvalid ||
		prevOmitted.Cohorts[1].ErrorCode == nil || *prevOmitted.Cohorts[1].ErrorCode != academic.ErrCodeTargetMappingMissing {
		t.Fatalf("expected TARGET_MAPPING_MISSING on S3, got %+v", prevOmitted.Cohorts[1])
	}

	// Negative preview: ALREADY_IN_TARGET_GROUP when S1 maps to S1.
	prevSame, err := svc.PreviewBulkPromote(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{s1.ID},
		TierValueMap: &academic.TierValueMapRule{
			TierKey: "semester",
			Mapping: map[string]string{"S1": "S1"},
		},
		EffectiveAt: promoteAt,
	})
	if err != nil {
		t.Fatalf("PreviewBulkPromote same: %v", err)
	}
	if prevSame.Cohorts[0].ErrorCode == nil || *prevSame.Cohorts[0].ErrorCode != academic.ErrCodeAlreadyInTargetGroup {
		t.Fatalf("expected ALREADY_IN_TARGET_GROUP, got %+v", prevSame.Cohorts[0])
	}

	// Negative preview: INVALID_DATE_RANGE when source_close_date < source.effective_from.
	prevBadDate, err := svc.PreviewBulkPromote(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs:    []uuid.UUID{s1.ID},
		TierOverrides:     map[string]*string{"semester": strPtr("S2")},
		EffectiveAt:       promoteAt,
		CloseSourceGroups: true,
		SourceCloseDate:   func() *time.Time { d := effFrom.AddDate(0, 0, -5); return &d }(),
	})
	if err != nil {
		t.Fatalf("PreviewBulkPromote bad date: %v", err)
	}
	if prevBadDate.Cohorts[0].ErrorCode == nil || *prevBadDate.Cohorts[0].ErrorCode != academic.ErrCodeInvalidDateRange {
		t.Fatalf("expected INVALID_DATE_RANGE, got %+v", prevBadDate.Cohorts[0])
	}

	// Valid preview with 1 excluded student (student 1) and 1 ineligible student (student 54).
	prev, err := svc.PreviewBulkPromote(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{s1.ID},
		TierValueMap: &academic.TierValueMapRule{
			TierKey: "semester",
			Mapping: map[string]string{"S1": "S2"},
		},
		EffectiveAt:        promoteAt,
		ExcludedStudentIDs: []uuid.UUID{students[1].ID},
	})
	if err != nil {
		t.Fatalf("PreviewBulkPromote valid: %v", err)
	}
	if prev.Totals.Cohorts != 1 || prev.Totals.Eligible != 53 || prev.Totals.Excluded != 1 || prev.Totals.Ineligible != 1 {
		t.Fatalf("unexpected preview totals: %+v", prev.Totals)
	}
	if len(prev.IneligibleStudents) != 1 || prev.IneligibleStudents[0].StudentID != students[54].ID {
		t.Fatalf("expected only student 54 in ineligible_students, got %+v", prev.IneligibleStudents)
	}
	if len(prev.AutoCreateGroups) != 1 {
		t.Fatalf("expected 1 auto_create_group, got %d", len(prev.AutoCreateGroups))
	}

	// Execute without confirm_auto_create_groups -> 409 AUTO_CREATE_CONFIRMATION_REQUIRED.
	_, err = svc.BulkPromoteCohorts(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{s1.ID},
		TierValueMap: &academic.TierValueMapRule{
			TierKey: "semester",
			Mapping: map[string]string{"S1": "S2"},
		},
		EffectiveAt:             promoteAt,
		ExcludedStudentIDs:      []uuid.UUID{students[1].ID},
		ConfirmAutoCreateGroups: false,
	})
	if domErr, ok := academic.AsError(err); !ok || domErr.Code != academic.ErrCodeAutoCreateConfirmationRequired || domErr.Status != http.StatusConflict {
		t.Fatalf("expected 409 AUTO_CREATE_CONFIRMATION_REQUIRED, got %v", err)
	}

	// Execute with confirm_auto_create_groups=true: hold hierarchy advisory lock while concluding
	// student 12 after plan build so chunk 1 hits a mid-chunk conflict, rolls back chunk 1,
	// replays 50 rows in independent TXs (0 SAVEPOINTs), promotes 52 total, excludes 1, and
	// records 2 failures (student 54 ineligible + student 12 concurrent conclude).
	lockConn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire lock conn: %v", err)
	}
	if _, err := lockConn.Exec(ctx, `SELECT pg_advisory_lock(hashtext('academic_hierarchy_levels'))`); err != nil {
		lockConn.Release()
		t.Fatalf("acquire session advisory lock: %v", err)
	}

	type promoteOutcome struct {
		res academic.BulkPromoteResult
		err error
	}
	outcomeCh := make(chan promoteOutcome, 1)
	go func() {
		r, e := svc.BulkPromoteCohorts(ctx, viewer, academic.BulkPromoteInput{
			SourceGroupIDs: []uuid.UUID{s1.ID},
			TierValueMap: &academic.TierValueMapRule{
				TierKey: "semester",
				Mapping: map[string]string{"S1": "S2"},
			},
			EffectiveAt:             promoteAt,
			ExcludedStudentIDs:      []uuid.UUID{students[1].ID},
			ConfirmAutoCreateGroups: true,
		})
		outcomeCh <- promoteOutcome{res: r, err: e}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		if qErr := pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`).Scan(&waiting); qErr != nil {
			lockConn.Release()
			t.Fatalf("poll pg_locks: %v", qErr)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			lockConn.Release()
			t.Fatalf("timed out waiting for BulkPromoteCohorts to block on advisory lock")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if _, err := svc.ConcludePlacement(ctx, students[12].ID, promoteAt.Add(-1*time.Hour)); err != nil {
		lockConn.Release()
		t.Fatalf("concurrent ConcludePlacement on student 12: %v", err)
	}
	if _, err := lockConn.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('academic_hierarchy_levels'))`); err != nil {
		lockConn.Release()
		t.Fatalf("release session advisory lock: %v", err)
	}
	lockConn.Release()

	outcome := <-outcomeCh
	if outcome.err != nil {
		t.Fatalf("BulkPromoteCohorts execute: %v", outcome.err)
	}
	execRes := outcome.res
	if execRes.PromotedCount != 52 || execRes.ExcludedCount != 1 || execRes.FailedCount != 2 || len(execRes.CreatedGroups) != 1 {
		t.Fatalf("unexpected promote result: %+v", execRes)
	}
	s2 := execRes.CreatedGroups[0]

	// ExportRostersCSV on S2: verify UTF-8 BOM, OWASP formula neutralization on student 0, and PROGRESSION-ready headers.
	csvBody, err := svc.ExportRostersCSV(ctx, viewer, []uuid.UUID{s2.ID})
	if err != nil {
		t.Fatalf("ExportRostersCSV: %v", err)
	}
	if !strings.HasPrefix(csvBody, "\xEF\xBB\xBF") {
		t.Fatalf("expected UTF-8 BOM prefix on exported CSV")
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(csvBody, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatalf("parse exported CSV: %v", err)
	}
	if len(records) != 53 {
		t.Fatalf("expected header + 52 active students = 53 CSV rows, got %d", len(records))
	}
	wantHeader := []string{"enrollment_number", "email", "name", "college", "batch", "semester", "sub_batch", "effective_at", "effective_from", "effective_to"}
	if strings.Join(records[0], ",") != strings.Join(wantHeader, ",") {
		t.Fatalf("unexpected CSV header: %v", records[0])
	}
	foundSanitized := false
	for _, rec := range records[1:] {
		if rec[0] == "ENR-000" {
			if rec[2] != "'=CMD('calc')" {
				t.Fatalf("expected OWASP formula neutralization on name, got %q", rec[2])
			}
			foundSanitized = true
		}
	}
	if !foundSanitized {
		t.Fatalf("did not find ENR-000 in exported roster CSV")
	}

	// BulkConcludeCohorts on S2: exclude student 2, conclude remaining 51, and close S2.
	concludeAt := promoteAt.Add(12 * time.Hour)
	concRes, err := svc.BulkConcludeCohorts(ctx, viewer, academic.BulkConcludeInput{
		SourceGroupIDs:     []uuid.UUID{s2.ID},
		EffectiveAt:        concludeAt,
		ExcludedStudentIDs: []uuid.UUID{students[2].ID},
		CloseSourceGroups:  true,
	})
	if err != nil {
		t.Fatalf("BulkConcludeCohorts: %v", err)
	}
	if concRes.ConcludedCount != 51 || concRes.ExcludedCount != 1 || concRes.FailedCount != 0 || concRes.ClosedSourceCount != 1 {
		t.Fatalf("unexpected conclude result: %+v", concRes)
	}

	// BulkMapSubjectsToGroups: map 2 subjects onto 2 groups, then re-run idempotently.
	sub1, err := svc.CreateSubject(ctx, "CS201", "Data Structures")
	if err != nil {
		t.Fatalf("CreateSubject 1: %v", err)
	}
	sub2, err := svc.CreateSubject(ctx, "CS202", "Operating Systems")
	if err != nil {
		t.Fatalf("CreateSubject 2: %v", err)
	}
	map1, err := svc.BulkMapSubjectsToGroups(ctx, []uuid.UUID{sub1.ID, sub2.ID}, []uuid.UUID{s1.ID, s2.ID})
	if err != nil || map1.NewlyMappedCount != 4 || map1.TotalPairs != 4 {
		t.Fatalf("unexpected first BulkMapSubjectsToGroups: %+v err=%v", map1, err)
	}
	map2, err := svc.BulkMapSubjectsToGroups(ctx, []uuid.UUID{sub1.ID, sub2.ID}, []uuid.UUID{s1.ID, s2.ID})
	if err != nil || map2.NewlyMappedCount != 0 || map2.TotalPairs != 4 {
		t.Fatalf("unexpected second BulkMapSubjectsToGroups: %+v err=%v", map2, err)
	}
}

func TestCloseNowReopenActiveCountsOriginIntakeAndTimezoneBoundary(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	ctx := context.Background()

	svc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)

	_, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true, TierRole: academic.TierRoleStructural},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 3, Key: "semester", Label: "Semester", IsRequired: true, TierRole: academic.TierRoleTerm},
	})
	if err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}

	admin := seedPerson(t, pSvc, "Admin", "admin-close@test.edu", auth.RoleAdmin, "EMP-C1")
	viewer := auth.SessionPrincipal{PersonID: admin.ID, ActiveRole: auth.RoleAdmin}

	today := academic.NormalizeDate(time.Now().UTC())
	tomorrow := today.AddDate(0, 0, 1)
	yesterday := today.AddDate(0, 0, -1)

	gSameDay, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"batch":    strPtr("2025-2029"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("create gSameDay: %v", err)
	}
	gTarget, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"batch":    strPtr("2026-2030"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: yesterday,
	})
	if err != nil {
		t.Fatalf("create gTarget: %v", err)
	}
	gFuture, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"batch":    strPtr("2027-2031"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: tomorrow,
	})
	if err != nil {
		t.Fatalf("create gFuture: %v", err)
	}

	detainedStu := seedPerson(t, pSvc, "Detained Stu", "detained@test.edu", auth.RoleStudent, "ENR-DET-1")
	sameIntakeStu := seedPerson(t, pSvc, "Same Intake Stu", "same-intake@test.edu", auth.RoleStudent, "ENR-SAM-1")

	if _, err := svc.CreateInitialPlacement(ctx, detainedStu.ID, gSameDay.ID, time.Now().UTC().Add(-2*time.Hour), nil); err != nil {
		t.Fatalf("place detainedStu: %v", err)
	}
	if _, err := svc.CreateInitialPlacement(ctx, sameIntakeStu.ID, gTarget.ID, time.Now().UTC().Add(-2*time.Hour), nil); err != nil {
		t.Fatalf("place sameIntakeStu: %v", err)
	}

	// Reject close_now=true with future effective_to, and close_now=false without effective_to.
	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{gSameDay.ID}, true, &tomorrow); err == nil {
		t.Fatalf("expected 400 for close_now=true with future effective_to")
	} else if aErr, ok := academic.AsError(err); !ok || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected BAD_REQUEST for BulkCloseAcademicGroups close_now=true with future effective_to, got %v", err)
	}
	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{gSameDay.ID}, false, nil); err == nil {
		t.Fatalf("expected 400 for close_now=false without effective_to")
	} else if aErr, ok := academic.AsError(err); !ok || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected BAD_REQUEST for BulkCloseAcademicGroups close_now=false without effective_to, got %v", err)
	}

	// Close gSameDay on effective_from == today with close_now=true and nil effective_to.
	closeRes, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{gSameDay.ID}, true, nil)
	if err != nil || closeRes.UpdatedCount != 1 {
		t.Fatalf("expected close_now=true to close gSameDay, got %+v err=%v", closeRes, err)
	}

	// Verify closed_at != nil, effective_to == nil, lifecycle_state == CLOSED, active_student_count == 1 (membership untouched).
	detail, err := svc.GetAcademicGroupBySlug(ctx, viewer, gSameDay.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupBySlug: %v", err)
	}
	if detail.LifecycleState != academic.LifecycleClosed || detail.ClosedAt == nil || detail.EffectiveTo != nil || detail.ActiveStudentCount != 1 {
		t.Fatalf("unexpected closed gSameDay detail: %+v", detail)
	}

	// Filter CLOSED cohorts with has_active_students=true vs false.
	hasTrue := true
	withActive, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{
		Lifecycle:         academic.LifecycleClosed,
		HasActiveStudents: &hasTrue,
	})
	if err != nil || len(withActive.Items) != 1 || withActive.Items[0].ID != gSameDay.ID || withActive.TotalCount != 1 {
		t.Fatalf("expected 1 CLOSED group with active students, got %+v err=%v", withActive, err)
	}

	// UpdateAcademicGroup: close NOT_STARTED group, reject contradictory flags & invalid range, reopen gSameDay.
	if _, err := svc.UpdateAcademicGroup(ctx, gFuture.Slug, academic.UpdateAcademicGroupInput{
		CloseNow: true, ClearClosedAt: true,
	}); err == nil {
		t.Fatalf("expected 400 for contradictory close_now + clear_closed_at")
	}
	if _, err := svc.UpdateAcademicGroup(ctx, gFuture.Slug, academic.UpdateAcademicGroupInput{
		EffectiveTo: &today,
	}); err == nil {
		t.Fatalf("expected 400 INVALID_DATE_RANGE when effective_to < effective_from")
	} else if aErr, ok := academic.AsError(err); !ok || aErr.Code != academic.ErrCodeInvalidDateRange {
		t.Fatalf("expected INVALID_DATE_RANGE, got %v", err)
	}
	if _, err := svc.UpdateAcademicGroup(ctx, gFuture.Slug, academic.UpdateAcademicGroupInput{
		CloseNow: true, EffectiveTo: &tomorrow,
	}); err == nil {
		t.Fatalf("expected 400 BAD_REQUEST when close_now=true and effective_to is in the future")
	} else if aErr, ok := academic.AsError(err); !ok || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected BAD_REQUEST for close_now + future effective_to, got %v", err)
	}
	closedFuture, err := svc.UpdateAcademicGroup(ctx, gFuture.Slug, academic.UpdateAcademicGroupInput{CloseNow: true})
	if err != nil || closedFuture.LifecycleState != academic.LifecycleClosed || closedFuture.ClosedAt == nil {
		t.Fatalf("expected gFuture closed via UpdateAcademicGroup, got %+v err=%v", closedFuture, err)
	}

	// Closing immediately on an OPEN cohort/special group that already has a future effective_to must succeed when effective_to is omitted.
	gScheduled, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"batch":    strPtr("2031-2035"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: today,
		EffectiveTo:   &tomorrow,
	})
	if err != nil {
		t.Fatalf("create gScheduled: %v", err)
	}
	closedSched, err := svc.UpdateAcademicGroup(ctx, gScheduled.Slug, academic.UpdateAcademicGroupInput{CloseNow: true})
	if err != nil || closedSched.LifecycleState != academic.LifecycleClosed || closedSched.ClosedAt == nil || closedSched.EffectiveTo == nil || !closedSched.EffectiveTo.Equal(tomorrow) {
		t.Fatalf("expected gScheduled closed via close_now keeping existing effective_to, got %+v err=%v", closedSched, err)
	}
	sgSched, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Scheduled Guild",
		EffectiveFrom: today,
		EffectiveTo:   &tomorrow,
	})
	if err != nil {
		t.Fatalf("create sgSched: %v", err)
	}
	closedSGSched, err := svc.UpdateSpecialGroup(ctx, sgSched.Slug, academic.UpdateSpecialGroupInput{CloseNow: true})
	if err != nil || closedSGSched.LifecycleState != academic.LifecycleClosed || closedSGSched.ClosedAt == nil || closedSGSched.EffectiveTo == nil || !closedSGSched.EffectiveTo.Equal(tomorrow) {
		t.Fatalf("expected sgSched closed via close_now keeping existing effective_to, got %+v err=%v", closedSGSched, err)
	}

	// Reopen gSameDay, then close again with EffectiveTo=nil so BulkPromoteCohorts preservation is verified.
	reopened, err := svc.UpdateAcademicGroup(ctx, gSameDay.Slug, academic.UpdateAcademicGroupInput{ClearClosedAt: true})
	if err != nil || reopened.LifecycleState != academic.LifecycleOpen || reopened.ClosedAt != nil {
		t.Fatalf("expected gSameDay reopened, got %+v err=%v", reopened, err)
	}
	if _, err := svc.UpdateAcademicGroup(ctx, gSameDay.Slug, academic.UpdateAcademicGroupInput{
		ClearEffectiveTo: true, CloseNow: true,
	}); err != nil {
		t.Fatalf("re-close gSameDay with effective_to=nil: %v", err)
	}

	// BulkPromoteCohorts from CLOSED gSameDay into OPEN gTarget (batch 2025-2029 -> 2026-2030) with CloseSourceGroups=true
	// must succeed and preserve gSameDay's existing nil effective_to.
	promRes, err := svc.BulkPromoteCohorts(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs:    []uuid.UUID{gSameDay.ID},
		TierOverrides:     map[string]*string{"batch": strPtr("2026-2030")},
		EffectiveAt:       time.Now().UTC().Add(-30 * time.Minute),
		CloseSourceGroups: true,
		SourceCloseDate:   &today,
	})
	if err != nil || promRes.PromotedCount != 1 {
		t.Fatalf("expected BulkPromoteCohorts from CLOSED source to promote 1 detained student, got %+v err=%v", promRes, err)
	}
	gSameDayAfter, err := svc.GetAcademicGroupBySlug(ctx, viewer, gSameDay.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupBySlug(gSameDay) after promote: %v", err)
	}
	if gSameDayAfter.EffectiveTo != nil {
		t.Fatalf("expected CLOSED gSameDay effective_to to remain nil after BulkPromoteCohorts, got %v", gSameDayAfter.EffectiveTo)
	}

	// Verify CloseAcademicGroupsEffectiveToBatch preservation on BulkConcludeCohorts when source cohort is already CLOSED.
	gConcClosed, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"batch":    strPtr("2024-2028"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: yesterday.AddDate(0, 0, -5),
	})
	if err != nil {
		t.Fatalf("create gConcClosed: %v", err)
	}
	concStu := seedPerson(t, pSvc, "Conclude Closed Stu", "conc-closed@test.edu", auth.RoleStudent, "ENR-CONC-1")
	if _, err := svc.CreateInitialPlacement(ctx, concStu.ID, gConcClosed.ID, time.Now().UTC().Add(-2*time.Hour), nil); err != nil {
		t.Fatalf("place concStu: %v", err)
	}
	if _, err := svc.UpdateAcademicGroup(ctx, gConcClosed.Slug, academic.UpdateAcademicGroupInput{
		EffectiveTo: &yesterday, CloseNow: true,
	}); err != nil {
		t.Fatalf("close gConcClosed with effective_to=yesterday: %v", err)
	}
	concRes, err := svc.BulkConcludeCohorts(ctx, viewer, academic.BulkConcludeInput{
		SourceGroupIDs:    []uuid.UUID{gConcClosed.ID},
		EffectiveAt:       time.Now().UTC().Add(-30 * time.Minute),
		CloseSourceGroups: true,
		SourceCloseDate:   &today,
	})
	if err != nil || concRes.ConcludedCount != 1 {
		t.Fatalf("expected BulkConcludeCohorts to conclude 1 student, got %+v err=%v", concRes, err)
	}
	gConcClosedAfter, err := svc.GetAcademicGroupBySlug(ctx, viewer, gConcClosed.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupBySlug(gConcClosed) after conclude: %v", err)
	}
	if gConcClosedAfter.EffectiveTo == nil || !gConcClosedAfter.EffectiveTo.Equal(yesterday) {
		t.Fatalf("expected CLOSED gConcClosed effective_to preserved as %s, got %v", yesterday.Format("2006-01-02"), gConcClosedAfter.EffectiveTo)
	}

	// Check origin_intake on gTarget roster: detainedStu -> "2025-2029", sameIntakeStu -> nil.
	roster, err := svc.GetAcademicGroupRoster(ctx, viewer, gTarget.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupRoster: %v", err)
	}
	originByStudent := map[uuid.UUID]*string{}
	for _, m := range roster.Members {
		originByStudent[m.StudentID] = m.OriginIntake
	}
	if originByStudent[detainedStu.ID] == nil || *originByStudent[detainedStu.ID] != "2025-2029" {
		t.Fatalf("expected detainedStu origin_intake='2025-2029', got %v", originByStudent[detainedStu.ID])
	}
	if originByStudent[sameIntakeStu.ID] != nil {
		t.Fatalf("expected sameIntakeStu origin_intake=nil, got %v", *originByStudent[sameIntakeStu.ID])
	}

	// Non-UTC timezone boundary check: compare Pacific/Kiritimati (UTC+14) vs Pacific/Niue (UTC-11) which are 25h apart.
	locPlus14, _ := time.LoadLocation("Pacific/Kiritimati")
	locMinus11, _ := time.LoadLocation("Pacific/Niue")
	todayPlus14 := academic.NormalizeDate(time.Now().In(locPlus14))
	todayMinus11 := academic.NormalizeDate(time.Now().In(locMinus11))
	if todayPlus14.Equal(todayMinus11) {
		t.Fatalf("expected Pacific/Kiritimati and Pacific/Niue calendar dates to differ")
	}
	svcPlus14 := academic.NewService(pool, locPlus14)
	svcMinus11 := academic.NewService(pool, locMinus11)
	gEdge, err := svcPlus14.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"batch":    strPtr("2028-2032"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: todayPlus14,
	})
	if err != nil {
		t.Fatalf("create gEdge: %v", err)
	}
	if gEdge.LifecycleState != academic.LifecycleOpen {
		t.Fatalf("expected gEdge OPEN in Pacific/Kiritimati, got %s", gEdge.LifecycleState)
	}
	gEdgeFromMinus11, err := svcMinus11.GetAcademicGroupBySlug(ctx, viewer, gEdge.Slug)
	if err != nil {
		t.Fatalf("get gEdge in Pacific/Niue: %v", err)
	}
	if gEdgeFromMinus11.LifecycleState != academic.LifecycleNotStarted {
		t.Fatalf("expected gEdge NOT_STARTED in Pacific/Niue, got %s", gEdgeFromMinus11.LifecycleState)
	}

	// Pure calendar DATE inputs parsed at midnight UTC must not shift backward 1 day in negative-UTC-offset timezones.
	exactFrom := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	exactTo := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)
	gNegTZ, err := svcMinus11.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  strPtr("LIT"),
			"batch":    strPtr("2029-2033"),
			"semester": strPtr("S1"),
		},
		EffectiveFrom: exactFrom,
		EffectiveTo:   &exactTo,
	})
	if err != nil {
		t.Fatalf("create gNegTZ in Pacific/Niue: %v", err)
	}
	if gNegTZ.EffectiveFrom.Format("2006-01-02") != "2026-06-15" || gNegTZ.EffectiveTo == nil || gNegTZ.EffectiveTo.Format("2006-01-02") != "2026-06-20" {
		t.Fatalf("expected exact YYYY-MM-DD preserved in Pacific/Niue create, got from=%s to=%v", gNegTZ.EffectiveFrom.Format("2006-01-02"), gNegTZ.EffectiveTo)
	}
	updatedFrom := time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC)
	updatedTo := time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC)
	gNegTZUpd, err := svcMinus11.UpdateAcademicGroup(ctx, gNegTZ.Slug, academic.UpdateAcademicGroupInput{
		EffectiveFrom: &updatedFrom,
		EffectiveTo:   &updatedTo,
	})
	if err != nil {
		t.Fatalf("update gNegTZ in Pacific/Niue: %v", err)
	}
	if gNegTZUpd.EffectiveFrom.Format("2006-01-02") != "2026-06-16" || gNegTZUpd.EffectiveTo == nil || gNegTZUpd.EffectiveTo.Format("2006-01-02") != "2026-06-25" {
		t.Fatalf("expected exact YYYY-MM-DD preserved in Pacific/Niue update, got from=%s to=%v", gNegTZUpd.EffectiveFrom.Format("2006-01-02"), gNegTZUpd.EffectiveTo)
	}
}

func TestListSubjectsCrossCohortVisibilityAndForSessionStart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	ag1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": strPtr("LIT"), "degree": strPtr("B.Tech"), "branch": strPtr("CSE"),
			"batch": strPtr("2026-2030"), "semester": strPtr("S1"),
		},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create ag1: %v", err)
	}
	ag2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": strPtr("LIT"), "degree": strPtr("B.Tech"), "branch": strPtr("ECE"),
			"batch": strPtr("2026-2030"), "semester": strPtr("S1"),
		},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create ag2: %v", err)
	}

	sg1, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name: "AI Research Group", EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sg1: %v", err)
	}

	faculty := seedPerson(t, pSvc, "Faculty Owner", "fac-subj@test.edu", auth.RoleFaculty, "EMP-S01")
	guest := seedPerson(t, pSvc, "Guest Special", "guest-subj@test.edu", auth.RoleGuestInstructor, "EMP-S02")
	student := seedPerson(t, pSvc, "Student Viewer", "stu-subj@test.edu", auth.RoleStudent, "ENR-S03")

	subjA, err := svc.CreateSubject(ctx, "CS101", "Algorithms")
	if err != nil {
		t.Fatalf("create subjA: %v", err)
	}
	subjB, err := svc.CreateSubject(ctx, "EC201", "Digital Signals")
	if err != nil {
		t.Fatalf("create subjB: %v", err)
	}
	subjC, err := svc.CreateSubject(ctx, "MA301", "Linear Algebra")
	if err != nil {
		t.Fatalf("create subjC: %v", err)
	}

	// Map subjA -> [ag1, ag2], subjB -> [ag2], subjC -> [ag2] (student only in ag1 + sg1!).
	if _, err := svc.MapSubjectToGroups(ctx, subjA.ID, []uuid.UUID{ag1.ID, ag2.ID}); err != nil {
		t.Fatalf("map subjA: %v", err)
	}
	if _, err := svc.MapSubjectToGroups(ctx, subjB.ID, []uuid.UUID{ag2.ID}); err != nil {
		t.Fatalf("map subjB: %v", err)
	}
	if _, err := svc.MapSubjectToGroups(ctx, subjC.ID, []uuid.UUID{ag2.ID}); err != nil {
		t.Fatalf("map subjC: %v", err)
	}

	// Place student in ag1 at T-10d, with sub-batch A1 [T-5d, T-2d) and A2 [T-2d, NULL).
	tMinus10 := today.AddDate(0, 0, -10)
	tMinus5 := today.AddDate(0, 0, -5)
	tMinus3 := today.AddDate(0, 0, -3)
	tMinus2 := today.AddDate(0, 0, -2)
	placement, err := svc.CreateInitialPlacement(ctx, student.ID, ag1.ID, tMinus10, nil)
	if err != nil {
		t.Fatalf("place student in ag1: %v", err)
	}
	var sbA1, sbA2 uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO academic_sub_batches (academic_group_id, anchor_id, name) VALUES ($1, 'subsba11', 'A1') RETURNING id`,
		ag1.ID,
	).Scan(&sbA1); err != nil {
		t.Fatalf("insert sub-batch A1: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO academic_sub_batches (academic_group_id, anchor_id, name) VALUES ($1, 'subsba22', 'A2') RETURNING id`,
		ag1.ID,
	).Scan(&sbA2); err != nil {
		t.Fatalf("insert sub-batch A2: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO academic_sub_batch_memberships (academic_group_id, sub_batch_id, parent_membership_id, student_id, started_at, ended_at)
		 VALUES ($1, $2, $3, $4, $5, $6), ($1, $7, $3, $4, $6, NULL)`,
		ag1.ID, sbA1, placement.ID, student.ID, tMinus5, tMinus2, sbA2,
	); err != nil {
		t.Fatalf("insert sub-batch memberships: %v", err)
	}
	if _, err := svc.AddSpecialGroupMembers(ctx, sg1.Slug, []uuid.UUID{student.ID}); err != nil {
		t.Fatalf("add student to sg1: %v", err)
	}

	// Allocate guest to sg1 (SpecialGroup) ONLY (no AcademicGroup allocation yet).
	if _, err := svc.AddSpecialGroupInstructors(ctx, sg1.Slug, []uuid.UUID{guest.ID}); err != nil {
		t.Fatalf("allocate guest to sg1: %v", err)
	}

	guestViewer := auth.SessionPrincipal{PersonID: guest.ID, ActiveRole: auth.RoleGuestInstructor}
	stuViewer := auth.SessionPrincipal{PersonID: student.ID, ActiveRole: auth.RoleStudent}

	// 1) Guest with ForSessionStart=false sees 0 subjects initially.
	gList, err := svc.ListSubjects(ctx, guestViewer, academic.ListSubjectsFilter{})
	if err != nil || len(gList) != 0 {
		t.Fatalf("expected 0 subjects for guest without academic alloc or sessions, got %+v err=%v", gList, err)
	}

	// 2) Guest with ForSessionStart=true & IncludeGroupIDs=true sees all 3 subjects, with AcademicGroupIDs suppressed ([]).
	gStartList, err := svc.ListSubjects(ctx, guestViewer, academic.ListSubjectsFilter{
		IncludeGroupIDs: true,
		ForSessionStart: true,
	})
	if err != nil || len(gStartList) != 3 {
		t.Fatalf("expected 3 subjects for sg1-allocated guest with ForSessionStart=true, got %+v err=%v", gStartList, err)
	}
	for _, subj := range gStartList {
		if len(subj.AcademicGroupIDs) != 0 {
			t.Fatalf("expected suppressed academic_group_ids for guest ForSessionStart=true, got %+v", subj)
		}
	}

	// 3) Student with ForSessionStart=true MUST NOT bypass student visibility (only sees subjA from ag1, and only ag1.ID in AcademicGroupIDs).
	stuStartList, err := svc.ListSubjects(ctx, stuViewer, academic.ListSubjectsFilter{
		IncludeGroupIDs: true,
		ForSessionStart: true,
	})
	if err != nil || len(stuStartList) != 1 || stuStartList[0].ID != subjA.ID {
		t.Fatalf("expected student to see only subjA even with ForSessionStart=true, got %+v err=%v", stuStartList, err)
	}
	if len(stuStartList[0].AcademicGroupIDs) != 1 || stuStartList[0].AcademicGroupIDs[0] != ag1.ID {
		t.Fatalf("expected student academic_group_ids scoped to [ag1], got %+v", stuStartList[0].AcademicGroupIDs)
	}

	// 4) Create a SPECIAL teaching_session on sg1 tagged with subjB (which is only mapped to unallocated ag2).
	var specSessID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, instructor_id)
		 VALUES ('sessspec', 'Special Signals', 'SPECIAL', $1, $2) RETURNING id`,
		subjB.ID, guest.ID,
	).Scan(&specSessID); err != nil {
		t.Fatalf("insert special session: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO session_groups (session_id, group_type, special_group_id) VALUES ($1, 'SPECIAL', $2)`,
		specSessID, sg1.ID,
	); err != nil {
		t.Fatalf("insert special session group: %v", err)
	}

	// Now both guest (ForSessionStart=false) and student see subjB (cross-cohort!), while IncludeGroupIDs=true omits ag2.ID!
	gCross, err := svc.ListSubjects(ctx, guestViewer, academic.ListSubjectsFilter{IncludeGroupIDs: true})
	if err != nil || len(gCross) != 1 || gCross[0].ID != subjB.ID || len(gCross[0].AcademicGroupIDs) != 0 {
		t.Fatalf("expected guest to see subjB with empty academic_group_ids, got %+v err=%v", gCross, err)
	}
	stuCross, err := svc.ListSubjects(ctx, stuViewer, academic.ListSubjectsFilter{IncludeGroupIDs: true})
	if err != nil || len(stuCross) != 2 || stuCross[0].ID != subjA.ID || stuCross[1].ID != subjB.ID {
		t.Fatalf("expected student to see [subjA, subjB], got %+v err=%v", stuCross, err)
	}
	if len(stuCross[1].AcademicGroupIDs) != 0 {
		t.Fatalf("expected subjB academic_group_ids empty for student not in ag2, got %+v", stuCross[1].AcademicGroupIDs)
	}

	// 5) Sub-batch tenure on teaching_sessions: attach subjC to an A2 session created at T-3d (before student joined A2 at T-2d).
	var subSessID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, instructor_id, sub_batch_id, started_at, created_at)
		 VALUES ('sesssuba', 'Early A2 Lab', 'ACADEMIC', $1, $2, $3, $4, $4) RETURNING id`,
		subjC.ID, faculty.ID, sbA2, tMinus3,
	).Scan(&subSessID); err != nil {
		t.Fatalf("insert sub-batch session: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO session_groups (session_id, group_type, academic_group_id) VALUES ($1, 'ACADEMIC', $2)`,
		subSessID, ag1.ID,
	); err != nil {
		t.Fatalf("insert sub-batch session group: %v", err)
	}
	stuAfterSub, err := svc.ListSubjects(ctx, stuViewer, academic.ListSubjectsFilter{})
	if err != nil || len(stuAfterSub) != 2 {
		t.Fatalf("expected student still excluded from subjC on pre-switch A2 session, got %+v err=%v", stuAfterSub, err)
	}

	// 6) Guest allocated to ag1 (not ag2) with IncludeGroupIDs=true sees [subjA, subjB, subjC]
	// (subjA via ag1 mapping, subjB via sg1 session, subjC via ag1 session), with AcademicGroupIDs=[ag1] on subjA and [] on subjB/subjC.
	if _, err := svc.BulkAssignInstructors(ctx, []uuid.UUID{ag1.ID}, []uuid.UUID{guest.ID}); err != nil {
		t.Fatalf("assign guest to ag1: %v", err)
	}
	gAlloc, err := svc.ListSubjects(ctx, guestViewer, academic.ListSubjectsFilter{IncludeGroupIDs: true})
	if err != nil || len(gAlloc) != 3 || gAlloc[0].ID != subjA.ID || gAlloc[1].ID != subjB.ID || gAlloc[2].ID != subjC.ID {
		t.Fatalf("expected guest to see [subjA, subjB, subjC], got %+v err=%v", gAlloc, err)
	}
	if len(gAlloc[0].AcademicGroupIDs) != 1 || gAlloc[0].AcademicGroupIDs[0] != ag1.ID {
		t.Fatalf("expected guest subjA academic_group_ids=[ag1], got %+v", gAlloc[0].AcademicGroupIDs)
	}
	if len(gAlloc[1].AcademicGroupIDs) != 0 || len(gAlloc[2].AcademicGroupIDs) != 0 {
		t.Fatalf("expected unallocated ag2 omitted from subjB/subjC academic_group_ids, got %+v", gAlloc)
	}

	// 7) Revoke sg1 allocation and ag1 allocation -> ForSessionStart=true returns 0 subjects for unallocated guest.
	if err := svc.RevokeSpecialGroupInstructor(ctx, sg1.Slug, guest.ID); err != nil {
		t.Fatalf("revoke sg1: %v", err)
	}
	if err := svc.RevokeAcademicGroupInstructor(ctx, ag1.Slug, guest.ID); err != nil {
		t.Fatalf("revoke ag1: %v", err)
	}
	gRevoked, err := svc.ListSubjects(ctx, guestViewer, academic.ListSubjectsFilter{ForSessionStart: true})
	if err != nil || len(gRevoked) != 0 {
		t.Fatalf("expected 0 subjects for unallocated guest even with ForSessionStart=true, got %+v err=%v", gRevoked, err)
	}
}

func TestSubBatchesCRUDPlacementsCorrectionAndParentExitCoupling(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	past := today.AddDate(0, -3, 0)

	g1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": strPtr("LIT"), "degree": strPtr("B.Tech"), "branch": strPtr("CSE"),
			"batch": strPtr("2024-2028"), "semester": strPtr("S4"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create g1: %v", err)
	}
	g2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": strPtr("LIT"), "degree": strPtr("B.Tech"), "branch": strPtr("IT"),
			"batch": strPtr("2024-2028"), "semester": strPtr("S4"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create g2: %v", err)
	}
	gNext, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": strPtr("LIT"), "degree": strPtr("B.Tech"), "branch": strPtr("IT"),
			"batch": strPtr("2024-2028"), "semester": strPtr("S5"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create gNext: %v", err)
	}

	stu1 := seedPerson(t, pSvc, "Stu One", "sb-stu1@test.edu", auth.RoleStudent, "ENR-SB-1")
	stu2 := seedPerson(t, pSvc, "Stu Two", "sb-stu2@test.edu", auth.RoleStudent, "ENR-SB-2")
	stu3 := seedPerson(t, pSvc, "Stu Three", "sb-stu3@test.edu", auth.RoleStudent, "ENR-SB-3")
	stuOut := seedPerson(t, pSvc, "Stu Out", "sb-stuout@test.edu", auth.RoleStudent, "ENR-SB-OUT")
	guestAlloc := seedPerson(t, pSvc, "Guest Alloc", "sb-guest-in@test.edu", auth.RoleGuestInstructor, "EMP-SB-1")
	guestUnalloc := seedPerson(t, pSvc, "Guest Unalloc", "sb-guest-out@test.edu", auth.RoleGuestInstructor, "EMP-SB-2")
	fac := seedPerson(t, pSvc, "Faculty Viewer", "sb-fac@test.edu", auth.RoleFaculty, "EMP-SB-3")
	admin := auth.SessionPrincipal{PersonID: uuid.New(), ActiveRole: auth.RoleAdmin}

	if _, err := svc.BulkAssignInstructors(ctx, []uuid.UUID{g1.ID}, []uuid.UUID{guestAlloc.ID}); err != nil {
		t.Fatalf("BulkAssignInstructors: %v", err)
	}

	// CreateSubBatch validations: blank & __none__ -> 400; duplicate -> 409; valid A1, A2 -> 201.
	for _, bad := range []string{"", "   ", "__none__", "__NONE__"} {
		_, err := svc.CreateSubBatch(ctx, g1.Slug, bad)
		if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
			t.Fatalf("expected 400 BAD_REQUEST for sub-batch name %q, got %v", bad, err)
		}
	}
	sbA1, err := svc.CreateSubBatch(ctx, g1.Slug, "A1")
	if err != nil {
		t.Fatalf("CreateSubBatch A1: %v", err)
	}
	if len(sbA1.AnchorID) != 8 || sbA1.Name != "A1" || sbA1.ActiveStudentCount != 0 {
		t.Fatalf("unexpected sbA1: %+v", sbA1)
	}
	_, err = svc.CreateSubBatch(ctx, g1.Slug, " a1 ")
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeSubBatchAlreadyExists {
		t.Fatalf("expected 409 SUB_BATCH_ALREADY_EXISTS, got %v", err)
	}
	sbA2, err := svc.CreateSubBatch(ctx, g1.Slug, "A2")
	if err != nil {
		t.Fatalf("CreateSubBatch A2: %v", err)
	}
	sbG2, err := svc.CreateSubBatch(ctx, g2.Slug, "B1")
	if err != nil {
		t.Fatalf("CreateSubBatch B1 on g2: %v", err)
	}

	// UpdateSubBatch: blank/duplicate/not-found vs rename.
	_, err = svc.UpdateSubBatch(ctx, g1.Slug, sbA2.ID, " __none__ ")
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 on UpdateSubBatch __none__, got %v", err)
	}
	_, err = svc.UpdateSubBatch(ctx, g1.Slug, sbA2.ID, "a1")
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate UpdateSubBatch, got %v", err)
	}
	_, err = svc.UpdateSubBatch(ctx, g1.Slug, sbG2.ID, "X1")
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-group UpdateSubBatch, got %v", err)
	}
	sbA2, err = svc.UpdateSubBatch(ctx, g1.Slug, sbA2.ID, "A2 Lab")
	if err != nil || sbA2.Name != "A2 Lab" {
		t.Fatalf("expected rename to A2 Lab, got %+v err=%v", sbA2, err)
	}

	// CreateInitialPlacement with wrong-group sub_batch_id -> 400; valid -> creates child membership & sets SubBatch.
	t1 := today.AddDate(0, 0, -20).Truncate(time.Second)
	t2 := today.AddDate(0, 0, -10).Truncate(time.Second)
	t3 := today.AddDate(0, 0, -5).Truncate(time.Second)
	t4 := today.AddDate(0, 0, -2).Truncate(time.Second)

	_, err = svc.CreateInitialPlacement(ctx, stu1.ID, g1.ID, t1, &sbG2.ID)
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong-group sub_batch_id on CreateInitialPlacement, got %v", err)
	}
	p1, err := svc.CreateInitialPlacement(ctx, stu1.ID, g1.ID, t1, &sbA1.ID)
	if err != nil {
		t.Fatalf("CreateInitialPlacement stu1 with A1: %v", err)
	}
	if p1.SubBatch == nil || p1.SubBatch.ID != sbA1.ID || p1.SubBatch.Name != "A1" {
		t.Fatalf("expected SubBatch A1 on placement, got %+v", p1.SubBatch)
	}
	if _, err := svc.CreateInitialPlacement(ctx, stu2.ID, g1.ID, t1, nil); err != nil {
		t.Fatalf("CreateInitialPlacement stu2: %v", err)
	}
	if _, err := svc.CreateInitialPlacement(ctx, stu3.ID, g1.ID, t1, &sbA1.ID); err != nil {
		t.Fatalf("CreateInitialPlacement stu3: %v", err)
	}

	// ListSubBatches RBAC visibility & active_student_count.
	for _, viewer := range []auth.SessionPrincipal{
		admin,
		{PersonID: fac.ID, ActiveRole: auth.RoleFaculty},
		{PersonID: guestAlloc.ID, ActiveRole: auth.RoleGuestInstructor},
		{PersonID: stu1.ID, ActiveRole: auth.RoleStudent},
	} {
		list, lErr := svc.ListSubBatches(ctx, viewer, g1.Slug)
		if lErr != nil || len(list) != 2 || list[0].ActiveStudentCount != 2 || list[1].ActiveStudentCount != 0 {
			t.Fatalf("unexpected ListSubBatches for %s: %+v err=%v", viewer.ActiveRole, list, lErr)
		}
	}
	for _, denied := range []auth.SessionPrincipal{
		{PersonID: guestUnalloc.ID, ActiveRole: auth.RoleGuestInstructor},
		{PersonID: stuOut.ID, ActiveRole: auth.RoleStudent},
	} {
		_, lErr := svc.ListSubBatches(ctx, denied, g1.Slug)
		if aErr, ok := academic.AsError(lErr); !ok || aErr.Status != http.StatusForbidden {
			t.Fatalf("expected 403 ListSubBatches for %s, got %v", denied.ActiveRole, lErr)
		}
	}

	// AssignSubBatchMemberships validation & switching.
	if _, err := svc.AssignSubBatchMemberships(ctx, g1.Slug, nil, nil); err == nil {
		t.Fatalf("expected 400 on empty assignments")
	}
	if _, err := svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu1.ID, SubBatchID: &sbA2.ID},
		{StudentID: stu1.ID, SubBatchID: &sbA1.ID},
	}, &t2); err == nil {
		t.Fatalf("expected 400 on duplicate student_id")
	}
	_, err = svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stuOut.ID, SubBatchID: &sbA1.ID},
	}, &t2)
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeNoActivePlacement {
		t.Fatalf("expected 409 NO_ACTIVE_PLACEMENT, got %v", err)
	}
	beforeParent := t1.Add(-time.Hour)
	_, err = svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu2.ID, SubBatchID: &sbA1.ID},
	}, &beforeParent)
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL when effective_at < parent.started_at, got %v", err)
	}
	// stu1 already in A1 at t1 -> switching to A2 Lab at t1 (<= t1) must fail.
	_, err = svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu1.ID, SubBatchID: &sbA2.ID},
	}, &t1)
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL when effective_at <= active_sbm.started_at, got %v", err)
	}

	// Valid batch assign at t2: stu1 switches A1->A2 Lab (updated), stu2 assigned A1 (updated), stu3 already A1 (skipped).
	assignRes, err := svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu1.ID, SubBatchID: &sbA2.ID},
		{StudentID: stu2.ID, SubBatchID: &sbA1.ID},
		{StudentID: stu3.ID, SubBatchID: &sbA1.ID},
	}, &t2)
	if err != nil || assignRes.UpdatedCount != 2 || assignRes.SkippedCount != 1 {
		t.Fatalf("unexpected AssignSubBatchMemberships result: %+v err=%v", assignRes, err)
	}

	// Verify roster SubBatch and CSV sub_batch column.
	roster, err := svc.GetAcademicGroupRoster(ctx, admin, g1.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupRoster: %v", err)
	}
	byStu := make(map[uuid.UUID]academic.RosterMember)
	for _, m := range roster.Members {
		byStu[m.StudentID] = m
	}
	if byStu[stu1.ID].SubBatch == nil || byStu[stu1.ID].SubBatch.ID != sbA2.ID || byStu[stu1.ID].SubBatch.Name != "A2 Lab" {
		t.Fatalf("expected stu1 active sub-batch A2 Lab, got %+v", byStu[stu1.ID].SubBatch)
	}
	_, csvBody, err := svc.ExportAcademicGroupRosterCSV(ctx, admin, g1.Slug)
	if err != nil {
		t.Fatalf("ExportAcademicGroupRosterCSV: %v", err)
	}
	csvRecs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(csvBody, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil || len(csvRecs) != 4 {
		t.Fatalf("unexpected exported csv rows: len=%d err=%v", len(csvRecs), err)
	}
	subIdx := -1
	for i, h := range csvRecs[0] {
		if h == "sub_batch" {
			subIdx = i
			break
		}
	}
	if subIdx < 0 {
		t.Fatalf("missing sub_batch column in CSV header: %v", csvRecs[0])
	}
	sawA2Lab := false
	for _, rec := range csvRecs[1:] {
		if rec[0] == "ENR-SB-1" && rec[subIdx] == "A2 Lab" {
			sawA2Lab = true
		}
	}
	if !sawA2Lab {
		t.Fatalf("expected ENR-SB-1 to have sub_batch A2 Lab in CSV: %+v", csvRecs)
	}

	// CorrectionPlacement edge cases:
	// 1) both sub_batch_id and clear_sub_batch -> 400.
	_, err = svc.CorrectionPlacement(ctx, stu1.ID, g1.ID, academic.CorrectionPlacementOptions{
		SubBatchID: &sbA1.ID, ClearSubBatch: true,
	})
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 when both sub_batch_id and clear_sub_batch set, got %v", err)
	}
	// 2) same-group correction without sub-batch options preserves active sub-batch A2 Lab!
	corrKeep, err := svc.CorrectionPlacement(ctx, stu1.ID, g1.ID, academic.CorrectionPlacementOptions{})
	if err != nil || corrKeep.SubBatch == nil || corrKeep.SubBatch.ID != sbA2.ID {
		t.Fatalf("expected same-group correction without options to preserve A2 Lab, got %+v err=%v", corrKeep, err)
	}
	// 3) same-group swap to A1 preserves active sbm.started_at == t2!
	corrSwap, err := svc.CorrectionPlacement(ctx, stu1.ID, g1.ID, academic.CorrectionPlacementOptions{SubBatchID: &sbA1.ID})
	if err != nil || corrSwap.SubBatch == nil || corrSwap.SubBatch.ID != sbA1.ID {
		t.Fatalf("expected same-group swap to A1, got %+v err=%v", corrSwap, err)
	}
	var swappedStart time.Time
	if err := pool.QueryRow(ctx, `SELECT started_at FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2 AND ended_at IS NULL`, stu1.ID, g1.ID).Scan(&swappedStart); err != nil {
		t.Fatalf("query swapped started_at: %v", err)
	}
	if !swappedStart.UTC().Equal(t2) {
		t.Fatalf("expected same-group correction swap to preserve started_at=%v, got %v", t2, swappedStart)
	}
	// 4) same-group clear_sub_batch deletes active row.
	corrClear, err := svc.CorrectionPlacement(ctx, stu1.ID, g1.ID, academic.CorrectionPlacementOptions{ClearSubBatch: true})
	if err != nil || corrClear.SubBatch != nil {
		t.Fatalf("expected clear_sub_batch to remove active sub-batch, got %+v err=%v", corrClear, err)
	}
	// 5) cross-group move (stu2 in g1/A1 -> g2/B1): deletes old child sub-batch before updating parent group_id!
	corrMove, err := svc.CorrectionPlacement(ctx, stu2.ID, g2.ID, academic.CorrectionPlacementOptions{SubBatchID: &sbG2.ID})
	if err != nil || corrMove.AcademicGroupID != g2.ID || corrMove.SubBatch == nil || corrMove.SubBatch.ID != sbG2.ID || !corrMove.StartedAt.Equal(t1) {
		t.Fatalf("expected cross-group correction move g1->g2 with B1 preserving started_at=%v, got %+v err=%v", t1, corrMove, err)
	}

	// Parent-exit coupling:
	// stu1 assign A1 at t3, then TransitionPlacement at <= t3 -> 400; TransitionPlacement at t4 -> closes child at t4!
	if _, err := svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu1.ID, SubBatchID: &sbA1.ID},
	}, &t3); err != nil {
		t.Fatalf("assign stu1 A1 at t3: %v", err)
	}
	_, err = svc.TransitionPlacement(ctx, stu1.ID, gNext.ID, t3, nil)
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL when TransitionPlacement <= active sbm started_at, got %v", err)
	}
	if _, err := svc.TransitionPlacement(ctx, stu1.ID, gNext.ID, t4, nil); err != nil {
		t.Fatalf("TransitionPlacement stu1 at t4: %v", err)
	}
	var stu1EndedAt time.Time
	if err := pool.QueryRow(ctx, `SELECT ended_at FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2 ORDER BY started_at DESC LIMIT 1`, stu1.ID, g1.ID).Scan(&stu1EndedAt); err != nil {
		t.Fatalf("query stu1 closed sub-batch: %v", err)
	}
	if !stu1EndedAt.UTC().Equal(t4) {
		t.Fatalf("expected TransitionPlacement to close active sub-batch at %v, got %v", t4, stu1EndedAt)
	}

	// ConcludePlacement <= active sbm started_at -> 400; valid > started_at -> closes child at effective_at.
	if _, err := svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu3.ID, SubBatchID: &sbA2.ID},
	}, &t3); err != nil {
		t.Fatalf("assign stu3 A2 Lab at t3: %v", err)
	}
	_, err = svc.ConcludePlacement(ctx, stu3.ID, t3)
	if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL when ConcludePlacement <= active sbm started_at, got %v", err)
	}
	if _, err := svc.ConcludePlacement(ctx, stu3.ID, t4); err != nil {
		t.Fatalf("ConcludePlacement stu3 at t4: %v", err)
	}
	var stu3EndedAt time.Time
	if err := pool.QueryRow(ctx, `SELECT ended_at FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2 AND sub_batch_id = $3`, stu3.ID, g1.ID, sbA2.ID).Scan(&stu3EndedAt); err != nil {
		t.Fatalf("query stu3 closed sub-batch: %v", err)
	}
	if !stu3EndedAt.UTC().Equal(t4) {
		t.Fatalf("expected ConcludePlacement to close active sub-batch at %v, got %v", t4, stu3EndedAt)
	}

	// BulkPromoteCohorts / BulkConcludeCohorts parent-exit coupling:
	// stu2 is in g2 with active sub-batch sbG2 (started_at = t1). Add stu4 in g2 with sub-batch starting at t3.
	stu4 := seedPerson(t, pSvc, "Stu Four", "sb-stu4@test.edu", auth.RoleStudent, "ENR-SB-4")
	if _, err := svc.CreateInitialPlacement(ctx, stu4.ID, g2.ID, t1, nil); err != nil {
		t.Fatalf("place stu4: %v", err)
	}
	if _, err := svc.AssignSubBatchMemberships(ctx, g2.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu4.ID, SubBatchID: &sbG2.ID},
	}, &t3); err != nil {
		t.Fatalf("assign stu4 sbG2 at t3: %v", err)
	}
	// BulkPromote g2 at t3: stu2 (sbm started t1 < t3) is eligible & promoted (closing sbG2 at t3); stu4 (sbm started t3 == t3) is ineligible!
	bulkProm, err := svc.BulkPromoteCohorts(ctx, admin, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{g2.ID},
		TierOverrides:  map[string]*string{"semester": strPtr("S5")},
		EffectiveAt:    t3,
	})
	if err != nil || bulkProm.PromotedCount != 1 || bulkProm.FailedCount != 1 || bulkProm.Failures[0].ErrorCode != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("unexpected BulkPromoteCohorts result with sub-batch coupling: %+v err=%v", bulkProm, err)
	}
	var stu2SBEnded time.Time
	if err := pool.QueryRow(ctx, `SELECT ended_at FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2`, stu2.ID, g2.ID).Scan(&stu2SBEnded); err != nil {
		t.Fatalf("query stu2 closed sub-batch: %v", err)
	}
	if !stu2SBEnded.UTC().Equal(t3) {
		t.Fatalf("expected BulkPromoteCohorts to close stu2 sub-batch at %v, got %v", t3, stu2SBEnded)
	}
	// BulkConclude g2 at t4 concludes remaining stu4 and closes stu4's sub-batch at t4.
	bulkConc, err := svc.BulkConcludeCohorts(ctx, admin, academic.BulkConcludeInput{
		SourceGroupIDs: []uuid.UUID{g2.ID},
		EffectiveAt:    t4,
	})
	if err != nil || bulkConc.ConcludedCount != 1 {
		t.Fatalf("unexpected BulkConcludeCohorts result: %+v err=%v", bulkConc, err)
	}
	var stu4SBEnded time.Time
	if err := pool.QueryRow(ctx, `SELECT ended_at FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2`, stu4.ID, g2.ID).Scan(&stu4SBEnded); err != nil {
		t.Fatalf("query stu4 closed sub-batch: %v", err)
	}
	if !stu4SBEnded.UTC().Equal(t4) {
		t.Fatalf("expected BulkConcludeCohorts to close stu4 sub-batch at %v, got %v", t4, stu4SBEnded)
	}
}

func TestSpecialGroupRosterOverhaulService(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)

	today := time.Now().UTC()
	sgA, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Alpha Club",
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sgA: %v", err)
	}
	sgB, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Beta Club",
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sgB: %v", err)
	}
	sgFuture, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Future Workshop",
		EffectiveFrom: today.AddDate(0, 0, 5),
	})
	if err != nil {
		t.Fatalf("create sgFuture: %v", err)
	}
	sgClosed, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Closed Archive",
		EffectiveFrom: today.AddDate(0, -2, 0),
	})
	if err != nil {
		t.Fatalf("create sgClosed: %v", err)
	}
	sgClosed, err = svc.UpdateSpecialGroup(ctx, sgClosed.Slug, academic.UpdateSpecialGroupInput{CloseNow: true})
	if err != nil {
		t.Fatalf("close sgClosed: %v", err)
	}

	p1 := seedPerson(t, pSvc, "Alice", "sg-alice@test.edu", auth.RoleStudent, "ENR-SG-1")
	p2 := seedPerson(t, pSvc, "Bob", "sg-bob@test.edu", auth.RoleStudent, "ENR-SG-2")
	p3 := seedPerson(t, pSvc, "Carol", "sg-carol@test.edu", auth.RoleFaculty, "EMP-SG-3")
	pDeact := seedPerson(t, pSvc, "Deact", "sg-deact@test.edu", auth.RoleStudent, "ENR-SG-4")
	if _, err := pSvc.DeactivatePerson(ctx, uuid.New(), auth.RoleAdmin, pDeact.ID); err != nil {
		t.Fatalf("deactivate pDeact: %v", err)
	}

	// Seed p1 in sgA, and also seed pDeact in sgA while open or via direct SQL so we test cleanup + unchanged.
	if _, err := svc.AddSpecialGroupMembers(ctx, sgA.Slug, []uuid.UUID{p1.ID}); err != nil {
		t.Fatalf("seed p1 in sgA: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO special_group_memberships (special_group_id, person_id) VALUES ($1, $2)`, sgA.ID, pDeact.ID); err != nil {
		t.Fatalf("seed pDeact in sgA: %v", err)
	}

	// Structural 400 validations.
	for _, tc := range []struct {
		name string
		in   academic.SpecialGroupRosterOverhaulInput
	}{
		{"empty request", academic.SpecialGroupRosterOverhaulInput{}},
		{"mix target_rosters with adds", academic.SpecialGroupRosterOverhaulInput{
			Adds:          []academic.SpecialGroupRosterMemberOp{{SpecialGroupID: sgA.ID, PersonID: p2.ID}},
			TargetRosters: []academic.SpecialGroupTargetRosterInput{{SpecialGroupID: sgA.ID, Identifiers: []string{p2.Email}}},
		}},
		{"duplicate add", academic.SpecialGroupRosterOverhaulInput{
			Adds: []academic.SpecialGroupRosterMemberOp{
				{SpecialGroupID: sgA.ID, PersonID: p2.ID},
				{SpecialGroupID: sgA.ID, PersonID: p2.ID},
			},
		}},
		{"contradictory add and remove", academic.SpecialGroupRosterOverhaulInput{
			Adds:    []academic.SpecialGroupRosterMemberOp{{SpecialGroupID: sgA.ID, PersonID: p2.ID}},
			Removes: []academic.SpecialGroupRosterMemberOp{{SpecialGroupID: sgA.ID, PersonID: p2.ID}},
		}},
		{"self move", academic.SpecialGroupRosterOverhaulInput{
			Moves: []academic.SpecialGroupRosterMoveOp{{PersonID: p1.ID, FromSpecialGroupID: sgA.ID, ToSpecialGroupID: sgA.ID}},
		}},
		{"invalid move not in from", academic.SpecialGroupRosterOverhaulInput{
			Moves: []academic.SpecialGroupRosterMoveOp{{PersonID: p2.ID, FromSpecialGroupID: sgA.ID, ToSpecialGroupID: sgB.ID}},
		}},
		{"invalid move already in to", academic.SpecialGroupRosterOverhaulInput{
			Moves: []academic.SpecialGroupRosterMoveOp{{PersonID: p1.ID, FromSpecialGroupID: sgB.ID, ToSpecialGroupID: sgA.ID}},
		}},
	} {
		_, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, tc.in)
		if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
			t.Fatalf("%s: expected 400 BAD_REQUEST, got %v", tc.name, err)
		}
	}

	// Exceeding 5000 ops cap -> 400 BAD_REQUEST.
	overCap := make([]academic.SpecialGroupRosterMemberOp, 5001)
	for i := range overCap {
		overCap[i] = academic.SpecialGroupRosterMemberOp{SpecialGroupID: sgA.ID, PersonID: uuid.New()}
	}
	if _, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, academic.SpecialGroupRosterOverhaulInput{Adds: overCap}); err == nil {
		t.Fatalf("expected 400 for >5000 ops")
	} else if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 for >5000 ops, got %v", err)
	}

	// Delta error accumulation: adds/moves targeting CLOSED group and DEACTIVATED person.
	errPreview, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, academic.SpecialGroupRosterOverhaulInput{
		Adds: []academic.SpecialGroupRosterMemberOp{
			{SpecialGroupID: sgClosed.ID, PersonID: p2.ID},
			{SpecialGroupID: sgB.ID, PersonID: pDeact.ID},
		},
		Moves: []academic.SpecialGroupRosterMoveOp{
			{PersonID: p1.ID, FromSpecialGroupID: sgA.ID, ToSpecialGroupID: sgClosed.ID},
		},
	})
	if err != nil {
		t.Fatalf("preview with row_errors failed: %v", err)
	}
	if len(errPreview.RowErrors) != 3 {
		t.Fatalf("expected 3 accumulated row_errors, got %+v", errPreview.RowErrors)
	}
	_, applyErr := svc.ApplySpecialGroupRosterOverhaul(ctx, academic.SpecialGroupRosterOverhaulInput{
		ExpectedRevision: errPreview.Revision,
		Adds: []academic.SpecialGroupRosterMemberOp{
			{SpecialGroupID: sgClosed.ID, PersonID: p2.ID},
			{SpecialGroupID: sgB.ID, PersonID: pDeact.ID},
		},
		Moves: []academic.SpecialGroupRosterMoveOp{
			{PersonID: p1.ID, FromSpecialGroupID: sgA.ID, ToSpecialGroupID: sgClosed.ID},
		},
	})
	if aErr, ok := academic.AsError(applyErr); !ok || aErr.Status != http.StatusBadRequest || len(aErr.RowErrors) != 3 {
		t.Fatalf("expected 400 with 3 RowErrors on apply, got %v", applyErr)
	}

	// Valid delta ops: move p1 (sgA -> sgB), add p2 (sgFuture NOT_STARTED), and remove deactivated pDeact.
	deltaInput := academic.SpecialGroupRosterOverhaulInput{
		Adds: []academic.SpecialGroupRosterMemberOp{
			{SpecialGroupID: sgFuture.ID, PersonID: p2.ID},
			{SpecialGroupID: sgB.ID, PersonID: p3.ID},
		},
		Removes: []academic.SpecialGroupRosterMemberOp{
			{SpecialGroupID: sgA.ID, PersonID: pDeact.ID},
			{SpecialGroupID: sgB.ID, PersonID: p2.ID}, // absent -> idempotent unchanged
		},
		Moves: []academic.SpecialGroupRosterMoveOp{
			{PersonID: p1.ID, FromSpecialGroupID: sgA.ID, ToSpecialGroupID: sgB.ID},
		},
	}
	deltaPrev, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, deltaInput)
	if err != nil {
		t.Fatalf("delta preview: %v", err)
	}
	if len(deltaPrev.RowErrors) != 0 {
		t.Fatalf("unexpected delta row_errors: %+v", deltaPrev.RowErrors)
	}
	deltaInput.ExpectedRevision = deltaPrev.Revision
	deltaRes, err := svc.ApplySpecialGroupRosterOverhaul(ctx, deltaInput)
	if err != nil {
		t.Fatalf("delta apply: %v", err)
	}
	if deltaRes.AppliedAdds != 2 || deltaRes.AppliedRemoves != 1 || deltaRes.AppliedMoves != 1 {
		t.Fatalf("unexpected delta apply counts: %+v", deltaRes)
	}

	// Target-rosters mode: case-insensitive email/enrollment/employee resolution, cross-group move decomposition,
	// existing DEACTIVATED unchanged vs newly added DEACTIVATED rejected, and revision conflict detection.
	if _, err := pool.Exec(ctx, `INSERT INTO special_group_memberships (special_group_id, person_id) VALUES ($1, $2)`, sgA.ID, pDeact.ID); err != nil {
		t.Fatalf("re-seed pDeact in sgA: %v", err)
	}
	targetWithErrs := academic.SpecialGroupRosterOverhaulInput{
		TargetRosters: []academic.SpecialGroupTargetRosterInput{
			{SpecialGroupID: sgA.ID, Identifiers: []string{"  enr-sg-4 ", "unknown@test.edu"}},
			{SpecialGroupID: sgB.ID, Identifiers: []string{"ENR-SG-4", "emp-sg-3"}},
		},
	}
	trErrPrev, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, targetWithErrs)
	if err != nil {
		t.Fatalf("target_rosters error preview: %v", err)
	}
	if len(trErrPrev.RowErrors) != 2 {
		t.Fatalf("expected 2 target_rosters row_errors (unknown + newly added DEACTIVATED), got %+v", trErrPrev.RowErrors)
	}

	// Clean target_rosters: move p3 (sgB -> sgA), keep pDeact in sgA (unchanged), remove p1 from sgB, add p2 to sgB.
	cleanTarget := academic.SpecialGroupRosterOverhaulInput{
		TargetRosters: []academic.SpecialGroupTargetRosterInput{
			{SpecialGroupID: sgA.ID, Identifiers: []string{"enr-sg-4", "EMP-SG-3"}},
			{SpecialGroupID: sgB.ID, Identifiers: []string{"SG-BOB@TEST.EDU"}},
		},
	}
	trPrev, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, cleanTarget)
	if err != nil {
		t.Fatalf("clean target_rosters preview: %v", err)
	}
	if len(trPrev.RowErrors) != 0 || len(trPrev.Groups) != 2 {
		t.Fatalf("unexpected clean target preview: %+v", trPrev)
	}
	// Alpha Club (sgA): pDeact unchanged (1), p3 moved_in (1), final_count 2.
	// Beta Club (sgB): p3 moved_out (1), p1 removed (1), p2 added (1), unchanged 0, final_count 1.
	if trPrev.Groups[0].Name != "Alpha Club" || trPrev.Groups[0].Unchanged != 1 || trPrev.Groups[0].MovedIn != 1 || trPrev.Groups[0].FinalCount != 2 {
		t.Fatalf("unexpected Alpha Club diff: %+v", trPrev.Groups[0])
	}
	if trPrev.Groups[1].Name != "Beta Club" || trPrev.Groups[1].MovedOut != 1 || trPrev.Groups[1].Removed != 1 || trPrev.Groups[1].Added != 1 || trPrev.Groups[1].FinalCount != 1 {
		t.Fatalf("unexpected Beta Club diff: %+v", trPrev.Groups[1])
	}

	// Concurrent metadata update causes 409 REVISION_CONFLICT on Apply!
	if _, err := svc.UpdateSpecialGroup(ctx, sgA.Slug, academic.UpdateSpecialGroupInput{
		EffectiveFrom: strDatePtr(today.AddDate(0, -1, -1)),
	}); err != nil {
		t.Fatalf("concurrent UpdateSpecialGroup: %v", err)
	}
	cleanTarget.ExpectedRevision = trPrev.Revision
	if _, err := svc.ApplySpecialGroupRosterOverhaul(ctx, cleanTarget); err == nil {
		t.Fatalf("expected 409 REVISION_CONFLICT after concurrent UpdateSpecialGroup")
	} else if aErr, ok := academic.AsError(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeRevisionConflict {
		t.Fatalf("expected 409 REVISION_CONFLICT, got %v", err)
	}

	// Re-preview and Apply succeeds.
	trPrev2, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, cleanTarget)
	if err != nil {
		t.Fatalf("re-preview: %v", err)
	}
	cleanTarget.ExpectedRevision = trPrev2.Revision
	trApply, err := svc.ApplySpecialGroupRosterOverhaul(ctx, cleanTarget)
	if err != nil {
		t.Fatalf("apply after re-preview: %v", err)
	}
	if trApply.AppliedMoves != 1 || trApply.AppliedRemoves != 1 || trApply.AppliedAdds != 1 {
		t.Fatalf("unexpected target apply counts: %+v", trApply)
	}
}

func strDatePtr(t time.Time) *time.Time { return &t }
