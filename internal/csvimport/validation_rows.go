package csvimport

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/slugutil"
)

type stage2And3State struct {
	seenStrings      map[string]struct{}
	seenSecondary    map[string]struct{}
	seenSubjectNames map[string]string
	seenStudentIDs   map[uuid.UUID]struct{}
	autoCreateMap    map[string]AutoCreateGroupPreview
	autoCreateList   []AutoCreateGroupPreview
	autoCreateSBMap  map[subBatchPreviewKey]struct{}
	autoCreateSBList []AutoCreateSubBatchPreview
	transitionsByKey map[string]*CohortTransitionSummary
}

func newStage2And3State() *stage2And3State {
	return &stage2And3State{
		seenStrings:      make(map[string]struct{}),
		seenSecondary:    make(map[string]struct{}),
		seenSubjectNames: make(map[string]string),
		seenStudentIDs:   make(map[uuid.UUID]struct{}),
		autoCreateMap:    make(map[string]AutoCreateGroupPreview),
		autoCreateList:   make([]AutoCreateGroupPreview, 0),
		autoCreateSBMap:  make(map[subBatchPreviewKey]struct{}),
		autoCreateSBList: make([]AutoCreateSubBatchPreview, 0),
		transitionsByKey: make(map[string]*CohortTransitionSummary),
	}
}

