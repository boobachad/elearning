import type {
  AuditLogEntry,
  AuditLogListResponse,
  CurrentPersonResponse,
  PeopleListResponse,
  TeachingSessionListResponse,
  WorkspaceSummaryResponse,
} from "@/api/client";
import type { components } from "@/api/schema";

export type { WorkspaceSummaryResponse };
export type AuthConfigResponse = components["schemas"]["AuthConfigResponse"];

const BASE_TIMESTAMP = "2026-04-15T10:00:00.000Z";

export function makeAdmin(
  overrides: Partial<CurrentPersonResponse> = {},
): CurrentPersonResponse {
  return {
    id: "00000000-0000-4000-8000-000000000001",
    name: "Asha Admin",
    email: "admin@example.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: ["ADMIN", "FACULTY"],
    active_role: "ADMIN",
    has_password: true,
    google_linked: false,
    enrollment_number: null,
    employee_id: "EMP-001",
    created_at: BASE_TIMESTAMP,
    academic_group_count: 2,
    special_group_count: 1,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
    ...overrides,
  };
}

export function makeFaculty(
  overrides: Partial<CurrentPersonResponse> = {},
): CurrentPersonResponse {
  return {
    id: "00000000-0000-4000-8000-000000000002",
    name: "Dr. Farah Faculty",
    email: "faculty@example.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: ["FACULTY"],
    active_role: "FACULTY",
    has_password: true,
    google_linked: false,
    enrollment_number: null,
    employee_id: "EMP-002",
    created_at: BASE_TIMESTAMP,
    academic_group_count: 1,
    special_group_count: 0,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
    ...overrides,
  };
}

export function makeStudent(
  overrides: Partial<CurrentPersonResponse> = {},
): CurrentPersonResponse {
  return {
    id: "00000000-0000-4000-8000-000000000003",
    name: "Sam Student",
    email: "student@example.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: ["STUDENT"],
    active_role: "STUDENT",
    has_password: true,
    google_linked: false,
    enrollment_number: "ENR-2026-001",
    employee_id: null,
    created_at: BASE_TIMESTAMP,
    academic_group_count: 1,
    special_group_count: 0,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
    ...overrides,
  };
}

export const WORKSPACE_SUMMARY: WorkspaceSummaryResponse = {
  hierarchy_configured: true,
  business_today: "2026-04-15",
  academic_group_count: 4,
  special_group_count: 1,
  session_count: 6,
  subject_count: 3,
  person_count: 12,
};

export const AUTH_CONFIG: AuthConfigResponse = {
  google_client_id: "",
  max_upload_bytes: 50 * 1024 * 1024,
};

export const EMPTY_SESSIONS_RESPONSE: TeachingSessionListResponse = {
  items: [],
  total_count: 0,
};

export const EMPTY_PEOPLE_RESPONSE: PeopleListResponse = {
  items: [],
  total_count: 0,
  limit: 25,
  offset: 0,
};

function makeAuditLogEntry(
  overrides: Partial<AuditLogEntry> = {},
): AuditLogEntry {
  return {
    id: "00000000-0000-4000-8000-000000000101",
    actor_id: "00000000-0000-4000-8000-000000000001",
    actor_name: "Asha Admin",
    actor_email: "admin@example.edu",
    actor_active_role: "ADMIN",
    operation: "session.create",
    target_type: "session",
    target_id: "sess-101",
    outcome: "SUCCESS",
    metadata: { title: "Linear Algebra Lecture 1" },
    request_id: "req-abc-101",
    created_at: BASE_TIMESTAMP,
    ...overrides,
  };
}

export const SAMPLE_AUDIT_LOGS: AuditLogListResponse = {
  items: [
    makeAuditLogEntry({
      id: "00000000-0000-4000-8000-000000000101",
      operation: "session.create",
      target_id: "sess-101",
      request_id: "req-abc-101",
      outcome: "SUCCESS",
      metadata: { title: "Linear Algebra Lecture 1" },
    }),
    makeAuditLogEntry({
      id: "00000000-0000-4000-8000-000000000102",
      operation: "auth.login",
      target_type: "person",
      target_id: "person-202",
      request_id: "req-abc-102",
      outcome: "FAILURE",
      metadata: { reason: "invalid_password" },
      created_at: "2026-04-15T09:45:00.000Z",
    }),
    makeAuditLogEntry({
      id: "00000000-0000-4000-8000-000000000103",
      operation: "group.update",
      target_type: "academic_group",
      target_id: "grp-303",
      request_id: "req-abc-103",
      outcome: "SUCCESS",
      metadata: { state: "ACTIVE" },
      created_at: "2026-04-15T09:30:00.000Z",
    }),
  ],
  total: 3,
};
