//go:build perf

package pgtest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ScaleFixtureOptions configures deterministic seeding of the 5,000-cohort / 11,000-person / 25,000-membership scale dataset.
type ScaleFixtureOptions struct {
	UUIDNamespacePrefix string
	AnchorPrefix        string
	SeedAllocations     bool
	PickSingleCohort    bool
}

// ScaleFixtureResult returns key deterministic identifiers and sample open group tiers from the seeded fixture.
type ScaleFixtureResult struct {
	GuestID        uuid.UUID
	StudentID      uuid.UUID
	RolloverIDs    []uuid.UUID
	OpenGroupTiers []map[string]*string
}

type scaleGroupMeta struct {
	id            uuid.UUID
	tiers         map[string]*string
	effectiveFrom time.Time
	effectiveTo   *time.Time
}

// SeedScaleFixture populates the 5,000-cohort, 11,000-person, 25,000-membership, 400-subject scale dataset via COPY.
func SeedScaleFixture(ctx context.Context, pool *pgxpool.Pool, opts ScaleFixtureOptions) (ScaleFixtureResult, error) {
	if opts.AnchorPrefix == "" {
		opts.AnchorPrefix = "sf"
	}
	levels := []struct {
		pos        int
		key        string
		label      string
		isRequired bool
	}{
		{1, "college", "College", true},
		{2, "degree", "Degree", true},
		{3, "branch", "Branch", false},
		{4, "specialization", "Specialization", false},
		{5, "batch", "Batch", true},
		{6, "semester", "Semester", false},
		{7, "division", "Division", false},
	}

	levelKeys := make([]string, len(levels))
	for i, lvl := range levels {
		levelKeys[i] = lvl.key
		tierRole := "STRUCTURAL"
		switch lvl.key {
		case "batch":
			tierRole = "INTAKE"
		case "semester":
			tierRole = "TERM"
		}
		if _, err := pool.Exec(
			ctx,
			`INSERT INTO academic_hierarchy_levels (position, key, label, is_required, tier_role) VALUES ($1, $2, $3, $4, $5)`,
			lvl.pos, lvl.key, lvl.label, lvl.isRequired, tierRole,
		); err != nil {
			return ScaleFixtureResult{}, fmt.Errorf("insert hierarchy level %s: %w", lvl.key, err)
		}
	}

	var hasSearchText bool
	if err := pool.QueryRow(
		ctx,
		`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'academic_groups' AND column_name = 'search_text')`,
	).Scan(&hasSearchText); err != nil {
		return ScaleFixtureResult{}, fmt.Errorf("check academic_groups.search_text: %w", err)
	}

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	groups := generateScaleGroups(opts.UUIDNamespacePrefix, today)

	groupRows := make([][]any, 0, len(groups))
	openGroupIDs := make([]uuid.UUID, 0, 800)
	openGroupTiers := make([]map[string]*string, 0, 800)
	closedGroupIDs := make([]uuid.UUID, 0, 4000)

	for i, g := range groups {
		tiersDisplay, tiersLower, canonicalKey, searchTokens := buildScaleTiers(levelKeys, g.tiers)
		tiersBytes, mErr := json.Marshal(tiersDisplay)
		if mErr != nil {
			return ScaleFixtureResult{}, fmt.Errorf("marshal tiers: %w", mErr)
		}
		tiersLowerBytes, mErr := json.Marshal(tiersLower)
		if mErr != nil {
			return ScaleFixtureResult{}, fmt.Errorf("marshal tiers_lower: %w", mErr)
		}
		anchorID := fmt.Sprintf("%s%06x", opts.AnchorPrefix, i+1)
		row := []any{
			g.id,
			anchorID,
			canonicalKey,
			tiersBytes,
			tiersLowerBytes,
			g.effectiveFrom,
			g.effectiveTo,
		}
		if hasSearchText {
			searchText := strings.TrimSpace(strings.Join(append(searchTokens, strings.ToLower(anchorID)), " "))
			row = append(row, searchText)
		}
		groupRows = append(groupRows, row)

		switch {
		case !g.effectiveFrom.After(today) && (g.effectiveTo == nil || !g.effectiveTo.Before(today)):
			openGroupIDs = append(openGroupIDs, g.id)
			openGroupTiers = append(openGroupTiers, g.tiers)
		case g.effectiveTo != nil && g.effectiveTo.Before(today):
			closedGroupIDs = append(closedGroupIDs, g.id)
		}
	}

	groupCols := []string{"id", "anchor_id", "canonical_key", "tiers", "tiers_lower", "effective_from", "effective_to"}
	if hasSearchText {
		groupCols = append(groupCols, "search_text")
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"academic_groups"}, groupCols, pgx.CopyFromRows(groupRows)); err != nil {
		return ScaleFixtureResult{}, fmt.Errorf("copy academic_groups: %w", err)
	}

	const (
		activeStudents     = 9500
		activeFaculty      = 450
		activeGuests       = 50
		deactivatedPersons = 1000
		totalPersons       = activeStudents + activeFaculty + activeGuests + deactivatedPersons
	)

	personRows := make([][]any, 0, totalPersons)
	studentAffilRows := make([][]any, 0, activeStudents+deactivatedPersons)
	employeeAffilRows := make([][]any, 0, activeFaculty+activeGuests)
	roleRows := make([][]any, 0, totalPersons)
	activeStudentIDs := make([]uuid.UUID, 0, activeStudents)
	guestIDs := make([]uuid.UUID, 0, activeGuests)

	for i := 0; i < totalPersons; i++ {
		pid := scaleDeterministicUUID(opts.UUIDNamespacePrefix, "person", i)
		switch {
		case i < activeStudents:
			personRows = append(personRows, []any{pid, fmt.Sprintf("Student %05d", i), fmt.Sprintf("student.%05d@scale.edu", i), fmt.Sprintf("+91-98000%05d", i), "ACTIVE"})
			studentAffilRows = append(studentAffilRows, []any{pid, fmt.Sprintf("ENR2025%05d", i)})
			roleRows = append(roleRows, []any{pid, "STUDENT"})
			activeStudentIDs = append(activeStudentIDs, pid)
		case i < activeStudents+activeFaculty:
			idx := i - activeStudents
			personRows = append(personRows, []any{pid, fmt.Sprintf("Faculty %04d", idx), fmt.Sprintf("faculty.%04d@scale.edu", idx), fmt.Sprintf("+91-97000%05d", idx), "ACTIVE"})
			employeeAffilRows = append(employeeAffilRows, []any{pid, fmt.Sprintf("FAC%05d", idx)})
			roleRows = append(roleRows, []any{pid, "FACULTY"})
		case i < activeStudents+activeFaculty+activeGuests:
			idx := i - activeStudents - activeFaculty
			personRows = append(personRows, []any{pid, fmt.Sprintf("Guest Instructor %03d", idx), fmt.Sprintf("guest.%03d@scale.edu", idx), fmt.Sprintf("+91-96000%05d", idx), "ACTIVE"})
			employeeAffilRows = append(employeeAffilRows, []any{pid, fmt.Sprintf("GST%05d", idx)})
			roleRows = append(roleRows, []any{pid, "GUEST_INSTRUCTOR"})
			guestIDs = append(guestIDs, pid)
		default:
			idx := i - activeStudents - activeFaculty - activeGuests
			personRows = append(personRows, []any{pid, fmt.Sprintf("Deactivated Student %04d", idx), fmt.Sprintf("deactivated.%04d@scale.edu", idx), nil, "DEACTIVATED"})
			studentAffilRows = append(studentAffilRows, []any{pid, fmt.Sprintf("ENR2018%05d", idx)})
			roleRows = append(roleRows, []any{pid, "STUDENT"})
		}
	}

	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"persons"}, []string{"id", "name", "email", "phone", "account_status"}, pgx.CopyFromRows(personRows)); err != nil {
		return ScaleFixtureResult{}, fmt.Errorf("copy persons: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"student_affiliations"}, []string{"person_id", "enrollment_number"}, pgx.CopyFromRows(studentAffilRows)); err != nil {
		return ScaleFixtureResult{}, fmt.Errorf("copy student_affiliations: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"employee_affiliations"}, []string{"person_id", "employee_id"}, pgx.CopyFromRows(employeeAffilRows)); err != nil {
		return ScaleFixtureResult{}, fmt.Errorf("copy employee_affiliations: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"person_roles"}, []string{"person_id", "role"}, pgx.CopyFromRows(roleRows)); err != nil {
		return ScaleFixtureResult{}, fmt.Errorf("copy person_roles: %w", err)
	}

	const (
		rolloverCohortCount   = 45
		rolloverStudentTarget = 3200
		closedTargets         = 15500
	)
	rolloverIDs := slices.Clone(openGroupIDs[:rolloverCohortCount])

	membershipRows := make([][]any, 0, activeStudents+closedTargets)
	activeStart := today.AddDate(0, -3, 0)
	hist1Start := today.AddDate(-3, 0, 0)
	hist1End := today.AddDate(-2, 0, 0)
	hist2Start := today.AddDate(-2, 0, 0)
	hist2End := today.AddDate(-1, 0, 0)

	for i, sid := range activeStudentIDs {
		var targetGroup uuid.UUID
		if opts.PickSingleCohort {
			targetGroup = openGroupIDs[i%len(openGroupIDs)]
		} else if i < rolloverStudentTarget {
			targetGroup = rolloverIDs[i%rolloverCohortCount]
		} else {
			remIdx := i - rolloverStudentTarget
			targetGroup = openGroupIDs[rolloverCohortCount+(remIdx%(len(openGroupIDs)-rolloverCohortCount))]
		}
		membershipRows = append(membershipRows, []any{
			scaleDeterministicUUID(opts.UUIDNamespacePrefix, "membership-active", i),
			targetGroup,
			sid,
			activeStart,
			nil,
		})
	}

	closedCount := 0
	for i := 0; i < activeStudents && closedCount < closedTargets; i++ {
		sid := activeStudentIDs[i]
		membershipRows = append(membershipRows, []any{
			scaleDeterministicUUID(opts.UUIDNamespacePrefix, "membership-hist1", i),
			closedGroupIDs[(i*7)%len(closedGroupIDs)],
			sid,
			hist1Start,
			hist1End,
		})
		closedCount++
		if closedCount < closedTargets && i < 6000 {
			membershipRows = append(membershipRows, []any{
				scaleDeterministicUUID(opts.UUIDNamespacePrefix, "membership-hist2", i),
				closedGroupIDs[(i*13+1)%len(closedGroupIDs)],
				sid,
				hist2Start,
				hist2End,
			})
			closedCount++
		}
	}

	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"academic_group_memberships"}, []string{"id", "academic_group_id", "student_id", "started_at", "ended_at"}, pgx.CopyFromRows(membershipRows)); err != nil {
		return ScaleFixtureResult{}, fmt.Errorf("copy academic_group_memberships: %w", err)
	}

	const (
		subjectCount        = 400
		groupsPerSubject    = 50
		sampleGuestGroupCnt = 25
	)
	subjectRows := make([][]any, 0, subjectCount)
	subjectMapRows := make([][]any, 0, subjectCount*groupsPerSubject)
	for s := 0; s < subjectCount; s++ {
		subID := scaleDeterministicUUID(opts.UUIDNamespacePrefix, "subject", s)
		subjectRows = append(subjectRows, []any{
			subID,
			fmt.Sprintf("SUBJ%04d", s+1),
			fmt.Sprintf("Academic Subject %04d", s+1),
		})
		for g := 0; g < groupsPerSubject; g++ {
			grp := groups[(s*groupsPerSubject+g)%len(groups)]
			subjectMapRows = append(subjectMapRows, []any{subID, grp.id})
		}
	}

	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"subjects"}, []string{"id", "subject_code", "name"}, pgx.CopyFromRows(subjectRows)); err != nil {
		return ScaleFixtureResult{}, fmt.Errorf("copy subjects: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"subject_academic_groups"}, []string{"subject_id", "academic_group_id"}, pgx.CopyFromRows(subjectMapRows)); err != nil {
		return ScaleFixtureResult{}, fmt.Errorf("copy subject_academic_groups: %w", err)
	}

	if opts.SeedAllocations {
		allocRows := make([][]any, 0, sampleGuestGroupCnt+(len(guestIDs)-1)*10)
		for g := 0; g < sampleGuestGroupCnt; g++ {
			allocRows = append(allocRows, []any{openGroupIDs[g], guestIDs[0]})
		}
		for gi := 1; gi < len(guestIDs); gi++ {
			for g := 0; g < 10; g++ {
				allocRows = append(allocRows, []any{openGroupIDs[(gi*11+g)%len(openGroupIDs)], guestIDs[gi]})
			}
		}
		if _, err := pool.CopyFrom(ctx, pgx.Identifier{"academic_group_instructor_allocations"}, []string{"academic_group_id", "instructor_id"}, pgx.CopyFromRows(allocRows)); err != nil {
			return ScaleFixtureResult{}, fmt.Errorf("copy instructor allocations: %w", err)
		}
	}

	var sampleOpen []map[string]*string
	if len(openGroupTiers) >= 20 {
		sampleOpen = slices.Clone(openGroupTiers[:20])
	} else {
		sampleOpen = slices.Clone(openGroupTiers)
	}

	return ScaleFixtureResult{
		GuestID:        guestIDs[0],
		StudentID:      activeStudentIDs[0],
		RolloverIDs:    rolloverIDs,
		OpenGroupTiers: sampleOpen,
	}, nil
}

