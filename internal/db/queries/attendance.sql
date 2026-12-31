-- name: ListAttendanceStatuses :many
SELECT
    id,
    code,
    label,
    tone,
    display_order,
    is_system,
    is_active,
    created_at,
    updated_at
FROM attendance_statuses
WHERE (sqlc.arg(include_inactive)::boolean = true OR is_active = true)
ORDER BY display_order ASC, code ASC;

-- name: GetAttendanceStatusByID :one
SELECT
    id,
    code,
    label,
    tone,
    display_order,
    is_system,
    is_active,
    created_at,
    updated_at
FROM attendance_statuses
WHERE id = $1;

-- name: GetAttendanceStatusByCode :one
SELECT
    id,
    code,
    label,
    tone,
    display_order,
    is_system,
    is_active,
    created_at,
    updated_at
FROM attendance_statuses
WHERE code = $1;

-- name: CreateAttendanceStatus :one
INSERT INTO attendance_statuses (code, label, tone, display_order, is_system, is_active)
VALUES ($1, $2, $3, $4, FALSE, TRUE)
RETURNING id, code, label, tone, display_order, is_system, is_active, created_at, updated_at;

-- name: UpdateAttendanceStatus :one
UPDATE attendance_statuses
SET label = $2,
    tone = $3,
    display_order = $4,
    is_active = $5,
    updated_at = now()
WHERE id = $1
RETURNING id, code, label, tone, display_order, is_system, is_active, created_at, updated_at;

-- name: GetSessionAttendanceState :one
SELECT
    session_id,
    status,
    taken_at,
    taken_by,
    last_updated_at,
    last_updated_by
FROM session_attendance_states
WHERE session_id = $1;

-- name: UpsertSessionAttendanceStateTaken :one
INSERT INTO session_attendance_states (
    session_id,
    status,
    taken_at,
    taken_by,
    last_updated_at,
    last_updated_by
)
VALUES ($1, 'TAKEN', now(), $2, now(), $2)
ON CONFLICT (session_id) DO UPDATE
SET status          = 'TAKEN',
    taken_at        = COALESCE(session_attendance_states.taken_at, now()),
    taken_by        = COALESCE(session_attendance_states.taken_by, EXCLUDED.taken_by),
    last_updated_at = now(),
    last_updated_by = EXCLUDED.last_updated_by
RETURNING session_id, status, taken_at, taken_by, last_updated_at, last_updated_by;

-- name: MarkSessionAttendanceNotTaken :one
INSERT INTO session_attendance_states (
    session_id,
    status,
    taken_at,
    taken_by,
    last_updated_at,
    last_updated_by
)
VALUES ($1, 'NOT_TAKEN', NULL, NULL, now(), $2)
ON CONFLICT (session_id) DO UPDATE
SET status          = 'NOT_TAKEN',
    taken_at        = NULL,
    taken_by        = NULL,
    last_updated_at = now(),
    last_updated_by = EXCLUDED.last_updated_by
RETURNING session_id, status, taken_at, taken_by, last_updated_at, last_updated_by;

-- name: ListSessionAttendanceMarks :many
SELECT
    sa.session_id,
    sa.student_id,
    sa.status_id,
    st.code AS status_code,
    st.label AS status_label,
    st.tone AS status_tone,
    sa.note,
    sa.marked_by,
    sa.marked_at
FROM session_attendance sa
JOIN attendance_statuses st ON st.id = sa.status_id
WHERE sa.session_id = $1
ORDER BY sa.student_id ASC;

-- name: UpsertSessionAttendanceBatch :many
INSERT INTO session_attendance (session_id, student_id, status_id, note, marked_by, marked_at)
SELECT sqlc.arg(session_id)::uuid, st.val, sta.val, nt.val, sqlc.arg(marked_by)::uuid, now()
FROM unnest(sqlc.arg(student_ids)::uuid[]) WITH ORDINALITY AS st(val, ord)
JOIN unnest(sqlc.arg(status_ids)::uuid[]) WITH ORDINALITY AS sta(val, ord) USING (ord)
JOIN unnest(sqlc.arg(notes)::text[]) WITH ORDINALITY AS nt(val, ord) USING (ord)
ORDER BY st.val ASC
ON CONFLICT (session_id, student_id) DO UPDATE
SET status_id = EXCLUDED.status_id,
    note      = EXCLUDED.note,
    marked_by = EXCLUDED.marked_by,
    marked_at = EXCLUDED.marked_at
