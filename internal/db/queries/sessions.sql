-- name: LockSpecialGroupsByIDs :many
SELECT
    id,
    effective_from,
    effective_to,
    closed_at,
    group_lifecycle_state(effective_from, effective_to, closed_at, sqlc.arg(institution_tz)::text)::text AS lifecycle_state
FROM special_groups
WHERE id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY id ASC
FOR UPDATE;

-- name: CountSubjectMappingsForAcademicGroups :one
SELECT count(*)::bigint
FROM subject_academic_groups
WHERE subject_id = $1
  AND academic_group_id = ANY(sqlc.arg(academic_group_ids)::uuid[]);

-- name: ListUnmappedAcademicGroupTiers :many
SELECT
    ag.tiers,
    ag.canonical_key
FROM academic_groups ag
WHERE ag.id = ANY(sqlc.arg(academic_group_ids)::uuid[])
  AND NOT EXISTS (
      SELECT 1
      FROM subject_academic_groups sag
      WHERE sag.subject_id = sqlc.arg(subject_id)::uuid
        AND sag.academic_group_id = ag.id
  )
ORDER BY ag.search_text ASC, ag.id ASC;

-- name: CountActiveAcademicInstructorAllocationsForGroups :one
SELECT count(*)::bigint
FROM academic_group_instructor_allocations
WHERE instructor_id = $1
  AND academic_group_id = ANY(sqlc.arg(academic_group_ids)::uuid[])
  AND revoked_at IS NULL;

-- name: CountActiveSpecialInstructorAllocationsForGroups :one
SELECT count(*)::bigint
FROM special_group_instructor_allocations
WHERE instructor_id = $1
  AND special_group_id = ANY(sqlc.arg(special_group_ids)::uuid[])
  AND revoked_at IS NULL;

-- name: ListConflictingLiveAcademicSessions :many
SELECT DISTINCT
    ts.id,
    ts.anchor_id,
    ts.title,
    sg.academic_group_id,
    sg.sub_batch_id
FROM teaching_sessions ts
JOIN session_groups sg ON sg.session_id = ts.id
WHERE ts.ended_at IS NULL
  AND sg.group_type = 'ACADEMIC'
  AND (sqlc.narg(exclude_session_id)::uuid IS NULL OR ts.id <> sqlc.narg(exclude_session_id)::uuid)
  AND EXISTS (
      SELECT 1
      FROM unnest(sqlc.arg(target_academic_ids)::uuid[]) WITH ORDINALITY AS ag_t(val, ord)
      JOIN unnest(sqlc.arg(target_sub_batch_ids)::uuid[]) WITH ORDINALITY AS sb_t(val, ord) USING (ord)
      WHERE sg.academic_group_id = ag_t.val
        AND (sg.sub_batch_id IS NULL OR sb_t.val IS NULL OR sg.sub_batch_id = sb_t.val)
  )
ORDER BY ts.id ASC;

-- name: CountLiveSessionsForSpecialGroups :one
SELECT count(DISTINCT ts.id)::bigint
FROM teaching_sessions ts
JOIN session_groups sg ON sg.session_id = ts.id
WHERE ts.ended_at IS NULL
  AND sg.special_group_id = ANY(sqlc.arg(special_group_ids)::uuid[])
  AND (sqlc.narg(exclude_session_id)::uuid IS NULL OR ts.id != sqlc.narg(exclude_session_id)::uuid);

-- name: CreateTeachingSession :one
INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, instructor_id)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, anchor_id, title, group_type, subject_id, instructor_id, started_at, ended_at, created_at, updated_at;

-- name: InsertSessionAcademicGroup :exec
INSERT INTO session_groups (session_id, group_type, academic_group_id, sub_batch_id, special_group_id)
VALUES ($1, 'ACADEMIC', $2, $3, NULL);

-- name: InsertSessionSpecialGroup :exec
INSERT INTO session_groups (session_id, group_type, academic_group_id, sub_batch_id, special_group_id)
VALUES ($1, 'SPECIAL', NULL, NULL, $2);

