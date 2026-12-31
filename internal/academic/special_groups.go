package academic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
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
		for range 5 {
			anchorID, genErr := slugutil.GenerateAnchorID()
			if genErr != nil {
				return genErr
			}
			row, insErr := qtx.CreateSpecialGroup(ctx, db.CreateSpecialGroupParams{
				AnchorID:      anchorID,
				Name:          name,
				Description:   desc,
				EffectiveFrom: pgutil.Date(effFrom),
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
		return errors.New("failed to generate unique special group anchor_id")
	})
	if err != nil {
		return SpecialGroup{}, err
	}
	return created, nil
}

// ListSpecialGroups returns SpecialGroups filtered by lifecycle, search query, pagination, and role-scoped visibility.
func (s *Service) ListSpecialGroups(ctx context.Context, viewer auth.SessionPrincipal, filter ListSpecialGroupsFilter) (ListSpecialGroupsResult, error) {
	if !isValidLifecycleFilter(filter.Lifecycle) {
		return ListSpecialGroupsResult{}, badRequestError(ErrCodeBadRequest, "Invalid lifecycle filter")
	}
	if filter.Limit != nil && (*filter.Limit < 1 || *filter.Limit > 500) {
		return ListSpecialGroupsResult{}, badRequestError(ErrCodeBadRequest, "limit must be between 1 and 500")
	}
	if filter.Offset < 0 || filter.Offset > math.MaxInt32 {
		return ListSpecialGroupsResult{}, badRequestError(ErrCodeBadRequest, "offset must be between 0 and 2147483647")
	}
	var lifecycleArg *string
	if trimmed := strings.TrimSpace(filter.Lifecycle); trimmed != "" && trimmed != LifecycleAll {
		lifecycleArg = &trimmed
	}
	var searchArg *string
	if trimmed := strings.TrimSpace(filter.Query); trimmed != "" {
		pattern := escapeLikePattern(trimmed)
		searchArg = &pattern
	}
	var pageLimit *int32
	if filter.Limit != nil {
		lim := *filter.Limit
		if lim < 1 || lim > 500 {
			return ListSpecialGroupsResult{}, badRequestError(ErrCodeBadRequest, "limit must be between 1 and 500")
		}
		v := int32(lim)
		pageLimit = &v
	}
	var pageOffset *int32
	if filter.Offset > 0 {
		v := int32(filter.Offset)
		pageOffset = &v
	}

	rows, err := s.queries.ListSpecialGroups(ctx, db.ListSpecialGroupsParams{
		InstitutionTz: s.institutionTZ(),
		Lifecycle:     lifecycleArg,
		SearchLike:    searchArg,
		ViewerRole:    string(viewer.ActiveRole),
		ViewerID:      pgutil.UUID(viewer.PersonID),
		PageLimit:     pageLimit,
		PageOffset:    pageOffset,
	})
	if err != nil {
		return ListSpecialGroupsResult{}, fmt.Errorf("list special groups: %w", err)
	}

	totalCount, err := s.queries.CountSpecialGroups(ctx, db.CountSpecialGroupsParams{
		InstitutionTz: s.institutionTZ(),
		Lifecycle:     lifecycleArg,
		SearchLike:    searchArg,
		ViewerRole:    string(viewer.ActiveRole),
		ViewerID:      pgutil.UUID(viewer.PersonID),
	})
	if err != nil {
		return ListSpecialGroupsResult{}, fmt.Errorf("count special groups: %w", err)
	}

	items := make([]SpecialGroup, 0, len(rows))
	for _, r := range rows {
		g, mapErr := toSpecialGroup(r.ID, r.AnchorID, r.Name, r.Description, r.EffectiveFrom, r.EffectiveTo, r.ClosedAt, r.LifecycleState, r.CreatedAt, r.UpdatedAt)
		if mapErr != nil {
			return ListSpecialGroupsResult{}, mapErr
		}
		items = append(items, g)
	}
	return ListSpecialGroupsResult{
		Items:      items,
		TotalCount: int(totalCount),
	}, nil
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
	return s.loadSpecialGroupDetail(ctx, s.queries, group, viewer.ActiveRole != auth.RoleStudent)
}

