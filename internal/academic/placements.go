package academic

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvutil"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
)

// GetAcademicGroupRoster resolves the academic group by slug, enforces visibility, and returns its roster.
// STUDENT role is strictly blocked (403 FORBIDDEN) from reading cohort rosters.
func (s *Service) GetAcademicGroupRoster(ctx context.Context, viewer auth.SessionPrincipal, slug string) (AcademicGroupRoster, error) {
	if viewer.ActiveRole == auth.RoleStudent {
		return AcademicGroupRoster{}, forbiddenError("Students cannot view cohort rosters")
	}
	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return AcademicGroupRoster{}, err
	}
	group, err := s.resolveAcademicGroup(ctx, s.queries, cfg.Levels, slug)
	if err != nil {
		return AcademicGroupRoster{}, err
	}
	if err := ensureAcademicGroupVisible(ctx, s.queries, group.ID, viewer); err != nil {
		return AcademicGroupRoster{}, err
	}

	rows, err := s.queries.GetAcademicGroupRoster(ctx, pgutil.UUID(group.ID))
	if err != nil {
		return AcademicGroupRoster{}, fmt.Errorf("get academic group roster: %w", err)
	}
	members := make([]RosterMember, 0, len(rows))
	for _, r := range rows {
		memID, err := pgutil.UUIDFromPG(r.MembershipID)
		if err != nil {
			return AcademicGroupRoster{}, fmt.Errorf("decode membership id: %w", err)
		}
		stuID, err := pgutil.UUIDFromPG(r.StudentID)
		if err != nil {
			return AcademicGroupRoster{}, fmt.Errorf("decode student id: %w", err)
		}
		var subBatch *SubBatchRef
		if r.SubBatchID.Valid && r.SubBatchName != nil {
			sbID, sbErr := pgutil.UUIDFromPG(r.SubBatchID)
			if sbErr != nil {
				return AcademicGroupRoster{}, fmt.Errorf("decode sub_batch id: %w", sbErr)
			}
			subBatch = &SubBatchRef{
				ID:   sbID,
				Name: *r.SubBatchName,
			}
		}
		members = append(members, RosterMember{
			MembershipID:     memID,
			StudentID:        stuID,
			Name:             r.Name,
			Email:            r.Email,
			EnrollmentNumber: r.EnrollmentNumber,
			StartedAt:        r.StartedAt.Time.UTC(),
			EndedAt:          optionalTimestamptzFromPG(r.EndedAt),
			IsActive:         r.IsActive,
			OriginIntake:     trimOptionalString(&r.OriginIntake),
			SubBatch:         subBatch,
		})
	}
	unassignedCount, err := s.queries.CountUnassignedStudentsInAcademicGroup(ctx, pgutil.UUID(group.ID))
	if err != nil {
		return AcademicGroupRoster{}, fmt.Errorf("count unassigned students: %w", err)
	}
	group.UnassignedStudentCount = int(unassignedCount)
	return AcademicGroupRoster{
		Group:   group,
		Members: members,
	}, nil
}

// CreateInitialPlacement places an ACTIVE STUDENT into an OPEN AcademicGroup starting at startedAt.
func (s *Service) CreateInitialPlacement(ctx context.Context, studentID, groupID uuid.UUID, startedAt time.Time, subBatchID *uuid.UUID) (StudentPlacement, error) {
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}

	var placement StudentPlacement
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if valErr := validatePersonHasActiveRole(ctx, qtx, studentID, auth.RoleStudent); valErr != nil {
			return valErr
		}
		if grpErr := s.ensureTargetGroupOpen(ctx, qtx, groupID); grpErr != nil {
			return grpErr
		}
		var sbRef *SubBatchRef
		if subBatchID != nil {
			ref, sbErr := validateSubBatchInGroupTx(ctx, qtx, groupID, *subBatchID)
			if sbErr != nil {
				return sbErr
			}
			sbRef = &ref
		}

		row, insErr := qtx.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
			AcademicGroupID: pgutil.UUID(groupID),
			StudentID:       pgutil.UUID(studentID),
			StartedAt:       pgutil.Timestamptz(startedAt),
		})
		if insErr != nil {
			if isUniqueViolation(insErr, "uq_academic_group_memberships_active_student") {
				return conflictError(ErrCodeActivePlacementExists, "Student already has an active academic group placement")
			}
			if isExclusionViolation(insErr) {
				return conflictError(ErrCodePlacementOverlap, "Placement interval overlaps an existing academic group membership")
			}
			return fmt.Errorf("create initial placement: %w", insErr)
		}

		if sbRef != nil {
			if _, sbInsErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
				AcademicGroupID:    pgutil.UUID(groupID),
				SubBatchID:         pgutil.UUID(sbRef.ID),
				ParentMembershipID: row.ID,
				StudentID:          pgutil.UUID(studentID),
				StartedAt:          pgutil.Timestamptz(startedAt),
			}); sbInsErr != nil {
				return classifyPlacementConstraintError(fmt.Errorf("create initial sub-batch membership: %w", sbInsErr))
			}
		}

		mapped, mapErr := toStudentPlacement(row)
		if mapErr != nil {
			return mapErr
		}
		mapped.SubBatch = sbRef
		placement = mapped
		return nil
	})
	if err != nil {
		return StudentPlacement{}, err
	}
	return placement, nil
}

func (s *Service) validatePlacementTargetAndLockActiveTx(
	ctx context.Context,
	qtx *db.Queries,
	studentID, targetGroupID uuid.UUID,
	subBatchID *uuid.UUID,
) (db.AcademicGroupMembership, uuid.UUID, *SubBatchRef, error) {
	if valErr := validatePersonHasActiveRole(ctx, qtx, studentID, auth.RoleStudent); valErr != nil {
		return db.AcademicGroupMembership{}, uuid.Nil, nil, valErr
	}
	if grpErr := s.ensureTargetGroupOpen(ctx, qtx, targetGroupID); grpErr != nil {
		return db.AcademicGroupMembership{}, uuid.Nil, nil, grpErr
	}
	var sbRef *SubBatchRef
	if subBatchID != nil {
		ref, sbErr := validateSubBatchInGroupTx(ctx, qtx, targetGroupID, *subBatchID)
		if sbErr != nil {
			return db.AcademicGroupMembership{}, uuid.Nil, nil, sbErr
		}
		sbRef = &ref
	}

	active, err := qtx.GetActiveStudentMembershipForUpdate(ctx, pgutil.UUID(studentID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.AcademicGroupMembership{}, uuid.Nil, nil, conflictError(ErrCodeNoActivePlacement, "Student does not have an active academic group placement")
		}
		return db.AcademicGroupMembership{}, uuid.Nil, nil, fmt.Errorf("lock active placement: %w", err)
	}
	currentGroupID, err := pgutil.UUIDFromPG(active.AcademicGroupID)
	if err != nil {
		return db.AcademicGroupMembership{}, uuid.Nil, nil, fmt.Errorf("decode current academic group id: %w", err)
	}
	return active, currentGroupID, sbRef, nil
}

