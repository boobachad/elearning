package csvimport

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/slugutil"
)

type validationCache struct {
	academicGroupsByKey      map[string]db.GetAcademicGroupsByCanonicalKeysRow
	academicGroupsByID       map[uuid.UUID]db.GetAcademicGroupsByIDsRow
	academicGroupsByAnchor   map[string]db.GetAcademicGroupsByAnchorIDsRow
	personsByEmail           map[string]personCacheEntry
	personsByEnrollment      map[string]personCacheEntry
	activeMemberships        map[uuid.UUID]db.GetActiveStudentMembershipsByStudentIDsRow
	subBatchesByGroupAndName map[subBatchCacheKey]uuid.UUID
	employeeIDOwners         map[string]uuid.UUID
	subjectsByCode           map[string]db.Subject
	specialGroupsByAnchor    map[string]pgtype.UUID
	specialGroupsByID        map[uuid.UUID]pgtype.UUID
}

type validationPrefetchKeys struct {
	emails            []string
	enrollments       []string
	canonicalKeys     []string
	empIDs            []string
	subjectCodes      []string
	sgAnchors         []string
	sgUUIDs           []pgtype.UUID
	groupAnchors      []string
	hasSubBatchValues bool

	seenEmails       map[string]struct{}
	seenEnrollments  map[string]struct{}
	seenCanonical    map[string]struct{}
	seenEmpIDs       map[string]struct{}
	seenSubjectCodes map[string]struct{}
	seenSGAnchors    map[string]struct{}
	seenSGUUIDs      map[uuid.UUID]struct{}
	seenGroupAnchors map[string]struct{}
}

func newValidationCache() validationCache {
	return validationCache{
		academicGroupsByKey:      make(map[string]db.GetAcademicGroupsByCanonicalKeysRow),
		academicGroupsByID:       make(map[uuid.UUID]db.GetAcademicGroupsByIDsRow),
		academicGroupsByAnchor:   make(map[string]db.GetAcademicGroupsByAnchorIDsRow),
		personsByEmail:           make(map[string]personCacheEntry),
		personsByEnrollment:      make(map[string]personCacheEntry),
		activeMemberships:        make(map[uuid.UUID]db.GetActiveStudentMembershipsByStudentIDsRow),
		subBatchesByGroupAndName: make(map[subBatchCacheKey]uuid.UUID),
		employeeIDOwners:         make(map[string]uuid.UUID),
		subjectsByCode:           make(map[string]db.Subject),
		specialGroupsByAnchor:    make(map[string]pgtype.UUID),
		specialGroupsByID:        make(map[uuid.UUID]pgtype.UUID),
	}
}

func newValidationPrefetchKeys() validationPrefetchKeys {
	return validationPrefetchKeys{
		seenEmails:       make(map[string]struct{}),
		seenEnrollments:  make(map[string]struct{}),
		seenCanonical:    make(map[string]struct{}),
		seenEmpIDs:       make(map[string]struct{}),
		seenSubjectCodes: make(map[string]struct{}),
		seenSGAnchors:    make(map[string]struct{}),
		seenSGUUIDs:      make(map[uuid.UUID]struct{}),
		seenGroupAnchors: make(map[string]struct{}),
	}
}

func appendUniqueString(seen map[string]struct{}, slice []string, val string) []string {
	if val == "" {
		return slice
	}
	if _, ok := seen[val]; ok {
		return slice
	}
	seen[val] = struct{}{}
	return append(slice, val)
}

func (k *validationPrefetchKeys) addEmail(raw string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return
	}
	if email, fail := normalizeEmail(trimmed); fail == nil {
		k.emails = appendUniqueString(k.seenEmails, k.emails, email)
	}
}

func (k *validationPrefetchKeys) addEnrollment(raw string) {
	enr := strings.ToLower(strings.TrimSpace(raw))
	k.enrollments = appendUniqueString(k.seenEnrollments, k.enrollments, enr)
}

func (k *validationPrefetchKeys) addTierCanonicalKey(levels []academic.HierarchyLevel, values map[string]string, defaultTiers map[string]*string) {
	if len(levels) == 0 {
		return
	}
	rawTiers, tierFail := mergeRowTiersWithDefaults(levels, values, defaultTiers)
	if tierFail != nil {
		return
	}
	_, _, canonicalKey, err := academic.BuildAcademicGroupTiers(levels, rawTiers)
	if err != nil {
		return
	}
	k.canonicalKeys = appendUniqueString(k.seenCanonical, k.canonicalKeys, canonicalKey)
}

