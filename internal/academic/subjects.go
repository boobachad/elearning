package academic

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
)

// ListSubjectsFilter holds optional filters and pagination for listing visible Subjects.
type ListSubjectsFilter struct {
	Query           string
	AcademicGroupID *uuid.UUID
	IncludeGroupIDs bool
	ForSessionStart bool
	Limit           *int
	Offset          int
}

// ListSubjects lists globally defined Subjects scoped by caller visibility and optional filters.
func (s *Service) ListSubjects(ctx context.Context, viewer auth.SessionPrincipal, filter ListSubjectsFilter) (ListSubjectsResult, error) {
	var pageLimit *int32
	if filter.Limit != nil {
		lim := *filter.Limit
		if lim < 1 || lim > 500 {
			return ListSubjectsResult{}, badRequestError(ErrCodeBadRequest, "limit must be between 1 and 500")
		}
		v := int32(lim)
		pageLimit = &v
	}
	if filter.Offset < 0 || filter.Offset > math.MaxInt32 {
		return ListSubjectsResult{}, badRequestError(ErrCodeBadRequest, "offset must be between 0 and 2147483647")
	}
	var pageOffset *int32
	if filter.Offset > 0 {
		v := int32(filter.Offset)
		pageOffset = &v
	}

	var searchArg *string
	if trimmed := strings.TrimSpace(filter.Query); trimmed != "" {
		pattern := escapeLikePattern(trimmed)
		searchArg = &pattern
	}
	var groupArg pgtype.UUID
	if filter.AcademicGroupID != nil && *filter.AcademicGroupID != uuid.Nil {
		groupArg = pgutil.UUID(*filter.AcademicGroupID)
	}

	rows, err := s.queries.ListSubjects(ctx, db.ListSubjectsParams{
		IncludeGroupIds: filter.IncludeGroupIDs,
		ForSessionStart: filter.ForSessionStart,
		SearchLike:      searchArg,
		AcademicGroupID: groupArg,
		ViewerRole:      string(viewer.ActiveRole),
		ViewerID:        pgutil.UUID(viewer.PersonID),
		PageLimit:       pageLimit,
		PageOffset:      pageOffset,
	})
	if err != nil {
		return ListSubjectsResult{}, fmt.Errorf("list subjects: %w", err)
	}

	totalCount, err := s.queries.CountSubjects(ctx, db.CountSubjectsParams{
		ForSessionStart: filter.ForSessionStart,
		SearchLike:      searchArg,
		AcademicGroupID: groupArg,
		ViewerRole:      string(viewer.ActiveRole),
		ViewerID:        pgutil.UUID(viewer.PersonID),
	})
	if err != nil {
		return ListSubjectsResult{}, fmt.Errorf("count subjects: %w", err)
	}

	items := make([]Subject, 0, len(rows))
	for _, r := range rows {
		item, decErr := decodeListSubjectRow(r, filter.IncludeGroupIDs)
		if decErr != nil {
			return ListSubjectsResult{}, decErr
		}
		items = append(items, item)
	}
	return ListSubjectsResult{
		Items:      items,
		TotalCount: int(totalCount),
	}, nil
}

func decodeListSubjectRow(r db.ListSubjectsRow, includeGroupIDs bool) (Subject, error) {
	id, idErr := pgutil.UUIDFromPG(r.ID)
	if idErr != nil {
		return Subject{}, fmt.Errorf("decode subject id: %w", idErr)
	}
	var groupIDs []uuid.UUID
	if includeGroupIDs {
		groupIDs = make([]uuid.UUID, 0, len(r.AcademicGroupIds))
		for _, pgGID := range r.AcademicGroupIds {
			gid, gErr := pgutil.UUIDFromPG(pgGID)
			if gErr != nil {
				return Subject{}, fmt.Errorf("decode mapped academic_group_id: %w", gErr)
			}
			groupIDs = append(groupIDs, gid)
		}
	}
	return Subject{
		ID:               id,
		SubjectCode:      r.SubjectCode,
		Name:             r.Name,
		MappedGroupCount: int(r.MappedGroupCount),
		AcademicGroupIDs: groupIDs,
		CreatedAt:        r.CreatedAt.Time.UTC(),
		UpdatedAt:        r.UpdatedAt.Time.UTC(),
	}, nil
}

