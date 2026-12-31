-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE persons (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    email TEXT NOT NULL,
    phone TEXT,
    account_status TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (account_status IN ('ACTIVE', 'DEACTIVATED')),
    password_hash TEXT,
    google_sub TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_persons_email_lower ON persons (lower(email));
CREATE UNIQUE INDEX uq_persons_google_sub ON persons (google_sub) WHERE google_sub IS NOT NULL;
CREATE INDEX idx_persons_name_trgm ON persons USING GIN (name gin_trgm_ops);
CREATE INDEX idx_persons_email_trgm ON persons USING GIN (email gin_trgm_ops);

CREATE TABLE student_affiliations (
    person_id UUID PRIMARY KEY REFERENCES persons(id) ON DELETE CASCADE,
    enrollment_number TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_student_enrollment_lower ON student_affiliations (lower(enrollment_number));
CREATE INDEX idx_student_affiliations_enrollment_trgm ON student_affiliations USING GIN (enrollment_number gin_trgm_ops);

CREATE TABLE employee_affiliations (
    person_id UUID PRIMARY KEY REFERENCES persons(id) ON DELETE CASCADE,
    employee_id TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_employee_id_lower ON employee_affiliations (lower(employee_id));
CREATE INDEX idx_employee_affiliations_employee_id_trgm ON employee_affiliations USING GIN (employee_id gin_trgm_ops);

CREATE TABLE person_roles (
    person_id UUID NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('ADMIN', 'MANAGEMENT', 'FACULTY', 'GUEST_INSTRUCTOR', 'STUDENT')),
    granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (person_id, role)
);

CREATE INDEX idx_person_roles_role ON person_roles (role, person_id);

CREATE TABLE person_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    person_id UUID NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL UNIQUE,
    active_role TEXT NOT NULL CHECK (active_role IN ('ADMIN', 'MANAGEMENT', 'FACULTY', 'GUEST_INSTRUCTOR', 'STUDENT')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    idle_expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);

CREATE INDEX idx_person_sessions_active_person ON person_sessions (person_id) WHERE revoked_at IS NULL;
CREATE INDEX idx_person_sessions_prune ON person_sessions (revoked_at, idle_expires_at);

CREATE TABLE academic_hierarchy_levels (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    position INT NOT NULL UNIQUE CHECK (position > 0),
    key TEXT NOT NULL,
    label TEXT NOT NULL,
    is_required BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    tier_role TEXT NOT NULL DEFAULT 'STRUCTURAL' CHECK (tier_role IN ('STRUCTURAL', 'INTAKE', 'TERM'))
);

CREATE UNIQUE INDEX uq_academic_hierarchy_levels_key_lower ON academic_hierarchy_levels (lower(key));
CREATE UNIQUE INDEX uq_academic_hierarchy_intake ON academic_hierarchy_levels (tier_role) WHERE tier_role = 'INTAKE';
CREATE UNIQUE INDEX uq_academic_hierarchy_term ON academic_hierarchy_levels (tier_role) WHERE tier_role = 'TERM';

CREATE TABLE academic_groups (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    anchor_id TEXT NOT NULL UNIQUE,
    canonical_key TEXT NOT NULL UNIQUE,
    tiers JSONB NOT NULL,
    tiers_lower JSONB NOT NULL,
    effective_from DATE NOT NULL,
    effective_to DATE,
    CHECK (effective_to IS NULL OR effective_to >= effective_from),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    search_text TEXT NOT NULL DEFAULT '',
    closed_at TIMESTAMPTZ
);

CREATE INDEX idx_academic_groups_tiers_lower_gin ON academic_groups USING GIN (tiers_lower jsonb_path_ops);
CREATE INDEX idx_academic_groups_search_trgm ON academic_groups USING GIN (search_text gin_trgm_ops);
CREATE INDEX idx_academic_groups_open_indefinite ON academic_groups (effective_from) WHERE effective_to IS NULL;
CREATE INDEX idx_academic_groups_eff_bounds ON academic_groups (effective_from, effective_to) WHERE effective_to IS NOT NULL;

CREATE TABLE academic_group_memberships (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    academic_group_id UUID NOT NULL REFERENCES academic_groups(id) ON DELETE RESTRICT,
    student_id UUID NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    started_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ended_at IS NULL OR ended_at > started_at),
    CONSTRAINT uq_academic_group_memberships_id_group UNIQUE (id, academic_group_id),
    CONSTRAINT excl_academic_group_memberships_no_overlap EXCLUDE USING gist (
        student_id WITH =,
        tstzrange(started_at, COALESCE(ended_at, 'infinity'::timestamptz), '[)') WITH &&
    )
);

CREATE INDEX idx_academic_group_memberships_group_student ON academic_group_memberships (academic_group_id, student_id);
CREATE UNIQUE INDEX uq_academic_group_memberships_active_student ON academic_group_memberships (student_id) WHERE ended_at IS NULL;
CREATE INDEX idx_academic_group_memberships_active_group ON academic_group_memberships (academic_group_id) WHERE ended_at IS NULL;

CREATE TABLE academic_sub_batches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    academic_group_id UUID NOT NULL REFERENCES academic_groups(id) ON DELETE CASCADE,
    anchor_id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_academic_sub_batches_id_group UNIQUE (id, academic_group_id)
);