-- name: DeleteSessionGroupsBySessionID :exec
DELETE FROM session_groups
WHERE session_id = $1;

-- name: DeleteSessionAcademicGroup :execrows
DELETE FROM session_groups
WHERE session_id = $1
  AND academic_group_id = $2;

-- name: DeleteSessionSpecialGroup :execrows
DELETE FROM session_groups
WHERE session_id = $1
  AND special_group_id = $2;

-- name: ListSessionGroupIDs :many
SELECT
    group_type,
    academic_group_id,
    sub_batch_id,
    special_group_id
FROM session_groups
WHERE session_id = $1
ORDER BY academic_group_id ASC NULLS LAST, sub_batch_id ASC NULLS FIRST, special_group_id ASC NULLS LAST;

-- name: GetTeachingSessionByAnchorID :one
SELECT
    ts.id,
    ts.anchor_id,
    ts.title,
    ts.group_type,
    ts.subject_id,
    sub.subject_code,
    sub.name AS subject_name,
    ts.instructor_id,
    p.name AS instructor_name,
    ts.started_at,
    ts.ended_at,
    (ts.ended_at + interval '24 hours')::timestamptz AS editable_until,
    session_lifecycle_state(ts.ended_at)::text AS lifecycle_state,
    ts.created_at,
    ts.updated_at
FROM teaching_sessions ts
JOIN persons p ON p.id = ts.instructor_id
LEFT JOIN subjects sub ON sub.id = ts.subject_id
WHERE ts.anchor_id = $1;

-- name: GetTeachingSessionByID :one
SELECT
    ts.id,
    ts.anchor_id,
    ts.title,
    ts.group_type,
    ts.subject_id,
    sub.subject_code,
    sub.name AS subject_name,
    ts.instructor_id,
    p.name AS instructor_name,
    ts.started_at,
    ts.ended_at,
    (ts.ended_at + interval '24 hours')::timestamptz AS editable_until,
    session_lifecycle_state(ts.ended_at)::text AS lifecycle_state,
    ts.created_at,
    ts.updated_at
FROM teaching_sessions ts
JOIN persons p ON p.id = ts.instructor_id
LEFT JOIN subjects sub ON sub.id = ts.subject_id
WHERE ts.id = $1;

-- name: GetTeachingSessionForUpdate :one
SELECT
    id,
    anchor_id,
    title,
    group_type,
    subject_id,
    instructor_id,
    started_at,
    ended_at,
    session_lifecycle_state(ended_at)::text AS lifecycle_state,
    created_at,
    updated_at
FROM teaching_sessions
WHERE id = $1
FOR UPDATE;

-- name: ListSessionGroupsBySessionIDs :many
SELECT
    sg.session_id,
    sg.group_type,
    COALESCE(ag.id, spg.id)::uuid AS group_id,
    COALESCE(ag.anchor_id, spg.anchor_id)::text AS anchor_id,
    ag.tiers,
    ag.canonical_key,
    sg.sub_batch_id,
    sb.name AS sub_batch_name,
    spg.name AS special_group_name
FROM session_groups sg
LEFT JOIN academic_groups ag ON ag.id = sg.academic_group_id
LEFT JOIN academic_sub_batches sb ON sb.id = sg.sub_batch_id
LEFT JOIN special_groups spg ON spg.id = sg.special_group_id
WHERE sg.session_id = ANY(sqlc.arg(session_ids)::uuid[])
ORDER BY COALESCE(ag.canonical_key, lower(spg.name)) ASC, sb.name ASC NULLS FIRST;

-- name: ListTeachingSessions :many
SELECT
    ts.id,
    ts.anchor_id,
    ts.title,
    ts.group_type,
    ts.subject_id,
    sub.subject_code,
    sub.name AS subject_name,
    ts.instructor_id,
    p.name AS instructor_name,
    ts.started_at,
    ts.ended_at,
    (ts.ended_at + interval '24 hours')::timestamptz AS editable_until,
    session_lifecycle_state(ts.ended_at)::text AS lifecycle_state,
    ts.created_at,
    ts.updated_at
