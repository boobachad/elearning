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
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/slugutil"
)

type correctionChunkPlan struct {
	crossParentPGIDs   []pgtype.UUID
	crossStudentPGIDs  []pgtype.UUID
	crossTargetPGIDs   []pgtype.UUID
	crossSetGroupIDs   []pgtype.UUID
	crossSetSBIDs      []pgtype.UUID
	crossSetParentIDs  []pgtype.UUID
	crossSetStudentIDs []pgtype.UUID
	crossSetStartedAts []pgtype.Timestamptz

	sameClearParentIDs []pgtype.UUID
	sameSetParentIDs   []pgtype.UUID
	sameSetSBIDs       []pgtype.UUID
	sameSetByParent    map[uuid.UUID]db.LockCorrectionMembershipsBatchRow
}

type activeSubBatchInfo struct {
	id         pgtype.UUID
	subBatchID uuid.UUID
	startedAt  time.Time
}

type subBatchChunkPlan struct {
	closeIDs      []pgtype.UUID
	closeEndedAts []pgtype.Timestamptz

	insGroupIDs   []pgtype.UUID
	insSBIDs      []pgtype.UUID
	insParentIDs  []pgtype.UUID
	insStudentIDs []pgtype.UUID
	insStartedAts []pgtype.Timestamptz
}

