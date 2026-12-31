-- name: GetSessionAuthAndLockState :one
SELECT
    id,
    group_type,
    instructor_id,
    ended_at,
    CASE
        WHEN ended_at IS NULL THEN 'LIVE'
        WHEN ended_at > now() - interval '24 hours' THEN 'ENDED'
        ELSE 'LOCKED'
    END::text AS lifecycle_state
FROM teaching_sessions
WHERE id = $1;

-- name: GetSessionAuthAndLockStateForUpdate :one
SELECT
    id,
    group_type,
    instructor_id,
    ended_at,
    CASE
        WHEN ended_at IS NULL THEN 'LIVE'
        WHEN ended_at > now() - interval '24 hours' THEN 'ENDED'
        ELSE 'LOCKED'
    END::text AS lifecycle_state
FROM teaching_sessions
WHERE id = $1
FOR UPDATE;

-- name: CountSessionGroups :one
SELECT count(*)::bigint
FROM session_groups
WHERE session_id = $1;

-- name: CountActiveAcademicAllocationsForSession :one
SELECT count(*)::bigint
FROM session_groups sg
JOIN academic_group_instructor_allocations agia
  ON agia.academic_group_id = sg.academic_group_id
WHERE sg.session_id = $1
  AND sg.group_type = 'ACADEMIC'
  AND agia.instructor_id = $2
  AND agia.revoked_at IS NULL;

-- name: CountActiveSpecialAllocationsForSession :one
SELECT count(*)::bigint
FROM session_groups sg
JOIN special_group_instructor_allocations sgia
  ON sgia.special_group_id = sg.special_group_id
WHERE sg.session_id = $1
  AND sg.group_type = 'SPECIAL'
  AND sgia.instructor_id = $2
  AND sgia.revoked_at IS NULL;

-- name: IsStudentEligibleForSession :one
SELECT (
    EXISTS (
        SELECT 1
        FROM teaching_sessions ts
        JOIN session_groups sg ON sg.session_id = ts.id
        JOIN academic_group_memberships agm ON agm.academic_group_id = sg.academic_group_id
        WHERE ts.id = $1
          AND ts.group_type = 'ACADEMIC'
          AND sg.group_type = 'ACADEMIC'
          AND agm.student_id = $2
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
    ) OR EXISTS (
        SELECT 1
        FROM teaching_sessions ts
        JOIN session_groups sg ON sg.session_id = ts.id
        JOIN special_group_memberships sgm ON sgm.special_group_id = sg.special_group_id
        WHERE ts.id = $1
          AND ts.group_type = 'SPECIAL'
          AND sg.group_type = 'SPECIAL'
          AND sgm.person_id = $2
          AND sgm.ended_at IS NULL
    )
)::boolean AS eligible;

-- name: GetMaterialSectionByIDAndSessionForUpdate :one
SELECT id, session_id, name, created_at, updated_at
FROM material_sections
WHERE id = $1
  AND session_id = $2
FOR UPDATE;

-- name: GetMaterialSectionBySessionAndNameLowerForUpdate :one
SELECT id, session_id, name, created_at, updated_at
FROM material_sections
WHERE session_id = $1
  AND lower(name) = lower($2)
FOR UPDATE;

-- name: InsertMaterialSection :one
INSERT INTO material_sections (session_id, name)
VALUES ($1, $2)
RETURNING id, session_id, name, created_at, updated_at;

-- name: GetFileObjectByID :one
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
WHERE id = $1;

-- name: GetFileObjectByIDForUpdate :one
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
WHERE id = $1
FOR UPDATE;

-- name: CheckFileCollisionInSection :one
SELECT EXISTS (
    SELECT 1
    FROM file_objects
    WHERE material_section_id = $1
      AND lower(filename) = lower($2)
      AND upload_status != 'FAILED'
      AND (sqlc.narg(exclude_file_id)::uuid IS NULL OR id != sqlc.narg(exclude_file_id)::uuid)
)::boolean AS collides;

-- name: CreatePendingFileObject :one
INSERT INTO file_objects (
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
    replace_file_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'PENDING', $9, $10)
RETURNING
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
    completed_at;

-- name: CompleteFileObject :one
UPDATE file_objects
SET upload_status = 'COMPLETE',
    replace_file_id = NULL,
    completed_at = now()
WHERE id = $1
RETURNING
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
    completed_at;

-- name: MarkFileObjectFailed :exec
UPDATE file_objects
SET upload_status = 'FAILED'
WHERE id = $1
  AND upload_status = 'PENDING';

-- name: DeleteFileObjectByID :one
DELETE FROM file_objects
WHERE id = $1
RETURNING object_key;

-- name: MoveFileObjectSection :one
UPDATE file_objects
SET material_section_id = $2
WHERE id = $1
RETURNING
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
    completed_at;

-- name: ListOrphanPendingFiles :many
SELECT id, object_key
FROM file_objects
WHERE upload_status = 'PENDING'
  AND created_at < $1
ORDER BY created_at ASC;

-- name: MarkOrphanPendingFileFailed :execrows
UPDATE file_objects
SET upload_status = 'FAILED'
WHERE id = $1
  AND upload_status = 'PENDING';

-- name: PruneOldFailedFileObjects :execrows
DELETE FROM file_objects
WHERE upload_status = 'FAILED'
  AND created_at < $1;

-- name: MarkOrphanPendingFilesFailedBatch :many
UPDATE file_objects
SET upload_status = 'FAILED'
WHERE id = ANY(sqlc.arg(ids)::uuid[])
  AND upload_status = 'PENDING'
RETURNING id, object_key;
