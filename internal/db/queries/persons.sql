-- name: GetPersonByEmailForUpdate :one
SELECT id, name, email, phone, account_status, password_hash, google_sub, created_at, updated_at
FROM persons
WHERE lower(email) = lower($1)
FOR UPDATE;

-- name: GetPersonByIDForUpdate :one
SELECT id, name, email, phone, account_status, password_hash, google_sub, created_at, updated_at
FROM persons
WHERE id = $1
FOR UPDATE;

-- name: GetPersonDetailsByID :one
SELECT
    p.id,
    p.name,
    p.email,
    p.phone,
    p.account_status,
    (p.password_hash IS NOT NULL)::boolean AS has_password,
    (p.google_sub IS NOT NULL)::boolean AS google_linked,
    sa.enrollment_number,
    ea.employee_id,
    p.created_at,
    p.updated_at
FROM persons p
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
LEFT JOIN employee_affiliations ea ON ea.person_id = p.id
WHERE p.id = $1;

-- name: ListPersonRoles :many
SELECT role
FROM person_roles
WHERE person_id = $1
ORDER BY CASE role
    WHEN 'ADMIN' THEN 1
    WHEN 'MANAGEMENT' THEN 2
    WHEN 'FACULTY' THEN 3
    WHEN 'GUEST_INSTRUCTOR' THEN 4
    WHEN 'STUDENT' THEN 5
    ELSE 6
END;

-- name: BindPersonGoogleSub :exec
UPDATE persons
SET google_sub = $2, updated_at = now()
WHERE id = $1;

-- name: UnlinkPersonGoogleSub :one
UPDATE persons
SET google_sub = NULL, updated_at = now()
WHERE id = $1
RETURNING id;

-- name: UpdatePersonPasswordHash :exec
UPDATE persons
SET password_hash = $2, updated_at = now()
WHERE id = $1;

-- name: DeactivatePersonRecord :exec
UPDATE persons
SET account_status = 'DEACTIVATED', updated_at = now()
WHERE id = $1;

-- name: CreatePersonRecord :one
INSERT INTO persons (name, email, phone, account_status)
VALUES ($1, $2, $3, 'ACTIVE')
RETURNING id, name, email, phone, account_status, created_at, updated_at;

-- name: UpsertBootstrapAdminPerson :one
INSERT INTO persons (name, email, account_status)
VALUES ($1, $2, 'ACTIVE')
ON CONFLICT (lower(email)) DO UPDATE
SET name = EXCLUDED.name,
    account_status = 'ACTIVE',
    updated_at = now()
RETURNING id;

-- name: InsertStudentAffiliation :exec
INSERT INTO student_affiliations (person_id, enrollment_number)
VALUES ($1, $2);

-- name: GetStudentAffiliationByPersonID :one
SELECT person_id, enrollment_number, created_at
FROM student_affiliations
WHERE person_id = $1;

-- name: InsertEmployeeAffiliation :exec
INSERT INTO employee_affiliations (person_id, employee_id)
VALUES ($1, $2);

-- name: GetEmployeeAffiliationByPersonID :one
SELECT person_id, employee_id, created_at
FROM employee_affiliations
WHERE person_id = $1;

-- name: GrantPersonRole :exec
INSERT INTO person_roles (person_id, role)
VALUES ($1, $2)
ON CONFLICT (person_id, role) DO NOTHING;

-- name: RevokePersonRole :exec
DELETE FROM person_roles
WHERE person_id = $1 AND role = $2;

-- name: HasActivePersonSession :one
SELECT EXISTS (
    SELECT 1
    FROM person_sessions
    WHERE person_id = $1
      AND revoked_at IS NULL
      AND idle_expires_at > now()
) AS has_active;

-- name: RevokeAllActiveSessionsForPerson :exec
UPDATE person_sessions
SET revoked_at = now()
WHERE person_id = $1
  AND revoked_at IS NULL;

-- name: RevokeActiveSessionsByPersonAndRole :exec
UPDATE person_sessions
SET revoked_at = now()
WHERE person_id = $1
  AND active_role = $2
  AND revoked_at IS NULL;

