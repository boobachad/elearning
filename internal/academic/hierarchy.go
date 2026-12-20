package academic

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
)

// GetHierarchy returns the configured academic hierarchy levels ordered by position and whether
// academic groups already exist.
func (s *Service) GetHierarchy(ctx context.Context) (HierarchyConfig, error) {
	return s.loadHierarchyConfig(ctx, s.queries)
}

// PutHierarchy updates the configurable academic hierarchy levels under an advisory lock.
// Enforces exactly one required INTAKE tier and at most one TERM tier.
// When academic groups exist, guards against removing tiers in use (409 HIERARCHY_TIER_IN_USE)
// and tightening optional tiers that have null values (409 HIERARCHY_TIER_HAS_NULLS), while
// permitting additive optional tiers, relaxing non-INTAKE tiers, label renames, TERM designation,
// and position reorders (atomically rebuilding academic_groups.search_text in-transaction).
func (s *Service) PutHierarchy(ctx context.Context, inputs []HierarchyLevelInput) (HierarchyConfig, error) {
	normalized, err := normalizeHierarchyInputs(inputs)
	if err != nil {
		return HierarchyConfig{}, err
	}

	var result HierarchyConfig
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		// Serialize hierarchy evolution with group creation and batch-create.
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

		existingByKey := make(map[string]db.ListAcademicHierarchyLevelsRow, len(existingRows))
		for _, row := range existingRows {
			existingByKey[strings.ToLower(row.Key)] = row
		}
		incomingByKey := make(map[string]HierarchyLevelInput, len(normalized))
		for _, lvl := range normalized {
			incomingByKey[lvl.Key] = lvl
		}

		if groupCount > 0 {
			if evoErr := validateHierarchyEvolutionTx(ctx, qtx, groupCount, existingRows, existingByKey, incomingByKey, normalized); evoErr != nil {
				return evoErr
			}
		}

		if repErr := replaceHierarchyLevelsTx(ctx, qtx, existingByKey, normalized); repErr != nil {
			return repErr
		}

		if groupCount > 0 && hierarchyOrderChanged(existingRows, normalized) {
			if rebuildErr := qtx.RebuildAcademicGroupSearchTexts(ctx); rebuildErr != nil {
				return fmt.Errorf("rebuild academic group search_text: %w", rebuildErr)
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

func validateHierarchyEvolutionTx(
	ctx context.Context,
	qtx *db.Queries,
	groupCount int64,
	existingRows []db.ListAcademicHierarchyLevelsRow,
	existingByKey map[string]db.ListAcademicHierarchyLevelsRow,
	incomingByKey map[string]HierarchyLevelInput,
	normalized []HierarchyLevelInput,
) error {
	removedKeys := make([]string, 0)
	for _, existing := range existingRows {
		keyLower := strings.ToLower(existing.Key)
		if _, kept := incomingByKey[keyLower]; !kept {
			removedKeys = append(removedKeys, keyLower)
		}
	}
	newlyRequiredKeys := make([]string, 0)
	for _, inc := range normalized {
		existing, existed := existingByKey[inc.Key]
		if inc.IsRequired && (!existed || !existing.IsRequired) {
			newlyRequiredKeys = append(newlyRequiredKeys, inc.Key)
		}
	}
	if len(removedKeys) == 0 && len(newlyRequiredKeys) == 0 {
		return nil
	}

	counts, cntErr := qtx.CountGroupsPerTierKey(ctx)
	if cntErr != nil {
		return fmt.Errorf("count groups per tier key: %w", cntErr)
	}
	nonNullByKey := make(map[string]int64, len(counts))
	for _, row := range counts {
		nonNullByKey[row.TierKey] = row.NonNullCount
	}
	for _, keyLower := range removedKeys {
		if nonNullCount := nonNullByKey[keyLower]; nonNullCount > 0 {
			return conflictError(
				ErrCodeHierarchyTierInUse,
				fmt.Sprintf("Cannot remove tier %q: %d academic group(s) have values for this tier", keyLower, nonNullCount),
			)
		}
	}
	for _, key := range newlyRequiredKeys {
		if nullCount := groupCount - nonNullByKey[key]; nullCount > 0 {
			return conflictError(
				ErrCodeHierarchyTierHasNulls,
				fmt.Sprintf("Cannot require tier %q: %d academic group(s) have null or empty values for this tier", key, nullCount),
			)
		}
	}
	return nil
}

func replaceHierarchyLevelsTx(
	ctx context.Context,
	qtx *db.Queries,
	existingByKey map[string]db.ListAcademicHierarchyLevelsRow,
	normalized []HierarchyLevelInput,
) error {
	if clrErr := qtx.ClearAcademicHierarchyLevels(ctx); clrErr != nil {
		return fmt.Errorf("clear academic hierarchy levels: %w", clrErr)
	}
	for _, lvl := range normalized {
		pos := lvl.Position
		if pos < 1 || pos > 100 {
			return badRequestError(ErrCodeBadRequest, "hierarchy level position out of range")
		}
		params := db.InsertAcademicHierarchyLevelParams{
			Position:   int32(pos),
			Key:        lvl.Key,
			Label:      lvl.Label,
			IsRequired: lvl.IsRequired,
			TierRole:   lvl.TierRole,
		}
		if existing, existed := existingByKey[lvl.Key]; existed {
			params.ID = existing.ID
			params.CreatedAt = existing.CreatedAt
		}
		if _, insErr := qtx.InsertAcademicHierarchyLevel(ctx, params); insErr != nil {
			return fmt.Errorf("insert academic hierarchy level %s: %w", lvl.Key, insErr)
		}
	}
	return nil
}

func hierarchyOrderChanged(existing []db.ListAcademicHierarchyLevelsRow, incoming []HierarchyLevelInput) bool {
	if len(existing) != len(incoming) {
		return true
	}
	for i := range existing {
		if !strings.EqualFold(existing[i].Key, incoming[i].Key) {
			return true
		}
	}
	return false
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

	usageByKey := make(map[string]int, len(rows))
	if count > 0 && len(rows) > 0 {
		usageRows, usageErr := q.CountGroupsPerTierKey(ctx)
		if usageErr != nil {
			return HierarchyConfig{}, fmt.Errorf("count groups per tier key: %w", usageErr)
		}
		for _, u := range usageRows {
			usageByKey[strings.ToLower(u.TierKey)] = int(u.NonNullCount)
		}
	}

	levels := make([]HierarchyLevel, 0, len(rows))
	for _, r := range rows {
		id, idErr := pgutil.UUIDFromPG(r.ID)
		if idErr != nil {
			return HierarchyConfig{}, fmt.Errorf("decode hierarchy level id: %w", idErr)
		}
		levels = append(levels, HierarchyLevel{
			ID:         id,
			Position:   int(r.Position),
			Key:        r.Key,
			Label:      r.Label,
			IsRequired: r.IsRequired,
			TierRole:   r.TierRole,
			InUseCount: usageByKey[strings.ToLower(r.Key)],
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
	intakeCount := 0
	intakeRequired := false
	termCount := 0

	for _, in := range inputs {
		norm, err := normalizeHierarchyLevelInput(in)
		if err != nil {
			return nil, err
		}
		if _, dup := seenKeys[norm.Key]; dup {
			return nil, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Duplicate tier key %q", norm.Key))
		}
		if _, dupPos := seenPositions[norm.Position]; dupPos {
			return nil, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Duplicate tier position %d", norm.Position))
		}
		seenKeys[norm.Key] = struct{}{}
		seenPositions[norm.Position] = struct{}{}

		switch norm.TierRole {
		case TierRoleIntake:
			intakeCount++
			if norm.IsRequired {
				intakeRequired = true
			}
		case TierRoleTerm:
			termCount++
		}
		out = append(out, norm)
	}

	if intakeCount != 1 || !intakeRequired {
		return nil, badRequestError(ErrCodeIntakeTierRequired, "Hierarchy must include exactly one required INTAKE tier")
	}
	if termCount > 1 {
		return nil, badRequestError(ErrCodeMultipleTermTiers, "Hierarchy may designate at most one TERM tier")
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

func normalizeHierarchyLevelInput(in HierarchyLevelInput) (HierarchyLevelInput, error) {
	key := strings.ToLower(strings.TrimSpace(in.Key))
	label := strings.TrimSpace(in.Label)
	if !tierKeyRegex.MatchString(key) {
		return HierarchyLevelInput{}, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Invalid tier key %q: must match ^[a-z][a-z0-9_]*$", in.Key))
	}
	if key == "sub_batch" {
		return HierarchyLevelInput{}, badRequestError(ErrCodeInvalidTierKey, `Tier key "sub_batch" is reserved for intra-cohort sub-batches`)
	}
	if label == "" {
		return HierarchyLevelInput{}, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Label is required for tier %q", key))
	}
	if in.Position < 1 {
		return HierarchyLevelInput{}, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Position for tier %q must be >= 1", key))
	}

	tierRole := strings.ToUpper(strings.TrimSpace(in.TierRole))
	if tierRole == "" {
		if key == "batch" {
			tierRole = TierRoleIntake
		} else {
			tierRole = TierRoleStructural
		}
	} else if tierRole != TierRoleStructural && tierRole != TierRoleIntake && tierRole != TierRoleTerm {
		return HierarchyLevelInput{}, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Invalid tier_role %q for tier %q", in.TierRole, key))
	}

	return HierarchyLevelInput{
		Position:   in.Position,
		Key:        key,
		Label:      label,
		IsRequired: in.IsRequired,
		TierRole:   tierRole,
	}, nil
}