RETURNING session_id, student_id, status_id, note, marked_by, marked_at;

-- name: DeleteSessionAttendanceBatch :execrows
DELETE FROM session_attendance
WHERE session_id = $1
  AND student_id = ANY(sqlc.arg(student_ids)::uuid[]);

-- name: CountSessionAttendanceRows :one
SELECT count(*)::bigint AS row_count
FROM session_attendance
WHERE session_id = $1;

-- name: ListEligibleStudentsForSession :many
SELECT DISTINCT ON (p.id)
    p.id AS student_id,
    p.name,
    p.email,
    COALESCE(sta.enrollment_number, '')::text AS enrollment_number,
    sg.academic_group_id,
    sg.sub_batch_id,
    sb.name AS sub_batch_name,
    sg.special_group_id,
    spg.name AS special_group_name
FROM teaching_sessions ts
JOIN session_groups sg ON sg.session_id = ts.id
LEFT JOIN academic_sub_batches sb ON sb.id = sg.sub_batch_id
LEFT JOIN special_groups spg ON spg.id = sg.special_group_id
JOIN persons p ON (
    (
        sg.group_type = 'ACADEMIC'
        AND EXISTS (
            SELECT 1
            FROM academic_group_memberships agm
            JOIN person_roles pr ON pr.person_id = agm.student_id AND pr.role = 'STUDENT'
            WHERE agm.academic_group_id = sg.academic_group_id
              AND agm.student_id = p.id
              AND tstzrange(agm.started_at, COALESCE(agm.ended_at, 'infinity'::timestamptz), '[)') @> ts.started_at
              AND (
                  sg.sub_batch_id IS NULL
                  OR EXISTS (
                      SELECT 1
                      FROM academic_sub_batch_memberships sbm
                      WHERE sbm.parent_membership_id = agm.id
                        AND sbm.sub_batch_id = sg.sub_batch_id
                        AND tstzrange(sbm.started_at, COALESCE(sbm.ended_at, 'infinity'::timestamptz), '[)') @> ts.started_at
                  )
              )
        )
    )
    OR (
        sg.group_type = 'SPECIAL'
        AND EXISTS (
            SELECT 1
            FROM special_group_memberships sgm
            JOIN person_roles pr ON pr.person_id = sgm.person_id AND pr.role = 'STUDENT'
            WHERE sgm.special_group_id = sg.special_group_id
              AND sgm.person_id = p.id
              AND sgm.joined_at <= ts.started_at
              AND (sgm.ended_at IS NULL OR sgm.ended_at > ts.started_at)
        )
    )
)
LEFT JOIN student_affiliations sta ON sta.person_id = p.id
WHERE ts.id = $1
ORDER BY p.id ASC, sg.academic_group_id ASC NULLS LAST, sg.sub_batch_id ASC NULLS FIRST, sg.special_group_id ASC NULLS LAST;

-- name: IsStudentPointInTimeEligibleForSession :one
SELECT (
    EXISTS (
        SELECT 1
        FROM teaching_sessions ts
        JOIN session_groups sg ON sg.session_id = ts.id
        JOIN academic_group_memberships agm ON agm.academic_group_id = sg.academic_group_id
        JOIN person_roles pr ON pr.person_id = agm.student_id AND pr.role = 'STUDENT'
        WHERE ts.id = $1
          AND sg.group_type = 'ACADEMIC'
          AND agm.student_id = $2
          AND tstzrange(agm.started_at, COALESCE(agm.ended_at, 'infinity'::timestamptz), '[)') @> ts.started_at
          AND (
              sg.sub_batch_id IS NULL
              OR EXISTS (
                  SELECT 1
                  FROM academic_sub_batch_memberships sbm
                  WHERE sbm.parent_membership_id = agm.id
                    AND sbm.sub_batch_id = sg.sub_batch_id
                    AND tstzrange(sbm.started_at, COALESCE(sbm.ended_at, 'infinity'::timestamptz), '[)') @> ts.started_at
              )
          )
    )
    OR EXISTS (
        SELECT 1
        FROM teaching_sessions ts
        JOIN session_groups sg ON sg.session_id = ts.id
        JOIN special_group_memberships sgm ON sgm.special_group_id = sg.special_group_id
        JOIN person_roles pr ON pr.person_id = sgm.person_id AND pr.role = 'STUDENT'
        WHERE ts.id = $1
          AND sg.group_type = 'SPECIAL'
          AND sgm.person_id = $2
          AND sgm.ended_at IS NULL
          AND sgm.joined_at <= ts.started_at
    )
)::boolean AS eligible;

