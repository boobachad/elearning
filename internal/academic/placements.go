package academic

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// GetAcademicGroupRoster resolves the academic group by slug, enforces visibility, and returns its roster.
func (s *Service) GetAcademicGroupRoster(ctx context.Context, viewer auth.SessionPrincipal, slug string) (AcademicGroupRoster, error) {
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

	rows, err := s.queries.GetAcademicGroupRoster(ctx, pgUUID(group.ID))
	if err != nil {
		return AcademicGroupRoster{}, fmt.Errorf("get academic group roster: %w", err)
	}
	members := make([]RosterMember, 0, len(rows))
	for _, r := range rows {
		memID, err := uuidFromPG(r.MembershipID)
		if err != nil {
			return AcademicGroupRoster{}, fmt.Errorf("decode membership id: %w", err)
		}
		stuID, err := uuidFromPG(r.StudentID)
		if err != nil {
			return AcademicGroupRoster{}, fmt.Errorf("decode student id: %w", err)
		}
		var subBatch *SubBatchRef
		if r.SubBatchID.Valid && r.SubBatchName != nil {
			sbID, sbErr := uuidFromPG(r.SubBatchID)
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
			AcademicGroupID: pgUUID(groupID),
			StudentID:       pgUUID(studentID),
			StartedAt:       pgTimestamptz(startedAt),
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
				AcademicGroupID:    pgUUID(groupID),
				SubBatchID:         pgUUID(sbRef.ID),
				ParentMembershipID: row.ID,
				StudentID:          pgUUID(studentID),
				StartedAt:          pgTimestamptz(startedAt),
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

// TransitionPlacement (Progression) atomically closes the student's active membership at effectiveAt
// and opens a new membership in targetGroupID starting at effectiveAt.
func (s *Service) TransitionPlacement(ctx context.Context, studentID, targetGroupID uuid.UUID, effectiveAt time.Time, subBatchID *uuid.UUID) (StudentPlacement, error) {
	if effectiveAt.IsZero() {
		return StudentPlacement{}, badRequestError(ErrCodeBadRequest, "effective_at is required")
	}

	var placement StudentPlacement
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if valErr := validatePersonHasActiveRole(ctx, qtx, studentID, auth.RoleStudent); valErr != nil {
			return valErr
		}
		if grpErr := s.ensureTargetGroupOpen(ctx, qtx, targetGroupID); grpErr != nil {
			return grpErr
		}
		var sbRef *SubBatchRef
		if subBatchID != nil {
			ref, sbErr := validateSubBatchInGroupTx(ctx, qtx, targetGroupID, *subBatchID)
			if sbErr != nil {
				return sbErr
			}
			sbRef = &ref
		}

		active, err := qtx.GetActiveStudentMembershipForUpdate(ctx, pgUUID(studentID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return conflictError(ErrCodeNoActivePlacement, "Student does not have an active academic group placement")
			}
			return fmt.Errorf("lock active placement: %w", err)
		}

		currentGroupID, err := uuidFromPG(active.AcademicGroupID)
		if err != nil {
			return fmt.Errorf("decode current academic group id: %w", err)
		}
		if currentGroupID == targetGroupID {
			return conflictError(ErrCodeAlreadyInTargetGroup, "Student is already placed in the target academic group")
		}

		if err := closeActiveChildSubBatchTx(ctx, qtx, active.ID, effectiveAt); err != nil {
			return err
		}

		if _, closeErr := qtx.CloseStudentMembership(ctx, db.CloseStudentMembershipParams{
			ID:      active.ID,
			EndedAt: pgTimestamptz(effectiveAt),
		}); closeErr != nil {
			if isCheckViolation(closeErr) {
				return badRequestError(ErrCodeInvalidPlacementInterval, "effective_at must be strictly after the current placement started_at")
			}
			if isExclusionViolation(closeErr) {
				return conflictError(ErrCodePlacementOverlap, "Closed placement interval overlaps another membership")
			}
			return fmt.Errorf("close active placement: %w", closeErr)
		}

		row, insErr := qtx.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
			AcademicGroupID: pgUUID(targetGroupID),
			StudentID:       pgUUID(studentID),
			StartedAt:       pgTimestamptz(effectiveAt),
		})
		if insErr != nil {
			if isExclusionViolation(insErr) {
				return conflictError(ErrCodePlacementOverlap, "New placement interval overlaps an existing academic group membership")
			}
			if isCheckViolation(insErr) {
				return badRequestError(ErrCodeInvalidPlacementInterval, "Invalid placement interval")
			}
			return fmt.Errorf("open target placement: %w", insErr)
		}

		if sbRef != nil {
			if _, sbInsErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
				AcademicGroupID:    pgUUID(targetGroupID),
				SubBatchID:         pgUUID(sbRef.ID),
				ParentMembershipID: row.ID,
				StudentID:          pgUUID(studentID),
				StartedAt:          pgTimestamptz(effectiveAt),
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

		if valErr := validatePersonHasActiveRole(ctx, qtx, studentID, auth.RoleStudent); valErr != nil {
			return valErr
		}
		if grpErr := s.ensureTargetGroupOpen(ctx, qtx, targetGroupID); grpErr != nil {
			return grpErr
		}
		var sbRef *SubBatchRef
		if opts.SubBatchID != nil {
			ref, sbErr := validateSubBatchInGroupTx(ctx, qtx, targetGroupID, *opts.SubBatchID)
			if sbErr != nil {
				return sbErr
			}
			sbRef = &ref
		}

		active, err := qtx.GetActiveStudentMembershipForUpdate(ctx, pgUUID(studentID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return conflictError(ErrCodeNoActivePlacement, "Student does not have an active academic group placement")
			}
			return fmt.Errorf("lock active placement: %w", err)
		}
		currentGroupID, err := uuidFromPG(active.AcademicGroupID)
		if err != nil {
			return fmt.Errorf("decode current academic group id: %w", err)
		}

		var row db.AcademicGroupMembership
		if currentGroupID != targetGroupID {
			// Delete child sub-batch rows before updating academic_group_id to satisfy composite FKs.
			if delErr := qtx.DeleteAllSubBatchMembershipsByParentID(ctx, active.ID); delErr != nil {
				return fmt.Errorf("clear child sub-batch memberships on group correction: %w", delErr)
			}
			updRow, updErr := qtx.CorrectStudentMembershipGroup(ctx, db.CorrectStudentMembershipGroupParams{
				ID:              active.ID,
				AcademicGroupID: pgUUID(targetGroupID),
			})
			if updErr != nil {
				return fmt.Errorf("correct student placement: %w", updErr)
			}
			row = updRow
			if sbRef != nil {
				if _, insErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
					AcademicGroupID:    pgUUID(targetGroupID),
					SubBatchID:         pgUUID(sbRef.ID),
					ParentMembershipID: row.ID,
					StudentID:          pgUUID(studentID),
					StartedAt:          row.StartedAt,
				}); insErr != nil {
					return classifyPlacementConstraintError(fmt.Errorf("create corrected sub-batch membership: %w", insErr))
				}
			}
		} else {
			row = active
			switch {
			case opts.ClearSubBatch:
				if delErr := qtx.DeleteActiveSubBatchMembershipByParentID(ctx, active.ID); delErr != nil {
					return fmt.Errorf("delete active sub-batch membership: %w", delErr)
				}
			case sbRef != nil:
				_, updSBErr := qtx.UpdateActiveSubBatchMembershipSubBatch(ctx, db.UpdateActiveSubBatchMembershipSubBatchParams{
					ParentMembershipID: active.ID,
					SubBatchID:         pgUUID(sbRef.ID),
				})
				if updSBErr != nil {
					if !errors.Is(updSBErr, pgx.ErrNoRows) {
						return fmt.Errorf("swap active sub-batch membership: %w", updSBErr)
					}
					nextStart, nextErr := qtx.GetNextSubBatchStartedAtByParentID(ctx, db.GetNextSubBatchStartedAtByParentIDParams{
						ParentMembershipID: active.ID,
						Fallback:           active.StartedAt,
					})
					if nextErr != nil {
						return fmt.Errorf("compute next sub-batch started_at: %w", nextErr)
					}
					if _, insErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
						AcademicGroupID:    pgUUID(targetGroupID),
						SubBatchID:         pgUUID(sbRef.ID),
						ParentMembershipID: active.ID,
						StudentID:          pgUUID(studentID),
						StartedAt:          nextStart,
					}); insErr != nil {
						return classifyPlacementConstraintError(fmt.Errorf("insert corrected sub-batch membership: %w", insErr))
					}
				}
			default:
				existingSB, sbErr := qtx.GetActiveSubBatchMembershipByParentForUpdate(ctx, active.ID)
				if sbErr == nil {
					existingID, idErr := uuidFromPG(existingSB.SubBatchID)
					if idErr != nil {
						return fmt.Errorf("decode existing sub_batch_id: %w", idErr)
					}
					sbRef = &SubBatchRef{
						ID:   existingID,
						Name: existingSB.SubBatchName,
					}
				} else if !errors.Is(sbErr, pgx.ErrNoRows) {
					return fmt.Errorf("load active sub-batch membership: %w", sbErr)
				}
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

		active, err := qtx.GetActiveStudentMembershipForUpdate(ctx, pgUUID(studentID))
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
			EndedAt: pgTimestamptz(effectiveAt),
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
		EndedAt: pgTimestamptz(effectiveAt),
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
		ID:            pgUUID(groupID),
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
	id, err := uuidFromPG(row.ID)
	if err != nil {
		return StudentPlacement{}, fmt.Errorf("decode placement id: %w", err)
	}
	groupID, err := uuidFromPG(row.AcademicGroupID)
	if err != nil {
		return StudentPlacement{}, fmt.Errorf("decode placement academic_group_id: %w", err)
	}
	studentID, err := uuidFromPG(row.StudentID)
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
	blockingErr        *Error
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

	createdGroups := make([]AcademicGroup, 0, len(plan.autoCreate))
	if len(plan.autoCreate) > 0 {
		err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
			if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('academic_hierarchy_levels'))`); lockErr != nil {
				return fmt.Errorf("acquire hierarchy lock: %w", lockErr)
			}
			cfg, cfgErr := s.loadHierarchyConfig(ctx, s.queries.WithTx(tx))
			if cfgErr != nil {
				return cfgErr
			}
			for _, ac := range plan.autoCreate {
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
			return BulkPromoteResult{}, err
		}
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
		var rowsAffected int64
		err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
			qtx := s.queries.WithTx(tx)
			affected, closeErr := qtx.CloseAcademicGroupsEffectiveToBatch(ctx, db.CloseAcademicGroupsEffectiveToBatchParams{
				InstitutionTz: s.institutionTZ(),
				EffectiveTo:   pgDate(*plan.sourceCloseDate),
				Ids:           pgUUIDSlice(sourceIDs),
			})
			if closeErr != nil {
				return fmt.Errorf("close source academic groups: %w", closeErr)
			}
			rowsAffected = affected
			return nil
		})
		if err != nil {
			return BulkPromoteResult{}, err
		}
		closedSourceCount = int(rowsAffected)
	}

	seenTargets := make(map[uuid.UUID]struct{}, len(targetByKey))
	targetGroups := make([]AcademicGroup, 0, len(targetByKey))
	for _, t := range plan.targets {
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

	return BulkPromoteResult{
		PromotedCount:     promotedCount,
		ExcludedCount:     plan.totals.Excluded,
		FailedCount:       len(failures),
		ClosedSourceCount: closedSourceCount,
		CreatedGroups:     createdGroups,
		TargetGroups:      targetGroups,
		Failures:          failures,
	}, nil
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

	levelKeys := make(map[string]struct{}, len(cfg.Levels))
	for _, lvl := range cfg.Levels {
		levelKeys[lvl.Key] = struct{}{}
	}

	normOverrides := make(map[string]*string, len(input.TierOverrides))
	for k, v := range input.TierOverrides {
		lk := strings.ToLower(strings.TrimSpace(k))
		if _, ok := levelKeys[lk]; !ok {
			return nil, badRequestError(ErrCodeInvalidTierKey, fmt.Sprintf("Unknown tier key %q in tier_overrides", k))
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
	if input.TierValueMap != nil && strings.TrimSpace(input.TierValueMap.TierKey) != "" {
		mapTierKey = strings.ToLower(strings.TrimSpace(input.TierValueMap.TierKey))
		if _, ok := levelKeys[mapTierKey]; !ok {
			return nil, badRequestError(ErrCodeInvalidTierKey, fmt.Sprintf("Unknown tier key %q in tier_value_map", input.TierValueMap.TierKey))
		}
		for srcVal, dstVal := range input.TierValueMap.Mapping {
			normMapValues[strings.ToLower(strings.TrimSpace(srcVal))] = strings.TrimSpace(dstVal)
		}
	}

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

	targetFrom := NormalizeDate(input.EffectiveAt.In(s.loc))
	if input.TargetEffectiveFrom != nil {
		targetFrom = NormalizeDate(*input.TargetEffectiveFrom)
	}
	var targetTo *time.Time
	if input.TargetEffectiveTo != nil {
		d := NormalizeDate(*input.TargetEffectiveTo)
		targetTo = &d
	}
	targetRangeInvalid := targetTo != nil && targetTo.Before(targetFrom)

	var sourceCloseDate *time.Time
	if input.CloseSourceGroups {
		d := NormalizeDate(input.EffectiveAt.In(s.loc))
		if input.SourceCloseDate != nil {
			d = NormalizeDate(*input.SourceCloseDate)
		}
		sourceCloseDate = &d
	}

	targets := make([]resolvedPromoteTarget, 0, len(sourceIDs))
	candidateKeys := make([]string, 0, len(sourceIDs))
	seenCandidateKeys := make(map[string]struct{}, len(sourceIDs))

	for _, id := range sourceIDs {
		src := sourceByID[id]
		t := resolvedPromoteTarget{sourceGroup: src}

		if targetRangeInvalid {
			code := ErrCodeInvalidDateRange
			t.targetStatus = BulkPromoteTargetInvalid
			t.errorCode = &code
			t.blockingErr = badRequestError(ErrCodeInvalidDateRange, "target_effective_to must be on or after target_effective_from")
			targets = append(targets, t)
			continue
		}
		if input.CloseSourceGroups && sourceCloseDate != nil && sourceCloseDate.Before(src.EffectiveFrom) {
			code := ErrCodeInvalidDateRange
			t.targetStatus = BulkPromoteTargetInvalid
			t.errorCode = &code
			t.blockingErr = badRequestError(ErrCodeInvalidDateRange, fmt.Sprintf("source_close_date cannot be before source group %q effective_from", src.Label))
			targets = append(targets, t)
			continue
		}

		rawTarget := make(map[string]*string, len(src.Tiers)+len(normOverrides))
		for k, v := range src.Tiers {
			if v != nil {
				cp := *v
				rawTarget[k] = &cp
			} else {
				rawTarget[k] = nil
			}
		}

		mappingMissing := false
		if mapTierKey != "" {
			curValPtr := src.Tiers[mapTierKey]
			if curValPtr == nil || strings.TrimSpace(*curValPtr) == "" {
				mappingMissing = true
			} else {
				mapped, ok := normMapValues[strings.ToLower(strings.TrimSpace(*curValPtr))]
				switch {
				case !ok || mapped == "":
					mappingMissing = true
				case strings.EqualFold(mapped, NoneTierSentinel):
					rawTarget[mapTierKey] = nil
				default:
					rawTarget[mapTierKey] = &mapped
				}
			}
		}
		if mappingMissing {
			code := ErrCodeTargetMappingMissing
			t.targetStatus = BulkPromoteTargetInvalid
			t.errorCode = &code
			t.blockingErr = badRequestError(ErrCodeTargetMappingMissing, fmt.Sprintf("Missing tier_value_map entry for cohort %q", src.Label))
			targets = append(targets, t)
			continue
		}

		for k, v := range normOverrides {
			rawTarget[k] = v
		}

		tiersDisplay, _, canonicalKey, buildErr := BuildAcademicGroupTiers(cfg.Levels, rawTarget)
		if buildErr != nil {
			code := ErrCodeBadRequest
			if domErr, ok := AsError(buildErr); ok {
				code = domErr.Code
				t.blockingErr = domErr
			} else {
				t.blockingErr = badRequestError(ErrCodeBadRequest, buildErr.Error())
			}
			t.targetStatus = BulkPromoteTargetInvalid
			t.errorCode = &code
			targets = append(targets, t)
			continue
		}

		label := FormatGroupLabel(cfg.Levels, tiersDisplay)
		if label == "" {
			label = canonicalKey
		}
		t.targetTiers = tiersDisplay
		t.targetCanonicalKey = canonicalKey
		t.targetLabel = label

		if canonicalKey == src.CanonicalKey {
			code := ErrCodeAlreadyInTargetGroup
			t.targetStatus = BulkPromoteTargetInvalid
			t.errorCode = &code
			t.blockingErr = conflictError(ErrCodeAlreadyInTargetGroup, fmt.Sprintf("Cohort %q resolves to the same target group", src.Label))
			targets = append(targets, t)
			continue
		}

		if _, seen := seenCandidateKeys[canonicalKey]; !seen {
			seenCandidateKeys[canonicalKey] = struct{}{}
			candidateKeys = append(candidateKeys, canonicalKey)
		}
		targets = append(targets, t)
	}

	existingByKey := make(map[string]AcademicGroup, len(candidateKeys))
	if len(candidateKeys) > 0 {
		existingRows, lookupErr := s.queries.GetAcademicGroupsByCanonicalKeys(ctx, db.GetAcademicGroupsByCanonicalKeysParams{
			InstitutionTz: s.institutionTZ(),
			CanonicalKeys: candidateKeys,
		})
		if lookupErr != nil {
			return nil, fmt.Errorf("lookup target academic groups: %w", lookupErr)
		}
		for _, row := range existingRows {
			grp, mapErr := ToAcademicGroup(cfg.Levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
			if mapErr != nil {
				return nil, mapErr
			}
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

	membershipsByGrp, err := s.fetchActiveMembershipsByGroupIDs(ctx, sourceIDs)
	if err != nil {
		return nil, err
	}

	excludedSet := make(map[uuid.UUID]struct{}, len(input.ExcludedStudentIDs))
	for _, sid := range deduplicateUUIDs(input.ExcludedStudentIDs) {
		excludedSet[sid] = struct{}{}
	}

	cohorts := make([]BulkPromoteCohortPreview, 0, len(targets))
	ineligible := make([]BulkIneligibleStudent, 0)
	eligibleItems := make([]promoteEligibleItem, 0)
	ineligibleFailure := make([]BulkPlacementFailure, 0)
	var totals BulkOperationPreviewTotals
	totals.Cohorts = len(targets)

	for _, t := range targets {
		members := membershipsByGrp[t.sourceGroup.ID]
		eligibleCount := 0
		excludedCount := 0
		for _, m := range members {
			if _, isExcl := excludedSet[m.studentID]; isExcl {
				excludedCount++
				continue
			}
			if !input.EffectiveAt.After(m.startedAt) || (m.activeSubBatchStartedAt != nil && !input.EffectiveAt.After(*m.activeSubBatchStartedAt)) {
				msg := "effective_at must be strictly after the current placement started_at"
				if m.activeSubBatchStartedAt != nil && !input.EffectiveAt.After(*m.activeSubBatchStartedAt) {
					msg = "effective_at must be strictly after the active sub-batch membership started_at"
				}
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

func (s *Service) executePromoteChunked(ctx context.Context, items []promoteEligibleItem, effectiveAt time.Time) (int, []BulkPlacementFailure, error) {
	promoted := 0
	failures := make([]BulkPlacementFailure, 0)
	effPG := pgTimestamptz(effectiveAt)

	for start := 0; start < len(items); start += bulkPlacementChunkSize {
		end := start + bulkPlacementChunkSize
		if end > len(items) {
			end = len(items)
		}
		chunk := items[start:end]

		memIDs := make([]pgtype.UUID, len(chunk))
		targetIDs := make([]pgtype.UUID, len(chunk))
		studentIDs := make([]pgtype.UUID, len(chunk))
		for i, item := range chunk {
			memIDs[i] = pgUUID(item.membershipID)
			targetIDs[i] = pgUUID(item.targetGroupID)
			studentIDs[i] = pgUUID(item.studentID)
		}

		chunkErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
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
			if err := qtx.CreateStudentMembershipsBatch(ctx, db.CreateStudentMembershipsBatchParams{
				AcademicGroupIds: targetIDs,
				StudentIds:       studentIDs,
				StartedAt:        effPG,
			}); err != nil {
				return err
			}
			return nil
		})
		if chunkErr == nil {
			promoted += len(chunk)
			continue
		}
		if !errors.Is(chunkErr, errBatchChunkConflict) && !isPlacementConstraintErr(chunkErr) {
			return promoted, failures, fmt.Errorf("bulk promote chunk: %w", chunkErr)
		}

		for _, item := range chunk {
			rowErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
				qtx := s.queries.WithTx(tx)
				if _, err := qtx.CloseStudentMembership(ctx, db.CloseStudentMembershipParams{
					ID:      pgUUID(item.membershipID),
					EndedAt: effPG,
				}); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return conflictError(ErrCodeNoActivePlacement, "Student does not have an active academic group placement")
					}
					return classifyPlacementConstraintError(err)
				}
				if err := qtx.CloseSubBatchMembershipByParentID(ctx, db.CloseSubBatchMembershipByParentIDParams{
					ParentMembershipID: pgUUID(item.membershipID),
					EndedAt:            effPG,
				}); err != nil {
					return classifyPlacementConstraintError(err)
				}
				if _, err := qtx.CreateStudentMembership(ctx, db.CreateStudentMembershipParams{
					AcademicGroupID: pgUUID(item.targetGroupID),
					StudentID:       pgUUID(item.studentID),
					StartedAt:       effPG,
				}); err != nil {
					return classifyPlacementConstraintError(err)
				}
				return nil
			})
			if rowErr != nil {
				if domErr, ok := AsError(rowErr); ok {
					failures = append(failures, BulkPlacementFailure{
						StudentID:        item.studentID,
						EnrollmentNumber: item.enrollmentNumber,
						ErrorCode:        domErr.Code,
						ErrorMessage:     domErr.Message,
					})
					continue
				}
				return promoted, failures, fmt.Errorf("bulk promote row %s: %w", item.studentID, rowErr)
			}
			promoted++
		}
	}

	return promoted, failures, nil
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
		var rowsAffected int64
		err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
			qtx := s.queries.WithTx(tx)
			affected, closeErr := qtx.CloseAcademicGroupsEffectiveToBatch(ctx, db.CloseAcademicGroupsEffectiveToBatchParams{
				InstitutionTz: s.institutionTZ(),
				EffectiveTo:   pgDate(*plan.sourceCloseDate),
				Ids:           pgUUIDSlice(plan.sourceIDs),
			})
			if closeErr != nil {
				return fmt.Errorf("close source academic groups: %w", closeErr)
			}
			rowsAffected = affected
			return nil
		})
		if err != nil {
			return BulkConcludeResult{}, err
		}
		closedSourceCount = int(rowsAffected)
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
	blockingErr       *Error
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

	excludedSet := make(map[uuid.UUID]struct{}, len(input.ExcludedStudentIDs))
	for _, sid := range deduplicateUUIDs(input.ExcludedStudentIDs) {
		excludedSet[sid] = struct{}{}
	}

	cohorts := make([]BulkConcludeCohortPreview, 0, len(sourceIDs))
	ineligible := make([]BulkIneligibleStudent, 0)
	eligibleItems := make([]concludeEligibleItem, 0)
	ineligibleFailure := make([]BulkPlacementFailure, 0)
	var blockingErr *Error
	totals := BulkOperationPreviewTotals{Cohorts: len(sourceIDs)}

	for _, gid := range sourceIDs {
		src := sourceByID[gid]
		var errCode *string
		if input.CloseSourceGroups && sourceCloseDate != nil && sourceCloseDate.Before(src.EffectiveFrom) {
			code := ErrCodeInvalidDateRange
			errCode = &code
			if blockingErr == nil {
				blockingErr = badRequestError(ErrCodeInvalidDateRange, fmt.Sprintf("source_close_date cannot be before source group %q effective_from", src.Label))
			}
		}

		members := membershipsByGrp[gid]
		eligibleCount := 0
		excludedCount := 0
		for _, m := range members {
			if _, isExcl := excludedSet[m.studentID]; isExcl {
				excludedCount++
				continue
			}
			if !input.EffectiveAt.After(m.startedAt) || (m.activeSubBatchStartedAt != nil && !input.EffectiveAt.After(*m.activeSubBatchStartedAt)) {
				msg := "effective_at must be strictly after the current placement started_at"
				if m.activeSubBatchStartedAt != nil && !input.EffectiveAt.After(*m.activeSubBatchStartedAt) {
					msg = "effective_at must be strictly after the active sub-batch membership started_at"
				}
				ineligible = append(ineligible, BulkIneligibleStudent{
					StudentID:        m.studentID,
					Name:             m.studentName,
					EnrollmentNumber: m.enrollmentNumber,
					SourceGroupID:    gid,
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
			eligibleItems = append(eligibleItems, concludeEligibleItem{
				membershipID:     m.membershipID,
				studentID:        m.studentID,
				enrollmentNumber: m.enrollmentNumber,
			})
		}

		totals.Eligible += eligibleCount
		totals.Excluded += excludedCount
		totals.Ineligible += len(members) - eligibleCount - excludedCount

		cohorts = append(cohorts, BulkConcludeCohortPreview{
			SourceGroup:        src,
			ActiveStudentCount: len(members),
			EligibleCount:      eligibleCount,
			ExcludedCount:      excludedCount,
			ErrorCode:          errCode,
		})
	}

	return &bulkConcludePlan{
		sourceIDs:         sourceIDs,
		sourceCloseDate:   sourceCloseDate,
		blockingErr:       blockingErr,
		cohorts:           cohorts,
		ineligible:        ineligible,
		eligibleItems:     eligibleItems,
		ineligibleFailure: ineligibleFailure,
		totals:            totals,
	}, nil
}

func (s *Service) executeConcludeChunked(ctx context.Context, items []concludeEligibleItem, effectiveAt time.Time) (int, []BulkPlacementFailure, error) {
	concluded := 0
	failures := make([]BulkPlacementFailure, 0)
	effPG := pgTimestamptz(effectiveAt)

	for start := 0; start < len(items); start += bulkPlacementChunkSize {
		end := start + bulkPlacementChunkSize
		if end > len(items) {
			end = len(items)
		}
		chunk := items[start:end]

		memIDs := make([]pgtype.UUID, len(chunk))
		for i, item := range chunk {
			memIDs[i] = pgUUID(item.membershipID)
		}

		chunkErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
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
			return nil
		})
		if chunkErr == nil {
			concluded += len(chunk)
			continue
		}
		if !errors.Is(chunkErr, errBatchChunkConflict) && !isPlacementConstraintErr(chunkErr) {
			return concluded, failures, fmt.Errorf("bulk conclude chunk: %w", chunkErr)
		}

		for _, item := range chunk {
			rowErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
				qtx := s.queries.WithTx(tx)
				if _, err := qtx.CloseStudentMembership(ctx, db.CloseStudentMembershipParams{
					ID:      pgUUID(item.membershipID),
					EndedAt: effPG,
				}); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return conflictError(ErrCodeNoActivePlacement, "Student does not have an active academic group placement")
					}
					return classifyPlacementConstraintError(err)
				}
				if err := qtx.CloseSubBatchMembershipByParentID(ctx, db.CloseSubBatchMembershipByParentIDParams{
					ParentMembershipID: pgUUID(item.membershipID),
					EndedAt:            effPG,
				}); err != nil {
					return classifyPlacementConstraintError(err)
				}
				return nil
			})
			if rowErr != nil {
				if domErr, ok := AsError(rowErr); ok {
					failures = append(failures, BulkPlacementFailure{
						StudentID:        item.studentID,
						EnrollmentNumber: item.enrollmentNumber,
						ErrorCode:        domErr.Code,
						ErrorMessage:     domErr.Message,
					})
					continue
				}
				return concluded, failures, fmt.Errorf("bulk conclude row %s: %w", item.studentID, rowErr)
			}
			concluded++
		}
	}

	return concluded, failures, nil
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

	rows, err := s.queries.ListActiveRosterExportRowsByGroupIDs(ctx, pgUUIDSlice(uniqueIDs))
	if err != nil {
		return "", fmt.Errorf("list active roster export rows: %w", err)
	}

	var buf bytes.Buffer
	buf.WriteString(csvUTF8BOM)
	w := csv.NewWriter(&buf)

	headers := make([]string, 0, 7+len(cfg.Levels))
	headers = append(headers, "enrollment_number", "email", "name")
	for _, lvl := range cfg.Levels {
		headers = append(headers, sanitizeCSVCell(lvl.Key))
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
			sanitizeCSVCell(r.EnrollmentNumber),
			sanitizeCSVCell(r.Email),
			sanitizeCSVCell(r.Name),
		)
		for _, lvl := range cfg.Levels {
			val := ""
			if ptr := tiers[lvl.Key]; ptr != nil {
				val = *ptr
			}
			record = append(record, sanitizeCSVCell(val))
		}
		record = append(record, sanitizeCSVCell(r.SubBatchName), "", "", "")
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
	rows, err := s.queries.ListActiveMembershipsByGroupIDs(ctx, pgUUIDSlice(groupIDs))
	if err != nil {
		return nil, fmt.Errorf("list active memberships by group ids: %w", err)
	}
	byGrp := make(map[uuid.UUID][]activeMembershipItem, len(groupIDs))
	for _, r := range rows {
		memID, err := uuidFromPG(r.MembershipID)
		if err != nil {
			return nil, fmt.Errorf("decode membership id: %w", err)
		}
		grpID, err := uuidFromPG(r.AcademicGroupID)
		if err != nil {
			return nil, fmt.Errorf("decode academic_group_id: %w", err)
		}
		stuID, err := uuidFromPG(r.StudentID)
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

func sanitizeCSVCell(cell string) string {
	if cell == "" {
		return ""
	}
	if isCSVFormulaTrigger(cell[0]) {
		return "'" + cell
	}
	trimmedLeft := strings.TrimLeft(cell, " ")
	if trimmedLeft != "" && isCSVFormulaTrigger(trimmedLeft[0]) {
		return "'" + cell
	}
	return cell
}

func isCSVFormulaTrigger(b byte) bool {
	switch b {
	case '=', '+', '-', '@', '\t', '\r':
		return true
	default:
		return false
	}
}
