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

// CreateSpecialGroup creates a non-academic SpecialGroup with unique lower(name) and 8-char anchor_id.
func (s *Service) CreateSpecialGroup(ctx context.Context, input CreateSpecialGroupInput) (SpecialGroup, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return SpecialGroup{}, badRequestError(ErrCodeBadRequest, "Special group name is required")
	}
	desc := trimOptionalString(input.Description)
	effFrom := NormalizeDate(input.EffectiveFrom.In(s.loc))
	var effTo *time.Time
	if input.EffectiveTo != nil {
		d := NormalizeDate(input.EffectiveTo.In(s.loc))
		if d.Before(effFrom) {
			return SpecialGroup{}, badRequestError(ErrCodeInvalidDateRange, "effective_to must be on or after effective_from")
		}
		effTo = &d
	}

	var created SpecialGroup
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		for attempt := 0; attempt < 5; attempt++ {
			anchorID, genErr := GenerateAnchorID()
			if genErr != nil {
				return genErr
			}
			row, insErr := qtx.CreateSpecialGroup(ctx, db.CreateSpecialGroupParams{
				AnchorID:      anchorID,
				Name:          name,
				Description:   desc,
				EffectiveFrom: pgDate(effFrom),
				EffectiveTo:   pgOptionalDate(effTo),
				InstitutionTz: s.institutionTZ(),
			})
			if insErr != nil {
				if isUniqueViolation(insErr, "uq_special_groups_name_lower") {
					return conflictError(ErrCodeSpecialGroupAlreadyExists, "A special group with this name already exists")
				}
				if isUniqueViolation(insErr, "special_groups_anchor_id_key") {
					continue
				}
				return fmt.Errorf("create special group: %w", insErr)
			}
			mapped, mapErr := toSpecialGroup(row.ID, row.AnchorID, row.Name, row.Description, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
			if mapErr != nil {
				return mapErr
			}
			created = mapped
			return nil
		}
		return fmt.Errorf("failed to generate unique special group anchor_id")
	})
	if err != nil {
		return SpecialGroup{}, err
	}
	return created, nil
}

// ListSpecialGroups returns SpecialGroups filtered by lifecycle, search query, and role-scoped visibility.
func (s *Service) ListSpecialGroups(ctx context.Context, viewer auth.SessionPrincipal, lifecycle, query string) ([]SpecialGroup, error) {
	if !isValidLifecycleFilter(lifecycle) {
		return nil, badRequestError(ErrCodeBadRequest, "Invalid lifecycle filter")
	}
	var lifecycleArg *string
	if trimmed := strings.TrimSpace(lifecycle); trimmed != "" && trimmed != LifecycleAll {
		lifecycleArg = &trimmed
	}
	var searchArg *string
	if trimmed := strings.TrimSpace(query); trimmed != "" {
		pattern := escapeLikePattern(trimmed)
		searchArg = &pattern
	}

	rows, err := s.queries.ListSpecialGroups(ctx, db.ListSpecialGroupsParams{
		InstitutionTz: s.institutionTZ(),
		Lifecycle:     lifecycleArg,
		SearchLike:    searchArg,
		ViewerRole:    string(viewer.ActiveRole),
		ViewerID:      pgUUID(viewer.PersonID),
	})
	if err != nil {
		return nil, fmt.Errorf("list special groups: %w", err)
	}

	items := make([]SpecialGroup, 0, len(rows))
	for _, r := range rows {
		g, mapErr := toSpecialGroup(r.ID, r.AnchorID, r.Name, r.Description, r.EffectiveFrom, r.EffectiveTo, r.ClosedAt, r.LifecycleState, r.CreatedAt, r.UpdatedAt)
		if mapErr != nil {
			return nil, mapErr
		}
		items = append(items, g)
	}
	return items, nil
}

// GetSpecialGroupBySlug resolves a SpecialGroup by trailing 8-char anchor_id (or UUID fallback)
// and enforces role-scoped visibility (403 for unallocated FACULTY/GUEST_INSTRUCTOR or non-member STUDENT).
func (s *Service) GetSpecialGroupBySlug(ctx context.Context, viewer auth.SessionPrincipal, slug string) (SpecialGroupDetail, error) {
	group, err := s.resolveSpecialGroup(ctx, s.queries, slug)
	if err != nil {
		return SpecialGroupDetail{}, err
	}
	if err := ensureSpecialGroupVisible(ctx, s.queries, group.ID, viewer); err != nil {
		return SpecialGroupDetail{}, err
	}
	return s.loadSpecialGroupDetail(ctx, s.queries, group)
}