-- name: GetStudentSessionAttendance :one
SELECT
    sa.session_id,
    sa.student_id,
    sa.status_id,
    st.code AS status_code,
    st.label AS status_label,
    st.tone AS status_tone,
    sa.note,
    sa.marked_at
FROM session_attendance sa
JOIN attendance_statuses st ON st.id = sa.status_id
WHERE sa.session_id = $1
  AND sa.student_id = $2;

-- name: ListStudentTakenAttendanceRows :many
SELECT
    ts.id AS session_id,
    ts.anchor_id AS session_anchor_id,
    ts.title AS session_title,
    ts.group_type,
    ts.subject_id,
    sub.subject_code,
    sub.name AS subject_name,
    ts.started_at,
    ts.ended_at,
    sa.status_id,
    st.code AS status_code,
    st.label AS status_label,
    st.tone AS status_tone,
    st.display_order AS status_display_order,
    sa.note,
    sa.marked_at
FROM teaching_sessions ts
JOIN session_attendance_states sas ON sas.session_id = ts.id AND sas.status = 'TAKEN'
LEFT JOIN subjects sub ON sub.id = ts.subject_id
LEFT JOIN session_attendance sa ON sa.session_id = ts.id AND sa.student_id = sqlc.arg(student_id)::uuid
LEFT JOIN attendance_statuses st ON st.id = sa.status_id
WHERE (sqlc.narg(subject_id)::uuid IS NULL OR ts.subject_id = sqlc.narg(subject_id)::uuid)
  AND (
      sqlc.narg(academic_group_id)::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM session_groups sg_f
          WHERE sg_f.session_id = ts.id
            AND sg_f.academic_group_id = sqlc.narg(academic_group_id)::uuid
      )
  )
  AND (
      EXISTS (
          SELECT 1
          FROM session_groups sg
          JOIN academic_group_memberships agm ON agm.academic_group_id = sg.academic_group_id
          JOIN person_roles pr ON pr.person_id = agm.student_id AND pr.role = 'STUDENT'
          WHERE sg.session_id = ts.id
            AND sg.group_type = 'ACADEMIC'
            AND agm.student_id = sqlc.arg(student_id)::uuid
            AND tstzrange(agm.started_at, COALESCE(agm.ended_at, 'infinity'::timestamptz), '[)') @> ts.started_at
            AND (
                sg.sub_batch_id IS NULL
                OR EXISTS (
                    SELECT 1
                    FROM academic_sub_batch_memberships sbm
                    WHERE sbm.parent_membership_id = agm.id
                      AND sbm.sub_batch_id = sg.sub_batch_id
                      AND tstzrange(sbm.started_at, COALESCE(sbm.ended_at, 'infinity'::timestamptz), '[)') @> ts.started_at
                )
            )
      )
      OR EXISTS (
          SELECT 1
          FROM session_groups sg
          JOIN special_group_memberships sgm ON sgm.special_group_id = sg.special_group_id
          JOIN person_roles pr ON pr.person_id = sgm.person_id AND pr.role = 'STUDENT'
          WHERE sg.session_id = ts.id
            AND sg.group_type = 'SPECIAL'
            AND sgm.person_id = sqlc.arg(student_id)::uuid
            AND sgm.joined_at <= ts.started_at
            AND (sgm.ended_at IS NULL OR sgm.ended_at > ts.started_at)
      )
  )
ORDER BY ts.started_at DESC, ts.id DESC;

