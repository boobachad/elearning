package academic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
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
	effFrom := NormalizeDate(input.EffectiveFrom)
	var effTo *time.Time
	if input.EffectiveTo != nil {
		d := NormalizeDate(*input.EffectiveTo)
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
		refRow, refErr := qtx.GetSpecialGroupByID(ctx, db.GetSpecialGroupByIDParams{
			ID:            pgUUID(existing.ID),
			InstitutionTz: s.institutionTZ(),
		})
		if refErr != nil {
			if errors.Is(refErr, pgx.ErrNoRows) {
				return notFoundError("Special group not found")
			}
			return fmt.Errorf("reload special group: %w", refErr)
		}
		existing, err = toSpecialGroup(refRow.ID, refRow.AnchorID, refRow.Name, refRow.Description, refRow.EffectiveFrom, refRow.EffectiveTo, refRow.ClosedAt, refRow.LifecycleState, refRow.CreatedAt, refRow.UpdatedAt)
		if err != nil {
			return err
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
			effFrom = NormalizeDate(*input.EffectiveFrom)
		}

		effTo := existing.EffectiveTo
		if input.ClearEffectiveTo {
			effTo = nil
		} else if input.EffectiveTo != nil {
			d := NormalizeDate(*input.EffectiveTo)
			effTo = &d
		}

		if effTo != nil && effTo.Before(effFrom) {
			return badRequestError(ErrCodeInvalidDateRange, "effective_to must be on or after effective_from")
		}
		if input.CloseNow && input.EffectiveTo != nil && effTo != nil && effTo.After(s.businessToday()) {
			return badRequestError(ErrCodeBadRequest, "effective_to cannot be in the future when close_now is true")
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
		locked, lockErr := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           []pgtype.UUID{pgUUID(group.ID)},
		})
		if lockErr != nil {
			return fmt.Errorf("lock special group: %w", lockErr)
		}
		if len(locked) != 1 {
			return notFoundError("Special group not found")
		}
		if locked[0].LifecycleState == LifecycleClosed {
			return badRequestError(ErrCodeGroupNotOpen, "Cannot add members to a closed special group")
		}
		refRow, refErr := qtx.GetSpecialGroupByID(ctx, db.GetSpecialGroupByIDParams{
			ID:            pgUUID(group.ID),
			InstitutionTz: s.institutionTZ(),
		})
		if refErr != nil {
			if errors.Is(refErr, pgx.ErrNoRows) {
				return notFoundError("Special group not found")
			}
			return fmt.Errorf("reload special group: %w", refErr)
		}
		group, err = toSpecialGroup(refRow.ID, refRow.AnchorID, refRow.Name, refRow.Description, refRow.EffectiveFrom, refRow.EffectiveTo, refRow.ClosedAt, refRow.LifecycleState, refRow.CreatedAt, refRow.UpdatedAt)
		if err != nil {
			return err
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
		locked, lockErr := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           []pgtype.UUID{pgUUID(group.ID)},
		})
		if lockErr != nil {
			return fmt.Errorf("lock special group: %w", lockErr)
		}
		if len(locked) != 1 {
			return notFoundError("Special group not found")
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

const maxSpecialGroupOverhaulOps = 5000

type specialGroupPersonPair struct {
	groupID  uuid.UUID
	personID uuid.UUID
}

type specialGroupOverhaulPlan struct {
	preview        SpecialGroupRosterOverhaulPreview
	groupsSorted   []SpecialGroup
	currentMembers map[uuid.UUID]map[uuid.UUID]struct{}
	addPairs       []SpecialGroupRosterMemberOp
	removePairs    []SpecialGroupRosterMemberOp
	appliedAdds    int
	appliedRemoves int
	appliedMoves   int
}

// PreviewSpecialGroupRosterOverhaul computes a deterministic diff preview and accumulated row errors
// across multi-group delta operations or declarative target-roster snapshots without mutating state.
func (s *Service) PreviewSpecialGroupRosterOverhaul(ctx context.Context, input SpecialGroupRosterOverhaulInput) (SpecialGroupRosterOverhaulPreview, error) {
	touchedGroupIDs, isTargetMode, err := validateSpecialGroupOverhaulInput(input)
	if err != nil {
		return SpecialGroupRosterOverhaulPreview{}, err
	}

	var plan specialGroupOverhaulPlan
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		built, buildErr := s.buildSpecialGroupOverhaulPlan(ctx, qtx, touchedGroupIDs, input, isTargetMode, false)
		if buildErr != nil {
			return buildErr
		}
		plan = built
		return nil
	})
	if err != nil {
		return SpecialGroupRosterOverhaulPreview{}, err
	}
	return plan.preview, nil
}

