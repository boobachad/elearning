package csvimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/slugutil"
)

type rowFailureError struct {
	code    string
	message string
}

func (e *rowFailureError) Error() string {
	return e.code + ": " + e.message
}

type pendingSubBatch struct {
	groupID uuid.UUID
	name    string
	key     subBatchCacheKey
}

func (s *Service) executeStage4A(
	ctx context.Context,
	levels []academic.HierarchyLevel,
	autoCreate []AutoCreateGroupPreview,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
) ([]academic.AcademicGroup, error) {
	createdGroups := make([]academic.AcademicGroup, 0, len(autoCreate))
	missingKeys := make([]string, 0, len(autoCreate))
	for _, ac := range autoCreate {
		if _, ok := resolvedGroupsByKey[ac.CanonicalKey]; !ok {
			missingKeys = append(missingKeys, ac.CanonicalKey)
		}
	}
	if len(missingKeys) == 0 {
		return createdGroups, nil
	}

	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('academic_hierarchy_levels'))`); lockErr != nil {
			return fmt.Errorf("acquire hierarchy lock: %w", lockErr)
		}
		qtx := s.queries.WithTx(tx)

		if err := s.populateExistingStage4AGroupsTx(ctx, qtx, levels, missingKeys, resolvedGroupsByKey); err != nil {
			return err
		}

		for _, ac := range autoCreate {
			if _, ok := resolvedGroupsByKey[ac.CanonicalKey]; ok {
				continue
			}
			grp, created, createErr := s.createStage4AGroupTx(ctx, qtx, levels, ac)
			if createErr != nil {
				return createErr
			}
			resolvedGroupsByKey[grp.CanonicalKey] = grp
			if created {
				createdGroups = append(createdGroups, grp)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return createdGroups, nil
}

func (s *Service) populateExistingStage4AGroupsTx(
	ctx context.Context,
	qtx *db.Queries,
	levels []academic.HierarchyLevel,
	missingKeys []string,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
) error {
	existingRows, lookupErr := qtx.GetAcademicGroupsByCanonicalKeys(ctx, db.GetAcademicGroupsByCanonicalKeysParams{
		InstitutionTz: s.loc.String(),
		CanonicalKeys: missingKeys,
	})
	if lookupErr != nil {
		return fmt.Errorf("lookup missing academic groups in Stage 4A: %w", lookupErr)
	}
	for _, row := range existingRows {
		grp, mapErr := academic.ToAcademicGroup(levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
		if mapErr != nil {
			return mapErr
		}
		resolvedGroupsByKey[row.CanonicalKey] = grp
	}
	return nil
}

func (s *Service) createStage4AGroupTx(
	ctx context.Context,
	qtx *db.Queries,
	levels []academic.HierarchyLevel,
	ac AutoCreateGroupPreview,
) (academic.AcademicGroup, bool, error) {
	tiersDisplay, tiersLower, canonicalKey, valErr := academic.BuildAcademicGroupTiers(levels, ac.Tiers)
	if valErr != nil {
		return academic.AcademicGroup{}, false, valErr
	}
	effFrom := academic.NormalizeDate(ac.EffectiveFrom)
	var effTo *time.Time
	if ac.EffectiveTo != nil {
		d := academic.NormalizeDate(*ac.EffectiveTo)
		if d.Before(effFrom) {
			return academic.AcademicGroup{}, false, badRequestError(academic.ErrCodeInvalidDateRange, "effective_to must be on or after effective_from")
		}
		effTo = &d
	}
	tiersJSON, mErr := json.Marshal(tiersDisplay)
	if mErr != nil {
		return academic.AcademicGroup{}, false, fmt.Errorf("marshal tiers: %w", mErr)
	}
	tiersLowerJSON, mErr := json.Marshal(tiersLower)
	if mErr != nil {
		return academic.AcademicGroup{}, false, fmt.Errorf("marshal tiers_lower: %w", mErr)
	}

	for range 5 {
		anchorID, genErr := slugutil.GenerateAnchorID()
		if genErr != nil {
			return academic.AcademicGroup{}, false, genErr
		}
		searchText := academic.BuildAcademicGroupSearchText(levels, tiersDisplay, anchorID)
		row, insErr := qtx.CreateAcademicGroup(ctx, db.CreateAcademicGroupParams{
			AnchorID:      anchorID,
			CanonicalKey:  canonicalKey,
			SearchText:    searchText,
			Tiers:         tiersJSON,
			TiersLower:    tiersLowerJSON,
			EffectiveFrom: pgutil.Date(effFrom),
			EffectiveTo:   pgOptionalDate(effTo),
			InstitutionTz: s.loc.String(),
		})
		if insErr == nil {
			grp, mapErr := academic.ToAcademicGroup(levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
			return grp, true, mapErr
		}

		pgErr, isPG := errors.AsType[*pgconn.PgError](insErr)
		if !isPG || pgErr.Code != pgutil.ErrCodeUniqueViolation {
			return academic.AcademicGroup{}, false, fmt.Errorf("auto-create academic group: %w", insErr)
		}
		if pgErr.ConstraintName == "academic_groups_anchor_id_key" {
			continue
		}
		if pgErr.ConstraintName != "academic_groups_canonical_key_key" {
			return academic.AcademicGroup{}, false, fmt.Errorf("auto-create academic group: %w", insErr)
		}

		existingRow, raceErr := qtx.GetAcademicGroupByCanonicalKey(ctx, db.GetAcademicGroupByCanonicalKeyParams{
			CanonicalKey:  canonicalKey,
			InstitutionTz: s.loc.String(),
		})
		if raceErr != nil {
			return academic.AcademicGroup{}, false, fmt.Errorf("lookup academic group after race: %w", raceErr)
		}
		grp, mapErr := academic.ToAcademicGroup(levels, existingRow.ID, existingRow.AnchorID, existingRow.CanonicalKey, existingRow.Tiers, existingRow.EffectiveFrom, existingRow.EffectiveTo, existingRow.ClosedAt, existingRow.ActiveStudentCount, existingRow.LifecycleState, existingRow.CreatedAt, existingRow.UpdatedAt)
		return grp, false, mapErr
	}

	return academic.AcademicGroup{}, false, errors.New("failed to generate unique academic group anchor_id")
}

func collectPendingSubBatches(
	autoCreate []AutoCreateSubBatchPreview,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) ([]pendingSubBatch, []uuid.UUID) {
	seenGroupIDs := make(map[uuid.UUID]struct{})
	groupUUIDs := make([]uuid.UUID, 0, len(autoCreate))
	seenSBKeys := make(map[subBatchCacheKey]struct{})
	pending := make([]pendingSubBatch, 0, len(autoCreate))

	for _, ac := range autoCreate {
		groupID, ok := resolveAutoCreateSubBatchGroupID(ac, resolvedGroupsByKey)
		if !ok {
			continue
		}
		key := subBatchCacheKey{
			groupID:   groupID,
			nameLower: strings.ToLower(ac.SubBatchName),
		}
		if _, exists := resolvedSubBatches[key]; exists {
			continue
		}
		if _, dup := seenSBKeys[key]; dup {
			continue
		}
		seenSBKeys[key] = struct{}{}
		pending = append(pending, pendingSubBatch{
			groupID: groupID,
			name:    ac.SubBatchName,
			key:     key,
		})
		if _, gSeen := seenGroupIDs[groupID]; !gSeen {
			seenGroupIDs[groupID] = struct{}{}
			groupUUIDs = append(groupUUIDs, groupID)
		}
	}

	sort.Slice(groupUUIDs, func(i, j int) bool {
		return groupUUIDs[i].String() < groupUUIDs[j].String()
	})
	return pending, groupUUIDs
}

func resolveAutoCreateSubBatchGroupID(
	ac AutoCreateSubBatchPreview,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
) (uuid.UUID, bool) {
	if ac.AcademicGroupID != nil {
		return *ac.AcademicGroupID, true
	}
	grp, ok := resolvedGroupsByKey[ac.CanonicalKey]
	if !ok {
		return uuid.Nil, false
	}
	return grp.ID, true
}

func (s *Service) executeStage4SubBatches(
	ctx context.Context,
	autoCreate []AutoCreateSubBatchPreview,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	pending, groupUUIDs := collectPendingSubBatches(autoCreate, resolvedGroupsByKey, resolvedSubBatches)
	if len(pending) == 0 {
		return nil
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		groupPGIDs := pgutil.UUIDSlice(groupUUIDs)
		locked, lockErr := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.loc.String(),
			Ids:           groupPGIDs,
		})
		if lockErr != nil {
			return fmt.Errorf("lock academic groups for sub-batch creation: %w", lockErr)
		}
		if len(locked) != len(groupUUIDs) {
			return notFoundError(ErrCodeAcademicGroupNotFound, "One or more target academic groups for sub-batches were not found")
		}

		if err := populateExistingSubBatchesTx(ctx, qtx, groupPGIDs, resolvedSubBatches); err != nil {
			return err
		}

		for _, item := range pending {
			if _, ok := resolvedSubBatches[item.key]; ok {
				continue
			}
			createdID, createErr := createStage4SubBatchTx(ctx, qtx, item)
			if createErr != nil {
				return createErr
			}
			resolvedSubBatches[item.key] = createdID
		}
		return nil
	})
}

func populateExistingSubBatchesTx(
	ctx context.Context,
	qtx *db.Queries,
	groupPGIDs []pgtype.UUID,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	existingRows, listErr := qtx.ListAcademicSubBatchesByGroupIDs(ctx, groupPGIDs)
	if listErr != nil {
		return fmt.Errorf("lookup existing sub-batches in Stage 4: %w", listErr)
	}
	for _, sb := range existingRows {
		gid, gErr := pgutil.UUIDFromPG(sb.AcademicGroupID)
		if gErr != nil {
			return fmt.Errorf("decode sub-batch group id: %w", gErr)
		}
		sbid, idErr := pgutil.UUIDFromPG(sb.ID)
		if idErr != nil {
			return fmt.Errorf("decode sub-batch id: %w", idErr)
		}
		resolvedSubBatches[subBatchCacheKey{
			groupID:   gid,
			nameLower: strings.ToLower(sb.Name),
		}] = sbid
	}
	return nil
}

func createStage4SubBatchTx(
	ctx context.Context,
	qtx *db.Queries,
	item pendingSubBatch,
) (uuid.UUID, error) {
	for range 5 {
		anchorID, genErr := slugutil.GenerateAnchorID()
		if genErr != nil {
			return uuid.Nil, genErr
		}
		row, insErr := qtx.CreateAcademicSubBatch(ctx, db.CreateAcademicSubBatchParams{
			AcademicGroupID: pgutil.UUID(item.groupID),
			AnchorID:        anchorID,
			Name:            item.name,
		})
		if insErr == nil {
			id, idErr := pgutil.UUIDFromPG(row.ID)
			if idErr != nil {
				return uuid.Nil, fmt.Errorf("decode created sub-batch id: %w", idErr)
			}
			return id, nil
		}

		pgErr, isPG := errors.AsType[*pgconn.PgError](insErr)
		if !isPG || pgErr.Code != pgutil.ErrCodeUniqueViolation {
			return uuid.Nil, fmt.Errorf("auto-create academic sub-batch: %w", insErr)
		}
		if pgErr.ConstraintName == "academic_sub_batches_anchor_id_key" {
			continue
		}
		if pgErr.ConstraintName != "uq_academic_sub_batches_group_name_lower" {
			return uuid.Nil, fmt.Errorf("auto-create academic sub-batch: %w", insErr)
		}

		existingRow, raceErr := qtx.GetAcademicSubBatchByGroupAndNameLower(ctx, db.GetAcademicSubBatchByGroupAndNameLowerParams{
			AcademicGroupID: pgutil.UUID(item.groupID),
			Lower:           item.name,
		})
		if raceErr != nil {
			return uuid.Nil, fmt.Errorf("lookup sub-batch after race: %w", raceErr)
		}
		id, idErr := pgutil.UUIDFromPG(existingRow.ID)
		if idErr != nil {
			return uuid.Nil, fmt.Errorf("decode raced sub-batch id: %w", idErr)
		}
		return id, nil
	}

	return uuid.Nil, errors.New("failed to generate unique academic sub-batch anchor_id")
}

func filterOpenTargetRows(
	op Operation,
	rows []validatedRow,
	validIndices []int,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	markFailed func(idx int, err error),
) []int {
	if op != OpStudentOnboarding && op != OpProgression {
		return validIndices
	}
	filtered := make([]int, 0, len(validIndices))
	for _, idx := range validIndices {
		var canonicalKey string
		if op == OpStudentOnboarding {
			canonicalKey = rows[idx].parsed.(studentOnboardingData).canonicalKey
		} else {
			canonicalKey = rows[idx].parsed.(progressionData).canonicalKey
		}
		grp, ok := resolvedGroupsByKey[canonicalKey]
		if !ok {
			markFailed(idx, &rowFailureError{code: ErrCodeAcademicGroupNotFound, message: "Target academic group was not resolved"})
			continue
		}
		if grp.LifecycleState != academic.LifecycleOpen {
			markFailed(idx, &rowFailureError{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"})
			continue
		}
		filtered = append(filtered, idx)
	}
	return filtered
}

func (s *Service) dispatchChunkExecution(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	levels []academic.HierarchyLevel,
	targetGroupIDs []uuid.UUID,
	rows []validatedRow,
	chunkIdx []int,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	switch op {
	case OpAcademicGroupCreate:
		return s.executeAcademicGroupCreateChunk(ctx, levels, rows, chunkIdx)
	case OpStudentOnboarding:
		return s.executeStudentOnboardingChunk(ctx, rows, chunkIdx, resolvedGroupsByKey, resolvedSubBatches)
	case OpProgression:
		return s.executeProgressionChunk(ctx, rows, chunkIdx, resolvedGroupsByKey, resolvedSubBatches)
	case OpStudentConclude:
		return s.executeStudentConcludeChunk(ctx, rows, chunkIdx)
	case OpCorrection:
		return s.executeCorrectionChunk(ctx, rows, chunkIdx)
	case OpSubBatchAssignment:
		return s.executeSubBatchAssignmentChunk(ctx, rows, chunkIdx, resolvedSubBatches)
	case OpSubjectContextAssignment:
		return s.executeSubjectContextChunk(ctx, targetGroupIDs, rows, chunkIdx)
	case OpSpecialGroupMembership:
		return s.executeSpecialGroupChunk(ctx, rows, chunkIdx)
	case OpEmployeeOnboarding:
		return s.executeEmployeeOnboardingChunk(ctx, actorRole, rows, chunkIdx)
	default:
		return badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
	}
}

func (s *Service) executeChunked(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	levels []academic.HierarchyLevel,
	targetGroupIDs []uuid.UUID,
	rows []validatedRow,
	validIndices []int,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
	results []ExecuteRow,
) error {
	markSucceeded := func(indices []int) {
		for _, idx := range indices {
			results[idx] = ExecuteRow{
				RowNumber: rows[idx].rowNumber,
				Status:    ExecuteSucceeded,
			}
		}
	}
	markFailed := func(idx int, err error) {
		code, msg := classifyRowError(err)
		results[idx] = ExecuteRow{
			RowNumber:    rows[idx].rowNumber,
			Status:       ExecuteFailed,
			Values:       rows[idx].values,
			ErrorCode:    &code,
			ErrorMessage: &msg,
		}
	}

	activeIndices := filterOpenTargetRows(op, rows, validIndices, resolvedGroupsByKey, markFailed)

	for start := 0; start < len(activeIndices); start += csvBatchChunkSize {
		end := min(start+csvBatchChunkSize, len(activeIndices))
		chunkIdx := activeIndices[start:end]

		chunkErr := s.dispatchChunkExecution(ctx, actorRole, op, levels, targetGroupIDs, rows, chunkIdx, resolvedGroupsByKey, resolvedSubBatches)
		if chunkErr == nil {
			markSucceeded(chunkIdx)
			continue
		}
		if !isBatchChunkFallbackError(chunkErr) {
			return chunkErr
		}

		// Replay failed 50-row chunk as independent per-row short TXs (0 SAVEPOINTs).
		for _, idx := range chunkIdx {
			rowErr := s.executeValidRowFallback(ctx, actorRole, op, targetGroupIDs, rows[idx], resolvedGroupsByKey, resolvedSubBatches)
			if rowErr != nil {
				markFailed(idx, rowErr)
				continue
			}
			results[idx] = ExecuteRow{
				RowNumber: rows[idx].rowNumber,
				Status:    ExecuteSucceeded,
			}
		}
	}

	return nil
}

func resolveSubBatchPGUUID(groupID uuid.UUID, subBatchName *string, resolvedSubBatches map[subBatchCacheKey]uuid.UUID) (pgtype.UUID, error) {
	if subBatchName == nil {
		return pgtype.UUID{Valid: false}, nil
	}
	sbID, ok := resolvedSubBatches[subBatchCacheKey{
		groupID:   groupID,
		nameLower: strings.ToLower(*subBatchName),
	}]
	if !ok {
		return pgtype.UUID{}, &rowFailureError{
			code:    ErrCodeNotFound,
			message: fmt.Sprintf("Sub-batch %q was not resolved for target academic group", *subBatchName),
		}
	}
	return pgutil.UUID(sbID), nil
}

func isBatchChunkFallbackError(err error) bool {
	if errors.Is(err, errBatchChunkConflict) {
		return true
	}
	if _, ok := errors.AsType[*rowFailureError](err); ok {
		return true
	}
	if _, ok := apperr.As(err); ok {
		return true
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pgErr.Code {
		case pgutil.ErrCodeUniqueViolation, pgutil.ErrCodeExclusionViolation, pgutil.ErrCodeCheckViolation, pgutil.ErrCodeForeignKeyViolation:
			return true
		}
	}
	return false
}

func mapPGWriteError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case pgutil.ErrCodeUniqueViolation:
		switch pgErr.ConstraintName {
		case "uq_persons_email_lower":
			return &rowFailureError{code: ErrCodeEmailAlreadyExists, message: "A person with this email already exists"}
		case "uq_student_enrollment_lower":
			return &rowFailureError{code: ErrCodeEnrollmentAlreadyExists, message: "A student with this enrollment number already exists"}
		case "uq_employee_id_lower":
			return &rowFailureError{code: ErrCodeEmployeeIDAlreadyExists, message: "An employee with this ID already exists"}
		case "uq_academic_group_memberships_active_student":
			return &rowFailureError{code: ErrCodeActivePlacementExists, message: "Student already has an active academic group placement"}
		case "academic_groups_canonical_key_key":
			return &rowFailureError{code: academic.ErrCodeAcademicGroupAlreadyExists, message: "An academic group with these tier values already exists"}
		default:
			return &rowFailureError{code: ErrCodeConflict, message: "Record already exists"}
		}
	case pgutil.ErrCodeExclusionViolation:
		return &rowFailureError{code: ErrCodePlacementOverlap, message: "Placement interval overlaps an existing academic group membership"}
	case pgutil.ErrCodeCheckViolation:
		return &rowFailureError{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the current placement started_at"}
	default:
		return err
	}
}

func classifyRowError(err error) (string, string) {
	if rf, ok := errors.AsType[*rowFailureError](err); ok {
		return rf.code, rf.message
	}
	if appErr, ok := apperr.As(err); ok {
		return appErr.Code, appErr.Message
	}
	return "INTERNAL_ERROR", "Row processing failed"
}