func (s *Service) lockAndReloadSpecialGroupTx(ctx context.Context, qtx *db.Queries, slug string) (SpecialGroup, error) {
	existing, err := s.resolveSpecialGroup(ctx, qtx, slug)
	if err != nil {
		return SpecialGroup{}, err
	}
	locked, lockErr := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
		InstitutionTz: s.institutionTZ(),
		Ids:           []pgtype.UUID{pgutil.UUID(existing.ID)},
	})
	if lockErr != nil {
		return SpecialGroup{}, fmt.Errorf("lock special group: %w", lockErr)
	}
	if len(locked) != 1 {
		return SpecialGroup{}, notFoundError("Special group not found")
	}
	refRow, refErr := qtx.GetSpecialGroupByID(ctx, db.GetSpecialGroupByIDParams{
		ID:            pgutil.UUID(existing.ID),
		InstitutionTz: s.institutionTZ(),
	})
	if refErr != nil {
		if errors.Is(refErr, pgx.ErrNoRows) {
			return SpecialGroup{}, notFoundError("Special group not found")
		}
		return SpecialGroup{}, fmt.Errorf("reload special group: %w", refErr)
	}
	return toSpecialGroup(refRow.ID, refRow.AnchorID, refRow.Name, refRow.Description, refRow.EffectiveFrom, refRow.EffectiveTo, refRow.ClosedAt, refRow.LifecycleState, refRow.CreatedAt, refRow.UpdatedAt)
}