func scaleDeterministicUUID(prefix, tag string, idx int) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%s:%s:%d", prefix, tag, idx)))
}

func buildScaleTiers(orderedKeys []string, tiers map[string]*string) (map[string]string, map[string]string, string, []string) {
	display := make(map[string]string, len(tiers))
	lower := make(map[string]string, len(tiers))
	sortedKeys := make([]string, 0, len(tiers))
	for k, ptr := range tiers {
		if ptr == nil {
			continue
		}
		trimmed := strings.TrimSpace(*ptr)
		if trimmed == "" {
			continue
		}
		lk := strings.ToLower(k)
		display[lk] = trimmed
		lower[lk] = strings.ToLower(trimmed)
		sortedKeys = append(sortedKeys, lk)
	}
	sort.Strings(sortedKeys)
	parts := make([]string, 0, len(sortedKeys))
	for _, k := range sortedKeys {
		parts = append(parts, k+"="+url.QueryEscape(lower[k]))
	}
	tokens := make([]string, 0, len(orderedKeys))
	for _, k := range orderedKeys {
		if v, ok := lower[k]; ok {
			tokens = append(tokens, v)
		}
	}
	return display, lower, strings.Join(parts, "|"), tokens
}

func generateScaleGroups(uuidPrefix string, today time.Time) []scaleGroupMeta {
	colleges := []string{"LIT", "SOE", "SOM", "SOL", "SOC"}
	btechBranches := []string{"CSE", "ECE", "ME", "CE"}
	btechSpecs := []string{"AI & ML", "Data Science", "Cyber Security", "Cloud Systems", "Core"}
	mbaSpecs := []string{"Finance", "Marketing", "Operations", "Analytics", "HR"}
	phdBranches := []string{"Computer Science", "AI & ML", "Applied Math", "Economics", "Physics"}
	divisions := []string{"A", "B", "C", "D"}
	sems := []string{"S1", "S2", "S3", "S4", "S5", "S6", "S7", "S8"}

	seenKeys := make(map[string]struct{}, 5000)
	out := make([]scaleGroupMeta, 0, 5000)
	sp := func(v string) *string { return &v }

	addGroup := func(tiers map[string]*string, effFrom time.Time, effTo *time.Time) {
		var keys []string
		for k, v := range tiers {
			if v != nil && strings.TrimSpace(*v) != "" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+"="+url.QueryEscape(strings.ToLower(strings.TrimSpace(*tiers[k]))))
		}
		key := strings.Join(parts, "|")
		if _, exists := seenKeys[key]; exists {
			return
		}
		seenKeys[key] = struct{}{}
		idx := len(out)
		out = append(out, scaleGroupMeta{
			id:            scaleDeterministicUUID(uuidPrefix, "group", idx),
			tiers:         tiers,
			effectiveFrom: effFrom,
			effectiveTo:   effTo,
		})
	}

	openStart := today.AddDate(0, -2, 0)
	openEnd := today.AddDate(0, 6, 0)
	for seq := 0; len(out) < 800; seq++ {
		col := colleges[seq%len(colleges)]
		var tiers map[string]*string
		switch seq % 4 {
		case 0:
			br := btechBranches[(seq/4)%len(btechBranches)]
			spec := btechSpecs[(seq/16)%len(btechSpecs)]
			batch := fmt.Sprintf("%d", 2024+((seq/80)%2))
			sem := sems[(seq/160)%4]
			div := fmt.Sprintf("%s%d", divisions[(seq/640)%len(divisions)], (seq/640)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("B.Tech"), "branch": sp(br), "specialization": sp(spec), "batch": sp(batch), "semester": sp(sem), "division": sp(div)}
		case 1:
			batch := fmt.Sprintf("%d", 2024+((seq/20)%2))
			sem := sems[(seq/40)%6]
			div := fmt.Sprintf("%s%d", divisions[seq%len(divisions)], (seq/160)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("BCA"), "batch": sp(batch), "semester": sp(sem), "division": sp(div)}
		case 2:
			spec := mbaSpecs[(seq/4)%len(mbaSpecs)]
			batch := fmt.Sprintf("%d", 2024+((seq/20)%4))
			sem := sems[(seq/80)%4]
			tiers = map[string]*string{"college": sp(col), "degree": sp("MBA"), "specialization": sp(spec), "batch": sp(batch), "semester": sp(sem)}
		default:
			br := phdBranches[(seq/4)%len(phdBranches)]
			batch := fmt.Sprintf("%d", 2020+((seq/20)%6))
			tiers = map[string]*string{"college": sp(col), "degree": sp("PhD"), "branch": sp(br), "batch": sp(batch)}
		}
		var effTo *time.Time
		if seq%2 == 0 {
			effTo = &openEnd
		}
		addGroup(tiers, openStart, effTo)
	}

	for seq := 0; len(out) < 4800; seq++ {
		histYearOffset := (seq % 5) + 1
		effFrom := today.AddDate(-histYearOffset, -6, 0)
		effTo := today.AddDate(-histYearOffset, -1, 0)
		col := colleges[seq%len(colleges)]
		batchYear := fmt.Sprintf("%d", today.Year()-histYearOffset)

		var tiers map[string]*string
		switch seq % 4 {
		case 0:
			br := btechBranches[(seq/5)%len(btechBranches)]
			spec := btechSpecs[(seq/20)%len(btechSpecs)]
			sem := sems[(seq/100)%len(sems)]
			div := fmt.Sprintf("D%d", (seq/800)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("B.Tech"), "branch": sp(br), "specialization": sp(spec), "batch": sp(batchYear), "semester": sp(sem), "division": sp(div)}
		case 1:
			sem := sems[(seq/5)%len(sems)]
			div := fmt.Sprintf("B%d", (seq/40)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("BCA"), "batch": sp(batchYear), "semester": sp(sem), "division": sp(div)}
		case 2:
			spec := mbaSpecs[(seq/5)%len(mbaSpecs)]
			sem := sems[(seq/25)%len(sems)]
			batchTag := fmt.Sprintf("%s-T%d", batchYear, (seq/200)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("MBA"), "specialization": sp(spec), "batch": sp(batchTag), "semester": sp(sem)}
		default:
			br := phdBranches[(seq/5)%len(phdBranches)]
			cohortTag := fmt.Sprintf("%s-R%d", batchYear, (seq/25)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("PhD"), "branch": sp(br), "batch": sp(cohortTag)}
		}
		addGroup(tiers, effFrom, &effTo)
	}

	nsFrom := today.AddDate(0, 1, 0)
	nsTo := today.AddDate(0, 7, 0)
	for seq := 0; len(out) < 5000; seq++ {
		col := colleges[seq%len(colleges)]
		br := btechBranches[(seq/5)%len(btechBranches)]
		spec := btechSpecs[(seq/20)%len(btechSpecs)]
		batch := fmt.Sprintf("%d-NS%d", today.Year()+1, (seq/100)+1)
		div := fmt.Sprintf("N%d", (seq%5)+1)
		tiers := map[string]*string{"college": sp(col), "degree": sp("B.Tech"), "branch": sp(br), "specialization": sp(spec), "batch": sp(batch), "semester": sp("S1"), "division": sp(div)}
		addGroup(tiers, nsFrom, &nsTo)
	}

	return out
}