FROM teaching_sessions ts
JOIN persons p ON p.id = ts.instructor_id
LEFT JOIN subjects sub ON sub.id = ts.subject_id
WHERE (sqlc.narg(group_type)::text IS NULL OR ts.group_type = sqlc.narg(group_type)::text)
  AND (
      sqlc.narg(academic_group_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM session_groups sg
          WHERE sg.session_id = ts.id
            AND sg.academic_group_id = sqlc.narg(academic_group_id)::uuid
      )
  )
  AND (
      sqlc.narg(special_group_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM session_groups sg
          WHERE sg.session_id = ts.id
            AND sg.special_group_id = sqlc.narg(special_group_id)::uuid
      )
  )
  AND (
      sqlc.narg(sub_batch_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM session_groups sg
          WHERE sg.session_id = ts.id
            AND sg.sub_batch_id = sqlc.narg(sub_batch_id)::uuid
      )
  )
  AND (sqlc.narg(subject_id)::uuid IS NULL OR ts.subject_id = sqlc.narg(subject_id)::uuid)
  AND (sqlc.narg(from_ts)::timestamptz IS NULL OR ts.started_at >= sqlc.narg(from_ts)::timestamptz)
  AND (sqlc.narg(to_ts)::timestamptz IS NULL OR ts.started_at < sqlc.narg(to_ts)::timestamptz)
  AND (
      sqlc.narg(lifecycle_state)::text IS NULL
      OR sqlc.narg(lifecycle_state)::text = 'ALL'
      OR session_lifecycle_state(ts.ended_at) = sqlc.narg(lifecycle_state)::text
  )
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR ts.title ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR sub.subject_code ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR sub.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR EXISTS (
          SELECT 1
          FROM session_groups sg_s
          LEFT JOIN academic_groups ag_s ON ag_s.id = sg_s.academic_group_id
          LEFT JOIN special_groups spg_s ON spg_s.id = sg_s.special_group_id
          WHERE sg_s.session_id = ts.id
            AND (
                (
                    sg_s.group_type = 'ACADEMIC'
                    AND ag_s.search_text ILIKE sqlc.narg(search_like)::text ESCAPE '\'
                    AND (
                        sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
                        OR (
                            sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
                            AND EXISTS (
                                SELECT 1
                                FROM academic_group_instructor_allocations agia_s
                                WHERE agia_s.academic_group_id = sg_s.academic_group_id
                                  AND agia_s.instructor_id = sqlc.arg(viewer_id)::uuid
                                  AND agia_s.revoked_at IS NULL
                            )
                        )
                        OR (
                            sqlc.arg(viewer_role)::text = 'STUDENT'
                            AND EXISTS (
                                SELECT 1
                                FROM academic_group_memberships agm_s
                                WHERE agm_s.academic_group_id = sg_s.academic_group_id
                                  AND agm_s.student_id = sqlc.arg(viewer_id)::uuid
                                  AND (
                                      sg_s.sub_batch_id IS NULL
                                      OR EXISTS (
                                          SELECT 1
                                          FROM academic_sub_batch_memberships sbm_s
                                          WHERE sbm_s.parent_membership_id = agm_s.id
                                            AND sbm_s.sub_batch_id = sg_s.sub_batch_id
                                            AND ts.created_at >= sbm_s.started_at
                                            AND ts.created_at < COALESCE(sbm_s.ended_at, 'infinity'::timestamptz)
                                      )
                                  )
                            )
                        )
                    )
                )
                OR (
                    sg_s.group_type = 'SPECIAL'
                    AND spg_s.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
                    AND (
                        sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
                        OR (
                            sqlc.arg(viewer_role)::text IN ('FACULTY', 'GUEST_INSTRUCTOR')
                            AND EXISTS (
                                SELECT 1
                                FROM special_group_instructor_allocations sgia_s
                                WHERE sgia_s.special_group_id = sg_s.special_group_id
                                  AND sgia_s.instructor_id = sqlc.arg(viewer_id)::uuid
                                  AND sgia_s.revoked_at IS NULL
                            )
                        )
                        OR (
                            sqlc.arg(viewer_role)::text = 'STUDENT'
                            AND EXISTS (
                                SELECT 1
                                FROM special_group_memberships sgm_s
                                WHERE sgm_s.special_group_id = sg_s.special_group_id
                                  AND sgm_s.person_id = sqlc.arg(viewer_id)::uuid
                                  AND sgm_s.ended_at IS NULL
                            )
                        )
                    )
                )
            )
      )
      OR (
          sqlc.arg(include_content)::boolean = true
          AND (
              EXISTS (
                  SELECT 1
                  FROM session_text_blocks stb_s
                  WHERE stb_s.session_id = ts.id
                    AND stb_s.content ILIKE sqlc.narg(search_like)::text ESCAPE '\'
              )
              OR EXISTS (
                  SELECT 1
                  FROM file_objects fo_s
                  WHERE fo_s.session_id = ts.id
                    AND fo_s.upload_status = 'COMPLETE'
                    AND fo_s.filename ILIKE sqlc.narg(search_like)::text ESCAPE '\'
              )
          )
      )
  )
  AND (
      sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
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
  )