// UpdateSpecialGroup updates name, description, lifecycle dates, or close/reopen state of a SpecialGroup.
func (s *Service) UpdateSpecialGroup(ctx context.Context, slug string, input UpdateSpecialGroupInput) (SpecialGroup, error) {
	if input.EffectiveTo != nil && input.ClearEffectiveTo {
		return SpecialGroup{}, badRequestError(ErrCodeBadRequest, "effective_to and clear_effective_to are mutually exclusive")
	}
	if input.CloseNow && input.ClearClosedAt {
		return SpecialGroup{}, badRequestError(ErrCodeBadRequest, "close_now and clear_closed_at are mutually exclusive")
	}

	var updated SpecialGroup
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		existing, err := s.resolveSpecialGroup(ctx, qtx, slug)
		if err != nil {
			return err
		}
		locked, lockErr := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           []pgtype.UUID{pgUUID(existing.ID)},
		})
		if lockErr != nil {
			return fmt.Errorf("lock special group: %w", lockErr)
		}
		if len(locked) != 1 {
			return notFoundError("Special group not found")
		}

		name := existing.Name
		if input.Name != nil {
			trimmed := strings.TrimSpace(*input.Name)
			if trimmed == "" {
				return badRequestError(ErrCodeBadRequest, "Special group name cannot be empty")
			}
			name = trimmed
		}

		desc := existing.Description
		if input.ClearDescription {
			desc = nil
		} else if input.Description != nil {
			desc = trimOptionalString(input.Description)
		}

		effFrom := existing.EffectiveFrom
		if input.EffectiveFrom != nil {
			effFrom = NormalizeDate(input.EffectiveFrom.In(s.loc))
		}

		effTo := existing.EffectiveTo
		if input.ClearEffectiveTo {
			effTo = nil
		} else if input.EffectiveTo != nil {
			d := NormalizeDate(input.EffectiveTo.In(s.loc))
			effTo = &d
		}

		if effTo != nil && effTo.Before(effFrom) {
			return badRequestError(ErrCodeInvalidDateRange, "effective_to must be on or after effective_from")
		}
		if input.CloseNow && effTo != nil && effTo.After(s.businessToday()) {
			return badRequestError(ErrCodeInvalidDateRange, "effective_to cannot be in the future when close_now is true")
		}

		row, updErr := qtx.UpdateSpecialGroup(ctx, db.UpdateSpecialGroupParams{
			ID:            pgUUID(existing.ID),
			Name:          name,
			Description:   desc,
			EffectiveFrom: pgDate(effFrom),
			EffectiveTo:   pgOptionalDate(effTo),
			ClearClosedAt: input.ClearClosedAt,
			SetClosedAt:   input.CloseNow,
			InstitutionTz: s.institutionTZ(),
		})
		if updErr != nil {
			if isUniqueViolation(updErr, "uq_special_groups_name_lower") {
				return conflictError(ErrCodeSpecialGroupAlreadyExists, "A special group with this name already exists")
			}
			return fmt.Errorf("update special group: %w", updErr)
		}

		mapped, mapErr := toSpecialGroup(row.ID, row.AnchorID, row.Name, row.Description, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
		if mapErr != nil {
			return mapErr
		}
		updated = mapped
		return nil
	})
	if err != nil {
		return SpecialGroup{}, err
	}
	return updated, nil
}

// AddSpecialGroupMembers adds ACTIVE persons to a SpecialGroup idempotently.
func (s *Service) AddSpecialGroupMembers(ctx context.Context, slug string, personIDs []uuid.UUID) (SpecialGroupDetail, error) {
	uniqueIDs := deduplicateUUIDs(personIDs)
	if len(uniqueIDs) == 0 {
		return SpecialGroupDetail{}, badRequestError(ErrCodeBadRequest, "At least one person_id is required")
	}

	var detail SpecialGroupDetail
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		group, err := s.resolveSpecialGroup(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if _, lockErr := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           []pgtype.UUID{pgUUID(group.ID)},
		}); lockErr != nil {
			return fmt.Errorf("lock special group: %w", lockErr)
		}
		for _, pid := range uniqueIDs {
			if valErr := validateActivePerson(ctx, qtx, pid); valErr != nil {
				return valErr
			}
		}
		for _, pid := range uniqueIDs {
			if addErr := qtx.AddSpecialGroupMember(ctx, db.AddSpecialGroupMemberParams{
				SpecialGroupID: pgUUID(group.ID),
				PersonID:       pgUUID(pid),
			}); addErr != nil {
				return fmt.Errorf("add special group member %s: %w", pid, addErr)
			}
		}

		loaded, loadErr := s.loadSpecialGroupDetail(ctx, qtx, group)
		if loadErr != nil {
			return loadErr
		}
		detail = loaded
		return nil
	})
	if err != nil {
		return SpecialGroupDetail{}, err
	}
	return detail, nil
}

