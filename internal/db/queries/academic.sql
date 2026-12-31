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
    closed_at,
    0::int AS active_student_count,
    group_lifecycle_state(effective_from, effective_to, closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
    created_at,
    updated_at;

-- name: GetAcademicGroupByAnchorID :one
SELECT
    ag.id,
    ag.anchor_id,
    ag.canonical_key,
    ag.tiers,
    ag.tiers_lower,
    ag.effective_from,
    ag.effective_to,
    ag.closed_at,
    (
        SELECT count(*)::int
        FROM academic_group_memberships agm_cnt
        WHERE agm_cnt.academic_group_id = ag.id
          AND agm_cnt.ended_at IS NULL
    ) AS active_student_count,
    group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
    ag.created_at,
    ag.updated_at
FROM academic_groups ag
WHERE ag.anchor_id = $1;

-- name: GetAcademicGroupByID :one
SELECT
    ag.id,
    ag.anchor_id,
    ag.canonical_key,
    ag.tiers,
    ag.tiers_lower,
    ag.effective_from,
    ag.effective_to,
    ag.closed_at,
    (
        SELECT count(*)::int
        FROM academic_group_memberships agm_cnt
        WHERE agm_cnt.academic_group_id = ag.id
          AND agm_cnt.ended_at IS NULL
    ) AS active_student_count,
    group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
    ag.created_at,
    ag.updated_at
FROM academic_groups ag
WHERE ag.id = $1;

-- name: GetAcademicGroupByCanonicalKey :one
SELECT
    ag.id,
    ag.anchor_id,
    ag.canonical_key,
    ag.tiers,
    ag.tiers_lower,
    ag.effective_from,
    ag.effective_to,
    ag.closed_at,
    (
        SELECT count(*)::int
        FROM academic_group_memberships agm_cnt
        WHERE agm_cnt.academic_group_id = ag.id
          AND agm_cnt.ended_at IS NULL
    ) AS active_student_count,
    group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
    ag.created_at,
    ag.updated_at
FROM academic_groups ag
WHERE ag.canonical_key = $1;

-- name: ListAcademicGroups :many
SELECT
    ag.id,
    ag.anchor_id,
    ag.canonical_key,
    ag.tiers,
    ag.tiers_lower,
    ag.effective_from,
    ag.effective_to,
    ag.closed_at,
    (
        SELECT count(*)::int
        FROM academic_group_memberships agm_cnt
        WHERE agm_cnt.academic_group_id = ag.id
          AND agm_cnt.ended_at IS NULL
    ) AS active_student_count,
    group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
    ag.created_at,
    ag.updated_at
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
      OR group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text) = sqlc.narg(lifecycle)::text
  )
  AND (
      sqlc.narg(subject_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM subject_academic_groups sag
          WHERE sag.subject_id = sqlc.narg(subject_id)::uuid
            AND sag.academic_group_id = ag.id
      )
  )
  AND (
      sqlc.narg(has_active_students)::boolean IS NULL
      OR (
          sqlc.narg(has_active_students)::boolean = true
          AND EXISTS (
              SELECT 1
              FROM academic_group_memberships agm_has
              WHERE agm_has.academic_group_id = ag.id
                AND agm_has.ended_at IS NULL
          )
      )
      OR (
          sqlc.narg(has_active_students)::boolean = false
          AND NOT EXISTS (
              SELECT 1
              FROM academic_group_memberships agm_has
              WHERE agm_has.academic_group_id = ag.id
                AND agm_has.ended_at IS NULL
          )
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
      OR group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text) = sqlc.narg(lifecycle)::text
  )
  AND (
      sqlc.narg(subject_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM subject_academic_groups sag
          WHERE sag.subject_id = sqlc.narg(subject_id)::uuid
            AND sag.academic_group_id = ag.id
      )
  )
  AND (
      sqlc.narg(has_active_students)::boolean IS NULL
      OR (
          sqlc.narg(has_active_students)::boolean = true
          AND EXISTS (
              SELECT 1
              FROM academic_group_memberships agm_has
              WHERE agm_has.academic_group_id = ag.id
                AND agm_has.ended_at IS NULL
          )
      )
      OR (
          sqlc.narg(has_active_students)::boolean = false
          AND NOT EXISTS (
              SELECT 1
              FROM academic_group_memberships agm_has
              WHERE agm_has.academic_group_id = ag.id
                AND agm_has.ended_at IS NULL
          )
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
    OR group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text) = sqlc.narg(lifecycle)::text
)
AND (
    sqlc.narg(subject_id)::uuid IS NULL
    OR EXISTS (
        SELECT 1
        FROM subject_academic_groups sag
        WHERE sag.subject_id = sqlc.narg(subject_id)::uuid
          AND sag.academic_group_id = ag.id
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
    ag.closed_at,
    (
        SELECT count(*)::int
        FROM academic_group_memberships agm_cnt
        WHERE agm_cnt.academic_group_id = ag.id
          AND agm_cnt.ended_at IS NULL
    ) AS active_student_count,
    group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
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
    closed_at,
    group_lifecycle_state(effective_from, effective_to, closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state
FROM academic_groups
WHERE id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY id ASC
FOR UPDATE;

-- name: CloseAcademicGroup :exec
UPDATE academic_groups
SET effective_to = COALESCE(sqlc.narg(effective_to)::date, effective_to),
    closed_at = CASE
        WHEN sqlc.arg(set_closed_at)::boolean THEN COALESCE(closed_at, now())
        ELSE closed_at
    END,
    updated_at = now()
WHERE id = $1;

-- name: UpdateAcademicGroup :one
UPDATE academic_groups ag
SET effective_from = sqlc.arg(effective_from)::date,
    effective_to = sqlc.narg(effective_to)::date,
    closed_at = CASE
        WHEN sqlc.arg(clear_closed_at)::boolean THEN NULL
        WHEN sqlc.arg(set_closed_at)::boolean THEN COALESCE(ag.closed_at, now())
        ELSE ag.closed_at
    END,
    updated_at = now()
WHERE ag.id = sqlc.arg(id)::uuid
RETURNING
    ag.id,
    ag.anchor_id,
    ag.canonical_key,
    ag.tiers,
    ag.tiers_lower,
    ag.effective_from,
    ag.effective_to,
    ag.closed_at,
    (
        SELECT count(*)::int
        FROM academic_group_memberships agm_cnt
        WHERE agm_cnt.academic_group_id = ag.id
          AND agm_cnt.ended_at IS NULL
    ) AS active_student_count,
    group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
    ag.created_at,
    ag.updated_at;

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
    (agm.ended_at IS NULL)::boolean AS is_active,
    sb.id AS sub_batch_id,
    sb.name AS sub_batch_name,
    COALESCE(
        CASE
            WHEN intake_lvl.key IS NULL THEN NULL
            WHEN NULLIF(btrim(origin.origin_intake), '') IS NULL THEN NULL
            WHEN lower(btrim(origin.origin_intake)) = COALESCE(lower(btrim(cur_ag.tiers ->> intake_lvl.key)), '') THEN NULL
            ELSE btrim(origin.origin_intake)
        END,
        ''
    )::text AS origin_intake
FROM academic_group_memberships agm
JOIN academic_groups cur_ag ON cur_ag.id = agm.academic_group_id
JOIN persons p ON p.id = agm.student_id
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
LEFT JOIN academic_sub_batch_memberships sbm
  ON sbm.parent_membership_id = agm.id
 AND agm.ended_at IS NULL
 AND sbm.ended_at IS NULL
LEFT JOIN academic_sub_batches sb ON sb.id = sbm.sub_batch_id
LEFT JOIN academic_hierarchy_levels intake_lvl ON intake_lvl.tier_role = 'INTAKE'
LEFT JOIN LATERAL (
    SELECT first_ag.tiers ->> intake_lvl.key AS origin_intake
    FROM academic_group_memberships first_agm
    JOIN academic_groups first_ag ON first_ag.id = first_agm.academic_group_id
    WHERE first_agm.student_id = agm.student_id
      AND intake_lvl.key IS NOT NULL
    ORDER BY first_agm.started_at ASC, first_agm.created_at ASC, first_agm.id ASC
    LIMIT 1
) origin ON true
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
    closed_at,
    group_lifecycle_state(effective_from, effective_to, closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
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
    closed_at,
    group_lifecycle_state(effective_from, effective_to, closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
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
    closed_at,
    group_lifecycle_state(effective_from, effective_to, closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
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
    sg.closed_at,
    group_lifecycle_state(sg.effective_from, sg.effective_to, sg.closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
    sg.created_at,
    sg.updated_at
FROM special_groups sg
WHERE (
      sqlc.narg(lifecycle)::text IS NULL
      OR sqlc.narg(lifecycle)::text = 'ALL'
      OR group_lifecycle_state(sg.effective_from, sg.effective_to, sg.closed_at, sqlc.arg(institution_tz)::text) = sqlc.narg(lifecycle)::text
  )
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR sg.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR sg.description ILIKE sqlc.narg(search_like)::text ESCAPE '\'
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
                AND sgm.ended_at IS NULL
          )
      )
  )
ORDER BY lower(sg.name) ASC, sg.created_at ASC
LIMIT sqlc.narg(page_limit)::int
OFFSET COALESCE(sqlc.narg(page_offset)::int, 0);

-- name: CountSpecialGroups :one
SELECT count(*)::int
FROM special_groups sg
WHERE (
      sqlc.narg(lifecycle)::text IS NULL
      OR sqlc.narg(lifecycle)::text = 'ALL'
      OR group_lifecycle_state(sg.effective_from, sg.effective_to, sg.closed_at, sqlc.arg(institution_tz)::text) = sqlc.narg(lifecycle)::text
  )
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR sg.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR sg.description ILIKE sqlc.narg(search_like)::text ESCAPE '\'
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
                AND sgm.ended_at IS NULL
          )
      )
  );

-- name: UpdateSpecialGroup :one
UPDATE special_groups
SET name = $2,
    description = $3,
    effective_from = $4,
    effective_to = $5,
    closed_at = CASE
        WHEN sqlc.arg(clear_closed_at)::boolean THEN NULL
        WHEN sqlc.arg(set_closed_at)::boolean THEN COALESCE(closed_at, now())
        ELSE closed_at
    END,
    updated_at = now()
WHERE id = $1
RETURNING
    id,
    anchor_id,
    name,
    description,
    effective_from,
    effective_to,
    closed_at,
    group_lifecycle_state(effective_from, effective_to, closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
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
      AND ended_at IS NULL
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
  AND sgm.ended_at IS NULL
ORDER BY lower(p.name) ASC;

-- name: AddSpecialGroupMember :exec
INSERT INTO special_group_memberships (special_group_id, person_id, joined_at, ended_at)
VALUES ($1, $2, now(), NULL)
ON CONFLICT (special_group_id, person_id) WHERE ended_at IS NULL DO NOTHING;

-- name: RemoveSpecialGroupMember :exec
UPDATE special_group_memberships
SET ended_at = GREATEST(now(), joined_at + interval '1 microsecond')
WHERE special_group_id = $1
  AND person_id = $2
  AND ended_at IS NULL;

-- name: ListSpecialGroupMembersByGroupIDs :many
SELECT special_group_id, person_id
FROM special_group_memberships
WHERE special_group_id = ANY(sqlc.arg(special_group_ids)::uuid[])
  AND ended_at IS NULL
ORDER BY special_group_id ASC, person_id ASC;

-- name: RemoveSpecialGroupMembersBatch :exec
UPDATE special_group_memberships sgm
SET ended_at = GREATEST(now(), sgm.joined_at + interval '1 microsecond')
FROM (
    SELECT sg.val AS special_group_id, p.val AS person_id
    FROM unnest(sqlc.arg(special_group_ids)::uuid[]) WITH ORDINALITY AS sg(val, ord)
    JOIN unnest(sqlc.arg(person_ids)::uuid[]) WITH ORDINALITY AS p(val, ord) USING (ord)
) pairs
WHERE sgm.special_group_id = pairs.special_group_id
  AND sgm.person_id = pairs.person_id
  AND sgm.ended_at IS NULL;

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

-- name: UpsertSpecialGroupInstructorAllocationsBatch :exec
INSERT INTO special_group_instructor_allocations (special_group_id, instructor_id, allocated_at, revoked_at)
SELECT $1, unnest(@instructor_ids::uuid[]), now(), NULL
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
    COALESCE(array_length(vis.visible_group_ids, 1), 0)::int AS mapped_group_count,
    CASE
        WHEN sqlc.arg(include_group_ids)::boolean
         AND NOT (sqlc.arg(for_session_start)::boolean AND sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR')
        THEN vis.visible_group_ids
        ELSE ARRAY[]::uuid[]
    END::uuid[] AS academic_group_ids
FROM subjects s
LEFT JOIN LATERAL (
    SELECT COALESCE(
        ARRAY(
            SELECT sag.academic_group_id
            FROM subject_academic_groups sag
            WHERE sag.subject_id = s.id
              AND (
                  sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
                  OR (
                      sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
                      AND EXISTS (
                          SELECT 1
                          FROM academic_group_instructor_allocations agia
                          WHERE agia.academic_group_id = sag.academic_group_id
                            AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                            AND agia.revoked_at IS NULL
                      )
                  )
                  OR (
                      sqlc.arg(viewer_role)::text = 'STUDENT'
                      AND EXISTS (
                          SELECT 1
                          FROM academic_group_memberships agm
                          WHERE agm.academic_group_id = sag.academic_group_id
                            AND agm.student_id = sqlc.arg(viewer_id)::uuid
                      )
                  )
              )
            ORDER BY sag.mapped_at ASC, sag.academic_group_id ASC
        ),
        ARRAY[]::uuid[]
    ) AS visible_group_ids
) vis ON true
WHERE (
      sqlc.narg(search_like)::text IS NULL
      OR (s.subject_code || ' ' || s.name) ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  )
  AND (
      sqlc.narg(academic_group_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM subject_academic_groups sag
          WHERE sag.subject_id = s.id
            AND sag.academic_group_id = sqlc.narg(academic_group_id)::uuid
            AND (
                sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
                OR (
                    sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
                    AND EXISTS (
                        SELECT 1
                        FROM academic_group_instructor_allocations agia
                        WHERE agia.academic_group_id = sag.academic_group_id
                          AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                          AND agia.revoked_at IS NULL
                    )
                )
                OR (
                    sqlc.arg(viewer_role)::text = 'STUDENT'
                    AND EXISTS (
                        SELECT 1
                        FROM academic_group_memberships agm
                        WHERE agm.academic_group_id = sag.academic_group_id
                          AND agm.student_id = sqlc.arg(viewer_id)::uuid
                    )
                )
            )
      )
  )
  AND (
      sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
      OR (
          sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
          AND (
              (
                  sqlc.arg(for_session_start)::boolean = true
                  AND EXISTS (
                      SELECT 1
                      FROM special_group_instructor_allocations sgia
                      WHERE sgia.instructor_id = sqlc.arg(viewer_id)::uuid
                        AND sgia.revoked_at IS NULL
                  )
              )
              OR EXISTS (
                  SELECT 1
                  FROM subject_academic_groups sag
                  JOIN academic_group_instructor_allocations agia ON agia.academic_group_id = sag.academic_group_id
                  WHERE sag.subject_id = s.id
                    AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                    AND agia.revoked_at IS NULL
              )
              OR EXISTS (
                  SELECT 1
                  FROM teaching_sessions ts
                  WHERE ts.subject_id = s.id
                    AND (
                        (
                            ts.group_type = 'ACADEMIC'
                            AND EXISTS (
                                SELECT 1
                                FROM session_groups sg
                                JOIN academic_group_instructor_allocations agia
                                  ON agia.academic_group_id = sg.academic_group_id
                                WHERE sg.session_id = ts.id
                                  AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                                  AND agia.revoked_at IS NULL
                            )
                        )
                        OR (
                            ts.group_type = 'SPECIAL'
                            AND EXISTS (
                                SELECT 1
                                FROM session_groups sg
                                JOIN special_group_instructor_allocations sgia
                                  ON sgia.special_group_id = sg.special_group_id
                                WHERE sg.session_id = ts.id
                                  AND sgia.instructor_id = sqlc.arg(viewer_id)::uuid
                                  AND sgia.revoked_at IS NULL
                            )
                        )
                    )
              )
          )
      )
      OR (
          sqlc.arg(viewer_role)::text = 'STUDENT'
          AND (
              EXISTS (
                  SELECT 1
                  FROM subject_academic_groups sag
                  JOIN academic_group_memberships agm ON agm.academic_group_id = sag.academic_group_id
                  WHERE sag.subject_id = s.id
                    AND agm.student_id = sqlc.arg(viewer_id)::uuid
              )
              OR EXISTS (
                  SELECT 1
                  FROM teaching_sessions ts
                  WHERE ts.subject_id = s.id
                    AND (
                        (
                            ts.group_type = 'ACADEMIC'
                            AND EXISTS (
                                SELECT 1
                                FROM session_groups sg
                                JOIN academic_group_memberships agm
                                  ON agm.academic_group_id = sg.academic_group_id
                                WHERE sg.session_id = ts.id
                                  AND agm.student_id = sqlc.arg(viewer_id)::uuid
                                  AND (
                                      sg.sub_batch_id IS NULL
                                      OR EXISTS (
                                          SELECT 1
                                          FROM academic_sub_batch_memberships sbm
                                          WHERE sbm.parent_membership_id = agm.id
                                            AND sbm.sub_batch_id = sg.sub_batch_id
                                            AND ts.created_at >= sbm.started_at
                                            AND ts.created_at < COALESCE(sbm.ended_at, 'infinity'::timestamptz)
                                      )
                                  )
                            )
                        )
                        OR (
                            ts.group_type = 'SPECIAL'
                            AND EXISTS (
                                SELECT 1
                                FROM session_groups sg
                                JOIN special_group_memberships sgm
                                  ON sgm.special_group_id = sg.special_group_id
                                WHERE sg.session_id = ts.id
                                  AND sgm.person_id = sqlc.arg(viewer_id)::uuid
                                  AND sgm.ended_at IS NULL
                            )
                        )
                    )
              )
          )
      )
  )
ORDER BY lower(s.subject_code) ASC
LIMIT sqlc.narg(page_limit)::int
OFFSET COALESCE(sqlc.narg(page_offset)::int, 0);

-- name: CountSubjects :one
SELECT count(*)::int
FROM subjects s
WHERE (
      sqlc.narg(search_like)::text IS NULL
      OR (s.subject_code || ' ' || s.name) ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  )
  AND (
      sqlc.narg(academic_group_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM subject_academic_groups sag
          WHERE sag.subject_id = s.id
            AND sag.academic_group_id = sqlc.narg(academic_group_id)::uuid
            AND (
                sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
                OR (
                    sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
                    AND EXISTS (
                        SELECT 1
                        FROM academic_group_instructor_allocations agia
                        WHERE agia.academic_group_id = sag.academic_group_id
                          AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                          AND agia.revoked_at IS NULL
                    )
                )
                OR (
                    sqlc.arg(viewer_role)::text = 'STUDENT'
                    AND EXISTS (
                        SELECT 1
                        FROM academic_group_memberships agm
                        WHERE agm.academic_group_id = sag.academic_group_id
                          AND agm.student_id = sqlc.arg(viewer_id)::uuid
                    )
                )
            )
      )
  )
  AND (
      sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
      OR (
          sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
          AND (
              (
                  sqlc.arg(for_session_start)::boolean = true
                  AND EXISTS (
                      SELECT 1
                      FROM special_group_instructor_allocations sgia
                      WHERE sgia.instructor_id = sqlc.arg(viewer_id)::uuid
                        AND sgia.revoked_at IS NULL
                  )
              )
              OR EXISTS (
                  SELECT 1
                  FROM subject_academic_groups sag
                  JOIN academic_group_instructor_allocations agia ON agia.academic_group_id = sag.academic_group_id
                  WHERE sag.subject_id = s.id
                    AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                    AND agia.revoked_at IS NULL
              )
              OR EXISTS (
                  SELECT 1
                  FROM teaching_sessions ts
                  WHERE ts.subject_id = s.id
                    AND (
                        (
                            ts.group_type = 'ACADEMIC'
                            AND EXISTS (
                                SELECT 1
                                FROM session_groups sg
                                JOIN academic_group_instructor_allocations agia
                                  ON agia.academic_group_id = sg.academic_group_id
                                WHERE sg.session_id = ts.id
                                  AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                                  AND agia.revoked_at IS NULL
                            )
                        )
                        OR (
                            ts.group_type = 'SPECIAL'
                            AND EXISTS (
                                SELECT 1
                                FROM session_groups sg
                                JOIN special_group_instructor_allocations sgia
                                  ON sgia.special_group_id = sg.special_group_id
                                WHERE sg.session_id = ts.id
                                  AND sgia.instructor_id = sqlc.arg(viewer_id)::uuid
                                  AND sgia.revoked_at IS NULL
                            )
                        )
                    )
              )
          )
      )
      OR (
          sqlc.arg(viewer_role)::text = 'STUDENT'
          AND (
              EXISTS (
                  SELECT 1
                  FROM subject_academic_groups sag
                  JOIN academic_group_memberships agm ON agm.academic_group_id = sag.academic_group_id
                  WHERE sag.subject_id = s.id
                    AND agm.student_id = sqlc.arg(viewer_id)::uuid
              )
              OR EXISTS (
                  SELECT 1
                  FROM teaching_sessions ts
                  WHERE ts.subject_id = s.id
                    AND (
                        (
                            ts.group_type = 'ACADEMIC'
                            AND EXISTS (
                                SELECT 1
                                FROM session_groups sg
                                JOIN academic_group_memberships agm
                                  ON agm.academic_group_id = sg.academic_group_id
                                WHERE sg.session_id = ts.id
                                  AND agm.student_id = sqlc.arg(viewer_id)::uuid
                                  AND (
                                      sg.sub_batch_id IS NULL
                                      OR EXISTS (
                                          SELECT 1
                                          FROM academic_sub_batch_memberships sbm
                                          WHERE sbm.parent_membership_id = agm.id
                                            AND sbm.sub_batch_id = sg.sub_batch_id
                                            AND ts.created_at >= sbm.started_at
                                            AND ts.created_at < COALESCE(sbm.ended_at, 'infinity'::timestamptz)
                                      )
                                  )
                            )
                        )
                        OR (
                            ts.group_type = 'SPECIAL'
                            AND EXISTS (
                                SELECT 1
                                FROM session_groups sg
                                JOIN special_group_memberships sgm
                                  ON sgm.special_group_id = sg.special_group_id
                                WHERE sg.session_id = ts.id
                                  AND sgm.person_id = sqlc.arg(viewer_id)::uuid
                                  AND sgm.ended_at IS NULL
                            )
                        )
                    )
              )
          )
      )
  );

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

-- name: UpdateSubject :one
UPDATE subjects
SET subject_code = COALESCE(sqlc.narg(subject_code)::text, subject_code),
    name = $2,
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
    group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
    m.started_at AS membership_started_at,
    m.ended_at AS membership_ended_at,
    COALESCE(m.is_active, false)::boolean AS membership_is_active
FROM academic_groups ag
LEFT JOIN LATERAL (
    SELECT
        agm.started_at,
        agm.ended_at,
        (agm.ended_at IS NULL)::boolean AS is_active
    FROM academic_group_memberships agm
    WHERE agm.academic_group_id = ag.id
      AND agm.student_id = sqlc.arg(person_id)::uuid
    ORDER BY (agm.ended_at IS NULL) DESC, agm.started_at DESC, agm.created_at DESC, agm.id DESC
    LIMIT 1
) m ON true
WHERE m.started_at IS NOT NULL
   OR EXISTS (
    SELECT 1
    FROM academic_group_instructor_allocations agia
    WHERE agia.academic_group_id = ag.id
      AND agia.instructor_id = sqlc.arg(person_id)::uuid
      AND agia.revoked_at IS NULL
)
ORDER BY ag.search_text ASC, ag.created_at ASC;

-- name: ListPersonDashboardSpecialGroups :many
SELECT
    sg.id,
    sg.anchor_id,
    sg.name,
    group_lifecycle_state(sg.effective_from, sg.effective_to, sg.closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state
FROM special_groups sg
WHERE sg.closed_at IS NULL
  AND sg.effective_from <= (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date
  AND (sg.effective_to IS NULL OR (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date <= sg.effective_to)
  AND (
    EXISTS (
        SELECT 1
        FROM special_group_memberships sgm
        WHERE sgm.special_group_id = sg.id
          AND sgm.person_id = sqlc.arg(person_id)::uuid
          AND sgm.ended_at IS NULL
    ) OR EXISTS (
        SELECT 1
        FROM special_group_instructor_allocations sgia
        WHERE sgia.special_group_id = sg.id
          AND sgia.instructor_id = sqlc.arg(person_id)::uuid
          AND sgia.revoked_at IS NULL
    )
)
ORDER BY lower(sg.name) ASC;

-- name: GetAcademicGroupsByCanonicalKeys :many
SELECT
    ag.id,
    ag.anchor_id,
    ag.canonical_key,
    ag.tiers,
    ag.tiers_lower,
    ag.effective_from,
    ag.effective_to,
    ag.closed_at,
    (
        SELECT count(*)::int
        FROM academic_group_memberships agm_cnt
        WHERE agm_cnt.academic_group_id = ag.id
          AND agm_cnt.ended_at IS NULL
    ) AS active_student_count,
    group_lifecycle_state(ag.effective_from, ag.effective_to, ag.closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state,
    ag.created_at,
    ag.updated_at
FROM academic_groups ag
WHERE ag.canonical_key = ANY(sqlc.arg(canonical_keys)::text[]);

-- name: ListActiveMembershipsByGroupIDs :many
SELECT
    agm.id AS membership_id,
    agm.academic_group_id,
    agm.student_id,
    agm.started_at,
    p.name AS student_name,
    COALESCE(sa.enrollment_number, '')::text AS enrollment_number,
    sb.id AS sub_batch_id,
    sb.name AS sub_batch_name,
    sbm.started_at AS sub_batch_started_at
FROM academic_group_memberships agm
JOIN persons p ON p.id = agm.student_id
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
LEFT JOIN academic_sub_batch_memberships sbm
  ON sbm.parent_membership_id = agm.id
 AND sbm.ended_at IS NULL
LEFT JOIN academic_sub_batches sb ON sb.id = sbm.sub_batch_id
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
SET effective_to = CASE
        WHEN closed_at IS NOT NULL
          OR (effective_to IS NOT NULL AND effective_to < (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date)
        THEN effective_to
        ELSE sqlc.arg(effective_to)::date
    END,
    closed_at = CASE
        WHEN sqlc.arg(effective_to)::date <= (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date
        THEN COALESCE(closed_at, now())
        ELSE closed_at
    END,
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
    COALESCE(sa.enrollment_number, '')::text AS enrollment_number,
    COALESCE(sb.name, '')::text AS sub_batch_name
FROM academic_group_memberships agm
JOIN academic_groups ag ON ag.id = agm.academic_group_id
JOIN persons p ON p.id = agm.student_id
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
LEFT JOIN academic_sub_batch_memberships sbm
  ON sbm.parent_membership_id = agm.id
 AND sbm.ended_at IS NULL
LEFT JOIN academic_sub_batches sb ON sb.id = sbm.sub_batch_id
WHERE agm.academic_group_id = ANY(sqlc.arg(group_ids)::uuid[])
  AND agm.ended_at IS NULL
ORDER BY ag.search_text ASC, lower(p.name) ASC;

-- name: GetWorkspaceSummary :one
SELECT
    EXISTS (SELECT 1 FROM academic_hierarchy_levels)::boolean AS hierarchy_configured,
    (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date AS business_today,
    (
        SELECT count(*)::int
        FROM academic_groups ag
        WHERE sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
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
    ) AS academic_group_count,
    (
        SELECT count(*)::int
        FROM special_groups sg
        WHERE sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
           OR (
               sqlc.arg(viewer_role)::text IN ('FACULTY', 'GUEST_INSTRUCTOR')
               AND EXISTS (
                   SELECT 1 FROM special_group_instructor_allocations sgia
                   WHERE sgia.special_group_id = sg.id
                     AND sgia.instructor_id = sqlc.arg(viewer_id)::uuid
                     AND sgia.revoked_at IS NULL
               )
           )
           OR (
               sqlc.arg(viewer_role)::text = 'STUDENT'
               AND EXISTS (
                   SELECT 1 FROM special_group_memberships sgm
                   WHERE sgm.special_group_id = sg.id
                     AND sgm.person_id = sqlc.arg(viewer_id)::uuid
                     AND sgm.ended_at IS NULL
               )
           )
    ) AS special_group_count,
    (
        SELECT count(*)::int
        FROM teaching_sessions ts
        WHERE sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
           OR (
               sqlc.arg(viewer_role)::text = 'FACULTY'
               AND (
                   ts.instructor_id = sqlc.arg(viewer_id)::uuid
                   OR ts.group_type = 'ACADEMIC'
                   OR (
                       ts.group_type = 'SPECIAL'
                       AND EXISTS (
                           SELECT 1
                           FROM session_groups sg
                           JOIN special_group_instructor_allocations sgia
                             ON sgia.special_group_id = sg.special_group_id
                           WHERE sg.session_id = ts.id
                             AND sgia.instructor_id = sqlc.arg(viewer_id)::uuid
                             AND sgia.revoked_at IS NULL
                       )
                   )
               )
           )
           OR (
               sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
               AND (
                   (
                       ts.group_type = 'ACADEMIC'
                       AND EXISTS (
                           SELECT 1
                           FROM session_groups sg
                           JOIN academic_group_instructor_allocations agia
                             ON agia.academic_group_id = sg.academic_group_id
                           WHERE sg.session_id = ts.id
                             AND agia.instructor_id = sqlc.arg(viewer_id)::uuid
                             AND agia.revoked_at IS NULL
                       )
                   )
                   OR (
                       ts.group_type = 'SPECIAL'
                       AND EXISTS (
                           SELECT 1
                           FROM session_groups sg
                           JOIN special_group_instructor_allocations sgia
                             ON sgia.special_group_id = sg.special_group_id
                           WHERE sg.session_id = ts.id
                             AND sgia.instructor_id = sqlc.arg(viewer_id)::uuid
                             AND sgia.revoked_at IS NULL
                       )
                   )
               )
           )
           OR (
               sqlc.arg(viewer_role)::text = 'STUDENT'
               AND (
                   (
                       ts.group_type = 'ACADEMIC'
                       AND EXISTS (
                           SELECT 1
                           FROM session_groups sg
                           JOIN academic_group_memberships agm
                             ON agm.academic_group_id = sg.academic_group_id
                           WHERE sg.session_id = ts.id
                             AND agm.student_id = sqlc.arg(viewer_id)::uuid
                             AND (
                                 sg.sub_batch_id IS NULL
                                 OR EXISTS (
                                     SELECT 1
                                     FROM academic_sub_batch_memberships sbm
                                     WHERE sbm.parent_membership_id = agm.id
                                       AND sbm.sub_batch_id = sg.sub_batch_id
                                       AND ts.created_at >= sbm.started_at
                                       AND ts.created_at < COALESCE(sbm.ended_at, 'infinity'::timestamptz)
                                 )
                             )
                       )
                   )
                   OR (
                       ts.group_type = 'SPECIAL'
                       AND EXISTS (
                           SELECT 1
                           FROM session_groups sg
                           JOIN special_group_memberships sgm
                             ON sgm.special_group_id = sg.special_group_id
                           WHERE sg.session_id = ts.id
                             AND sgm.person_id = sqlc.arg(viewer_id)::uuid
                             AND sgm.ended_at IS NULL
                       )
                   )
               )
           )
    ) AS session_count,
    (
        CASE
            WHEN sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
            THEN (SELECT count(*)::int FROM subjects)
            ELSE -1
        END
    )::int AS subject_count,
    (
        CASE
            WHEN sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
            THEN (SELECT count(*)::int FROM persons)
            ELSE -1
        END
    )::int AS person_count;

-- name: ListAcademicSubBatchesByGroupID :many
SELECT
    sb.id,
    sb.academic_group_id,
    sb.anchor_id,
    sb.name,
    (
        SELECT count(*)::int
        FROM academic_sub_batch_memberships sbm
        WHERE sbm.sub_batch_id = sb.id
          AND sbm.ended_at IS NULL
    ) AS active_student_count,
    sb.created_at,
    sb.updated_at
FROM academic_sub_batches sb
WHERE sb.academic_group_id = $1
ORDER BY lower(sb.name) ASC, sb.created_at ASC;

-- name: GetAcademicSubBatchByID :one
SELECT
    id,
    academic_group_id,
    anchor_id,
    name,
    created_at,
    updated_at
FROM academic_sub_batches
WHERE id = $1;

-- name: ListAcademicSubBatchesByIDs :many
SELECT id, academic_group_id, name
FROM academic_sub_batches
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: CreateAcademicSubBatch :one
INSERT INTO academic_sub_batches (academic_group_id, anchor_id, name)
VALUES ($1, $2, $3)
RETURNING id, academic_group_id, anchor_id, name, created_at, updated_at;

-- name: UpdateAcademicSubBatchName :one
UPDATE academic_sub_batches sb
SET name = $3,
    updated_at = now()
WHERE sb.id = $1
  AND sb.academic_group_id = $2
RETURNING
    sb.id,
    sb.academic_group_id,
    sb.anchor_id,
    sb.name,
    (
        SELECT count(*)::int
        FROM academic_sub_batch_memberships sbm
        WHERE sbm.sub_batch_id = sb.id
          AND sbm.ended_at IS NULL
    ) AS active_student_count,
    sb.created_at,
    sb.updated_at;

-- name: LockActiveGroupMembershipsForStudents :many
SELECT id, academic_group_id, student_id, started_at
FROM academic_group_memberships
WHERE academic_group_id = sqlc.arg(academic_group_id)::uuid
  AND student_id = ANY(sqlc.arg(student_ids)::uuid[])
  AND ended_at IS NULL
ORDER BY student_id ASC
FOR UPDATE;

-- name: LockActiveSubBatchMembershipsByParentIDs :many
SELECT id, academic_group_id, sub_batch_id, parent_membership_id, student_id, started_at
FROM academic_sub_batch_memberships
WHERE parent_membership_id = ANY(sqlc.arg(parent_membership_ids)::uuid[])
  AND ended_at IS NULL
ORDER BY id ASC
FOR UPDATE;

-- name: GetActiveSubBatchMembershipByParentForUpdate :one
SELECT
    sbm.id,
    sbm.academic_group_id,
    sbm.sub_batch_id,
    sbm.parent_membership_id,
    sbm.student_id,
    sbm.started_at,
    sb.name AS sub_batch_name
FROM academic_sub_batch_memberships sbm
JOIN academic_sub_batches sb ON sb.id = sbm.sub_batch_id
WHERE sbm.parent_membership_id = $1
  AND sbm.ended_at IS NULL
FOR UPDATE OF sbm;

-- name: CreateSubBatchMembership :one
INSERT INTO academic_sub_batch_memberships (
    academic_group_id,
    sub_batch_id,
    parent_membership_id,
    student_id,
    started_at,
    ended_at
)
VALUES ($1, $2, $3, $4, $5, NULL)
RETURNING id, academic_group_id, sub_batch_id, parent_membership_id, student_id, started_at, ended_at, created_at;

-- name: CloseSubBatchMembershipByID :one
UPDATE academic_sub_batch_memberships
SET ended_at = $2
WHERE id = $1
  AND ended_at IS NULL
RETURNING id, academic_group_id, sub_batch_id, parent_membership_id, student_id, started_at, ended_at, created_at;

-- name: CloseSubBatchMembershipsByParentIDsBatch :exec
UPDATE academic_sub_batch_memberships
SET ended_at = sqlc.arg(ended_at)::timestamptz
WHERE parent_membership_id = ANY(sqlc.arg(parent_membership_ids)::uuid[])
  AND ended_at IS NULL;

-- name: UpdateActiveSubBatchMembershipSubBatch :one
UPDATE academic_sub_batch_memberships
SET sub_batch_id = $2
WHERE parent_membership_id = $1
  AND ended_at IS NULL
RETURNING id, academic_group_id, sub_batch_id, parent_membership_id, student_id, started_at, ended_at, created_at;

-- name: GetNextSubBatchStartedAtByParentID :one
SELECT GREATEST(
    COALESCE(MAX(ended_at), sqlc.arg(fallback)::timestamptz),
    sqlc.arg(fallback)::timestamptz
)::timestamptz AS next_started_at
FROM academic_sub_batch_memberships
WHERE parent_membership_id = sqlc.arg(parent_membership_id)::uuid
  AND ended_at IS NOT NULL;

-- name: DeleteActiveSubBatchMembershipByParentID :exec
DELETE FROM academic_sub_batch_memberships
WHERE parent_membership_id = $1
  AND ended_at IS NULL;

-- name: DeleteAllSubBatchMembershipsByParentID :exec
DELETE FROM academic_sub_batch_memberships
WHERE parent_membership_id = $1;

-- name: ListPersonsWithRolesByIDs :many
SELECT p.id, p.account_status,
  COALESCE(array_agg(pr.role) FILTER (WHERE pr.role IS NOT NULL), '{}'::text[])::text[] AS roles
FROM persons p
LEFT JOIN person_roles pr ON pr.person_id = p.id
WHERE p.id = ANY(sqlc.arg(ids)::uuid[])
GROUP BY p.id, p.account_status;

-- name: CloseAcademicGroupsBatch :exec
UPDATE academic_groups
SET effective_to = COALESCE(sqlc.narg(effective_to)::date, effective_to),
    closed_at = CASE
        WHEN sqlc.arg(set_closed_at)::boolean THEN COALESCE(closed_at, now())
        ELSE closed_at
    END,
    updated_at = now()
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: UpsertAcademicGroupInstructorAllocationsBatch :exec
INSERT INTO academic_group_instructor_allocations (academic_group_id, instructor_id)
SELECT g.id, i.id
FROM unnest(sqlc.arg(academic_group_ids)::uuid[]) AS g(id)
CROSS JOIN unnest(sqlc.arg(instructor_ids)::uuid[]) AS i(id)
ON CONFLICT (academic_group_id, instructor_id) DO NOTHING;


-- name: CountUnassignedStudentsInAcademicGroup :one
SELECT CASE
    WHEN EXISTS (
        SELECT 1
        FROM academic_sub_batches sb
        WHERE sb.academic_group_id = $1
    ) THEN (
        SELECT count(*)::int
        FROM academic_group_memberships agm
        JOIN persons p
          ON p.id = agm.student_id
         AND p.account_status = 'ACTIVE'
        JOIN person_roles pr
          ON pr.person_id = agm.student_id
         AND pr.role = 'STUDENT'
        WHERE agm.academic_group_id = $1
          AND agm.ended_at IS NULL
          AND NOT EXISTS (
              SELECT 1
              FROM academic_sub_batch_memberships sbm
              WHERE sbm.parent_membership_id = agm.id
                AND sbm.ended_at IS NULL
          )
    )
    ELSE 0
END::int AS unassigned_student_count;

-- name: CountUnassignedStudentsByGroupIDs :many
SELECT
    ag.id AS academic_group_id,
    CASE
        WHEN EXISTS (
            SELECT 1
            FROM academic_sub_batches sb
            WHERE sb.academic_group_id = ag.id
        ) THEN (
            SELECT count(*)::int
            FROM academic_group_memberships agm
            JOIN persons p
              ON p.id = agm.student_id
             AND p.account_status = 'ACTIVE'
            JOIN person_roles pr
              ON pr.person_id = agm.student_id
             AND pr.role = 'STUDENT'
            WHERE agm.academic_group_id = ag.id
              AND agm.ended_at IS NULL
              AND NOT EXISTS (
                  SELECT 1
                  FROM academic_sub_batch_memberships sbm
                  WHERE sbm.parent_membership_id = agm.id
                    AND sbm.ended_at IS NULL
              )
        )
        ELSE 0
    END::int AS unassigned_student_count
FROM academic_groups ag
WHERE ag.id = ANY(sqlc.arg(group_ids)::uuid[])
ORDER BY ag.id ASC;
