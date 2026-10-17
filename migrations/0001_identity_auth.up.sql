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

CREATE TABLE student_affiliations (
    person_id UUID PRIMARY KEY REFERENCES persons(id) ON DELETE CASCADE,
    enrollment_number TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_student_enrollment_lower ON student_affiliations (lower(enrollment_number));

CREATE TABLE employee_affiliations (
    person_id UUID PRIMARY KEY REFERENCES persons(id) ON DELETE CASCADE,
    employee_id TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_employee_id_lower ON employee_affiliations (lower(employee_id));

CREATE TABLE person_roles (
    person_id UUID NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('ADMIN', 'MANAGEMENT', 'FACULTY', 'GUEST_INSTRUCTOR', 'STUDENT')),
    granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (person_id, role)
);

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
