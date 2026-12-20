package academic_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/db/pgtest"
)

func TestHierarchyValidationAndLockInvariant(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)

	// Missing INTAKE tier must fail.
	_, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
	})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeIntakeTierRequired {
		t.Fatalf("expected 400 INTAKE_TIER_REQUIRED, got %v", err)
	}

	// Optional INTAKE tier must fail.
	_, err = svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: false, TierRole: academic.TierRoleIntake},
	})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeIntakeTierRequired {
		t.Fatalf("expected 400 INTAKE_TIER_REQUIRED when intake is optional, got %v", err)
	}

	// Multiple TERM tiers must fail.
	_, err = svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 2, Key: "semester", Label: "Semester", IsRequired: true, TierRole: academic.TierRoleTerm},
		{Position: 3, Key: "trimester", Label: "Trimester", IsRequired: false, TierRole: academic.TierRoleTerm},
	})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeMultipleTermTiers {
		t.Fatalf("expected 400 MULTIPLE_TERM_TIERS, got %v", err)
	}

	// Reserved tier key "sub_batch" must fail with 400 INVALID_TIER_KEY.
	_, err = svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 2, Key: "sub_batch", Label: "Sub Batch", IsRequired: false},
	})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidTierKey {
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
			"college":  new("LIT"),
			"degree":   new("B.Tech"),
			"branch":   new("CSE"),
			"batch":    new("2023-2027"),
			"semester": new("S3"),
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
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeHierarchyTierInUse {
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
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeHierarchyTierHasNulls {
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
				"college": new("LIT"),
				"degree":  new("B.Tech"),
				"batch":   new(b),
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
			"college":    new("SOM"),
			"department": new("Management"),
			"degree":     new("MBA"),
			"batch":      new("2025-2027"),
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
	for g := range 10 {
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
						"college": new("SOE"),
						"degree":  new("PhD"),
						"batch":   new("2026-2031"),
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
			"college":        new("LIT"),
			"degree":         new("B.Tech"),
			"branch":         new("CSE"),
			"specialization": new("__NONE__"),
			"batch":          new("2026-2030"),
			"semester":       new("S1"),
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
			"college":        new("LIT"),
			"degree":         new("B.Tech"),
			"specialization": new("__none__"),
			"batch":          new("2026-2030"),
			"semester":       new("S2"),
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