// CreateSubject creates a globally unique Subject keyed by lower(subject_code).
// Rejects a matching code with a different trimmed name with 409 SUBJECT_NAME_MISMATCH.
func (s *Service) CreateSubject(ctx context.Context, subjectCode, name string) (Subject, error) {
	code := strings.TrimSpace(subjectCode)
	title := strings.TrimSpace(name)
	if code == "" {
		return Subject{}, badRequestError(ErrCodeBadRequest, "subject_code is required")
	}
	if title == "" {
		return Subject{}, badRequestError(ErrCodeBadRequest, "Subject name is required")
	}

	var created Subject
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		existing, err := qtx.GetSubjectByCodeLower(ctx, code)
		if err == nil {
			if strings.TrimSpace(existing.Name) != title {
				return conflictError(ErrCodeSubjectNameMismatch, fmt.Sprintf("Subject code %q already exists with title %q", existing.SubjectCode, existing.Name))
			}
			return conflictError(ErrCodeSubjectAlreadyExists, fmt.Sprintf("Subject code %q already exists", existing.SubjectCode))
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("check existing subject code: %w", err)
		}

		row, insErr := qtx.CreateSubject(ctx, db.CreateSubjectParams{
			SubjectCode: code,
			Name:        title,
		})
		if insErr != nil {
			if isUniqueViolation(insErr, "uq_subjects_code_lower") {
				return conflictError(ErrCodeSubjectAlreadyExists, "Subject code already exists")
			}
			return fmt.Errorf("create subject: %w", insErr)
		}

		id, idErr := pgutil.UUIDFromPG(row.ID)
		if idErr != nil {
			return fmt.Errorf("decode subject id: %w", idErr)
		}
		created = Subject{
			ID:               id,
			SubjectCode:      row.SubjectCode,
			Name:             row.Name,
			MappedGroupCount: 0,
			AcademicGroupIDs: []uuid.UUID{},
			CreatedAt:        row.CreatedAt.Time.UTC(),
			UpdatedAt:        row.UpdatedAt.Time.UTC(),
		}
		return nil
	})
	if err != nil {
		return Subject{}, err
	}
	return created, nil
}

// UpdateSubject updates the code (when provided) and canonical name of an existing Subject.
func (s *Service) UpdateSubject(ctx context.Context, subjectID uuid.UUID, subjectCode *string, name string) (Subject, error) {
	title := strings.TrimSpace(name)
	if title == "" {
		return Subject{}, badRequestError(ErrCodeBadRequest, "Subject name is required")
	}
	var codeArg *string
	if subjectCode != nil {
		trimmed := strings.TrimSpace(*subjectCode)
		if trimmed == "" {
			return Subject{}, badRequestError(ErrCodeBadRequest, "Subject code is required")
		}
		codeArg = &trimmed
	}

	row, err := s.queries.UpdateSubject(ctx, db.UpdateSubjectParams{
		ID:          pgutil.UUID(subjectID),
		SubjectCode: codeArg,
		Name:        title,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Subject{}, notFoundError("Subject not found")
		}
		if isUniqueViolation(err, "uq_subjects_code_lower") {
			return Subject{}, conflictError(ErrCodeSubjectAlreadyExists, "Subject code already exists")
		}
		return Subject{}, fmt.Errorf("update subject: %w", err)
	}

	rawGroupIDs, err := s.queries.ListSubjectAcademicGroupIDs(ctx, pgutil.UUID(subjectID))
	if err != nil {
		return Subject{}, fmt.Errorf("list subject academic groups: %w", err)
	}
	groupIDs := make([]uuid.UUID, 0, len(rawGroupIDs))
	for _, pgGID := range rawGroupIDs {
		gid, gErr := pgutil.UUIDFromPG(pgGID)
		if gErr != nil {
			return Subject{}, fmt.Errorf("decode subject academic_group_id: %w", gErr)
		}
		groupIDs = append(groupIDs, gid)
	}

	return Subject{
		ID:               subjectID,
		SubjectCode:      row.SubjectCode,
		Name:             row.Name,
		MappedGroupCount: len(groupIDs),
		AcademicGroupIDs: groupIDs,
		CreatedAt:        row.CreatedAt.Time.UTC(),
		UpdatedAt:        row.UpdatedAt.Time.UTC(),
	}, nil
}