func (k *validationPrefetchKeys) checkSubBatchValue(values map[string]string) {
	if k.hasSubBatchValues {
		return
	}
	sb := strings.TrimSpace(values["sub_batch"])
	if sb != "" && !strings.EqualFold(sb, academic.NoneTierSentinel) {
		k.hasSubBatchValues = true
	}
}

func (k *validationPrefetchKeys) addSubjectContextKeys(levels []academic.HierarchyLevel, values map[string]string, defaultTiers map[string]*string, targetGroupIDs []uuid.UUID) {
	code := strings.ToLower(strings.TrimSpace(values["subject_code"]))
	k.subjectCodes = appendUniqueString(k.seenSubjectCodes, k.subjectCodes, code)
	if len(targetGroupIDs) > 0 {
		return
	}
	rawAnchor := strings.TrimSpace(values["group_anchor_id"])
	if rawAnchor == "" {
		k.addTierCanonicalKey(levels, values, defaultTiers)
		return
	}
	anchorKey := strings.ToLower(rawAnchor)
	if anchor, ok := slugutil.ExtractTrailingAnchorID(rawAnchor); ok {
		anchorKey = anchor
	}
	k.groupAnchors = appendUniqueString(k.seenGroupAnchors, k.groupAnchors, anchorKey)
}

func (k *validationPrefetchKeys) addSpecialGroupKeys(values map[string]string) {
	k.addEmail(values["email"])
	rawGroup := strings.TrimSpace(values["special_group_anchor_id"])
	if rawGroup == "" {
		return
	}
	if anchor, ok := slugutil.ExtractTrailingAnchorID(rawGroup); ok {
		k.sgAnchors = appendUniqueString(k.seenSGAnchors, k.sgAnchors, anchor)
		return
	}
	uid, parseErr := uuid.Parse(rawGroup)
	if parseErr != nil {
		return
	}
	if _, seen := k.seenSGUUIDs[uid]; !seen {
		k.seenSGUUIDs[uid] = struct{}{}
		k.sgUUIDs = append(k.sgUUIDs, pgutil.UUID(uid))
	}
}

func collectValidationPrefetchKeys(
	op Operation,
	levels []academic.HierarchyLevel,
	parsedRows []parsedCSVRow,
	defaultTiers map[string]*string,
	targetGroupIDs []uuid.UUID,
) validationPrefetchKeys {
	keys := newValidationPrefetchKeys()
	for _, pr := range parsedRows {
		if pr.colErr != "" {
			continue
		}
		switch op {
		case OpAcademicGroupCreate:
			keys.addTierCanonicalKey(levels, pr.values, defaultTiers)
		case OpStudentOnboarding, OpProgression, OpCorrection:
			keys.addEmail(pr.values["email"])
			keys.addEnrollment(pr.values["enrollment_number"])
			keys.addTierCanonicalKey(levels, pr.values, defaultTiers)
			keys.checkSubBatchValue(pr.values)
		case OpStudentConclude:
			keys.addEmail(pr.values["email"])
			keys.addEnrollment(pr.values["enrollment_number"])
		case OpSubBatchAssignment:
			keys.addEmail(pr.values["email"])
			keys.addEnrollment(pr.values["enrollment_number"])
			keys.checkSubBatchValue(pr.values)
		case OpSubjectContextAssignment:
			keys.addSubjectContextKeys(levels, pr.values, defaultTiers, targetGroupIDs)
		case OpSpecialGroupMembership:
			keys.addSpecialGroupKeys(pr.values)
		case OpEmployeeOnboarding:
			keys.addEmail(pr.values["email"])
			empID := strings.ToLower(strings.TrimSpace(pr.values["employee_id"]))
			keys.empIDs = appendUniqueString(keys.seenEmpIDs, keys.empIDs, empID)
		}
	}
	return keys
}