func buildStage2GroupLookups(
	levels []academic.HierarchyLevel,
	cache validationCache,
) (map[string]academic.AcademicGroup, map[uuid.UUID]map[string]*string, map[uuid.UUID]string, error) {
	resolvedByKey := make(map[string]academic.AcademicGroup, len(cache.academicGroupsByKey))
	for k, row := range cache.academicGroupsByKey {
		grp, mapErr := academic.ToAcademicGroup(levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
		if mapErr != nil {
			return nil, nil, nil, mapErr
		}
		resolvedByKey[k] = grp
	}

	groupTiersByID := make(map[uuid.UUID]map[string]*string, len(cache.academicGroupsByID))
	groupLabelByID := make(map[uuid.UUID]string, len(cache.academicGroupsByID))
	for gid, row := range cache.academicGroupsByID {
		var tiersMap map[string]*string
		if len(row.Tiers) > 0 {
			if uErr := json.Unmarshal(row.Tiers, &tiersMap); uErr != nil {
				return nil, nil, nil, fmt.Errorf("decode academic group tiers: %w", uErr)
			}
		}
		groupTiersByID[gid] = tiersMap
		lbl := academic.FormatGroupLabel(levels, tiersMap)
		if lbl == "" {
			lbl = row.CanonicalKey
		}
		groupLabelByID[gid] = lbl
	}

	return resolvedByKey, groupTiersByID, groupLabelByID, nil
}

func (st *stage2And3State) recordAutoCreatePreviews(vr *validatedRow) {
	if vr.failure != nil || vr.skippedExisting {
		return
	}
	if vr.autoCreateTarget != nil {
		if existing, ok := st.autoCreateMap[vr.autoCreateTarget.CanonicalKey]; ok {
			if !sameDateRange(existing.EffectiveFrom, existing.EffectiveTo, vr.autoCreateTarget.EffectiveFrom, vr.autoCreateTarget.EffectiveTo) {
				vr.failure = &rowFailure{
					code:    ErrCodeConflictingAutoCreateDates,
					message: fmt.Sprintf("Conflicting effective_from/effective_to dates for auto-created group %q", vr.autoCreateTarget.Label),
				}
				vr.autoCreateTarget = nil
				vr.autoCreateSubBatch = nil
				return
			}
		} else {
			st.autoCreateMap[vr.autoCreateTarget.CanonicalKey] = *vr.autoCreateTarget
			st.autoCreateList = append(st.autoCreateList, *vr.autoCreateTarget)
		}
	}

	if vr.autoCreateSubBatch == nil {
		return
	}
	sbKey := subBatchPreviewKey{
		canonicalKey: vr.autoCreateSubBatch.CanonicalKey,
		nameLower:    strings.ToLower(vr.autoCreateSubBatch.SubBatchName),
	}
	if _, ok := st.autoCreateSBMap[sbKey]; !ok {
		st.autoCreateSBMap[sbKey] = struct{}{}
		st.autoCreateSBList = append(st.autoCreateSBList, *vr.autoCreateSubBatch)
	}
}

func (st *stage2And3State) recordProgressionTransition(
	pdata progressionData,
	intakeKey string,
	groupTiersByID map[uuid.UUID]map[string]*string,
) {
	intakeChanged := false
	if intakeKey != "" {
		srcTiers := groupTiersByID[pdata.sourceGroupID]
		intakeChanged = intakeTierDiffers(intakeKey, srcTiers, pdata.tiers)
	}
	summary, exists := st.transitionsByKey[pdata.canonicalKey]
	if !exists {
		summary = &CohortTransitionSummary{
			TargetGroupID:  pdata.targetGroupID,
			TargetLabel:    pdata.targetLabel,
			StudentCount:   0,
			IsIntakeChange: false,
		}
		st.transitionsByKey[pdata.canonicalKey] = summary
	}
	summary.StudentCount++
	if intakeChanged {
		summary.IsIntakeChange = true
	}
}

func (st *stage2And3State) sortedCohortTransitions() []CohortTransitionSummary {
	transitions := make([]CohortTransitionSummary, 0, len(st.transitionsByKey))
	for _, summary := range st.transitionsByKey {
		transitions = append(transitions, *summary)
	}
	sort.Slice(transitions, func(i, j int) bool {
		return transitions[i].TargetLabel < transitions[j].TargetLabel
	})
	return transitions
}

func (st *stage2And3State) validateSingleRow(
	actorRole auth.Role,
	op Operation,
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	targetGroupIDs []uuid.UUID,
	opts ImportOptions,
	today time.Time,
	cache validationCache,
	resolvedByKey map[string]academic.AcademicGroup,
	groupLabelByID map[uuid.UUID]string,
	vr *validatedRow,
) error {
	var valErr error
	switch op {
	case OpAcademicGroupCreate:
		vr.parsed, vr.failure = validateAcademicGroupCreateRow(levels, values, defaultTiers, opts.Defaults, cache, st.seenStrings)
	case OpStudentOnboarding:
		vr.parsed, vr.autoCreateTarget, vr.autoCreateSubBatch, vr.skippedExisting, vr.failure = validateStudentOnboardingRow(levels, values, defaultTiers, opts, today, cache, resolvedByKey, st.seenStrings, st.seenSecondary)
	case OpProgression:
		vr.parsed, vr.autoCreateTarget, vr.autoCreateSubBatch, vr.failure, valErr = validateProgressionRow(levels, values, defaultTiers, opts.Defaults, today, cache, resolvedByKey, st.seenStudentIDs, st.seenStrings, st.seenSecondary)
	case OpCorrection:
		vr.parsed, vr.failure, valErr = validateCorrectionRow(levels, values, defaultTiers, cache, st.seenStudentIDs, st.seenStrings, st.seenSecondary)
	case OpStudentConclude:
		vr.parsed, vr.failure, valErr = validateStudentConcludeRow(values, opts.Defaults, cache, st.seenStudentIDs, st.seenStrings, st.seenSecondary)
	case OpSubBatchAssignment:
		vr.parsed, vr.autoCreateSubBatch, vr.skippedExisting, vr.failure, valErr = validateSubBatchAssignmentRow(values, opts.Defaults, cache, groupLabelByID, st.seenStudentIDs, st.seenStrings, st.seenSecondary)
	case OpSubjectContextAssignment:
		vr.parsed, vr.failure, valErr = validateSubjectContextRow(levels, values, defaultTiers, targetGroupIDs, cache, st.seenSubjectNames, st.seenStrings)
	case OpSpecialGroupMembership:
		vr.parsed, vr.failure, valErr = validateSpecialGroupRow(values, cache, st.seenStrings)
	case OpEmployeeOnboarding:
		vr.parsed, vr.failure = validateEmployeeOnboardingRow(actorRole, values, cache, st.seenStrings, st.seenSecondary)
	default:
		return badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
	}
	return valErr
}

func (s *Service) validateRowsStage2And3(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	levels []academic.HierarchyLevel,
	parsedRows []parsedCSVRow,
	defaultTiers map[string]*string,
	targetGroupIDs []uuid.UUID,
	opts ImportOptions,
) (stage2And3Output, error) {
	cache, err := s.prefetchValidationCache(ctx, op, levels, parsedRows, defaultTiers, targetGroupIDs, opts)
	if err != nil {
		return stage2And3Output{}, err
	}

	resolvedByKey, groupTiersByID, groupLabelByID, err := buildStage2GroupLookups(levels, cache)
	if err != nil {
		return stage2And3Output{}, err
	}

	intakeKey := findIntakeTierKey(levels)
	today := academic.NormalizeDate(time.Now().In(s.loc))
	st := newStage2And3State()
	out := make([]validatedRow, 0, len(parsedRows))

	for _, pr := range parsedRows {
		vr := validatedRow{
			rowNumber: pr.rowNumber,
			values:    pr.values,
		}
		if pr.colErr != "" {
			vr.failure = &rowFailure{code: ErrCodeInvalidColumnCount, message: pr.colErr}
			out = append(out, vr)
			continue
		}

		if valErr := st.validateSingleRow(actorRole, op, levels, pr.values, defaultTiers, targetGroupIDs, opts, today, cache, resolvedByKey, groupLabelByID, &vr); valErr != nil {
			return stage2And3Output{}, valErr
		}

		st.recordAutoCreatePreviews(&vr)
		if op == OpProgression && vr.failure == nil && !vr.skippedExisting {
			st.recordProgressionTransition(vr.parsed.(progressionData), intakeKey, groupTiersByID)
		}
		out = append(out, vr)
	}

	var cohortTransitions []CohortTransitionSummary
	if op == OpProgression {
		cohortTransitions = st.sortedCohortTransitions()
	}

	return stage2And3Output{
		rows:                 out,
		autoCreateGroups:     st.autoCreateList,
		autoCreateSubBatches: st.autoCreateSBList,
		cohortTransitions:    cohortTransitions,
		resolvedGroupsByKey:  resolvedByKey,
		resolvedSubBatches:   cache.subBatchesByGroupAndName,
	}, nil
}

func findIntakeTierKey(levels []academic.HierarchyLevel) string {
	for _, lvl := range levels {
		if lvl.TierRole == academic.TierRoleIntake {
			return lvl.Key
		}
	}
	return ""
}

func intakeTierDiffers(intakeKey string, srcTiers, dstTiers map[string]*string) bool {
	if intakeKey == "" {
		return false
	}
	var srcVal, dstVal string
	if v := srcTiers[intakeKey]; v != nil {
		srcVal = strings.TrimSpace(*v)
	}
	if v := dstTiers[intakeKey]; v != nil {
		dstVal = strings.TrimSpace(*v)
	}
	return !strings.EqualFold(srcVal, dstVal)
}

func resolveEffectiveDateRange(
	values map[string]string,
	defaults ImportDefaults,
	fallbackFrom time.Time,
) (time.Time, *time.Time, *rowFailure) {
	effFrom := fallbackFrom
	if rawFrom := strings.TrimSpace(values["effective_from"]); rawFrom != "" {
		parsedFrom, dateFail := parseRequiredDate(rawFrom, "effective_from")
		if dateFail != nil {
			return time.Time{}, nil, dateFail
		}
		effFrom = parsedFrom
	} else if defaults.EffectiveFrom != nil {
		effFrom = academic.NormalizeDate(*defaults.EffectiveFrom)
	}

	var effTo *time.Time
	if strings.TrimSpace(values["effective_to"]) != "" {
		var dateFail *rowFailure
		effTo, dateFail = parseOptionalDate(values["effective_to"], "effective_to")
		if dateFail != nil {
			return time.Time{}, nil, dateFail
		}
	} else if defaults.EffectiveTo != nil {
		t := academic.NormalizeDate(*defaults.EffectiveTo)
		effTo = &t
	}
	if effTo != nil && effTo.Before(effFrom) {
		return time.Time{}, nil, &rowFailure{code: academic.ErrCodeInvalidDateRange, message: "effective_to must be on or after effective_from"}
	}
	return effFrom, effTo, nil
}

func resolveSubBatchAutoCreatePreview(
	subBatchName *string,
	canonicalKey string,
	resolvedByKey map[string]academic.AcademicGroup,
	autoPreview *AutoCreateGroupPreview,
	cache validationCache,
) *AutoCreateSubBatchPreview {
	if subBatchName == nil {
		return nil
	}
	if existingGrp, found := resolvedByKey[canonicalKey]; found {
		key := subBatchCacheKey{groupID: existingGrp.ID, nameLower: strings.ToLower(*subBatchName)}
		if _, sbFound := cache.subBatchesByGroupAndName[key]; sbFound {
			return nil
		}
		gid := existingGrp.ID
		return &AutoCreateSubBatchPreview{
			AcademicGroupID:    &gid,
			CanonicalKey:       canonicalKey,
			AcademicGroupLabel: existingGrp.Label,
			SubBatchName:       *subBatchName,
		}
	}
	if autoPreview == nil {
		return nil
	}
	return &AutoCreateSubBatchPreview{
		AcademicGroupID:    nil,
		CanonicalKey:       canonicalKey,
		AcademicGroupLabel: autoPreview.Label,
		SubBatchName:       *subBatchName,
	}
}

func isAlreadyOnboardedStudent(email, enrKey, canonicalKey string, cache validationCache) bool {
	byEmail, emailFound := cache.personsByEmail[email]
	byEnroll, enrollFound := cache.personsByEnrollment[enrKey]
	if !emailFound || !enrollFound || byEmail.id != byEnroll.id {
		return false
	}
	existingGrp, grpFound := cache.academicGroupsByKey[canonicalKey]
	if !grpFound {
		return false
	}
	active, actFound := cache.activeMemberships[byEmail.id]
	return actFound && active.AcademicGroupID == existingGrp.ID
}

func validateAcademicGroupCreateRow(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	defaults ImportDefaults,
	cache validationCache,
	seenCanonical map[string]struct{},
) (academicGroupCreateData, *rowFailure) {
	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return academicGroupCreateData{}, tierFail
	}
	tiersDisplay, _, canonicalKey, err := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if err != nil {
		code, msg := classifyRowError(err)
		return academicGroupCreateData{}, &rowFailure{code: code, message: msg}
	}

	var effFrom time.Time
	switch {
	case strings.TrimSpace(values["effective_from"]) != "":
		var fail *rowFailure
		effFrom, fail = parseRequiredDate(values["effective_from"], "effective_from")
		if fail != nil {
			return academicGroupCreateData{}, fail
		}
	case defaults.EffectiveFrom != nil:
		effFrom = academic.NormalizeDate(*defaults.EffectiveFrom)
	default:
		return academicGroupCreateData{}, &rowFailure{code: ErrCodeInvalidDate, message: "effective_from is required (YYYY-MM-DD)"}
	}

	var effTo *time.Time
	if strings.TrimSpace(values["effective_to"]) != "" {
		var fail *rowFailure
		effTo, fail = parseOptionalDate(values["effective_to"], "effective_to")
		if fail != nil {
			return academicGroupCreateData{}, fail
		}
	} else if defaults.EffectiveTo != nil {
		t := academic.NormalizeDate(*defaults.EffectiveTo)
		effTo = &t
	}
	if effTo != nil && effTo.Before(effFrom) {
		return academicGroupCreateData{}, &rowFailure{code: academic.ErrCodeInvalidDateRange, message: "effective_to must be on or after effective_from"}
	}

	if _, dup := seenCanonical[canonicalKey]; dup {
		return academicGroupCreateData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: "Duplicate academic group tiers in CSV"}
	}
	seenCanonical[canonicalKey] = struct{}{}

	if _, exists := cache.academicGroupsByKey[canonicalKey]; exists {
		return academicGroupCreateData{}, &rowFailure{code: academic.ErrCodeAcademicGroupAlreadyExists, message: "An academic group with these tier values already exists"}
	}

	return academicGroupCreateData{
		canonicalKey:  canonicalKey,
		tiers:         tiersDisplay,
		effectiveFrom: effFrom,
		effectiveTo:   effTo,
	}, nil
}

