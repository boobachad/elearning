package academic

import (
	"context"
	"encoding/json"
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

// CreateAcademicGroup validates tier values against academic_hierarchy_levels and creates a cohort.
func (s *Service) CreateAcademicGroup(ctx context.Context, input CreateAcademicGroupInput) (AcademicGroup, error) {
	effFrom := NormalizeDate(input.EffectiveFrom)
	var effTo *time.Time
	if input.EffectiveTo != nil {
		d := NormalizeDate(*input.EffectiveTo)
		if d.Before(effFrom) {
			return AcademicGroup{}, badRequestError(ErrCodeInvalidDateRange, "effective_to must be on or after effective_from")
		}
		effTo = &d
	}

	var created AcademicGroup
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('academic_hierarchy_levels'))`); lockErr != nil {
			return fmt.Errorf("acquire hierarchy lock: %w", lockErr)
		}
		qtx := s.queries.WithTx(tx)

		cfg, cfgErr := s.loadHierarchyConfig(ctx, qtx)
		if cfgErr != nil {
			return cfgErr
		}
		if len(cfg.Levels) == 0 {
			return badRequestError(ErrCodeHierarchyNotConfigured, "Academic hierarchy levels must be configured before creating academic groups")
		}

		tiersDisplay, tiersLower, canonicalKey, valErr := BuildAcademicGroupTiers(cfg.Levels, input.Tiers)
		if valErr != nil {
			return valErr
		}

		tiersJSON, err := json.Marshal(tiersDisplay)
		if err != nil {
			return fmt.Errorf("marshal tiers: %w", err)
		}
		tiersLowerJSON, err := json.Marshal(tiersLower)
		if err != nil {
			return fmt.Errorf("marshal tiers_lower: %w", err)
		}

		for attempt := 0; attempt < 5; attempt++ {
			anchorID, genErr := GenerateAnchorID()
			if genErr != nil {
				return genErr
			}
			searchText := BuildAcademicGroupSearchText(cfg.Levels, tiersDisplay, anchorID)
			row, insErr := qtx.CreateAcademicGroup(ctx, db.CreateAcademicGroupParams{
				AnchorID:      anchorID,
				CanonicalKey:  canonicalKey,
				SearchText:    searchText,
				Tiers:         tiersJSON,
				TiersLower:    tiersLowerJSON,
				EffectiveFrom: pgDate(effFrom),
				EffectiveTo:   pgOptionalDate(effTo),
				InstitutionTz: s.institutionTZ(),
			})
			if insErr != nil {
				if isUniqueViolation(insErr, "academic_groups_canonical_key_key") {
					return conflictError(ErrCodeAcademicGroupAlreadyExists, "An academic group with these tier values already exists")
				}
				if isUniqueViolation(insErr, "academic_groups_anchor_id_key") {
					continue
				}
				return fmt.Errorf("create academic group: %w", insErr)
			}

			group, mapErr := ToAcademicGroup(cfg.Levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, 0, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
			if mapErr != nil {
				return mapErr
			}
			created = group
			return nil
		}
		return fmt.Errorf("failed to generate unique academic group anchor_id")
	})
	if err != nil {
		return AcademicGroup{}, err
	}
	return created, nil
}

const maxBatchCreateCombinations = 200

// BatchCreateAcademicGroups idempotently creates a Cartesian matrix of AcademicGroups under a single advisory lock.
func (s *Service) BatchCreateAcademicGroups(ctx context.Context, input BatchCreateAcademicGroupsInput) (BatchCreateAcademicGroupsResult, error) {
	effFrom := NormalizeDate(input.EffectiveFrom)
	var effTo *time.Time
	if input.EffectiveTo != nil {
		d := NormalizeDate(*input.EffectiveTo)
		if d.Before(effFrom) {
			return BatchCreateAcademicGroupsResult{}, badRequestError(ErrCodeInvalidDateRange, "effective_to must be on or after effective_from")
		}
		effTo = &d
	}

	if len(input.VaryingTiers) == 0 {
		return BatchCreateAcademicGroupsResult{}, badRequestError(ErrCodeBadRequest, "varying_tiers must contain at least one tier")
	}

	fixedNorm := make(map[string]*string, len(input.FixedTiers))
	for k, v := range input.FixedTiers {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" {
			return BatchCreateAcademicGroupsResult{}, badRequestError(ErrCodeInvalidTierKey, fmt.Sprintf("Invalid tier key %q", k))
		}
		if _, dup := fixedNorm[lk]; dup {
			return BatchCreateAcademicGroupsResult{}, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Duplicate tier key %q in fixed_tiers", lk))
		}
		fixedNorm[lk] = v
	}

	varyingNorm := make(map[string][]string, len(input.VaryingTiers))
	for k, rawVals := range input.VaryingTiers {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" {
			return BatchCreateAcademicGroupsResult{}, badRequestError(ErrCodeInvalidTierKey, fmt.Sprintf("Invalid tier key %q", k))
		}
		if _, dup := varyingNorm[lk]; dup {
			return BatchCreateAcademicGroupsResult{}, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Duplicate tier key %q in varying_tiers", lk))
		}
		if _, overlap := fixedNorm[lk]; overlap {
			return BatchCreateAcademicGroupsResult{}, badRequestError(ErrCodeBadRequest, fmt.Sprintf("Tier key %q cannot appear in both fixed_tiers and varying_tiers", lk))
		}

		seenVals := make(map[string]struct{}, len(rawVals))
		vals := make([]string, 0, len(rawVals))
		for _, rv := range rawVals {
			trimmed := strings.TrimSpace(rv)
			if trimmed == "" || strings.EqualFold(trimmed, NoneTierSentinel) {
				continue
			}
			lower := strings.ToLower(trimmed)
			if _, ok := seenVals[lower]; ok {
				continue
			}
			seenVals[lower] = struct{}{}
			vals = append(vals, trimmed)
		}
		if len(vals) == 0 {
			return BatchCreateAcademicGroupsResult{}, badRequestError(ErrCodeBadRequest, fmt.Sprintf("varying_tiers[%q] must contain at least one non-empty value", lk))
		}
		varyingNorm[lk] = vals
	}

	totalCombinations := 1
	for _, vals := range varyingNorm {
		if totalCombinations > maxBatchCreateCombinations/len(vals) {
			return BatchCreateAcademicGroupsResult{}, badRequestError(ErrCodeBatchLimitExceeded, fmt.Sprintf("Batch create exceeds maximum of %d combinations", maxBatchCreateCombinations))
		}
		totalCombinations *= len(vals)
	}

	var result BatchCreateAcademicGroupsResult
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('academic_hierarchy_levels'))`); lockErr != nil {
			return fmt.Errorf("acquire hierarchy lock: %w", lockErr)
		}
		qtx := s.queries.WithTx(tx)

		cfg, cfgErr := s.loadHierarchyConfig(ctx, qtx)
		if cfgErr != nil {
			return cfgErr
		}
		if len(cfg.Levels) == 0 {
			return badRequestError(ErrCodeHierarchyNotConfigured, "Academic hierarchy levels must be configured before creating academic groups")
		}

		known := make(map[string]struct{}, len(cfg.Levels))
		for _, lvl := range cfg.Levels {
			known[lvl.Key] = struct{}{}
		}
		for k := range fixedNorm {
			if _, ok := known[k]; !ok {
				return badRequestError(ErrCodeInvalidTierKey, fmt.Sprintf("Unknown tier key %q", k))
			}
		}
		for k := range varyingNorm {
			if _, ok := known[k]; !ok {
				return badRequestError(ErrCodeInvalidTierKey, fmt.Sprintf("Unknown tier key %q", k))
			}
		}

		type axis struct {
			key    string
			values []string
		}
		axes := make([]axis, 0, len(varyingNorm))
		for _, lvl := range cfg.Levels {
			if vals, ok := varyingNorm[lvl.Key]; ok {
				axes = append(axes, axis{key: lvl.Key, values: vals})
			}
		}

		combos := make([]map[string]*string, 0, totalCombinations)
		indices := make([]int, len(axes))
		for i := 0; i < totalCombinations; i++ {
			merged := make(map[string]*string, len(fixedNorm)+len(axes))
			for fk, fv := range fixedNorm {
				merged[fk] = fv
			}
			for axIdx, ax := range axes {
				val := ax.values[indices[axIdx]]
				merged[ax.key] = &val
			}
			combos = append(combos, merged)

			for pos := len(axes) - 1; pos >= 0; pos-- {
				indices[pos]++
				if indices[pos] < len(axes[pos].values) {
					break
				}
				indices[pos] = 0
			}
		}

		created := make([]AcademicGroup, 0, totalCombinations)
		existing := make([]AcademicGroup, 0)

		for _, combo := range combos {
			tiersDisplay, tiersLower, canonicalKey, valErr := BuildAcademicGroupTiers(cfg.Levels, combo)
			if valErr != nil {
				return valErr
			}

			existingRow, lookupErr := qtx.GetAcademicGroupByCanonicalKey(ctx, db.GetAcademicGroupByCanonicalKeyParams{
				CanonicalKey:  canonicalKey,
				InstitutionTz: s.institutionTZ(),
			})
			if lookupErr == nil {
				grp, mapErr := ToAcademicGroup(cfg.Levels, existingRow.ID, existingRow.AnchorID, existingRow.CanonicalKey, existingRow.Tiers, existingRow.EffectiveFrom, existingRow.EffectiveTo, existingRow.ClosedAt, existingRow.ActiveStudentCount, existingRow.LifecycleState, existingRow.CreatedAt, existingRow.UpdatedAt)
				if mapErr != nil {
					return mapErr
				}
				existing = append(existing, grp)
				continue
			}
			if !errors.Is(lookupErr, pgx.ErrNoRows) {
				return fmt.Errorf("lookup academic group by canonical_key: %w", lookupErr)
			}

			tiersJSON, mErr := json.Marshal(tiersDisplay)
			if mErr != nil {
				return fmt.Errorf("marshal tiers: %w", mErr)
			}
			tiersLowerJSON, mErr := json.Marshal(tiersLower)
			if mErr != nil {
				return fmt.Errorf("marshal tiers_lower: %w", mErr)
			}

			inserted := false
			for attempt := 0; attempt < 5; attempt++ {
				anchorID, genErr := GenerateAnchorID()
				if genErr != nil {
					return genErr
				}
				searchText := BuildAcademicGroupSearchText(cfg.Levels, tiersDisplay, anchorID)
				row, insErr := qtx.CreateAcademicGroup(ctx, db.CreateAcademicGroupParams{
					AnchorID:      anchorID,
					CanonicalKey:  canonicalKey,
					SearchText:    searchText,
					Tiers:         tiersJSON,
					TiersLower:    tiersLowerJSON,
					EffectiveFrom: pgDate(effFrom),
					EffectiveTo:   pgOptionalDate(effTo),
					InstitutionTz: s.institutionTZ(),
				})
				if insErr != nil {
					if isUniqueViolation(insErr, "academic_groups_anchor_id_key") {
						continue
					}
					return fmt.Errorf("batch create academic group: %w", insErr)
				}
				grp, mapErr := ToAcademicGroup(cfg.Levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, 0, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
				if mapErr != nil {
					return mapErr
				}
				created = append(created, grp)
				inserted = true
				break
			}
			if !inserted {
				return fmt.Errorf("failed to generate unique academic group anchor_id")
			}
		}

		result = BatchCreateAcademicGroupsResult{
			Created:           created,
			Existing:          existing,
			TotalCombinations: totalCombinations,
		}
		return nil
	})
	if err != nil {
		return BatchCreateAcademicGroupsResult{}, err
	}
	return result, nil
}