func (s *Service) executeAcademicGroupCreateChunk(
	ctx context.Context,
	levels []academic.HierarchyLevel,
	rows []validatedRow,
	chunkIdx []int,
) error {
	anchorIDs := make([]string, len(chunkIdx))
	canonicalKeys := make([]string, len(chunkIdx))
	searchTexts := make([]string, len(chunkIdx))
	tiersList := make([][]byte, len(chunkIdx))
	tiersLowerList := make([][]byte, len(chunkIdx))
	effFroms := make([]pgtype.Date, len(chunkIdx))
	effTos := make([]pgtype.Date, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(academicGroupCreateData)
		tiersDisplay, tiersLower, canonicalKey, valErr := academic.BuildAcademicGroupTiers(levels, data.tiers)
		if valErr != nil {
			return valErr
		}
		anchorID, genErr := slugutil.GenerateAnchorID()
		if genErr != nil {
			return genErr
		}
		tiersJSON, mErr := json.Marshal(tiersDisplay)
		if mErr != nil {
			return fmt.Errorf("marshal tiers: %w", mErr)
		}
		tiersLowerJSON, mErr := json.Marshal(tiersLower)
		if mErr != nil {
			return fmt.Errorf("marshal tiers_lower: %w", mErr)
		}
		anchorIDs[i] = anchorID
		canonicalKeys[i] = canonicalKey
		searchTexts[i] = academic.BuildAcademicGroupSearchText(levels, tiersDisplay, anchorID)
		tiersList[i] = tiersJSON
		tiersLowerList[i] = tiersLowerJSON
		effFroms[i] = pgutil.Date(data.effectiveFrom)
		effTos[i] = pgOptionalDate(data.effectiveTo)
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('academic_hierarchy_levels'))`); lockErr != nil {
			return fmt.Errorf("acquire hierarchy lock: %w", lockErr)
		}
		qtx := s.queries.WithTx(tx)
		_, err := qtx.CreateAcademicGroupsBatch(ctx, db.CreateAcademicGroupsBatchParams{
			AnchorIds:      anchorIDs,
			CanonicalKeys:  canonicalKeys,
			SearchTexts:    searchTexts,
			TiersList:      tiersList,
			TiersLowerList: tiersLowerList,
			EffectiveFroms: effFroms,
			EffectiveTos:   effTos,
			InstitutionTz:  s.loc.String(),
		})
		return err
	})
}

func (s *Service) executeStudentOnboardingChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	names := make([]string, len(chunkIdx))
	emails := make([]string, len(chunkIdx))
	phones := make([]string, len(chunkIdx))
	enrollments := make([]string, len(chunkIdx))
	groupIDs := make([]pgtype.UUID, len(chunkIdx))
	startedAts := make([]pgtype.Timestamptz, len(chunkIdx))
	subBatchIDs := make([]pgtype.UUID, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(studentOnboardingData)
		grp := resolvedGroupsByKey[data.canonicalKey]
		names[i] = data.name
		emails[i] = data.email
		if data.phone != nil {
			phones[i] = *data.phone
		}
		enrollments[i] = data.enrollmentNumber
		groupIDs[i] = pgutil.UUID(grp.ID)
		startedAts[i] = pgutil.Timestamptz(data.startedAt)
		sbPG, sbErr := resolveSubBatchPGUUID(grp.ID, data.subBatchName, resolvedSubBatches)
		if sbErr != nil {
			return sbErr
		}
		subBatchIDs[i] = sbPG
	}

	return s.queries.CreateStudentOnboardingBatch(ctx, db.CreateStudentOnboardingBatchParams{
		Names:             names,
		Emails:            emails,
		Phones:            phones,
		EnrollmentNumbers: enrollments,
		AcademicGroupIds:  groupIDs,
		StartedAts:        startedAts,
		SubBatchIds:       subBatchIDs,
	})
}

func (s *Service) executeProgressionChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	memIDs := make([]pgtype.UUID, len(chunkIdx))
	studentIDs := make([]pgtype.UUID, len(chunkIdx))
	targetIDs := make([]pgtype.UUID, len(chunkIdx))
	effectiveAts := make([]pgtype.Timestamptz, len(chunkIdx))
	subBatchIDs := make([]pgtype.UUID, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(progressionData)
		grp := resolvedGroupsByKey[data.canonicalKey]
		memIDs[i] = pgutil.UUID(data.activeMembershipID)
		studentIDs[i] = pgutil.UUID(data.studentID)
		targetIDs[i] = pgutil.UUID(grp.ID)
		effectiveAts[i] = pgutil.Timestamptz(data.effectiveAt)
		sbPG, sbErr := resolveSubBatchPGUUID(grp.ID, data.subBatchName, resolvedSubBatches)
		if sbErr != nil {
			return sbErr
		}
		subBatchIDs[i] = sbPG
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		lockedParents, lockErr := qtx.LockActivePlacementsForSubBatchBatch(ctx, db.LockActivePlacementsForSubBatchBatchParams{
			MembershipIds: memIDs,
			StudentIds:    studentIDs,
		})
		if lockErr != nil {
			return lockErr
		}
		if len(lockedParents) != len(chunkIdx) {
			return errBatchChunkConflict
		}
		if closeSBErr := qtx.CloseSubBatchMembershipsPerRowBatch(ctx, db.CloseSubBatchMembershipsPerRowBatchParams{
			ParentMembershipIds: memIDs,
			EffectiveAts:        effectiveAts,
		}); closeSBErr != nil {
			return closeSBErr
		}
		closedIDs, err := qtx.CloseStudentMembershipsPerRowBatch(ctx, db.CloseStudentMembershipsPerRowBatchParams{
			MembershipIds:  memIDs,
			StudentIds:     studentIDs,
			TargetGroupIds: targetIDs,
			EffectiveAts:   effectiveAts,
		})
		if err != nil {
			return err
		}
		if len(closedIDs) != len(chunkIdx) {
			return errBatchChunkConflict
		}
		return qtx.CreateStudentMembershipsPerRowBatch(ctx, db.CreateStudentMembershipsPerRowBatchParams{
			AcademicGroupIds: targetIDs,
			StudentIds:       studentIDs,
			StartedAts:       effectiveAts,
			SubBatchIds:      subBatchIDs,
		})
	})
}

func (s *Service) executeStudentConcludeChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
) error {
	memIDs := make([]pgtype.UUID, len(chunkIdx))
	studentIDs := make([]pgtype.UUID, len(chunkIdx))
	effectiveAts := make([]pgtype.Timestamptz, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(studentConcludeData)
		memIDs[i] = pgutil.UUID(data.activeMembershipID)
		studentIDs[i] = pgutil.UUID(data.studentID)
		effectiveAts[i] = pgutil.Timestamptz(data.effectiveAt)
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		lockedParents, lockErr := qtx.LockActivePlacementsForSubBatchBatch(ctx, db.LockActivePlacementsForSubBatchBatchParams{
			MembershipIds: memIDs,
			StudentIds:    studentIDs,
		})
		if lockErr != nil {
			return lockErr
		}
		if len(lockedParents) != len(chunkIdx) {
			return errBatchChunkConflict
		}
		if closeSBErr := qtx.CloseSubBatchMembershipsPerRowBatch(ctx, db.CloseSubBatchMembershipsPerRowBatchParams{
			ParentMembershipIds: memIDs,
			EffectiveAts:        effectiveAts,
		}); closeSBErr != nil {
			return closeSBErr
		}
		closedIDs, err := qtx.CloseStudentMembershipsConcludeBatch(ctx, db.CloseStudentMembershipsConcludeBatchParams{
			MembershipIds: memIDs,
			StudentIds:    studentIDs,
			EffectiveAts:  effectiveAts,
		})
		if err != nil {
			return err
		}
		if len(closedIDs) != len(chunkIdx) {
			return errBatchChunkConflict
		}
		return nil
	})
}

func buildCorrectionChunkPlan(
	lockedRows []db.LockCorrectionMembershipsBatchRow,
	dataByMemID map[uuid.UUID]correctionData,
) (correctionChunkPlan, error) {
	plan := correctionChunkPlan{
		sameSetByParent: make(map[uuid.UUID]db.LockCorrectionMembershipsBatchRow),
	}

	for _, lr := range lockedRows {
		mid, mErr := pgutil.UUIDFromPG(lr.ID)
		if mErr != nil {
			return correctionChunkPlan{}, fmt.Errorf("decode locked membership id: %w", mErr)
		}
		curGroupID, gErr := pgutil.UUIDFromPG(lr.AcademicGroupID)
		if gErr != nil {
			return correctionChunkPlan{}, fmt.Errorf("decode locked academic_group_id: %w", gErr)
		}
		data := dataByMemID[mid]
		if curGroupID != data.targetGroupID {
			plan.crossParentPGIDs = append(plan.crossParentPGIDs, lr.ID)
			plan.crossStudentPGIDs = append(plan.crossStudentPGIDs, lr.StudentID)
			plan.crossTargetPGIDs = append(plan.crossTargetPGIDs, pgutil.UUID(data.targetGroupID))
			if data.subBatchID != nil {
				plan.crossSetGroupIDs = append(plan.crossSetGroupIDs, pgutil.UUID(data.targetGroupID))
				plan.crossSetSBIDs = append(plan.crossSetSBIDs, pgutil.UUID(*data.subBatchID))
				plan.crossSetParentIDs = append(plan.crossSetParentIDs, lr.ID)
				plan.crossSetStudentIDs = append(plan.crossSetStudentIDs, lr.StudentID)
				plan.crossSetStartedAts = append(plan.crossSetStartedAts, lr.StartedAt)
			}
			continue
		}

		switch {
		case data.clearSubBatch:
			plan.sameClearParentIDs = append(plan.sameClearParentIDs, lr.ID)
		case data.subBatchID != nil:
			plan.sameSetParentIDs = append(plan.sameSetParentIDs, lr.ID)
			plan.sameSetSBIDs = append(plan.sameSetSBIDs, pgutil.UUID(*data.subBatchID))
			plan.sameSetByParent[mid] = lr
		}
	}

	return plan, nil
}

func (s *Service) applyCrossGroupCorrectionsTx(ctx context.Context, qtx *db.Queries, plan correctionChunkPlan) error {
	if len(plan.crossParentPGIDs) == 0 {
		return nil
	}
	if delErr := qtx.DeleteAllSubBatchMembershipsByParentIDsBatch(ctx, plan.crossParentPGIDs); delErr != nil {
		return delErr
	}
	updatedIDs, updErr := qtx.CorrectStudentMembershipsBatch(ctx, db.CorrectStudentMembershipsBatchParams{
		MembershipIds:  plan.crossParentPGIDs,
		StudentIds:     plan.crossStudentPGIDs,
		TargetGroupIds: plan.crossTargetPGIDs,
		InstitutionTz:  s.loc.String(),
	})
	if updErr != nil {
		return updErr
	}
	if len(updatedIDs) != len(plan.crossParentPGIDs) {
		return errBatchChunkConflict
	}
	if len(plan.crossSetParentIDs) == 0 {
		return nil
	}
	return qtx.CreateSubBatchMembershipsBatch(ctx, db.CreateSubBatchMembershipsBatchParams{
		AcademicGroupIds:    plan.crossSetGroupIDs,
		SubBatchIds:         plan.crossSetSBIDs,
		ParentMembershipIds: plan.crossSetParentIDs,
		StudentIds:          plan.crossSetStudentIDs,
		StartedAts:          plan.crossSetStartedAts,
	})
}

func applySameGroupSubBatchUpdatesTx(
	ctx context.Context,
	qtx *db.Queries,
	plan correctionChunkPlan,
	dataByMemID map[uuid.UUID]correctionData,
) error {
	if len(plan.sameSetParentIDs) == 0 {
		return nil
	}
	updatedParents, updErr := qtx.UpdateActiveSubBatchMembershipsBatch(ctx, db.UpdateActiveSubBatchMembershipsBatchParams{
		ParentMembershipIds: plan.sameSetParentIDs,
		SubBatchIds:         plan.sameSetSBIDs,
	})
	if updErr != nil {
		return updErr
	}

	updatedSet := make(map[uuid.UUID]struct{}, len(updatedParents))
	for _, pidPG := range updatedParents {
		pid, idErr := pgutil.UUIDFromPG(pidPG)
		if idErr != nil {
			return fmt.Errorf("decode updated parent membership id: %w", idErr)
		}
		updatedSet[pid] = struct{}{}
	}

	var (
		insGroupIDs   []pgtype.UUID
		insSBIDs      []pgtype.UUID
		insParentIDs  []pgtype.UUID
		insStudentIDs []pgtype.UUID
		insFallbacks  []pgtype.Timestamptz
	)
	for mid, lr := range plan.sameSetByParent {
		if _, ok := updatedSet[mid]; ok {
			continue
		}
		data := dataByMemID[mid]
		insGroupIDs = append(insGroupIDs, pgutil.UUID(data.targetGroupID))
		insSBIDs = append(insSBIDs, pgutil.UUID(*data.subBatchID))
		insParentIDs = append(insParentIDs, lr.ID)
		insStudentIDs = append(insStudentIDs, lr.StudentID)
		insFallbacks = append(insFallbacks, lr.StartedAt)
	}
	if len(insParentIDs) == 0 {
		return nil
	}
	return qtx.CreateCorrectedSubBatchMembershipsBatch(ctx, db.CreateCorrectedSubBatchMembershipsBatchParams{
		AcademicGroupIds:    insGroupIDs,
		SubBatchIds:         insSBIDs,
		ParentMembershipIds: insParentIDs,
		StudentIds:          insStudentIDs,
		FallbackStartedAts:  insFallbacks,
	})
}

func (s *Service) executeCorrectionChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
) error {
	memIDs := make([]pgtype.UUID, len(chunkIdx))
	studentIDs := make([]pgtype.UUID, len(chunkIdx))
	targetIDs := make([]pgtype.UUID, len(chunkIdx))
	dataByMemID := make(map[uuid.UUID]correctionData, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(correctionData)
		memIDs[i] = pgutil.UUID(data.activeMembershipID)
		studentIDs[i] = pgutil.UUID(data.studentID)
		targetIDs[i] = pgutil.UUID(data.targetGroupID)
		dataByMemID[data.activeMembershipID] = data
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		lockedRows, err := qtx.LockCorrectionMembershipsBatch(ctx, db.LockCorrectionMembershipsBatchParams{
			MembershipIds:  memIDs,
			StudentIds:     studentIDs,
			TargetGroupIds: targetIDs,
			InstitutionTz:  s.loc.String(),
		})
		if err != nil {
			return err
		}
		if len(lockedRows) != len(chunkIdx) {
			return errBatchChunkConflict
		}

		plan, planErr := buildCorrectionChunkPlan(lockedRows, dataByMemID)
		if planErr != nil {
			return planErr
		}
		if err := s.applyCrossGroupCorrectionsTx(ctx, qtx, plan); err != nil {
			return err
		}
		if len(plan.sameClearParentIDs) > 0 {
			if delErr := qtx.DeleteActiveSubBatchMembershipsByParentIDsBatch(ctx, plan.sameClearParentIDs); delErr != nil {
				return delErr
			}
		}
		return applySameGroupSubBatchUpdatesTx(ctx, qtx, plan, dataByMemID)
	})
}

func loadActiveSubBatchesByParentTx(ctx context.Context, qtx *db.Queries, memIDs []pgtype.UUID) (map[uuid.UUID]activeSubBatchInfo, error) {
	activeSBRows, sbLockErr := qtx.LockActiveSubBatchMembershipsByParentIDs(ctx, memIDs)
	if sbLockErr != nil {
		return nil, sbLockErr
	}
	activeSBByParent := make(map[uuid.UUID]activeSubBatchInfo, len(activeSBRows))
	for _, ar := range activeSBRows {
		pid, pErr := pgutil.UUIDFromPG(ar.ParentMembershipID)
		if pErr != nil {
			return nil, fmt.Errorf("decode active sub-batch parent_membership_id: %w", pErr)
		}
		sbid, bErr := pgutil.UUIDFromPG(ar.SubBatchID)
		if bErr != nil {
			return nil, fmt.Errorf("decode active sub-batch sub_batch_id: %w", bErr)
		}
		activeSBByParent[pid] = activeSubBatchInfo{
			id:         ar.ID,
			subBatchID: sbid,
			startedAt:  ar.StartedAt.Time.UTC(),
		}
	}
	return activeSBByParent, nil
}

func buildSubBatchChunkPlan(
	lockedParents []db.LockActivePlacementsForSubBatchBatchRow,
	activeSBByParent map[uuid.UUID]activeSubBatchInfo,
	dataByMemID map[uuid.UUID]subBatchAssignmentData,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) (subBatchChunkPlan, error) {
	var plan subBatchChunkPlan

	for _, lp := range lockedParents {
		mid, mErr := pgutil.UUIDFromPG(lp.ID)
		if mErr != nil {
			return subBatchChunkPlan{}, fmt.Errorf("decode parent membership id: %w", mErr)
		}
		curGroupID, gErr := pgutil.UUIDFromPG(lp.AcademicGroupID)
		if gErr != nil {
			return subBatchChunkPlan{}, fmt.Errorf("decode parent academic_group_id: %w", gErr)
		}
		data := dataByMemID[mid]
		if curGroupID != data.activeGroupID || data.effectiveAt.Before(lp.StartedAt.Time.UTC()) {
			return subBatchChunkPlan{}, errBatchChunkConflict
		}

		var targetSBID *uuid.UUID
		if !data.clearSubBatch && data.subBatchName != nil {
			resolvedID, ok := resolvedSubBatches[subBatchCacheKey{
				groupID:   curGroupID,
				nameLower: strings.ToLower(*data.subBatchName),
			}]
			if !ok {
				return subBatchChunkPlan{}, errBatchChunkConflict
			}
			targetSBID = &resolvedID
		}

		activeSB, hasActiveSB := activeSBByParent[mid]
		if (!hasActiveSB && targetSBID == nil) || (hasActiveSB && targetSBID != nil && activeSB.subBatchID == *targetSBID) {
			continue
		}

		if hasActiveSB {
			if !data.effectiveAt.After(activeSB.startedAt) {
				return subBatchChunkPlan{}, errBatchChunkConflict
			}
			plan.closeIDs = append(plan.closeIDs, activeSB.id)
			plan.closeEndedAts = append(plan.closeEndedAts, pgutil.Timestamptz(data.effectiveAt))
		}
		if targetSBID != nil {
			plan.insGroupIDs = append(plan.insGroupIDs, pgutil.UUID(curGroupID))
			plan.insSBIDs = append(plan.insSBIDs, pgutil.UUID(*targetSBID))
			plan.insParentIDs = append(plan.insParentIDs, lp.ID)
			plan.insStudentIDs = append(plan.insStudentIDs, lp.StudentID)
			plan.insStartedAts = append(plan.insStartedAts, pgutil.Timestamptz(data.effectiveAt))
		}
	}

	return plan, nil
}

func (s *Service) executeSubBatchAssignmentChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	memIDs := make([]pgtype.UUID, len(chunkIdx))
	studentIDs := make([]pgtype.UUID, len(chunkIdx))
	dataByMemID := make(map[uuid.UUID]subBatchAssignmentData, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(subBatchAssignmentData)
		memIDs[i] = pgutil.UUID(data.activeMembershipID)
		studentIDs[i] = pgutil.UUID(data.studentID)
		dataByMemID[data.activeMembershipID] = data
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		lockedParents, lockErr := qtx.LockActivePlacementsForSubBatchBatch(ctx, db.LockActivePlacementsForSubBatchBatchParams{
			MembershipIds: memIDs,
			StudentIds:    studentIDs,
		})
		if lockErr != nil {
			return lockErr
		}
		if len(lockedParents) != len(chunkIdx) {
			return errBatchChunkConflict
		}

		activeSBByParent, sbErr := loadActiveSubBatchesByParentTx(ctx, qtx, memIDs)
		if sbErr != nil {
			return sbErr
		}

		plan, planErr := buildSubBatchChunkPlan(lockedParents, activeSBByParent, dataByMemID, resolvedSubBatches)
		if planErr != nil {
			return planErr
		}

		if len(plan.closeIDs) > 0 {
			closedIDs, closeErr := qtx.CloseSubBatchMembershipsByIDsBatch(ctx, db.CloseSubBatchMembershipsByIDsBatchParams{
				Ids:      plan.closeIDs,
				EndedAts: plan.closeEndedAts,
			})
			if closeErr != nil {
				return closeErr
			}
			if len(closedIDs) != len(plan.closeIDs) {
				return errBatchChunkConflict
			}
		}

		if len(plan.insParentIDs) == 0 {
			return nil
		}
		return qtx.CreateSubBatchMembershipsBatch(ctx, db.CreateSubBatchMembershipsBatchParams{
			AcademicGroupIds:    plan.insGroupIDs,
			SubBatchIds:         plan.insSBIDs,
			ParentMembershipIds: plan.insParentIDs,
			StudentIds:          plan.insStudentIDs,
			StartedAts:          plan.insStartedAts,
		})
	})
}

func collectSubjectContextChunkInputs(
	targetGroupIDs []uuid.UUID,
	rows []validatedRow,
	chunkIdx []int,
) (map[string]string, []string, []string, []uuid.UUID, error) {
	expectedNames := make(map[string]string, len(chunkIdx))
	subjectCodes := make([]string, 0, len(chunkIdx))
	subjectNames := make([]string, 0, len(chunkIdx))
	seenGroups := make(map[uuid.UUID]struct{})
	distinctGroupIDs := make([]uuid.UUID, 0, len(targetGroupIDs)+len(chunkIdx))

	addGroup := func(gid uuid.UUID) {
		if gid == uuid.Nil {
			return
		}
		if _, ok := seenGroups[gid]; !ok {
			seenGroups[gid] = struct{}{}
			distinctGroupIDs = append(distinctGroupIDs, gid)
		}
	}

	for _, gid := range targetGroupIDs {
		addGroup(gid)
	}
	for _, idx := range chunkIdx {
		data := rows[idx].parsed.(subjectContextData)
		codeKey := strings.ToLower(data.subjectCode)
		if prevName, exists := expectedNames[codeKey]; !exists {
			expectedNames[codeKey] = data.subjectName
			subjectCodes = append(subjectCodes, data.subjectCode)
			subjectNames = append(subjectNames, data.subjectName)
		} else if prevName != data.subjectName {
			return nil, nil, nil, nil, errBatchChunkConflict
		}
		addGroup(data.targetGroupID)
	}
	return expectedNames, subjectCodes, subjectNames, distinctGroupIDs, nil
}

func buildSubjectGroupPairs(
	rows []validatedRow,
	chunkIdx []int,
	targetGroupIDs []uuid.UUID,
	subjectIDByCode map[string]pgtype.UUID,
) ([]pgtype.UUID, []pgtype.UUID) {
	var pairSubjIDs []pgtype.UUID
	var pairGrpIDs []pgtype.UUID
	for _, idx := range chunkIdx {
		data := rows[idx].parsed.(subjectContextData)
		subjPGID := subjectIDByCode[strings.ToLower(data.subjectCode)]
		if data.targetGroupID != uuid.Nil {
			pairSubjIDs = append(pairSubjIDs, subjPGID)
			pairGrpIDs = append(pairGrpIDs, pgutil.UUID(data.targetGroupID))
			continue
		}
		for _, gid := range targetGroupIDs {
			pairSubjIDs = append(pairSubjIDs, subjPGID)
			pairGrpIDs = append(pairGrpIDs, pgutil.UUID(gid))
		}
	}
	return pairSubjIDs, pairGrpIDs
}

func (s *Service) executeSubjectContextChunk(
	ctx context.Context,
	targetGroupIDs []uuid.UUID,
	rows []validatedRow,
	chunkIdx []int,
) error {
	expectedNames, subjectCodes, subjectNames, distinctGroupIDs, inputErr := collectSubjectContextChunkInputs(targetGroupIDs, rows, chunkIdx)
	if inputErr != nil {
		return inputErr
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		upserted, err := qtx.UpsertSubjectsBatch(ctx, db.UpsertSubjectsBatchParams{
			SubjectCodes: subjectCodes,
			Names:        subjectNames,
		})
		if err != nil {
			return err
		}

		subjectIDByCode := make(map[string]pgtype.UUID, len(upserted))
		for _, sub := range upserted {
			codeKey := strings.ToLower(sub.SubjectCode)
			if strings.TrimSpace(sub.Name) != expectedNames[codeKey] {
				return errBatchChunkConflict
			}
			subjectIDByCode[codeKey] = sub.ID
		}

		locked, lockErr := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.loc.String(),
			Ids:           pgutil.UUIDSlice(distinctGroupIDs),
		})
		if lockErr != nil {
			return fmt.Errorf("lock academic groups: %w", lockErr)
		}
		if len(locked) != len(distinctGroupIDs) {
			return errBatchChunkConflict
		}

		pairSubjIDs, pairGrpIDs := buildSubjectGroupPairs(rows, chunkIdx, targetGroupIDs, subjectIDByCode)
		return qtx.MapSubjectGroupPairsBatch(ctx, db.MapSubjectGroupPairsBatchParams{
			SubjectIds:       pairSubjIDs,
			AcademicGroupIds: pairGrpIDs,
		})
	})
}

func (s *Service) executeSpecialGroupChunk(
	ctx context.Context,
	rows []validatedRow,
	chunkIdx []int,
) error {
	seenGroups := make(map[uuid.UUID]struct{})
	distinctGroups := make([]uuid.UUID, 0, len(chunkIdx))
	seenPersons := make(map[uuid.UUID]struct{})
	distinctPersons := make([]uuid.UUID, 0, len(chunkIdx))

	sgIDs := make([]pgtype.UUID, len(chunkIdx))
	personIDs := make([]pgtype.UUID, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(specialGroupMembershipData)
		sgIDs[i] = pgutil.UUID(data.specialGroupID)
		personIDs[i] = pgutil.UUID(data.personID)
		if _, ok := seenGroups[data.specialGroupID]; !ok {
			seenGroups[data.specialGroupID] = struct{}{}
			distinctGroups = append(distinctGroups, data.specialGroupID)
		}
		if _, ok := seenPersons[data.personID]; !ok {
			seenPersons[data.personID] = struct{}{}
			distinctPersons = append(distinctPersons, data.personID)
		}
	}

	sort.Slice(distinctGroups, func(i, j int) bool { return distinctGroups[i].String() < distinctGroups[j].String() })
	sort.Slice(distinctPersons, func(i, j int) bool { return distinctPersons[i].String() < distinctPersons[j].String() })

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		lockedSG, err := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
			InstitutionTz: s.loc.String(),
			Ids:           pgutil.UUIDSlice(distinctGroups),
		})
		if err != nil {
			return fmt.Errorf("lock special groups: %w", err)
		}
		if len(lockedSG) != len(distinctGroups) {
			return errBatchChunkConflict
		}
		lockedPersons, err := qtx.LockActivePersonsByIDs(ctx, pgutil.UUIDSlice(distinctPersons))
		if err != nil {
			return fmt.Errorf("lock active persons: %w", err)
		}
		if len(lockedPersons) != len(distinctPersons) {
			return errBatchChunkConflict
		}
		return qtx.AddSpecialGroupMembersBatch(ctx, db.AddSpecialGroupMembersBatchParams{
			SpecialGroupIds: sgIDs,
			PersonIds:       personIDs,
		})
	})
}

func partitionNewEmployeesForChunk(
	actorRole auth.Role,
	rows []validatedRow,
	chunkIdx []int,
	existingByEmail map[string]db.GetPersonsForEmployeeBatchUpdateRow,
) ([]string, []string, []string, error) {
	var newNames, newEmails, newPhones []string
	for _, idx := range chunkIdx {
		data := rows[idx].parsed.(employeeOnboardingData)
		if existing, found := existingByEmail[data.email]; found {
			if existing.AccountStatus != "ACTIVE" {
				return nil, nil, nil, errBatchChunkConflict
			}
			if actorRole == auth.RoleManagement && auth.HasElevatedRole(existing.Roles) {
				return nil, nil, nil, errBatchChunkConflict
			}
			if existing.EmployeeID != nil && data.employeeID != nil && !strings.EqualFold(strings.TrimSpace(*existing.EmployeeID), *data.employeeID) {
				return nil, nil, nil, errBatchChunkConflict
			}
			continue
		}
		newNames = append(newNames, data.name)
		newEmails = append(newEmails, data.email)
		if data.phone != nil {
			newPhones = append(newPhones, *data.phone)
		} else {
			newPhones = append(newPhones, "")
		}
	}
	return newNames, newEmails, newPhones, nil
}

func buildEmployeeBatchRoleAndAffiliationInputs(
	rows []validatedRow,
	chunkIdx []int,
	existingByEmail map[string]db.GetPersonsForEmployeeBatchUpdateRow,
	personIDByEmail map[string]pgtype.UUID,
) ([]pgtype.UUID, []string, []pgtype.UUID, []string) {
	var affPersonIDs []pgtype.UUID
	var affEmpIDs []string
	rolePersonIDs := make([]pgtype.UUID, len(chunkIdx))
	roleNames := make([]string, len(chunkIdx))

	for i, idx := range chunkIdx {
		data := rows[idx].parsed.(employeeOnboardingData)
		pid := personIDByEmail[data.email]
		rolePersonIDs[i] = pid
		roleNames[i] = data.role

		existing, wasExisting := existingByEmail[data.email]
		if data.employeeID != nil && (!wasExisting || existing.EmployeeID == nil) {
			affPersonIDs = append(affPersonIDs, pid)
			affEmpIDs = append(affEmpIDs, *data.employeeID)
		}
	}
	return affPersonIDs, affEmpIDs, rolePersonIDs, roleNames
}

func (s *Service) executeEmployeeOnboardingChunk(
	ctx context.Context,
	actorRole auth.Role,
	rows []validatedRow,
	chunkIdx []int,
) error {
	seenEmails := make(map[string]struct{}, len(chunkIdx))
	distinctEmails := make([]string, 0, len(chunkIdx))
	for _, idx := range chunkIdx {
		email := rows[idx].parsed.(employeeOnboardingData).email
		if _, ok := seenEmails[email]; !ok {
			seenEmails[email] = struct{}{}
			distinctEmails = append(distinctEmails, email)
		}
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		existingRows, err := qtx.GetPersonsForEmployeeBatchUpdate(ctx, distinctEmails)
		if err != nil {
			return fmt.Errorf("lock persons for employee batch: %w", err)
		}

		existingByEmail := make(map[string]db.GetPersonsForEmployeeBatchUpdateRow, len(existingRows))
		personIDByEmail := make(map[string]pgtype.UUID, len(chunkIdx))
		for _, er := range existingRows {
			emailKey := strings.ToLower(er.Email)
			existingByEmail[emailKey] = er
			personIDByEmail[emailKey] = er.ID
		}

		newNames, newEmails, newPhones, partErr := partitionNewEmployeesForChunk(actorRole, rows, chunkIdx, existingByEmail)
		if partErr != nil {
			return partErr
		}
		if len(newEmails) > 0 {
			createdRows, insErr := qtx.CreatePersonsBatch(ctx, db.CreatePersonsBatchParams{
				Names:  newNames,
				Emails: newEmails,
				Phones: newPhones,
			})
			if insErr != nil {
				return insErr
			}
			for _, cr := range createdRows {
				personIDByEmail[strings.ToLower(cr.Email)] = cr.ID
			}
		}

		affPersonIDs, affEmpIDs, rolePersonIDs, roleNames := buildEmployeeBatchRoleAndAffiliationInputs(rows, chunkIdx, existingByEmail, personIDByEmail)
		if len(affPersonIDs) > 0 {
			if affErr := qtx.InsertEmployeeAffiliationsBatch(ctx, db.InsertEmployeeAffiliationsBatchParams{
				PersonIds:   affPersonIDs,
				EmployeeIds: affEmpIDs,
			}); affErr != nil {
				return affErr
			}
		}

		return qtx.GrantPersonRolesBatch(ctx, db.GrantPersonRolesBatchParams{
			PersonIds: rolePersonIDs,
			Roles:     roleNames,
		})
	})
}

func (s *Service) executeValidRowFallback(
	ctx context.Context,
	actorRole auth.Role,
	op Operation,
	targetGroupIDs []uuid.UUID,
	row validatedRow,
	resolvedGroupsByKey map[string]academic.AcademicGroup,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	switch op {
	case OpAcademicGroupCreate:
		data := row.parsed.(academicGroupCreateData)
		_, err := s.academic.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
			Tiers:         data.tiers,
			EffectiveFrom: data.effectiveFrom,
			EffectiveTo:   data.effectiveTo,
		})
		return err

	case OpStudentOnboarding:
		data := row.parsed.(studentOnboardingData)
		grp, ok := resolvedGroupsByKey[data.canonicalKey]
		if !ok {
			return &rowFailureError{code: ErrCodeAcademicGroupNotFound, message: "Target academic group was not resolved"}
		}
		if grp.LifecycleState != academic.LifecycleOpen {
			return &rowFailureError{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}
		}
		sbPG, sbErr := resolveSubBatchPGUUID(grp.ID, data.subBatchName, resolvedSubBatches)
		if sbErr != nil {
			return sbErr
		}
		return s.executeStudentOnboardingRow(ctx, grp.ID, sbPG, data)

	case OpProgression:
		data := row.parsed.(progressionData)
		grp, ok := resolvedGroupsByKey[data.canonicalKey]
		if !ok {
			return &rowFailureError{code: ErrCodeAcademicGroupNotFound, message: "Target academic group was not resolved"}
		}
		if grp.LifecycleState != academic.LifecycleOpen {
			return &rowFailureError{code: ErrCodeGroupNotOpen, message: "Target academic group must be OPEN"}
		}
		sbPG, sbErr := resolveSubBatchPGUUID(grp.ID, data.subBatchName, resolvedSubBatches)
		if sbErr != nil {
			return sbErr
		}
		return s.executeProgressionRow(ctx, grp.ID, sbPG, data)

	case OpCorrection:
		data := row.parsed.(correctionData)
		_, err := s.academic.CorrectionPlacement(ctx, data.studentID, data.targetGroupID, academic.CorrectionPlacementOptions{
			SubBatchID:    data.subBatchID,
			ClearSubBatch: data.clearSubBatch,
		})
		return err

	case OpStudentConclude:
		data := row.parsed.(studentConcludeData)
		_, err := s.academic.ConcludePlacement(ctx, data.studentID, data.effectiveAt)
		return err

	case OpSubBatchAssignment:
		data := row.parsed.(subBatchAssignmentData)
		return s.executeSubBatchAssignmentRow(ctx, data, resolvedSubBatches)

	case OpSubjectContextAssignment:
		data := row.parsed.(subjectContextData)
		effectiveGroupIDs := targetGroupIDs
		if data.targetGroupID != uuid.Nil {
			effectiveGroupIDs = []uuid.UUID{data.targetGroupID}
		}
		return s.executeSubjectContextRow(ctx, effectiveGroupIDs, data)

	case OpSpecialGroupMembership:
		data := row.parsed.(specialGroupMembershipData)
		return s.executeSpecialGroupRow(ctx, data)

	case OpEmployeeOnboarding:
		data := row.parsed.(employeeOnboardingData)
		return s.executeEmployeeOnboardingRow(ctx, actorRole, data)

	default:
		return badRequestError(ErrCodeInvalidOperation, fmt.Sprintf("Unknown import operation %q", op))
	}
}

func lockActiveStudentAndPlacementTx(
	ctx context.Context,
	qtx *db.Queries,
	studentID uuid.UUID,
) (db.AcademicGroupMembership, uuid.UUID, error) {
	personRow, lockErr := qtx.GetPersonByIDForUpdate(ctx, pgutil.UUID(studentID))
	if lockErr != nil {
		if errors.Is(lockErr, pgx.ErrNoRows) {
			return db.AcademicGroupMembership{}, uuid.Nil, &rowFailureError{code: ErrCodePersonNotFound, message: "Student not found"}
		}
		return db.AcademicGroupMembership{}, uuid.Nil, fmt.Errorf("lock student: %w", lockErr)
	}
	if personRow.AccountStatus != "ACTIVE" {
		return db.AcademicGroupMembership{}, uuid.Nil, &rowFailureError{code: ErrCodePersonDeactivated, message: "Student account is deactivated"}
	}

	active, activeErr := qtx.GetActiveStudentMembershipForUpdate(ctx, pgutil.UUID(studentID))
	if activeErr != nil {
		if errors.Is(activeErr, pgx.ErrNoRows) {
			return db.AcademicGroupMembership{}, uuid.Nil, &rowFailureError{code: ErrCodeNoActivePlacement, message: "Student does not have an active academic group placement"}
		}
		return db.AcademicGroupMembership{}, uuid.Nil, fmt.Errorf("lock active placement: %w", activeErr)
	}
	currentGroupID, idErr := pgutil.UUIDFromPG(active.AcademicGroupID)
	if idErr != nil {
		return db.AcademicGroupMembership{}, uuid.Nil, idErr
	}
	return active, currentGroupID, nil
}

func (s *Service) executeStudentOnboardingRow(ctx context.Context, groupID uuid.UUID, subBatchPG pgtype.UUID, data studentOnboardingData) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		personRow, insErr := qtx.CreatePersonRecord(ctx, db.CreatePersonRecordParams{
			Name:  data.name,
			Email: data.email,
			Phone: data.phone,
		})
		if insErr != nil {
			return mapPGWriteError(insErr)
		}
		if affErr := qtx.InsertStudentAffiliation(ctx, db.InsertStudentAffiliationParams{
			PersonID:         personRow.ID,
			EnrollmentNumber: data.enrollmentNumber,
		}); affErr != nil {
			return mapPGWriteError(affErr)
		}
		if roleErr := qtx.GrantPersonRole(ctx, db.GrantPersonRoleParams{
			PersonID: personRow.ID,
			Role:     string(auth.RoleStudent),
		}); roleErr != nil {
			return fmt.Errorf("grant STUDENT role: %w", roleErr)
		}
		memRow, memErr := qtx.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
			AcademicGroupID: pgutil.UUID(groupID),
			StudentID:       personRow.ID,
			StartedAt:       pgutil.Timestamptz(data.startedAt),
		})
		if memErr != nil {
			return mapPGWriteError(memErr)
		}
		if subBatchPG.Valid {
			if _, sbErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
				AcademicGroupID:    pgutil.UUID(groupID),
				SubBatchID:         subBatchPG,
				ParentMembershipID: memRow.ID,
				StudentID:          personRow.ID,
				StartedAt:          pgutil.Timestamptz(data.startedAt),
			}); sbErr != nil {
				return mapPGWriteError(sbErr)
			}
		}
		return nil
	})
}

func (s *Service) executeProgressionRow(ctx context.Context, targetGroupID uuid.UUID, subBatchPG pgtype.UUID, data progressionData) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		active, currentGroupID, lockErr := lockActiveStudentAndPlacementTx(ctx, qtx, data.studentID)
		if lockErr != nil {
			return lockErr
		}
		if currentGroupID == targetGroupID {
			return &rowFailureError{code: ErrCodeAlreadyInTargetGroup, message: "Student is already placed in the target academic group"}
		}

		childSB, childErr := qtx.GetActiveSubBatchMembershipByParentForUpdate(ctx, active.ID)
		switch {
		case childErr == nil:
			if !data.effectiveAt.After(childSB.StartedAt.Time.UTC()) {
				return &rowFailureError{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the active sub-batch membership started_at"}
			}
			if _, closeSBErr := qtx.CloseSubBatchMembershipByID(ctx, db.CloseSubBatchMembershipByIDParams{
				ID:      childSB.ID,
				EndedAt: pgutil.Timestamptz(data.effectiveAt),
			}); closeSBErr != nil {
				return mapPGWriteError(closeSBErr)
			}
		case !errors.Is(childErr, pgx.ErrNoRows):
			return fmt.Errorf("lock active child sub-batch: %w", childErr)
		}

		if _, closeErr := qtx.CloseStudentMembership(ctx, db.CloseStudentMembershipParams{
			ID:      active.ID,
			EndedAt: pgutil.Timestamptz(data.effectiveAt),
		}); closeErr != nil {
			return mapPGWriteError(closeErr)
		}
		newMem, openErr := qtx.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
			AcademicGroupID: pgutil.UUID(targetGroupID),
			StudentID:       pgutil.UUID(data.studentID),
			StartedAt:       pgutil.Timestamptz(data.effectiveAt),
		})
		if openErr != nil {
			return mapPGWriteError(openErr)
		}
		if !subBatchPG.Valid {
			return nil
		}
		if _, sbErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
			AcademicGroupID:    pgutil.UUID(targetGroupID),
			SubBatchID:         subBatchPG,
			ParentMembershipID: newMem.ID,
			StudentID:          pgutil.UUID(data.studentID),
			StartedAt:          pgutil.Timestamptz(data.effectiveAt),
		}); sbErr != nil {
			return mapPGWriteError(sbErr)
		}
		return nil
	})
}

func reconcileActiveSubBatchRowTx(
	ctx context.Context,
	qtx *db.Queries,
	parentID pgtype.UUID,
	targetSBID *uuid.UUID,
	effectiveAt time.Time,
) (bool, error) {
	childSB, childErr := qtx.GetActiveSubBatchMembershipByParentForUpdate(ctx, parentID)
	if errors.Is(childErr, pgx.ErrNoRows) {
		return targetSBID == nil, nil
	}
	if childErr != nil {
		return false, fmt.Errorf("lock active child sub-batch: %w", childErr)
	}

	curSBID, sbIDErr := pgutil.UUIDFromPG(childSB.SubBatchID)
	if sbIDErr != nil {
		return false, fmt.Errorf("decode active sub_batch_id: %w", sbIDErr)
	}
	if targetSBID != nil && curSBID == *targetSBID {
		return true, nil
	}
	if !effectiveAt.After(childSB.StartedAt.Time.UTC()) {
		return false, &rowFailureError{code: ErrCodeInvalidPlacementInterval, message: "effective_at must be strictly after the active sub-batch membership started_at"}
	}
	if _, closeErr := qtx.CloseSubBatchMembershipByID(ctx, db.CloseSubBatchMembershipByIDParams{
		ID:      childSB.ID,
		EndedAt: pgutil.Timestamptz(effectiveAt),
	}); closeErr != nil {
		return false, mapPGWriteError(closeErr)
	}
	return false, nil
}

func (s *Service) executeSubBatchAssignmentRow(
	ctx context.Context,
	data subBatchAssignmentData,
	resolvedSubBatches map[subBatchCacheKey]uuid.UUID,
) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		active, curGroupID, lockErr := lockActiveStudentAndPlacementTx(ctx, qtx, data.studentID)
		if lockErr != nil {
			return lockErr
		}
		if data.effectiveAt.Before(active.StartedAt.Time.UTC()) {
			return &rowFailureError{code: ErrCodeInvalidPlacementInterval, message: "effective_at cannot be before the parent placement started_at"}
		}

		var targetSBID *uuid.UUID
		if !data.clearSubBatch && data.subBatchName != nil {
			sbID, ok := resolvedSubBatches[subBatchCacheKey{
				groupID:   curGroupID,
				nameLower: strings.ToLower(*data.subBatchName),
			}]
			if !ok {
				return &rowFailureError{code: ErrCodeNotFound, message: fmt.Sprintf("Sub-batch %q was not resolved for active academic group", *data.subBatchName)}
			}
			targetSBID = &sbID
		}

		noOp, recErr := reconcileActiveSubBatchRowTx(ctx, qtx, active.ID, targetSBID, data.effectiveAt)
		if recErr != nil || noOp || targetSBID == nil {
			return recErr
		}

		if _, insErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
			AcademicGroupID:    pgutil.UUID(curGroupID),
			SubBatchID:         pgutil.UUID(*targetSBID),
			ParentMembershipID: active.ID,
			StudentID:          pgutil.UUID(data.studentID),
			StartedAt:          pgutil.Timestamptz(data.effectiveAt),
		}); insErr != nil {
			return mapPGWriteError(insErr)
		}
		return nil
	})
}

func (s *Service) executeSubjectContextRow(ctx context.Context, effectiveGroupIDs []uuid.UUID, data subjectContextData) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		var subjectID pgtype.UUID
		existing, lookupErr := qtx.GetSubjectByCodeLower(ctx, data.subjectCode)
		switch {
		case lookupErr == nil:
			if strings.TrimSpace(existing.Name) != data.subjectName {
				return &rowFailureError{
					code:    ErrCodeSubjectNameMismatch,
					message: fmt.Sprintf("Subject code %q already exists with title %q", existing.SubjectCode, existing.Name),
				}
			}
			subjectID = existing.ID
		case errors.Is(lookupErr, pgx.ErrNoRows):
			created, insErr := qtx.CreateSubject(ctx, db.CreateSubjectParams{
				SubjectCode: data.subjectCode,
				Name:        data.subjectName,
			})
			if insErr != nil {
				return mapPGWriteError(insErr)
			}
			subjectID = created.ID
		default:
			return fmt.Errorf("lookup subject: %w", lookupErr)
		}

		locked, lockErr := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.loc.String(),
			Ids:           pgutil.UUIDSlice(effectiveGroupIDs),
		})
		if lockErr != nil {
			return fmt.Errorf("lock academic groups: %w", lockErr)
		}
		if len(locked) != len(effectiveGroupIDs) {
			return &rowFailureError{code: ErrCodeAcademicGroupNotFound, message: "One or more target academic groups were not found"}
		}
		for _, gid := range effectiveGroupIDs {
			if _, mapErr := qtx.MapSubjectToAcademicGroup(ctx, db.MapSubjectToAcademicGroupParams{
				SubjectID:       subjectID,
				AcademicGroupID: pgutil.UUID(gid),
			}); mapErr != nil && !errors.Is(mapErr, pgx.ErrNoRows) {
				return fmt.Errorf("map subject to group: %w", mapErr)
			}
		}
		return nil
	})
}

func (s *Service) executeSpecialGroupRow(ctx context.Context, data specialGroupMembershipData) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		if _, sgErr := qtx.GetSpecialGroupByID(ctx, db.GetSpecialGroupByIDParams{
			InstitutionTz: s.loc.String(),
			ID:            pgutil.UUID(data.specialGroupID),
		}); sgErr != nil {
			if errors.Is(sgErr, pgx.ErrNoRows) {
				return &rowFailureError{code: ErrCodeSpecialGroupNotFound, message: "Special group not found"}
			}
			return fmt.Errorf("lookup special group: %w", sgErr)
		}
		personRow, pErr := qtx.GetPersonByIDForUpdate(ctx, pgutil.UUID(data.personID))
		if pErr != nil {
			if errors.Is(pErr, pgx.ErrNoRows) {
				return &rowFailureError{code: ErrCodePersonNotFound, message: "Person not found"}
			}
			return fmt.Errorf("lock person: %w", pErr)
		}
		if personRow.AccountStatus != "ACTIVE" {
			return &rowFailureError{code: ErrCodePersonDeactivated, message: "Person account is deactivated"}
		}
		if addErr := qtx.AddSpecialGroupMember(ctx, db.AddSpecialGroupMemberParams{
			SpecialGroupID: pgutil.UUID(data.specialGroupID),
			PersonID:       pgutil.UUID(data.personID),
		}); addErr != nil {
			return fmt.Errorf("add special group member: %w", addErr)
		}
		return nil
	})
}

func createNewEmployeeRowTx(ctx context.Context, qtx *db.Queries, data employeeOnboardingData) (pgtype.UUID, error) {
	created, insErr := qtx.CreatePersonRecord(ctx, db.CreatePersonRecordParams{
		Name:  data.name,
		Email: data.email,
		Phone: data.phone,
	})
	if insErr != nil {
		return pgtype.UUID{}, mapPGWriteError(insErr)
	}
	if data.employeeID != nil {
		if affErr := qtx.InsertEmployeeAffiliation(ctx, db.InsertEmployeeAffiliationParams{
			PersonID:   created.ID,
			EmployeeID: *data.employeeID,
		}); affErr != nil {
			return pgtype.UUID{}, mapPGWriteError(affErr)
		}
	}
	return created.ID, nil
}

func reconcileExistingEmployeeRowTx(
	ctx context.Context,
	qtx *db.Queries,
	actorRole auth.Role,
	existing db.Person,
	data employeeOnboardingData,
) error {
	if existing.AccountStatus != "ACTIVE" {
		return &rowFailureError{code: ErrCodePersonDeactivated, message: "Person account is deactivated"}
	}
	roles, rolesErr := qtx.ListPersonRoles(ctx, existing.ID)
	if rolesErr != nil {
		return fmt.Errorf("list person roles: %w", rolesErr)
	}
	if actorRole == auth.RoleManagement && auth.HasElevatedRole(roles) {
		return &rowFailureError{code: ErrCodeForbidden, message: "MANAGEMENT cannot modify ADMIN or MANAGEMENT accounts"}
	}

	existingAff, affLookupErr := qtx.GetEmployeeAffiliationByPersonID(ctx, existing.ID)
	if errors.Is(affLookupErr, pgx.ErrNoRows) {
		if data.employeeID == nil {
			return nil
		}
		if affErr := qtx.InsertEmployeeAffiliation(ctx, db.InsertEmployeeAffiliationParams{
			PersonID:   existing.ID,
			EmployeeID: *data.employeeID,
		}); affErr != nil {
			return mapPGWriteError(affErr)
		}
		return nil
	}
	if affLookupErr != nil {
		return fmt.Errorf("lookup employee affiliation: %w", affLookupErr)
	}
	if data.employeeID != nil && !strings.EqualFold(strings.TrimSpace(existingAff.EmployeeID), *data.employeeID) {
		return &rowFailureError{
			code:    ErrCodeEmployeeIDMismatch,
			message: fmt.Sprintf("Person already holds employee_id %q", existingAff.EmployeeID),
		}
	}
	return nil
}

func (s *Service) executeEmployeeOnboardingRow(ctx context.Context, actorRole auth.Role, data employeeOnboardingData) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		existing, lookupErr := qtx.GetPersonByEmailForUpdate(ctx, data.email)
		var personPGID pgtype.UUID
		switch {
		case errors.Is(lookupErr, pgx.ErrNoRows):
			id, createErr := createNewEmployeeRowTx(ctx, qtx, data)
			if createErr != nil {
				return createErr
			}
			personPGID = id
		case lookupErr == nil:
			if recErr := reconcileExistingEmployeeRowTx(ctx, qtx, actorRole, existing, data); recErr != nil {
				return recErr
			}
			personPGID = existing.ID
		default:
			return fmt.Errorf("lock person by email: %w", lookupErr)
		}

		if roleErr := qtx.GrantPersonRole(ctx, db.GrantPersonRoleParams{
			PersonID: personPGID,
			Role:     data.role,
		}); roleErr != nil {
			return fmt.Errorf("grant role %s: %w", data.role, roleErr)
		}
		return nil
	})
}
