-- name: ListAcademicHierarchyLevels :many
SELECT id, position, key, label, is_required, tier_role, created_at
FROM academic_hierarchy_levels
ORDER BY position ASC;

-- name: CountAcademicGroups :one
SELECT count(*)::bigint
FROM academic_groups;

-- name: CountGroupsPerTierKey :many
SELECT
    kv.key::text AS tier_key,
    count(*)::bigint AS non_null_count
FROM academic_groups ag
CROSS JOIN LATERAL jsonb_each_text(ag.tiers_lower) AS kv(key, value)
WHERE kv.value IS NOT NULL
  AND btrim(kv.value) <> ''
GROUP BY kv.key;

-- name: CountGroupsWithNonNullTierKey :one
SELECT count(*)::bigint
FROM academic_groups
WHERE tiers_lower ->> sqlc.arg(tier_key)::text IS NOT NULL
  AND btrim(tiers_lower ->> sqlc.arg(tier_key)::text) <> '';

-- name: CountGroupsWithNullTierKey :one
SELECT count(*)::bigint
FROM academic_groups
WHERE tiers_lower ->> sqlc.arg(tier_key)::text IS NULL
   OR btrim(tiers_lower ->> sqlc.arg(tier_key)::text) = '';

-- name: ClearAcademicHierarchyLevels :exec
DELETE FROM academic_hierarchy_levels;

-- name: InsertAcademicHierarchyLevel :one
INSERT INTO academic_hierarchy_levels (id, position, key, label, is_required, tier_role, created_at)
VALUES (
    COALESCE(sqlc.narg(id)::uuid, gen_random_uuid()),
    $1,
    $2,
    $3,
    $4,
    $5,
    COALESCE(sqlc.narg(created_at)::timestamptz, now())
)
RETURNING id, position, key, label, is_required, tier_role, created_at;

-- name: RebuildAcademicGroupSearchTexts :exec
UPDATE academic_groups ag
SET search_text = trim(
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

-- name: CreateAcademicGroup :one
INSERT INTO academic_groups (anchor_id, canonical_key, search_text, tiers, tiers_lower, effective_from, effective_to)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING
    id,
    anchor_id,
    canonical_key,
    tiers,
    tiers_lower,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at;

-- name: GetAcademicGroupByAnchorID :one
SELECT
    id,
    anchor_id,
    canonical_key,
    tiers,
    tiers_lower,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at
FROM academic_groups
WHERE anchor_id = $1;

-- name: GetAcademicGroupByID :one
SELECT
    id,
    anchor_id,
    canonical_key,
    tiers,
    tiers_lower,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at
FROM academic_groups
WHERE id = $1;

-- name: GetAcademicGroupByCanonicalKey :one
SELECT
    id,
    anchor_id,
    canonical_key,
    tiers,
    tiers_lower,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at
FROM academic_groups
WHERE canonical_key = $1;

-- name: ListAcademicGroups :many
SELECT
    ag.id,
    ag.anchor_id,
    ag.canonical_key,
    ag.tiers,
    ag.tiers_lower,
    ag.effective_from,
    ag.effective_to,
    CASE
        WHEN CURRENT_DATE < ag.effective_from THEN 'NOT_STARTED'
        WHEN ag.effective_to IS NOT NULL AND CURRENT_DATE > ag.effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    ag.created_at,
    ag.updated_at,
    COUNT(*) OVER()::bigint AS total_count
FROM academic_groups ag
WHERE (sqlc.narg(tiers_contain)::jsonb IS NULL OR ag.tiers_lower @> sqlc.narg(tiers_contain)::jsonb)
  AND (
      cardinality(sqlc.arg(none_keys)::text[]) = 0
      OR NOT EXISTS (
          SELECT 1
          FROM unnest(sqlc.arg(none_keys)::text[]) AS nk(key)
          WHERE ag.tiers_lower ->> nk.key IS NOT NULL
      )
  )
  AND (
      sqlc.narg(lifecycle)::text IS NULL
      OR sqlc.narg(lifecycle)::text = 'ALL'
      OR (
          sqlc.narg(lifecycle)::text = 'OPEN'
          AND (
              (ag.effective_to IS NULL AND ag.effective_from <= CURRENT_DATE)
              OR (ag.effective_to IS NOT NULL AND ag.effective_from <= CURRENT_DATE AND ag.effective_to >= CURRENT_DATE)
          )
      )
      OR (
          sqlc.narg(lifecycle)::text = 'NOT_STARTED'
          AND ag.effective_from > CURRENT_DATE
      )
      OR (
          sqlc.narg(lifecycle)::text = 'CLOSED'
          AND ag.effective_to IS NOT NULL
          AND ag.effective_to < CURRENT_DATE
      )
  )
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR ag.search_text ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  )
  AND (
      sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
      OR (
          sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
          AND EXISTS (
              SELECT 1
              FROM academic_group_instructor_allocations agia
              WHERE agia.academic_group_id = ag.id
                AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                AND agia.revoked_at IS NULL
          )
      )
      OR (
          sqlc.arg(viewer_role)::text = 'STUDENT'
          AND EXISTS (
              SELECT 1
              FROM academic_group_memberships agm
              WHERE agm.academic_group_id = ag.id
                AND agm.student_id = sqlc.arg(viewer_id)::uuid
          )
      )
  )
