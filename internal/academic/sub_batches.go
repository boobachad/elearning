package academic

import (
	"context"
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
	sb, err := qtx.GetAcademicSubBatchByID(ctx, pgUUID(subBatchID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SubBatchRef{}, notFoundError("Sub-batch not found")
		}
		return SubBatchRef{}, fmt.Errorf("lookup academic sub-batch: %w", err)
	}
	sbGroupID, err := uuidFromPG(sb.AcademicGroupID)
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

// ListSubBatches lists intra-cohort sub-batches for an AcademicGroup visible to viewer.
func (s *Service) ListSubBatches(ctx context.Context, viewer auth.SessionPrincipal, slug string) ([]AcademicSubBatch, error) {
	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return nil, err
	}
	group, err := s.resolveAcademicGroup(ctx, s.queries, cfg.Levels, slug)
	if err != nil {
		return nil, err
	}
	if err := ensureAcademicGroupVisible(ctx, s.queries, group.ID, viewer); err != nil {
		return nil, err
	}

	rows, err := s.queries.ListAcademicSubBatchesByGroupID(ctx, pgUUID(group.ID))
	if err != nil {
		return nil, fmt.Errorf("list academic sub-batches: %w", err)
	}
	out := make([]AcademicSubBatch, 0, len(rows))
	for _, r := range rows {
		id, err := uuidFromPG(r.ID)
		if err != nil {
			return nil, fmt.Errorf("decode sub-batch id: %w", err)
		}
		gid, err := uuidFromPG(r.AcademicGroupID)
		if err != nil {
			return nil, fmt.Errorf("decode sub-batch academic_group_id: %w", err)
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
	return out, nil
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
			Ids:           []pgtype.UUID{pgUUID(group.ID)},
		})
		if lockErr != nil {
			return fmt.Errorf("lock academic group: %w", lockErr)
		}
		if len(locked) != 1 {
			return notFoundError("Academic group not found")
		}

		for attempt := 0; attempt < 5; attempt++ {
			anchorID, genErr := GenerateAnchorID()
			if genErr != nil {
				return genErr
			}
			row, insErr := qtx.CreateAcademicSubBatch(ctx, db.CreateAcademicSubBatchParams{
				AcademicGroupID: pgUUID(group.ID),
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
			id, idErr := uuidFromPG(row.ID)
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
		ID:              pgUUID(subBatchID),
		AcademicGroupID: pgUUID(group.ID),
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

// AssignSubBatchMemberships atomically assigns, switches, or clears sub-batch memberships for active group members.
func (s *Service) AssignSubBatchMemberships(ctx context.Context, slug string, assignments []SubBatchAssignmentItem, effectiveAt *time.Time) (AssignSubBatchMembershipsResult, error) {
	if len(assignments) == 0 {
		return AssignSubBatchMembershipsResult{}, badRequestError(ErrCodeBadRequest, "assignments must contain at least one item")
	}

	studentIDs := make([]uuid.UUID, 0, len(assignments))
	seenStudents := make(map[uuid.UUID]struct{}, len(assignments))
	uniqueSBIDs := make([]uuid.UUID, 0)
	seenSBIDs := make(map[uuid.UUID]struct{})

	for _, item := range assignments {
		if item.StudentID == uuid.Nil {
			return AssignSubBatchMembershipsResult{}, badRequestError(ErrCodeBadRequest, "student_id must be a valid UUID")
		}
		if _, dup := seenStudents[item.StudentID]; dup {
			return AssignSubBatchMembershipsResult{}, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Duplicate student_id %s in assignments", item.StudentID))
		}
		seenStudents[item.StudentID] = struct{}{}
		studentIDs = append(studentIDs, item.StudentID)

		if item.SubBatchID != nil {
			if *item.SubBatchID == uuid.Nil {
				return AssignSubBatchMembershipsResult{}, badRequestError(ErrCodeBadRequest, "sub_batch_id must be a valid UUID")
			}
			if _, seen := seenSBIDs[*item.SubBatchID]; !seen {
				seenSBIDs[*item.SubBatchID] = struct{}{}
				uniqueSBIDs = append(uniqueSBIDs, *item.SubBatchID)
			}
		}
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

		if len(uniqueSBIDs) > 0 {
			sbRows, sbErr := qtx.ListAcademicSubBatchesByIDs(ctx, pgUUIDSlice(uniqueSBIDs))
			if sbErr != nil {
				return fmt.Errorf("lookup sub-batches: %w", sbErr)
			}
			if len(sbRows) != len(uniqueSBIDs) {
				return notFoundError("One or more sub-batches were not found")
			}
			for _, sb := range sbRows {
				sbGroupID, gErr := uuidFromPG(sb.AcademicGroupID)
				if gErr != nil {
					return fmt.Errorf("decode sub-batch academic_group_id: %w", gErr)
				}
				if sbGroupID != group.ID {
					return badRequestError(ErrCodeBadRequest, fmt.Sprintf("Sub-batch %q does not belong to this academic group", sb.Name))
				}
			}
		}

		parentRows, lockErr := qtx.LockActiveGroupMembershipsForStudents(ctx, db.LockActiveGroupMembershipsForStudentsParams{
			AcademicGroupID: pgUUID(group.ID),
			StudentIds:      pgUUIDSlice(studentIDs),
		})
		if lockErr != nil {
			return fmt.Errorf("lock active group memberships: %w", lockErr)
		}

		type lockedParent struct {
			membershipID uuid.UUID
			startedAt    time.Time
		}
		parentByStudent := make(map[uuid.UUID]lockedParent, len(parentRows))
		parentPGIDs := make([]pgtype.UUID, 0, len(parentRows))
		for _, pr := range parentRows {
			mid, mErr := uuidFromPG(pr.ID)
			if mErr != nil {
				return fmt.Errorf("decode parent membership id: %w", mErr)
			}
			sid, sErr := uuidFromPG(pr.StudentID)
			if sErr != nil {
				return fmt.Errorf("decode parent student id: %w", sErr)
			}
			parentByStudent[sid] = lockedParent{
				membershipID: mid,
				startedAt:    pr.StartedAt.Time.UTC(),
			}
			parentPGIDs = append(parentPGIDs, pr.ID)
		}

		type lockedActiveSB struct {
			id         pgtype.UUID
			subBatchID uuid.UUID
			startedAt  time.Time
		}
		activeSBByParent := make(map[uuid.UUID]lockedActiveSB)
		if len(parentPGIDs) > 0 {
			activeSBRows, sbLockErr := qtx.LockActiveSubBatchMembershipsByParentIDs(ctx, parentPGIDs)
			if sbLockErr != nil {
				return fmt.Errorf("lock active sub-batch memberships: %w", sbLockErr)
			}
			for _, ar := range activeSBRows {
				pid, pErr := uuidFromPG(ar.ParentMembershipID)
				if pErr != nil {
					return fmt.Errorf("decode active sub-batch parent_membership_id: %w", pErr)
				}
				sbid, bErr := uuidFromPG(ar.SubBatchID)
				if bErr != nil {
					return fmt.Errorf("decode active sub-batch sub_batch_id: %w", bErr)
				}
				activeSBByParent[pid] = lockedActiveSB{
					id:         ar.ID,
					subBatchID: sbid,
					startedAt:  ar.StartedAt.Time.UTC(),
				}
			}
		}

		for _, item := range assignments {
			parent, ok := parentByStudent[item.StudentID]
			if !ok {
				return conflictError(ErrCodeNoActivePlacement, "Student does not have an active placement in this academic group")
			}
			if effAt.Before(parent.startedAt) {
				return badRequestError(ErrCodeInvalidPlacementInterval, "effective_at cannot be before the parent placement started_at")
			}

			activeSB, hasActiveSB := activeSBByParent[parent.membershipID]
			if !hasActiveSB && item.SubBatchID == nil {
				result.SkippedCount++
				continue
			}
			if hasActiveSB && item.SubBatchID != nil && activeSB.subBatchID == *item.SubBatchID {
				result.SkippedCount++
				continue
			}

			if hasActiveSB {
				if !effAt.After(activeSB.startedAt) {
					return badRequestError(ErrCodeInvalidPlacementInterval, "effective_at must be strictly after the active sub-batch membership started_at")
				}
				if _, closeErr := qtx.CloseSubBatchMembershipByID(ctx, db.CloseSubBatchMembershipByIDParams{
					ID:      activeSB.id,
					EndedAt: pgTimestamptz(effAt),
				}); closeErr != nil {
					if isCheckViolation(closeErr) {
						return badRequestError(ErrCodeInvalidPlacementInterval, "effective_at must be strictly after the active sub-batch membership started_at")
					}
					return fmt.Errorf("close active sub-batch membership: %w", closeErr)
				}
			}

			if item.SubBatchID != nil {
				if _, insErr := qtx.CreateSubBatchMembership(ctx, db.CreateSubBatchMembershipParams{
					AcademicGroupID:    pgUUID(group.ID),
					SubBatchID:         pgUUID(*item.SubBatchID),
					ParentMembershipID: pgUUID(parent.membershipID),
					StudentID:          pgUUID(item.StudentID),
					StartedAt:          pgTimestamptz(effAt),
				}); insErr != nil {
					if isExclusionViolation(insErr) {
						return conflictError(ErrCodePlacementOverlap, "Sub-batch membership interval overlaps an existing sub-batch membership")
					}
					if isCheckViolation(insErr) {
						return badRequestError(ErrCodeInvalidPlacementInterval, "Invalid sub-batch membership interval")
					}
					return fmt.Errorf("create sub-batch membership: %w", insErr)
				}
			}
			result.UpdatedCount++
		}
		return nil
	})
	if err != nil {
		return AssignSubBatchMembershipsResult{}, err
	}
	return result, nil
}