CREATE UNIQUE INDEX uq_academic_sub_batches_group_name_lower ON academic_sub_batches (academic_group_id, lower(name));

CREATE TABLE academic_sub_batch_memberships (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    academic_group_id UUID NOT NULL,
    sub_batch_id UUID NOT NULL,
    parent_membership_id UUID NOT NULL,
    student_id UUID NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    started_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ended_at IS NULL OR ended_at > started_at),
    CONSTRAINT fk_academic_sub_batch_memberships_parent
        FOREIGN KEY (parent_membership_id, academic_group_id)
        REFERENCES academic_group_memberships (id, academic_group_id)
        ON DELETE CASCADE,
    CONSTRAINT fk_academic_sub_batch_memberships_sub_batch
        FOREIGN KEY (sub_batch_id, academic_group_id)
        REFERENCES academic_sub_batches (id, academic_group_id)
        ON DELETE RESTRICT,
    CONSTRAINT excl_academic_sub_batch_memberships_no_overlap EXCLUDE USING gist (
        student_id WITH =,
        academic_group_id WITH =,
        tstzrange(started_at, COALESCE(ended_at, 'infinity'::timestamptz), '[)') WITH &&
    )
);

CREATE UNIQUE INDEX uq_academic_sub_batch_memberships_active ON academic_sub_batch_memberships (student_id, academic_group_id) WHERE ended_at IS NULL;
CREATE INDEX idx_academic_sub_batch_memberships_tenure ON academic_sub_batch_memberships (sub_batch_id, student_id, started_at, ended_at);
CREATE INDEX idx_academic_sub_batch_memberships_parent ON academic_sub_batch_memberships (parent_membership_id);

CREATE TABLE academic_group_instructor_allocations (
    academic_group_id UUID NOT NULL REFERENCES academic_groups(id) ON DELETE CASCADE,
    instructor_id UUID NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    allocated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ,
    PRIMARY KEY (academic_group_id, instructor_id)
);

CREATE INDEX idx_academic_group_instructor_active ON academic_group_instructor_allocations (instructor_id) WHERE revoked_at IS NULL;

CREATE TABLE special_groups (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    anchor_id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    description TEXT,
    effective_from DATE NOT NULL,
    effective_to DATE,
    CHECK (effective_to IS NULL OR effective_to >= effective_from),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX uq_special_groups_name_lower ON special_groups (lower(name));
CREATE INDEX idx_special_groups_name_trgm ON special_groups USING GIN (name gin_trgm_ops);

CREATE TABLE special_group_memberships (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    special_group_id UUID NOT NULL REFERENCES special_groups(id) ON DELETE CASCADE,
    person_id UUID NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    joined_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at TIMESTAMPTZ,
    CHECK (ended_at IS NULL OR ended_at > joined_at)
);

CREATE UNIQUE INDEX uq_special_group_memberships_active ON special_group_memberships (special_group_id, person_id) WHERE ended_at IS NULL;
CREATE INDEX idx_special_group_memberships_person ON special_group_memberships (person_id);
CREATE INDEX idx_special_group_memberships_active ON special_group_memberships (special_group_id) WHERE ended_at IS NULL;

CREATE TABLE special_group_instructor_allocations (
    special_group_id UUID NOT NULL REFERENCES special_groups(id) ON DELETE CASCADE,
    instructor_id UUID NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    allocated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ,
    PRIMARY KEY (special_group_id, instructor_id)
);

CREATE INDEX idx_special_group_instructor_active ON special_group_instructor_allocations (instructor_id) WHERE revoked_at IS NULL;

CREATE TABLE subjects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subject_code TEXT NOT NULL,
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_subjects_code_lower ON subjects (lower(subject_code));
CREATE INDEX idx_subjects_code_name_trgm ON subjects USING GIN ((subject_code || ' ' || name) gin_trgm_ops);

CREATE TABLE subject_academic_groups (
    subject_id UUID NOT NULL REFERENCES subjects(id) ON DELETE CASCADE,
    academic_group_id UUID NOT NULL REFERENCES academic_groups(id) ON DELETE CASCADE,
    mapped_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (subject_id, academic_group_id)
);

CREATE INDEX idx_subject_academic_groups_group ON subject_academic_groups (academic_group_id);

CREATE TABLE teaching_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    anchor_id TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    group_type TEXT NOT NULL CHECK (group_type IN ('ACADEMIC', 'SPECIAL')),
    subject_id UUID REFERENCES subjects(id) ON DELETE RESTRICT,
    instructor_id UUID NOT NULL REFERENCES persons(id) ON DELETE RESTRICT,
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((group_type = 'ACADEMIC' AND subject_id IS NOT NULL) OR group_type = 'SPECIAL'),
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);