ORDER BY ag.search_text ASC, ag.created_at ASC, ag.id ASC
LIMIT sqlc.arg(page_limit)::int OFFSET sqlc.arg(page_offset)::int;

-- name: CountFilteredAcademicGroups :one
SELECT COUNT(*)::bigint AS total_count
FROM academic_groups ag
WHERE (sqlc.narg(tiers_contain)::jsonb IS NULL OR ag.tiers_lower @> sqlc.narg(tiers_contain)::jsonb)
  AND (
      cardinality(sqlc.arg(none_keys)::text[]) = 0
      OR NOT EXISTS (
          SELECT 1
          FROM unnest(sqlc.arg(none_keys)::text[]) AS nk(key)
          WHERE ag.tiers_lower ->> nk.key IS NOT NULL
      )
  )
  AND (
      sqlc.narg(lifecycle)::text IS NULL
      OR sqlc.narg(lifecycle)::text = 'ALL'
      OR (
          sqlc.narg(lifecycle)::text = 'OPEN'
          AND (
              (ag.effective_to IS NULL AND ag.effective_from <= CURRENT_DATE)
              OR (ag.effective_to IS NOT NULL AND ag.effective_from <= CURRENT_DATE AND ag.effective_to >= CURRENT_DATE)
          )
      )
      OR (
          sqlc.narg(lifecycle)::text = 'NOT_STARTED'
          AND ag.effective_from > CURRENT_DATE
      )
      OR (
          sqlc.narg(lifecycle)::text = 'CLOSED'
          AND ag.effective_to IS NOT NULL
          AND ag.effective_to < CURRENT_DATE
      )
  )
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR ag.search_text ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  )
  AND (
      sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
      OR (
          sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
          AND EXISTS (
              SELECT 1
              FROM academic_group_instructor_allocations agia
              WHERE agia.academic_group_id = ag.id
                AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                AND agia.revoked_at IS NULL
          )
      )
      OR (
          sqlc.arg(viewer_role)::text = 'STUDENT'
          AND EXISTS (
              SELECT 1
              FROM academic_group_memberships agm
              WHERE agm.academic_group_id = ag.id
                AND agm.student_id = sqlc.arg(viewer_id)::uuid
          )
      )
  );