func (s *Service) prefetchValidationCache(
	ctx context.Context,
	op Operation,
	levels []academic.HierarchyLevel,
	parsedRows []parsedCSVRow,
	defaultTiers map[string]*string,
	targetGroupIDs []uuid.UUID,
	opts ImportOptions,
) (validationCache, error) {
	cache := newValidationCache()
	keys := collectValidationPrefetchKeys(op, levels, parsedRows, defaultTiers, targetGroupIDs)

	if err := s.prefetchPersonsAndAffiliations(ctx, op, parsedRows, keys, opts, &cache); err != nil {
		return validationCache{}, err
	}
	if err := s.prefetchSubjectsAndGroups(ctx, keys, &cache); err != nil {
		return validationCache{}, err
	}
	if err := s.prefetchActiveGroupsAndSubBatches(ctx, op, keys.hasSubBatchValues, &cache); err != nil {
		return validationCache{}, err
	}

	return cache, nil
}

func (s *Service) prefetchPersonsAndAffiliations(
	ctx context.Context,
	op Operation,
	parsedRows []parsedCSVRow,
	keys validationPrefetchKeys,
	opts ImportOptions,
	cache *validationCache,
) error {
	if err := s.prefetchPersonsByEmail(ctx, keys.emails, cache); err != nil {
		return err
	}
	if err := s.prefetchPersonsByEnrollment(ctx, keys.enrollments, cache); err != nil {
		return err
	}
	if err := s.prefetchActiveMemberships(ctx, op, parsedRows, opts, cache); err != nil {
		return err
	}
	return s.prefetchEmployeeIDs(ctx, keys.empIDs, cache)
}

func (s *Service) prefetchPersonsByEmail(ctx context.Context, emails []string, cache *validationCache) error {
	if len(emails) == 0 {
		return nil
	}
	rows, err := s.queries.GetPersonDetailsByEmailsLower(ctx, emails)
	if err != nil {
		return fmt.Errorf("batch lookup persons by email: %w", err)
	}
	for _, r := range rows {
		id, idErr := pgutil.UUIDFromPG(r.ID)
		if idErr != nil {
			return fmt.Errorf("decode person id: %w", idErr)
		}
		cache.personsByEmail[strings.ToLower(r.Email)] = personCacheEntry{
			id:               id,
			pgID:             r.ID,
			name:             r.Name,
			email:            r.Email,
			accountStatus:    r.AccountStatus,
			enrollmentNumber: r.EnrollmentNumber,
			employeeID:       r.EmployeeID,
			roles:            r.Roles,
		}
	}
	return nil
}

func (s *Service) prefetchPersonsByEnrollment(ctx context.Context, enrollments []string, cache *validationCache) error {
	if len(enrollments) == 0 {
		return nil
	}
	rows, err := s.queries.GetPersonDetailsByEnrollmentsLower(ctx, enrollments)
	if err != nil {
		return fmt.Errorf("batch lookup persons by enrollment: %w", err)
	}
	for _, r := range rows {
		id, idErr := pgutil.UUIDFromPG(r.ID)
		if idErr != nil {
			return fmt.Errorf("decode student person id: %w", idErr)
		}
		enr := r.EnrollmentNumber
		cache.personsByEnrollment[strings.ToLower(enr)] = personCacheEntry{
			id:               id,
			pgID:             r.ID,
			name:             r.Name,
			email:            r.Email,
			accountStatus:    r.AccountStatus,
			enrollmentNumber: &enr,
			employeeID:       r.EmployeeID,
			roles:            r.Roles,
		}
	}
	return nil
}

func needsActiveMembershipPrefetch(op Operation, opts ImportOptions) bool {
	switch op {
	case OpProgression, OpCorrection, OpStudentConclude, OpSubBatchAssignment:
		return true
	case OpStudentOnboarding:
		return opts.SkipAlreadyOnboarded
	default:
		return false
	}
}