// RemoveSpecialGroupMember removes personID from the SpecialGroup immediately revoking access.
func (s *Service) RemoveSpecialGroupMember(ctx context.Context, slug string, personID uuid.UUID) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		group, err := s.resolveSpecialGroup(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if _, lockErr := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           []pgtype.UUID{pgUUID(group.ID)},
		}); lockErr != nil {
			return fmt.Errorf("lock special group: %w", lockErr)
		}
		if err := qtx.RemoveSpecialGroupMember(ctx, db.RemoveSpecialGroupMemberParams{
			SpecialGroupID: pgUUID(group.ID),
			PersonID:       pgUUID(personID),
		}); err != nil {
			return fmt.Errorf("remove special group member: %w", err)
		}
		return nil
	})
}

// AddSpecialGroupInstructors allocates ACTIVE FACULTY or GUEST_INSTRUCTOR persons to a SpecialGroup.
func (s *Service) AddSpecialGroupInstructors(ctx context.Context, slug string, instructorIDs []uuid.UUID) (SpecialGroupDetail, error) {
	uniqueIDs := deduplicateUUIDs(instructorIDs)
	if len(uniqueIDs) == 0 {
		return SpecialGroupDetail{}, badRequestError(ErrCodeBadRequest, "At least one instructor_id is required")
	}

	var detail SpecialGroupDetail
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		group, err := s.resolveSpecialGroup(ctx, qtx, slug)
		if err != nil {
			return err
		}
		for _, instID := range uniqueIDs {
			if valErr := validatePersonHasActiveRole(ctx, qtx, instID, auth.RoleFaculty, auth.RoleGuestInstructor); valErr != nil {
				return valErr
			}
		}
		for _, instID := range uniqueIDs {
			if upErr := qtx.UpsertSpecialGroupInstructorAllocation(ctx, db.UpsertSpecialGroupInstructorAllocationParams{
				SpecialGroupID: pgUUID(group.ID),
				InstructorID:   pgUUID(instID),
			}); upErr != nil {
				return fmt.Errorf("allocate special group instructor %s: %w", instID, upErr)
			}
		}

		loaded, loadErr := s.loadSpecialGroupDetail(ctx, qtx, group)
		if loadErr != nil {
			return loadErr
		}
		detail = loaded
		return nil
	})
	if err != nil {
		return SpecialGroupDetail{}, err
	}
	return detail, nil
}

// RevokeSpecialGroupInstructor revokes an instructor's active allocation on the SpecialGroup.
func (s *Service) RevokeSpecialGroupInstructor(ctx context.Context, slug string, instructorID uuid.UUID) error {
	group, err := s.resolveSpecialGroup(ctx, s.queries, slug)
	if err != nil {
		return err
	}
	if err := s.queries.RevokeSpecialGroupInstructorAllocation(ctx, db.RevokeSpecialGroupInstructorAllocationParams{
		SpecialGroupID: pgUUID(group.ID),
		InstructorID:   pgUUID(instructorID),
	}); err != nil {
		return fmt.Errorf("revoke special group instructor: %w", err)
	}
	return nil
}