-- name: ListAcademicGroupTiersForOptions :many
SELECT ag.tiers
FROM academic_groups ag
WHERE (
    sqlc.narg(lifecycle)::text IS NULL
    OR sqlc.narg(lifecycle)::text = 'ALL'
    OR (
        sqlc.narg(lifecycle)::text = 'OPEN'
        AND ag.effective_from <= CURRENT_DATE
        AND (ag.effective_to IS NULL OR ag.effective_to >= CURRENT_DATE)
    )
    OR (
        sqlc.narg(lifecycle)::text = 'CLOSED'
        AND ag.effective_to IS NOT NULL
        AND ag.effective_to < CURRENT_DATE
    )
    OR (
        sqlc.narg(lifecycle)::text = 'NOT_STARTED'
        AND ag.effective_from > CURRENT_DATE
    )
)
AND (
    sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
    OR (
        sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
        AND EXISTS (
            SELECT 1 FROM academic_group_instructor_allocations agia
            WHERE agia.academic_group_id = ag.id
              AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
              AND agia.revoked_at IS NULL
        )
    )
    OR (
        sqlc.arg(viewer_role)::text = 'STUDENT'
        AND EXISTS (
            SELECT 1 FROM academic_group_memberships agm
            WHERE agm.academic_group_id = ag.id
              AND agm.student_id = sqlc.arg(viewer_id)::uuid
        )
    )
);

-- name: ResolveAcademicGroupsByIDs :many
SELECT
    ag.id,
    ag.anchor_id,
    ag.canonical_key,
    ag.tiers,
    ag.tiers_lower,
    ag.effective_from,
    ag.effective_to,
    CASE
        WHEN CURRENT_DATE < ag.effective_from THEN 'NOT_STARTED'
        WHEN ag.effective_to IS NOT NULL AND CURRENT_DATE > ag.effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    ag.created_at,
    ag.updated_at
FROM academic_groups ag
WHERE ag.id = ANY(sqlc.arg(ids)::uuid[])
  AND (
      sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
      OR (
          sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
          AND EXISTS (
              SELECT 1
              FROM academic_group_instructor_allocations agia
              WHERE agia.academic_group_id = ag.id
                AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                AND agia.revoked_at IS NULL
          )
      )
      OR (
          sqlc.arg(viewer_role)::text = 'STUDENT'
          AND EXISTS (
              SELECT 1
              FROM academic_group_memberships agm
              WHERE agm.academic_group_id = ag.id
                AND agm.student_id = sqlc.arg(viewer_id)::uuid
          )
      )
  )
ORDER BY ag.search_text ASC, ag.created_at ASC;

-- name: LockAcademicGroupsByIDs :many
SELECT
    id,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state
FROM academic_groups
WHERE id = ANY(sqlc.arg(ids)::uuid[])
FOR UPDATE;

-- name: UpdateAcademicGroupEffectiveTo :exec
UPDATE academic_groups
SET effective_to = $2,
    updated_at = now()
WHERE id = $1;

-- name: HasActiveAcademicInstructorAllocation :one
SELECT EXISTS (
    SELECT 1
    FROM academic_group_instructor_allocations
    WHERE academic_group_id = $1
      AND instructor_id = $2
      AND revoked_at IS NULL
) AS allocated;

-- name: HasAnyAcademicGroupMembership :one
SELECT EXISTS (
    SELECT 1
    FROM academic_group_memberships
    WHERE academic_group_id = $1
      AND student_id = $2
) AS is_member;

-- name: ListAcademicGroupAllocatedInstructors :many
SELECT
    p.id,
    p.name,
    p.email,
    ea.employee_id,
    agia.allocated_at
FROM academic_group_instructor_allocations agia
JOIN persons p ON p.id = agia.instructor_id
LEFT JOIN employee_affiliations ea ON ea.person_id = p.id
WHERE agia.academic_group_id = $1
  AND agia.revoked_at IS NULL
ORDER BY lower(p.name) ASC;

-- name: ListAcademicGroupSubjects :many
SELECT
    s.id,
    s.subject_code,
    s.name,
    sag.mapped_at
FROM subject_academic_groups sag
JOIN subjects s ON s.id = sag.subject_id
WHERE sag.academic_group_id = $1
ORDER BY lower(s.subject_code) ASC;