// TransitionPlacement (Progression) atomically closes the student's active membership at effectiveAt
// and opens a new membership in targetGroupID starting at effectiveAt.
func (s *Service) TransitionPlacement(ctx context.Context, studentID, targetGroupID uuid.UUID, effectiveAt time.Time, subBatchID *uuid.UUID) (StudentPlacement, error) {
	if effectiveAt.IsZero() {
		return StudentPlacement{}, badRequestError(ErrCodeBadRequest, "effective_at is required")
	}

	var placement StudentPlacement
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		active, currentGroupID, sbRef, err := s.validatePlacementTargetAndLockActiveTx(ctx, qtx, studentID, targetGroupID, subBatchID)
		if err != nil {
			return err
		}
		if currentGroupID == targetGroupID {
			return conflictError(ErrCodeAlreadyInTargetGroup, "Student is already placed in the target academic group")
		}
		if err := closeActiveChildSubBatchTx(ctx, qtx, active.ID, effectiveAt); err != nil {
			return err
		}

		if _, closeErr := qtx.CloseStudentMembership(ctx, db.CloseStudentMembershipParams{
			ID:      active.ID,
			EndedAt: pgutil.Timestamptz(effectiveAt),
		}); closeErr != nil {
			return classifyPlacementConstraintError(fmt.Errorf("close active placement: %w", closeErr))
		}

		row, insErr := qtx.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
			AcademicGroupID: pgutil.UUID(targetGroupID),
			StudentID:       pgutil.UUID(studentID),
			StartedAt:       pgutil.Timestamptz(effectiveAt),
		})
		if insErr != nil {
			return classifyPlacementConstraintError(fmt.Errorf("open target placement: %w", insErr))
		}

		if sbRef != nil {
			if _, sbInsErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
				AcademicGroupID:    pgutil.UUID(targetGroupID),
				SubBatchID:         pgutil.UUID(sbRef.ID),
				ParentMembershipID: row.ID,
				StudentID:          pgutil.UUID(studentID),
				StartedAt:          pgutil.Timestamptz(effectiveAt),
			}); sbInsErr != nil {
				return classifyPlacementConstraintError(fmt.Errorf("open target sub-batch membership: %w", sbInsErr))
			}
		}

		mapped, mapErr := toStudentPlacement(row)
		if mapErr != nil {
			return mapErr
		}
		mapped.SubBatch = sbRef
		placement = mapped
		return nil
	})
	if err != nil {
		return StudentPlacement{}, err
	}
	return placement, nil
}

// CorrectionPlacement updates academic_group_id (and optional sub-batch) in-place on the student's active membership,
// preserving the original started_at timestamp.
func (s *Service) CorrectionPlacement(ctx context.Context, studentID, targetGroupID uuid.UUID, opts CorrectionPlacementOptions) (StudentPlacement, error) {
	if opts.SubBatchID != nil && opts.ClearSubBatch {
		return StudentPlacement{}, badRequestError(ErrCodeBadRequest, "sub_batch_id and clear_sub_batch cannot both be set")
	}

	var placement StudentPlacement
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		active, currentGroupID, sbRef, err := s.validatePlacementTargetAndLockActiveTx(ctx, qtx, studentID, targetGroupID, opts.SubBatchID)
		if err != nil {
			return err
		}

		var row db.AcademicGroupMembership
		if currentGroupID != targetGroupID {
			row, err = correctPlacementCrossGroupTx(ctx, qtx, active, studentID, targetGroupID, sbRef)
		} else {
			row = active
			sbRef, err = correctPlacementSameGroupTx(ctx, qtx, active, studentID, targetGroupID, opts, sbRef)
		}
		if err != nil {
			return err
		}

		mapped, mapErr := toStudentPlacement(row)
		if mapErr != nil {
			return mapErr
		}
		mapped.SubBatch = sbRef
		placement = mapped
		return nil
	})
	if err != nil {
		return StudentPlacement{}, err
	}
	return placement, nil
}

func correctPlacementCrossGroupTx(
	ctx context.Context,
	qtx *db.Queries,
	active db.AcademicGroupMembership,
	studentID, targetGroupID uuid.UUID,
	sbRef *SubBatchRef,
) (db.AcademicGroupMembership, error) {
	// Delete child sub-batch rows before updating academic_group_id to satisfy composite FKs.
	if delErr := qtx.DeleteAllSubBatchMembershipsByParentID(ctx, active.ID); delErr != nil {
		return db.AcademicGroupMembership{}, fmt.Errorf("clear child sub-batch memberships on group correction: %w", delErr)
	}
	row, updErr := qtx.CorrectStudentMembershipGroup(ctx, db.CorrectStudentMembershipGroupParams{
		ID:              active.ID,
		AcademicGroupID: pgutil.UUID(targetGroupID),
	})
	if updErr != nil {
		return db.AcademicGroupMembership{}, fmt.Errorf("correct student placement: %w", updErr)
	}
	if sbRef != nil {
		if _, insErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
			AcademicGroupID:    pgutil.UUID(targetGroupID),
			SubBatchID:         pgutil.UUID(sbRef.ID),
			ParentMembershipID: row.ID,
			StudentID:          pgutil.UUID(studentID),
			StartedAt:          row.StartedAt,
		}); insErr != nil {
			return db.AcademicGroupMembership{}, classifyPlacementConstraintError(fmt.Errorf("create corrected sub-batch membership: %w", insErr))
		}
	}
	return row, nil
}

func correctPlacementSameGroupTx(
	ctx context.Context,
	qtx *db.Queries,
	active db.AcademicGroupMembership,
	studentID, targetGroupID uuid.UUID,
	opts CorrectionPlacementOptions,
	sbRef *SubBatchRef,
) (*SubBatchRef, error) {
	if opts.ClearSubBatch {
		if delErr := qtx.DeleteActiveSubBatchMembershipByParentID(ctx, active.ID); delErr != nil {
			return nil, fmt.Errorf("delete active sub-batch membership: %w", delErr)
		}
		return nil, nil
	}
	if sbRef != nil {
		_, updSBErr := qtx.UpdateActiveSubBatchMembershipSubBatch(ctx, db.UpdateActiveSubBatchMembershipSubBatchParams{
			ParentMembershipID: active.ID,
			SubBatchID:         pgutil.UUID(sbRef.ID),
		})
		if updSBErr == nil {
			return sbRef, nil
		}
		if !errors.Is(updSBErr, pgx.ErrNoRows) {
			return nil, fmt.Errorf("swap active sub-batch membership: %w", updSBErr)
		}
		nextStart, nextErr := qtx.GetNextSubBatchStartedAtByParentID(ctx, db.GetNextSubBatchStartedAtByParentIDParams{
			ParentMembershipID: active.ID,
			Fallback:           active.StartedAt,
		})
		if nextErr != nil {
			return nil, fmt.Errorf("compute next sub-batch started_at: %w", nextErr)
		}
		if _, insErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
			AcademicGroupID:    pgutil.UUID(targetGroupID),
			SubBatchID:         pgutil.UUID(sbRef.ID),
			ParentMembershipID: active.ID,
			StudentID:          pgutil.UUID(studentID),
			StartedAt:          nextStart,
		}); insErr != nil {
			return nil, classifyPlacementConstraintError(fmt.Errorf("insert corrected sub-batch membership: %w", insErr))
		}
		return sbRef, nil
	}

	existingSB, sbErr := qtx.GetActiveSubBatchMembershipByParentForUpdate(ctx, active.ID)
	if errors.Is(sbErr, pgx.ErrNoRows) {
		return nil, nil
	}
	if sbErr != nil {
		return nil, fmt.Errorf("load active sub-batch membership: %w", sbErr)
	}
	existingID, idErr := pgutil.UUIDFromPG(existingSB.SubBatchID)
	if idErr != nil {
		return nil, fmt.Errorf("decode existing sub_batch_id: %w", idErr)
	}
	return &SubBatchRef{ID: existingID, Name: existingSB.SubBatchName}, nil
}

// ConcludePlacement closes the student's active membership at effectiveAt without opening a new group.
func (s *Service) ConcludePlacement(ctx context.Context, studentID uuid.UUID, effectiveAt time.Time) (StudentPlacement, error) {
	if effectiveAt.IsZero() {
		return StudentPlacement{}, badRequestError(ErrCodeBadRequest, "effective_at is required")
	}

	var placement StudentPlacement
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if valErr := validatePersonHasActiveRole(ctx, qtx, studentID, auth.RoleStudent); valErr != nil {
			return valErr
		}

		active, err := qtx.GetActiveStudentMembershipForUpdate(ctx, pgutil.UUID(studentID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return conflictError(ErrCodeNoActivePlacement, "Student does not have an active academic group placement")
			}
			return fmt.Errorf("lock active placement: %w", err)
		}

		if err := closeActiveChildSubBatchTx(ctx, qtx, active.ID, effectiveAt); err != nil {
			return err
		}

		row, closeErr := qtx.CloseStudentMembership(ctx, db.CloseStudentMembershipParams{
			ID:      active.ID,
			EndedAt: pgutil.Timestamptz(effectiveAt),
		})
		if closeErr != nil {
			if isCheckViolation(closeErr) {
				return badRequestError(ErrCodeInvalidPlacementInterval, "effective_at must be strictly after the current placement started_at")
			}
			if isExclusionViolation(closeErr) {
				return conflictError(ErrCodePlacementOverlap, "Placement interval overlaps another membership")
			}
			return fmt.Errorf("conclude active placement: %w", closeErr)
		}

		mapped, mapErr := toStudentPlacement(row)
		if mapErr != nil {
			return mapErr
		}
		placement = mapped
		return nil
	})
	if err != nil {
		return StudentPlacement{}, err
	}
	return placement, nil
}

