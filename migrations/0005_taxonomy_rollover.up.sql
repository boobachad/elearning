ALTER TABLE academic_hierarchy_levels
    ADD COLUMN tier_role TEXT NOT NULL DEFAULT 'STRUCTURAL'
    CHECK (tier_role IN ('STRUCTURAL', 'INTAKE', 'TERM'));

UPDATE academic_hierarchy_levels
SET tier_role = 'INTAKE'
WHERE lower(key) = 'batch';

CREATE UNIQUE INDEX uq_academic_hierarchy_intake
    ON academic_hierarchy_levels (tier_role)
    WHERE tier_role = 'INTAKE';

CREATE UNIQUE INDEX uq_academic_hierarchy_term
    ON academic_hierarchy_levels (tier_role)
    WHERE tier_role = 'TERM';

ALTER TABLE academic_groups
    ADD COLUMN search_text TEXT NOT NULL DEFAULT '';

-- Backfill lossless key-sorted non-empty canonical_key and position-ordered search_text.
UPDATE academic_groups ag
SET
    canonical_key = COALESCE((
        SELECT string_agg(
            lower(kv.key) || '=' || (
                SELECT COALESCE(string_agg(
                    CASE
                        WHEN b = 32 THEN '+'
                        WHEN (b BETWEEN 48 AND 57)
                          OR (b BETWEEN 65 AND 90)
                          OR (b BETWEEN 97 AND 122)
                          OR b IN (45, 46, 95, 126)
                        THEN chr(b)
                        ELSE '%' || upper(lpad(to_hex(b), 2, '0'))
                    END,
                    '' ORDER BY idx
                ), '')
                FROM (
                    SELECT idx, get_byte(raw_bytes, idx) AS b
                    FROM (SELECT convert_to(btrim(kv.value), 'UTF8') AS raw_bytes) rb,
                         generate_series(0, octet_length(rb.raw_bytes) - 1) AS idx
                ) enc
            ),
            '|' ORDER BY lower(kv.key) COLLATE "C" ASC
        )
        FROM jsonb_each_text(ag.tiers_lower) AS kv(key, value)
        WHERE kv.value IS NOT NULL AND btrim(kv.value) <> ''
    ), ''),
    search_text = trim(
        concat_ws(
            ' ',
            (
                SELECT string_agg(
                    lower(btrim(ag.tiers_lower ->> ahl.key)),
                    ' ' ORDER BY ahl.position ASC
                )
                FROM academic_hierarchy_levels ahl
                WHERE ag.tiers_lower ->> ahl.key IS NOT NULL
                  AND btrim(ag.tiers_lower ->> ahl.key) <> ''
            ),
            lower(ag.anchor_id)
        )
    );

DROP INDEX IF EXISTS idx_academic_groups_canonical_trgm;
CREATE INDEX idx_academic_groups_search_trgm
    ON academic_groups USING GIN (search_text gin_trgm_ops);

CREATE INDEX idx_academic_groups_open_indefinite
    ON academic_groups (effective_from)
    WHERE effective_to IS NULL;

CREATE INDEX idx_academic_groups_eff_bounds
    ON academic_groups (effective_from, effective_to)
    WHERE effective_to IS NOT NULL;

CREATE INDEX idx_person_roles_role
    ON person_roles (role, person_id);