func normalizeOptionalSubBatchName(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, academic.NoneTierSentinel) {
		return nil
	}
	return &trimmed
}

func validateStudentOnboardingRow(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	opts ImportOptions,
	today time.Time,
	cache validationCache,
	resolvedByKey map[string]academic.AcademicGroup,
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (studentOnboardingData, *AutoCreateGroupPreview, *AutoCreateSubBatchPreview, bool, *rowFailure) {
	name := strings.TrimSpace(values["name"])
	if name == "" {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeInvalidInput, message: "name is required"}
	}
	email, fail := normalizeEmail(values["email"])
	if fail != nil {
		return studentOnboardingData{}, nil, nil, false, fail
	}
	enrollment := strings.TrimSpace(values["enrollment_number"])
	if enrollment == "" {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeAffiliationRequired, message: "enrollment_number is required"}
	}

	if _, dup := seenEmails[email]; dup {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate email %q in CSV", email)}
	}
	enrKey := strings.ToLower(enrollment)
	if _, dup := seenEnrollments[enrKey]; dup {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate enrollment_number %q in CSV", enrollment)}
	}
	seenEmails[email] = struct{}{}
	seenEnrollments[enrKey] = struct{}{}

	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return studentOnboardingData{}, nil, nil, false, tierFail
	}
	tiersDisplay, _, canonicalKey, err := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if err != nil {
		code, msg := classifyRowError(err)
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: code, message: msg}
	}

	startedAt := time.Now().UTC()
	if rawStarted := strings.TrimSpace(values["started_at"]); rawStarted != "" {
		parsedTS, tsFail := parseTimestampFlexible(rawStarted, "started_at")
		if tsFail != nil {
			return studentOnboardingData{}, nil, nil, false, tsFail
		}
		startedAt = parsedTS
	} else if opts.Defaults.StartedAt != nil {
		startedAt = opts.Defaults.StartedAt.UTC()
	}

	effFrom, effTo, dateFail := resolveEffectiveDateRange(values, opts.Defaults, today)
	if dateFail != nil {
		return studentOnboardingData{}, nil, nil, false, dateFail
	}

	if opts.SkipAlreadyOnboarded && isAlreadyOnboardedStudent(email, enrKey, canonicalKey, cache) {
		return studentOnboardingData{}, nil, nil, true, nil
	}

	if _, emailFound := cache.personsByEmail[email]; emailFound {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeEmailAlreadyExists, message: fmt.Sprintf("A person with email %q already exists", email)}
	}
	if _, enrollFound := cache.personsByEnrollment[enrKey]; enrollFound {
		return studentOnboardingData{}, nil, nil, false, &rowFailure{code: ErrCodeEnrollmentAlreadyExists, message: fmt.Sprintf("Enrollment number %q already exists", enrollment)}
	}

	autoPreview, grpFail := inspectTargetGroupForAutoCreateFromCache(levels, tiersDisplay, canonicalKey, effFrom, effTo, today, cache)
	if grpFail != nil {
		return studentOnboardingData{}, nil, nil, false, grpFail
	}

	subBatchName := normalizeOptionalSubBatchName(values["sub_batch"])
	autoSBPreview := resolveSubBatchAutoCreatePreview(subBatchName, canonicalKey, resolvedByKey, autoPreview, cache)

	return studentOnboardingData{
		name:             name,
		email:            email,
		phone:            trimOptionalString(values["phone"]),
		enrollmentNumber: enrollment,
		canonicalKey:     canonicalKey,
		tiers:            tiersDisplay,
		subBatchName:     subBatchName,
		startedAt:        startedAt,
		effectiveFrom:    effFrom,
		effectiveTo:      effTo,
	}, autoPreview, autoSBPreview, false, nil
}