func closeActiveChildSubBatchTx(ctx context.Context, qtx *db.Queries, parentMembershipPG pgtype.UUID, effectiveAt time.Time) error {
	child, err := qtx.GetActiveSubBatchMembershipByParentForUpdate(ctx, parentMembershipPG)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("lock active sub-batch membership: %w", err)
	}
	if !effectiveAt.After(child.StartedAt.Time.UTC()) {
		return badRequestError(ErrCodeInvalidPlacementInterval, "effective_at must be strictly after the active sub-batch membership started_at")
	}
	if _, closeErr := qtx.CloseSubBatchMembershipByID(ctx, db.CloseSubBatchMembershipByIDParams{
		ID:      child.ID,
		EndedAt: pgutil.Timestamptz(effectiveAt),
	}); closeErr != nil {
		if isCheckViolation(closeErr) {
			return badRequestError(ErrCodeInvalidPlacementInterval, "effective_at must be strictly after the active sub-batch membership started_at")
		}
		return fmt.Errorf("close active sub-batch membership: %w", closeErr)
	}
	return nil
}

func (s *Service) ensureTargetGroupOpen(ctx context.Context, q *db.Queries, groupID uuid.UUID) error {
	grp, err := q.GetAcademicGroupByID(ctx, db.GetAcademicGroupByIDParams{
		ID:            pgutil.UUID(groupID),
		InstitutionTz: s.institutionTZ(),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return notFoundError("Target academic group not found")
		}
		return fmt.Errorf("get target academic group: %w", err)
	}
	if grp.LifecycleState != LifecycleOpen {
		return badRequestError(ErrCodeGroupNotOpen, "Target academic group must be OPEN")
	}
	return nil
}

func toStudentPlacement(row db.AcademicGroupMembership) (StudentPlacement, error) {
	id, err := pgutil.UUIDFromPG(row.ID)
	if err != nil {
		return StudentPlacement{}, fmt.Errorf("decode placement id: %w", err)
	}
	groupID, err := pgutil.UUIDFromPG(row.AcademicGroupID)
	if err != nil {
		return StudentPlacement{}, fmt.Errorf("decode placement academic_group_id: %w", err)
	}
	studentID, err := pgutil.UUIDFromPG(row.StudentID)
	if err != nil {
		return StudentPlacement{}, fmt.Errorf("decode placement student_id: %w", err)
	}
	return StudentPlacement{
		ID:              id,
		AcademicGroupID: groupID,
		StudentID:       studentID,
		StartedAt:       row.StartedAt.Time.UTC(),
		EndedAt:         optionalTimestamptzFromPG(row.EndedAt),
		CreatedAt:       row.CreatedAt.Time.UTC(),
	}, nil
}

const (
	bulkPlacementChunkSize = 50
	csvUTF8BOM             = "\xEF\xBB\xBF"
)

var errBatchChunkConflict = errors.New("batch chunk conflict")

type activeMembershipItem struct {
	membershipID            uuid.UUID
	academicGroupID         uuid.UUID
	studentID               uuid.UUID
	startedAt               time.Time
	studentName             string
	enrollmentNumber        string
	activeSubBatchStartedAt *time.Time
}

type resolvedPromoteTarget struct {
	sourceGroup        AcademicGroup
	targetTiers        map[string]*string
	targetCanonicalKey string
	targetLabel        string
	targetStatus       string
	existingTarget     *AcademicGroup
	errorCode          *string
	blockingErr        *apperr.Error
}

type bulkPromotePlan struct {
	levels            []HierarchyLevel
	targets           []resolvedPromoteTarget
	autoCreate        []AutoCreateGroupPreview
	targetEffFrom     time.Time
	targetEffTo       *time.Time
	sourceCloseDate   *time.Time
	membershipsByGrp  map[uuid.UUID][]activeMembershipItem
	excludedSet       map[uuid.UUID]struct{}
	cohorts           []BulkPromoteCohortPreview
	ineligible        []BulkIneligibleStudent
	eligibleItems     []promoteEligibleItem
	ineligibleFailure []BulkPlacementFailure
	totals            BulkOperationPreviewTotals
}

type promoteEligibleItem struct {
	membershipID     uuid.UUID
	studentID        uuid.UUID
	enrollmentNumber string
	targetKey        string
	targetGroupID    uuid.UUID
}

// PreviewBulkPromote resolves target cohorts, auto-create groups, and ineligible students for bulk promotion.
func (s *Service) PreviewBulkPromote(ctx context.Context, viewer auth.SessionPrincipal, input BulkPromoteInput) (BulkPromotePreview, error) {
	plan, err := s.buildBulkPromotePlan(ctx, viewer, input)
	if err != nil {
		return BulkPromotePreview{}, err
	}
	return BulkPromotePreview{
		Cohorts:            plan.cohorts,
		AutoCreateGroups:   plan.autoCreate,
		IneligibleStudents: plan.ineligible,
		Totals:             plan.totals,
	}, nil
}

// BulkPromoteCohorts executes bulk cohort promotion with 1-TX target pre-creation and 50-row chunked TXs.
func (s *Service) BulkPromoteCohorts(ctx context.Context, viewer auth.SessionPrincipal, input BulkPromoteInput) (BulkPromoteResult, error) {
	plan, err := s.buildBulkPromotePlan(ctx, viewer, input)
	if err != nil {
		return BulkPromoteResult{}, err
	}

	for _, t := range plan.targets {
		if t.blockingErr != nil {
			return BulkPromoteResult{}, t.blockingErr
		}
	}

	if len(plan.autoCreate) > 0 && !input.ConfirmAutoCreateGroups {
		return BulkPromoteResult{}, conflictError(ErrCodeAutoCreateConfirmationRequired, fmt.Sprintf("%d target academic groups must be created; set confirm_auto_create_groups=true to proceed", len(plan.autoCreate)))
	}

	targetByKey := make(map[string]AcademicGroup, len(plan.targets))
	for _, t := range plan.targets {
		if t.existingTarget != nil {
			targetByKey[t.targetCanonicalKey] = *t.existingTarget
		}
	}

	createdGroups, err := s.autoCreatePromoteTargetsTx(ctx, plan.autoCreate, targetByKey)
	if err != nil {
		return BulkPromoteResult{}, err
	}

	for i := range plan.eligibleItems {
		grp, ok := targetByKey[plan.eligibleItems[i].targetKey]
		if !ok {
			return BulkPromoteResult{}, fmt.Errorf("missing resolved target group for key %q", plan.eligibleItems[i].targetKey)
		}
		plan.eligibleItems[i].targetGroupID = grp.ID
	}

	promotedCount, chunkFailures, err := s.executePromoteChunked(ctx, plan.eligibleItems, input.EffectiveAt)
	if err != nil {
		return BulkPromoteResult{}, err
	}

	failures := make([]BulkPlacementFailure, 0, len(plan.ineligibleFailure)+len(chunkFailures))
	failures = append(failures, plan.ineligibleFailure...)
	failures = append(failures, chunkFailures...)

	closedSourceCount := 0
	if input.CloseSourceGroups && plan.sourceCloseDate != nil {
		sourceIDs := make([]uuid.UUID, 0, len(plan.targets))
		for _, t := range plan.targets {
			sourceIDs = append(sourceIDs, t.sourceGroup.ID)
		}
		closedSourceCount, err = s.closeSourceGroupsBatchTx(ctx, sourceIDs, *plan.sourceCloseDate)
		if err != nil {
			return BulkPromoteResult{}, err
		}
	}

	return BulkPromoteResult{
		PromotedCount:     promotedCount,
		ExcludedCount:     plan.totals.Excluded,
		FailedCount:       len(failures),
		ClosedSourceCount: closedSourceCount,
		CreatedGroups:     createdGroups,
		TargetGroups:      collectUniquePromoteTargets(plan.targets, targetByKey),
		Failures:          failures,
	}, nil
}

