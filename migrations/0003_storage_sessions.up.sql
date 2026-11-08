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

CREATE TABLE session_groups (
    session_id UUID NOT NULL REFERENCES teaching_sessions(id) ON DELETE CASCADE,
    group_type TEXT NOT NULL CHECK (group_type IN ('ACADEMIC', 'SPECIAL')),
    academic_group_id UUID REFERENCES academic_groups(id) ON DELETE RESTRICT,
    special_group_id UUID REFERENCES special_groups(id) ON DELETE RESTRICT,
    CHECK (
        (group_type = 'ACADEMIC' AND academic_group_id IS NOT NULL AND special_group_id IS NULL)
        OR (group_type = 'SPECIAL' AND special_group_id IS NOT NULL AND academic_group_id IS NULL)
    )
);

CREATE UNIQUE INDEX uq_session_groups_academic ON session_groups (session_id, academic_group_id) WHERE academic_group_id IS NOT NULL;
CREATE UNIQUE INDEX uq_session_groups_special ON session_groups (session_id, special_group_id) WHERE special_group_id IS NOT NULL;
CREATE INDEX idx_session_groups_academic_group ON session_groups (academic_group_id) WHERE academic_group_id IS NOT NULL;
CREATE INDEX idx_session_groups_special_group ON session_groups (special_group_id) WHERE special_group_id IS NOT NULL;

CREATE TABLE session_text_blocks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id UUID NOT NULL REFERENCES teaching_sessions(id) ON DELETE CASCADE,
    position INT NOT NULL CHECK (position > 0),
    content TEXT NOT NULL CHECK (char_length(content) BETWEEN 1 AND 32768),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (session_id, position) DEFERRABLE INITIALLY DEFERRED
);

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
    size_bytes BIGINT NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 209715200),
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