func collectActiveMembershipStudentIDs(op Operation, parsedRows []parsedCSVRow, cache *validationCache) []pgtype.UUID {
	seen := make(map[uuid.UUID]struct{})
	var ids []pgtype.UUID
	add := func(id uuid.UUID, pgID pgtype.UUID) {
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, pgID)
	}

	if op != OpStudentOnboarding {
		for _, p := range cache.personsByEmail {
			add(p.id, p.pgID)
		}
		for _, p := range cache.personsByEnrollment {
			add(p.id, p.pgID)
		}
		return ids
	}

	for _, pr := range parsedRows {
		if pr.colErr != "" {
			continue
		}
		email, fail := normalizeEmail(pr.values["email"])
		if fail != nil {
			continue
		}
		enrKey := strings.ToLower(strings.TrimSpace(pr.values["enrollment_number"]))
		byEmail, ok1 := cache.personsByEmail[email]
		byEnroll, ok2 := cache.personsByEnrollment[enrKey]
		if ok1 && ok2 && byEmail.id == byEnroll.id {
			add(byEmail.id, byEmail.pgID)
		}
	}
	return ids
}

func (s *Service) prefetchActiveMemberships(
	ctx context.Context,
	op Operation,
	parsedRows []parsedCSVRow,
	opts ImportOptions,
	cache *validationCache,
) error {
	if !needsActiveMembershipPrefetch(op, opts) {
		return nil
	}
	studentPGIDs := collectActiveMembershipStudentIDs(op, parsedRows, cache)
	if len(studentPGIDs) == 0 {
		return nil
	}
	rows, err := s.queries.GetActiveStudentMembershipsByStudentIDs(ctx, studentPGIDs)
	if err != nil {
		return fmt.Errorf("batch lookup active student memberships: %w", err)
	}
	for _, m := range rows {
		sid, idErr := pgutil.UUIDFromPG(m.StudentID)
		if idErr != nil {
			return fmt.Errorf("decode membership student_id: %w", idErr)
		}
		cache.activeMemberships[sid] = m
	}
	return nil
}

func (s *Service) prefetchEmployeeIDs(ctx context.Context, empIDs []string, cache *validationCache) error {
	if len(empIDs) == 0 {
		return nil
	}
	rows, err := s.queries.GetEmployeeAffiliationsByEmployeeIDsLower(ctx, empIDs)
	if err != nil {
		return fmt.Errorf("batch lookup employee affiliations: %w", err)
	}
	for _, r := range rows {
		pid, idErr := pgutil.UUIDFromPG(r.PersonID)
		if idErr != nil {
			return fmt.Errorf("decode employee person_id: %w", idErr)
		}
		cache.employeeIDOwners[strings.ToLower(r.EmployeeID)] = pid
	}
	return nil
}

func (s *Service) prefetchSubjectsAndGroups(ctx context.Context, keys validationPrefetchKeys, cache *validationCache) error {
	if len(keys.subjectCodes) > 0 {
		rows, err := s.queries.GetSubjectsByCodesLower(ctx, keys.subjectCodes)
		if err != nil {
			return fmt.Errorf("batch lookup subjects: %w", err)
		}
		for _, subj := range rows {
			cache.subjectsByCode[strings.ToLower(subj.SubjectCode)] = subj
		}
	}
	if err := s.prefetchSpecialGroups(ctx, keys.sgAnchors, keys.sgUUIDs, cache); err != nil {
		return err
	}
	return s.prefetchAcademicGroups(ctx, keys.groupAnchors, keys.canonicalKeys, cache)
}

func (s *Service) prefetchSpecialGroups(ctx context.Context, sgAnchors []string, sgUUIDs []pgtype.UUID, cache *validationCache) error {
	if len(sgAnchors) > 0 {
		rows, err := s.queries.GetSpecialGroupsByAnchorIDs(ctx, db.GetSpecialGroupsByAnchorIDsParams{
			InstitutionTz: s.loc.String(),
			AnchorIds:     sgAnchors,
		})
		if err != nil {
			return fmt.Errorf("batch lookup special groups by anchor: %w", err)
		}
		for _, sg := range rows {
			cache.specialGroupsByAnchor[strings.ToLower(sg.AnchorID)] = sg.ID
		}
	}
	if len(sgUUIDs) == 0 {
		return nil
	}
	rows, err := s.queries.GetSpecialGroupsByIDs(ctx, db.GetSpecialGroupsByIDsParams{
		InstitutionTz: s.loc.String(),
		Ids:           sgUUIDs,
	})
	if err != nil {
		return fmt.Errorf("batch lookup special groups by id: %w", err)
	}
	for _, sg := range rows {
		id, idErr := pgutil.UUIDFromPG(sg.ID)
		if idErr != nil {
			return fmt.Errorf("decode special group id: %w", idErr)
		}
		cache.specialGroupsByID[id] = sg.ID
	}
	return nil
}

