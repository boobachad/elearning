package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/pgutil"
)

type groupSeedSpec struct {
	key          string
	tiers        map[string]*string
	futureStart  bool
	closeAfter   bool
	closedAtDays int
}

type subjectSeedSpec struct {
	code      string
	name      string
	groupKeys []string
}

type placementSeedSpec struct {
	studentKey       string
	priorGroupKey    string
	currentGroupKey  string
	concludeAfter    bool
	priorDaysAgo     int
	transitionDays   int
	concludedDaysAgo int
}

type specialGroupSeedSpec struct {
	key            string
	name           string
	description    string
	memberKeys     []string
	instructorKeys []string
	futureStart    bool
	closed         bool
}

func (d *seedDeps) ensureHierarchy(ctx context.Context) error {
	cfg, err := d.academicSvc.GetHierarchy(ctx)
	if err != nil {
		return fmt.Errorf("get academic hierarchy: %w", err)
	}
	if len(cfg.Levels) > 0 {
		return nil
	}

	levels := []academic.HierarchyLevelInput{
		{Position: 1, Key: "institute", Label: "Institute", IsRequired: true, TierRole: academic.TierRoleStructural},
		{Position: 2, Key: "degree", Label: "Degree", IsRequired: true, TierRole: academic.TierRoleStructural},
		{Position: 3, Key: "branch", Label: "Branch", IsRequired: false, TierRole: academic.TierRoleStructural},
		{Position: 4, Key: "specialization", Label: "Specialization", IsRequired: false, TierRole: academic.TierRoleStructural},
		{Position: 5, Key: "batch", Label: "Intake Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 6, Key: "term", Label: "Term", IsRequired: false, TierRole: academic.TierRoleTerm},
		{Position: 7, Key: "division", Label: "Division", IsRequired: false, TierRole: academic.TierRoleStructural},
	}
	if _, err := d.academicSvc.PutHierarchy(ctx, levels); err != nil {
		return fmt.Errorf("configure academic hierarchy: %w", err)
	}
	return nil
}

func academicGroupSpecs() []groupSeedSpec {
	return []groupSeedSpec{
		// OPEN — ENG B.Tech (2024-2028, S4)
		{key: "eng_aiml_s4_a", tiers: tiersMap("ENG", "B.Tech", "CSE", "AI & ML", "2024-2028", "S4", "A")},
		{key: "eng_aiml_s4_b", tiers: tiersMap("ENG", "B.Tech", "CSE", "AI & ML", "2024-2028", "S4", "B")},
		{key: "eng_cs_s4_a", tiers: tiersMap("ENG", "B.Tech", "CSE", "Cyber Security", "2024-2028", "S4", "A")},
		{key: "eng_ds_s4_a", tiers: tiersMap("ENG", "B.Tech", "CSE", "Data Science", "2024-2028", "S4", "A")},
		{key: "eng_ece_s4_a", tiers: tiersMap("ENG", "B.Tech", "ECE", "", "2024-2028", "S4", "A")},
		// OPEN — SCI B.Tech (2024-2028, S4)
		{key: "sci_cse_s4_a", tiers: tiersMap("SCI", "B.Tech", "CSE", "", "2024-2028", "S4", "A")},
		{key: "sci_cse_s4_b", tiers: tiersMap("SCI", "B.Tech", "CSE", "", "2024-2028", "S4", "B")},
		// OPEN — ENG B.Tech (2023-2027, S6)
		{key: "eng_cse_s6_a", tiers: tiersMap("ENG", "B.Tech", "CSE", "", "2023-2027", "S6", "A")},
		{key: "eng_cse_s6_b", tiers: tiersMap("ENG", "B.Tech", "CSE", "", "2023-2027", "S6", "B")},
		{key: "eng_aiml_s6_a", tiers: tiersMap("ENG", "B.Tech", "CSE", "AI & ML", "2023-2027", "S6", "A")},
		// OPEN — ENG B.Tech (2025-2029, S2)
		{key: "eng_it_s2_a", tiers: tiersMap("ENG", "B.Tech", "IT", "Cloud Computing", "2025-2029", "S2", "A")},
		{key: "eng_it_s2_b", tiers: tiersMap("ENG", "B.Tech", "IT", "Cloud Computing", "2025-2029", "S2", "B")},
		{key: "eng_cse_s2_a", tiers: tiersMap("ENG", "B.Tech", "CSE", "", "2025-2029", "S2", "A")},
		// OPEN — ENG M.Tech & Ph.D (ragged NULL tiers)
		{key: "eng_mtech_ai_s2", tiers: tiersMap("ENG", "M.Tech", "CSE", "AI & ML", "2025-2027", "S2", "")},
		{key: "eng_phd_aiml", tiers: tiersMap("ENG", "Ph.D", "CSE", "AI & ML", "2024-PhD", "", "")},
		{key: "sci_phd_cs", tiers: tiersMap("SCI", "Ph.D", "CSE", "", "2024-PhD", "", "")},
		// OPEN — BIZ MBA & BBA
		{key: "biz_mba_s2_a", tiers: tiersMap("BIZ", "MBA", "Finance", "Fintech", "2025-2027", "S2", "A")},
		{key: "biz_mba_s2_b", tiers: tiersMap("BIZ", "MBA", "Marketing", "Digital Strategy", "2025-2027", "S2", "A")},
		{key: "biz_bba_s4_a", tiers: tiersMap("BIZ", "BBA", "Marketing", "", "2024-2027", "S4", "A")},
		{key: "biz_bba_s2_a", tiers: tiersMap("BIZ", "BBA", "Finance", "", "2025-2028", "S2", "A")},
		// OPEN — PHARM B.Pharm & M.Pharm
		{key: "pharm_bpharm_s2_a", tiers: tiersMap("PHARM", "B.Pharm", "", "", "2025-2029", "S2", "A")},
		{key: "pharm_bpharm_s4_a", tiers: tiersMap("PHARM", "B.Pharm", "", "", "2024-2028", "S4", "A")},
		{key: "pharm_mpharm_s2_a", tiers: tiersMap("PHARM", "M.Pharm", "Pharmacology", "", "2025-2027", "S2", "")},
		// CLOSED — historical past terms & graduated cohort
		{key: "eng_aiml_s3_a_past", tiers: tiersMap("ENG", "B.Tech", "CSE", "AI & ML", "2024-2028", "S3", "A"), closeAfter: true, closedAtDays: 120},
		{key: "eng_aiml_s3_b_past", tiers: tiersMap("ENG", "B.Tech", "CSE", "AI & ML", "2024-2028", "S3", "B"), closeAfter: true, closedAtDays: 120},
		{key: "eng_cse_s5_a_past", tiers: tiersMap("ENG", "B.Tech", "CSE", "", "2023-2027", "S5", "A"), closeAfter: true, closedAtDays: 120},
		{key: "eng_it_s1_a_past", tiers: tiersMap("ENG", "B.Tech", "IT", "Cloud Computing", "2025-2029", "S1", "A"), closeAfter: true, closedAtDays: 118},
		{key: "eng_mtech_ai_s1_past", tiers: tiersMap("ENG", "M.Tech", "CSE", "AI & ML", "2025-2027", "S1", ""), closeAfter: true, closedAtDays: 118},
		{key: "eng_cse_s8_a_grad", tiers: tiersMap("ENG", "B.Tech", "CSE", "", "2022-2026", "S8", "A"), closeAfter: true, closedAtDays: 60},
		// NOT_STARTED — upcoming intake
		{key: "eng_aiml_s1_next", tiers: tiersMap("ENG", "B.Tech", "CSE", "AI & ML", "2026-2030", "S1", "A"), futureStart: true},
		{key: "sci_cse_s1_next", tiers: tiersMap("SCI", "B.Tech", "CSE", "", "2026-2030", "S1", "A"), futureStart: true},
		{key: "biz_mba_s1_next", tiers: tiersMap("BIZ", "MBA", "Finance", "Fintech", "2026-2028", "S1", "A"), futureStart: true},
		{key: "pharm_bpharm_s1_next", tiers: tiersMap("PHARM", "B.Pharm", "", "", "2026-2030", "S1", "A"), futureStart: true},
	}
}

func (d *seedDeps) ensureAcademicGroups(ctx context.Context, admin auth.SessionPrincipal) (map[string]academic.AcademicGroup, map[string]time.Time, error) {
	now := time.Now().UTC()
	openStart := academic.NormalizeDate(now.AddDate(0, -4, 0))
	futureStart := academic.NormalizeDate(now.AddDate(0, 1, 0))
	specs := academicGroupSpecs()

	out := make(map[string]academic.AcademicGroup, len(specs))
	closeAt := make(map[string]time.Time)

	for _, spec := range specs {
		effFrom := openStart
		if spec.futureStart {
			effFrom = futureStart
		} else if spec.closeAfter {
			effFrom = academic.NormalizeDate(now.AddDate(0, -10, 0))
		}

		grp, err := d.academicSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
			Tiers:         spec.tiers,
			EffectiveFrom: effFrom,
		})
		if err != nil {
			if apiErr, ok := apperr.As(err); ok && apiErr.Code == academic.ErrCodeAcademicGroupAlreadyExists {
				existing, findErr := d.findAcademicGroupByTiers(ctx, admin, spec.tiers)
				if findErr != nil {
					return nil, nil, findErr
				}
				grp = existing
			} else {
				return nil, nil, fmt.Errorf("create academic group %s: %w", spec.key, err)
			}
		}
		out[spec.key] = grp
		if spec.closeAfter && grp.LifecycleState == academic.LifecycleOpen {
			closeAt[grp.ID.String()] = academic.NormalizeDate(now.AddDate(0, 0, -spec.closedAtDays))
		}
	}

	return out, closeAt, nil
}