ORDER BY ts.started_at DESC, ts.created_at DESC, ts.id DESC
LIMIT sqlc.arg(page_limit)::int OFFSET sqlc.arg(page_offset)::int;

-- name: CountTeachingSessions :one
SELECT COUNT(*)::bigint AS total_count
FROM teaching_sessions ts
LEFT JOIN subjects sub ON sub.id = ts.subject_id
WHERE (sqlc.narg(group_type)::text IS NULL OR ts.group_type = sqlc.narg(group_type)::text)
  AND (
      sqlc.narg(academic_group_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM session_groups sg
          WHERE sg.session_id = ts.id
            AND sg.academic_group_id = sqlc.narg(academic_group_id)::uuid
      )
  )
  AND (
      sqlc.narg(special_group_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM session_groups sg
          WHERE sg.session_id = ts.id
            AND sg.special_group_id = sqlc.narg(special_group_id)::uuid
      )
  )
  AND (
      sqlc.narg(sub_batch_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM session_groups sg
          WHERE sg.session_id = ts.id
            AND sg.sub_batch_id = sqlc.narg(sub_batch_id)::uuid
      )
  )
  AND (sqlc.narg(subject_id)::uuid IS NULL OR ts.subject_id = sqlc.narg(subject_id)::uuid)
  AND (sqlc.narg(from_ts)::timestamptz IS NULL OR ts.started_at >= sqlc.narg(from_ts)::timestamptz)
  AND (sqlc.narg(to_ts)::timestamptz IS NULL OR ts.started_at < sqlc.narg(to_ts)::timestamptz)
  AND (
      sqlc.narg(lifecycle_state)::text IS NULL
      OR sqlc.narg(lifecycle_state)::text = 'ALL'
      OR session_lifecycle_state(ts.ended_at) = sqlc.narg(lifecycle_state)::text
  )
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR ts.title ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR sub.subject_code ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR sub.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR EXISTS (
          SELECT 1
          FROM session_groups sg_s
          LEFT JOIN academic_groups ag_s ON ag_s.id = sg_s.academic_group_id
          LEFT JOIN special_groups spg_s ON spg_s.id = sg_s.special_group_id
          WHERE sg_s.session_id = ts.id
            AND (
                (
                    sg_s.group_type = 'ACADEMIC'
                    AND ag_s.search_text ILIKE sqlc.narg(search_like)::text ESCAPE '\'
                    AND (
                        sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
                        OR (
                            sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
                            AND EXISTS (
                                SELECT 1
                                FROM academic_group_instructor_allocations agia_s
                                WHERE agia_s.academic_group_id = sg_s.academic_group_id
                                  AND agia_s.instructor_id = sqlc.arg(viewer_id)::uuid
                                  AND agia_s.revoked_at IS NULL
                            )
                        )
                        OR (
                            sqlc.arg(viewer_role)::text = 'STUDENT'
                            AND EXISTS (
                                SELECT 1
                                FROM academic_group_memberships agm_s
                                WHERE agm_s.academic_group_id = sg_s.academic_group_id
                                  AND agm_s.student_id = sqlc.arg(viewer_id)::uuid
                                  AND (
                                      sg_s.sub_batch_id IS NULL
                                      OR EXISTS (
                                          SELECT 1
                                          FROM academic_sub_batch_memberships sbm_s
                                          WHERE sbm_s.parent_membership_id = agm_s.id
                                            AND sbm_s.sub_batch_id = sg_s.sub_batch_id
                                            AND ts.created_at >= sbm_s.started_at
                                            AND ts.created_at < COALESCE(sbm_s.ended_at, 'infinity'::timestamptz)
                                      )
                                  )
                            )
                        )
                    )
                )
                OR (
                    sg_s.group_type = 'SPECIAL'
                    AND spg_s.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
                    AND (
                        sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
                        OR (
                            sqlc.arg(viewer_role)::text IN ('FACULTY', 'GUEST_INSTRUCTOR')
                            AND EXISTS (
                                SELECT 1
                                FROM special_group_instructor_allocations sgia_s
                                WHERE sgia_s.special_group_id = sg_s.special_group_id
                                  AND sgia_s.instructor_id = sqlc.arg(viewer_id)::uuid
                                  AND sgia_s.revoked_at IS NULL
                            )
                        )
                        OR (
                            sqlc.arg(viewer_role)::text = 'STUDENT'
                            AND EXISTS (
                                SELECT 1
                                FROM special_group_memberships sgm_s
                                WHERE sgm_s.special_group_id = sg_s.special_group_id
                                  AND sgm_s.person_id = sqlc.arg(viewer_id)::uuid
                                  AND sgm_s.ended_at IS NULL
                            )
                        )
                    )
                )
            )
      )
      OR (
          sqlc.arg(include_content)::boolean = true
          AND (
              EXISTS (
                  SELECT 1
                  FROM session_text_blocks stb_s
                  WHERE stb_s.session_id = ts.id
                    AND stb_s.content ILIKE sqlc.narg(search_like)::text ESCAPE '\'
              )
              OR EXISTS (
                  SELECT 1
                  FROM file_objects fo_s
                  WHERE fo_s.session_id = ts.id
                    AND fo_s.upload_status = 'COMPLETE'
                    AND fo_s.filename ILIKE sqlc.narg(search_like)::text ESCAPE '\'
              )
          )
      )
  )
  AND (
      sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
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
  );

