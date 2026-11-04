CREATE TABLE academic_hierarchy_levels (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    position INT NOT NULL UNIQUE CHECK (position > 0),
    key TEXT NOT NULL,
    label TEXT NOT NULL,
    is_required BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_academic_hierarchy_levels_key_lower ON academic_hierarchy_levels (lower(key));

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
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_academic_groups_tiers_lower_gin ON academic_groups USING GIN (tiers_lower jsonb_path_ops);
CREATE INDEX idx_academic_groups_canonical_trgm ON academic_groups USING GIN (canonical_key gin_trgm_ops);

CREATE TABLE academic_group_memberships (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    academic_group_id UUID NOT NULL REFERENCES academic_groups(id) ON DELETE RESTRICT,
    student_id UUID NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    started_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ended_at IS NULL OR ended_at > started_at),
    CONSTRAINT excl_academic_group_memberships_no_overlap EXCLUDE USING gist (
        student_id WITH =,
        tstzrange(started_at, COALESCE(ended_at, 'infinity'::timestamptz), '[)') WITH &&
    )
);

CREATE INDEX idx_academic_group_memberships_group_student ON academic_group_memberships (academic_group_id, student_id);
CREATE UNIQUE INDEX uq_academic_group_memberships_active_student ON academic_group_memberships (student_id) WHERE ended_at IS NULL;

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
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_special_groups_name_lower ON special_groups (lower(name));

CREATE TABLE special_group_memberships (
    special_group_id UUID NOT NULL REFERENCES special_groups(id) ON DELETE CASCADE,
    person_id UUID NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    joined_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (special_group_id, person_id)
);

CREATE INDEX idx_special_group_memberships_person ON special_group_memberships (person_id);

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

CREATE TABLE subject_academic_groups (
    subject_id UUID NOT NULL REFERENCES subjects(id) ON DELETE CASCADE,
    academic_group_id UUID NOT NULL REFERENCES academic_groups(id) ON DELETE CASCADE,
    mapped_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (subject_id, academic_group_id)
);

CREATE INDEX idx_subject_academic_groups_group ON subject_academic_groups (academic_group_id);