func (d *seedDeps) findAcademicGroupByTiers(ctx context.Context, admin auth.SessionPrincipal, tiers map[string]*string) (academic.AcademicGroup, error) {
	filterTiers := make(map[string]string, len(tiers))
	for k, v := range tiers {
		if v == nil || strings.TrimSpace(*v) == "" {
			filterTiers[k] = academic.NoneTierSentinel
		} else {
			filterTiers[k] = *v
		}
	}
	res, err := d.academicSvc.ListAcademicGroups(ctx, admin, academic.ListAcademicGroupsFilter{
		Tiers:     filterTiers,
		Lifecycle: academic.LifecycleAll,
		Limit:     10,
	})
	if err != nil {
		return academic.AcademicGroup{}, fmt.Errorf("find existing academic group: %w", err)
	}
	if len(res.Items) == 0 {
		return academic.AcademicGroup{}, fmt.Errorf("existing academic group not found for tiers %v", filterTiers)
	}
	return res.Items[0], nil
}

func placementSpecs() []placementSeedSpec {
	return []placementSeedSpec{
		// Dual student+guest Ph.D placements
		{studentKey: "dual_aditya", currentGroupKey: "eng_phd_aiml", priorDaysAgo: 200},
		{studentKey: "dual_siddhi", currentGroupKey: "sci_phd_cs", priorDaysAgo: 190},
		// ENG AIML S4 A (with rollover transitions from S3)
		{studentKey: "stu_aarav", priorGroupKey: "eng_aiml_s3_a_past", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 280, transitionDays: 115},
		{studentKey: "stu_diya", priorGroupKey: "eng_aiml_s3_a_past", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 280, transitionDays: 115},
		{studentKey: "stu_kabir", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_ishita", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_reyansh", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_anika", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_dhruv", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_kiara", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_omkar", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_unassigned_a1", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		// ENG AIML S4 B (with rollover transitions from S3 B)
		{studentKey: "stu_tanvi", priorGroupKey: "eng_aiml_s3_b_past", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 280, transitionDays: 115},
		{studentKey: "stu_dev", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_nisha", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_saanvi", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_arjun_s", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_myra", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_yash", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_unassigned_b1", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 115},
		// ENG Cyber Security S4 A
		{studentKey: "stu_tanya", currentGroupKey: "eng_cs_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_varun", currentGroupKey: "eng_cs_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_kashvi", currentGroupKey: "eng_cs_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_nikhil", currentGroupKey: "eng_cs_s4_a", priorDaysAgo: 115},
		// ENG Data Science S4 A
		{studentKey: "stu_aanya", currentGroupKey: "eng_ds_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_parth", currentGroupKey: "eng_ds_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_zoya", currentGroupKey: "eng_ds_s4_a", priorDaysAgo: 115},
		// SCI CSE S4 A / B
		{studentKey: "stu_vivek", currentGroupKey: "sci_cse_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_sneha", currentGroupKey: "sci_cse_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_isha", currentGroupKey: "sci_cse_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_rohan_s", currentGroupKey: "sci_cse_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_pranav", currentGroupKey: "sci_cse_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_aditi", currentGroupKey: "sci_cse_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_vedant", currentGroupKey: "sci_cse_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_prisha", currentGroupKey: "sci_cse_s4_b", priorDaysAgo: 115},
		// ENG CSE S6 A / B
		{studentKey: "stu_riya", priorGroupKey: "eng_cse_s5_a_past", currentGroupKey: "eng_cse_s6_a", priorDaysAgo: 280, transitionDays: 115},
		{studentKey: "stu_harsh", currentGroupKey: "eng_cse_s6_a", priorDaysAgo: 115},
		{studentKey: "stu_krish", currentGroupKey: "eng_cse_s6_a", priorDaysAgo: 115},
		{studentKey: "stu_simran", currentGroupKey: "eng_cse_s6_b", priorDaysAgo: 115},
		{studentKey: "stu_manish", currentGroupKey: "eng_cse_s6_b", priorDaysAgo: 115},
		{studentKey: "stu_neel", currentGroupKey: "eng_cse_s6_b", priorDaysAgo: 115},
		// ENG IT S2 A / B (with rollover transitions from S1)
		{studentKey: "stu_bhavya", priorGroupKey: "eng_it_s1_a_past", currentGroupKey: "eng_it_s2_a", priorDaysAgo: 260, transitionDays: 110},
		{studentKey: "stu_jay", currentGroupKey: "eng_it_s2_a", priorDaysAgo: 110},
		{studentKey: "stu_riddhi", currentGroupKey: "eng_it_s2_a", priorDaysAgo: 110},
		{studentKey: "stu_aryan", currentGroupKey: "eng_it_s2_b", priorDaysAgo: 110},
		{studentKey: "stu_khushi", currentGroupKey: "eng_it_s2_b", priorDaysAgo: 110},
		// ENG ECE S4 A
		{studentKey: "stu_samar", currentGroupKey: "eng_ece_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_palak", currentGroupKey: "eng_ece_s4_a", priorDaysAgo: 115},
		// ENG M.Tech AI S2 (rollover from S1)
		{studentKey: "stu_gaurav", priorGroupKey: "eng_mtech_ai_s1_past", currentGroupKey: "eng_mtech_ai_s2", priorDaysAgo: 260, transitionDays: 110},
		{studentKey: "stu_pallavi", currentGroupKey: "eng_mtech_ai_s2", priorDaysAgo: 110},
		// BIZ MBA & BBA
		{studentKey: "stu_mehak", currentGroupKey: "biz_mba_s2_a", priorDaysAgo: 115},
		{studentKey: "stu_rohit", currentGroupKey: "biz_mba_s2_a", priorDaysAgo: 115},
		{studentKey: "stu_chirag", currentGroupKey: "biz_mba_s2_b", priorDaysAgo: 115},
		{studentKey: "stu_shweta", currentGroupKey: "biz_mba_s2_b", priorDaysAgo: 115},
		{studentKey: "stu_rahul", currentGroupKey: "biz_bba_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_payal", currentGroupKey: "biz_bba_s4_a", priorDaysAgo: 115},
		// PHARM B.Pharm S2 / S4
		{studentKey: "stu_pooja", currentGroupKey: "pharm_bpharm_s2_a", priorDaysAgo: 115},
		{studentKey: "stu_kunal", currentGroupKey: "pharm_bpharm_s2_a", priorDaysAgo: 115},
		{studentKey: "stu_smit", currentGroupKey: "pharm_bpharm_s2_a", priorDaysAgo: 115},
		{studentKey: "stu_hetvi", currentGroupKey: "pharm_bpharm_s2_a", priorDaysAgo: 115},
		{studentKey: "stu_darshan", currentGroupKey: "pharm_bpharm_s4_a", priorDaysAgo: 115},
		// Alumni (concluded placements in graduating S8 group)
		{studentKey: "stu_siddharth", currentGroupKey: "eng_cse_s8_a_grad", priorDaysAgo: 260, concludeAfter: true, concludedDaysAgo: 55},
		{studentKey: "stu_aakash_alum", currentGroupKey: "eng_cse_s8_a_grad", priorDaysAgo: 260, concludeAfter: true, concludedDaysAgo: 55},
		{studentKey: "stu_sonali_alum", currentGroupKey: "eng_cse_s8_a_grad", priorDaysAgo: 260, concludeAfter: true, concludedDaysAgo: 55},
		// Remaining active placement inside closed historical group
		{studentKey: "stu_manav", currentGroupKey: "eng_aiml_s3_a_past", priorDaysAgo: 280},
	}
}

func (d *seedDeps) ensurePlacements(ctx context.Context, people map[string]person.PersonSummary, groups map[string]academic.AcademicGroup) error {
	now := time.Now().UTC()
	for _, spec := range placementSpecs() {
		stu := people[spec.studentKey]
		var existingCount int64
		if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM academic_group_memberships WHERE student_id = $1`, pgutil.UUID(stu.ID)).Scan(&existingCount); err != nil {
			return fmt.Errorf("check placements for %s: %w", stu.Email, err)
		}
		if existingCount > 0 {
			continue
		}
		if err := d.applyPlacementSpec(ctx, now, stu, spec, groups); err != nil {
			return err
		}
	}
	return nil
}

func (d *seedDeps) applyPlacementSpec(
	ctx context.Context,
	now time.Time,
	stu person.PersonSummary,
	spec placementSeedSpec,
	groups map[string]academic.AcademicGroup,
) error {
	if spec.priorGroupKey != "" {
		priorGrp := groups[spec.priorGroupKey]
		targetGrp := groups[spec.currentGroupKey]
		if priorGrp.LifecycleState != academic.LifecycleOpen || targetGrp.LifecycleState != academic.LifecycleOpen {
			return nil
		}
		startedAt := now.AddDate(0, 0, -spec.priorDaysAgo)
		if _, err := d.academicSvc.CreateInitialPlacement(ctx, stu.ID, priorGrp.ID, startedAt, nil); err != nil {
			return fmt.Errorf("create prior placement for %s: %w", stu.Email, err)
		}
		transitionAt := now.AddDate(0, 0, -spec.transitionDays)
		if _, err := d.academicSvc.TransitionPlacement(ctx, stu.ID, targetGrp.ID, transitionAt, nil); err != nil {
			return fmt.Errorf("transition placement for %s: %w", stu.Email, err)
		}
		return nil
	}

	currGrp := groups[spec.currentGroupKey]
	if currGrp.LifecycleState != academic.LifecycleOpen {
		return nil
	}
	startedAt := now.AddDate(0, 0, -spec.priorDaysAgo)
	if _, err := d.academicSvc.CreateInitialPlacement(ctx, stu.ID, currGrp.ID, startedAt, nil); err != nil {
		return fmt.Errorf("create initial placement for %s: %w", stu.Email, err)
	}
	if spec.concludeAfter {
		concludedAt := now.AddDate(0, 0, -spec.concludedDaysAgo)
		if _, err := d.academicSvc.ConcludePlacement(ctx, stu.ID, concludedAt); err != nil {
			return fmt.Errorf("conclude placement for %s: %w", stu.Email, err)
		}
	}
	return nil
}

func (d *seedDeps) closePastAcademicGroups(ctx context.Context, closeAt map[string]time.Time) error {
	for idStr, effectiveTo := range closeAt {
		gid, err := uuid.Parse(idStr)
		if err != nil {
			return err
		}
		if _, err := d.academicSvc.BulkCloseAcademicGroups(ctx, []uuid.UUID{gid}, true, &effectiveTo); err != nil {
			return fmt.Errorf("close past academic group %s: %w", idStr, err)
		}
	}
	return nil
}

func (d *seedDeps) ensureSubBatches(
	ctx context.Context,
	admin auth.SessionPrincipal,
	people map[string]person.PersonSummary,
	groups map[string]academic.AcademicGroup,
) (map[string]map[string]academic.AcademicSubBatch, int, error) {
	specs := []struct {
		groupKey    string
		assignments map[string][]string
	}{
		{
			groupKey: "eng_aiml_s4_a",
			assignments: map[string][]string{
				"A1": {"stu_aarav", "stu_diya", "stu_kabir"},
				"A2": {"stu_ishita", "stu_reyansh", "stu_anika"},
				"A3": {"stu_dhruv", "stu_kiara", "stu_omkar"},
			},
		},
		{
			groupKey: "eng_aiml_s4_b",
			assignments: map[string][]string{
				"B1": {"stu_tanvi", "stu_dev", "stu_saanvi"},
				"B2": {"stu_nisha", "stu_arjun_s", "stu_myra", "stu_yash"},
			},
		},
		{
			groupKey: "eng_cs_s4_a",
			assignments: map[string][]string{
				"CS1": {"stu_tanya", "stu_varun"},
				"CS2": {"stu_kashvi", "stu_nikhil"},
			},
		},
		{
			groupKey: "sci_cse_s4_a",
			assignments: map[string][]string{
				"S1": {"stu_vivek", "stu_sneha"},
				"S2": {"stu_isha", "stu_rohan_s"},
			},
		},
		{
			groupKey: "eng_it_s2_a",
			assignments: map[string][]string{
				"IT1": {"stu_bhavya", "stu_jay"},
				"IT2": {"stu_riddhi"},
			},
		},
	}

	assignAt := time.Now().UTC().AddDate(0, 0, -100)
	out := make(map[string]map[string]academic.AcademicSubBatch, len(specs))
	totalSubBatches := 0
	for _, spec := range specs {
		grp := groups[spec.groupKey]
		byName, err := d.syncOneGroupSubBatches(ctx, admin, grp, spec.groupKey, spec.assignments, people, assignAt)
		if err != nil {
			return nil, 0, err
		}
		out[spec.groupKey] = byName
		totalSubBatches += len(byName)
	}
	return out, totalSubBatches, nil
}

func (d *seedDeps) syncOneGroupSubBatches(
	ctx context.Context,
	admin auth.SessionPrincipal,
	grp academic.AcademicGroup,
	groupKey string,
	assignments map[string][]string,
	people map[string]person.PersonSummary,
	assignAt time.Time,
) (map[string]academic.AcademicSubBatch, error) {
	existingRes, err := d.academicSvc.ListSubBatches(ctx, admin, grp.Slug)
	if err != nil {
		return nil, fmt.Errorf("list sub-batches for %s: %w", groupKey, err)
	}
	byName := make(map[string]academic.AcademicSubBatch, len(existingRes.Items))
	for _, sb := range existingRes.Items {
		byName[sb.Name] = sb
	}

	items := make([]academic.SubBatchAssignmentItem, 0)
	for sbName, stuKeys := range assignments {
		sb, exists := byName[sbName]
		if !exists {
			created, cErr := d.academicSvc.CreateSubBatch(ctx, grp.Slug, sbName)
			if cErr != nil {
				return nil, fmt.Errorf("create sub-batch %s/%s: %w", groupKey, sbName, cErr)
			}
			sb = created
			byName[sbName] = sb
		}
		sbID := sb.ID
		for _, sk := range stuKeys {
			stuID := people[sk].ID
			var histCount int64
			if err := d.pool.QueryRow(
				ctx,
				`SELECT count(*) FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2`,
				pgutil.UUID(stuID),
				pgutil.UUID(grp.ID),
			).Scan(&histCount); err != nil {
				return nil, fmt.Errorf("check sub-batch history for %s: %w", sk, err)
			}
			if histCount > 0 {
				continue
			}
			items = append(items, academic.SubBatchAssignmentItem{
				StudentID:  stuID,
				SubBatchID: &sbID,
			})
		}
	}

	if len(items) > 0 {
		if _, err := d.academicSvc.AssignSubBatchMemberships(ctx, grp.Slug, items, &assignAt); err != nil {
			return nil, fmt.Errorf("assign sub-batches for %s: %w", groupKey, err)
		}
	}
	return byName, nil
}

// ensureSubBatchSwitches records historical sub-batch transfers so strict
// [started_at, ended_at) sub-batch session tenure visibility is exercisable locally.
func (d *seedDeps) ensureSubBatchSwitches(
	ctx context.Context,
	people map[string]person.PersonSummary,
	groups map[string]academic.AcademicGroup,
	subBatches map[string]map[string]academic.AcademicSubBatch,
) error {
	switches := []struct {
		groupKey    string
		studentKey  string
		targetBatch string
		hoursAgo    int
	}{
		{groupKey: "eng_aiml_s4_a", studentKey: "stu_kabir", targetBatch: "A2", hoursAgo: 48},
		{groupKey: "eng_aiml_s4_b", studentKey: "stu_tanvi", targetBatch: "B2", hoursAgo: 36},
	}

	for _, sw := range switches {
		grp := groups[sw.groupKey]
		stu := people[sw.studentKey]
		var histCount int64
		if err := d.pool.QueryRow(
			ctx,
			`SELECT count(*) FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2`,
			pgutil.UUID(stu.ID),
			pgutil.UUID(grp.ID),
		).Scan(&histCount); err != nil {
			return fmt.Errorf("check sub-batch switch history for %s: %w", sw.studentKey, err)
		}
		if histCount >= 2 {
			continue
		}
		sbID := subBatches[sw.groupKey][sw.targetBatch].ID
		switchAt := time.Now().UTC().Add(-time.Duration(sw.hoursAgo) * time.Hour)
		if _, err := d.academicSvc.AssignSubBatchMemberships(ctx, grp.Slug, []academic.SubBatchAssignmentItem{
			{StudentID: stu.ID, SubBatchID: &sbID},
		}, &switchAt); err != nil {
			return fmt.Errorf("switch %s to sub-batch %s: %w", sw.studentKey, sw.targetBatch, err)
		}
	}
	return nil
}

func (d *seedDeps) ensureGuestAllocations(ctx context.Context, people map[string]person.PersonSummary, groups map[string]academic.AcademicGroup) error {
	allocations := []struct {
		groupKeys     []string
		instructorKey string
	}{
		{groupKeys: []string{"eng_aiml_s4_a", "eng_cse_s6_a", "eng_cs_s4_a"}, instructorKey: "guest_rohan"},
		{groupKeys: []string{"eng_aiml_s4_a", "eng_aiml_s4_b", "eng_phd_aiml", "eng_mtech_ai_s2"}, instructorKey: "guest_neha"},
		{groupKeys: []string{"eng_it_s2_a", "eng_it_s2_b", "eng_ds_s4_a"}, instructorKey: "guest_kiran"},
		{groupKeys: []string{"eng_ece_s4_a", "eng_cse_s6_b", "eng_aiml_s6_a"}, instructorKey: "guest_farhan"},
		{groupKeys: []string{"biz_mba_s2_a", "biz_mba_s2_b", "biz_bba_s4_a"}, instructorKey: "guest_shreya"},
		{groupKeys: []string{"sci_cse_s4_a", "sci_cse_s4_b"}, instructorKey: "dual_aditya"},
		{groupKeys: []string{"eng_aiml_s4_a", "eng_ds_s4_a"}, instructorKey: "dual_siddhi"},
	}
	for _, alloc := range allocations {
		gIDs := make([]uuid.UUID, 0, len(alloc.groupKeys))
		for _, k := range alloc.groupKeys {
			gIDs = append(gIDs, groups[k].ID)
		}
		if _, err := d.academicSvc.BulkAssignInstructors(ctx, gIDs, []uuid.UUID{people[alloc.instructorKey].ID}); err != nil {
			return fmt.Errorf("allocate guest instructor %s: %w", alloc.instructorKey, err)
		}
	}
	return nil
}

func (d *seedDeps) ensureSubjects(ctx context.Context, admin auth.SessionPrincipal, groups map[string]academic.AcademicGroup) (map[string]academic.Subject, error) {
	specs := []subjectSeedSpec{
		{code: "203105201", name: "Data Structures & Algorithms", groupKeys: []string{"eng_aiml_s4_a", "eng_aiml_s4_b", "eng_cs_s4_a", "eng_ds_s4_a", "sci_cse_s4_a", "sci_cse_s4_b"}},
		{code: "203105204", name: "Database Management Systems", groupKeys: []string{"eng_aiml_s4_a", "eng_aiml_s4_b", "eng_ds_s4_a", "sci_cse_s4_a", "sci_cse_s4_b"}},
		{code: "203105209", name: "Operating Systems & Linux Internals", groupKeys: []string{"eng_aiml_s4_a", "eng_cs_s4_a", "eng_it_s2_a", "eng_it_s2_b"}},
		{code: "203105212", name: "Computer Networks & TLS Security", groupKeys: []string{"eng_cs_s4_a", "eng_it_s2_a", "eng_it_s2_b", "eng_cse_s6_b"}},
		{code: "203105215", name: "Digital Signal Processing", groupKeys: []string{"eng_ece_s4_a"}},
		{code: "203105218", name: "Probability & Statistical Inference", groupKeys: []string{"eng_ds_s4_a", "eng_aiml_s4_a", "eng_aiml_s4_b"}},
		{code: "303105302", name: "Applied Machine Learning", groupKeys: []string{"eng_aiml_s4_a", "eng_aiml_s4_b", "eng_aiml_s6_a", "eng_cse_s6_a", "eng_mtech_ai_s2", "eng_phd_aiml"}},
		{code: "303105310", name: "Distributed Systems & Cloud Architecture", groupKeys: []string{"eng_cse_s6_a", "eng_cse_s6_b", "eng_mtech_ai_s2", "eng_phd_aiml", "sci_phd_cs"}},
		{code: "303105315", name: "Deep Learning & Transformers", groupKeys: []string{"eng_aiml_s6_a", "eng_mtech_ai_s2", "eng_phd_aiml"}},
		{code: "303105320", name: "Applied Cryptography & Zero-Knowledge Proofs", groupKeys: []string{"eng_cs_s4_a", "eng_cse_s6_b"}},
		{code: "203105105", name: "Computer Organization & C Programming", groupKeys: []string{"eng_it_s2_a", "eng_cse_s2_a", "eng_aiml_s1_next", "sci_cse_s1_next"}},
		{code: "402101201", name: "Corporate Finance & Fintech Systems", groupKeys: []string{"biz_mba_s2_a", "biz_bba_s4_a", "biz_bba_s2_a", "biz_mba_s1_next"}},
		{code: "402101205", name: "Growth Marketing & Attribution Analytics", groupKeys: []string{"biz_mba_s2_b", "biz_bba_s4_a"}},
		{code: "402101209", name: "Financial Derivatives & Risk Engineering", groupKeys: []string{"biz_mba_s2_a"}},
		{code: "501101202", name: "Pharmacology & Clinical Therapeutics I", groupKeys: []string{"pharm_bpharm_s2_a", "pharm_bpharm_s4_a", "pharm_bpharm_s1_next"}},
		{code: "501101304", name: "Molecular Toxicology & Drug Metabolism", groupKeys: []string{"pharm_bpharm_s4_a", "pharm_mpharm_s2_a"}},
		// Intentionally unmapped subjects (for testing unmapped badges & subject mapping flows)
		{code: "601101101", name: "Scientific Writing & Research Ethics"},
		{code: "601101102", name: "Quantum Algorithms Elective"},
	}

	out := make(map[string]academic.Subject, len(specs))
	for _, spec := range specs {
		subj, err := d.ensureOneSubject(ctx, admin, spec)
		if err != nil {
			return nil, err
		}
		if len(spec.groupKeys) > 0 {
			gIDs := make([]uuid.UUID, 0, len(spec.groupKeys))
			for _, k := range spec.groupKeys {
				gIDs = append(gIDs, groups[k].ID)
			}
			if _, err := d.academicSvc.MapSubjectToGroups(ctx, subj.ID, gIDs); err != nil {
				return nil, fmt.Errorf("map subject %s to groups: %w", spec.code, err)
			}
		}
		out[spec.code] = subj
	}
	return out, nil
}

func (d *seedDeps) ensureOneSubject(ctx context.Context, admin auth.SessionPrincipal, spec subjectSeedSpec) (academic.Subject, error) {
	subj, err := d.academicSvc.CreateSubject(ctx, spec.code, spec.name)
	if err == nil {
		return subj, nil
	}
	apiErr, ok := apperr.As(err)
	if !ok || apiErr.Code != academic.ErrCodeSubjectAlreadyExists {
		return academic.Subject{}, fmt.Errorf("create subject %s: %w", spec.code, err)
	}
	existing, listErr := d.academicSvc.ListSubjects(ctx, admin, academic.ListSubjectsFilter{Query: spec.code})
	if listErr != nil {
		return academic.Subject{}, fmt.Errorf("list subject %s: %w", spec.code, listErr)
	}
	for i := range existing.Items {
		if strings.EqualFold(existing.Items[i].SubjectCode, spec.code) {
			return existing.Items[i], nil
		}
	}
	return academic.Subject{}, fmt.Errorf("existing subject %s not found", spec.code)
}

func specialGroupSpecs() []specialGroupSeedSpec {
	return []specialGroupSeedSpec{
		{
			key:            "sg_tp_cell",
			name:           "Training & Placement Cell (T&P) — 2027/2028",
			description:    "Cross-cohort technical interview preparation, systems design workshops, and placement readiness for ENG, SCI, and BIZ cohorts.",
			memberKeys:     []string{"stu_aarav", "stu_diya", "stu_kabir", "stu_anika", "stu_vivek", "stu_riya", "stu_harsh", "stu_krish", "stu_mehak"},
			instructorKeys: []string{"fac_arjun", "guest_rohan", "dual_aditya"},
		},
		{
			key:            "sg_nep_ethics",
			name:           "NEP 2020 Open Elective: AI Ethics & Governance",
			description:    "Multidisciplinary open elective exploring algorithmic fairness, privacy regulation, and institutional AI model governance.",
			memberKeys:     []string{"stu_ishita", "stu_tanvi", "stu_sneha", "stu_rohit", "stu_pooja", "stu_tanya", "stu_shweta", "dual_aditya", "dual_siddhi"},
			instructorKeys: []string{"fac_priya", "guest_neha"},
		},
		{
			key:            "sg_cp_club",
			name:           "Competitive Programming & ICPC Prep Cohort",
			description:    "Weekly timed algorithm contests, graph theory deep dives, and dynamic programming editorial reviews.",
			memberKeys:     []string{"stu_aarav", "stu_reyansh", "stu_dev", "stu_varun", "stu_aanya", "stu_bhavya", "stu_jay", "dual_siddhi"},
			instructorKeys: []string{"fac_arjun", "guest_kiran", "dual_siddhi"},
		},
		{
			key:            "sg_startup_lab",
			name:           "Venture & Product Incubation Lab",
			description:    "Cross-school builder cohort pairing ENG, BIZ, and PHARM students on prototyping, customer discovery, and unit economics.",
			memberKeys:     []string{"stu_saanvi", "stu_parth", "stu_chirag", "stu_shweta", "stu_rahul", "stu_hetvi", "stu_darshan"},
			instructorKeys: []string{"fac_ananya", "guest_shreya", "dual_fac_mgmt_meenakshi"},
		},
		{
			key:            "sg_winter_bootcamp",
			name:           "Winter Cloud & Systems Bootcamp 2025",
			description:    "Archived intensive winter cohort covering container orchestration, observability, and PostgreSQL performance tuning.",
			memberKeys:     []string{"stu_aarav", "stu_riya", "stu_siddharth", "stu_aakash_alum", "stu_simran"},
			instructorKeys: []string{"fac_vikram", "guest_rohan"},
			closed:         true,
		},
		{
			key:            "sg_summer_rust",
			name:           "Summer Rust & Systems Programming Sprint 2025",
			description:    "Archived hands-on systems sprint on ownership, async runtimes, lock-free queues, and memory profiling.",
			memberKeys:     []string{"stu_kabir", "stu_vivek", "stu_neel", "stu_sonali_alum"},
			instructorKeys: []string{"fac_divya", "guest_farhan"},
			closed:         true,
		},
		{
			key:            "sg_quantum_next",
			name:           "Autumn Quantum Computing Seminar 2027",
			description:    "Upcoming interdisciplinary seminar covering qubits, variational circuits, and post-quantum lattice cryptography.",
			memberKeys:     []string{"stu_aarav", "stu_tanya", "stu_gaurav", "stu_pallavi"},
			instructorKeys: []string{"fac_divya", "dual_fac_mgmt_harish"},
			futureStart:    true,
		},
	}
}

// ensureSpecialGroups creates all special groups, populates rosters, and returns
// slugs that should be closed AFTER historical sessions are seeded onto them.
func (d *seedDeps) ensureSpecialGroups(ctx context.Context, admin auth.SessionPrincipal, people map[string]person.PersonSummary) (map[string]academic.SpecialGroup, map[string]time.Time, error) {
	now := time.Now().UTC()
	specs := specialGroupSpecs()
	out := make(map[string]academic.SpecialGroup, len(specs))
	closeAt := make(map[string]time.Time)

	for _, spec := range specs {
		sg, shouldClose, err := d.ensureOneSpecialGroup(ctx, admin, now, spec, people)
		if err != nil {
			return nil, nil, err
		}
		out[spec.key] = sg
		if shouldClose {
			closeAt[sg.Slug] = academic.NormalizeDate(now.AddDate(0, -2, 0))
		}
	}
	return out, closeAt, nil
}

func (d *seedDeps) ensureSpecialGroupHistoricalRemovals(
	ctx context.Context,
	specialGroups map[string]academic.SpecialGroup,
	people map[string]person.PersonSummary,
) error {
	removals := []struct {
		sgKey      string
		studentKey string
		joinedDays int
	}{
		{sgKey: "sg_tp_cell", studentKey: "stu_chirag", joinedDays: 45},
		{sgKey: "sg_cp_club", studentKey: "stu_gaurav", joinedDays: 40},
	}

	now := time.Now().UTC()
	for _, rm := range removals {
		sg, ok := specialGroups[rm.sgKey]
		if !ok {
			continue
		}
		stu, ok := people[rm.studentKey]
		if !ok {
			continue
		}
		var endedCount int64
		if err := d.pool.QueryRow(
			ctx,
			`SELECT count(*) FROM special_group_memberships WHERE special_group_id = $1 AND person_id = $2 AND ended_at IS NOT NULL`,
			pgutil.UUID(sg.ID),
			pgutil.UUID(stu.ID),
		).Scan(&endedCount); err != nil {
			return fmt.Errorf("check special group ended membership %s/%s: %w", rm.sgKey, rm.studentKey, err)
		}
		if endedCount > 0 {
			continue
		}
		if _, err := d.academicSvc.AddSpecialGroupMembers(ctx, sg.Slug, []uuid.UUID{stu.ID}); err != nil {
			return fmt.Errorf("add historical special group member %s/%s: %w", rm.sgKey, rm.studentKey, err)
		}
		joinedAt := now.AddDate(0, 0, -rm.joinedDays)
		if _, err := d.pool.Exec(
			ctx,
			`UPDATE special_group_memberships SET joined_at = $3 WHERE special_group_id = $1 AND person_id = $2 AND ended_at IS NULL`,
			pgutil.UUID(sg.ID),
			pgutil.UUID(stu.ID),
			joinedAt,
		); err != nil {
			return fmt.Errorf("backdate special group joined_at %s/%s: %w", rm.sgKey, rm.studentKey, err)
		}
		if err := d.academicSvc.RemoveSpecialGroupMember(ctx, sg.Slug, stu.ID); err != nil {
			return fmt.Errorf("remove special group member %s/%s: %w", rm.sgKey, rm.studentKey, err)
		}
	}
	return nil
}

func (d *seedDeps) closePastSpecialGroups(ctx context.Context, closeAt map[string]time.Time) error {
	for slug, effectiveTo := range closeAt {
		if _, err := d.academicSvc.UpdateSpecialGroup(ctx, slug, academic.UpdateSpecialGroupInput{
			EffectiveTo: &effectiveTo,
			CloseNow:    true,
		}); err != nil {
			return fmt.Errorf("close special group %s: %w", slug, err)
		}
	}
	return nil
}

func (d *seedDeps) ensureOneSpecialGroup(
	ctx context.Context,
	admin auth.SessionPrincipal,
	now time.Time,
	spec specialGroupSeedSpec,
	people map[string]person.PersonSummary,
) (academic.SpecialGroup, bool, error) {
	sg, err := d.findOrCreateSpecialGroup(ctx, admin, now, spec)
	if err != nil {
		return academic.SpecialGroup{}, false, err
	}

	if sg.LifecycleState == academic.LifecycleClosed {
		sg, err = d.reopenSpecialGroupIfEmpty(ctx, admin, spec.key, sg)
		if err != nil {
			return academic.SpecialGroup{}, false, err
		}
	}

	if sg.LifecycleState != academic.LifecycleClosed {
		if err := d.syncSpecialGroupRoster(ctx, spec, sg.Slug, people); err != nil {
			return academic.SpecialGroup{}, false, err
		}
	}

	return sg, spec.closed && sg.LifecycleState != academic.LifecycleClosed, nil
}

func (d *seedDeps) findOrCreateSpecialGroup(
	ctx context.Context,
	admin auth.SessionPrincipal,
	now time.Time,
	spec specialGroupSeedSpec,
) (academic.SpecialGroup, error) {
	effFrom := academic.NormalizeDate(now.AddDate(0, -3, 0))
	if spec.closed {
		effFrom = academic.NormalizeDate(now.AddDate(0, -8, 0))
	} else if spec.futureStart {
		effFrom = academic.NormalizeDate(now.AddDate(0, 2, 0))
	}
	desc := spec.description
	sg, err := d.academicSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          spec.name,
		Description:   &desc,
		EffectiveFrom: effFrom,
	})
	if err == nil {
		return sg, nil
	}
	apiErr, ok := apperr.As(err)
	if !ok || apiErr.Code != academic.ErrCodeSpecialGroupAlreadyExists {
		return academic.SpecialGroup{}, fmt.Errorf("create special group %s: %w", spec.key, err)
	}
	existing, listErr := d.academicSvc.ListSpecialGroups(ctx, admin, academic.ListSpecialGroupsFilter{
		Lifecycle: academic.LifecycleAll,
		Query:     spec.name,
	})
	if listErr != nil {
		return academic.SpecialGroup{}, fmt.Errorf("list special group %s: %w", spec.name, listErr)
	}
	for i := range existing.Items {
		if strings.EqualFold(existing.Items[i].Name, spec.name) {
			return existing.Items[i], nil
		}
	}
	return academic.SpecialGroup{}, fmt.Errorf("existing special group %s not found", spec.name)
}

func (d *seedDeps) reopenSpecialGroupIfEmpty(
	ctx context.Context,
	admin auth.SessionPrincipal,
	specKey string,
	sg academic.SpecialGroup,
) (academic.SpecialGroup, error) {
	detail, detailErr := d.academicSvc.GetSpecialGroupBySlug(ctx, admin, sg.Slug)
	if detailErr != nil {
		return academic.SpecialGroup{}, fmt.Errorf("load special group %s: %w", specKey, detailErr)
	}
	if len(detail.Members) > 0 {
		return sg, nil
	}
	reopened, reopenErr := d.academicSvc.UpdateSpecialGroup(ctx, sg.Slug, academic.UpdateSpecialGroupInput{
		ClearEffectiveTo: true,
		ClearClosedAt:    true,
	})
	if reopenErr != nil {
		return academic.SpecialGroup{}, fmt.Errorf("reopen empty special group %s: %w", specKey, reopenErr)
	}
	return reopened, nil
}

func (d *seedDeps) syncSpecialGroupRoster(
	ctx context.Context,
	spec specialGroupSeedSpec,
	slug string,
	people map[string]person.PersonSummary,
) error {
	memberIDs := make([]uuid.UUID, 0, len(spec.memberKeys))
	for _, mk := range spec.memberKeys {
		memberIDs = append(memberIDs, people[mk].ID)
	}
	if _, err := d.academicSvc.AddSpecialGroupMembers(ctx, slug, memberIDs); err != nil {
		return fmt.Errorf("add members to %s: %w", spec.key, err)
	}
	instIDs := make([]uuid.UUID, 0, len(spec.instructorKeys))
	for _, ik := range spec.instructorKeys {
		instIDs = append(instIDs, people[ik].ID)
	}
	if _, err := d.academicSvc.AddSpecialGroupInstructors(ctx, slug, instIDs); err != nil {
		return fmt.Errorf("allocate instructors to %s: %w", spec.key, err)
	}
	return nil
}

func tiersMap(institute, degree, branch, specialization, batch, term, division string) map[string]*string {
	opt := func(v string) *string {
		if strings.TrimSpace(v) == "" {
			return nil
		}
		s := v
		return &s
	}
	return map[string]*string{
		"institute":      opt(institute),
		"degree":         opt(degree),
		"branch":         opt(branch),
		"specialization": opt(specialization),
		"batch":          opt(batch),
		"term":           opt(term),
		"division":       opt(division),
	}
}