func (s *Service) prefetchAcademicGroups(ctx context.Context, groupAnchors, canonicalKeys []string, cache *validationCache) error {
	if len(groupAnchors) > 0 {
		rows, err := s.queries.GetAcademicGroupsByAnchorIDs(ctx, db.GetAcademicGroupsByAnchorIDsParams{
			InstitutionTz: s.loc.String(),
			AnchorIds:     groupAnchors,
		})
		if err != nil {
			return fmt.Errorf("batch lookup academic groups by anchor: %w", err)
		}
		for _, ag := range rows {
			cache.academicGroupsByAnchor[strings.ToLower(ag.AnchorID)] = ag
		}
	}
	if len(canonicalKeys) == 0 {
		return nil
	}
	rows, err := s.queries.GetAcademicGroupsByCanonicalKeys(ctx, db.GetAcademicGroupsByCanonicalKeysParams{
		InstitutionTz: s.loc.String(),
		CanonicalKeys: canonicalKeys,
	})
	if err != nil {
		return fmt.Errorf("batch lookup academic groups by canonical_key: %w", err)
	}
	for _, ag := range rows {
		cache.academicGroupsByKey[ag.CanonicalKey] = ag
	}
	return nil
}

func (s *Service) prefetchActiveGroupsAndSubBatches(
	ctx context.Context,
	op Operation,
	hasSubBatchValues bool,
	cache *validationCache,
) error {
	if err := s.prefetchActiveMembershipGroups(ctx, op, cache); err != nil {
		return err
	}
	if !hasSubBatchValues {
		return nil
	}
	return s.prefetchSubBatches(ctx, op, cache)
}

func (s *Service) prefetchActiveMembershipGroups(ctx context.Context, op Operation, cache *validationCache) error {
	if (op != OpProgression && op != OpSubBatchAssignment) || len(cache.activeMemberships) == 0 {
		return nil
	}
	seenGIDs := make(map[uuid.UUID]struct{})
	var activeGroupPGIDs []pgtype.UUID
	for _, m := range cache.activeMemberships {
		gid, gErr := pgutil.UUIDFromPG(m.AcademicGroupID)
		if gErr != nil {
			return fmt.Errorf("decode active membership academic_group_id: %w", gErr)
		}
		if _, ok := seenGIDs[gid]; !ok {
			seenGIDs[gid] = struct{}{}
			activeGroupPGIDs = append(activeGroupPGIDs, m.AcademicGroupID)
		}
	}
	if len(activeGroupPGIDs) == 0 {
		return nil
	}
	grpRows, gErr := s.queries.GetAcademicGroupsByIDs(ctx, db.GetAcademicGroupsByIDsParams{
		InstitutionTz: s.loc.String(),
		Ids:           activeGroupPGIDs,
	})
	if gErr != nil {
		return fmt.Errorf("batch lookup active academic groups by id: %w", gErr)
	}
	for _, ag := range grpRows {
		gid, idErr := pgutil.UUIDFromPG(ag.ID)
		if idErr != nil {
			return fmt.Errorf("decode academic group id: %w", idErr)
		}
		cache.academicGroupsByID[gid] = ag
	}
	return nil
}

func (s *Service) prefetchSubBatches(ctx context.Context, op Operation, cache *validationCache) error {
	seenSBGroupIDs := make(map[uuid.UUID]struct{})
	var sbGroupPGIDs []pgtype.UUID
	addGroup := func(gid uuid.UUID, pgID pgtype.UUID) {
		if _, ok := seenSBGroupIDs[gid]; ok {
			return
		}
		seenSBGroupIDs[gid] = struct{}{}
		sbGroupPGIDs = append(sbGroupPGIDs, pgID)
	}

	for _, ag := range cache.academicGroupsByKey {
		gid, gErr := pgutil.UUIDFromPG(ag.ID)
		if gErr != nil {
			return fmt.Errorf("decode academic group id for sub-batch lookup: %w", gErr)
		}
		addGroup(gid, ag.ID)
	}
	if op == OpSubBatchAssignment {
		for gid, ag := range cache.academicGroupsByID {
			addGroup(gid, ag.ID)
		}
	}
	if len(sbGroupPGIDs) == 0 {
		return nil
	}

	sbRows, sbErr := s.queries.ListAcademicSubBatchesByGroupIDs(ctx, sbGroupPGIDs)
	if sbErr != nil {
		return fmt.Errorf("batch lookup academic sub-batches: %w", sbErr)
	}
	for _, sb := range sbRows {
		gid, gErr := pgutil.UUIDFromPG(sb.AcademicGroupID)
		if gErr != nil {
			return fmt.Errorf("decode sub-batch academic_group_id: %w", gErr)
		}
		sbid, idErr := pgutil.UUIDFromPG(sb.ID)
		if idErr != nil {
			return fmt.Errorf("decode sub-batch id: %w", idErr)
		}
		cache.subBatchesByGroupAndName[subBatchCacheKey{
			groupID:   gid,
			nameLower: strings.ToLower(sb.Name),
		}] = sbid
	}
	return nil
}

