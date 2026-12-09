package academic

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ListSubjectsFilter holds optional filters for listing visible Subjects.
type ListSubjectsFilter struct {
	Query           string
	AcademicGroupID *uuid.UUID
	IncludeGroupIDs bool
	ForSessionStart bool
}

// ListSubjects lists globally defined Subjects scoped by caller visibility and optional filters.
func (s *Service) ListSubjects(ctx context.Context, viewer auth.SessionPrincipal, filter ListSubjectsFilter) ([]Subject, error) {
	var searchArg *string
	if trimmed := strings.TrimSpace(filter.Query); trimmed != "" {
		pattern := escapeLikePattern(trimmed)
		searchArg = &pattern
	}
	var groupArg pgtype.UUID
	if filter.AcademicGroupID != nil && *filter.AcademicGroupID != uuid.Nil {
		groupArg = pgUUID(*filter.AcademicGroupID)
	}

	rows, err := s.queries.ListSubjects(ctx, db.ListSubjectsParams{
		IncludeGroupIds: filter.IncludeGroupIDs,
		ForSessionStart: filter.ForSessionStart,
		SearchLike:      searchArg,
		AcademicGroupID: groupArg,
		ViewerRole:      string(viewer.ActiveRole),
		ViewerID:        pgUUID(viewer.PersonID),
	})
	if err != nil {
		return nil, fmt.Errorf("list subjects: %w", err)
	}

	items := make([]Subject, 0, len(rows))
	for _, r := range rows {
		id, idErr := uuidFromPG(r.ID)
		if idErr != nil {
			return nil, fmt.Errorf("decode subject id: %w", idErr)
		}
		var groupIDs []uuid.UUID
		if filter.IncludeGroupIDs {
			groupIDs = make([]uuid.UUID, 0, len(r.AcademicGroupIds))
			for _, pgGID := range r.AcademicGroupIds {
				gid, gErr := uuidFromPG(pgGID)
				if gErr != nil {
					return nil, fmt.Errorf("decode mapped academic_group_id: %w", gErr)
				}
				groupIDs = append(groupIDs, gid)
			}
		}
		items = append(items, Subject{
			ID:               id,
			SubjectCode:      r.SubjectCode,
			Name:             r.Name,
			MappedGroupCount: int(r.MappedGroupCount),
			AcademicGroupIDs: groupIDs,
			CreatedAt:        r.CreatedAt.Time.UTC(),
			UpdatedAt:        r.UpdatedAt.Time.UTC(),
		})
	}
	return items, nil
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

		id, idErr := uuidFromPG(row.ID)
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

// UpdateSubject updates the canonical name of an existing Subject.
func (s *Service) UpdateSubject(ctx context.Context, subjectID uuid.UUID, name string) (Subject, error) {
	title := strings.TrimSpace(name)
	if title == "" {
		return Subject{}, badRequestError(ErrCodeBadRequest, "Subject name is required")
	}

	row, err := s.queries.UpdateSubjectName(ctx, db.UpdateSubjectNameParams{
		ID:   pgUUID(subjectID),
		Name: title,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Subject{}, notFoundError("Subject not found")
		}
		return Subject{}, fmt.Errorf("update subject: %w", err)
	}

	rawGroupIDs, err := s.queries.ListSubjectAcademicGroupIDs(ctx, pgUUID(subjectID))
	if err != nil {
		return Subject{}, fmt.Errorf("list subject academic groups: %w", err)
	}
	groupIDs := make([]uuid.UUID, 0, len(rawGroupIDs))
	for _, pgGID := range rawGroupIDs {
		gid, gErr := uuidFromPG(pgGID)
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

		if _, err := qtx.GetSubjectByID(ctx, pgUUID(subjectID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Subject not found")
			}
			return fmt.Errorf("lookup subject: %w", err)
		}

		locked, err := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
		InstitutionTz: s.institutionTZ(),
		Ids:           pgUUIDSlice(uniqueGroups),
	})
		if err != nil {
			return fmt.Errorf("lock academic groups: %w", err)
		}
		if len(locked) != len(uniqueGroups) {
			return notFoundError("One or more academic groups were not found")
		}

		newlyMapped := 0
		for _, gid := range uniqueGroups {
			_, mapErr := qtx.MapSubjectToAcademicGroup(ctx, db.MapSubjectToAcademicGroupParams{
				SubjectID:       pgUUID(subjectID),
				AcademicGroupID: pgUUID(gid),
			})
			if mapErr == nil {
				newlyMapped++
				continue
			}
			if !errors.Is(mapErr, pgx.ErrNoRows) {
				return fmt.Errorf("map subject %s to group %s: %w", subjectID, gid, mapErr)
			}
		}

		totalCount, err := qtx.CountSubjectAcademicGroups(ctx, pgUUID(subjectID))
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

		foundSubjects, err := qtx.ListExistingSubjectIDs(ctx, pgUUIDSlice(uniqueSubjects))
		if err != nil {
			return fmt.Errorf("lookup subjects: %w", err)
		}
		if len(foundSubjects) != len(uniqueSubjects) {
			return notFoundError("One or more subjects were not found")
		}

		lockedGroups, err := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
		InstitutionTz: s.institutionTZ(),
		Ids:           pgUUIDSlice(uniqueGroups),
	})
		if err != nil {
			return fmt.Errorf("lock academic groups: %w", err)
		}
		if len(lockedGroups) != len(uniqueGroups) {
			return notFoundError("One or more academic groups were not found")
		}

		inserted, err := qtx.BulkMapSubjectsToAcademicGroups(ctx, db.BulkMapSubjectsToAcademicGroupsParams{
			SubjectIds:       pgUUIDSlice(uniqueSubjects),
			AcademicGroupIds: pgUUIDSlice(uniqueGroups),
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
