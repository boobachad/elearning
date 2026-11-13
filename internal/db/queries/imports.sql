-- name: GetAcademicGroupsByIDs :many
SELECT
    id,
    anchor_id,
    canonical_key,
    tiers,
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
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: GetPersonDetailsByEmailLower :one
SELECT
    p.id,
    p.name,
    p.email,
    p.account_status,
    sa.enrollment_number,
    ea.employee_id,
    COALESCE(
        ARRAY(
            SELECT pr.role
            FROM person_roles pr
            WHERE pr.person_id = p.id
            ORDER BY pr.role ASC
        ),
        ARRAY[]::text[]
    )::text[] AS roles
FROM persons p
LEFT JOIN student_affiliations sa ON sa.person_id = p.id
LEFT JOIN employee_affiliations ea ON ea.person_id = p.id
WHERE lower(p.email) = lower($1);

-- name: GetPersonDetailsByEnrollmentLower :one
SELECT
    p.id,
    p.name,
    p.email,
    p.account_status,
    sa.enrollment_number,
    ea.employee_id,
    COALESCE(
        ARRAY(
            SELECT pr.role
            FROM person_roles pr
            WHERE pr.person_id = p.id
            ORDER BY pr.role ASC
        ),
        ARRAY[]::text[]
    )::text[] AS roles
FROM student_affiliations sa
JOIN persons p ON p.id = sa.person_id
LEFT JOIN employee_affiliations ea ON ea.person_id = p.id
WHERE lower(sa.enrollment_number) = lower($1);

-- name: GetStudentAffiliationByEnrollmentLower :one
SELECT person_id, enrollment_number
FROM student_affiliations
WHERE lower(enrollment_number) = lower($1);

-- name: GetEmployeeAffiliationByEmployeeIDLower :one
SELECT person_id, employee_id
FROM employee_affiliations
WHERE lower(employee_id) = lower($1);

-- name: GetActiveStudentMembershipReadOnly :one
SELECT id, academic_group_id, student_id, started_at, ended_at, created_at
FROM academic_group_memberships
WHERE student_id = $1
  AND ended_at IS NULL;

-- name: GetStudentByEnrollmentForUpdate :one
SELECT
    p.id,
    p.name,
    p.email,
    p.account_status,
    sa.enrollment_number
FROM student_affiliations sa
JOIN persons p ON p.id = sa.person_id
WHERE lower(sa.enrollment_number) = lower($1)
FOR UPDATE OF p;
