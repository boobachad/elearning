package academic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/slugutil"
)

func normalizeSubBatchName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", badRequestError(ErrCodeBadRequest, "Sub-batch name is required")
	}
	if strings.EqualFold(trimmed, NoneTierSentinel) {
		return "", badRequestError(ErrCodeBadRequest, fmt.Sprintf("Sub-batch name %q is reserved", NoneTierSentinel))
	}
	return trimmed, nil
}

func validateSubBatchInGroupTx(ctx context.Context, qtx *db.Queries, groupID, subBatchID uuid.UUID) (SubBatchRef, error) {
	if subBatchID == uuid.Nil {
		return SubBatchRef{}, badRequestError(ErrCodeBadRequest, "sub_batch_id must be a valid UUID")
	}
	sb, err := qtx.GetAcademicSubBatchByID(ctx, pgutil.UUID(subBatchID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SubBatchRef{}, notFoundError("Sub-batch not found")
		}
		return SubBatchRef{}, fmt.Errorf("lookup academic sub-batch: %w", err)
	}
	sbGroupID, err := pgutil.UUIDFromPG(sb.AcademicGroupID)
	if err != nil {
		return SubBatchRef{}, fmt.Errorf("decode sub-batch academic_group_id: %w", err)
	}
	if sbGroupID != groupID {
		return SubBatchRef{}, badRequestError(ErrCodeBadRequest, "Sub-batch does not belong to the target academic group")
	}
	return SubBatchRef{
		ID:   subBatchID,
		Name: sb.Name,
	}, nil
}

// ListSubBatches lists intra-cohort sub-batches and unassigned active student count for an AcademicGroup visible to viewer.
func (s *Service) ListSubBatches(ctx context.Context, viewer auth.SessionPrincipal, slug string) (AcademicSubBatchListResult, error) {
	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return AcademicSubBatchListResult{}, err
	}
	group, err := s.resolveAcademicGroup(ctx, s.queries, cfg.Levels, slug)
	if err != nil {
		return AcademicSubBatchListResult{}, err
	}
	if err := ensureAcademicGroupVisible(ctx, s.queries, group.ID, viewer); err != nil {
		return AcademicSubBatchListResult{}, err
	}

	rows, err := s.queries.ListAcademicSubBatchesByGroupID(ctx, pgutil.UUID(group.ID))
	if err != nil {
		return AcademicSubBatchListResult{}, fmt.Errorf("list academic sub-batches: %w", err)
	}
	out := make([]AcademicSubBatch, 0, len(rows))
	for _, r := range rows {
		id, err := pgutil.UUIDFromPG(r.ID)
		if err != nil {
			return AcademicSubBatchListResult{}, fmt.Errorf("decode sub-batch id: %w", err)
		}
		gid, err := pgutil.UUIDFromPG(r.AcademicGroupID)
		if err != nil {
			return AcademicSubBatchListResult{}, fmt.Errorf("decode sub-batch academic_group_id: %w", err)
		}
		out = append(out, AcademicSubBatch{
			ID:                 id,
			AcademicGroupID:    gid,
			AnchorID:           r.AnchorID,
			Name:               r.Name,
			ActiveStudentCount: int(r.ActiveStudentCount),
			CreatedAt:          r.CreatedAt.Time.UTC(),
			UpdatedAt:          r.UpdatedAt.Time.UTC(),
		})
	}
	unassignedCount, err := s.queries.CountUnassignedStudentsInAcademicGroup(ctx, pgutil.UUID(group.ID))
	if err != nil {
		return AcademicSubBatchListResult{}, fmt.Errorf("count unassigned students: %w", err)
	}
	return AcademicSubBatchListResult{
		Items:                  out,
		UnassignedStudentCount: int(unassignedCount),
	}, nil
}