// ApplySpecialGroupRosterOverhaul atomically applies a SpecialGroup roster overhaul under sorted FOR UPDATE locks,
// enforcing expected_revision and rejecting batches with accumulated row_errors.
func (s *Service) ApplySpecialGroupRosterOverhaul(ctx context.Context, input SpecialGroupRosterOverhaulInput) (SpecialGroupRosterOverhaulApplyResult, error) {
	if strings.TrimSpace(input.ExpectedRevision) == "" {
		return SpecialGroupRosterOverhaulApplyResult{}, badRequestError(ErrCodeBadRequest, "expected_revision is required")
	}
	touchedGroupIDs, isTargetMode, err := validateSpecialGroupOverhaulInput(input)
	if err != nil {
		return SpecialGroupRosterOverhaulApplyResult{}, err
	}

	var result SpecialGroupRosterOverhaulApplyResult
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		plan, buildErr := s.buildSpecialGroupOverhaulPlan(ctx, qtx, touchedGroupIDs, input, isTargetMode, true)
		if buildErr != nil {
			return buildErr
		}
		if len(plan.preview.RowErrors) > 0 {
			errVal := badRequestError(ErrCodeBadRequest, "Roster overhaul validation failed")
			errVal.RowErrors = plan.preview.RowErrors
			return errVal
		}

		addPersonSet := make(map[uuid.UUID]struct{}, len(plan.addPairs))
		for _, pair := range plan.addPairs {
			addPersonSet[pair.PersonID] = struct{}{}
		}
		if len(addPersonSet) > 0 {
			targetPersonIDs := sortedUUIDKeys(addPersonSet)
			lockedPersons, lockErr := qtx.LockActivePersonsByIDs(ctx, pgUUIDSlice(targetPersonIDs))
			if lockErr != nil {
				return fmt.Errorf("lock active target persons: %w", lockErr)
			}
			if len(lockedPersons) != len(targetPersonIDs) {
				return badRequestError(ErrCodePersonDeactivated, "One or more target persons are deactivated or missing")
			}
		}

		if len(plan.removePairs) > 0 {
			rmSGIDs := make([]pgtype.UUID, len(plan.removePairs))
			rmPIDs := make([]pgtype.UUID, len(plan.removePairs))
			for i, pair := range plan.removePairs {
				rmSGIDs[i] = pgUUID(pair.SpecialGroupID)
				rmPIDs[i] = pgUUID(pair.PersonID)
			}
			if rmErr := qtx.RemoveSpecialGroupMembersBatch(ctx, db.RemoveSpecialGroupMembersBatchParams{
				SpecialGroupIds: rmSGIDs,
				PersonIds:       rmPIDs,
			}); rmErr != nil {
				return fmt.Errorf("remove special group members batch: %w", rmErr)
			}
		}

		if len(plan.addPairs) > 0 {
			addSGIDs := make([]pgtype.UUID, len(plan.addPairs))
			addPIDs := make([]pgtype.UUID, len(plan.addPairs))
			for i, pair := range plan.addPairs {
				addSGIDs[i] = pgUUID(pair.SpecialGroupID)
				addPIDs[i] = pgUUID(pair.PersonID)
			}
			if addErr := qtx.AddSpecialGroupMembersBatch(ctx, db.AddSpecialGroupMembersBatchParams{
				SpecialGroupIds: addSGIDs,
				PersonIds:       addPIDs,
			}); addErr != nil {
				return fmt.Errorf("add special group members batch: %w", addErr)
			}
		}

		for _, pair := range plan.removePairs {
			delete(plan.currentMembers[pair.SpecialGroupID], pair.PersonID)
		}
		for _, pair := range plan.addPairs {
			if plan.currentMembers[pair.SpecialGroupID] == nil {
				plan.currentMembers[pair.SpecialGroupID] = make(map[uuid.UUID]struct{})
			}
			plan.currentMembers[pair.SpecialGroupID][pair.PersonID] = struct{}{}
		}
		newMembersSorted := make(map[uuid.UUID][]uuid.UUID, len(plan.groupsSorted))
		for _, g := range plan.groupsSorted {
			newMembersSorted[g.ID] = sortedUUIDKeys(plan.currentMembers[g.ID])
		}

		result = SpecialGroupRosterOverhaulApplyResult{
			Revision:       computeSpecialGroupRevision(plan.groupsSorted, newMembersSorted),
			AppliedAdds:    plan.appliedAdds,
			AppliedRemoves: plan.appliedRemoves,
			AppliedMoves:   plan.appliedMoves,
		}
		return nil
	})
	if err != nil {
		return SpecialGroupRosterOverhaulApplyResult{}, err
	}
	return result, nil
}