-- name: ListCohortAttendanceStudents :many
SELECT
    p.id AS student_id,
    p.name,
    p.email,
    COALESCE(sta.enrollment_number, '')::text AS enrollment_number,
    sb.id AS sub_batch_id,
    sb.name AS sub_batch_name
FROM academic_group_memberships agm
JOIN person_roles pr ON pr.person_id = agm.student_id AND pr.role = 'STUDENT'
JOIN persons p ON p.id = agm.student_id
LEFT JOIN student_affiliations sta ON sta.person_id = p.id
LEFT JOIN academic_sub_batch_memberships sbm
  ON sbm.parent_membership_id = agm.id
 AND sbm.ended_at IS NULL
LEFT JOIN academic_sub_batches sb ON sb.id = sbm.sub_batch_id
WHERE agm.academic_group_id = sqlc.arg(academic_group_id)::uuid
  AND agm.ended_at IS NULL
  AND (sqlc.narg(sub_batch_id)::uuid IS NULL OR sbm.sub_batch_id = sqlc.narg(sub_batch_id)::uuid)
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR p.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR p.email ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR sta.enrollment_number ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  )
ORDER BY lower(p.name) ASC, p.id ASC
LIMIT sqlc.arg(page_limit)::int
OFFSET sqlc.arg(page_offset)::int;

-- name: CountCohortAttendanceStudents :one
SELECT count(*)::int AS total_count
FROM academic_group_memberships agm
JOIN person_roles pr ON pr.person_id = agm.student_id AND pr.role = 'STUDENT'
JOIN persons p ON p.id = agm.student_id
LEFT JOIN student_affiliations sta ON sta.person_id = p.id
LEFT JOIN academic_sub_batch_memberships sbm
  ON sbm.parent_membership_id = agm.id
 AND sbm.ended_at IS NULL
WHERE agm.academic_group_id = sqlc.arg(academic_group_id)::uuid
  AND agm.ended_at IS NULL
  AND (sqlc.narg(sub_batch_id)::uuid IS NULL OR sbm.sub_batch_id = sqlc.narg(sub_batch_id)::uuid)
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR p.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR p.email ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR sta.enrollment_number ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  );

-- name: ListCohortTakenSessionsForStudents :many
SELECT DISTINCT ON (agm.student_id, ts.id)
    agm.student_id,
    ts.id AS session_id,
    sa.status_id,
    st.code AS status_code,
    st.label AS status_label,
    st.tone AS status_tone,
    st.display_order AS status_display_order
FROM academic_group_memberships agm
JOIN person_roles pr ON pr.person_id = agm.student_id AND pr.role = 'STUDENT'
JOIN session_groups sg
  ON sg.academic_group_id = agm.academic_group_id
 AND sg.group_type = 'ACADEMIC'
JOIN teaching_sessions ts ON ts.id = sg.session_id
JOIN session_attendance_states sas ON sas.session_id = ts.id AND sas.status = 'TAKEN'
LEFT JOIN session_attendance sa ON sa.session_id = ts.id AND sa.student_id = agm.student_id
LEFT JOIN attendance_statuses st ON st.id = sa.status_id
WHERE agm.academic_group_id = sqlc.arg(academic_group_id)::uuid
  AND agm.student_id = ANY(sqlc.arg(student_ids)::uuid[])
  AND tstzrange(agm.started_at, COALESCE(agm.ended_at, 'infinity'::timestamptz), '[)') @> ts.started_at
  AND (sqlc.narg(subject_id)::uuid IS NULL OR ts.subject_id = sqlc.narg(subject_id)::uuid)
  AND (sqlc.narg(sub_batch_id)::uuid IS NULL OR sg.sub_batch_id = sqlc.narg(sub_batch_id)::uuid OR sg.sub_batch_id IS NULL)
  AND (
      sg.sub_batch_id IS NULL
      OR EXISTS (
          SELECT 1
          FROM academic_sub_batch_memberships sbm
          WHERE sbm.parent_membership_id = agm.id
            AND sbm.sub_batch_id = sg.sub_batch_id
            AND tstzrange(sbm.started_at, COALESCE(sbm.ended_at, 'infinity'::timestamptz), '[)') @> ts.started_at
      )
  )
ORDER BY agm.student_id ASC, ts.id DESC, ts.started_at DESC;