// MapSubjectToGroups idempotently maps a global Subject onto explicit academic_group_ids.
func (s *Service) MapSubjectToGroups(ctx context.Context, subjectID uuid.UUID, groupIDs []uuid.UUID) (MapSubjectGroupsResult, error) {
	uniqueGroups := deduplicateUUIDs(groupIDs)
	if len(uniqueGroups) == 0 {
		return MapSubjectGroupsResult{}, badRequestError(ErrCodeBadRequest, "At least one academic_group_id is required")
	}

	var result MapSubjectGroupsResult
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		if _, err := qtx.GetSubjectByID(ctx, pgutil.UUID(subjectID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Subject not found")
			}
			return fmt.Errorf("lookup subject: %w", err)
		}

		locked, err := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           pgutil.UUIDSlice(uniqueGroups),
		})
		if err != nil {
			return fmt.Errorf("lock academic groups: %w", err)
		}
		if len(locked) != len(uniqueGroups) {
			return notFoundError("One or more academic groups were not found")
		}

		inserted, mapErr := qtx.BulkMapSubjectsToAcademicGroups(ctx, db.BulkMapSubjectsToAcademicGroupsParams{
			SubjectIds:       []pgtype.UUID{pgutil.UUID(subjectID)},
			AcademicGroupIds: pgutil.UUIDSlice(uniqueGroups),
		})
		if mapErr != nil {
			return fmt.Errorf("map subject %s to groups: %w", subjectID, mapErr)
		}
		newlyMapped := len(inserted)

		totalCount, err := qtx.CountSubjectAcademicGroups(ctx, pgutil.UUID(subjectID))
		if err != nil {
			return fmt.Errorf("count subject academic groups: %w", err)
		}

		result = MapSubjectGroupsResult{
			SubjectID:       subjectID,
			MappedCount:     newlyMapped,
			TotalGroupCount: int(totalCount),
		}
		return nil
	})
	if err != nil {
		return MapSubjectGroupsResult{}, err
	}
	return result, nil
}

// BulkMapSubjectsToGroups idempotently maps multiple Subjects onto multiple AcademicGroups in a single transaction.
func (s *Service) BulkMapSubjectsToGroups(ctx context.Context, subjectIDs, groupIDs []uuid.UUID) (BulkMapSubjectsResult, error) {
	uniqueSubjects := deduplicateUUIDs(subjectIDs)
	if len(uniqueSubjects) == 0 {
		return BulkMapSubjectsResult{}, badRequestError(ErrCodeBadRequest, "At least one subject_id is required")
	}
	uniqueGroups := deduplicateUUIDs(groupIDs)
	if len(uniqueGroups) == 0 {
		return BulkMapSubjectsResult{}, badRequestError(ErrCodeBadRequest, "At least one academic_group_id is required")
	}

	var result BulkMapSubjectsResult
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		foundSubjects, err := qtx.ListExistingSubjectIDs(ctx, pgutil.UUIDSlice(uniqueSubjects))
		if err != nil {
			return fmt.Errorf("lookup subjects: %w", err)
		}
		if len(foundSubjects) != len(uniqueSubjects) {
			return notFoundError("One or more subjects were not found")
		}

		lockedGroups, err := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           pgutil.UUIDSlice(uniqueGroups),
		})
		if err != nil {
			return fmt.Errorf("lock academic groups: %w", err)
		}
		if len(lockedGroups) != len(uniqueGroups) {
			return notFoundError("One or more academic groups were not found")
		}

		inserted, err := qtx.BulkMapSubjectsToAcademicGroups(ctx, db.BulkMapSubjectsToAcademicGroupsParams{
			SubjectIds:       pgutil.UUIDSlice(uniqueSubjects),
			AcademicGroupIds: pgutil.UUIDSlice(uniqueGroups),
		})
		if err != nil {
			return fmt.Errorf("bulk map subjects to academic groups: %w", err)
		}

		result = BulkMapSubjectsResult{
			NewlyMappedCount: len(inserted),
			TotalPairs:       len(uniqueSubjects) * len(uniqueGroups),
		}
		return nil
	})
	if err != nil {
		return BulkMapSubjectsResult{}, err
	}
	return result, nil
}