// CreateSubBatch creates a new intra-cohort sub-batch within the target AcademicGroup.
func (s *Service) CreateSubBatch(ctx context.Context, slug, name string) (AcademicSubBatch, error) {
	trimmed, err := normalizeSubBatchName(name)
	if err != nil {
		return AcademicSubBatch{}, err
	}

	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return AcademicSubBatch{}, err
	}
	group, err := s.resolveAcademicGroup(ctx, s.queries, cfg.Levels, slug)
	if err != nil {
		return AcademicSubBatch{}, err
	}

	var created AcademicSubBatch
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, lockErr := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           []pgtype.UUID{pgutil.UUID(group.ID)},
		})
		if lockErr != nil {
			return fmt.Errorf("lock academic group: %w", lockErr)
		}
		if len(locked) != 1 {
			return notFoundError("Academic group not found")
		}

		for range 5 {
			anchorID, genErr := slugutil.GenerateAnchorID()
			if genErr != nil {
				return genErr
			}
			row, insErr := qtx.CreateAcademicSubBatch(ctx, db.CreateAcademicSubBatchParams{
				AcademicGroupID: pgutil.UUID(group.ID),
				AnchorID:        anchorID,
				Name:            trimmed,
			})
			if insErr != nil {
				if isUniqueViolation(insErr, "academic_sub_batches_anchor_id_key") {
					continue
				}
				if isUniqueViolation(insErr, "uq_academic_sub_batches_group_name_lower") {
					return conflictError(ErrCodeSubBatchAlreadyExists, fmt.Sprintf("Sub-batch %q already exists in this academic group", trimmed))
				}
				return fmt.Errorf("create academic sub-batch: %w", insErr)
			}
			id, idErr := pgutil.UUIDFromPG(row.ID)
			if idErr != nil {
				return fmt.Errorf("decode sub-batch id: %w", idErr)
			}
			created = AcademicSubBatch{
				ID:                 id,
				AcademicGroupID:    group.ID,
				AnchorID:           row.AnchorID,
				Name:               row.Name,
				ActiveStudentCount: 0,
				CreatedAt:          row.CreatedAt.Time.UTC(),
				UpdatedAt:          row.UpdatedAt.Time.UTC(),
			}
			return nil
		}
		return errors.New("failed to generate unique sub-batch anchor_id")
	})
	if err != nil {
		return AcademicSubBatch{}, err
	}
	return created, nil
}

// UpdateSubBatch renames an existing intra-cohort sub-batch within the target AcademicGroup.
func (s *Service) UpdateSubBatch(ctx context.Context, slug string, subBatchID uuid.UUID, name string) (AcademicSubBatch, error) {
	if subBatchID == uuid.Nil {
		return AcademicSubBatch{}, badRequestError(ErrCodeBadRequest, "sub_batch_id must be a valid UUID")
	}
	trimmed, err := normalizeSubBatchName(name)
	if err != nil {
		return AcademicSubBatch{}, err
	}

	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return AcademicSubBatch{}, err
	}
	group, err := s.resolveAcademicGroup(ctx, s.queries, cfg.Levels, slug)
	if err != nil {
		return AcademicSubBatch{}, err
	}

	row, err := s.queries.UpdateAcademicSubBatchName(ctx, db.UpdateAcademicSubBatchNameParams{
		ID:              pgutil.UUID(subBatchID),
		AcademicGroupID: pgutil.UUID(group.ID),
		Name:            trimmed,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AcademicSubBatch{}, notFoundError("Sub-batch not found in this academic group")
		}
		if isUniqueViolation(err, "uq_academic_sub_batches_group_name_lower") {
			return AcademicSubBatch{}, conflictError(ErrCodeSubBatchAlreadyExists, fmt.Sprintf("Sub-batch %q already exists in this academic group", trimmed))
		}
		return AcademicSubBatch{}, fmt.Errorf("update academic sub-batch: %w", err)
	}
	return AcademicSubBatch{
		ID:                 subBatchID,
		AcademicGroupID:    group.ID,
		AnchorID:           row.AnchorID,
		Name:               row.Name,
		ActiveStudentCount: int(row.ActiveStudentCount),
		CreatedAt:          row.CreatedAt.Time.UTC(),
		UpdatedAt:          row.UpdatedAt.Time.UTC(),
	}, nil
}

type lockedParentMembership struct {
	membershipID uuid.UUID
	startedAt    time.Time
}

type lockedActiveSubBatch struct {
	id         pgtype.UUID
	subBatchID uuid.UUID
	startedAt  time.Time
}