func resolveSpecialGroupUpdateFields(existing SpecialGroup, input UpdateSpecialGroupInput, today time.Time) (string, *string, time.Time, *time.Time, error) {
	name := existing.Name
	if input.Name != nil {
		trimmed := strings.TrimSpace(*input.Name)
		if trimmed == "" {
			return "", nil, time.Time{}, nil, badRequestError(ErrCodeBadRequest, "Special group name cannot be empty")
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
		return "", nil, time.Time{}, nil, badRequestError(ErrCodeInvalidDateRange, "effective_to must be on or after effective_from")
	}
	if input.CloseNow && input.EffectiveTo != nil && effTo != nil && effTo.After(today) {
		return "", nil, time.Time{}, nil, badRequestError(ErrCodeBadRequest, "effective_to cannot be in the future when close_now is true")
	}
	return name, desc, effFrom, effTo, nil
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

		existing, err := s.lockAndReloadSpecialGroupTx(ctx, qtx, slug)
		if err != nil {
			return err
		}
		name, desc, effFrom, effTo, fieldErr := resolveSpecialGroupUpdateFields(existing, input, s.businessToday())
		if fieldErr != nil {
			return fieldErr
		}

		row, updErr := qtx.UpdateSpecialGroup(ctx, db.UpdateSpecialGroupParams{
			ID:            pgutil.UUID(existing.ID),
			Name:          name,
			Description:   desc,
			EffectiveFrom: pgutil.Date(effFrom),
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

		group, err := s.lockAndReloadSpecialGroupTx(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if group.LifecycleState == LifecycleClosed {
			return badRequestError(ErrCodeGroupNotOpen, "Cannot add members to a closed special group")
		}

		rows, listErr := qtx.ListPersonsWithRolesByIDs(ctx, pgutil.UUIDSlice(uniqueIDs))
		if listErr != nil {
			return fmt.Errorf("validate special group members: %w", listErr)
		}
		if len(rows) != len(uniqueIDs) {
			return notFoundError("Person not found")
		}
		for _, row := range rows {
			if row.AccountStatus != "ACTIVE" {
				return conflictError(ErrCodePersonDeactivated, "Cannot assign a deactivated person")
			}
		}
		if _, lockErr := qtx.LockActivePersonsByIDs(ctx, pgutil.UUIDSlice(uniqueIDs)); lockErr != nil {
			return fmt.Errorf("lock special group members: %w", lockErr)
		}
		groupIDs := make([]pgtype.UUID, len(uniqueIDs))
		for i := range groupIDs {
			groupIDs[i] = pgutil.UUID(group.ID)
		}
		if addErr := qtx.AddSpecialGroupMembersBatch(ctx, db.AddSpecialGroupMembersBatchParams{
			SpecialGroupIds: groupIDs,
			PersonIds:       pgutil.UUIDSlice(uniqueIDs),
		}); addErr != nil {
			return fmt.Errorf("add special group members batch: %w", addErr)
		}

		loaded, loadErr := s.loadSpecialGroupDetail(ctx, qtx, group, true)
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
			Ids:           []pgtype.UUID{pgutil.UUID(group.ID)},
		})
		if lockErr != nil {
			return fmt.Errorf("lock special group: %w", lockErr)
		}
		if len(locked) != 1 {
			return notFoundError("Special group not found")
		}
		if err := qtx.RemoveSpecialGroupMember(ctx, db.RemoveSpecialGroupMemberParams{
			SpecialGroupID: pgutil.UUID(group.ID),
			PersonID:       pgutil.UUID(personID),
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
		locked, lockErr := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{InstitutionTz: s.institutionTZ(), Ids: []pgtype.UUID{pgutil.UUID(group.ID)}})
		if lockErr != nil {
			return fmt.Errorf("lock special group %s: %w", group.ID, lockErr)
		}
		if len(locked) != 1 {
			return notFoundError("Special group not found")
		}
		if locked[0].LifecycleState == LifecycleClosed {
			return badRequestError(ErrCodeGroupNotOpen, "Cannot allocate instructors to a closed special group")
		}
		if valErr := validatePersonsHaveActiveRole(ctx, qtx, uniqueIDs, auth.RoleFaculty, auth.RoleGuestInstructor); valErr != nil {
			return valErr
		}
		if upErr := qtx.UpsertSpecialGroupInstructorAllocationsBatch(ctx, db.UpsertSpecialGroupInstructorAllocationsBatchParams{
			SpecialGroupID: pgutil.UUID(group.ID),
			InstructorIds:  pgutil.UUIDSlice(uniqueIDs),
		}); upErr != nil {
			return fmt.Errorf("allocate special group instructors: %w", upErr)
		}

		loaded, loadErr := s.loadSpecialGroupDetail(ctx, qtx, group, true)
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
		SpecialGroupID: pgutil.UUID(group.ID),
		InstructorID:   pgutil.UUID(instructorID),
	}); err != nil {
		return fmt.Errorf("revoke special group instructor: %w", err)
	}
	return nil
}

func (s *Service) resolveSpecialGroup(ctx context.Context, q *db.Queries, slug string) (SpecialGroup, error) {
	if anchor, ok := slugutil.ExtractTrailingAnchorID(slug); ok {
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
			ID:            pgutil.UUID(uid),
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
			SpecialGroupID: pgutil.UUID(groupID),
			InstructorID:   pgutil.UUID(viewer.PersonID),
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
			SpecialGroupID: pgutil.UUID(groupID),
			PersonID:       pgutil.UUID(viewer.PersonID),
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

func (s *Service) loadSpecialGroupDetail(ctx context.Context, q *db.Queries, group SpecialGroup, includeMembers bool) (SpecialGroupDetail, error) {
	members := make([]SpecialGroupMember, 0)
	if includeMembers {
		memRows, err := q.ListSpecialGroupMembers(ctx, pgutil.UUID(group.ID))
		if err != nil {
			return SpecialGroupDetail{}, fmt.Errorf("list special group members: %w", err)
		}
		members = make([]SpecialGroupMember, 0, len(memRows))
		for _, r := range memRows {
			pid, idErr := pgutil.UUIDFromPG(r.PersonID)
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
	}

	instRows, err := q.ListSpecialGroupInstructors(ctx, pgutil.UUID(group.ID))
	if err != nil {
		return SpecialGroupDetail{}, fmt.Errorf("list special group instructors: %w", err)
	}
	instructors := make([]AllocatedInstructor, 0, len(instRows))
	for _, r := range instRows {
		id, idErr := pgutil.UUIDFromPG(r.ID)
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
	id, err := pgutil.UUIDFromPG(pgID)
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
			return &RosterValidationError{
				Err:       badRequestError(ErrCodeBadRequest, "Roster overhaul validation failed"),
				RowErrors: plan.preview.RowErrors,
			}
		}

		if batchErr := applyOverhaulMemberBatchesTx(ctx, qtx, plan.addPairs, plan.removePairs); batchErr != nil {
			return batchErr
		}

		result = SpecialGroupRosterOverhaulApplyResult{
			Revision:       computePostOverhaulRevision(plan),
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

func applyOverhaulMemberBatchesTx(
	ctx context.Context,
	qtx *db.Queries,
	addPairs []SpecialGroupRosterMemberOp,
	removePairs []SpecialGroupRosterMemberOp,
) error {
	addPersonSet := make(map[uuid.UUID]struct{}, len(addPairs))
	for _, pair := range addPairs {
		addPersonSet[pair.PersonID] = struct{}{}
	}
	if len(addPersonSet) > 0 {
		targetPersonIDs := sortedUUIDKeys(addPersonSet)
		lockedPersons, lockErr := qtx.LockActivePersonsByIDs(ctx, pgutil.UUIDSlice(targetPersonIDs))
		if lockErr != nil {
			return fmt.Errorf("lock active target persons: %w", lockErr)
		}
		if len(lockedPersons) != len(targetPersonIDs) {
			return badRequestError(ErrCodePersonDeactivated, "One or more target persons are deactivated or missing")
		}
	}

	if len(removePairs) > 0 {
		rmSGIDs, rmPIDs := splitMemberOpPGIDs(removePairs)
		if rmErr := qtx.RemoveSpecialGroupMembersBatch(ctx, db.RemoveSpecialGroupMembersBatchParams{
			SpecialGroupIds: rmSGIDs,
			PersonIds:       rmPIDs,
		}); rmErr != nil {
			return fmt.Errorf("remove special group members batch: %w", rmErr)
		}
	}

	if len(addPairs) > 0 {
		addSGIDs, addPIDs := splitMemberOpPGIDs(addPairs)
		if addErr := qtx.AddSpecialGroupMembersBatch(ctx, db.AddSpecialGroupMembersBatchParams{
			SpecialGroupIds: addSGIDs,
			PersonIds:       addPIDs,
		}); addErr != nil {
			return fmt.Errorf("add special group members batch: %w", addErr)
		}
	}
	return nil
}

func splitMemberOpPGIDs(pairs []SpecialGroupRosterMemberOp) ([]pgtype.UUID, []pgtype.UUID) {
	sgIDs := make([]pgtype.UUID, len(pairs))
	pIDs := make([]pgtype.UUID, len(pairs))
	for i, pair := range pairs {
		sgIDs[i] = pgutil.UUID(pair.SpecialGroupID)
		pIDs[i] = pgutil.UUID(pair.PersonID)
	}
	return sgIDs, pIDs
}

func computePostOverhaulRevision(plan specialGroupOverhaulPlan) string {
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
	return computeSpecialGroupRevision(plan.groupsSorted, newMembersSorted)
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
	if hasTargets {
		ids, err := validateTargetRostersInput(input.TargetRosters)
		return ids, true, err
	}
	ids, err := validateDeltaOverhaulInput(input)
	return ids, false, err
}

func validateTargetRostersInput(targetRosters []SpecialGroupTargetRosterInput) ([]uuid.UUID, error) {
	if len(targetRosters) > maxSpecialGroupOverhaulOps {
		return nil, badRequestError(ErrCodeBadRequest, "Overhaul request exceeds maximum of 5000 target rosters")
	}
	groupSet := make(map[uuid.UUID]struct{}, len(targetRosters))
	totalEntries := 0
	for _, tr := range targetRosters {
		if tr.SpecialGroupID == uuid.Nil {
			return nil, badRequestError(ErrCodeBadRequest, "Invalid special_group_id in target_rosters")
		}
		if _, dup := groupSet[tr.SpecialGroupID]; dup {
			return nil, badRequestError(ErrCodeBadRequest, "Duplicate special_group_id in target_rosters")
		}
		groupSet[tr.SpecialGroupID] = struct{}{}
		totalEntries += len(tr.Identifiers)
		if totalEntries > maxSpecialGroupOverhaulOps {
			return nil, badRequestError(ErrCodeBadRequest, "Overhaul request exceeds maximum of 5000 entries")
		}
	}
	return sortedUUIDKeys(groupSet), nil
}

func validateDeltaOverhaulInput(input SpecialGroupRosterOverhaulInput) ([]uuid.UUID, error) {
	totalOps := len(input.Adds) + len(input.Removes) + len(input.Moves)
	if totalOps > maxSpecialGroupOverhaulOps {
		return nil, badRequestError(ErrCodeBadRequest, "Overhaul request exceeds maximum of 5000 operations")
	}

	groupSet := make(map[uuid.UUID]struct{})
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
			return nil, err
		}
	}
	for _, op := range input.Removes {
		if err := registerPair(op.SpecialGroupID, op.PersonID); err != nil {
			return nil, err
		}
	}
	for _, op := range input.Moves {
		if op.FromSpecialGroupID == op.ToSpecialGroupID {
			return nil, badRequestError(ErrCodeBadRequest, "Move source and target special group cannot be the same")
		}
		if err := registerPair(op.FromSpecialGroupID, op.PersonID); err != nil {
			return nil, err
		}
		if err := registerPair(op.ToSpecialGroupID, op.PersonID); err != nil {
			return nil, err
		}
	}
	return sortedUUIDKeys(groupSet), nil
}

func (s *Service) buildSpecialGroupOverhaulPlan(
	ctx context.Context,
	qtx *db.Queries,
	touchedGroupIDs []uuid.UUID,
	input SpecialGroupRosterOverhaulInput,
	isTargetMode bool,
	lockGroups bool,
) (specialGroupOverhaulPlan, error) {
	pgGroupIDs := pgutil.UUIDSlice(touchedGroupIDs)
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

	currentMembers, sortedMembers, err := loadOverhaulGroupMembersTx(ctx, qtx, touchedGroupIDs, pgGroupIDs)
	if err != nil {
		return specialGroupOverhaulPlan{}, err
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

func loadOverhaulGroupMembersTx(
	ctx context.Context,
	qtx *db.Queries,
	touchedGroupIDs []uuid.UUID,
	pgGroupIDs []pgtype.UUID,
) (map[uuid.UUID]map[uuid.UUID]struct{}, map[uuid.UUID][]uuid.UUID, error) {
	memberRows, err := qtx.ListSpecialGroupMembersByGroupIDs(ctx, pgGroupIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("list special group members: %w", err)
	}
	currentMembers := make(map[uuid.UUID]map[uuid.UUID]struct{}, len(touchedGroupIDs))
	sortedMembers := make(map[uuid.UUID][]uuid.UUID, len(touchedGroupIDs))
	for _, gid := range touchedGroupIDs {
		currentMembers[gid] = make(map[uuid.UUID]struct{})
	}
	for _, mr := range memberRows {
		gid, gErr := pgutil.UUIDFromPG(mr.SpecialGroupID)
		if gErr != nil {
			return nil, nil, fmt.Errorf("decode special group id: %w", gErr)
		}
		pid, pErr := pgutil.UUIDFromPG(mr.PersonID)
		if pErr != nil {
			return nil, nil, fmt.Errorf("decode member person id: %w", pErr)
		}
		currentMembers[gid][pid] = struct{}{}
		sortedMembers[gid] = append(sortedMembers[gid], pid)
	}
	for _, gid := range touchedGroupIDs {
		sort.Slice(sortedMembers[gid], func(i, j int) bool {
			return sortedMembers[gid][i].String() < sortedMembers[gid][j].String()
		})
	}
	return currentMembers, sortedMembers, nil
}

func rosterRowError(gid uuid.UUID, ident string, rowIdx int, code, msg string) SpecialGroupRosterRowError {
	return SpecialGroupRosterRowError{
		SpecialGroupID: &gid,
		Identifier:     &ident,
		RowIndex:       &rowIdx,
		ErrorCode:      code,
		ErrorMessage:   msg,
	}
}

type overhaulDiffAcc struct {
	rowErrors      []SpecialGroupRosterRowError
	addPairs       []SpecialGroupRosterMemberOp
	removePairs    []SpecialGroupRosterMemberOp
	appliedAdds    int
	appliedRemoves int
	appliedMoves   int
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

	personStatus, err := loadDeltaPersonStatusesTx(ctx, qtx, input)
	if err != nil {
		return nil, nil, nil, 0, 0, 0, err
	}

	acc := overhaulDiffAcc{
		rowErrors:   make([]SpecialGroupRosterRowError, 0),
		addPairs:    make([]SpecialGroupRosterMemberOp, 0, len(input.Adds)+len(input.Moves)),
		removePairs: make([]SpecialGroupRosterMemberOp, 0, len(input.Removes)+len(input.Moves)),
	}
	applyDeltaAdds(&acc, input.Adds, personStatus, groupByID, currentMembers, diffByGroup)
	applyDeltaRemoves(&acc, input.Removes, personStatus, currentMembers, diffByGroup)
	if err := applyDeltaMoves(&acc, input.Moves, personStatus, groupByID, currentMembers, diffByGroup); err != nil {
		return nil, nil, nil, 0, 0, 0, err
	}
	return acc.rowErrors, acc.addPairs, acc.removePairs, acc.appliedAdds, acc.appliedRemoves, acc.appliedMoves, nil
}

func loadDeltaPersonStatusesTx(ctx context.Context, qtx *db.Queries, input SpecialGroupRosterOverhaulInput) (map[uuid.UUID]string, error) {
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
	if len(personSet) == 0 {
		return personStatus, nil
	}
	rows, err := qtx.GetPersonsStatusByIDs(ctx, pgutil.UUIDSlice(sortedUUIDKeys(personSet)))
	if err != nil {
		return nil, fmt.Errorf("load person statuses: %w", err)
	}
	for _, r := range rows {
		pid, idErr := pgutil.UUIDFromPG(r.ID)
		if idErr != nil {
			return nil, fmt.Errorf("decode person id: %w", idErr)
		}
		personStatus[pid] = r.AccountStatus
	}
	return personStatus, nil
}

func applyDeltaAdds(
	acc *overhaulDiffAcc,
	adds []SpecialGroupRosterMemberOp,
	personStatus map[uuid.UUID]string,
	groupByID map[uuid.UUID]SpecialGroup,
	currentMembers map[uuid.UUID]map[uuid.UUID]struct{},
	diffByGroup map[uuid.UUID]*SpecialGroupRosterGroupDiff,
) {
	for i, op := range adds {
		gid := op.SpecialGroupID
		ident := op.PersonID.String()
		status, exists := personStatus[op.PersonID]
		if !exists {
			acc.rowErrors = append(acc.rowErrors, rosterRowError(gid, ident, i, ErrCodeNotFound, "Person not found"))
			continue
		}
		hadErr := false
		if status != "ACTIVE" {
			acc.rowErrors = append(acc.rowErrors, rosterRowError(gid, ident, i, ErrCodePersonDeactivated, "Person account is deactivated"))
			hadErr = true
		}
		if groupByID[gid].LifecycleState == LifecycleClosed {
			acc.rowErrors = append(acc.rowErrors, rosterRowError(gid, ident, i, ErrCodeGroupNotOpen, "Cannot add members to a closed special group"))
			hadErr = true
		}
		if hadErr {
			continue
		}
		if _, already := currentMembers[gid][op.PersonID]; already {
			continue
		}
		diffByGroup[gid].Added++
		acc.addPairs = append(acc.addPairs, op)
		acc.appliedAdds++
	}
}

func applyDeltaRemoves(
	acc *overhaulDiffAcc,
	removes []SpecialGroupRosterMemberOp,
	personStatus map[uuid.UUID]string,
	currentMembers map[uuid.UUID]map[uuid.UUID]struct{},
	diffByGroup map[uuid.UUID]*SpecialGroupRosterGroupDiff,
) {
	for i, op := range removes {
		gid := op.SpecialGroupID
		ident := op.PersonID.String()
		if _, exists := personStatus[op.PersonID]; !exists {
			acc.rowErrors = append(acc.rowErrors, rosterRowError(gid, ident, i, ErrCodeNotFound, "Person not found"))
			continue
		}
		if _, present := currentMembers[gid][op.PersonID]; !present {
			continue
		}
		diffByGroup[gid].Removed++
		diffByGroup[gid].Unchanged--
		acc.removePairs = append(acc.removePairs, op)
		acc.appliedRemoves++
	}
}

func applyDeltaMoves(
	acc *overhaulDiffAcc,
	moves []SpecialGroupRosterMoveOp,
	personStatus map[uuid.UUID]string,
	groupByID map[uuid.UUID]SpecialGroup,
	currentMembers map[uuid.UUID]map[uuid.UUID]struct{},
	diffByGroup map[uuid.UUID]*SpecialGroupRosterGroupDiff,
) error {
	for i, op := range moves {
		toGID := op.ToSpecialGroupID
		ident := op.PersonID.String()
		status, exists := personStatus[op.PersonID]
		if !exists {
			acc.rowErrors = append(acc.rowErrors, rosterRowError(toGID, ident, i, ErrCodeNotFound, "Person not found"))
			continue
		}
		if _, inFrom := currentMembers[op.FromSpecialGroupID][op.PersonID]; !inFrom {
			return badRequestError(ErrCodeBadRequest, "Person is not a member of source special group")
		}
		if _, inTo := currentMembers[toGID][op.PersonID]; inTo {
			return badRequestError(ErrCodeBadRequest, "Person is already a member of target special group")
		}
		hadErr := false
		if status != "ACTIVE" {
			acc.rowErrors = append(acc.rowErrors, rosterRowError(toGID, ident, i, ErrCodePersonDeactivated, "Person account is deactivated"))
			hadErr = true
		}
		if groupByID[toGID].LifecycleState == LifecycleClosed {
			acc.rowErrors = append(acc.rowErrors, rosterRowError(toGID, ident, i, ErrCodeGroupNotOpen, "Cannot move members into a closed special group"))
			hadErr = true
		}
		if hadErr {
			continue
		}
		diffByGroup[op.FromSpecialGroupID].MovedOut++
		diffByGroup[op.FromSpecialGroupID].Unchanged--
		diffByGroup[toGID].MovedIn++
		acc.removePairs = append(acc.removePairs, SpecialGroupRosterMemberOp{SpecialGroupID: op.FromSpecialGroupID, PersonID: op.PersonID})
		acc.addPairs = append(acc.addPairs, SpecialGroupRosterMemberOp{SpecialGroupID: toGID, PersonID: op.PersonID})
		acc.appliedMoves++
	}
	return nil
}

type resolvedSpecialGroupPerson struct {
	id     uuid.UUID
	status string
}

type targetIdentifierIndex struct {
	byEmail      map[string]resolvedSpecialGroupPerson
	byEnrollment map[string]resolvedSpecialGroupPerson
	byEmployeeID map[string]resolvedSpecialGroupPerson
}

func (idx targetIdentifierIndex) lookupUnique(lower string) (resolvedSpecialGroupPerson, int) {
	matches := make(map[uuid.UUID]resolvedSpecialGroupPerson, 3)
	if rp, ok := idx.byEmail[lower]; ok {
		matches[rp.id] = rp
	}
	if rp, ok := idx.byEnrollment[lower]; ok {
		matches[rp.id] = rp
	}
	if rp, ok := idx.byEmployeeID[lower]; ok {
		matches[rp.id] = rp
	}
	for _, candidate := range matches {
		return candidate, len(matches)
	}
	return resolvedSpecialGroupPerson{}, 0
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
	index, err := resolveTargetRosterIdentifiersTx(ctx, qtx, targetRosters)
	if err != nil {
		return nil, nil, nil, 0, 0, 0, err
	}

	validTarget, allPersonSet, rowErrors := buildValidTargetRosters(touchedGroupIDs, groupByID, currentMembers, targetRosters, index)
	acc := reconcileTargetRosterDiffs(touchedGroupIDs, currentMembers, validTarget, allPersonSet, diffByGroup)
	return rowErrors, acc.addPairs, acc.removePairs, acc.appliedAdds, acc.appliedRemoves, acc.appliedMoves, nil
}

func resolveTargetRosterIdentifiersTx(
	ctx context.Context,
	qtx *db.Queries,
	targetRosters []SpecialGroupTargetRosterInput,
) (targetIdentifierIndex, error) {
	identSet := make(map[string]struct{})
	for _, tr := range targetRosters {
		for _, raw := range tr.Identifiers {
			if trimmed := strings.TrimSpace(raw); trimmed != "" {
				identSet[strings.ToLower(trimmed)] = struct{}{}
			}
		}
	}

	idx := targetIdentifierIndex{
		byEmail:      make(map[string]resolvedSpecialGroupPerson),
		byEnrollment: make(map[string]resolvedSpecialGroupPerson),
		byEmployeeID: make(map[string]resolvedSpecialGroupPerson),
	}
	if len(identSet) == 0 {
		return idx, nil
	}

	identList := make([]string, 0, len(identSet))
	for k := range identSet {
		identList = append(identList, k)
	}
	sort.Strings(identList)
	rows, err := qtx.ResolvePersonsByIdentifiersLower(ctx, identList)
	if err != nil {
		return targetIdentifierIndex{}, fmt.Errorf("resolve target roster identifiers: %w", err)
	}
	for _, r := range rows {
		pid, idErr := pgutil.UUIDFromPG(r.ID)
		if idErr != nil {
			return targetIdentifierIndex{}, fmt.Errorf("decode resolved person id: %w", idErr)
		}
		rp := resolvedSpecialGroupPerson{id: pid, status: r.AccountStatus}
		idx.byEmail[strings.ToLower(strings.TrimSpace(r.Email))] = rp
		if r.EnrollmentNumber != nil && strings.TrimSpace(*r.EnrollmentNumber) != "" {
			idx.byEnrollment[strings.ToLower(strings.TrimSpace(*r.EnrollmentNumber))] = rp
		}
		if r.EmployeeID != nil && strings.TrimSpace(*r.EmployeeID) != "" {
			idx.byEmployeeID[strings.ToLower(strings.TrimSpace(*r.EmployeeID))] = rp
		}
	}
	return idx, nil
}

func buildValidTargetRosters(
	touchedGroupIDs []uuid.UUID,
	groupByID map[uuid.UUID]SpecialGroup,
	currentMembers map[uuid.UUID]map[uuid.UUID]struct{},
	targetRosters []SpecialGroupTargetRosterInput,
	index targetIdentifierIndex,
) (map[uuid.UUID]map[uuid.UUID]struct{}, map[uuid.UUID]struct{}, []SpecialGroupRosterRowError) {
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
			rp, errs := validateTargetRosterEntry(gid, group, idx, raw, index, seenInGroup, currentMembers[gid])
			if len(errs) > 0 {
				rowErrors = append(rowErrors, errs...)
				continue
			}
			validTarget[gid][rp.id] = struct{}{}
			allPersonSet[rp.id] = struct{}{}
		}
	}
	return validTarget, allPersonSet, rowErrors
}

func validateTargetRosterEntry(
	gid uuid.UUID,
	group SpecialGroup,
	rowIdx int,
	raw string,
	index targetIdentifierIndex,
	seenInGroup map[uuid.UUID]struct{},
	currentGroupMembers map[uuid.UUID]struct{},
) (resolvedSpecialGroupPerson, []SpecialGroupRosterRowError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return resolvedSpecialGroupPerson{}, []SpecialGroupRosterRowError{rosterRowError(gid, raw, rowIdx, ErrCodeBadRequest, "Identifier cannot be blank")}
	}

	rp, matchCount := index.lookupUnique(strings.ToLower(trimmed))
	if matchCount == 0 {
		return resolvedSpecialGroupPerson{}, []SpecialGroupRosterRowError{rosterRowError(gid, trimmed, rowIdx, ErrCodeNotFound, "Person not found for identifier")}
	}
	if matchCount > 1 {
		return resolvedSpecialGroupPerson{}, []SpecialGroupRosterRowError{rosterRowError(gid, trimmed, rowIdx, ErrCodeBadRequest, "Identifier matches multiple persons")}
	}
	if _, dup := seenInGroup[rp.id]; dup {
		return resolvedSpecialGroupPerson{}, []SpecialGroupRosterRowError{rosterRowError(gid, trimmed, rowIdx, ErrCodeBadRequest, "Duplicate person in target roster")}
	}
	seenInGroup[rp.id] = struct{}{}

	if _, alreadyMember := currentGroupMembers[rp.id]; alreadyMember {
		return rp, nil
	}

	var errs []SpecialGroupRosterRowError
	if rp.status != "ACTIVE" {
		errs = append(errs, rosterRowError(gid, trimmed, rowIdx, ErrCodePersonDeactivated, "Person account is deactivated"))
	}
	if group.LifecycleState == LifecycleClosed {
		errs = append(errs, rosterRowError(gid, trimmed, rowIdx, ErrCodeGroupNotOpen, "Cannot add members to a closed special group"))
	}
	return rp, errs
}

func reconcileTargetRosterDiffs(
	touchedGroupIDs []uuid.UUID,
	currentMembers map[uuid.UUID]map[uuid.UUID]struct{},
	validTarget map[uuid.UUID]map[uuid.UUID]struct{},
	allPersonSet map[uuid.UUID]struct{},
	diffByGroup map[uuid.UUID]*SpecialGroupRosterGroupDiff,
) overhaulDiffAcc {
	acc := overhaulDiffAcc{
		addPairs:    make([]SpecialGroupRosterMemberOp, 0),
		removePairs: make([]SpecialGroupRosterMemberOp, 0),
	}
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
		for i := range moveCount {
			fromG, toG := removedFrom[i], addedTo[i]
			diffByGroup[fromG].MovedOut++
			diffByGroup[toG].MovedIn++
			acc.removePairs = append(acc.removePairs, SpecialGroupRosterMemberOp{SpecialGroupID: fromG, PersonID: pid})
			acc.addPairs = append(acc.addPairs, SpecialGroupRosterMemberOp{SpecialGroupID: toG, PersonID: pid})
			acc.appliedMoves++
		}
		for i := moveCount; i < len(removedFrom); i++ {
			fromG := removedFrom[i]
			diffByGroup[fromG].Removed++
			acc.removePairs = append(acc.removePairs, SpecialGroupRosterMemberOp{SpecialGroupID: fromG, PersonID: pid})
			acc.appliedRemoves++
		}
		for i := moveCount; i < len(addedTo); i++ {
			toG := addedTo[i]
			diffByGroup[toG].Added++
			acc.addPairs = append(acc.addPairs, SpecialGroupRosterMemberOp{SpecialGroupID: toG, PersonID: pid})
			acc.appliedAdds++
		}
	}
	return acc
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
