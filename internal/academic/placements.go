package academic

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
		members = append(members, RosterMember{
			MembershipID:     memID,
			StudentID:        stuID,
			Name:             r.Name,
			Email:            r.Email,
			EnrollmentNumber: r.EnrollmentNumber,
			StartedAt:        r.StartedAt.Time.UTC(),
			EndedAt:          optionalTimestamptzFromPG(r.EndedAt),
			IsActive:         r.IsActive,
		})
	}
	return AcademicGroupRoster{
		Group:   group,
		Members: members,
	}, nil
}

// CreateInitialPlacement places an ACTIVE STUDENT into an OPEN AcademicGroup starting at startedAt.
func (s *Service) CreateInitialPlacement(ctx context.Context, studentID, groupID uuid.UUID, startedAt time.Time) (StudentPlacement, error) {
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}

	var placement StudentPlacement
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if valErr := validatePersonHasActiveRole(ctx, qtx, studentID, auth.RoleStudent); valErr != nil {
			return valErr
		}
		if grpErr := ensureTargetGroupOpen(ctx, qtx, groupID); grpErr != nil {
			return grpErr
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

// TransitionPlacement (Progression) atomically closes the student's active membership at effectiveAt
// and opens a new membership in targetGroupID starting at effectiveAt.
func (s *Service) TransitionPlacement(ctx context.Context, studentID, targetGroupID uuid.UUID, effectiveAt time.Time) (StudentPlacement, error) {
	if effectiveAt.IsZero() {
		return StudentPlacement{}, badRequestError(ErrCodeBadRequest, "effective_at is required")
	}

	var placement StudentPlacement
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if valErr := validatePersonHasActiveRole(ctx, qtx, studentID, auth.RoleStudent); valErr != nil {
			return valErr
		}
		if grpErr := ensureTargetGroupOpen(ctx, qtx, targetGroupID); grpErr != nil {
			return grpErr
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

// CorrectionPlacement updates academic_group_id in-place on the student's active membership,
// preserving the original started_at timestamp.
func (s *Service) CorrectionPlacement(ctx context.Context, studentID, targetGroupID uuid.UUID) (StudentPlacement, error) {
	var placement StudentPlacement
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if valErr := validatePersonHasActiveRole(ctx, qtx, studentID, auth.RoleStudent); valErr != nil {
			return valErr
		}
		if grpErr := ensureTargetGroupOpen(ctx, qtx, targetGroupID); grpErr != nil {
			return grpErr
		}

		active, err := qtx.GetActiveStudentMembershipForUpdate(ctx, pgUUID(studentID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return conflictError(ErrCodeNoActivePlacement, "Student does not have an active academic group placement")
			}
			return fmt.Errorf("lock active placement: %w", err)
		}

		row, updErr := qtx.CorrectStudentMembershipGroup(ctx, db.CorrectStudentMembershipGroupParams{
			ID:              active.ID,
			AcademicGroupID: pgUUID(targetGroupID),
		})
		if updErr != nil {
			return fmt.Errorf("correct student placement: %w", updErr)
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

func ensureTargetGroupOpen(ctx context.Context, q *db.Queries, groupID uuid.UUID) error {
	grp, err := q.GetAcademicGroupByID(ctx, pgUUID(groupID))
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
