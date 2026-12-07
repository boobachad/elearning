ALTER TABLE academic_groups
    ADD COLUMN closed_at TIMESTAMPTZ;

ALTER TABLE special_groups
    ADD COLUMN closed_at TIMESTAMPTZ;

CREATE INDEX idx_academic_group_memberships_active_group
    ON academic_group_memberships (academic_group_id)
    WHERE ended_at IS NULL;

ALTER TABLE academic_group_memberships
    ADD CONSTRAINT uq_academic_group_memberships_id_group UNIQUE (id, academic_group_id);

CREATE TABLE academic_sub_batches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    academic_group_id UUID NOT NULL REFERENCES academic_groups(id) ON DELETE CASCADE,
    anchor_id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_academic_sub_batches_id_group UNIQUE (id, academic_group_id)
);

CREATE UNIQUE INDEX uq_academic_sub_batches_group_name_lower
    ON academic_sub_batches (academic_group_id, lower(name));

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

CREATE UNIQUE INDEX uq_academic_sub_batch_memberships_active
    ON academic_sub_batch_memberships (student_id, academic_group_id)
    WHERE ended_at IS NULL;

CREATE INDEX idx_academic_sub_batch_memberships_tenure
    ON academic_sub_batch_memberships (sub_batch_id, student_id, started_at, ended_at);

CREATE INDEX idx_academic_sub_batch_memberships_parent
    ON academic_sub_batch_memberships (parent_membership_id);

ALTER TABLE teaching_sessions
    ADD COLUMN sub_batch_id UUID REFERENCES academic_sub_batches(id) ON DELETE RESTRICT;

CREATE INDEX idx_teaching_sessions_sub_batch
    ON teaching_sessions (sub_batch_id)
    WHERE sub_batch_id IS NOT NULL;

CREATE INDEX idx_teaching_sessions_started_at
    ON teaching_sessions (started_at DESC, created_at DESC);

CREATE INDEX idx_teaching_sessions_ended_at
    ON teaching_sessions (ended_at DESC)
    WHERE ended_at IS NOT NULL;