func lookupStudentByIdentifiers(
	rawEnrollment string,
	normEmail string,
	cache validationCache,
) (personCacheEntry, *rowFailure) {
	var byEnroll personCacheEntry
	var hasEnroll bool
	if rawEnrollment != "" {
		entry, ok := cache.personsByEnrollment[strings.ToLower(rawEnrollment)]
		if !ok {
			return personCacheEntry{}, &rowFailure{code: ErrCodePersonNotFound, message: fmt.Sprintf("Student with enrollment_number %q not found", rawEnrollment)}
		}
		byEnroll = entry
		hasEnroll = true
	}

	var byEmail personCacheEntry
	var hasEmail bool
	if normEmail != "" {
		entry, ok := cache.personsByEmail[normEmail]
		if !ok {
			return personCacheEntry{}, &rowFailure{code: ErrCodePersonNotFound, message: fmt.Sprintf("Student with email %q not found", normEmail)}
		}
		byEmail = entry
		hasEmail = true
	}

	if hasEnroll && hasEmail {
		if byEnroll.id != byEmail.id {
			return personCacheEntry{}, &rowFailure{code: ErrCodeStudentMismatch, message: "enrollment_number and email refer to different persons"}
		}
		return byEnroll, nil
	}
	if hasEnroll {
		return byEnroll, nil
	}
	return byEmail, nil
}

func decodeActivePlacement(studentID uuid.UUID, active db.GetActiveStudentMembershipsByStudentIDsRow) (resolvedActivePlacement, error) {
	membershipID, err := pgutil.UUIDFromPG(active.ID)
	if err != nil {
		return resolvedActivePlacement{}, fmt.Errorf("decode membership id: %w", err)
	}
	activeGroupID, err := pgutil.UUIDFromPG(active.AcademicGroupID)
	if err != nil {
		return resolvedActivePlacement{}, fmt.Errorf("decode active academic_group_id: %w", err)
	}

	var activeSBID *uuid.UUID
	if active.SubBatchID.Valid {
		sbID, sbErr := pgutil.UUIDFromPG(active.SubBatchID)
		if sbErr != nil {
			return resolvedActivePlacement{}, fmt.Errorf("decode active sub_batch_id: %w", sbErr)
		}
		activeSBID = &sbID
	}

	var activeSBStart *time.Time
	if active.SubBatchStartedAt.Valid {
		t := active.SubBatchStartedAt.Time.UTC()
		activeSBStart = &t
	}

	return resolvedActivePlacement{
		studentID:           studentID,
		membershipID:        membershipID,
		activeGroupID:       activeGroupID,
		startedAt:           active.StartedAt.Time.UTC(),
		activeSubBatchID:    activeSBID,
		activeSubBatchName:  active.SubBatchName,
		activeSubBatchStart: activeSBStart,
	}, nil
}