-- name: GetAcademicGroupRoster :many
SELECT
    agm.id AS membership_id,
    agm.student_id,
    p.name,
    p.email,
    COALESCE(sa.enrollment_number, '')::text AS enrollment_number,
    agm.started_at,
    agm.ended_at,
    (agm.ended_at IS NULL)::boolean AS is_active
FROM academic_group_memberships agm
JOIN persons p ON p.id = agm.student_id
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
WHERE agm.academic_group_id = $1
ORDER BY (agm.ended_at IS NULL) DESC, agm.started_at DESC, lower(p.name) ASC;

-- name: GetActiveStudentMembershipForUpdate :one
SELECT id, academic_group_id, student_id, started_at, ended_at, created_at
FROM academic_group_memberships
WHERE student_id = $1
  AND ended_at IS NULL
FOR UPDATE;

-- name: CreateStudentMembership :one
INSERT INTO academic_group_memberships (academic_group_id, student_id, started_at, ended_at)
VALUES ($1, $2, $3, NULL)
RETURNING id, academic_group_id, student_id, started_at, ended_at, created_at;

-- name: CloseStudentMembership :one
UPDATE academic_group_memberships
SET ended_at = $2
WHERE id = $1
  AND ended_at IS NULL
RETURNING id, academic_group_id, student_id, started_at, ended_at, created_at;

-- name: CorrectStudentMembershipGroup :one
UPDATE academic_group_memberships
SET academic_group_id = $2
WHERE id = $1
  AND ended_at IS NULL
RETURNING id, academic_group_id, student_id, started_at, ended_at, created_at;

-- name: CreateSpecialGroup :one
INSERT INTO special_groups (anchor_id, name, description, effective_from, effective_to)
VALUES ($1, $2, $3, $4, $5)
RETURNING
    id,
    anchor_id,
    name,
    description,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at;

-- name: GetSpecialGroupByAnchorID :one
SELECT
    id,
    anchor_id,
    name,
    description,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at
FROM special_groups
WHERE anchor_id = $1;

-- name: GetSpecialGroupByID :one
SELECT
    id,
    anchor_id,
    name,
    description,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at
FROM special_groups
WHERE id = $1;

-- name: ListSpecialGroups :many
SELECT
    sg.id,
    sg.anchor_id,
    sg.name,
    sg.description,
    sg.effective_from,
    sg.effective_to,
    CASE
        WHEN CURRENT_DATE < sg.effective_from THEN 'NOT_STARTED'
        WHEN sg.effective_to IS NOT NULL AND CURRENT_DATE > sg.effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    sg.created_at,
    sg.updated_at
FROM special_groups sg
WHERE (
      sqlc.narg(lifecycle)::text IS NULL
      OR sqlc.narg(lifecycle)::text = 'ALL'
      OR (
          CASE
              WHEN CURRENT_DATE < sg.effective_from THEN 'NOT_STARTED'
              WHEN sg.effective_to IS NOT NULL AND CURRENT_DATE > sg.effective_to THEN 'CLOSED'
              ELSE 'OPEN'
          END
      ) = sqlc.narg(lifecycle)::text
  )
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR sg.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR COALESCE(sg.description, '') ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  )
  AND (
      sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
      OR (
          sqlc.arg(viewer_role)::text IN ('FACULTY', 'GUEST_INSTRUCTOR')
          AND EXISTS (
              SELECT 1
              FROM special_group_instructor_allocations sgia
              WHERE sgia.special_group_id = sg.id
                AND sgia.instructor_id = sqlc.arg(viewer_id)::uuid
                AND sgia.revoked_at IS NULL
          )
      )
      OR (
          sqlc.arg(viewer_role)::text = 'STUDENT'
          AND EXISTS (
              SELECT 1
              FROM special_group_memberships sgm
              WHERE sgm.special_group_id = sg.id
                AND sgm.person_id = sqlc.arg(viewer_id)::uuid
          )
      )
  )
ORDER BY lower(sg.name) ASC, sg.created_at ASC;

