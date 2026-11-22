DROP INDEX IF EXISTS idx_person_roles_role;
DROP INDEX IF EXISTS idx_academic_groups_eff_bounds;
DROP INDEX IF EXISTS idx_academic_groups_open_indefinite;
DROP INDEX IF EXISTS idx_academic_groups_search_trgm;

CREATE INDEX idx_academic_groups_canonical_trgm
    ON academic_groups USING GIN (canonical_key gin_trgm_ops);

ALTER TABLE academic_groups
    DROP COLUMN IF EXISTS search_text;

DROP INDEX IF EXISTS uq_academic_hierarchy_term;
DROP INDEX IF EXISTS uq_academic_hierarchy_intake;

ALTER TABLE academic_hierarchy_levels
    DROP COLUMN IF EXISTS tier_role;