func validateSpecialGroupOverhaulInput(input SpecialGroupRosterOverhaulInput) ([]uuid.UUID, bool, error) {
	hasDelta := len(input.Adds) > 0 || len(input.Removes) > 0 || len(input.Moves) > 0
	hasTargets := len(input.TargetRosters) > 0
	if !hasDelta && !hasTargets {
		return nil, false, badRequestError(ErrCodeBadRequest, "At least one operation or target roster is required")
	}
	if hasDelta && hasTargets {
		return nil, false, badRequestError(ErrCodeBadRequest, "Cannot mix target_rosters with adds, removes, or moves")
	}

	groupSet := make(map[uuid.UUID]struct{})
	if hasTargets {
		if len(input.TargetRosters) > maxSpecialGroupOverhaulOps {
			return nil, true, badRequestError(ErrCodeBadRequest, "Overhaul request exceeds maximum of 5000 target rosters")
		}
		totalEntries := 0
		for _, tr := range input.TargetRosters {
			if tr.SpecialGroupID == uuid.Nil {
				return nil, true, badRequestError(ErrCodeBadRequest, "Invalid special_group_id in target_rosters")
			}
			if _, dup := groupSet[tr.SpecialGroupID]; dup {
				return nil, true, badRequestError(ErrCodeBadRequest, "Duplicate special_group_id in target_rosters")
			}
			groupSet[tr.SpecialGroupID] = struct{}{}
			totalEntries += len(tr.Identifiers)
			if totalEntries > maxSpecialGroupOverhaulOps {
				return nil, true, badRequestError(ErrCodeBadRequest, "Overhaul request exceeds maximum of 5000 entries")
			}
		}
		return sortedUUIDKeys(groupSet), true, nil
	}

	totalOps := len(input.Adds) + len(input.Removes) + len(input.Moves)
	if totalOps > maxSpecialGroupOverhaulOps {
		return nil, false, badRequestError(ErrCodeBadRequest, "Overhaul request exceeds maximum of 5000 operations")
	}

	seenPairs := make(map[specialGroupPersonPair]struct{}, totalOps*2)
	registerPair := func(gid, pid uuid.UUID) error {
		if gid == uuid.Nil || pid == uuid.Nil {
			return badRequestError(ErrCodeBadRequest, "Invalid UUID in roster overhaul operation")
		}
		key := specialGroupPersonPair{groupID: gid, personID: pid}
		if _, dup := seenPairs[key]; dup {
			return badRequestError(ErrCodeBadRequest, "Duplicate or contradictory operation for person and special group")
		}
		seenPairs[key] = struct{}{}
		groupSet[gid] = struct{}{}
		return nil
	}

	for _, op := range input.Adds {
		if err := registerPair(op.SpecialGroupID, op.PersonID); err != nil {
			return nil, false, err
		}
	}
	for _, op := range input.Removes {
		if err := registerPair(op.SpecialGroupID, op.PersonID); err != nil {
			return nil, false, err
		}
	}
	for _, op := range input.Moves {
		if op.FromSpecialGroupID == op.ToSpecialGroupID {
			return nil, false, badRequestError(ErrCodeBadRequest, "Move source and target special group cannot be the same")
		}
		if err := registerPair(op.FromSpecialGroupID, op.PersonID); err != nil {
			return nil, false, err
		}
		if err := registerPair(op.ToSpecialGroupID, op.PersonID); err != nil {
			return nil, false, err
		}
	}

	return sortedUUIDKeys(groupSet), false, nil
}