-- name: CreatePersonSession :one
INSERT INTO person_sessions (person_id, token_hash, active_role, idle_expires_at)
VALUES (
    $1,
    $2,
    $3,
    LEAST(
        now() + make_interval(secs => sqlc.arg(idle_ttl_secs)::double precision),
        now() + make_interval(secs => sqlc.arg(max_ttl_secs)::double precision)
    )
)
RETURNING id, person_id, active_role, created_at, last_seen_at, idle_expires_at;

-- name: GetActiveSessionByTokenHash :one
SELECT
    s.id AS session_id,
    s.person_id,
    s.active_role,
    s.created_at,
    s.last_seen_at,
    s.idle_expires_at,
    p.name,
    p.email
FROM person_sessions s
JOIN persons p ON p.id = s.person_id
WHERE s.token_hash = $1
  AND s.revoked_at IS NULL
  AND s.idle_expires_at > now()
  AND p.account_status = 'ACTIVE'
  AND EXISTS (
      SELECT 1 FROM person_roles pr
      WHERE pr.person_id = s.person_id AND pr.role = s.active_role
  );

-- name: TouchPersonSession :exec
UPDATE person_sessions
SET last_seen_at = now(),
    idle_expires_at = LEAST(
        now() + make_interval(secs => sqlc.arg(idle_ttl_secs)::double precision),
        created_at + make_interval(secs => sqlc.arg(max_ttl_secs)::double precision)
    )
WHERE id = $1
  AND revoked_at IS NULL;

-- name: RevokeSessionByID :exec
UPDATE person_sessions
SET revoked_at = now()
WHERE id = $1
  AND revoked_at IS NULL;

-- name: UpdateSessionActiveRole :exec
UPDATE person_sessions
SET active_role = $2
WHERE id = $1
  AND revoked_at IS NULL;

-- name: ListPersonSessions :many
SELECT id, active_role, created_at, last_seen_at, idle_expires_at, revoked_at
FROM person_sessions
WHERE person_id = $1
ORDER BY created_at DESC
LIMIT 20;

-- name: ListPeopleDirectory :many
SELECT
    p.id,
    p.name,
    p.email,
    p.phone,
    p.account_status,
    (p.google_sub IS NOT NULL)::boolean AS google_linked,
    sa.enrollment_number,
    ea.employee_id,
    p.created_at,
    COALESCE(
        ARRAY(
            SELECT pr.role
            FROM person_roles pr
            WHERE pr.person_id = p.id
            ORDER BY CASE pr.role
                WHEN 'ADMIN' THEN 1
                WHEN 'MANAGEMENT' THEN 2
                WHEN 'FACULTY' THEN 3
                WHEN 'GUEST_INSTRUCTOR' THEN 4
                WHEN 'STUDENT' THEN 5
                ELSE 6
            END
        ),
        ARRAY[]::text[]
    )::text[] AS roles
FROM persons p
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
LEFT JOIN employee_affiliations ea ON ea.person_id = p.id
WHERE (sqlc.narg(status)::text IS NULL OR p.account_status = sqlc.narg(status)::text)
  AND (
      sqlc.narg(role)::text IS NULL
      OR EXISTS (
          SELECT 1
          FROM person_roles prf
          WHERE prf.person_id = p.id
            AND prf.role = sqlc.narg(role)::text
      )
  )
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR p.name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR p.email ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR COALESCE(sa.enrollment_number, '') ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR COALESCE(ea.employee_id, '') ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  )
ORDER BY lower(p.name) ASC, p.created_at ASC;

-- name: GetPersonsStatusByIDs :many
SELECT id, account_status
FROM persons
WHERE id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY id ASC;

-- name: ResolvePersonsByIdentifiersLower :many
SELECT
    p.id,
    p.email,
    p.account_status,
    sa.enrollment_number,
    ea.employee_id
FROM persons p
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
LEFT JOIN employee_affiliations ea ON ea.person_id = p.id
WHERE lower(p.email) = ANY(sqlc.arg(identifiers)::text[])
   OR lower(sa.enrollment_number) = ANY(sqlc.arg(identifiers)::text[])
   OR lower(ea.employee_id) = ANY(sqlc.arg(identifiers)::text[])
ORDER BY p.id ASC;