func (s *Service) autoCreatePromoteTargetsTx(
	ctx context.Context,
	autoCreate []AutoCreateGroupPreview,
	targetByKey map[string]AcademicGroup,
) ([]AcademicGroup, error) {
	createdGroups := make([]AcademicGroup, 0, len(autoCreate))
	if len(autoCreate) == 0 {
		return createdGroups, nil
	}
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('academic_hierarchy_levels'))`); lockErr != nil {
			return fmt.Errorf("acquire hierarchy lock: %w", lockErr)
		}
		cfg, cfgErr := s.loadHierarchyConfig(ctx, s.queries.WithTx(tx))
		if cfgErr != nil {
			return cfgErr
		}
		for _, ac := range autoCreate {
			grp, created, ensErr := s.EnsureAcademicGroupByTiersTx(ctx, tx, cfg.Levels, ac.Tiers, ac.EffectiveFrom, ac.EffectiveTo)
			if ensErr != nil {
				return ensErr
			}
			if !created && grp.LifecycleState != LifecycleOpen {
				return conflictError(ErrCodeGroupNotOpen, fmt.Sprintf("Target academic group %q must be OPEN", grp.Label))
			}
			targetByKey[ac.CanonicalKey] = grp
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

func (s *Service) closeSourceGroupsBatchTx(ctx context.Context, sourceIDs []uuid.UUID, closeDate time.Time) (int, error) {
	var rowsAffected int64
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		affected, closeErr := qtx.CloseAcademicGroupsEffectiveToBatch(ctx, db.CloseAcademicGroupsEffectiveToBatchParams{
			InstitutionTz: s.institutionTZ(),
			EffectiveTo:   pgutil.Date(closeDate),
			Ids:           pgutil.UUIDSlice(sourceIDs),
		})
		if closeErr != nil {
			return fmt.Errorf("close source academic groups: %w", closeErr)
		}
		rowsAffected = affected
		return nil
	})
	if err != nil {
		return 0, err
	}
	return int(rowsAffected), nil
}

func collectUniquePromoteTargets(targets []resolvedPromoteTarget, targetByKey map[string]AcademicGroup) []AcademicGroup {
	seenTargets := make(map[uuid.UUID]struct{}, len(targetByKey))
	targetGroups := make([]AcademicGroup, 0, len(targetByKey))
	for _, t := range targets {
		grp, ok := targetByKey[t.targetCanonicalKey]
		if !ok {
			continue
		}
		if _, seen := seenTargets[grp.ID]; seen {
			continue
		}
		seenTargets[grp.ID] = struct{}{}
		targetGroups = append(targetGroups, grp)
	}
	return targetGroups
}

func (s *Service) buildBulkPromotePlan(ctx context.Context, viewer auth.SessionPrincipal, input BulkPromoteInput) (*bulkPromotePlan, error) {
	sourceIDs := deduplicateUUIDs(input.SourceGroupIDs)
	if len(sourceIDs) == 0 {
		return nil, badRequestError(ErrCodeBadRequest, "source_group_ids must contain at least one academic group ID")
	}
	if input.EffectiveAt.IsZero() {
		return nil, badRequestError(ErrCodeBadRequest, "effective_at is required")
	}

	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return nil, err
	}
	if len(cfg.Levels) == 0 {
		return nil, badRequestError(ErrCodeHierarchyNotConfigured, "Academic hierarchy levels must be configured")
	}

	normOverrides, mapTierKey, normMapValues, err := normalizePromoteTierRules(cfg.Levels, input.TierOverrides, input.TierValueMap)
	if err != nil {
		return nil, err
	}

	sourceByID, err := s.resolveSourceGroupsMap(ctx, viewer, sourceIDs)
	if err != nil {
		return nil, err
	}

	targetFrom, targetTo, sourceCloseDate := s.resolvePromoteDates(input)
	targetRangeInvalid := targetTo != nil && targetTo.Before(targetFrom)

	targets := make([]resolvedPromoteTarget, 0, len(sourceIDs))
	candidateKeys := make([]string, 0, len(sourceIDs))
	seenCandidateKeys := make(map[string]struct{}, len(sourceIDs))
	for _, id := range sourceIDs {
		t := resolvePromoteTarget(cfg.Levels, sourceByID[id], targetRangeInvalid, input.CloseSourceGroups, sourceCloseDate, mapTierKey, normMapValues, normOverrides)
		if t.targetStatus != BulkPromoteTargetInvalid {
			if _, seen := seenCandidateKeys[t.targetCanonicalKey]; !seen {
				seenCandidateKeys[t.targetCanonicalKey] = struct{}{}
				candidateKeys = append(candidateKeys, t.targetCanonicalKey)
			}
		}
		targets = append(targets, t)
	}

	autoCreateList, err := s.classifyPromoteTargets(ctx, cfg.Levels, targets, candidateKeys, targetFrom, targetTo)
	if err != nil {
		return nil, err
	}

	membershipsByGrp, err := s.fetchActiveMembershipsByGroupIDs(ctx, sourceIDs)
	if err != nil {
		return nil, err
	}
	excludedSet := makeUUIDSet(deduplicateUUIDs(input.ExcludedStudentIDs))
	cohorts, ineligible, eligibleItems, ineligibleFailure, totals := partitionPromoteCohortMembers(targets, membershipsByGrp, excludedSet, input.EffectiveAt)

	return &bulkPromotePlan{
		levels:            cfg.Levels,
		targets:           targets,
		autoCreate:        autoCreateList,
		targetEffFrom:     targetFrom,
		targetEffTo:       targetTo,
		sourceCloseDate:   sourceCloseDate,
		membershipsByGrp:  membershipsByGrp,
		excludedSet:       excludedSet,
		cohorts:           cohorts,
		ineligible:        ineligible,
		eligibleItems:     eligibleItems,
		ineligibleFailure: ineligibleFailure,
		totals:            totals,
	}, nil
}

func makeUUIDSet(ids []uuid.UUID) map[uuid.UUID]struct{} {
	out := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out
}

func (s *Service) resolveSourceGroupsMap(ctx context.Context, viewer auth.SessionPrincipal, sourceIDs []uuid.UUID) (map[uuid.UUID]AcademicGroup, error) {
	resolved, err := s.ResolveAcademicGroupsByIDs(ctx, viewer, sourceIDs)
	if err != nil {
		return nil, err
	}
	if len(resolved.MissingIDs) > 0 {
		return nil, notFoundError("One or more source academic groups were not found")
	}
	sourceByID := make(map[uuid.UUID]AcademicGroup, len(resolved.Items))
	for _, grp := range resolved.Items {
		sourceByID[grp.ID] = grp
	}
	return sourceByID, nil
}

func (s *Service) resolvePromoteDates(input BulkPromoteInput) (time.Time, *time.Time, *time.Time) {
	targetFrom := NormalizeDate(input.EffectiveAt.In(s.loc))
	if input.TargetEffectiveFrom != nil {
		targetFrom = NormalizeDate(*input.TargetEffectiveFrom)
	}
	var targetTo *time.Time
	if input.TargetEffectiveTo != nil {
		d := NormalizeDate(*input.TargetEffectiveTo)
		targetTo = &d
	}
	var sourceCloseDate *time.Time
	if input.CloseSourceGroups {
		d := NormalizeDate(input.EffectiveAt.In(s.loc))
		if input.SourceCloseDate != nil {
			d = NormalizeDate(*input.SourceCloseDate)
		}
		sourceCloseDate = &d
	}
	return targetFrom, targetTo, sourceCloseDate
}

func normalizePromoteTierRules(
	levels []HierarchyLevel,
	overrides map[string]*string,
	valueMap *TierValueMapRule,
) (map[string]*string, string, map[string]string, error) {
	levelKeys := make(map[string]struct{}, len(levels))
	for _, lvl := range levels {
		levelKeys[lvl.Key] = struct{}{}
	}

	normOverrides := make(map[string]*string, len(overrides))
	for k, v := range overrides {
		lk := strings.ToLower(strings.TrimSpace(k))
		if _, ok := levelKeys[lk]; !ok {
			return nil, "", nil, badRequestError(ErrCodeInvalidTierKey, fmt.Sprintf("Unknown tier key %q in tier_overrides", k))
		}
		if v == nil || strings.TrimSpace(*v) == "" || strings.EqualFold(strings.TrimSpace(*v), NoneTierSentinel) {
			normOverrides[lk] = nil
		} else {
			trimmed := strings.TrimSpace(*v)
			normOverrides[lk] = &trimmed
		}
	}

	var mapTierKey string
	normMapValues := make(map[string]string)
	if valueMap != nil && strings.TrimSpace(valueMap.TierKey) != "" {
		mapTierKey = strings.ToLower(strings.TrimSpace(valueMap.TierKey))
		if _, ok := levelKeys[mapTierKey]; !ok {
			return nil, "", nil, badRequestError(ErrCodeInvalidTierKey, fmt.Sprintf("Unknown tier key %q in tier_value_map", valueMap.TierKey))
		}
		for srcVal, dstVal := range valueMap.Mapping {
			normMapValues[strings.ToLower(strings.TrimSpace(srcVal))] = strings.TrimSpace(dstVal)
		}
	}
	return normOverrides, mapTierKey, normMapValues, nil
}

func resolvePromoteTarget(
	levels []HierarchyLevel,
	src AcademicGroup,
	targetRangeInvalid bool,
	closeSourceGroups bool,
	sourceCloseDate *time.Time,
	mapTierKey string,
	normMapValues map[string]string,
	normOverrides map[string]*string,
) resolvedPromoteTarget {
	t := resolvedPromoteTarget{sourceGroup: src}
	fail := func(code string, domErr *apperr.Error) resolvedPromoteTarget {
		t.targetStatus = BulkPromoteTargetInvalid
		t.errorCode = &code
		t.blockingErr = domErr
		return t
	}

	if targetRangeInvalid {
		return fail(ErrCodeInvalidDateRange, badRequestError(ErrCodeInvalidDateRange, "target_effective_to must be on or after target_effective_from"))
	}
	if closeSourceGroups && sourceCloseDate != nil && sourceCloseDate.Before(src.EffectiveFrom) {
		return fail(ErrCodeInvalidDateRange, badRequestError(ErrCodeInvalidDateRange, fmt.Sprintf("source_close_date cannot be before source group %q effective_from", src.Label)))
	}

	rawTarget := cloneTierMap(src.Tiers, len(normOverrides))
	if mapTierKey != "" {
		if !applyTierValueMap(rawTarget, src.Tiers, mapTierKey, normMapValues) {
			return fail(ErrCodeTargetMappingMissing, badRequestError(ErrCodeTargetMappingMissing, fmt.Sprintf("Missing tier_value_map entry for cohort %q", src.Label)))
		}
	}
	maps.Copy(rawTarget, normOverrides)

	tiersDisplay, _, canonicalKey, buildErr := BuildAcademicGroupTiers(levels, rawTarget)
	if buildErr != nil {
		if domErr, ok := apperr.As(buildErr); ok {
			return fail(domErr.Code, domErr)
		}
		return fail(ErrCodeBadRequest, badRequestError(ErrCodeBadRequest, buildErr.Error()))
	}

	label := FormatGroupLabel(levels, tiersDisplay)
	if label == "" {
		label = canonicalKey
	}
	t.targetTiers = tiersDisplay
	t.targetCanonicalKey = canonicalKey
	t.targetLabel = label
	if canonicalKey == src.CanonicalKey {
		return fail(ErrCodeAlreadyInTargetGroup, conflictError(ErrCodeAlreadyInTargetGroup, fmt.Sprintf("Cohort %q resolves to the same target group", src.Label)))
	}
	return t
}

func cloneTierMap(src map[string]*string, extraCap int) map[string]*string {
	out := make(map[string]*string, len(src)+extraCap)
	for k, v := range src {
		if v != nil {
			cp := *v
			out[k] = &cp
		} else {
			out[k] = nil
		}
	}
	return out
}

func applyTierValueMap(rawTarget, srcTiers map[string]*string, mapTierKey string, normMapValues map[string]string) bool {
	curValPtr := srcTiers[mapTierKey]
	if curValPtr == nil || strings.TrimSpace(*curValPtr) == "" {
		return false
	}
	mapped, ok := normMapValues[strings.ToLower(strings.TrimSpace(*curValPtr))]
	if !ok || mapped == "" {
		return false
	}
	if strings.EqualFold(mapped, NoneTierSentinel) {
		rawTarget[mapTierKey] = nil
		return true
	}
	rawTarget[mapTierKey] = &mapped
	return true
}

func (s *Service) classifyPromoteTargets(
	ctx context.Context,
	levels []HierarchyLevel,
	targets []resolvedPromoteTarget,
	candidateKeys []string,
	targetFrom time.Time,
	targetTo *time.Time,
) ([]AutoCreateGroupPreview, error) {
	existingByKey := make(map[string]AcademicGroup, len(candidateKeys))
	if len(candidateKeys) > 0 {
		existingRows, lookupErr := s.queries.GetAcademicGroupsByCanonicalKeys(ctx, db.GetAcademicGroupsByCanonicalKeysParams{
			InstitutionTz: s.institutionTZ(),
			CanonicalKeys: candidateKeys,
		})
		if lookupErr != nil {
			return nil, fmt.Errorf("lookup target academic groups: %w", lookupErr)
		}
		existingGroups := make([]AcademicGroup, 0, len(existingRows))
		for _, row := range existingRows {
			grp, mapErr := ToAcademicGroup(levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
			if mapErr != nil {
				return nil, mapErr
			}
			existingGroups = append(existingGroups, grp)
		}
		if popErr := populateUnassignedStudentCounts(ctx, s.queries, existingGroups); popErr != nil {
			return nil, popErr
		}
		for _, grp := range existingGroups {
			existingByKey[grp.CanonicalKey] = grp
		}
	}

	autoCreateList := make([]AutoCreateGroupPreview, 0)
	seenAutoCreate := make(map[string]struct{})
	for i := range targets {
		if targets[i].targetStatus == BulkPromoteTargetInvalid {
			continue
		}
		if existingGrp, ok := existingByKey[targets[i].targetCanonicalKey]; ok {
			if existingGrp.LifecycleState != LifecycleOpen {
				code := ErrCodeGroupNotOpen
				targets[i].targetStatus = BulkPromoteTargetInvalid
				targets[i].errorCode = &code
				targets[i].blockingErr = badRequestError(ErrCodeGroupNotOpen, fmt.Sprintf("Target academic group %q must be OPEN", existingGrp.Label))
				continue
			}
			cp := existingGrp
			targets[i].existingTarget = &cp
			targets[i].targetStatus = BulkPromoteTargetExisting
			continue
		}
		targets[i].targetStatus = BulkPromoteTargetWillCreate
		if _, seen := seenAutoCreate[targets[i].targetCanonicalKey]; !seen {
			seenAutoCreate[targets[i].targetCanonicalKey] = struct{}{}
			autoCreateList = append(autoCreateList, AutoCreateGroupPreview{
				CanonicalKey:  targets[i].targetCanonicalKey,
				Label:         targets[i].targetLabel,
				Tiers:         targets[i].targetTiers,
				EffectiveFrom: targetFrom,
				EffectiveTo:   targetTo,
			})
		}
	}
	return autoCreateList, nil
}

func checkPlacementIntervalIneligibility(m activeMembershipItem, effectiveAt time.Time) string {
	if m.activeSubBatchStartedAt != nil && !effectiveAt.After(*m.activeSubBatchStartedAt) {
		return "effective_at must be strictly after the active sub-batch membership started_at"
	}
	if !effectiveAt.After(m.startedAt) {
		return "effective_at must be strictly after the current placement started_at"
	}
	return ""
}

func partitionPromoteCohortMembers(
	targets []resolvedPromoteTarget,
	membershipsByGrp map[uuid.UUID][]activeMembershipItem,
	excludedSet map[uuid.UUID]struct{},
	effectiveAt time.Time,
) ([]BulkPromoteCohortPreview, []BulkIneligibleStudent, []promoteEligibleItem, []BulkPlacementFailure, BulkOperationPreviewTotals) {
	cohorts := make([]BulkPromoteCohortPreview, 0, len(targets))
	ineligible := make([]BulkIneligibleStudent, 0)
	eligibleItems := make([]promoteEligibleItem, 0)
	ineligibleFailure := make([]BulkPlacementFailure, 0)
	totals := BulkOperationPreviewTotals{Cohorts: len(targets)}

	for _, t := range targets {
		members := membershipsByGrp[t.sourceGroup.ID]
		eligibleCount, excludedCount := 0, 0
		for _, m := range members {
			if _, isExcl := excludedSet[m.studentID]; isExcl {
				excludedCount++
				continue
			}
			if msg := checkPlacementIntervalIneligibility(m, effectiveAt); msg != "" {
				ineligible = append(ineligible, BulkIneligibleStudent{
					StudentID:        m.studentID,
					Name:             m.studentName,
					EnrollmentNumber: m.enrollmentNumber,
					SourceGroupID:    t.sourceGroup.ID,
					ErrorCode:        ErrCodeInvalidPlacementInterval,
					ErrorMessage:     msg,
				})
				ineligibleFailure = append(ineligibleFailure, BulkPlacementFailure{
					StudentID:        m.studentID,
					EnrollmentNumber: m.enrollmentNumber,
					ErrorCode:        ErrCodeInvalidPlacementInterval,
					ErrorMessage:     msg,
				})
				continue
			}
			eligibleCount++
			if t.targetStatus != BulkPromoteTargetInvalid {
				eligibleItems = append(eligibleItems, promoteEligibleItem{
					membershipID:     m.membershipID,
					studentID:        m.studentID,
					enrollmentNumber: m.enrollmentNumber,
					targetKey:        t.targetCanonicalKey,
				})
			}
		}
		totals.Eligible += eligibleCount
		totals.Excluded += excludedCount
		totals.Ineligible += len(members) - eligibleCount - excludedCount
		cohorts = append(cohorts, BulkPromoteCohortPreview{
			SourceGroup:        t.sourceGroup,
			TargetCanonicalKey: t.targetCanonicalKey,
			TargetLabel:        t.targetLabel,
			TargetStatus:       t.targetStatus,
			ActiveStudentCount: len(members),
			EligibleCount:      eligibleCount,
			ExcludedCount:      excludedCount,
			ErrorCode:          t.errorCode,
		})
	}
	return cohorts, ineligible, eligibleItems, ineligibleFailure, totals
}

func (s *Service) executePromoteChunked(ctx context.Context, items []promoteEligibleItem, effectiveAt time.Time) (int, []BulkPlacementFailure, error) {
	promoted := 0
	failures := make([]BulkPlacementFailure, 0)
	effPG := pgutil.Timestamptz(effectiveAt)

	for start := 0; start < len(items); start += bulkPlacementChunkSize {
		chunk := items[start:min(start+bulkPlacementChunkSize, len(items))]
		chunkErr := s.executePromoteChunkBatchTx(ctx, chunk, effPG)
		if chunkErr == nil {
			promoted += len(chunk)
			continue
		}
		if !errors.Is(chunkErr, errBatchChunkConflict) && !isPlacementConstraintErr(chunkErr) {
			return promoted, failures, fmt.Errorf("bulk promote chunk: %w", chunkErr)
		}

		chunkPromoted, chunkFailures, fbErr := s.executePromoteChunkFallbackTx(ctx, chunk, effectiveAt, effPG)
		promoted += chunkPromoted
		failures = append(failures, chunkFailures...)
		if fbErr != nil {
			return promoted, failures, fbErr
		}
	}
	return promoted, failures, nil
}

func (s *Service) executePromoteChunkBatchTx(ctx context.Context, chunk []promoteEligibleItem, effPG pgtype.Timestamptz) error {
	memIDs := make([]pgtype.UUID, len(chunk))
	targetIDs := make([]pgtype.UUID, len(chunk))
	studentIDs := make([]pgtype.UUID, len(chunk))
	for i, item := range chunk {
		memIDs[i] = pgutil.UUID(item.membershipID)
		targetIDs[i] = pgutil.UUID(item.targetGroupID)
		studentIDs[i] = pgutil.UUID(item.studentID)
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		closedIDs, err := qtx.CloseStudentMembershipsBatch(ctx, db.CloseStudentMembershipsBatchParams{
			Ids:     memIDs,
			EndedAt: effPG,
		})
		if err != nil {
			return err
		}
		if len(closedIDs) != len(chunk) {
			return errBatchChunkConflict
		}
		if err := qtx.CloseSubBatchMembershipsByParentIDsBatch(ctx, db.CloseSubBatchMembershipsByParentIDsBatchParams{
			ParentMembershipIds: memIDs,
			EndedAt:             effPG,
		}); err != nil {
			return err
		}
		return qtx.CreateStudentMembershipsBatch(ctx, db.CreateStudentMembershipsBatchParams{
			AcademicGroupIds: targetIDs,
			StudentIds:       studentIDs,
			StartedAt:        effPG,
		})
	})
}

func (s *Service) executePromoteChunkFallbackTx(ctx context.Context, chunk []promoteEligibleItem, effectiveAt time.Time, effPG pgtype.Timestamptz) (int, []BulkPlacementFailure, error) {
	promoted := 0
	failures := make([]BulkPlacementFailure, 0)
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		for _, item := range chunk {
			rowErr := s.runPromoteRowSavepoint(ctx, tx, item, effectiveAt, effPG)
			if rowErr == nil {
				promoted++
				continue
			}
			if domErr, ok := apperr.As(rowErr); ok {
				failures = append(failures, BulkPlacementFailure{
					StudentID:        item.studentID,
					EnrollmentNumber: item.enrollmentNumber,
					ErrorCode:        domErr.Code,
					ErrorMessage:     domErr.Message,
				})
				continue
			}
			return fmt.Errorf("bulk promote row %s: %w", item.studentID, rowErr)
		}
		return nil
	})
	return promoted, failures, err
}

func (s *Service) runPromoteRowSavepoint(ctx context.Context, tx pgx.Tx, item promoteEligibleItem, effectiveAt time.Time, effPG pgtype.Timestamptz) error {
	sp, spErr := tx.Begin(ctx)
	if spErr != nil {
		return fmt.Errorf("begin promote savepoint: %w", spErr)
	}
	qsp := s.queries.WithTx(sp)
	if _, err := qsp.CloseStudentMembership(ctx, db.CloseStudentMembershipParams{
		ID:      pgutil.UUID(item.membershipID),
		EndedAt: effPG,
	}); err != nil {
		_ = sp.Rollback(context.WithoutCancel(ctx))
		if errors.Is(err, pgx.ErrNoRows) {
			return conflictError(ErrCodeNoActivePlacement, "Student does not have an active academic group placement")
		}
		return classifyPlacementConstraintError(err)
	}
	if err := closeActiveChildSubBatchTx(ctx, qsp, pgutil.UUID(item.membershipID), effectiveAt); err != nil {
		_ = sp.Rollback(context.WithoutCancel(ctx))
		return err
	}
	if _, err := qsp.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
		AcademicGroupID: pgutil.UUID(item.targetGroupID),
		StudentID:       pgutil.UUID(item.studentID),
		StartedAt:       effPG,
	}); err != nil {
		_ = sp.Rollback(context.WithoutCancel(ctx))
		return classifyPlacementConstraintError(err)
	}
	if err := sp.Commit(ctx); err != nil {
		_ = sp.Rollback(context.WithoutCancel(ctx))
		return err
	}
	return nil
}

// PreviewBulkConclude previews bulk conclusion of active student placements across selected groups.
func (s *Service) PreviewBulkConclude(ctx context.Context, viewer auth.SessionPrincipal, input BulkConcludeInput) (BulkConcludePreview, error) {
	plan, err := s.buildBulkConcludePlan(ctx, viewer, input)
	if err != nil {
		return BulkConcludePreview{}, err
	}
	return BulkConcludePreview{
		Cohorts:            plan.cohorts,
		IneligibleStudents: plan.ineligible,
		Totals:             plan.totals,
	}, nil
}

// BulkConcludeCohorts closes active student placements in 50-row chunked TXs with per-row fallback.
func (s *Service) BulkConcludeCohorts(ctx context.Context, viewer auth.SessionPrincipal, input BulkConcludeInput) (BulkConcludeResult, error) {
	plan, err := s.buildBulkConcludePlan(ctx, viewer, input)
	if err != nil {
		return BulkConcludeResult{}, err
	}
	if plan.blockingErr != nil {
		return BulkConcludeResult{}, plan.blockingErr
	}

	concludedCount, chunkFailures, err := s.executeConcludeChunked(ctx, plan.eligibleItems, input.EffectiveAt)
	if err != nil {
		return BulkConcludeResult{}, err
	}

	failures := make([]BulkPlacementFailure, 0, len(plan.ineligibleFailure)+len(chunkFailures))
	failures = append(failures, plan.ineligibleFailure...)
	failures = append(failures, chunkFailures...)

	closedSourceCount := 0
	if input.CloseSourceGroups && plan.sourceCloseDate != nil {
		closedSourceCount, err = s.closeSourceGroupsBatchTx(ctx, plan.sourceIDs, *plan.sourceCloseDate)
		if err != nil {
			return BulkConcludeResult{}, err
		}
	}

	return BulkConcludeResult{
		ConcludedCount:    concludedCount,
		ExcludedCount:     plan.totals.Excluded,
		FailedCount:       len(failures),
		ClosedSourceCount: closedSourceCount,
		Failures:          failures,
	}, nil
}

type bulkConcludePlan struct {
	sourceIDs         []uuid.UUID
	sourceCloseDate   *time.Time
	blockingErr       *apperr.Error
	cohorts           []BulkConcludeCohortPreview
	ineligible        []BulkIneligibleStudent
	eligibleItems     []concludeEligibleItem
	ineligibleFailure []BulkPlacementFailure
	totals            BulkOperationPreviewTotals
}

type concludeEligibleItem struct {
	membershipID     uuid.UUID
	studentID        uuid.UUID
	enrollmentNumber string
}

func (s *Service) buildBulkConcludePlan(ctx context.Context, viewer auth.SessionPrincipal, input BulkConcludeInput) (*bulkConcludePlan, error) {
	sourceIDs := deduplicateUUIDs(input.SourceGroupIDs)
	if len(sourceIDs) == 0 {
		return nil, badRequestError(ErrCodeBadRequest, "source_group_ids must contain at least one academic group ID")
	}
	if input.EffectiveAt.IsZero() {
		return nil, badRequestError(ErrCodeBadRequest, "effective_at is required")
	}

	sourceByID, err := s.resolveSourceGroupsMap(ctx, viewer, sourceIDs)
	if err != nil {
		return nil, err
	}

	var sourceCloseDate *time.Time
	if input.CloseSourceGroups {
		d := NormalizeDate(input.EffectiveAt.In(s.loc))
		if input.SourceCloseDate != nil {
			d = NormalizeDate(*input.SourceCloseDate)
		}
		sourceCloseDate = &d
	}

	membershipsByGrp, err := s.fetchActiveMembershipsByGroupIDs(ctx, sourceIDs)
	if err != nil {
		return nil, err
	}
	excludedSet := makeUUIDSet(deduplicateUUIDs(input.ExcludedStudentIDs))

	plan := &bulkConcludePlan{
		sourceIDs:         sourceIDs,
		sourceCloseDate:   sourceCloseDate,
		cohorts:           make([]BulkConcludeCohortPreview, 0, len(sourceIDs)),
		ineligible:        make([]BulkIneligibleStudent, 0),
		eligibleItems:     make([]concludeEligibleItem, 0),
		ineligibleFailure: make([]BulkPlacementFailure, 0),
		totals:            BulkOperationPreviewTotals{Cohorts: len(sourceIDs)},
	}
	for _, gid := range sourceIDs {
		src := sourceByID[gid]
		var errCode *string
		if input.CloseSourceGroups && sourceCloseDate != nil && sourceCloseDate.Before(src.EffectiveFrom) {
			code := ErrCodeInvalidDateRange
			errCode = &code
			if plan.blockingErr == nil {
				plan.blockingErr = badRequestError(ErrCodeInvalidDateRange, fmt.Sprintf("source_close_date cannot be before source group %q effective_from", src.Label))
			}
		}
		appendConcludeCohortToPlan(plan, gid, src, errCode, membershipsByGrp[gid], excludedSet, input.EffectiveAt)
	}
	return plan, nil
}

func appendConcludeCohortToPlan(
	plan *bulkConcludePlan,
	gid uuid.UUID,
	src AcademicGroup,
	errCode *string,
	members []activeMembershipItem,
	excludedSet map[uuid.UUID]struct{},
	effectiveAt time.Time,
) {
	eligibleCount, excludedCount := 0, 0
	for _, m := range members {
		if _, isExcl := excludedSet[m.studentID]; isExcl {
			excludedCount++
			continue
		}
		if msg := checkPlacementIntervalIneligibility(m, effectiveAt); msg != "" {
			plan.ineligible = append(plan.ineligible, BulkIneligibleStudent{
				StudentID:        m.studentID,
				Name:             m.studentName,
				EnrollmentNumber: m.enrollmentNumber,
				SourceGroupID:    gid,
				ErrorCode:        ErrCodeInvalidPlacementInterval,
				ErrorMessage:     msg,
			})
			plan.ineligibleFailure = append(plan.ineligibleFailure, BulkPlacementFailure{
				StudentID:        m.studentID,
				EnrollmentNumber: m.enrollmentNumber,
				ErrorCode:        ErrCodeInvalidPlacementInterval,
				ErrorMessage:     msg,
			})
			continue
		}
		eligibleCount++
		plan.eligibleItems = append(plan.eligibleItems, concludeEligibleItem{
			membershipID:     m.membershipID,
			studentID:        m.studentID,
			enrollmentNumber: m.enrollmentNumber,
		})
	}
	plan.totals.Eligible += eligibleCount
	plan.totals.Excluded += excludedCount
	plan.totals.Ineligible += len(members) - eligibleCount - excludedCount
	plan.cohorts = append(plan.cohorts, BulkConcludeCohortPreview{
		SourceGroup:        src,
		ActiveStudentCount: len(members),
		EligibleCount:      eligibleCount,
		ExcludedCount:      excludedCount,
		ErrorCode:          errCode,
	})
}

func (s *Service) executeConcludeChunked(ctx context.Context, items []concludeEligibleItem, effectiveAt time.Time) (int, []BulkPlacementFailure, error) {
	concluded := 0
	failures := make([]BulkPlacementFailure, 0)
	effPG := pgutil.Timestamptz(effectiveAt)

	for start := 0; start < len(items); start += bulkPlacementChunkSize {
		chunk := items[start:min(start+bulkPlacementChunkSize, len(items))]
		chunkErr := s.executeConcludeChunkBatchTx(ctx, chunk, effPG)
		if chunkErr == nil {
			concluded += len(chunk)
			continue
		}
		if !errors.Is(chunkErr, errBatchChunkConflict) && !isPlacementConstraintErr(chunkErr) {
			return concluded, failures, fmt.Errorf("bulk conclude chunk: %w", chunkErr)
		}

		chunkConcluded, chunkFailures, fbErr := s.executeConcludeChunkFallbackTx(ctx, chunk, effectiveAt, effPG)
		concluded += chunkConcluded
		failures = append(failures, chunkFailures...)
		if fbErr != nil {
			return concluded, failures, fbErr
		}
	}
	return concluded, failures, nil
}

func (s *Service) executeConcludeChunkBatchTx(ctx context.Context, chunk []concludeEligibleItem, effPG pgtype.Timestamptz) error {
	memIDs := make([]pgtype.UUID, len(chunk))
	for i, item := range chunk {
		memIDs[i] = pgutil.UUID(item.membershipID)
	}
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		closedIDs, err := qtx.CloseStudentMembershipsBatch(ctx, db.CloseStudentMembershipsBatchParams{
			Ids:     memIDs,
			EndedAt: effPG,
		})
		if err != nil {
			return err
		}
		if len(closedIDs) != len(chunk) {
			return errBatchChunkConflict
		}
		return qtx.CloseSubBatchMembershipsByParentIDsBatch(ctx, db.CloseSubBatchMembershipsByParentIDsBatchParams{
			ParentMembershipIds: memIDs,
			EndedAt:             effPG,
		})
	})
}

func (s *Service) executeConcludeChunkFallbackTx(ctx context.Context, chunk []concludeEligibleItem, effectiveAt time.Time, effPG pgtype.Timestamptz) (int, []BulkPlacementFailure, error) {
	concluded := 0
	failures := make([]BulkPlacementFailure, 0)
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		for _, item := range chunk {
			rowErr := s.runConcludeRowSavepoint(ctx, tx, item, effectiveAt, effPG)
			if rowErr == nil {
				concluded++
				continue
			}
			if domErr, ok := apperr.As(rowErr); ok {
				failures = append(failures, BulkPlacementFailure{
					StudentID:        item.studentID,
					EnrollmentNumber: item.enrollmentNumber,
					ErrorCode:        domErr.Code,
					ErrorMessage:     domErr.Message,
				})
				continue
			}
			return fmt.Errorf("bulk conclude row %s: %w", item.studentID, rowErr)
		}
		return nil
	})
	return concluded, failures, err
}

func (s *Service) runConcludeRowSavepoint(ctx context.Context, tx pgx.Tx, item concludeEligibleItem, effectiveAt time.Time, effPG pgtype.Timestamptz) error {
	sp, spErr := tx.Begin(ctx)
	if spErr != nil {
		return fmt.Errorf("begin conclude savepoint: %w", spErr)
	}
	qsp := s.queries.WithTx(sp)
	if _, err := qsp.CloseStudentMembership(ctx, db.CloseStudentMembershipParams{
		ID:      pgutil.UUID(item.membershipID),
		EndedAt: effPG,
	}); err != nil {
		_ = sp.Rollback(context.WithoutCancel(ctx))
		if errors.Is(err, pgx.ErrNoRows) {
			return conflictError(ErrCodeNoActivePlacement, "Student does not have an active academic group placement")
		}
		return classifyPlacementConstraintError(err)
	}
	if err := closeActiveChildSubBatchTx(ctx, qsp, pgutil.UUID(item.membershipID), effectiveAt); err != nil {
		_ = sp.Rollback(context.WithoutCancel(ctx))
		return err
	}
	if err := sp.Commit(ctx); err != nil {
		_ = sp.Rollback(context.WithoutCancel(ctx))
		return err
	}
	return nil
}

// ExportRostersCSV generates a UTF-8 BOM, OWASP formula-safe PROGRESSION-ready CSV for the requested academic groups.
func (s *Service) ExportRostersCSV(ctx context.Context, viewer auth.SessionPrincipal, groupIDs []uuid.UUID) (string, error) {
	uniqueIDs := deduplicateUUIDs(groupIDs)
	if len(uniqueIDs) == 0 {
		return "", badRequestError(ErrCodeBadRequest, "At least one academic_group_id is required")
	}

	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return "", err
	}
	resolved, err := s.ResolveAcademicGroupsByIDs(ctx, viewer, uniqueIDs)
	if err != nil {
		return "", err
	}
	if len(resolved.MissingIDs) > 0 {
		return "", notFoundError("One or more academic groups were not found")
	}

	rows, err := s.queries.ListActiveRosterExportRowsByGroupIDs(ctx, pgutil.UUIDSlice(uniqueIDs))
	if err != nil {
		return "", fmt.Errorf("list active roster export rows: %w", err)
	}

	var buf bytes.Buffer
	buf.WriteString(csvUTF8BOM)
	w := csv.NewWriter(&buf)

	headers := make([]string, 0, 7+len(cfg.Levels))
	headers = append(headers, "enrollment_number", "email", "name")
	for _, lvl := range cfg.Levels {
		headers = append(headers, csvutil.SanitizeCSVCell(lvl.Key))
	}
	headers = append(headers, "sub_batch", "effective_at", "effective_from", "effective_to")
	if err := w.Write(headers); err != nil {
		return "", fmt.Errorf("write roster csv header: %w", err)
	}

	for _, r := range rows {
		tiers, decErr := decodeTiersJSON(r.Tiers)
		if decErr != nil {
			return "", decErr
		}
		record := make([]string, 0, len(headers))
		record = append(record,
			csvutil.SanitizeCSVCell(r.EnrollmentNumber),
			csvutil.SanitizeCSVCell(r.Email),
			csvutil.SanitizeCSVCell(r.Name),
		)
		for _, lvl := range cfg.Levels {
			val := ""
			if ptr := tiers[lvl.Key]; ptr != nil {
				val = *ptr
			}
			record = append(record, csvutil.SanitizeCSVCell(val))
		}
		record = append(record, csvutil.SanitizeCSVCell(r.SubBatchName), "", "", "")
		if err := w.Write(record); err != nil {
			return "", fmt.Errorf("write roster csv row: %w", err)
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return "", fmt.Errorf("flush roster csv: %w", err)
	}
	return buf.String(), nil
}

// ExportAcademicGroupRosterCSV exports a UTF-8 BOM, OWASP formula-safe PROGRESSION-ready CSV for one academic group by slug.
func (s *Service) ExportAcademicGroupRosterCSV(ctx context.Context, viewer auth.SessionPrincipal, slug string) (string, string, error) {
	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return "", "", err
	}
	group, err := s.resolveAcademicGroup(ctx, s.queries, cfg.Levels, slug)
	if err != nil {
		return "", "", err
	}
	if err := ensureAcademicGroupVisible(ctx, s.queries, group.ID, viewer); err != nil {
		return "", "", err
	}
	csvBody, err := s.ExportRostersCSV(ctx, viewer, []uuid.UUID{group.ID})
	if err != nil {
		return "", "", err
	}
	filename := fmt.Sprintf("roster-%s.csv", group.Slug)
	return filename, csvBody, nil
}

func (s *Service) fetchActiveMembershipsByGroupIDs(ctx context.Context, groupIDs []uuid.UUID) (map[uuid.UUID][]activeMembershipItem, error) {
	rows, err := s.queries.ListActiveMembershipsByGroupIDs(ctx, pgutil.UUIDSlice(groupIDs))
	if err != nil {
		return nil, fmt.Errorf("list active memberships by group ids: %w", err)
	}
	byGrp := make(map[uuid.UUID][]activeMembershipItem, len(groupIDs))
	for _, r := range rows {
		memID, err := pgutil.UUIDFromPG(r.MembershipID)
		if err != nil {
			return nil, fmt.Errorf("decode membership id: %w", err)
		}
		grpID, err := pgutil.UUIDFromPG(r.AcademicGroupID)
		if err != nil {
			return nil, fmt.Errorf("decode academic_group_id: %w", err)
		}
		stuID, err := pgutil.UUIDFromPG(r.StudentID)
		if err != nil {
			return nil, fmt.Errorf("decode student_id: %w", err)
		}
		byGrp[grpID] = append(byGrp[grpID], activeMembershipItem{
			membershipID:            memID,
			academicGroupID:         grpID,
			studentID:               stuID,
			startedAt:               r.StartedAt.Time.UTC(),
			studentName:             r.StudentName,
			enrollmentNumber:        r.EnrollmentNumber,
			activeSubBatchStartedAt: optionalTimestamptzFromPG(r.SubBatchStartedAt),
		})
	}
	return byGrp, nil
}

func isPlacementConstraintErr(err error) bool {
	return isUniqueViolation(err, "") || isExclusionViolation(err) || isCheckViolation(err)
}

func classifyPlacementConstraintError(err error) error {
	if isUniqueViolation(err, "uq_academic_group_memberships_active_student") {
		return conflictError(ErrCodeActivePlacementExists, "Student already has an active academic group placement")
	}
	if isExclusionViolation(err) {
		return conflictError(ErrCodePlacementOverlap, "Placement interval overlaps an existing academic group membership")
	}
	if isCheckViolation(err) {
		return badRequestError(ErrCodeInvalidPlacementInterval, "effective_at must be strictly after the current placement started_at")
	}
	return err
}

// SanitizeCSVCell prefixes a single quote before leading OWASP CSV formula triggers
// (=, +, -, @, \t, \r, \n, and full-width Unicode equivalents U+FF1D, U+FF0B, U+FF0D, U+FF20),
// including when preceded by Unicode whitespace, to prevent spreadsheet formula injection on export.