func resolveStudentWithActivePlacementFromCache(
	values map[string]string,
	cache validationCache,
	seenStudentIDs map[uuid.UUID]struct{},
	seenEmails map[string]struct{},
	seenEnrollments map[string]struct{},
) (resolvedActivePlacement, *rowFailure, error) {
	rawEnrollment := strings.TrimSpace(values["enrollment_number"])
	rawEmail := strings.TrimSpace(values["email"])
	if rawEnrollment == "" && rawEmail == "" {
		return resolvedActivePlacement{}, &rowFailure{code: ErrCodeInvalidInput, message: "enrollment_number or email is required"}, nil
	}

	var normEmail string
	if rawEmail != "" {
		var fail *rowFailure
		normEmail, fail = normalizeEmail(rawEmail)
		if fail != nil {
			return resolvedActivePlacement{}, fail, nil
		}
		if _, dup := seenEmails[normEmail]; dup {
			return resolvedActivePlacement{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate student email %q in CSV", normEmail)}, nil
		}
		seenEmails[normEmail] = struct{}{}
	}
	if rawEnrollment != "" {
		enrKey := strings.ToLower(rawEnrollment)
		if _, dup := seenEnrollments[enrKey]; dup {
			return resolvedActivePlacement{}, &rowFailure{code: ErrCodeDuplicateInFile, message: fmt.Sprintf("Duplicate student enrollment_number %q in CSV", rawEnrollment)}, nil
		}
		seenEnrollments[enrKey] = struct{}{}
	}

	resolved, fail := lookupStudentByIdentifiers(rawEnrollment, normEmail, cache)
	if fail != nil {
		return resolvedActivePlacement{}, fail, nil
	}

	if _, dup := seenStudentIDs[resolved.id]; dup {
		return resolvedActivePlacement{}, &rowFailure{code: ErrCodeDuplicateInFile, message: "Duplicate student in CSV"}, nil
	}
	seenStudentIDs[resolved.id] = struct{}{}

	if resolved.accountStatus != "ACTIVE" {
		return resolvedActivePlacement{}, &rowFailure{code: ErrCodePersonDeactivated, message: "Student account is deactivated"}, nil
	}
	if !hasRole(resolved.roles, auth.RoleStudent) {
		return resolvedActivePlacement{}, &rowFailure{code: ErrCodeInvalidRole, message: "Person does not hold STUDENT role"}, nil
	}

	active, hasActive := cache.activeMemberships[resolved.id]
	if !hasActive {
		return resolvedActivePlacement{}, &rowFailure{code: ErrCodeNoActivePlacement, message: "Student does not have an active academic group placement"}, nil
	}
	placement, err := decodeActivePlacement(resolved.id, active)
	if err != nil {
		return resolvedActivePlacement{}, nil, err
	}
	return placement, nil, nil
}

func inspectTargetGroupForAutoCreateFromCache(
	levels []academic.HierarchyLevel,
	tiersDisplay map[string]*string,
	canonicalKey string,
	effFrom time.Time,
	effTo *time.Time,
	today time.Time,
	cache validationCache,
) (*AutoCreateGroupPreview, *rowFailure) {
	if existingGrp, found := cache.academicGroupsByKey[canonicalKey]; found {
		if existingGrp.LifecycleState != academic.LifecycleOpen {
			return nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}
		}
		return nil, nil
	}

	if deriveLifecycle(effFrom, effTo, today) != academic.LifecycleOpen {
		return nil, &rowFailure{code: ErrCodeGroupNotOpen, message: "Auto-created academic group must be OPEN"}
	}

	label := academic.FormatGroupLabel(levels, tiersDisplay)
	if label == "" {
		label = canonicalKey
	}
	return &AutoCreateGroupPreview{
		CanonicalKey:  canonicalKey,
		Label:         label,
		Tiers:         tiersDisplay,
		EffectiveFrom: effFrom,
		EffectiveTo:   effTo,
	}, nil
}

func resolveSpecialGroupIDFromCache(raw string, cache validationCache) (uuid.UUID, *rowFailure, error) {
	if anchor, ok := slugutil.ExtractTrailingAnchorID(raw); ok {
		if pgID, found := cache.specialGroupsByAnchor[anchor]; found {
			id, idErr := pgutil.UUIDFromPG(pgID)
			return id, nil, idErr
		}
	}
	if uid, parseErr := uuid.Parse(strings.TrimSpace(raw)); parseErr == nil {
		if pgID, found := cache.specialGroupsByID[uid]; found {
			id, idErr := pgutil.UUIDFromPG(pgID)
			return id, nil, idErr
		}
	}
	return uuid.Nil, &rowFailure{code: ErrCodeSpecialGroupNotFound, message: fmt.Sprintf("Special group %q not found", raw)}, nil
}