// AssignSubBatchMemberships atomically assigns, switches, or clears sub-batch memberships for active group members.
func (s *Service) AssignSubBatchMemberships(ctx context.Context, slug string, assignments []SubBatchAssignmentItem, effectiveAt *time.Time) (AssignSubBatchMembershipsResult, error) {
	studentIDs, uniqueSBIDs, err := validateSubBatchAssignments(assignments)
	if err != nil {
		return AssignSubBatchMembershipsResult{}, err
	}

	effAt := time.Now().UTC()
	if effectiveAt != nil && !effectiveAt.IsZero() {
		effAt = effectiveAt.UTC()
	}

	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return AssignSubBatchMembershipsResult{}, err
	}
	group, err := s.resolveAcademicGroup(ctx, s.queries, cfg.Levels, slug)
	if err != nil {
		return AssignSubBatchMembershipsResult{}, err
	}

	var result AssignSubBatchMembershipsResult
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if err := verifySubBatchesBelongToGroupTx(ctx, qtx, group.ID, uniqueSBIDs); err != nil {
			return err
		}

		parentByStudent, activeSBByParent, err := lockSubBatchAssignmentStateTx(ctx, qtx, group.ID, studentIDs)
		if err != nil {
			return err
		}

		for _, item := range assignments {
			parent, ok := parentByStudent[item.StudentID]
			if !ok {
				return conflictError(ErrCodeNoActivePlacement, "Student does not have an active placement in this academic group")
			}
			activeSB, hasActiveSB := activeSBByParent[parent.membershipID]
			updated, appErr := applySubBatchAssignmentTx(ctx, qtx, group.ID, item, parent, activeSB, hasActiveSB, effAt)
			if appErr != nil {
				return appErr
			}
			if updated {
				result.UpdatedCount++
			} else {
				result.SkippedCount++
			}
		}
		return nil
	})
	if err != nil {
		return AssignSubBatchMembershipsResult{}, err
	}
	return result, nil
}

func validateSubBatchAssignments(assignments []SubBatchAssignmentItem) ([]uuid.UUID, []uuid.UUID, error) {
	if len(assignments) == 0 {
		return nil, nil, badRequestError(ErrCodeBadRequest, "assignments must contain at least one item")
	}
	studentIDs := make([]uuid.UUID, 0, len(assignments))
	seenStudents := make(map[uuid.UUID]struct{}, len(assignments))
	uniqueSBIDs := make([]uuid.UUID, 0)
	seenSBIDs := make(map[uuid.UUID]struct{})

	for _, item := range assignments {
		if item.StudentID == uuid.Nil {
			return nil, nil, badRequestError(ErrCodeBadRequest, "student_id must be a valid UUID")
		}
		if _, dup := seenStudents[item.StudentID]; dup {
			return nil, nil, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Duplicate student_id %s in assignments", item.StudentID))
		}
		seenStudents[item.StudentID] = struct{}{}
		studentIDs = append(studentIDs, item.StudentID)

		if item.SubBatchID == nil {
			continue
		}
		if *item.SubBatchID == uuid.Nil {
			return nil, nil, badRequestError(ErrCodeBadRequest, "sub_batch_id must be a valid UUID")
		}
		if _, seen := seenSBIDs[*item.SubBatchID]; !seen {
			seenSBIDs[*item.SubBatchID] = struct{}{}
			uniqueSBIDs = append(uniqueSBIDs, *item.SubBatchID)
		}
	}
	return studentIDs, uniqueSBIDs, nil
}

func verifySubBatchesBelongToGroupTx(ctx context.Context, qtx *db.Queries, groupID uuid.UUID, uniqueSBIDs []uuid.UUID) error {
	if len(uniqueSBIDs) == 0 {
		return nil
	}
	sbRows, sbErr := qtx.ListAcademicSubBatchesByIDs(ctx, pgutil.UUIDSlice(uniqueSBIDs))
	if sbErr != nil {
		return fmt.Errorf("lookup sub-batches: %w", sbErr)
	}
	if len(sbRows) != len(uniqueSBIDs) {
		return notFoundError("One or more sub-batches were not found")
	}
	for _, sb := range sbRows {
		sbGroupID, gErr := pgutil.UUIDFromPG(sb.AcademicGroupID)
		if gErr != nil {
			return fmt.Errorf("decode sub-batch academic_group_id: %w", gErr)
		}
		if sbGroupID != groupID {
			return badRequestError(ErrCodeBadRequest, fmt.Sprintf("Sub-batch %q does not belong to this academic group", sb.Name))
		}
	}
	return nil
}