-- name: UpdateSpecialGroup :one
UPDATE special_groups
SET name = $2,
    description = $3,
    effective_from = $4,
    effective_to = $5,
    updated_at = now()
WHERE id = $1
RETURNING
    id,
    anchor_id,
    name,
    description,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at;

-- name: CloseSpecialGroup :one
UPDATE special_groups
SET effective_to = $2,
    updated_at = now()
WHERE id = $1
RETURNING
    id,
    anchor_id,
    name,
    description,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at;

-- name: HasActiveSpecialInstructorAllocation :one
SELECT EXISTS (
    SELECT 1
    FROM special_group_instructor_allocations
    WHERE special_group_id = $1
      AND instructor_id = $2
      AND revoked_at IS NULL
) AS allocated;

-- name: HasActiveSpecialGroupMembership :one
SELECT EXISTS (
    SELECT 1
    FROM special_group_memberships
    WHERE special_group_id = $1
      AND person_id = $2
) AS is_member;

-- name: ListSpecialGroupMembers :many
SELECT
    p.id AS person_id,
    p.name,
    p.email,
    sa.enrollment_number,
    ea.employee_id,
    sgm.joined_at
FROM special_group_memberships sgm
JOIN persons p ON p.id = sgm.person_id
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
LEFT JOIN employee_affiliations ea ON ea.person_id = p.id
WHERE sgm.special_group_id = $1
ORDER BY lower(p.name) ASC;

-- name: AddSpecialGroupMember :exec
INSERT INTO special_group_memberships (special_group_id, person_id)
VALUES ($1, $2)
ON CONFLICT (special_group_id, person_id) DO NOTHING;

-- name: RemoveSpecialGroupMember :exec
DELETE FROM special_group_memberships
WHERE special_group_id = $1
  AND person_id = $2;

-- name: ListSpecialGroupInstructors :many
SELECT
    p.id,
    p.name,
    p.email,
    ea.employee_id,
    sgia.allocated_at
FROM special_group_instructor_allocations sgia
JOIN persons p ON p.id = sgia.instructor_id
LEFT JOIN employee_affiliations ea ON ea.person_id = p.id
WHERE sgia.special_group_id = $1
  AND sgia.revoked_at IS NULL
ORDER BY lower(p.name) ASC;

-- name: UpsertSpecialGroupInstructorAllocation :exec
INSERT INTO special_group_instructor_allocations (special_group_id, instructor_id, allocated_at, revoked_at)
VALUES ($1, $2, now(), NULL)
ON CONFLICT (special_group_id, instructor_id) DO UPDATE
SET revoked_at = NULL,
    allocated_at = CASE
        WHEN special_group_instructor_allocations.revoked_at IS NOT NULL THEN now()
        ELSE special_group_instructor_allocations.allocated_at
    END;

-- name: RevokeSpecialGroupInstructorAllocation :exec
UPDATE special_group_instructor_allocations
SET revoked_at = now()
WHERE special_group_id = $1
  AND instructor_id = $2
  AND revoked_at IS NULL;

-- name: ListSubjects :many
SELECT
    s.id,
    s.subject_code,
    s.name,
    s.created_at,
    s.updated_at,
    (
        SELECT COUNT(*)::int
        FROM subject_academic_groups sagc
        WHERE sagc.subject_id = s.id
    ) AS mapped_group_count,
    CASE
        WHEN sqlc.arg(include_group_ids)::boolean THEN COALESCE(
            ARRAY(
                SELECT sag.academic_group_id
                FROM subject_academic_groups sag
                WHERE sag.subject_id = s.id
                ORDER BY sag.mapped_at ASC, sag.academic_group_id ASC
            ),
            ARRAY[]::uuid[]
        )
        ELSE ARRAY[]::uuid[]
    END::uuid[] AS academic_group_ids