-- name: GetSessionsCalendarSummary :many
SELECT
    (ts.started_at AT TIME ZONE sqlc.arg(tz)::text)::date AS day_date,
    COUNT(*)::int AS total_count,
    COUNT(*) FILTER (WHERE ts.ended_at IS NULL)::int AS live_count
FROM teaching_sessions ts
LEFT JOIN subjects sub ON sub.id = ts.subject_id
WHERE ts.started_at >= sqlc.arg(from_ts)::timestamptz
  AND ts.started_at < sqlc.arg(to_ts)::timestamptz
  AND (sqlc.narg(group_type)::text IS NULL OR ts.group_type = sqlc.narg(group_type)::text)
  AND (
      sqlc.narg(academic_group_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM session_groups sg
          WHERE sg.session_id = ts.id
            AND sg.academic_group_id = sqlc.narg(academic_group_id)::uuid
      )
  )
  AND (
      sqlc.narg(special_group_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM session_groups sg
          WHERE sg.session_id = ts.id
            AND sg.special_group_id = sqlc.narg(special_group_id)::uuid
      )
  )
  AND (
      sqlc.narg(sub_batch_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM session_groups sg
          WHERE sg.session_id = ts.id
            AND sg.sub_batch_id = sqlc.narg(sub_batch_id)::uuid
      )
  )
  AND (sqlc.narg(subject_id)::uuid IS NULL OR ts.subject_id = sqlc.narg(subject_id)::uuid)
  AND (
      sqlc.narg(lifecycle_state)::text IS NULL
      OR sqlc.narg(lifecycle_state)::text = 'ALL'
      OR session_lifecycle_state(ts.ended_at) = sqlc.narg(lifecycle_state)::text
  )
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR ts.title ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR sub.subject_code ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR sub.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR EXISTS (
          SELECT 1
          FROM session_groups sg_s
          LEFT JOIN academic_groups ag_s ON ag_s.id = sg_s.academic_group_id
          LEFT JOIN special_groups spg_s ON spg_s.id = sg_s.special_group_id
          WHERE sg_s.session_id = ts.id
            AND (
                (
                    sg_s.group_type = 'ACADEMIC'
                    AND ag_s.search_text ILIKE sqlc.narg(search_like)::text ESCAPE '\'
                    AND (
                        sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
                        OR (
                            sqlc.arg(viewer_role)::text = 'GUEST_INSTRUCTOR'
                            AND EXISTS (
                                SELECT 1
                                FROM academic_group_instructor_allocations agia_s
                                WHERE agia_s.academic_group_id = sg_s.academic_group_id
                                  AND agia_s.instructor_id = sqlc.arg(viewer_id)::uuid
                                  AND agia_s.revoked_at IS NULL
                            )
                        )
                        OR (
                            sqlc.arg(viewer_role)::text = 'STUDENT'
                            AND EXISTS (
                                SELECT 1
                                FROM academic_group_memberships agm_s
                                WHERE agm_s.academic_group_id = sg_s.academic_group_id
                                  AND agm_s.student_id = sqlc.arg(viewer_id)::uuid
                                  AND (
                                      sg_s.sub_batch_id IS NULL
                                      OR EXISTS (
                                          SELECT 1
                                          FROM academic_sub_batch_memberships sbm_s
                                          WHERE sbm_s.parent_membership_id = agm_s.id
                                            AND sbm_s.sub_batch_id = sg_s.sub_batch_id
                                            AND ts.created_at >= sbm_s.started_at
                                            AND ts.created_at < COALESCE(sbm_s.ended_at, 'infinity'::timestamptz)
                                      )
                                  )
                            )
                        )
                    )
                )
                OR (
                    sg_s.group_type = 'SPECIAL'
                    AND spg_s.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
                    AND (
                        sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
                        OR (
                            sqlc.arg(viewer_role)::text IN ('FACULTY', 'GUEST_INSTRUCTOR')
                            AND EXISTS (
                                SELECT 1
                                FROM special_group_instructor_allocations sgia_s
                                WHERE sgia_s.special_group_id = sg_s.special_group_id
                                  AND sgia_s.instructor_id = sqlc.arg(viewer_id)::uuid
                                  AND sgia_s.revoked_at IS NULL
                            )
                        )
                        OR (
                            sqlc.arg(viewer_role)::text = 'STUDENT'
                            AND EXISTS (
                                SELECT 1
                                FROM special_group_memberships sgm_s
                                WHERE sgm_s.special_group_id = sg_s.special_group_id
                                  AND sgm_s.person_id = sqlc.arg(viewer_id)::uuid
                                  AND sgm_s.ended_at IS NULL
                            )
                        )
                    )
                )
            )
      )
      OR (
          sqlc.arg(include_content)::boolean = true
          AND (
              EXISTS (
                  SELECT 1
                  FROM session_text_blocks stb_s
                  WHERE stb_s.session_id = ts.id
                    AND stb_s.content ILIKE sqlc.narg(search_like)::text ESCAPE '\'
              )
              OR EXISTS (
                  SELECT 1
                  FROM file_objects fo_s
                  WHERE fo_s.session_id = ts.id
                    AND fo_s.upload_status = 'COMPLETE'
                    AND fo_s.filename ILIKE sqlc.narg(search_like)::text ESCAPE '\'
              )
          )
      )
  )
  AND (
      sqlc.arg(viewer_role)::text IN ('ADMIN', 'MANAGEMENT')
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
  )