func lockSubBatchAssignmentStateTx(
	ctx context.Context,
	qtx *db.Queries,
	groupID uuid.UUID,
	studentIDs []uuid.UUID,
) (map[uuid.UUID]lockedParentMembership, map[uuid.UUID]lockedActiveSubBatch, error) {
	parentRows, lockErr := qtx.LockActiveGroupMembershipsForStudents(ctx, db.LockActiveGroupMembershipsForStudentsParams{
		AcademicGroupID: pgutil.UUID(groupID),
		StudentIds:      pgutil.UUIDSlice(studentIDs),
	})
	if lockErr != nil {
		return nil, nil, fmt.Errorf("lock active group memberships: %w", lockErr)
	}

	parentByStudent := make(map[uuid.UUID]lockedParentMembership, len(parentRows))
	parentPGIDs := make([]pgtype.UUID, 0, len(parentRows))
	for _, pr := range parentRows {
		mid, mErr := pgutil.UUIDFromPG(pr.ID)
		if mErr != nil {
			return nil, nil, fmt.Errorf("decode parent membership id: %w", mErr)
		}
		sid, sErr := pgutil.UUIDFromPG(pr.StudentID)
		if sErr != nil {
			return nil, nil, fmt.Errorf("decode parent student id: %w", sErr)
		}
		parentByStudent[sid] = lockedParentMembership{
			membershipID: mid,
			startedAt:    pr.StartedAt.Time.UTC(),
		}
		parentPGIDs = append(parentPGIDs, pr.ID)
	}

	activeSBByParent := make(map[uuid.UUID]lockedActiveSubBatch)
	if len(parentPGIDs) == 0 {
		return parentByStudent, activeSBByParent, nil
	}

	activeSBRows, sbLockErr := qtx.LockActiveSubBatchMembershipsByParentIDs(ctx, parentPGIDs)
	if sbLockErr != nil {
		return nil, nil, fmt.Errorf("lock active sub-batch memberships: %w", sbLockErr)
	}
	for _, ar := range activeSBRows {
		pid, pErr := pgutil.UUIDFromPG(ar.ParentMembershipID)
		if pErr != nil {
			return nil, nil, fmt.Errorf("decode active sub-batch parent_membership_id: %w", pErr)
		}
		sbid, bErr := pgutil.UUIDFromPG(ar.SubBatchID)
		if bErr != nil {
			return nil, nil, fmt.Errorf("decode active sub-batch sub_batch_id: %w", bErr)
		}
		activeSBByParent[pid] = lockedActiveSubBatch{
			id:         ar.ID,
			subBatchID: sbid,
			startedAt:  ar.StartedAt.Time.UTC(),
		}
	}
	return parentByStudent, activeSBByParent, nil
}

func applySubBatchAssignmentTx(
	ctx context.Context,
	qtx *db.Queries,
	groupID uuid.UUID,
	item SubBatchAssignmentItem,
	parent lockedParentMembership,
	activeSB lockedActiveSubBatch,
	hasActiveSB bool,
	effAt time.Time,
) (bool, error) {
	if effAt.Before(parent.startedAt) {
		return false, badRequestError(ErrCodeInvalidPlacementInterval, "effective_at cannot be before the parent placement started_at")
	}
	if !hasActiveSB && item.SubBatchID == nil {
		return false, nil
	}
	if hasActiveSB && item.SubBatchID != nil && activeSB.subBatchID == *item.SubBatchID {
		return false, nil
	}

	if hasActiveSB {
		if !effAt.After(activeSB.startedAt) {
			return false, badRequestError(ErrCodeInvalidPlacementInterval, "effective_at must be strictly after the active sub-batch membership started_at")
		}
		if _, closeErr := qtx.CloseSubBatchMembershipByID(ctx, db.CloseSubBatchMembershipByIDParams{
			ID:      activeSB.id,
			EndedAt: pgutil.Timestamptz(effAt),
		}); closeErr != nil {
			if isCheckViolation(closeErr) {
				return false, badRequestError(ErrCodeInvalidPlacementInterval, "effective_at must be strictly after the active sub-batch membership started_at")
			}
			return false, fmt.Errorf("close active sub-batch membership: %w", closeErr)
		}
	}

	if item.SubBatchID != nil {
		if _, insErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
			AcademicGroupID:    pgutil.UUID(groupID),
			SubBatchID:         pgutil.UUID(*item.SubBatchID),
			ParentMembershipID: pgutil.UUID(parent.membershipID),
			StudentID:          pgutil.UUID(item.StudentID),
			StartedAt:          pgutil.Timestamptz(effAt),
		}); insErr != nil {
			if isExclusionViolation(insErr) {
				return false, conflictError(ErrCodePlacementOverlap, "Sub-batch membership interval overlaps an existing sub-batch membership")
			}
			if isCheckViolation(insErr) {
				return false, badRequestError(ErrCodeInvalidPlacementInterval, "Invalid sub-batch membership interval")
			}
			return false, fmt.Errorf("create sub-batch membership: %w", insErr)
		}
	}
	return true, nil
}