func resolveRequiredEffectiveAt(values map[string]string, defaults ImportDefaults) (time.Time, *rowFailure) {
	if rawEffAt := strings.TrimSpace(values["effective_at"]); rawEffAt != "" {
		return parseTimestampFlexible(rawEffAt, "effective_at")
	}
	if defaults.EffectiveAt != nil {
		return defaults.EffectiveAt.UTC(), nil
	}
	return time.Time{}, &rowFailure{code: ErrCodeInvalidTimestamp, message: "effective_at is required"}
}

func validateProgressionRow(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	defaults ImportDefaults,
	today time.Time,
	cache validationCache,
	resolvedByKey map[string]academic.AcademicGroup,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (progressionData, *AutoCreateGroupPreview, *AutoCreateSubBatchPreview, *rowFailure, error) {
	active, fail, err := resolveStudentWithActivePlacementFromCache(values, cache, seenStudentIDs, seenEmails, seenEnrollments)
	if err != nil {
		return progressionData{}, nil, nil, nil, err
	}
	if fail != nil {
		return progressionData{}, nil, nil, fail, nil
	}

	effectiveAt, tsFail := resolveRequiredEffectiveAt(values, defaults)
	if tsFail != nil {
		return progressionData{}, nil, nil, tsFail, nil
	}
	if !effectiveAt.After(active.startedAt) {
		return progressionData{}, nil, nil, &rowFailure{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the current placement started_at"}, nil
	}
	if active.activeSubBatchStart != nil && !effectiveAt.After(*active.activeSubBatchStart) {
		return progressionData{}, nil, nil, &rowFailure{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the active sub-batch membership started_at"}, nil
	}

	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return progressionData{}, nil, nil, tierFail, nil
	}
	tiersDisplay, _, canonicalKey, tierErr := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if tierErr != nil {
		code, msg := classifyRowError(tierErr)
		return progressionData{}, nil, nil, &rowFailure{code: code, message: msg}, nil
	}

	effFrom, effTo, dateFail := resolveEffectiveDateRange(values, defaults, today)
	if dateFail != nil {
		return progressionData{}, nil, nil, dateFail, nil
	}

	subBatchName := normalizeOptionalSubBatchName(values["sub_batch"])

	if existingGrp, found := resolvedByKey[canonicalKey]; found {
		if existingGrp.ID == active.activeGroupID {
			return progressionData{}, nil, nil, &rowFailure{code: ErrCodeAlreadyInTargetGroup, message: "Student is already placed in the target academic group"}, nil
		}
		if existingGrp.LifecycleState != academic.LifecycleOpen {
			return progressionData{}, nil, nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}, nil
		}

		autoSBPreview := resolveSubBatchAutoCreatePreview(subBatchName, canonicalKey, resolvedByKey, nil, cache)
		targetGID := existingGrp.ID
		return progressionData{
			studentID:          active.studentID,
			activeMembershipID: active.membershipID,
			sourceGroupID:      active.activeGroupID,
			targetGroupID:      &targetGID,
			canonicalKey:       canonicalKey,
			targetLabel:        existingGrp.Label,
			tiers:              tiersDisplay,
			subBatchName:       subBatchName,
			effectiveAt:        effectiveAt,
			effectiveFrom:      effFrom,
			effectiveTo:        effTo,
		}, nil, autoSBPreview, nil, nil
	}

	if deriveLifecycle(effFrom, effTo, today) != academic.LifecycleOpen {
		return progressionData{}, nil, nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Auto-created target academic group must be OPEN"}, nil
	}

	label := academic.FormatGroupLabel(levels, tiersDisplay)
	if label == "" {
		label = canonicalKey
	}
	preview := &AutoCreateGroupPreview{
		CanonicalKey:  canonicalKey,
		Label:         label,
		Tiers:         tiersDisplay,
		EffectiveFrom: effFrom,
		EffectiveTo:   effTo,
	}
	autoSBPreview := resolveSubBatchAutoCreatePreview(subBatchName, canonicalKey, resolvedByKey, preview, cache)

	return progressionData{
		studentID:          active.studentID,
		activeMembershipID: active.membershipID,
		sourceGroupID:      active.activeGroupID,
		targetGroupID:      nil,
		canonicalKey:       canonicalKey,
		targetLabel:        label,
		tiers:              tiersDisplay,
		subBatchName:       subBatchName,
		effectiveAt:        effectiveAt,
		effectiveFrom:      effFrom,
		effectiveTo:        effTo,
	}, preview, autoSBPreview, nil, nil
}

func validateCorrectionRow(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	cache validationCache,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (correctionData, *rowFailure, error) {
	active, fail, err := resolveStudentWithActivePlacementFromCache(values, cache, seenStudentIDs, seenEmails, seenEnrollments)
	if err != nil {
		return correctionData{}, nil, err
	}
	if fail != nil {
		return correctionData{}, fail, nil
	}

	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return correctionData{}, tierFail, nil
	}
	_, _, canonicalKey, tierErr := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if tierErr != nil {
		code, msg := classifyRowError(tierErr)
		return correctionData{}, &rowFailure{code: code, message: msg}, nil
	}

	grp, found := cache.academicGroupsByKey[canonicalKey]
	if !found {
		return correctionData{}, &rowFailure{code: ErrCodeAcademicGroupNotFound, message: "Target academic group does not exist (correction does not auto-create groups)"}, nil
	}
	if grp.LifecycleState != academic.LifecycleOpen {
		return correctionData{}, &rowFailure{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}, nil
	}
	targetGroupID, idErr := pgutil.UUIDFromPG(grp.ID)
	if idErr != nil {
		return correctionData{}, nil, fmt.Errorf("decode target group id: %w", idErr)
	}

	var subBatchID *uuid.UUID
	clearSubBatch := false
	rawSB := strings.TrimSpace(values["sub_batch"])
	if strings.EqualFold(rawSB, academic.NoneTierSentinel) {
		clearSubBatch = true
	} else if rawSB != "" {
		sbID, sbFound := cache.subBatchesByGroupAndName[subBatchCacheKey{
			groupID:   targetGroupID,
			nameLower: strings.ToLower(rawSB),
		}]
		if !sbFound {
			return correctionData{}, &rowFailure{
				code:    ErrCodeNotFound,
				message: fmt.Sprintf("Sub-batch %q does not exist in target academic group (correction does not auto-create sub-batches)", rawSB),
			}, nil
		}
		subBatchID = &sbID
	}

	return correctionData{
		studentID:          active.studentID,
		activeMembershipID: active.membershipID,
		targetGroupID:      targetGroupID,
		subBatchID:         subBatchID,
		clearSubBatch:      clearSubBatch,
	}, nil, nil
}

func validateStudentConcludeRow(
	values map[string]string,
	defaults ImportDefaults,
	cache validationCache,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (studentConcludeData, *rowFailure, error) {
	active, fail, err := resolveStudentWithActivePlacementFromCache(values, cache, seenStudentIDs, seenEmails, seenEnrollments)
	if err != nil {
		return studentConcludeData{}, nil, err
	}
	if fail != nil {
		return studentConcludeData{}, fail, nil
	}

	effectiveAt, tsFail := resolveRequiredEffectiveAt(values, defaults)
	if tsFail != nil {
		return studentConcludeData{}, tsFail, nil
	}

	if !effectiveAt.After(active.startedAt) {
		return studentConcludeData{}, &rowFailure{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the current placement started_at"}, nil
	}
	if active.activeSubBatchStart != nil && !effectiveAt.After(*active.activeSubBatchStart) {
		return studentConcludeData{}, &rowFailure{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the active sub-batch membership started_at"}, nil
	}

	return studentConcludeData{
		studentID:          active.studentID,
		activeMembershipID: active.membershipID,
		effectiveAt:        effectiveAt,
	}, nil, nil
}

func validateSubBatchAssignmentRow(
	values map[string]string,
	defaults ImportDefaults,
	cache validationCache,
	groupLabelByID map[uuid.UUID]string,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (subBatchAssignmentData, *AutoCreateSubBatchPreview, bool, *rowFailure, error) {
	active, fail, err := resolveStudentWithActivePlacementFromCache(values, cache, seenStudentIDs, seenEmails, seenEnrollments)
	if err != nil {
		return subBatchAssignmentData{}, nil, false, nil, err
	}
	if fail != nil {
		return subBatchAssignmentData{}, nil, false, fail, nil
	}

	rawSB := strings.TrimSpace(values["sub_batch"])
	if rawSB == "" {
		return subBatchAssignmentData{}, nil, false, &rowFailure{
			code:    ErrCodeInvalidInput,
			message: "sub_batch is required (use __none__ to clear an active sub-batch)",
		}, nil
	}

	effectiveAt, tsFail := resolveRequiredEffectiveAt(values, defaults)
	if tsFail != nil {
		return subBatchAssignmentData{}, nil, false, tsFail, nil
	}

	if effectiveAt.Before(active.startedAt) {
		return subBatchAssignmentData{}, nil, false, &rowFailure{
			code:    ErrCodeInvalidPlacementInterval,
			message: "effective_at cannot be before the parent placement started_at",
		}, nil
	}

	if strings.EqualFold(rawSB, academic.NoneTierSentinel) {
		if active.activeSubBatchID == nil {
			return subBatchAssignmentData{}, nil, true, nil, nil
		}
		if active.activeSubBatchStart != nil && !effectiveAt.After(*active.activeSubBatchStart) {
			return subBatchAssignmentData{}, nil, false, &rowFailure{
				code:    ErrCodeInvalidPlacementInterval,
				message: "effective_at must be strictly after the active sub-batch membership started_at",
			}, nil
		}
		return subBatchAssignmentData{
			studentID:          active.studentID,
			activeMembershipID: active.membershipID,
			activeGroupID:      active.activeGroupID,
			clearSubBatch:      true,
			effectiveAt:        effectiveAt,
		}, nil, false, nil, nil
	}

	if active.activeSubBatchName != nil && strings.EqualFold(*active.activeSubBatchName, rawSB) {
		return subBatchAssignmentData{}, nil, true, nil, nil
	}
	if active.activeSubBatchStart != nil && !effectiveAt.After(*active.activeSubBatchStart) {
		return subBatchAssignmentData{}, nil, false, &rowFailure{
			code:    ErrCodeInvalidPlacementInterval,
			message: "effective_at must be strictly after the active sub-batch membership started_at",
		}, nil
	}

	var autoSBPreview *AutoCreateSubBatchPreview
	key := subBatchCacheKey{groupID: active.activeGroupID, nameLower: strings.ToLower(rawSB)}
	if _, found := cache.subBatchesByGroupAndName[key]; !found {
		grp := cache.academicGroupsByID[active.activeGroupID]
		gid := active.activeGroupID
		lbl := groupLabelByID[active.activeGroupID]
		if lbl == "" {
			lbl = grp.CanonicalKey
		}
		autoSBPreview = &AutoCreateSubBatchPreview{
			AcademicGroupID:    &gid,
			CanonicalKey:       grp.CanonicalKey,
			AcademicGroupLabel: lbl,
			SubBatchName:       rawSB,
		}
	}

	sbNameCopy := rawSB
	return subBatchAssignmentData{
		studentID:          active.studentID,
		activeMembershipID: active.membershipID,
		activeGroupID:      active.activeGroupID,
		subBatchName:       &sbNameCopy,
		clearSubBatch:      false,
		effectiveAt:        effectiveAt,
	}, autoSBPreview, false, nil, nil
}

func resolveSubjectContextTargetGroupID(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	cache validationCache,
) (uuid.UUID, *rowFailure, error) {
	if rawAnchor := strings.TrimSpace(values["group_anchor_id"]); rawAnchor != "" {
		anchorKey := strings.ToLower(rawAnchor)
		if anchor, ok := slugutil.ExtractTrailingAnchorID(rawAnchor); ok {
			anchorKey = anchor
		}
		grp, found := cache.academicGroupsByAnchor[anchorKey]
		if !found {
			return uuid.Nil, &rowFailure{code: ErrCodeAcademicGroupNotFound, message: fmt.Sprintf("Academic group %q not found", rawAnchor)}, nil
		}
		uid, idErr := pgutil.UUIDFromPG(grp.ID)
		if idErr != nil {
			return uuid.Nil, nil, fmt.Errorf("decode academic group id: %w", idErr)
		}
		return uid, nil, nil
	}

	if len(levels) == 0 {
		return uuid.Nil, &rowFailure{code: ErrCodeAcademicGroupNotFound, message: "Academic hierarchy levels must be configured for tier-based subject assignment"}, nil
	}
	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return uuid.Nil, tierFail, nil
	}
	_, _, canonicalKey, tierErr := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if tierErr != nil {
		code, msg := classifyRowError(tierErr)
		return uuid.Nil, &rowFailure{code: code, message: msg}, nil
	}
	grp, found := cache.academicGroupsByKey[canonicalKey]
	if !found {
		return uuid.Nil, &rowFailure{code: ErrCodeAcademicGroupNotFound, message: "Target academic group does not exist"}, nil
	}
	uid, idErr := pgutil.UUIDFromPG(grp.ID)
	if idErr != nil {
		return uuid.Nil, nil, fmt.Errorf("decode academic group id: %w", idErr)
	}
	return uid, nil, nil
}

func validateSubjectContextRow(
	levels []academic.HierarchyLevel,
	values map[string]string,
	defaultTiers map[string]*string,
	targetGroupIDs []uuid.UUID,
	cache validationCache,
	seenSubjectNames map[string]string,
	seenPairs map[string]struct{},
) (subjectContextData, *rowFailure, error) {
	code := strings.TrimSpace(values["subject_code"])
	name := strings.TrimSpace(values["subject_name"])
	if code == "" {
		return subjectContextData{}, &rowFailure{code: ErrCodeInvalidInput, message: "subject_code is required"}, nil
	}
	if name == "" {
		return subjectContextData{}, &rowFailure{code: ErrCodeInvalidInput, message: "subject_name is required"}, nil
	}

	codeKey := strings.ToLower(code)
	if existing, found := cache.subjectsByCode[codeKey]; found && strings.TrimSpace(existing.Name) != name {
		return subjectContextData{}, &rowFailure{
			code:    ErrCodeSubjectNameMismatch,
			message: fmt.Sprintf("Subject code %q already exists with title %q", existing.SubjectCode, existing.Name),
		}, nil
	}
	if prevName, seen := seenSubjectNames[codeKey]; seen && prevName != name {
		return subjectContextData{}, &rowFailure{
			code:    ErrCodeSubjectNameMismatch,
			message: fmt.Sprintf("Conflicting subject_name %q for subject_code %q (expected %q)", name, code, prevName),
		}, nil
	}

	var rowTargetGroupID uuid.UUID
	pairKey := codeKey
	if len(targetGroupIDs) == 0 {
		gid, fail, err := resolveSubjectContextTargetGroupID(levels, values, defaultTiers, cache)
		if err != nil {
			return subjectContextData{}, nil, err
		}
		if fail != nil {
			return subjectContextData{}, fail, nil
		}
		rowTargetGroupID = gid
		pairKey = codeKey + "|" + rowTargetGroupID.String()
	}

	if _, dup := seenPairs[pairKey]; dup {
		if len(targetGroupIDs) == 0 {
			return subjectContextData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate subject_code %q for target academic group in CSV", code)}, nil
		}
		return subjectContextData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate subject_code %q in CSV", code)}, nil
	}
	seenSubjectNames[codeKey] = name
	seenPairs[pairKey] = struct{}{}

	return subjectContextData{
		subjectCode:   code,
		subjectName:   name,
		targetGroupID: rowTargetGroupID,
	}, nil, nil
}

func validateSpecialGroupRow(
	values map[string]string,
	cache validationCache,
	seenPairs map[string]struct{},
) (specialGroupMembershipData, *rowFailure, error) {
	rawGroup := strings.TrimSpace(values["special_group_anchor_id"])
	if rawGroup == "" {
		return specialGroupMembershipData{}, &rowFailure{code: ErrCodeInvalidInput, message: "special_group_anchor_id is required"}, nil
	}
	email, fail := normalizeEmail(values["email"])
	if fail != nil {
		return specialGroupMembershipData{}, fail, nil
	}

	sgID, sgFail, err := resolveSpecialGroupIDFromCache(rawGroup, cache)
	if err != nil {
		return specialGroupMembershipData{}, nil, err
	}

	pairKey := strings.ToLower(rawGroup) + "|" + email
	if sgID != uuid.Nil {
		pairKey = sgID.String() + "|" + email
	}
	if _, dup := seenPairs[pairKey]; dup {
		return specialGroupMembershipData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: "Duplicate special group membership in CSV"}, nil
	}
	seenPairs[pairKey] = struct{}{}

	if sgFail != nil {
		return specialGroupMembershipData{}, sgFail, nil
	}

	personRow, found := cache.personsByEmail[email]
	if !found {
		return specialGroupMembershipData{}, &rowFailure{code: ErrCodePersonNotFound, message: fmt.Sprintf("Person with email %q not found", email)}, nil
	}
	if personRow.accountStatus != "ACTIVE" {
		return specialGroupMembershipData{}, &rowFailure{code: ErrCodePersonDeactivated, message: "Person account is deactivated"}, nil
	}

	return specialGroupMembershipData{
		specialGroupID: sgID,
		personID:       personRow.id,
	}, nil, nil
}

func validateEmployeeExistingConflicts(
	actorRole auth.Role,
	email string,
	empID *string,
	cache validationCache,
) *rowFailure {
	existingPerson, found := cache.personsByEmail[email]
	if !found {
		if empID == nil {
			return nil
		}
		if _, taken := cache.employeeIDOwners[strings.ToLower(*empID)]; taken {
			return &rowFailure{
				code:    ErrCodeEmployeeIDAlreadyExists,
				message: fmt.Sprintf("Employee ID %q already belongs to another person", *empID),
			}
		}
		return nil
	}

	if existingPerson.accountStatus != "ACTIVE" {
		return &rowFailure{code: ErrCodePersonDeactivated, message: "Person account is deactivated"}
	}
	if actorRole == auth.RoleManagement && auth.HasElevatedRole(existingPerson.roles) {
		return &rowFailure{
			code:    ErrCodeForbidden,
			message: "MANAGEMENT cannot modify ADMIN or MANAGEMENT accounts",
		}
	}
	if empID == nil {
		return nil
	}
	if existingPerson.employeeID != nil {
		if !strings.EqualFold(strings.TrimSpace(*existingPerson.employeeID), *empID) {
			return &rowFailure{
				code:    ErrCodeEmployeeIDMismatch,
				message: fmt.Sprintf("Person already holds employee_id %q", *existingPerson.employeeID),
			}
		}
		return nil
	}
	if ownerID, taken := cache.employeeIDOwners[strings.ToLower(*empID)]; taken && ownerID != existingPerson.id {
		return &rowFailure{
			code:    ErrCodeEmployeeIDAlreadyExists,
			message: fmt.Sprintf("Employee ID %q already belongs to another person", *empID),
		}
	}
	return nil
}

func validateEmployeeOnboardingRow(
	actorRole auth.Role,
	values map[string]string,
	cache validationCache,
	seenEmails map[string]struct{},
	seenEmployeeIDs map[string]struct{},
) (employeeOnboardingData, *rowFailure) {
	name := strings.TrimSpace(values["name"])
	if name == "" {
		return employeeOnboardingData{}, &rowFailure{code: ErrCodeInvalidInput, message: "name is required"}
	}
	email, fail := normalizeEmail(values["email"])
	if fail != nil {
		return employeeOnboardingData{}, fail
	}

	roleStr := strings.ToUpper(strings.TrimSpace(values["role"]))
	if !isAllowedEmployeeCSVRole(auth.Role(roleStr)) {
		return employeeOnboardingData{}, &rowFailure{
			code:    ErrCodeInvalidRole,
			message: fmt.Sprintf("Role %q is invalid for EMPLOYEE_ONBOARDING (allowed: FACULTY, GUEST_INSTRUCTOR, MANAGEMENT)", values["role"]),
		}
	}
	if actorRole == auth.RoleManagement && auth.IsElevatedRole(auth.Role(roleStr)) {
		return employeeOnboardingData{}, &rowFailure{
			code:    ErrCodeForbidden,
			message: "MANAGEMENT cannot onboard or modify ADMIN or MANAGEMENT accounts",
		}
	}

	empID := trimOptionalString(values["employee_id"])
	if (auth.Role(roleStr) == auth.RoleFaculty || auth.Role(roleStr) == auth.RoleGuestInstructor) && empID == nil {
		return employeeOnboardingData{}, &rowFailure{
			code:    ErrCodeAffiliationRequired,
			message: "employee_id is required for FACULTY or GUEST_INSTRUCTOR",
		}
	}

	if _, dup := seenEmails[email]; dup {
		return employeeOnboardingData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate email %q in CSV", email)}
	}
	if empID != nil {
		empKey := strings.ToLower(*empID)
		if _, dup := seenEmployeeIDs[empKey]; dup {
			return employeeOnboardingData{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate employee_id %q in CSV", *empID)}
		}
		seenEmployeeIDs[empKey] = struct{}{}
	}
	seenEmails[email] = struct{}{}

	if conflictFail := validateEmployeeExistingConflicts(actorRole, email, empID, cache); conflictFail != nil {
		return employeeOnboardingData{}, conflictFail
	}

	return employeeOnboardingData{
		name:       name,
		email:      email,
		phone:      trimOptionalString(values["phone"]),
		employeeID: empID,
		role:       roleStr,
	}, nil
}
