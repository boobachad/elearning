-- name: GetAcademicGroupsByIDs :many
SELECT
    id,
    anchor_id,
    canonical_key,
    tiers,
    effective_from,
    effective_to,
    closed_at,
    CASE
        WHEN closed_at IS NOT NULL THEN 'CLOSED'
        WHEN (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date > effective_to THEN 'CLOSED'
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

-- name: GetPersonDetailsByEmailsLower :many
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
WHERE lower(p.email) = ANY(sqlc.arg(emails)::text[]);

-- name: GetPersonDetailsByEnrollmentsLower :many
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
WHERE lower(sa.enrollment_number) = ANY(sqlc.arg(enrollments)::text[]);

-- name: GetActiveStudentMembershipsByStudentIDs :many
SELECT
    agm.id,
    agm.academic_group_id,
    agm.student_id,
    agm.started_at,
    agm.ended_at,
    agm.created_at,
    sb.id AS sub_batch_id,
    sb.name AS sub_batch_name,
    sbm.started_at AS sub_batch_started_at
FROM academic_group_memberships agm
LEFT JOIN academic_sub_batch_memberships sbm
  ON sbm.parent_membership_id = agm.id
 AND sbm.ended_at IS NULL
LEFT JOIN academic_sub_batches sb ON sb.id = sbm.sub_batch_id
WHERE agm.student_id = ANY(sqlc.arg(student_ids)::uuid[])
  AND agm.ended_at IS NULL;

-- name: ListAcademicSubBatchesByGroupIDs :many
SELECT id, academic_group_id, anchor_id, name, created_at, updated_at
FROM academic_sub_batches
WHERE academic_group_id = ANY(sqlc.arg(academic_group_ids)::uuid[]);

-- name: GetAcademicSubBatchByGroupAndNameLower :one
SELECT id, academic_group_id, anchor_id, name, created_at, updated_at
FROM academic_sub_batches
WHERE academic_group_id = $1
  AND lower(name) = lower($2);

-- name: GetEmployeeAffiliationsByEmployeeIDsLower :many
SELECT person_id, employee_id
FROM employee_affiliations
WHERE lower(employee_id) = ANY(sqlc.arg(employee_ids)::text[]);

-- name: GetSubjectsByCodesLower :many
SELECT id, subject_code, name, created_at, updated_at
FROM subjects
WHERE lower(subject_code) = ANY(sqlc.arg(codes)::text[]);

-- name: GetSpecialGroupsByAnchorIDs :many
SELECT
    id,
    anchor_id,
    name,
    description,
    effective_from,
    effective_to,
    closed_at,
    CASE
        WHEN closed_at IS NOT NULL THEN 'CLOSED'
        WHEN (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at
FROM special_groups
WHERE anchor_id = ANY(sqlc.arg(anchor_ids)::text[]);

-- name: GetSpecialGroupsByIDs :many
SELECT
    id,
    anchor_id,
    name,
    description,
    effective_from,
    effective_to,
    closed_at,
    CASE
        WHEN closed_at IS NOT NULL THEN 'CLOSED'
        WHEN (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at
FROM special_groups
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: GetAcademicGroupsByAnchorIDs :many
SELECT
    id,
    anchor_id,
    canonical_key,
    tiers,
    tiers_lower,
    effective_from,
    effective_to,
    closed_at,
    CASE
        WHEN closed_at IS NOT NULL THEN 'CLOSED'
        WHEN (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at
FROM academic_groups
WHERE anchor_id = ANY(sqlc.arg(anchor_ids)::text[]);

-- name: CreateStudentOnboardingBatch :exec
WITH input_rows AS MATERIALIZED (
    SELECT
        gen_random_uuid() AS person_id,
        n.val AS name,
        e.val AS email,
        NULLIF(ph.val, '') AS phone,
        en.val AS enrollment_number,
        ag.val AS academic_group_id,
        sa.val AS started_at,
        sb.val AS sub_batch_id,
        n.ord
    FROM unnest(sqlc.arg(names)::text[]) WITH ORDINALITY AS n(val, ord)
    JOIN unnest(sqlc.arg(emails)::text[]) WITH ORDINALITY AS e(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(phones)::text[]) WITH ORDINALITY AS ph(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(enrollment_numbers)::text[]) WITH ORDINALITY AS en(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(academic_group_ids)::uuid[]) WITH ORDINALITY AS ag(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(started_ats)::timestamptz[]) WITH ORDINALITY AS sa(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(sub_batch_ids)::uuid[]) WITH ORDINALITY AS sb(val, ord) USING (ord)
),
ins_persons AS (
    INSERT INTO persons (id, name, email, phone, account_status)
    SELECT person_id, name, email, phone, 'ACTIVE'
    FROM input_rows
    ORDER BY ord
    RETURNING id
),
ins_affil AS (
    INSERT INTO student_affiliations (person_id, enrollment_number)
    SELECT ir.person_id, ir.enrollment_number
    FROM input_rows ir
    JOIN ins_persons ip ON ip.id = ir.person_id
),
ins_roles AS (
    INSERT INTO person_roles (person_id, role)
    SELECT ip.id, 'STUDENT'
    FROM ins_persons ip
),
ins_memberships AS (
    INSERT INTO academic_group_memberships (academic_group_id, student_id, started_at, ended_at)
    SELECT ir.academic_group_id, ir.person_id, ir.started_at, NULL
    FROM input_rows ir
    JOIN ins_persons ip ON ip.id = ir.person_id
    RETURNING id, academic_group_id, student_id, started_at
)
INSERT INTO academic_sub_batch_memberships (academic_group_id, sub_batch_id, parent_membership_id, student_id, started_at, ended_at)
SELECT im.academic_group_id, ir.sub_batch_id, im.id, im.student_id, im.started_at, NULL
FROM ins_memberships im
JOIN input_rows ir ON ir.person_id = im.student_id
WHERE ir.sub_batch_id IS NOT NULL;

-- name: CreateAcademicGroupsBatch :many
INSERT INTO academic_groups (anchor_id, canonical_key, search_text, tiers, tiers_lower, effective_from, effective_to)
SELECT
    aid.val,
    ck.val,
    st.val,
    tl.val,
    tll.val,
    ef.val,
    et.val
FROM unnest(sqlc.arg(anchor_ids)::text[]) WITH ORDINALITY AS aid(val, ord)
JOIN unnest(sqlc.arg(canonical_keys)::text[]) WITH ORDINALITY AS ck(val, ord) USING (ord)
JOIN unnest(sqlc.arg(search_texts)::text[]) WITH ORDINALITY AS st(val, ord) USING (ord)
JOIN unnest(sqlc.arg(tiers_list)::jsonb[]) WITH ORDINALITY AS tl(val, ord) USING (ord)
JOIN unnest(sqlc.arg(tiers_lower_list)::jsonb[]) WITH ORDINALITY AS tll(val, ord) USING (ord)
JOIN unnest(sqlc.arg(effective_froms)::date[]) WITH ORDINALITY AS ef(val, ord) USING (ord)
JOIN unnest(sqlc.arg(effective_tos)::date[]) WITH ORDINALITY AS et(val, ord) USING (ord)
RETURNING
    id,
    anchor_id,
    canonical_key,
    tiers,
    tiers_lower,
    effective_from,
    effective_to,
    closed_at,
    CASE
        WHEN closed_at IS NOT NULL THEN 'CLOSED'
        WHEN (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date < effective_from THEN 'NOT_STARTED'
        WHEN effective_to IS NOT NULL AND (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date > effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END::text AS lifecycle_state,
    created_at,
    updated_at;

-- name: CloseStudentMembershipsPerRowBatch :many
UPDATE academic_group_memberships agm
SET ended_at = u.effective_at
FROM (
    SELECT
        m.val AS membership_id,
        s.val AS student_id,
        t.val AS target_group_id,
        ea.val AS effective_at
    FROM unnest(sqlc.arg(membership_ids)::uuid[]) WITH ORDINALITY AS m(val, ord)
    JOIN unnest(sqlc.arg(student_ids)::uuid[]) WITH ORDINALITY AS s(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(target_group_ids)::uuid[]) WITH ORDINALITY AS t(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(effective_ats)::timestamptz[]) WITH ORDINALITY AS ea(val, ord) USING (ord)
) AS u
JOIN persons p ON p.id = u.student_id
WHERE agm.id = u.membership_id
  AND agm.student_id = u.student_id
  AND agm.ended_at IS NULL
  AND p.account_status = 'ACTIVE'
  AND agm.academic_group_id <> u.target_group_id
RETURNING agm.id;

-- name: CreateStudentMembershipsPerRowBatch :exec
WITH input_rows AS MATERIALIZED (
    SELECT
        ag.val AS academic_group_id,
        s.val AS student_id,
        sa.val AS started_at,
        sb.val AS sub_batch_id
    FROM unnest(sqlc.arg(academic_group_ids)::uuid[]) WITH ORDINALITY AS ag(val, ord)
    JOIN unnest(sqlc.arg(student_ids)::uuid[]) WITH ORDINALITY AS s(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(started_ats)::timestamptz[]) WITH ORDINALITY AS sa(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(sub_batch_ids)::uuid[]) WITH ORDINALITY AS sb(val, ord) USING (ord)
),
ins_memberships AS (
    INSERT INTO academic_group_memberships (academic_group_id, student_id, started_at, ended_at)
    SELECT academic_group_id, student_id, started_at, NULL
    FROM input_rows
    RETURNING id, academic_group_id, student_id, started_at
)
INSERT INTO academic_sub_batch_memberships (academic_group_id, sub_batch_id, parent_membership_id, student_id, started_at, ended_at)
SELECT im.academic_group_id, ir.sub_batch_id, im.id, im.student_id, im.started_at, NULL
FROM ins_memberships im
JOIN input_rows ir ON ir.student_id = im.student_id
WHERE ir.sub_batch_id IS NOT NULL;

-- name: CloseSubBatchMembershipsPerRowBatch :exec
UPDATE academic_sub_batch_memberships sbm
SET ended_at = u.effective_at
FROM (
    SELECT
        p.val AS parent_membership_id,
        ea.val AS effective_at
    FROM unnest(sqlc.arg(parent_membership_ids)::uuid[]) WITH ORDINALITY AS p(val, ord)
    JOIN unnest(sqlc.arg(effective_ats)::timestamptz[]) WITH ORDINALITY AS ea(val, ord) USING (ord)
) AS u
WHERE sbm.parent_membership_id = u.parent_membership_id
  AND sbm.ended_at IS NULL;

-- name: CloseStudentMembershipsConcludeBatch :many
UPDATE academic_group_memberships agm
SET ended_at = u.effective_at
FROM (
    SELECT
        m.val AS membership_id,
        s.val AS student_id,
        ea.val AS effective_at
    FROM unnest(sqlc.arg(membership_ids)::uuid[]) WITH ORDINALITY AS m(val, ord)
    JOIN unnest(sqlc.arg(student_ids)::uuid[]) WITH ORDINALITY AS s(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(effective_ats)::timestamptz[]) WITH ORDINALITY AS ea(val, ord) USING (ord)
) AS u
JOIN persons p ON p.id = u.student_id
WHERE agm.id = u.membership_id
  AND agm.student_id = u.student_id
  AND agm.ended_at IS NULL
  AND p.account_status = 'ACTIVE'
RETURNING agm.id;

-- name: CorrectStudentMembershipsBatch :many
UPDATE academic_group_memberships agm
SET academic_group_id = u.target_group_id
FROM (
    SELECT
        m.val AS membership_id,
        s.val AS student_id,
        t.val AS target_group_id
    FROM unnest(sqlc.arg(membership_ids)::uuid[]) WITH ORDINALITY AS m(val, ord)
    JOIN unnest(sqlc.arg(student_ids)::uuid[]) WITH ORDINALITY AS s(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(target_group_ids)::uuid[]) WITH ORDINALITY AS t(val, ord) USING (ord)
) AS u
JOIN persons p ON p.id = u.student_id
JOIN academic_groups ag ON ag.id = u.target_group_id
WHERE agm.id = u.membership_id
  AND agm.student_id = u.student_id
  AND agm.ended_at IS NULL
  AND p.account_status = 'ACTIVE'
  AND ag.closed_at IS NULL
  AND ag.effective_from <= (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date
  AND (ag.effective_to IS NULL OR ag.effective_to >= (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date)
RETURNING agm.id;

-- name: LockCorrectionMembershipsBatch :many
SELECT
    agm.id,
    agm.academic_group_id,
    agm.student_id,
    agm.started_at
FROM (
    SELECT
        m.val AS membership_id,
        s.val AS student_id,
        t.val AS target_group_id
    FROM unnest(sqlc.arg(membership_ids)::uuid[]) WITH ORDINALITY AS m(val, ord)
    JOIN unnest(sqlc.arg(student_ids)::uuid[]) WITH ORDINALITY AS s(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(target_group_ids)::uuid[]) WITH ORDINALITY AS t(val, ord) USING (ord)
) AS u
JOIN academic_group_memberships agm ON agm.id = u.membership_id
JOIN persons p ON p.id = u.student_id
JOIN academic_groups ag ON ag.id = u.target_group_id
WHERE agm.student_id = u.student_id
  AND agm.ended_at IS NULL
  AND p.account_status = 'ACTIVE'
  AND ag.closed_at IS NULL
  AND ag.effective_from <= (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date
  AND (ag.effective_to IS NULL OR ag.effective_to >= (now() AT TIME ZONE sqlc.arg(institution_tz)::text)::date)
FOR UPDATE OF agm;

-- name: DeleteAllSubBatchMembershipsByParentIDsBatch :exec
DELETE FROM academic_sub_batch_memberships
WHERE parent_membership_id = ANY(sqlc.arg(parent_membership_ids)::uuid[]);

-- name: DeleteActiveSubBatchMembershipsByParentIDsBatch :exec
DELETE FROM academic_sub_batch_memberships
WHERE parent_membership_id = ANY(sqlc.arg(parent_membership_ids)::uuid[])
  AND ended_at IS NULL;

-- name: UpdateActiveSubBatchMembershipsBatch :many
UPDATE academic_sub_batch_memberships sbm
SET sub_batch_id = u.sub_batch_id
FROM (
    SELECT
        p.val AS parent_membership_id,
        sb.val AS sub_batch_id
    FROM unnest(sqlc.arg(parent_membership_ids)::uuid[]) WITH ORDINALITY AS p(val, ord)
    JOIN unnest(sqlc.arg(sub_batch_ids)::uuid[]) WITH ORDINALITY AS sb(val, ord) USING (ord)
) AS u
WHERE sbm.parent_membership_id = u.parent_membership_id
  AND sbm.ended_at IS NULL
RETURNING sbm.parent_membership_id;

-- name: CreateCorrectedSubBatchMembershipsBatch :exec
INSERT INTO academic_sub_batch_memberships (
    academic_group_id,
    sub_batch_id,
    parent_membership_id,
    student_id,
    started_at,
    ended_at
)
SELECT
    u.academic_group_id,
    u.sub_batch_id,
    u.parent_membership_id,
    u.student_id,
    GREATEST(
        COALESCE((
            SELECT MAX(hist.ended_at)
            FROM academic_sub_batch_memberships hist
            WHERE hist.parent_membership_id = u.parent_membership_id
              AND hist.ended_at IS NOT NULL
        ), u.fallback_started_at),
        u.fallback_started_at
    )::timestamptz,
    NULL
FROM (
    SELECT
        ag.val AS academic_group_id,
        sb.val AS sub_batch_id,
        p.val AS parent_membership_id,
        s.val AS student_id,
        fs.val AS fallback_started_at
    FROM unnest(sqlc.arg(academic_group_ids)::uuid[]) WITH ORDINALITY AS ag(val, ord)
    JOIN unnest(sqlc.arg(sub_batch_ids)::uuid[]) WITH ORDINALITY AS sb(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(parent_membership_ids)::uuid[]) WITH ORDINALITY AS p(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(student_ids)::uuid[]) WITH ORDINALITY AS s(val, ord) USING (ord)
    JOIN unnest(sqlc.arg(fallback_started_ats)::timestamptz[]) WITH ORDINALITY AS fs(val, ord) USING (ord)
) AS u;

-- name: LockActivePlacementsForSubBatchBatch :many
SELECT
    agm.id,
    agm.academic_group_id,
    agm.student_id,
    agm.started_at
FROM (
    SELECT
        m.val AS membership_id,
        s.val AS student_id
    FROM unnest(sqlc.arg(membership_ids)::uuid[]) WITH ORDINALITY AS m(val, ord)
    JOIN unnest(sqlc.arg(student_ids)::uuid[]) WITH ORDINALITY AS s(val, ord) USING (ord)
) AS u
JOIN academic_group_memberships agm ON agm.id = u.membership_id
JOIN persons p ON p.id = u.student_id
WHERE agm.student_id = u.student_id
  AND agm.ended_at IS NULL
  AND p.account_status = 'ACTIVE'
FOR UPDATE OF agm;

-- name: CloseSubBatchMembershipsByIDsBatch :many
UPDATE academic_sub_batch_memberships sbm
SET ended_at = u.ended_at
FROM (
    SELECT
        i.val AS id,
        ea.val AS ended_at
    FROM unnest(sqlc.arg(ids)::uuid[]) WITH ORDINALITY AS i(val, ord)
    JOIN unnest(sqlc.arg(ended_ats)::timestamptz[]) WITH ORDINALITY AS ea(val, ord) USING (ord)
) AS u
WHERE sbm.id = u.id
  AND sbm.ended_at IS NULL
RETURNING sbm.id;

-- name: CreateSubBatchMembershipsBatch :exec
INSERT INTO academic_sub_batch_memberships (
    academic_group_id,
    sub_batch_id,
    parent_membership_id,
    student_id,
    started_at,
    ended_at
)
SELECT
    ag.val,
    sb.val,
    p.val,
    s.val,
    sa.val,
    NULL
FROM unnest(sqlc.arg(academic_group_ids)::uuid[]) WITH ORDINALITY AS ag(val, ord)
JOIN unnest(sqlc.arg(sub_batch_ids)::uuid[]) WITH ORDINALITY AS sb(val, ord) USING (ord)
JOIN unnest(sqlc.arg(parent_membership_ids)::uuid[]) WITH ORDINALITY AS p(val, ord) USING (ord)
JOIN unnest(sqlc.arg(student_ids)::uuid[]) WITH ORDINALITY AS s(val, ord) USING (ord)
JOIN unnest(sqlc.arg(started_ats)::timestamptz[]) WITH ORDINALITY AS sa(val, ord) USING (ord);

-- name: UpsertSubjectsBatch :many
INSERT INTO subjects (subject_code, name)
SELECT sc.val, nm.val
FROM unnest(sqlc.arg(subject_codes)::text[]) WITH ORDINALITY AS sc(val, ord)
JOIN unnest(sqlc.arg(names)::text[]) WITH ORDINALITY AS nm(val, ord) USING (ord)
ON CONFLICT (lower(subject_code)) DO UPDATE
SET name = subjects.name
RETURNING id, subject_code, name;

-- name: MapSubjectGroupPairsBatch :exec
INSERT INTO subject_academic_groups (subject_id, academic_group_id)
SELECT s.val, ag.val
FROM unnest(sqlc.arg(subject_ids)::uuid[]) WITH ORDINALITY AS s(val, ord)
JOIN unnest(sqlc.arg(academic_group_ids)::uuid[]) WITH ORDINALITY AS ag(val, ord) USING (ord)
ON CONFLICT (subject_id, academic_group_id) DO NOTHING;

-- name: LockActivePersonsByIDs :many
SELECT id
FROM persons
WHERE id = ANY(sqlc.arg(ids)::uuid[])
  AND account_status = 'ACTIVE'
FOR UPDATE;

-- name: AddSpecialGroupMembersBatch :exec
INSERT INTO special_group_memberships (special_group_id, person_id)
SELECT sg.val, p.val
FROM unnest(sqlc.arg(special_group_ids)::uuid[]) WITH ORDINALITY AS sg(val, ord)
JOIN unnest(sqlc.arg(person_ids)::uuid[]) WITH ORDINALITY AS p(val, ord) USING (ord)
ON CONFLICT (special_group_id, person_id) DO NOTHING;

-- name: GetPersonsForEmployeeBatchUpdate :many
SELECT
    p.id,
    p.email,
    p.account_status,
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
LEFT JOIN employee_affiliations ea ON ea.person_id = p.id
WHERE lower(p.email) = ANY(sqlc.arg(emails)::text[])
FOR UPDATE OF p;

-- name: CreatePersonsBatch :many
INSERT INTO persons (name, email, phone, account_status)
SELECT n.val, e.val, NULLIF(ph.val, ''), 'ACTIVE'
FROM unnest(sqlc.arg(names)::text[]) WITH ORDINALITY AS n(val, ord)
JOIN unnest(sqlc.arg(emails)::text[]) WITH ORDINALITY AS e(val, ord) USING (ord)
JOIN unnest(sqlc.arg(phones)::text[]) WITH ORDINALITY AS ph(val, ord) USING (ord)
RETURNING id, email;

-- name: InsertEmployeeAffiliationsBatch :exec
INSERT INTO employee_affiliations (person_id, employee_id)
SELECT p.val, eid.val
FROM unnest(sqlc.arg(person_ids)::uuid[]) WITH ORDINALITY AS p(val, ord)
JOIN unnest(sqlc.arg(employee_ids)::text[]) WITH ORDINALITY AS eid(val, ord) USING (ord);

-- name: GrantPersonRolesBatch :exec
INSERT INTO person_roles (person_id, role)
SELECT p.val, r.val
FROM unnest(sqlc.arg(person_ids)::uuid[]) WITH ORDINALITY AS p(val, ord)
JOIN unnest(sqlc.arg(roles)::text[]) WITH ORDINALITY AS r(val, ord) USING (ord)
ON CONFLICT (person_id, role) DO NOTHING;
