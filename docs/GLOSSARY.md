# Canonical Domain & Architecture Glossary

Authoritative vocabulary for `elearn/`. All SQL migrations, Go types, OpenAPI schemas, TypeScript types, routes, and tests MUST use these exact terms.

---

## 1. Core Domain Entities & Lifecycle States

| Canonical Term | Definition & Invariant |
| --- | --- |
| **Person** | Master identity (`persons`): `name`, case-insensitive unique `email` (`TEXT` + `lower()`), optional `phone`, `account_status` (`ACTIVE` \| `DEACTIVATED`), optional `password_hash` (Argon2id), optional `google_sub`. |
| **Student Affiliation** | 1:1 extension (`student_affiliations`): permanent institutional `enrollment_number` (never changes across D2D/branch switches). Required for `STUDENT` role. |
| **Employee Affiliation** | 1:1 extension (`employee_affiliations`): institutional `employee_id`. Required for `FACULTY` or `GUEST_INSTRUCTOR` roles. |
| **Role** | Granted role on a `Person` (`person_roles`): `ADMIN`, `MANAGEMENT`, `FACULTY`, `GUEST_INSTRUCTOR`, `STUDENT`. |
| **Active Role** | The single role (`active_role`) governing a `Person`'s current `person_sessions` row. Zero role blending; switchable via `POST /api/v1/auth/switch-context`. |
| **Person Session** | Server-side opaque session (`person_sessions`) keyed by `session_id` with SHA-256 `token_hash`. At most 1 active session per `Person` (new login triggers `409 SESSION_ALREADY_ACTIVE` warning; `force=true` supersedes prior). |
| **Academic Hierarchy Level** | University-configured ordered tier (`academic_hierarchy_levels`: `position`, `key`, `label`, `is_required`). Defines the instance's cohort structure (e.g., `College -> Degree -> Branch -> Specialization -> Batch -> Semester -> Division`). `Batch` (or equivalent temporal intake tier) remains required; optional middle tiers (e.g., `Specialization`) may be omitted per group. |
| **Academic Group** | Non-deletable cohort (`academic_groups`) keyed by `canonical_key` across the university's configured `academic_hierarchy_levels`, stored via `tiers` / `tiers_lower` `JSONB` with an immutable `anchor_id`. Lifecycle `NOT_STARTED` / `OPEN` / `CLOSED` derived in `INSTITUTION_TIMEZONE` from `[effective_from, effective_to]` (`DATE`, `effective_to` nullable) and `closed_at` (`TIMESTAMPTZ`, nullable, via `close_now` / `clear_closed_at`). |
| **Academic Context Prefix** | Any partial tier selection across `academic_hierarchy_levels` (strict top-down or sparse faceted, incl. `(None)` for optional tiers) used to query `AcademicGroup` rows into a persistent **Selection Basket** or filter cohort/session/roster views. |
| **Selection Basket** | UI-persisted set of explicit `academic_group_id`s accumulated across one or more Academic Context Prefix searches (e.g., across multiple colleges or branches) before executing bulk actions (`Map Subjects`, `Bulk Close Term`, `GUEST_INSTRUCTOR` allocation, or CSV `Subject Context Assignment`). |
| **Academic Group Membership** | Temporal student placement (`academic_group_memberships`): `[started_at, ended_at)` (`TIMESTAMPTZ`, `ended_at > started_at` or `NULL`). At most 1 active interval per student (`btree_gist`). Strict tenure-retained visibility (`session.created_at < COALESCE(ended_at, 'infinity')`). |
| **Academic Sub-Batch** | Intra-cohort division split (`academic_sub_batches`, `academic_sub_batch_memberships`) within an `AcademicGroup` (`[started_at, ended_at)` scoped within the student's active parent membership; max 1 active sub-batch per student per cohort). |
| **Progression** | Student academic advancement or transfer (semester switch, D2D Diploma->BTech, branch change): closes old membership (`ended_at = effective_at`) and opens new (`started_at = effective_at`). |
| **Correction** | Data-entry fix: updates `academic_group_id` in-place on active membership, preserving original `started_at`. |
| **Special Group** | Non-academic cohort (`special_groups`) independent of the academic hierarchy, with `closed_at` (`close_now` / `clear_closed_at`) lifecycle and multi-group bulk roster overhaul (`Preview -> Apply`). Concurrent memberships allowed; removal revokes access immediately; explicit instructor allocation required for all instructors. |
| **Subject** | Globally unique course (`subjects`): `UNIQUE (lower(subject_code))`, canonical `name`. Mapped to `AcademicGroup`s via Context Prefix (`subject_academic_groups`). |
| **Teaching Session** | Combined single-type event (`teaching_sessions`): `ACADEMIC` xor `SPECIAL`, `>=1` `OPEN` group via normalized `session_groups` (with per-cohort optional `sub_batch_id`, allowing parallel `LIVE` sessions across distinct sub-batches of the same `AcademicGroup` and cross-division merges), `<=1` `LIVE` per whole cohort or sub-batch, `subject_id` required for `ACADEMIC` (optional for `SPECIAL`). States: `LIVE -> ENDED -> LOCKED` (auto-locked 24h after `ended_at`; content immutable to all roles, with post-lock attendance overrides restricted to `ADMIN`/`MANAGEMENT` with mandatory `override_reason` + audit log). Accessible to `STUDENT` on `/sessions` (`List` and `Calendar` views). |
| **No Peeping** | Instructors (`FACULTY`, `GUEST_INSTRUCTOR`) cannot open/view Text Blocks or Material Sections of sessions authored by other instructors. `ADMIN` and `MANAGEMENT` can inspect all sessions. |
| **Text Block** | Chronological GFM Markdown block (`session_text_blocks`, `1..32,768` chars, sanitized HTML allowlist, reorderable before `LOCKED`). Embedded URLs live here—no standalone link entities. |
| **Material Section** | Flat 1-level file container (`material_sections`) inside a session (`1 Folder = 1 MaterialSection`, zero nested subfolders, A–Z sorted files). |
| **File Object** | Binary artifact (`file_objects`) inside a `MaterialSection` stored via S3-compatible object store (`PENDING -> COMPLETE -> FAILED`), SHA-256 verified, max `200 MB`, atomic replacement (zero version history). |
| **Audit Log** | Append-only mutation trail (`audit_logs`) for admin/mgmt/auth/session/material mutations and all deletions (reads never audited). Readable by `ADMIN` and `MANAGEMENT` (`audit_log.read`). |

---

## 2. Canonical Schema, Route, Capability & Slug Names

- **SQL Tables**: `persons`, `student_affiliations`, `employee_affiliations`, `person_roles`, `person_sessions`, `academic_hierarchy_levels`, `academic_groups`, `academic_group_memberships`, `academic_sub_batches`, `academic_sub_batch_memberships`, `academic_group_instructor_allocations`, `special_groups`, `special_group_memberships`, `special_group_instructor_allocations`, `subjects`, `subject_academic_groups`, `teaching_sessions`, `session_groups` (`sub_batch_id`), `attendance_statuses`, `session_attendance_states`, `session_attendance`, `session_text_blocks`, `material_sections`, `file_objects`, `audit_logs`.
- **HTTP Route Prefixes**: `/api/v1/auth/*`, `/api/v1/persons/*` (incl. `/me`, `/people` directory), `/api/v1/workspace-summary`, `/api/v1/academic-hierarchy/*`, `/api/v1/academic-groups/*`, `/api/v1/special-groups/*`, `/api/v1/subjects/*`, `/api/v1/sessions/*`, `/api/v1/files/*`, `/api/v1/imports/*`, `/api/v1/audit-logs`, `/health{,/live,/ready}`.
- **Capabilities**: `<resource>.<action>` — `person.read`, `people.directory.read`, `person.create`, `person.deactivate`, `person.roles.add`, `person.roles.remove`, `person.google.unlink`, `person.employee.create`, `student.onboard`, `student.academic_group.transition`, `student.academic_group.correction`, `student.academic_group.conclude`, `academic_hierarchy.manage`, `academic_group.create`, `academic_group.update`, `special_group.create`, `special_group.update`, `subject.create`, `subject.update`, `subject.context_assignment.add`, `instructor.group.assign`, `instructor.group.revoke`, `session.create`, `session.update`, `session.end`, `session.delete`, `session.participants.update`, `session.materials.*`, `session.blocks.*`, `session.admin.end`, `session.admin.participants.update`, `audit_log.read`.
- **Canonical URL Slugs**:
  - Academic Group: `/groups/{tier-slugs}-{anchor-id}` (lookup strictly by trailing 8-char `anchor-id`)
  - Special Group: `/groups/{name-slug}-{anchor-id}`
  - Group Subject: `/groups/{group-slug}/subjects/{subject-code}`
  - Teaching Session: `/sessions/{title-slug}-{anchor-id}` (lookup strictly by trailing 8-char `anchor-id`)

---

## 3. Banned Synonyms, Scope & Anti-Patterns

- **Banned Names**: `user`, `users`, `user_roles`, `user_sessions`, `refresh_tokens`, `/prsn/`, `/admin/prsn/`, `faculty.account.create`, `last_active_context`, `Implicit Visitor` / `Operating Context` JWT ceremony, `storage_providers`.
- **Prohibited Product Scope**: Grading/GPA/rubrics, quizzes/exams/submissions, timetables/room bookings, admissions/finance, QR/biometric/weighted attendance check-ins (simple raw-count per-session attendance is in scope), draft/approval workflows, file revision history, standalone link entities, open self-signup, `login as` impersonation, generated temp passwords, forgot-password / email-sending flows, nested folders, compressed archives (`.zip`, `.tar`, `.gz`, `.tgz`, `.bz2`, `.xz`, `.7z`, `.rar`).
- **Banned Engineering Traps**: `GORM`, SQLite `:memory:` test fakes, `SKIP_INTEGRATION_TESTS=true`, pass-through TX/auth mocks, single-implementation repository/provider interfaces, hand-edited dual OpenAPI+Swagger specs, `httpOnly: false` auth/role state, `ResolvePrimaryRole` fallback to `STUDENT`.