func (s *Service) buildSpecialGroupOverhaulPlan(
	ctx context.Context,
	qtx *db.Queries,
	touchedGroupIDs []uuid.UUID,
	input SpecialGroupRosterOverhaulInput,
	isTargetMode bool,
	lockGroups bool,
) (specialGroupOverhaulPlan, error) {
	pgGroupIDs := pgUUIDSlice(touchedGroupIDs)
	if lockGroups {
		locked, lockErr := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           pgGroupIDs,
		})
		if lockErr != nil {
			return specialGroupOverhaulPlan{}, fmt.Errorf("lock special groups: %w", lockErr)
		}
		if len(locked) != len(touchedGroupIDs) {
			return specialGroupOverhaulPlan{}, notFoundError("Special group not found")
		}
	}

	groupRows, err := qtx.GetSpecialGroupsByIDs(ctx, db.GetSpecialGroupsByIDsParams{
		InstitutionTz: s.institutionTZ(),
		Ids:           pgGroupIDs,
	})
	if err != nil {
		return specialGroupOverhaulPlan{}, fmt.Errorf("load special groups: %w", err)
	}
	if len(groupRows) != len(touchedGroupIDs) {
		return specialGroupOverhaulPlan{}, notFoundError("Special group not found")
	}

	groupByID := make(map[uuid.UUID]SpecialGroup, len(groupRows))
	groupsSortedByID := make([]SpecialGroup, 0, len(groupRows))
	for _, r := range groupRows {
		g, mapErr := toSpecialGroup(r.ID, r.AnchorID, r.Name, r.Description, r.EffectiveFrom, r.EffectiveTo, r.ClosedAt, r.LifecycleState, r.CreatedAt, r.UpdatedAt)
		if mapErr != nil {
			return specialGroupOverhaulPlan{}, mapErr
		}
		groupByID[g.ID] = g
		groupsSortedByID = append(groupsSortedByID, g)
	}
	sort.Slice(groupsSortedByID, func(i, j int) bool {
		return groupsSortedByID[i].ID.String() < groupsSortedByID[j].ID.String()
	})

	memberRows, err := qtx.ListSpecialGroupMembersByGroupIDs(ctx, pgGroupIDs)
	if err != nil {
		return specialGroupOverhaulPlan{}, fmt.Errorf("list special group members: %w", err)
	}
	currentMembers := make(map[uuid.UUID]map[uuid.UUID]struct{}, len(touchedGroupIDs))
	sortedMembers := make(map[uuid.UUID][]uuid.UUID, len(touchedGroupIDs))
	for _, gid := range touchedGroupIDs {
		currentMembers[gid] = make(map[uuid.UUID]struct{})
	}
	for _, mr := range memberRows {
		gid, gErr := uuidFromPG(mr.SpecialGroupID)
		if gErr != nil {
			return specialGroupOverhaulPlan{}, fmt.Errorf("decode special group id: %w", gErr)
		}
		pid, pErr := uuidFromPG(mr.PersonID)
		if pErr != nil {
			return specialGroupOverhaulPlan{}, fmt.Errorf("decode member person id: %w", pErr)
		}
		currentMembers[gid][pid] = struct{}{}
		sortedMembers[gid] = append(sortedMembers[gid], pid)
	}
	for _, gid := range touchedGroupIDs {
		sort.Slice(sortedMembers[gid], func(i, j int) bool {
			return sortedMembers[gid][i].String() < sortedMembers[gid][j].String()
		})
	}

	revision := computeSpecialGroupRevision(groupsSortedByID, sortedMembers)
	if lockGroups && input.ExpectedRevision != revision {
		return specialGroupOverhaulPlan{}, conflictError(ErrCodeRevisionConflict, "Special group roster changed concurrently; refresh preview and retry")
	}

	diffByGroup := make(map[uuid.UUID]*SpecialGroupRosterGroupDiff, len(touchedGroupIDs))
	for _, g := range groupsSortedByID {
		diffByGroup[g.ID] = &SpecialGroupRosterGroupDiff{
			SpecialGroupID: g.ID,
			Name:           g.Name,
			AnchorID:       g.AnchorID,
		}
	}

	var (
		rowErrors      []SpecialGroupRosterRowError
		addPairs       []SpecialGroupRosterMemberOp
		removePairs    []SpecialGroupRosterMemberOp
		appliedAdds    int
		appliedRemoves int
		appliedMoves   int
	)

	if isTargetMode {
		var targetErr error
		rowErrors, addPairs, removePairs, appliedAdds, appliedRemoves, appliedMoves, targetErr = s.planTargetRosters(
			ctx, qtx, touchedGroupIDs, groupByID, currentMembers, input.TargetRosters, diffByGroup,
		)
		if targetErr != nil {
			return specialGroupOverhaulPlan{}, targetErr
		}
	} else {
		var deltaErr error
		rowErrors, addPairs, removePairs, appliedAdds, appliedRemoves, appliedMoves, deltaErr = s.planDeltaOperations(
			ctx, qtx, touchedGroupIDs, groupByID, currentMembers, input, diffByGroup,
		)
		if deltaErr != nil {
			return specialGroupOverhaulPlan{}, deltaErr
		}
	}

	diffs := make([]SpecialGroupRosterGroupDiff, 0, len(diffByGroup))
	for _, d := range diffByGroup {
		d.FinalCount = d.Unchanged + d.Added + d.MovedIn
		diffs = append(diffs, *d)
	}
	sort.Slice(diffs, func(i, j int) bool {
		li, lj := strings.ToLower(diffs[i].Name), strings.ToLower(diffs[j].Name)
		if li != lj {
			return li < lj
		}
		return diffs[i].SpecialGroupID.String() < diffs[j].SpecialGroupID.String()
	})

	return specialGroupOverhaulPlan{
		preview: SpecialGroupRosterOverhaulPreview{
			Revision:  revision,
			Groups:    diffs,
			RowErrors: rowErrors,
		},
		groupsSorted:   groupsSortedByID,
		currentMembers: currentMembers,
		addPairs:       addPairs,
		removePairs:    removePairs,
		appliedAdds:    appliedAdds,
		appliedRemoves: appliedRemoves,
		appliedMoves:   appliedMoves,
	}, nil
}