func (s *Service) resolveSpecialGroup(ctx context.Context, q *db.Queries, slug string) (SpecialGroup, error) {
	if anchor, ok := ExtractTrailingAnchorID(slug); ok {
		row, err := q.GetSpecialGroupByAnchorID(ctx, db.GetSpecialGroupByAnchorIDParams{
			AnchorID:      anchor,
			InstitutionTz: s.institutionTZ(),
		})
		if err == nil {
			return toSpecialGroup(row.ID, row.AnchorID, row.Name, row.Description, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return SpecialGroup{}, fmt.Errorf("lookup special group by anchor: %w", err)
		}
	}

	if uid, parseErr := uuid.Parse(strings.TrimSpace(slug)); parseErr == nil {
		row, err := q.GetSpecialGroupByID(ctx, db.GetSpecialGroupByIDParams{
			ID:            pgUUID(uid),
			InstitutionTz: s.institutionTZ(),
		})
		if err == nil {
			return toSpecialGroup(row.ID, row.AnchorID, row.Name, row.Description, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return SpecialGroup{}, fmt.Errorf("lookup special group by id: %w", err)
		}
	}

	return SpecialGroup{}, notFoundError("Special group not found")
}

func ensureSpecialGroupVisible(ctx context.Context, q *db.Queries, groupID uuid.UUID, viewer auth.SessionPrincipal) error {
	switch viewer.ActiveRole {
	case auth.RoleAdmin, auth.RoleManagement:
		return nil
	case auth.RoleFaculty, auth.RoleGuestInstructor:
		ok, err := q.HasActiveSpecialInstructorAllocation(ctx, db.HasActiveSpecialInstructorAllocationParams{
			SpecialGroupID: pgUUID(groupID),
			InstructorID:   pgUUID(viewer.PersonID),
		})
		if err != nil {
			return fmt.Errorf("check special group instructor allocation: %w", err)
		}
		if !ok {
			return forbiddenError("Instructor is not allocated to this special group")
		}
		return nil
	case auth.RoleStudent:
		ok, err := q.HasActiveSpecialGroupMembership(ctx, db.HasActiveSpecialGroupMembershipParams{
			SpecialGroupID: pgUUID(groupID),
			PersonID:       pgUUID(viewer.PersonID),
		})
		if err != nil {
			return fmt.Errorf("check special group membership: %w", err)
		}
		if !ok {
			return forbiddenError("Person is not a member of this special group")
		}
		return nil
	default:
		return forbiddenError("Insufficient permissions")
	}
}

func (s *Service) loadSpecialGroupDetail(ctx context.Context, q *db.Queries, group SpecialGroup) (SpecialGroupDetail, error) {
	memRows, err := q.ListSpecialGroupMembers(ctx, pgUUID(group.ID))
	if err != nil {
		return SpecialGroupDetail{}, fmt.Errorf("list special group members: %w", err)
	}
	members := make([]SpecialGroupMember, 0, len(memRows))
	for _, r := range memRows {
		pid, idErr := uuidFromPG(r.PersonID)
		if idErr != nil {
			return SpecialGroupDetail{}, fmt.Errorf("decode member person id: %w", idErr)
		}
		members = append(members, SpecialGroupMember{
			PersonID:         pid,
			Name:             r.Name,
			Email:            r.Email,
			EnrollmentNumber: r.EnrollmentNumber,
			EmployeeID:       r.EmployeeID,
			JoinedAt:         r.JoinedAt.Time.UTC(),
		})
	}

	instRows, err := q.ListSpecialGroupInstructors(ctx, pgUUID(group.ID))
	if err != nil {
		return SpecialGroupDetail{}, fmt.Errorf("list special group instructors: %w", err)
	}
	instructors := make([]AllocatedInstructor, 0, len(instRows))
	for _, r := range instRows {
		id, idErr := uuidFromPG(r.ID)
		if idErr != nil {
			return SpecialGroupDetail{}, fmt.Errorf("decode instructor id: %w", idErr)
		}
		instructors = append(instructors, AllocatedInstructor{
			ID:          id,
			Name:        r.Name,
			Email:       r.Email,
			EmployeeID:  r.EmployeeID,
			AllocatedAt: r.AllocatedAt.Time.UTC(),
		})
	}

	return SpecialGroupDetail{
		SpecialGroup: group,
		Members:      members,
		Instructors:  instructors,
	}, nil
}

func toSpecialGroup(
	pgID pgtype.UUID,
	anchorID, name string,
	description *string,
	effFrom, effTo pgtype.Date,
	closedAt pgtype.Timestamptz,
	lifecycleState string,
	createdAt, updatedAt pgtype.Timestamptz,
) (SpecialGroup, error) {
	id, err := uuidFromPG(pgID)
	if err != nil {
		return SpecialGroup{}, fmt.Errorf("decode special group id: %w", err)
	}
	return SpecialGroup{
		ID:             id,
		AnchorID:       anchorID,
		Slug:           FormatSpecialGroupSlug(name, anchorID),
		Name:           name,
		Description:    description,
		EffectiveFrom:  NormalizeDate(effFrom.Time),
		EffectiveTo:    dateFromPG(effTo),
		ClosedAt:       optionalTimestamptzFromPG(closedAt),
		LifecycleState: lifecycleState,
		CreatedAt:      createdAt.Time.UTC(),
		UpdatedAt:      updatedAt.Time.UTC(),
	}, nil
}