CREATE INDEX idx_teaching_sessions_instructor ON teaching_sessions (instructor_id);
CREATE INDEX idx_teaching_sessions_subject ON teaching_sessions (subject_id) WHERE subject_id IS NOT NULL;
CREATE INDEX idx_teaching_sessions_live ON teaching_sessions (ended_at) WHERE ended_at IS NULL;
CREATE INDEX idx_teaching_sessions_started_at ON teaching_sessions (started_at DESC, created_at DESC);
CREATE INDEX idx_teaching_sessions_ended_at ON teaching_sessions (ended_at DESC) WHERE ended_at IS NOT NULL;

CREATE TABLE session_groups (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id        UUID NOT NULL REFERENCES teaching_sessions(id) ON DELETE CASCADE,
    group_type        TEXT NOT NULL CHECK (group_type IN ('ACADEMIC', 'SPECIAL')),
    academic_group_id UUID REFERENCES academic_groups(id) ON DELETE RESTRICT,
    sub_batch_id      UUID,
    special_group_id  UUID REFERENCES special_groups(id) ON DELETE RESTRICT,
    added_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_session_groups_sub_batch_group
        FOREIGN KEY (sub_batch_id, academic_group_id)
        REFERENCES academic_sub_batches(id, academic_group_id) ON DELETE RESTRICT,
    CHECK (
        (group_type = 'ACADEMIC' AND academic_group_id IS NOT NULL AND special_group_id IS NULL)
        OR
        (group_type = 'SPECIAL' AND special_group_id IS NOT NULL AND academic_group_id IS NULL AND sub_batch_id IS NULL)
    )
);

CREATE UNIQUE INDEX uq_session_groups_academic_whole
    ON session_groups (session_id, academic_group_id)
    WHERE group_type = 'ACADEMIC' AND sub_batch_id IS NULL;

CREATE UNIQUE INDEX uq_session_groups_academic_sub_batch
    ON session_groups (session_id, academic_group_id, sub_batch_id)
    WHERE group_type = 'ACADEMIC' AND sub_batch_id IS NOT NULL;

CREATE UNIQUE INDEX uq_session_groups_special
    ON session_groups (session_id, special_group_id)
    WHERE group_type = 'SPECIAL';

CREATE INDEX idx_session_groups_academic_active
    ON session_groups (academic_group_id, sub_batch_id, session_id)
    WHERE group_type = 'ACADEMIC';

CREATE INDEX idx_session_groups_special_group
    ON session_groups (special_group_id)
    WHERE special_group_id IS NOT NULL;

CREATE TABLE attendance_statuses (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code          TEXT NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9_]{2,32}$' AND code <> 'UNMARKED'),
    label         TEXT NOT NULL CHECK (char_length(trim(label)) BETWEEN 1 AND 48),
    tone          TEXT NOT NULL DEFAULT 'neutral' CHECK (tone IN ('positive', 'negative', 'warning', 'neutral')),
    display_order INT NOT NULL DEFAULT 100,
    is_system     BOOLEAN NOT NULL DEFAULT FALSE,
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO attendance_statuses (code, label, tone, display_order, is_system, is_active) VALUES
    ('PRESENT', 'Present', 'positive', 1, TRUE, TRUE),
    ('ABSENT',  'Absent',  'negative', 2, TRUE, TRUE);