FROM subjects s
WHERE (
      sqlc.narg(search_like)::text IS NULL
      OR s.subject_code ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR s.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  )
  AND (
      sqlc.narg(academic_group_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM subject_academic_groups sag
          WHERE sag.subject_id = s.id
            AND sag.academic_group_id = sqlc.narg(academic_group_id)::uuid
      )
  )
  AND (
      sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
      OR (
          sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
          AND EXISTS (
              SELECT 1
              FROM subject_academic_groups sag
              JOIN academic_group_instructor_allocations agia ON agia.academic_group_id = sag.academic_group_id
              WHERE sag.subject_id = s.id
                AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                AND agia.revoked_at IS NULL
          )
      )
      OR (
          sqlc.arg(viewer_role)::text = 'STUDENT'
          AND EXISTS (
              SELECT 1
              FROM subject_academic_groups sag
              JOIN academic_group_memberships agm ON agm.academic_group_id = sag.academic_group_id
              WHERE sag.subject_id = s.id
                AND agm.student_id = sqlc.arg(viewer_id)::uuid
          )
      )
  )
ORDER BY lower(s.subject_code) ASC;

-- name: GetSubjectByCodeLower :one
SELECT id, subject_code, name, created_at, updated_at
FROM subjects
WHERE lower(subject_code) = lower($1);

-- name: GetSubjectByID :one
SELECT id, subject_code, name, created_at, updated_at
FROM subjects
WHERE id = $1;

-- name: ListSubjectAcademicGroupIDs :many
SELECT academic_group_id
FROM subject_academic_groups
WHERE subject_id = $1
ORDER BY mapped_at ASC, academic_group_id ASC;

-- name: CreateSubject :one
INSERT INTO subjects (subject_code, name)
VALUES ($1, $2)
RETURNING id, subject_code, name, created_at, updated_at;

-- name: UpdateSubjectName :one
UPDATE subjects
SET name = $2,
    updated_at = now()
WHERE id = $1
RETURNING id, subject_code, name, created_at, updated_at;

-- name: MapSubjectToAcademicGroup :one
INSERT INTO subject_academic_groups (subject_id, academic_group_id)
VALUES ($1, $2)
ON CONFLICT (subject_id, academic_group_id) DO NOTHING
RETURNING subject_id;

-- name: CountSubjectAcademicGroups :one
SELECT count(*)::bigint
FROM subject_academic_groups
WHERE subject_id = $1;

-- name: UpsertAcademicGroupInstructorAllocation :exec
INSERT INTO academic_group_instructor_allocations (academic_group_id, instructor_id, allocated_at, revoked_at)
VALUES ($1, $2, now(), NULL)
ON CONFLICT (academic_group_id, instructor_id) DO UPDATE
SET revoked_at = NULL,
    allocated_at = CASE
        WHEN academic_group_instructor_allocations.revoked_at IS NOT NULL THEN now()
        ELSE academic_group_instructor_allocations.allocated_at
    END;

-- name: RevokeAcademicGroupInstructorAllocation :exec
UPDATE academic_group_instructor_allocations
SET revoked_at = now()
WHERE academic_group_id = $1
  AND instructor_id = $2
  AND revoked_at IS NULL;

-- name: ListPersonDashboardAcademicGroups :many
SELECT
    ag.id,
    ag.anchor_id,
    ag.tiers,
    ag.canonical_key,
    CASE
        WHEN CURRENT_DATE < ag.effective_from THEN 'NOT_STARTED'
        WHEN ag.effective_to IS NOT NULL AND CURRENT_DATE > ag.effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state
FROM academic_groups ag
WHERE EXISTS (
    SELECT 1
    FROM academic_group_memberships agm
    WHERE agm.academic_group_id = ag.id
      AND agm.student_id = $1
) OR EXISTS (
    SELECT 1
    FROM academic_group_instructor_allocations agia
    WHERE agia.academic_group_id = ag.id
      AND agia.instructor_id = $1
      AND agia.revoked_at IS NULL
)
ORDER BY ag.search_text ASC, ag.created_at ASC;

-- name: ListPersonDashboardSpecialGroups :many
SELECT
    sg.id,
    sg.anchor_id,
    sg.name,
    CASE
        WHEN CURRENT_DATE < sg.effective_from THEN 'NOT_STARTED'
        WHEN sg.effective_to IS NOT NULL AND CURRENT_DATE > sg.effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state