GROUP BY 1
ORDER BY 1 ASC;

-- name: UpdateTeachingSessionTitle :exec
UPDATE teaching_sessions
SET title = $2,
    updated_at = now()
WHERE id = $1;

-- name: EndTeachingSession :exec
UPDATE teaching_sessions
SET ended_at = now(),
    updated_at = now()
WHERE id = $1;

-- name: ListSessionFileObjectKeys :many
SELECT object_key
FROM file_objects
WHERE session_id = $1;

-- name: DeleteTeachingSession :exec
DELETE FROM teaching_sessions
WHERE id = $1;

-- name: ListSessionTextBlocks :many
SELECT id, session_id, position, content, created_at, updated_at
FROM session_text_blocks
WHERE session_id = $1
ORDER BY position ASC;

-- name: GetMaxTextBlockPosition :one
SELECT COALESCE(MAX(position), 0)::int AS max_position
FROM session_text_blocks
WHERE session_id = $1;

-- name: CreateSessionTextBlock :one
INSERT INTO session_text_blocks (session_id, position, content)
VALUES ($1, $2, $3)
RETURNING id, session_id, position, content, created_at, updated_at;

-- name: UpdateSessionTextBlockContent :one
UPDATE session_text_blocks
SET content = $3,
    updated_at = now()