CREATE TABLE session_attendance_states (
    session_id      UUID PRIMARY KEY REFERENCES teaching_sessions(id) ON DELETE CASCADE,
    status          TEXT NOT NULL DEFAULT 'NOT_TAKEN' CHECK (status IN ('NOT_TAKEN', 'TAKEN')),
    taken_at        TIMESTAMPTZ,
    taken_by        UUID REFERENCES persons(id) ON DELETE RESTRICT,
    last_updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_updated_by UUID REFERENCES persons(id) ON DELETE RESTRICT
);

CREATE TABLE session_attendance (
    session_id   UUID NOT NULL REFERENCES teaching_sessions(id) ON DELETE CASCADE,
    student_id   UUID NOT NULL REFERENCES persons(id) ON DELETE RESTRICT,
    status_id    UUID NOT NULL REFERENCES attendance_statuses(id) ON DELETE RESTRICT,
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 240),
    marked_by    UUID NOT NULL REFERENCES persons(id) ON DELETE RESTRICT,
    marked_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, student_id)
);

CREATE INDEX idx_session_attendance_student ON session_attendance (student_id, session_id);
CREATE INDEX idx_session_attendance_status  ON session_attendance (session_id, status_id);

CREATE TABLE session_text_blocks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id UUID NOT NULL REFERENCES teaching_sessions(id) ON DELETE CASCADE,
    position INT NOT NULL CHECK (position > 0),
    content TEXT NOT NULL CHECK (char_length(content) BETWEEN 1 AND 32768),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (session_id, position) DEFERRABLE INITIALLY DEFERRED
);

CREATE INDEX idx_session_text_blocks_content_trgm ON session_text_blocks USING GIN (content gin_trgm_ops);

CREATE TABLE material_sections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id UUID NOT NULL REFERENCES teaching_sessions(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_material_sections_session_name_lower ON material_sections (session_id, lower(name));

CREATE TABLE file_objects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    material_section_id UUID NOT NULL REFERENCES material_sections(id) ON DELETE CASCADE,
    session_id UUID NOT NULL REFERENCES teaching_sessions(id) ON DELETE CASCADE,
    filename TEXT NOT NULL,
    object_key TEXT NOT NULL UNIQUE,
    content_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL CONSTRAINT file_objects_size_bytes_check CHECK (size_bytes > 0),
    sha256_hex TEXT NOT NULL,
    upload_status TEXT NOT NULL DEFAULT 'PENDING' CHECK (upload_status IN ('PENDING', 'COMPLETE', 'FAILED')),
    uploaded_by UUID NOT NULL REFERENCES persons(id) ON DELETE RESTRICT,
    replace_file_id UUID REFERENCES file_objects(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX uq_file_objects_section_filename_lower ON file_objects (material_section_id, lower(filename)) WHERE upload_status != 'FAILED' AND replace_file_id IS NULL;
CREATE INDEX idx_file_objects_session_status ON file_objects (session_id, upload_status);
CREATE INDEX idx_file_objects_pending_created ON file_objects (created_at) WHERE upload_status = 'PENDING';
CREATE INDEX idx_file_objects_filename_complete_trgm ON file_objects USING GIN (filename gin_trgm_ops) WHERE upload_status = 'COMPLETE';
CREATE INDEX idx_file_objects_failed_created ON file_objects (created_at) WHERE upload_status = 'FAILED';

CREATE TABLE audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id UUID REFERENCES persons(id) ON DELETE SET NULL,
    actor_name TEXT NOT NULL DEFAULT '',
    actor_email TEXT NOT NULL DEFAULT '',
    actor_active_role TEXT NOT NULL,
    operation TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id TEXT NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('SUCCESS', 'FAILURE')),
    metadata JSONB NOT NULL DEFAULT '{}',
    request_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    search_text TEXT GENERATED ALWAYS AS (
        lower(
            COALESCE(actor_name, '') || ' ' ||
            COALESCE(actor_email, '') || ' ' ||
            COALESCE(operation, '') || ' ' ||
            COALESCE(target_type, '') || ' ' ||
            COALESCE(target_id, '')
        )
    ) STORED
);