// EnsureAcademicGroupByTiersTx resolves an AcademicGroup by canonical_key inside tx or creates it
// when missing. Returns (group, created, err).
func (s *Service) EnsureAcademicGroupByTiersTx(
	ctx context.Context,
	tx pgx.Tx,
	levels []HierarchyLevel,
	rawTiers map[string]*string,
	effectiveFrom time.Time,
	effectiveTo *time.Time,
) (AcademicGroup, bool, error) {
	if len(levels) == 0 {
		return AcademicGroup{}, false, badRequestError(ErrCodeHierarchyNotConfigured, "Academic hierarchy levels must be configured before creating academic groups")
	}
	if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('academic_hierarchy_levels'))`); lockErr != nil {
		return AcademicGroup{}, false, fmt.Errorf("acquire hierarchy lock: %w", lockErr)
	}

	tiersDisplay, tiersLower, canonicalKey, valErr := BuildAcademicGroupTiers(levels, rawTiers)
	if valErr != nil {
		return AcademicGroup{}, false, valErr
	}

	qtx := s.queries.WithTx(tx)
	existing, err := qtx.GetAcademicGroupByCanonicalKey(ctx, db.GetAcademicGroupByCanonicalKeyParams{
		CanonicalKey:  canonicalKey,
		InstitutionTz: s.institutionTZ(),
	})
	if err == nil {
		group, mapErr := ToAcademicGroup(levels, existing.ID, existing.AnchorID, existing.CanonicalKey, existing.Tiers, existing.EffectiveFrom, existing.EffectiveTo, existing.ClosedAt, existing.ActiveStudentCount, existing.LifecycleState, existing.CreatedAt, existing.UpdatedAt)
		return group, false, mapErr
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return AcademicGroup{}, false, fmt.Errorf("lookup academic group by canonical_key: %w", err)
	}

	effFrom := NormalizeDate(effectiveFrom)
	var effTo *time.Time
	if effectiveTo != nil {
		d := NormalizeDate(*effectiveTo)
		if d.Before(effFrom) {
			return AcademicGroup{}, false, badRequestError(ErrCodeInvalidDateRange, "effective_to must be on or after effective_from")
		}
		effTo = &d
	}

	tiersJSON, err := json.Marshal(tiersDisplay)
	if err != nil {
		return AcademicGroup{}, false, fmt.Errorf("marshal tiers: %w", err)
	}
	tiersLowerJSON, err := json.Marshal(tiersLower)
	if err != nil {
		return AcademicGroup{}, false, fmt.Errorf("marshal tiers_lower: %w", err)
	}

	for attempt := 0; attempt < 5; attempt++ {
		anchorID, genErr := GenerateAnchorID()
		if genErr != nil {
			return AcademicGroup{}, false, genErr
		}
		searchText := BuildAcademicGroupSearchText(levels, tiersDisplay, anchorID)
		row, insErr := qtx.CreateAcademicGroup(ctx, db.CreateAcademicGroupParams{
			AnchorID:      anchorID,
			CanonicalKey:  canonicalKey,
			SearchText:    searchText,
			Tiers:         tiersJSON,
			TiersLower:    tiersLowerJSON,
			EffectiveFrom: pgDate(effFrom),
			EffectiveTo:   pgOptionalDate(effTo),
			InstitutionTz: s.institutionTZ(),
		})
		if insErr != nil {
			if isUniqueViolation(insErr, "academic_groups_anchor_id_key") {
				continue
			}
			if isUniqueViolation(insErr, "academic_groups_canonical_key_key") {
				existingRow, lookupErr := qtx.GetAcademicGroupByCanonicalKey(ctx, db.GetAcademicGroupByCanonicalKeyParams{
					CanonicalKey:  canonicalKey,
					InstitutionTz: s.institutionTZ(),
				})
				if lookupErr != nil {
					return AcademicGroup{}, false, fmt.Errorf("lookup academic group after race: %w", lookupErr)
				}
				group, mapErr := ToAcademicGroup(levels, existingRow.ID, existingRow.AnchorID, existingRow.CanonicalKey, existingRow.Tiers, existingRow.EffectiveFrom, existingRow.EffectiveTo, existingRow.ClosedAt, existingRow.ActiveStudentCount, existingRow.LifecycleState, existingRow.CreatedAt, existingRow.UpdatedAt)
				return group, false, mapErr
			}
			return AcademicGroup{}, false, fmt.Errorf("auto-create academic group: %w", insErr)
		}

		group, mapErr := ToAcademicGroup(levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, 0, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
		if mapErr != nil {
			return AcademicGroup{}, false, mapErr
		}
		return group, true, nil
	}
	return AcademicGroup{}, false, fmt.Errorf("failed to generate unique academic group anchor_id")
}

// ListAcademicGroups executes a role-scoped faceted prefix query over academic_groups with pagination.
func (s *Service) ListAcademicGroups(ctx context.Context, viewer auth.SessionPrincipal, filter ListAcademicGroupsFilter) (ListAcademicGroupsResult, error) {
	if !isValidLifecycleFilter(filter.Lifecycle) {
		return ListAcademicGroupsResult{}, badRequestError(ErrCodeBadRequest, "Invalid lifecycle filter")
	}
	if filter.Limit < 0 || filter.Limit > 500 {
		return ListAcademicGroupsResult{}, badRequestError(ErrCodeBadRequest, "limit must be between 1 and 500")
	}
	if filter.Offset < 0 {
		return ListAcademicGroupsResult{}, badRequestError(ErrCodeBadRequest, "offset must be >= 0")
	}
	limit := filter.Limit
	if limit == 0 {
		limit = 200
	}

	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return ListAcademicGroupsResult{}, err
	}

	tiersContain, noneKeys, err := buildTierFilterArgs(filter.Tiers)
	if err != nil {
		return ListAcademicGroupsResult{}, err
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

	rows, err := s.queries.ListAcademicGroups(ctx, db.ListAcademicGroupsParams{
		InstitutionTz:     s.institutionTZ(),
		TiersContain:      tiersContain,
		NoneKeys:          noneKeys,
		Lifecycle:         lifecycleArg,
		HasActiveStudents: filter.HasActiveStudents,
		SearchLike:        searchArg,
		ViewerRole:        string(viewer.ActiveRole),
		ViewerID:          pgUUID(viewer.PersonID),
		PageLimit:         int32(limit),
		PageOffset:        int32(filter.Offset),
	})
	if err != nil {
		return ListAcademicGroupsResult{}, fmt.Errorf("list academic groups: %w", err)
	}

	totalCount := 0
	if filter.Offset == 0 && len(rows) < limit {
		totalCount = len(rows)
	} else {
		cnt, cntErr := s.queries.CountFilteredAcademicGroups(ctx, db.CountFilteredAcademicGroupsParams{
			TiersContain:      tiersContain,
			NoneKeys:          noneKeys,
			Lifecycle:         lifecycleArg,
			InstitutionTz:     s.institutionTZ(),
			HasActiveStudents: filter.HasActiveStudents,
			SearchLike:        searchArg,
			ViewerRole:        string(viewer.ActiveRole),
			ViewerID:          pgUUID(viewer.PersonID),
		})
		if cntErr != nil {
			return ListAcademicGroupsResult{}, fmt.Errorf("count academic groups: %w", cntErr)
		}
		totalCount = int(cnt)
	}

	groups := make([]AcademicGroup, 0, len(rows))
	for _, r := range rows {
		g, mapErr := ToAcademicGroup(cfg.Levels, r.ID, r.AnchorID, r.CanonicalKey, r.Tiers, r.EffectiveFrom, r.EffectiveTo, r.ClosedAt, r.ActiveStudentCount, r.LifecycleState, r.CreatedAt, r.UpdatedAt)
		if mapErr != nil {
			return ListAcademicGroupsResult{}, mapErr
		}
		groups = append(groups, g)
	}
	return ListAcademicGroupsResult{
		Items:      groups,
		TotalCount: totalCount,
	}, nil
}

// ResolveAcademicGroupsByIDs resolves explicit academic group IDs within the caller's role-scoped visibility.
// Any ID that does not exist or is hidden from the caller's role is returned in MissingIDs.
func (s *Service) ResolveAcademicGroupsByIDs(ctx context.Context, viewer auth.SessionPrincipal, ids []uuid.UUID) (ResolveAcademicGroupsResult, error) {
	uniqueIDs := deduplicateUUIDs(ids)
	if len(uniqueIDs) == 0 {
		return ResolveAcademicGroupsResult{
			Items:      []AcademicGroup{},
			MissingIDs: []uuid.UUID{},
		}, nil
	}

	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return ResolveAcademicGroupsResult{}, err
	}

	rows, err := s.queries.ResolveAcademicGroupsByIDs(ctx, db.ResolveAcademicGroupsByIDsParams{
		InstitutionTz: s.institutionTZ(),
		Ids:           pgUUIDSlice(uniqueIDs),
		ViewerRole:    string(viewer.ActiveRole),
		ViewerID:      pgUUID(viewer.PersonID),
	})
	if err != nil {
		return ResolveAcademicGroupsResult{}, fmt.Errorf("resolve academic groups: %w", err)
	}

	items := make([]AcademicGroup, 0, len(rows))
	found := make(map[uuid.UUID]struct{}, len(rows))
	for _, r := range rows {
		g, mapErr := ToAcademicGroup(cfg.Levels, r.ID, r.AnchorID, r.CanonicalKey, r.Tiers, r.EffectiveFrom, r.EffectiveTo, r.ClosedAt, r.ActiveStudentCount, r.LifecycleState, r.CreatedAt, r.UpdatedAt)
		if mapErr != nil {
			return ResolveAcademicGroupsResult{}, mapErr
		}
		items = append(items, g)
		found[g.ID] = struct{}{}
	}

	missingIDs := make([]uuid.UUID, 0)
	for _, id := range uniqueIDs {
		if _, ok := found[id]; !ok {
			missingIDs = append(missingIDs, id)
		}
	}

	return ResolveAcademicGroupsResult{
		Items:      items,
		MissingIDs: missingIDs,
	}, nil
}

// GetAcademicGroupTierOptions computes live distinct tier values (plus has_none, none_count, value_counts)
// per hierarchy level filtered by all other active tier selections within the caller's role-scoped visibility.
func (s *Service) GetAcademicGroupTierOptions(ctx context.Context, viewer auth.SessionPrincipal, filter ListAcademicGroupsFilter) ([]TierLevelOptions, error) {
	if !isValidLifecycleFilter(filter.Lifecycle) {
		return nil, badRequestError(ErrCodeBadRequest, "Invalid lifecycle filter")
	}

	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return nil, err
	}
	levelCount := len(cfg.Levels)
	if levelCount == 0 {
		return []TierLevelOptions{}, nil
	}

	var lifecycleArg *string
	if trimmed := strings.TrimSpace(filter.Lifecycle); trimmed != "" && trimmed != LifecycleAll {
		lifecycleArg = &trimmed
	}

	tierRows, err := s.queries.ListAcademicGroupTiersForOptions(ctx, db.ListAcademicGroupTiersForOptionsParams{
		InstitutionTz: s.institutionTZ(),
		Lifecycle:     lifecycleArg,
		ViewerRole:    string(viewer.ActiveRole),
		ViewerID:      pgUUID(viewer.PersonID),
	})
	if err != nil {
		return nil, fmt.Errorf("list academic group tiers for options: %w", err)
	}

	normalizedFilters := normalizeFilterMap(filter.Tiers)
	levelIndex := make(map[string]int, levelCount)
	for i, lvl := range cfg.Levels {
		levelIndex[lvl.Key] = i
	}

	type activeFilter struct {
		idx    int
		key    string
		want   string
		isNone bool
	}
	activeFilters := make([]activeFilter, 0, len(normalizedFilters))
	var fullMask uint64
	unknownMismatch := false
	for k, want := range normalizedFilters {
		idx, ok := levelIndex[k]
		if !ok {
			if want != NoneTierSentinel {
				unknownMismatch = true
			}
			continue
		}
		fullMask |= uint64(1) << idx
		activeFilters = append(activeFilters, activeFilter{
			idx:    idx,
			key:    k,
			want:   want,
			isNone: want == NoneTierSentinel,
		})
	}

	noneCounts := make([]int, levelCount)
	distinctLower := make([]map[string]string, levelCount)
	valueCounts := make([]map[string]int, levelCount)
	for i := 0; i < levelCount; i++ {
		distinctLower[i] = make(map[string]string)
		valueCounts[i] = make(map[string]int)
	}

	if !unknownMismatch {
		rowTiers := make(map[string]string, levelCount)
		for _, raw := range tierRows {
			clear(rowTiers)
			if uErr := json.Unmarshal(raw, &rowTiers); uErr != nil {
				return nil, fmt.Errorf("decode academic group tiers: %w", uErr)
			}

			var matchMask uint64
			for _, af := range activeFilters {
				got := strings.TrimSpace(rowTiers[af.key])
				var matched bool
				if af.isNone {
					matched = got == ""
				} else {
					matched = got != "" && strings.EqualFold(got, af.want)
				}
				if matched {
					matchMask |= uint64(1) << af.idx
				}
			}

			for i, lvl := range cfg.Levels {
				requiredMask := fullMask &^ (uint64(1) << i)
				if (matchMask & requiredMask) != requiredMask {
					continue
				}
				val := strings.TrimSpace(rowTiers[lvl.Key])
				if val == "" {
					noneCounts[i]++
					continue
				}
				lower := strings.ToLower(val)
				display, exists := distinctLower[i][lower]
				if !exists {
					display = val
					distinctLower[i][lower] = display
				}
				valueCounts[i][display]++
			}
		}
	}

	result := make([]TierLevelOptions, 0, levelCount)
	for i, lvl := range cfg.Levels {
		values := make([]string, 0, len(distinctLower[i]))
		for _, displayVal := range distinctLower[i] {
			values = append(values, displayVal)
		}
		sort.Slice(values, func(a, b int) bool {
			la, lb := strings.ToLower(values[a]), strings.ToLower(values[b])
			if la == lb {
				return values[a] < values[b]
			}
			return la < lb
		})

		result = append(result, TierLevelOptions{
			Key:         lvl.Key,
			Label:       lvl.Label,
			Position:    lvl.Position,
			IsRequired:  lvl.IsRequired,
			HasNone:     noneCounts[i] > 0,
			NoneCount:   noneCounts[i],
			Values:      values,
			ValueCounts: valueCounts[i],
		})
	}
	return result, nil
}

// GetAcademicGroupBySlug resolves an AcademicGroup by trailing 8-char anchor_id (or UUID fallback)
// and enforces role-scoped visibility (403 for unallocated GUEST_INSTRUCTOR or non-member STUDENT).
func (s *Service) GetAcademicGroupBySlug(ctx context.Context, viewer auth.SessionPrincipal, slug string) (AcademicGroupDetail, error) {
	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return AcademicGroupDetail{}, err
	}

	group, err := s.resolveAcademicGroup(ctx, s.queries, cfg.Levels, slug)
	if err != nil {
		return AcademicGroupDetail{}, err
	}

	if err := ensureAcademicGroupVisible(ctx, s.queries, group.ID, viewer); err != nil {
		return AcademicGroupDetail{}, err
	}

	instRows, err := s.queries.ListAcademicGroupAllocatedInstructors(ctx, pgUUID(group.ID))
	if err != nil {
		return AcademicGroupDetail{}, fmt.Errorf("list academic group instructors: %w", err)
	}
	instructors := make([]AllocatedInstructor, 0, len(instRows))
	for _, r := range instRows {
		id, idErr := uuidFromPG(r.ID)
		if idErr != nil {
			return AcademicGroupDetail{}, fmt.Errorf("decode instructor id: %w", idErr)
		}
		instructors = append(instructors, AllocatedInstructor{
			ID:          id,
			Name:        r.Name,
			Email:       r.Email,
			EmployeeID:  r.EmployeeID,
			AllocatedAt: r.AllocatedAt.Time.UTC(),
		})
	}

	subjRows, err := s.queries.ListAcademicGroupSubjects(ctx, pgUUID(group.ID))
	if err != nil {
		return AcademicGroupDetail{}, fmt.Errorf("list academic group subjects: %w", err)
	}
	subjects := make([]GroupSubjectSummary, 0, len(subjRows))
	for _, r := range subjRows {
		id, idErr := uuidFromPG(r.ID)
		if idErr != nil {
			return AcademicGroupDetail{}, fmt.Errorf("decode subject id: %w", idErr)
		}
		subjects = append(subjects, GroupSubjectSummary{
			ID:          id,
			SubjectCode: r.SubjectCode,
			Name:        r.Name,
			MappedAt:    r.MappedAt.Time.UTC(),
		})
	}

	return AcademicGroupDetail{
		AcademicGroup: group,
		Instructors:   instructors,
		Subjects:      subjects,
	}, nil
}

// BulkCloseAcademicGroups sets closed_at and/or effective_to across OPEN academic_groups in explicit groupIDs.
func (s *Service) BulkCloseAcademicGroups(ctx context.Context, groupIDs []uuid.UUID, closeNow bool, effectiveTo *time.Time) (BulkCloseResult, error) {
	uniqueIDs := deduplicateUUIDs(groupIDs)
	if len(uniqueIDs) == 0 {
		return BulkCloseResult{}, badRequestError(ErrCodeBadRequest, "At least one academic_group_id is required")
	}
	if !closeNow && effectiveTo == nil {
		return BulkCloseResult{}, badRequestError(ErrCodeBadRequest, "effective_to is required when close_now is false")
	}

	today := s.businessToday()
	var effTo *time.Time
	if effectiveTo != nil {
		d := NormalizeDate(*effectiveTo)
		if !closeNow && !d.After(today) {
			return BulkCloseResult{}, badRequestError(ErrCodeBadRequest, "effective_to must be in the future when close_now is false")
		}
		if closeNow && d.After(today) {
			return BulkCloseResult{}, badRequestError(ErrCodeBadRequest, "effective_to cannot be in the future when close_now is true")
		}
		effTo = &d
	}

	var result BulkCloseResult
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		locked, err := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           pgUUIDSlice(uniqueIDs),
		})
		if err != nil {
			return fmt.Errorf("lock academic groups: %w", err)
		}
		if len(locked) != len(uniqueIDs) {
			return notFoundError("One or more academic groups were not found")
		}

		byID := make(map[uuid.UUID]db.LockAcademicGroupsByIDsRow, len(locked))
		for _, row := range locked {
			id, idErr := uuidFromPG(row.ID)
			if idErr != nil {
				return fmt.Errorf("decode locked group id: %w", idErr)
			}
			byID[id] = row
		}

		skipped := make([]uuid.UUID, 0)
		updated := 0
		for _, gid := range uniqueIDs {
			row := byID[gid]
			if row.LifecycleState != LifecycleOpen {
				skipped = append(skipped, gid)
				continue
			}
			if effTo != nil {
				effFrom := NormalizeDate(row.EffectiveFrom.Time)
				if effTo.Before(effFrom) {
					return badRequestError(ErrCodeInvalidDateRange, "effective_to cannot be before group effective_from")
				}
			}
			if updErr := qtx.CloseAcademicGroup(ctx, db.CloseAcademicGroupParams{
				ID:          pgUUID(gid),
				EffectiveTo: pgOptionalDate(effTo),
				SetClosedAt: closeNow,
			}); updErr != nil {
				return fmt.Errorf("close academic group %s: %w", gid, updErr)
			}
			updated++
		}
		result = BulkCloseResult{
			UpdatedCount: updated,
			SkippedIDs:   skipped,
		}
		return nil
	})
	if err != nil {
		return BulkCloseResult{}, err
	}
	return result, nil
}

// UpdateAcademicGroup updates lifecycle dates or explicit close/reopen state of an AcademicGroup.
func (s *Service) UpdateAcademicGroup(ctx context.Context, slug string, input UpdateAcademicGroupInput) (AcademicGroup, error) {
	if input.EffectiveTo != nil && input.ClearEffectiveTo {
		return AcademicGroup{}, badRequestError(ErrCodeBadRequest, "effective_to and clear_effective_to are mutually exclusive")
	}
	if input.CloseNow && input.ClearClosedAt {
		return AcademicGroup{}, badRequestError(ErrCodeBadRequest, "close_now and clear_closed_at are mutually exclusive")
	}

	var updated AcademicGroup
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		cfg, cfgErr := s.loadHierarchyConfig(ctx, qtx)
		if cfgErr != nil {
			return cfgErr
		}
		existing, err := s.resolveAcademicGroup(ctx, qtx, cfg.Levels, slug)
		if err != nil {
			return err
		}

		locked, lockErr := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: s.institutionTZ(),
			Ids:           []pgtype.UUID{pgUUID(existing.ID)},
		})
		if lockErr != nil {
			return fmt.Errorf("lock academic group: %w", lockErr)
		}
		if len(locked) != 1 {
			return notFoundError("Academic group not found")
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

		row, updErr := qtx.UpdateAcademicGroup(ctx, db.UpdateAcademicGroupParams{
			EffectiveFrom: pgDate(effFrom),
			EffectiveTo:   pgOptionalDate(effTo),
			ClearClosedAt: input.ClearClosedAt,
			SetClosedAt:   input.CloseNow,
			ID:            pgUUID(existing.ID),
			InstitutionTz: s.institutionTZ(),
		})
		if updErr != nil {
			return fmt.Errorf("update academic group: %w", updErr)
		}

		mapped, mapErr := ToAcademicGroup(cfg.Levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
		if mapErr != nil {
			return mapErr
		}
		updated = mapped
		return nil
	})
	if err != nil {
		return AcademicGroup{}, err
	}
	return updated, nil
}

// GetWorkspaceSummary returns role-scoped workspace entity counts and business_today in INSTITUTION_TIMEZONE.
func (s *Service) GetWorkspaceSummary(ctx context.Context, viewer auth.SessionPrincipal) (WorkspaceSummary, error) {
	row, err := s.queries.GetWorkspaceSummary(ctx, db.GetWorkspaceSummaryParams{
		InstitutionTz: s.institutionTZ(),
		ViewerRole:    string(viewer.ActiveRole),
		ViewerID:      pgUUID(viewer.PersonID),
	})
	if err != nil {
		return WorkspaceSummary{}, fmt.Errorf("get workspace summary: %w", err)
	}

	var subjectCount *int
	if row.SubjectCount >= 0 {
		v := int(row.SubjectCount)
		subjectCount = &v
	}
	var personCount *int
	if row.PersonCount >= 0 {
		v := int(row.PersonCount)
		personCount = &v
	}

	return WorkspaceSummary{
		HierarchyConfigured: row.HierarchyConfigured,
		BusinessToday:       NormalizeDate(row.BusinessToday.Time),
		AcademicGroupCount:  int(row.AcademicGroupCount),
		SpecialGroupCount:   int(row.SpecialGroupCount),
		SessionCount:        int(row.SessionCount),
		SubjectCount:        subjectCount,
		PersonCount:         personCount,
	}, nil
}

// BulkAssignInstructors allocates ACTIVE GUEST_INSTRUCTOR persons across explicit academic_group_ids.
func (s *Service) BulkAssignInstructors(ctx context.Context, groupIDs, instructorIDs []uuid.UUID) (int, error) {
	uniqueGroups := deduplicateUUIDs(groupIDs)
	uniqueInstructors := deduplicateUUIDs(instructorIDs)
	if len(uniqueGroups) == 0 {
		return 0, badRequestError(ErrCodeBadRequest, "At least one academic_group_id is required")
	}
	if len(uniqueInstructors) == 0 {
		return 0, badRequestError(ErrCodeBadRequest, "At least one instructor_id is required")
	}

	assignedCount := 0
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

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

		for _, instID := range uniqueInstructors {
			if valErr := validatePersonHasActiveRole(ctx, qtx, instID, auth.RoleGuestInstructor); valErr != nil {
				return valErr
			}
		}

		for _, gid := range uniqueGroups {
			for _, instID := range uniqueInstructors {
				if upErr := qtx.UpsertAcademicGroupInstructorAllocation(ctx, db.UpsertAcademicGroupInstructorAllocationParams{
					AcademicGroupID: pgUUID(gid),
					InstructorID:    pgUUID(instID),
				}); upErr != nil {
					return fmt.Errorf("allocate instructor %s to group %s: %w", instID, gid, upErr)
				}
				assignedCount++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return assignedCount, nil
}

// RevokeAcademicGroupInstructor revokes an instructor's active allocation on the academic group.
func (s *Service) RevokeAcademicGroupInstructor(ctx context.Context, slug string, instructorID uuid.UUID) error {
	cfg, err := s.loadHierarchyConfig(ctx, s.queries)
	if err != nil {
		return err
	}
	group, err := s.resolveAcademicGroup(ctx, s.queries, cfg.Levels, slug)
	if err != nil {
		return err
	}
	if err := s.queries.RevokeAcademicGroupInstructorAllocation(ctx, db.RevokeAcademicGroupInstructorAllocationParams{
		AcademicGroupID: pgUUID(group.ID),
		InstructorID:    pgUUID(instructorID),
	}); err != nil {
		return fmt.Errorf("revoke academic group instructor: %w", err)
	}
	return nil
}

// ResolveAcademicGroupIDBySlug resolves an academic group's UUID from its canonical slug or UUID without loading detail joins.
func (s *Service) ResolveAcademicGroupIDBySlug(ctx context.Context, slug string) (uuid.UUID, error) {
	if anchor, ok := ExtractTrailingAnchorID(slug); ok {
		row, err := s.queries.GetAcademicGroupByAnchorID(ctx, db.GetAcademicGroupByAnchorIDParams{
			AnchorID:      anchor,
			InstitutionTz: s.institutionTZ(),
		})
		if err == nil {
			return uuidFromPG(row.ID)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, fmt.Errorf("lookup academic group by anchor: %w", err)
		}
	}

	if uid, parseErr := uuid.Parse(strings.TrimSpace(slug)); parseErr == nil {
		row, err := s.queries.GetAcademicGroupByID(ctx, db.GetAcademicGroupByIDParams{
			ID:            pgUUID(uid),
			InstitutionTz: s.institutionTZ(),
		})
		if err == nil {
			return uuidFromPG(row.ID)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, fmt.Errorf("lookup academic group by id: %w", err)
		}
	}

	return uuid.Nil, notFoundError("Academic group not found")
}

func (s *Service) resolveAcademicGroup(ctx context.Context, q *db.Queries, levels []HierarchyLevel, slug string) (AcademicGroup, error) {
	if anchor, ok := ExtractTrailingAnchorID(slug); ok {
		row, err := q.GetAcademicGroupByAnchorID(ctx, db.GetAcademicGroupByAnchorIDParams{
			AnchorID:      anchor,
			InstitutionTz: s.institutionTZ(),
		})
		if err == nil {
			return ToAcademicGroup(levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return AcademicGroup{}, fmt.Errorf("lookup academic group by anchor: %w", err)
		}
	}

	if uid, parseErr := uuid.Parse(strings.TrimSpace(slug)); parseErr == nil {
		row, err := q.GetAcademicGroupByID(ctx, db.GetAcademicGroupByIDParams{
			ID:            pgUUID(uid),
			InstitutionTz: s.institutionTZ(),
		})
		if err == nil {
			return ToAcademicGroup(levels, row.ID, row.AnchorID, row.CanonicalKey, row.Tiers, row.EffectiveFrom, row.EffectiveTo, row.ClosedAt, row.ActiveStudentCount, row.LifecycleState, row.CreatedAt, row.UpdatedAt)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return AcademicGroup{}, fmt.Errorf("lookup academic group by id: %w", err)
		}
	}

	return AcademicGroup{}, notFoundError("Academic group not found")
}

func ensureAcademicGroupVisible(ctx context.Context, q *db.Queries, groupID uuid.UUID, viewer auth.SessionPrincipal) error {
	switch viewer.ActiveRole {
	case auth.RoleAdmin, auth.RoleManagement, auth.RoleFaculty:
		return nil
	case auth.RoleGuestInstructor:
		ok, err := q.HasActiveAcademicInstructorAllocation(ctx, db.HasActiveAcademicInstructorAllocationParams{
			AcademicGroupID: pgUUID(groupID),
			InstructorID:    pgUUID(viewer.PersonID),
		})
		if err != nil {
			return fmt.Errorf("check academic group allocation: %w", err)
		}
		if !ok {
			return forbiddenError("Instructor is not allocated to this academic group")
		}
		return nil
	case auth.RoleStudent:
		ok, err := q.HasAnyAcademicGroupMembership(ctx, db.HasAnyAcademicGroupMembershipParams{
			AcademicGroupID: pgUUID(groupID),
			StudentID:       pgUUID(viewer.PersonID),
		})
		if err != nil {
			return fmt.Errorf("check academic group membership: %w", err)
		}
		if !ok {
			return forbiddenError("Student is not a member of this academic group")
		}
		return nil
	default:
		return forbiddenError("Insufficient permissions")
	}
}

// BuildAcademicGroupTiers normalizes raw tier values against hierarchy levels and returns
// display tiers, lowercased tiers, and the lossless key-sorted canonical_key (omitting blank/nil optional tiers).
func BuildAcademicGroupTiers(levels []HierarchyLevel, raw map[string]*string) (map[string]*string, map[string]*string, string, error) {
	known := make(map[string]struct{}, len(levels))
	normalizedIn := make(map[string]*string, len(raw))
	for _, lvl := range levels {
		known[lvl.Key] = struct{}{}
	}
	for k, v := range raw {
		lk := strings.ToLower(strings.TrimSpace(k))
		if _, ok := known[lk]; !ok {
			return nil, nil, "", badRequestError(ErrCodeInvalidTierKey, fmt.Sprintf("Unknown tier key %q", k))
		}
		normalizedIn[lk] = v
	}

	tiersDisplay := make(map[string]*string, len(levels))
	tiersLower := make(map[string]*string, len(levels))
	type canonicalPart struct {
		key     string
		segment string
	}
	parts := make([]canonicalPart, 0, len(levels))

	for _, lvl := range levels {
		trimmed := trimOptionalString(normalizedIn[lvl.Key])
		if trimmed != nil && strings.EqualFold(*trimmed, NoneTierSentinel) {
			trimmed = nil
		}
		if trimmed == nil {
			if lvl.IsRequired {
				return nil, nil, "", badRequestError(ErrCodeRequiredTierMissing, fmt.Sprintf("Required tier %q is missing", lvl.Key))
			}
			tiersDisplay[lvl.Key] = nil
			tiersLower[lvl.Key] = nil
			continue
		}
		lower := strings.ToLower(*trimmed)
		tiersDisplay[lvl.Key] = trimmed
		tiersLower[lvl.Key] = &lower
		parts = append(parts, canonicalPart{
			key:     lvl.Key,
			segment: encodeCanonicalSegment(lvl.Key, lower),
		})
	}

	sort.Slice(parts, func(i, j int) bool {
		return parts[i].key < parts[j].key
	})
	segments := make([]string, len(parts))
	for i, p := range parts {
		segments[i] = p.segment
	}

	return tiersDisplay, tiersLower, strings.Join(segments, "|"), nil
}

// BuildAcademicGroupSearchText builds the position-ordered lowercase search_text for an
// AcademicGroup by joining non-empty tier values in hierarchy position order plus anchorID.
func BuildAcademicGroupSearchText(levels []HierarchyLevel, tiers map[string]*string, anchorID string) string {
	ordered := make([]HierarchyLevel, len(levels))
	copy(ordered, levels)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Position == ordered[j].Position {
			return ordered[i].Key < ordered[j].Key
		}
		return ordered[i].Position < ordered[j].Position
	})

	parts := make([]string, 0, len(ordered)+1)
	for _, lvl := range ordered {
		val := tiers[lvl.Key]
		if val == nil {
			continue
		}
		trimmed := strings.TrimSpace(*val)
		if trimmed != "" {
			parts = append(parts, strings.ToLower(trimmed))
		}
	}
	if trimmedAnchor := strings.ToLower(strings.TrimSpace(anchorID)); trimmedAnchor != "" {
		parts = append(parts, trimmedAnchor)
	}
	return strings.Join(parts, " ")
}

func normalizeFilterMap(raw map[string]string) map[string]string {
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		lk := strings.ToLower(strings.TrimSpace(k))
		tv := strings.TrimSpace(v)
		if lk == "" || tv == "" {
			continue
		}
		if strings.EqualFold(tv, NoneTierSentinel) || strings.EqualFold(tv, "(none)") {
			out[lk] = NoneTierSentinel
		} else {
			out[lk] = strings.ToLower(tv)
		}
	}
	return out
}

func buildTierFilterArgs(raw map[string]string) ([]byte, []string, error) {
	norm := normalizeFilterMap(raw)
	contain := make(map[string]string)
	noneKeys := make([]string, 0)
	for k, v := range norm {
		if v == NoneTierSentinel {
			noneKeys = append(noneKeys, k)
		} else {
			contain[k] = v
		}
	}
	sort.Strings(noneKeys)

	var containBytes []byte
	if len(contain) > 0 {
		rawBytes, err := json.Marshal(contain)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal tier filter: %w", err)
		}
		containBytes = rawBytes
	}
	return containBytes, noneKeys, nil
}

// ToAcademicGroup maps a database academic_groups row into the canonical domain AcademicGroup.
func ToAcademicGroup(
	levels []HierarchyLevel,
	pgID pgtype.UUID,
	anchorID, canonicalKey string,
	rawTiers []byte,
	effFrom, effTo pgtype.Date,
	closedAt pgtype.Timestamptz,
	activeStudentCount int32,
	lifecycleState string,
	createdAt, updatedAt pgtype.Timestamptz,
) (AcademicGroup, error) {
	id, err := uuidFromPG(pgID)
	if err != nil {
		return AcademicGroup{}, fmt.Errorf("decode academic group id: %w", err)
	}
	tiers, err := decodeTiersJSON(rawTiers)
	if err != nil {
		return AcademicGroup{}, err
	}
	label := FormatGroupLabel(levels, tiers)
	if label == "" {
		label = canonicalKey
	}
	return AcademicGroup{
		ID:                 id,
		AnchorID:           anchorID,
		Slug:               FormatGroupSlug(levels, tiers, anchorID),
		Label:              label,
		CanonicalKey:       canonicalKey,
		Tiers:              tiers,
		EffectiveFrom:      NormalizeDate(effFrom.Time),
		EffectiveTo:        dateFromPG(effTo),
		ClosedAt:           optionalTimestamptzFromPG(closedAt),
		ActiveStudentCount: int(activeStudentCount),
		LifecycleState:     lifecycleState,
		CreatedAt:          createdAt.Time.UTC(),
		UpdatedAt:          updatedAt.Time.UTC(),
	}, nil
}
