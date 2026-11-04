package academic

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/boobachad/elearning/internal/db"
	"github.com/jackc/pgx/v5"
)

// GetHierarchy returns the configured academic hierarchy levels ordered by position and whether
// structural changes are locked because at least one AcademicGroup exists.
func (s *Service) GetHierarchy(ctx context.Context) (HierarchyConfig, error) {
	return s.loadHierarchyConfig(ctx, s.queries)
}

// PutHierarchy updates the configurable academic hierarchy levels.
// Always requires key "batch" with is_required=true and unique positions 1..N.
// Rejects structural modifications with 409 HIERARCHY_LOCKED once any AcademicGroup exists.
func (s *Service) PutHierarchy(ctx context.Context, inputs []HierarchyLevelInput) (HierarchyConfig, error) {
	normalized, err := normalizeHierarchyInputs(inputs)
	if err != nil {
		return HierarchyConfig{}, err
	}

	var result HierarchyConfig
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		// Serialize hierarchy structural checks with group creation via table lock or advisory lock.
		if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('academic_hierarchy_levels'))`); lockErr != nil {
			return fmt.Errorf("acquire hierarchy lock: %w", lockErr)
		}

		groupCount, countErr := qtx.CountAcademicGroups(ctx)
		if countErr != nil {
			return fmt.Errorf("count academic groups: %w", countErr)
		}

		existingRows, listErr := qtx.ListAcademicHierarchyLevels(ctx)
		if listErr != nil {
			return fmt.Errorf("list academic hierarchy levels: %w", listErr)
		}

		if groupCount > 0 {
			if len(existingRows) != len(normalized) {
				return conflictError(ErrCodeHierarchyLocked, "Academic hierarchy structure is locked after academic groups are created")
			}
			for i, existing := range existingRows {
				inc := normalized[i]
				if int(existing.Position) != inc.Position ||
					!strings.EqualFold(existing.Key, inc.Key) ||
					existing.IsRequired != inc.IsRequired {
					return conflictError(ErrCodeHierarchyLocked, "Academic hierarchy structure is locked after academic groups are created")
				}
			}
			for i, existing := range existingRows {
				if existing.Label != normalized[i].Label {
					if _, updErr := qtx.UpdateAcademicHierarchyLevelLabel(ctx, db.UpdateAcademicHierarchyLevelLabelParams{
						ID:    existing.ID,
						Label: normalized[i].Label,
					}); updErr != nil {
						return fmt.Errorf("update hierarchy label: %w", updErr)
					}
				}
			}
		} else {
			if clrErr := qtx.ClearAcademicHierarchyLevels(ctx); clrErr != nil {
				return fmt.Errorf("clear academic hierarchy levels: %w", clrErr)
			}
			for _, lvl := range normalized {
				if _, insErr := qtx.InsertAcademicHierarchyLevel(ctx, db.InsertAcademicHierarchyLevelParams{
					Position:   int32(lvl.Position),
					Key:        lvl.Key,
					Label:      lvl.Label,
					IsRequired: lvl.IsRequired,
				}); insErr != nil {
					return fmt.Errorf("insert academic hierarchy level %s: %w", lvl.Key, insErr)
				}
			}
		}

		cfg, loadErr := s.loadHierarchyConfig(ctx, qtx)
		if loadErr != nil {
			return loadErr
		}
		result = cfg
		return nil
	})
	if err != nil {
		return HierarchyConfig{}, err
	}
	return result, nil
}

func (s *Service) loadHierarchyConfig(ctx context.Context, q *db.Queries) (HierarchyConfig, error) {
	rows, err := q.ListAcademicHierarchyLevels(ctx)
	if err != nil {
		return HierarchyConfig{}, fmt.Errorf("list academic hierarchy levels: %w", err)
	}
	count, err := q.CountAcademicGroups(ctx)
	if err != nil {
		return HierarchyConfig{}, fmt.Errorf("count academic groups: %w", err)
	}

	levels := make([]HierarchyLevel, 0, len(rows))
	for _, r := range rows {
		id, idErr := uuidFromPG(r.ID)
		if idErr != nil {
			return HierarchyConfig{}, fmt.Errorf("decode hierarchy level id: %w", idErr)
		}
		levels = append(levels, HierarchyLevel{
			ID:         id,
			Position:   int(r.Position),
			Key:        r.Key,
			Label:      r.Label,
			IsRequired: r.IsRequired,
			CreatedAt:  r.CreatedAt.Time.UTC(),
		})
	}
	return HierarchyConfig{
		Locked: count > 0,
		Levels: levels,
	}, nil
}

func normalizeHierarchyInputs(inputs []HierarchyLevelInput) ([]HierarchyLevelInput, error) {
	if len(inputs) == 0 {
		return nil, badRequestError(ErrCodeBadRequest, "At least one academic hierarchy level is required")
	}

	out := make([]HierarchyLevelInput, 0, len(inputs))
	seenKeys := make(map[string]struct{}, len(inputs))
	seenPositions := make(map[int]struct{}, len(inputs))
	hasRequiredBatch := false

	for _, in := range inputs {
		key := strings.ToLower(strings.TrimSpace(in.Key))
		label := strings.TrimSpace(in.Label)
		if !tierKeyRegex.MatchString(key) {
			return nil, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Invalid tier key %q: must match ^[a-z][a-z0-9_]*$", in.Key))
		}
		if label == "" {
			return nil, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Label is required for tier %q", key))
		}
		if in.Position < 1 {
			return nil, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Position for tier %q must be >= 1", key))
		}
		if _, dup := seenKeys[key]; dup {
			return nil, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Duplicate tier key %q", key))
		}
		if _, dupPos := seenPositions[in.Position]; dupPos {
			return nil, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Duplicate tier position %d", in.Position))
		}
		seenKeys[key] = struct{}{}
		seenPositions[in.Position] = struct{}{}

		if key == "batch" && in.IsRequired {
			hasRequiredBatch = true
		}
		out = append(out, HierarchyLevelInput{
			Position:   in.Position,
			Key:        key,
			Label:      label,
			IsRequired: in.IsRequired,
		})
	}

	if !hasRequiredBatch {
		return nil, badRequestError(ErrCodeBatchTierRequired, `Hierarchy must include required "batch" tier`)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Position < out[j].Position
	})
	for i, lvl := range out {
		if lvl.Position != i+1 {
			return nil, badRequestError(ErrCodeBadRequest, "Hierarchy positions must form a contiguous sequence 1..N")
		}
	}
	return out, nil
}