WHERE id = $1
  AND session_id = $2
RETURNING id, session_id, position, content, created_at, updated_at;

-- name: UpdateSessionTextBlockPosition :exec
UPDATE session_text_blocks
SET position = $3,
    updated_at = now()
WHERE id = $1
  AND session_id = $2;

-- name: DeleteSessionTextBlock :execrows
DELETE FROM session_text_blocks
WHERE id = $1
  AND session_id = $2;

-- name: ListMaterialSectionsBySession :many
SELECT id, session_id, name, created_at, updated_at
FROM material_sections
WHERE session_id = $1
ORDER BY lower(name) ASC, created_at ASC;

-- name: ListCompleteFileObjectsBySession :many
SELECT
    id,
    material_section_id,
    session_id,
    filename,
    object_key,
    content_type,
    size_bytes,
    sha256_hex,
    upload_status,
    uploaded_by,
    replace_file_id,
    created_at,
    completed_at
FROM file_objects
WHERE session_id = $1
  AND upload_status = 'COMPLETE'
ORDER BY lower(filename) ASC, created_at ASC;

-- name: RenameMaterialSection :one
UPDATE material_sections
SET name = $3,
    updated_at = now()
WHERE id = $1
  AND session_id = $2
RETURNING id, session_id, name, created_at, updated_at;

-- name: ListSectionFileObjectKeys :many
SELECT object_key
FROM file_objects
WHERE material_section_id = $1;

-- name: DeleteMaterialSection :execrows
DELETE FROM material_sections
WHERE id = $1
  AND session_id = $2;

-- name: InsertSessionAcademicAudiencesBatch :exec
INSERT INTO session_groups (session_id, group_type, academic_group_id, sub_batch_id, special_group_id)
SELECT sqlc.arg(session_id)::uuid, 'ACADEMIC', ag_t.val, sb_t.val, NULL
FROM unnest(sqlc.arg(academic_group_ids)::uuid[]) WITH ORDINALITY AS ag_t(val, ord)
JOIN unnest(sqlc.arg(sub_batch_ids)::uuid[]) WITH ORDINALITY AS sb_t(val, ord) USING (ord)
ON CONFLICT DO NOTHING;

-- name: InsertSessionSpecialGroupsBatch :exec
INSERT INTO session_groups (session_id, group_type, academic_group_id, sub_batch_id, special_group_id)
SELECT sqlc.arg(session_id)::uuid, 'SPECIAL', NULL, NULL, g.id
FROM unnest(sqlc.arg(special_group_ids)::uuid[]) AS g(id)
ON CONFLICT (session_id, special_group_id) WHERE group_type = 'SPECIAL' DO NOTHING;

-- name: ReorderSessionTextBlocksBatch :exec
UPDATE session_text_blocks stb
SET position = ord.pos::int,
    updated_at = now()
FROM unnest(sqlc.arg(ids)::uuid[]) WITH ORDINALITY AS ord(id, pos)
WHERE stb.session_id = sqlc.arg(session_id)::uuid
  AND stb.id = ord.id;