func (s *Service) planDeltaOperations(
	ctx context.Context,
	qtx *db.Queries,
	touchedGroupIDs []uuid.UUID,
	groupByID map[uuid.UUID]SpecialGroup,
	currentMembers map[uuid.UUID]map[uuid.UUID]struct{},
	input SpecialGroupRosterOverhaulInput,
	diffByGroup map[uuid.UUID]*SpecialGroupRosterGroupDiff,
) ([]SpecialGroupRosterRowError, []SpecialGroupRosterMemberOp, []SpecialGroupRosterMemberOp, int, int, int, error) {
	for _, gid := range touchedGroupIDs {
		diffByGroup[gid].Unchanged = len(currentMembers[gid])
	}

	personSet := make(map[uuid.UUID]struct{})
	for _, op := range input.Adds {
		personSet[op.PersonID] = struct{}{}
	}
	for _, op := range input.Removes {
		personSet[op.PersonID] = struct{}{}
	}
	for _, op := range input.Moves {
		personSet[op.PersonID] = struct{}{}
	}

	personStatus := make(map[uuid.UUID]string, len(personSet))
	if len(personSet) > 0 {
		rows, err := qtx.GetPersonsStatusByIDs(ctx, pgUUIDSlice(sortedUUIDKeys(personSet)))
		if err != nil {
			return nil, nil, nil, 0, 0, 0, fmt.Errorf("load person statuses: %w", err)
		}
		for _, r := range rows {
			pid, idErr := uuidFromPG(r.ID)
			if idErr != nil {
				return nil, nil, nil, 0, 0, 0, fmt.Errorf("decode person id: %w", idErr)
			}
			personStatus[pid] = r.AccountStatus
		}
	}

	rowErrors := make([]SpecialGroupRosterRowError, 0)
	addPairs := make([]SpecialGroupRosterMemberOp, 0, len(input.Adds)+len(input.Moves))
	removePairs := make([]SpecialGroupRosterMemberOp, 0, len(input.Removes)+len(input.Moves))
	appliedAdds, appliedRemoves, appliedMoves := 0, 0, 0

	for i, op := range input.Adds {
		rowIdx := i
		gid := op.SpecialGroupID
		ident := op.PersonID.String()
		status, exists := personStatus[op.PersonID]
		if !exists {
			rowErrors = append(rowErrors, SpecialGroupRosterRowError{
				SpecialGroupID: &gid,
				Identifier:     &ident,
				RowIndex:       &rowIdx,
				ErrorCode:      ErrCodeNotFound,
				ErrorMessage:   "Person not found",
			})
			continue
		}
		hadErr := false
		if status != "ACTIVE" {
			rowErrors = append(rowErrors, SpecialGroupRosterRowError{
				SpecialGroupID: &gid,
				Identifier:     &ident,
				RowIndex:       &rowIdx,
				ErrorCode:      ErrCodePersonDeactivated,
				ErrorMessage:   "Person account is deactivated",
			})
			hadErr = true
		}
		if groupByID[gid].LifecycleState == LifecycleClosed {
			rowErrors = append(rowErrors, SpecialGroupRosterRowError{
				SpecialGroupID: &gid,
				Identifier:     &ident,
				RowIndex:       &rowIdx,
				ErrorCode:      ErrCodeGroupNotOpen,
				ErrorMessage:   "Cannot add members to a closed special group",
			})
			hadErr = true
		}
		if hadErr {
			continue
		}
		if _, already := currentMembers[gid][op.PersonID]; already {
			continue
		}
		diffByGroup[gid].Added++
		addPairs = append(addPairs, op)
		appliedAdds++
	}

	for i, op := range input.Removes {
		rowIdx := i
		gid := op.SpecialGroupID
		ident := op.PersonID.String()
		if _, exists := personStatus[op.PersonID]; !exists {
			rowErrors = append(rowErrors, SpecialGroupRosterRowError{
				SpecialGroupID: &gid,
				Identifier:     &ident,
				RowIndex:       &rowIdx,
				ErrorCode:      ErrCodeNotFound,
				ErrorMessage:   "Person not found",
			})
			continue
		}
		if _, present := currentMembers[gid][op.PersonID]; !present {
			continue
		}
		diffByGroup[gid].Removed++
		diffByGroup[gid].Unchanged--
		removePairs = append(removePairs, op)
		appliedRemoves++
	}

	for i, op := range input.Moves {
		rowIdx := i
		toGID := op.ToSpecialGroupID
		ident := op.PersonID.String()
		status, exists := personStatus[op.PersonID]
		if !exists {
			rowErrors = append(rowErrors, SpecialGroupRosterRowError{
				SpecialGroupID: &toGID,
				Identifier:     &ident,
				RowIndex:       &rowIdx,
				ErrorCode:      ErrCodeNotFound,
				ErrorMessage:   "Person not found",
			})
			continue
		}
		if _, inFrom := currentMembers[op.FromSpecialGroupID][op.PersonID]; !inFrom {
			return nil, nil, nil, 0, 0, 0, badRequestError(ErrCodeBadRequest, "Person is not a member of source special group")
		}
		if _, inTo := currentMembers[toGID][op.PersonID]; inTo {
			return nil, nil, nil, 0, 0, 0, badRequestError(ErrCodeBadRequest, "Person is already a member of target special group")
		}
		hadErr := false
		if status != "ACTIVE" {
			rowErrors = append(rowErrors, SpecialGroupRosterRowError{
				SpecialGroupID: &toGID,
				Identifier:     &ident,
				RowIndex:       &rowIdx,
				ErrorCode:      ErrCodePersonDeactivated,
				ErrorMessage:   "Person account is deactivated",
			})
			hadErr = true
		}
		if groupByID[toGID].LifecycleState == LifecycleClosed {
			rowErrors = append(rowErrors, SpecialGroupRosterRowError{
				SpecialGroupID: &toGID,
				Identifier:     &ident,
				RowIndex:       &rowIdx,
				ErrorCode:      ErrCodeGroupNotOpen,
				ErrorMessage:   "Cannot move members into a closed special group",
			})
			hadErr = true
		}
		if hadErr {
			continue
		}
		diffByGroup[op.FromSpecialGroupID].MovedOut++
		diffByGroup[op.FromSpecialGroupID].Unchanged--
		diffByGroup[toGID].MovedIn++
		removePairs = append(removePairs, SpecialGroupRosterMemberOp{SpecialGroupID: op.FromSpecialGroupID, PersonID: op.PersonID})
		addPairs = append(addPairs, SpecialGroupRosterMemberOp{SpecialGroupID: toGID, PersonID: op.PersonID})
		appliedMoves++
	}

	return rowErrors, addPairs, removePairs, appliedAdds, appliedRemoves, appliedMoves, nil
}