CREATE INDEX idx_audit_logs_created_at ON audit_logs (created_at DESC, id DESC);
CREATE INDEX idx_audit_logs_outcome_created ON audit_logs (outcome, created_at DESC);
CREATE INDEX idx_audit_logs_search_trgm ON audit_logs USING GIN (search_text gin_trgm_ops);
CREATE INDEX idx_audit_logs_operation_created ON audit_logs (operation, created_at DESC);
CREATE INDEX idx_audit_logs_actor_created ON audit_logs (actor_id, created_at DESC) WHERE actor_id IS NOT NULL;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION prevent_audit_log_mutation()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'audit_logs is append-only; % is prohibited', TG_OP;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER trg_audit_logs_append_only
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW
    EXECUTE FUNCTION prevent_audit_log_mutation();

-- Hardening constraints, FK indexes, text_pattern_ops, and TRUNCATE protection (squashed pre-launch)
CREATE TRIGGER trg_audit_logs_no_truncate
    BEFORE TRUNCATE ON audit_logs
    FOR EACH STATEMENT
    EXECUTE FUNCTION prevent_audit_log_mutation();

CREATE INDEX idx_file_objects_uploaded_by
    ON file_objects (uploaded_by);

CREATE INDEX idx_file_objects_replace_file_id
    ON file_objects (replace_file_id)
    WHERE replace_file_id IS NOT NULL;

CREATE INDEX idx_audit_logs_operation_pattern
    ON audit_logs (operation text_pattern_ops);

ALTER TABLE audit_logs
    ADD CONSTRAINT chk_audit_logs_actor_active_role
    CHECK (actor_active_role IN (
        'ADMIN',
        'MANAGEMENT',
        'FACULTY',
        'GUEST_INSTRUCTOR',
        'STUDENT',
        'ANONYMOUS',
        'SYSTEM'
    ));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION group_lifecycle_state(
    p_effective_from DATE,
    p_effective_to DATE,
    p_closed_at TIMESTAMPTZ,
    p_institution_tz TEXT
) RETURNS TEXT
LANGUAGE sql
STABLE
AS $$
    SELECT CASE
        WHEN p_closed_at IS NOT NULL THEN 'CLOSED'
        WHEN (now() AT TIME ZONE p_institution_tz)::date < p_effective_from THEN 'NOT_STARTED'
        WHEN p_effective_to IS NOT NULL AND (now() AT TIME ZONE p_institution_tz)::date > p_effective_to THEN 'CLOSED'
        ELSE 'OPEN'
    END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION session_lifecycle_state(p_ended_at TIMESTAMPTZ)
RETURNS TEXT
LANGUAGE sql
STABLE
AS $$
    SELECT CASE
        WHEN p_ended_at IS NULL THEN 'LIVE'
        WHEN p_ended_at > now() - interval '24 hours' THEN 'ENDED'
        ELSE 'LOCKED'
    END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS session_lifecycle_state(TIMESTAMPTZ);
DROP FUNCTION IF EXISTS group_lifecycle_state(DATE, DATE, TIMESTAMPTZ, TEXT);
DROP TRIGGER IF EXISTS trg_audit_logs_no_truncate ON audit_logs;
DROP TRIGGER IF EXISTS trg_audit_logs_append_only ON audit_logs;
DROP FUNCTION IF EXISTS prevent_audit_log_mutation();
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS file_objects;
DROP TABLE IF EXISTS material_sections;
DROP TABLE IF EXISTS session_text_blocks;
DROP TABLE IF EXISTS session_attendance;
DROP TABLE IF EXISTS session_attendance_states;
DROP TABLE IF EXISTS attendance_statuses;
DROP TABLE IF EXISTS session_groups;
DROP TABLE IF EXISTS teaching_sessions;
DROP TABLE IF EXISTS subject_academic_groups;
DROP TABLE IF EXISTS subjects;
DROP TABLE IF EXISTS special_group_instructor_allocations;
DROP TABLE IF EXISTS special_group_memberships;
DROP TABLE IF EXISTS special_groups;
DROP TABLE IF EXISTS academic_group_instructor_allocations;
DROP TABLE IF EXISTS academic_sub_batch_memberships;
DROP TABLE IF EXISTS academic_sub_batches;
DROP TABLE IF EXISTS academic_group_memberships;
DROP TABLE IF EXISTS academic_groups;
DROP TABLE IF EXISTS academic_hierarchy_levels;
DROP TABLE IF EXISTS person_sessions;
DROP TABLE IF EXISTS person_roles;
DROP TABLE IF EXISTS employee_affiliations;
DROP TABLE IF EXISTS student_affiliations;
DROP TABLE IF EXISTS persons;
DROP EXTENSION IF EXISTS pg_trgm;
DROP EXTENSION IF EXISTS btree_gist;