FROM special_groups sg
WHERE sg.effective_from <= CURRENT_DATE
  AND (sg.effective_to IS NULL OR CURRENT_DATE <= sg.effective_to)
  AND (
    EXISTS (
        SELECT 1
        FROM special_group_memberships sgm
        WHERE sgm.special_group_id = sg.id
          AND sgm.person_id = $1
    ) OR EXISTS (
        SELECT 1
        FROM special_group_instructor_allocations sgia
        WHERE sgia.special_group_id = sg.id
          AND sgia.instructor_id = $1
          AND sgia.revoked_at IS NULL
    )
)
ORDER BY lower(sg.name) ASC;

-- name: GetAcademicGroupsByCanonicalKeys :many
SELECT
    id,
    anchor_id,
    canonical_key,
    tiers,
    tiers_lower,
    effective_from,
    effective_to,
    CASE
        WHEN CURRENT_DATE < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND CURRENT_DATE > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at
FROM academic_groups
WHERE canonical_key = ANY(sqlc.arg(canonical_keys)::text[]);

-- name: ListActiveMembershipsByGroupIDs :many
SELECT
    agm.id AS membership_id,
    agm.academic_group_id,
    agm.student_id,
    agm.started_at,
    p.name AS student_name,
    COALESCE(sa.enrollment_number, '')::text AS enrollment_number
FROM academic_group_memberships agm
JOIN persons p ON p.id = agm.student_id
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
WHERE agm.academic_group_id = ANY(sqlc.arg(group_ids)::uuid[])
  AND agm.ended_at IS NULL
ORDER BY agm.academic_group_id, agm.started_at ASC, lower(p.name) ASC;

-- name: CloseStudentMembershipsBatch :many
UPDATE academic_group_memberships agm
SET ended_at = sqlc.arg(ended_at)::timestamptz
FROM unnest(sqlc.arg(ids)::uuid[]) AS u(id)
WHERE agm.id = u.id
  AND agm.ended_at IS NULL
RETURNING agm.id;

-- name: CreateStudentMembershipsBatch :exec
INSERT INTO academic_group_memberships (academic_group_id, student_id, started_at, ended_at)
SELECT a.id, b.id, sqlc.arg(started_at)::timestamptz, NULL
FROM unnest(sqlc.arg(academic_group_ids)::uuid[]) WITH ORDINALITY AS a(id, ord)
JOIN unnest(sqlc.arg(student_ids)::uuid[]) WITH ORDINALITY AS b(id, ord) USING (ord);

-- name: CloseAcademicGroupsEffectiveToBatch :execrows
UPDATE academic_groups
SET effective_to = sqlc.arg(effective_to)::date,
    updated_at = now()
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ListExistingSubjectIDs :many
SELECT id
FROM subjects
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: BulkMapSubjectsToAcademicGroups :many
INSERT INTO subject_academic_groups (subject_id, academic_group_id)
SELECT s.id, g.id
FROM unnest(sqlc.arg(subject_ids)::uuid[]) AS s(id)
CROSS JOIN unnest(sqlc.arg(academic_group_ids)::uuid[]) AS g(id)
ON CONFLICT (subject_id, academic_group_id) DO NOTHING
RETURNING subject_id;

-- name: ListActiveRosterExportRowsByGroupIDs :many
SELECT
    ag.id AS academic_group_id,
    ag.tiers,
    p.email,
    p.name,
    COALESCE(sa.enrollment_number, '')::text AS enrollment_number
FROM academic_group_memberships agm
JOIN academic_groups ag ON ag.id = agm.academic_group_id
JOIN persons p ON p.id = agm.student_id
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
WHERE agm.academic_group_id = ANY(sqlc.arg(group_ids)::uuid[])
  AND agm.ended_at IS NULL
ORDER BY ag.search_text ASC, lower(p.name) ASC;