type resolvedSpecialGroupPerson struct {
	id     uuid.UUID
	status string
}

func (s *Service) planTargetRosters(
	ctx context.Context,
	qtx *db.Queries,
	touchedGroupIDs []uuid.UUID,
	groupByID map[uuid.UUID]SpecialGroup,
	currentMembers map[uuid.UUID]map[uuid.UUID]struct{},
	targetRosters []SpecialGroupTargetRosterInput,
	diffByGroup map[uuid.UUID]*SpecialGroupRosterGroupDiff,
) ([]SpecialGroupRosterRowError, []SpecialGroupRosterMemberOp, []SpecialGroupRosterMemberOp, int, int, int, error) {
	identSet := make(map[string]struct{})
	for _, tr := range targetRosters {
		for _, raw := range tr.Identifiers {
			if trimmed := strings.TrimSpace(raw); trimmed != "" {
				identSet[strings.ToLower(trimmed)] = struct{}{}
			}
		}
	}

	byEmail := make(map[string]resolvedSpecialGroupPerson)
	byEnrollment := make(map[string]resolvedSpecialGroupPerson)
	byEmployeeID := make(map[string]resolvedSpecialGroupPerson)
	if len(identSet) > 0 {
		identList := make([]string, 0, len(identSet))
		for k := range identSet {
			identList = append(identList, k)
		}
		sort.Strings(identList)
		rows, err := qtx.ResolvePersonsByIdentifiersLower(ctx, identList)
		if err != nil {
			return nil, nil, nil, 0, 0, 0, fmt.Errorf("resolve target roster identifiers: %w", err)
		}
		for _, r := range rows {
			pid, idErr := uuidFromPG(r.ID)
			if idErr != nil {
				return nil, nil, nil, 0, 0, 0, fmt.Errorf("decode resolved person id: %w", idErr)
			}
			rp := resolvedSpecialGroupPerson{id: pid, status: r.AccountStatus}
			byEmail[strings.ToLower(strings.TrimSpace(r.Email))] = rp
			if r.EnrollmentNumber != nil && strings.TrimSpace(*r.EnrollmentNumber) != "" {
				byEnrollment[strings.ToLower(strings.TrimSpace(*r.EnrollmentNumber))] = rp
			}
			if r.EmployeeID != nil && strings.TrimSpace(*r.EmployeeID) != "" {
				byEmployeeID[strings.ToLower(strings.TrimSpace(*r.EmployeeID))] = rp
			}
		}
	}

	rowErrors := make([]SpecialGroupRosterRowError, 0)
	validTarget := make(map[uuid.UUID]map[uuid.UUID]struct{}, len(touchedGroupIDs))
	allPersonSet := make(map[uuid.UUID]struct{})
	for _, gid := range touchedGroupIDs {
		validTarget[gid] = make(map[uuid.UUID]struct{})
		for pid := range currentMembers[gid] {
			allPersonSet[pid] = struct{}{}
		}
	}

	for _, tr := range targetRosters {
		gid := tr.SpecialGroupID
		group := groupByID[gid]
		seenInGroup := make(map[uuid.UUID]struct{}, len(tr.Identifiers))

		for idx, raw := range tr.Identifiers {
			rowIdx := idx
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				empty := raw
				rowErrors = append(rowErrors, SpecialGroupRosterRowError{
					SpecialGroupID: &gid,
					Identifier:     &empty,
					RowIndex:       &rowIdx,
					ErrorCode:      ErrCodeBadRequest,
					ErrorMessage:   "Identifier cannot be blank",
				})
				continue
			}

			lower := strings.ToLower(trimmed)
			matches := make(map[uuid.UUID]resolvedSpecialGroupPerson, 3)
			if rp, ok := byEmail[lower]; ok {
				matches[rp.id] = rp
			}
			if rp, ok := byEnrollment[lower]; ok {
				matches[rp.id] = rp
			}
			if rp, ok := byEmployeeID[lower]; ok {
				matches[rp.id] = rp
			}
			if len(matches) == 0 {
				rowErrors = append(rowErrors, SpecialGroupRosterRowError{
					SpecialGroupID: &gid,
					Identifier:     &trimmed,
					RowIndex:       &rowIdx,
					ErrorCode:      ErrCodeNotFound,
					ErrorMessage:   "Person not found for identifier",
				})
				continue
			}
			if len(matches) > 1 {
				rowErrors = append(rowErrors, SpecialGroupRosterRowError{
					SpecialGroupID: &gid,
					Identifier:     &trimmed,
					RowIndex:       &rowIdx,
					ErrorCode:      ErrCodeBadRequest,
					ErrorMessage:   "Identifier matches multiple persons",
				})
				continue
			}

			var rp resolvedSpecialGroupPerson
			for _, candidate := range matches {
				rp = candidate
			}
			if _, dup := seenInGroup[rp.id]; dup {
				rowErrors = append(rowErrors, SpecialGroupRosterRowError{
					SpecialGroupID: &gid,
					Identifier:     &trimmed,
					RowIndex:       &rowIdx,
					ErrorCode:      ErrCodeBadRequest,
					ErrorMessage:   "Duplicate person in target roster",
				})
				continue
			}
			seenInGroup[rp.id] = struct{}{}

			if _, alreadyMember := currentMembers[gid][rp.id]; alreadyMember {
				validTarget[gid][rp.id] = struct{}{}
				allPersonSet[rp.id] = struct{}{}
				continue
			}

			hadErr := false
			if rp.status != "ACTIVE" {
				rowErrors = append(rowErrors, SpecialGroupRosterRowError{
					SpecialGroupID: &gid,
					Identifier:     &trimmed,
					RowIndex:       &rowIdx,
					ErrorCode:      ErrCodePersonDeactivated,
					ErrorMessage:   "Person account is deactivated",
				})
				hadErr = true
			}
			if group.LifecycleState == LifecycleClosed {
				rowErrors = append(rowErrors, SpecialGroupRosterRowError{
					SpecialGroupID: &gid,
					Identifier:     &trimmed,
					RowIndex:       &rowIdx,
					ErrorCode:      ErrCodeGroupNotOpen,
					ErrorMessage:   "Cannot add members to a closed special group",
				})
				hadErr = true
			}
			if !hadErr {
				validTarget[gid][rp.id] = struct{}{}
				allPersonSet[rp.id] = struct{}{}
			}
		}
	}

	addPairs := make([]SpecialGroupRosterMemberOp, 0)
	removePairs := make([]SpecialGroupRosterMemberOp, 0)
	appliedAdds, appliedRemoves, appliedMoves := 0, 0, 0

	for _, pid := range sortedUUIDKeys(allPersonSet) {
		var removedFrom []uuid.UUID
		var addedTo []uuid.UUID
		for _, gid := range touchedGroupIDs {
			_, inCurrent := currentMembers[gid][pid]
			_, inTarget := validTarget[gid][pid]
			switch {
			case inCurrent && inTarget:
				diffByGroup[gid].Unchanged++
			case inCurrent && !inTarget:
				removedFrom = append(removedFrom, gid)
			case !inCurrent && inTarget:
				addedTo = append(addedTo, gid)
			}
		}

		moveCount := min(len(removedFrom), len(addedTo))
		for i := 0; i < moveCount; i++ {
			fromG := removedFrom[i]
			toG := addedTo[i]
			diffByGroup[fromG].MovedOut++
			diffByGroup[toG].MovedIn++
			removePairs = append(removePairs, SpecialGroupRosterMemberOp{SpecialGroupID: fromG, PersonID: pid})
			addPairs = append(addPairs, SpecialGroupRosterMemberOp{SpecialGroupID: toG, PersonID: pid})
			appliedMoves++
		}
		for i := moveCount; i < len(removedFrom); i++ {
			fromG := removedFrom[i]
			diffByGroup[fromG].Removed++
			removePairs = append(removePairs, SpecialGroupRosterMemberOp{SpecialGroupID: fromG, PersonID: pid})
			appliedRemoves++
		}
		for i := moveCount; i < len(addedTo); i++ {
			toG := addedTo[i]
			diffByGroup[toG].Added++
			addPairs = append(addPairs, SpecialGroupRosterMemberOp{SpecialGroupID: toG, PersonID: pid})
			appliedAdds++
		}
	}

	return rowErrors, addPairs, removePairs, appliedAdds, appliedRemoves, appliedMoves, nil
}

func computeSpecialGroupRevision(groupsSortedByID []SpecialGroup, membersByGroup map[uuid.UUID][]uuid.UUID) string {
	var sb strings.Builder
	for _, g := range groupsSortedByID {
		effTo := ""
		if g.EffectiveTo != nil {
			effTo = g.EffectiveTo.Format("2006-01-02")
		}
		closedAt := ""
		if g.ClosedAt != nil {
			closedAt = g.ClosedAt.UTC().Format(time.RFC3339Nano)
		}
		sb.WriteString("G:")
		sb.WriteString(g.ID.String())
		sb.WriteByte('|')
		sb.WriteString(g.EffectiveFrom.Format("2006-01-02"))
		sb.WriteByte('|')
		sb.WriteString(effTo)
		sb.WriteByte('|')
		sb.WriteString(closedAt)
		sb.WriteByte('\n')
		for _, pid := range membersByGroup[g.ID] {
			sb.WriteString("M:")
			sb.WriteString(pid.String())
			sb.WriteByte('\n')
		}
	}
	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}

func sortedUUIDKeys(m map[uuid.UUID]struct{}) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].String() < out[j].String()
	})
	return out
}
