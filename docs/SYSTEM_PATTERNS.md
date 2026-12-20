# System Architecture Patterns & Pre-Agreed Seams

Architectural baseline for `elearn/` (grounded in `docs/adr/` and `PRODUCT.md`).

---

## 1. Deployment & Application Topology
- **Single-Origin Embedded Binary**: One Go binary (`cmd/server`) serves `/api/v1/*`, `/health*`, and embeds the built Vite React 19 + Tailwind SPA via `go:embed`. Zero CORS split, zero Next.js RSC cookie traps.
- **Router & Contract Seam**: `chi/v5` + `oapi-codegen` (strict server interface) driven by a single `openapi.yaml` -> `openapi-typescript` for the React client. CI verifies contract parity via read-only `git diff --exit-code` (never in-place mutation).
- **Persistence & Wiring Seam**: `sqlc` + `pgx/v5` (`pgxpool` + `WithTx(tx)`), concrete service/handler structs wired explicitly in `cmd/server/main.go`. Follow the **1-vs-2 Adapter Rule**: zero single-implementation interfaces.

---

## 2. Authentication, Session & RBAC Seam
- **Opaque Session Cookie**: `HttpOnly; SameSite=Lax; Secure` (TLS-aware) cookie holding a CSPRNG token; `person_sessions` stores `SHA-256(token)` + server-authoritative `active_role`. Zero JWTs, zero `httpOnly: false` role cookies.
- **Single Active Session w/ Takeover**: At most 1 non-revoked session per `Person`. Login/SSO while an active session exists returns `409 SESSION_ALREADY_ACTIVE`; re-submitting with `force=true` revokes the prior session and issues the new one.
- **Session Expiry & Revocation**:
  - `idle_expires_at = LEAST(now() + 14d, created_at + 30d)` (debounced activity touch, e.g., 5m).
  - Deactivating a `Person` or removing their current `active_role` (`person.roles.remove`) immediately revokes active sessions; `AuthMiddleware` fails closed (`401`).
  - Logout (`POST /api/v1/auth/logout`) is authenticated and idempotent.
- **Google SSO-First + Optional In-Settings Password**:
  - Dept pre-registers `Person` (`ACTIVE`). First login uses Google Identity Services (`idtoken.Validate` + exact-path CSRF exemption on `/api/v1/auth/google` + `g_csrf_token` check). Unknown email -> `401 ACCOUNT_NOT_REGISTERED`. Match binds `google_sub`.
  - Logged-in users may optionally create or update an **Argon2id** password in Settings (`>=12` chars). Zero generated temp passwords, zero forgot-password, zero email service. `ADMIN` can unlink `google_sub` (`person.google.unlink`).
- **Centralized Policy Guard**: Every endpoint checks `session.active_role` (never all granted roles) + vertical guard (`MANAGEMENT` cannot mutate `ADMIN`/`MANAGEMENT` accounts or assign roles).

---

## 3. Day-0 Bootstrap, Academic Hierarchy & CSV Seam
- **Day-0 Root Seed**: `cmd/bootstrap-admin` creates the first `ACTIVE` `Person` + `ADMIN` role so the first `ADMIN` can log in via Google SSO.
- **Configurable Academic Hierarchy & Prefix Basket**:
  - `academic_hierarchy_levels` defines the university's ordered tier schema (`position`, `key`, `label`, `is_required`, e.g., `College -> Degree -> Branch -> Specialization -> Batch -> Semester -> Division`). `Batch` (cohort intake year) stays required to prevent cross-year collisions; optional middle tiers (e.g., `Specialization`) may be omitted per cohort without dummy placeholders. Structural levels lock once `academic_groups` exist.
  - `academic_groups` stores display `tiers` (`JSONB`), normalized `tiers_lower` (`JSONB` + `GIN jsonb_path_ops`), deterministic `canonical_key` (`UNIQUE`), and immutable `anchor_id` (`/groups/{tier-slugs}-{anchor-id}`)—no per-tier lookup tables; faceted dropdowns query distinct values filtered by active selections (`tiers_lower @> ...`).
  - `academic_group.create` (UI + dynamic CSV template) allows structure-first setup before students arrive; Student Onboarding & Progression CSV Preflight **also** auto-creates missing groups (`effective_from = today/CSV date`, `effective_to = NULL` -> `OPEN`) with visual confirmation.
  - **Faceted Prefix Query + Persistent Selection Basket**: Querying allows both strict top-down and sparse/deselectable middle-tier filtering (including `(None)` for optional tiers), while preserving compatible selections across prefix edits. Users accumulate explicit `academic_group_id`s into a visually separated **Selection Basket** across multiple colleges/branches before executing mutations (`Bulk Close Term`, `Map Subjects`, `GUEST_INSTRUCTOR` allocations, or `Subject Context Assignment` CSV)—eliminating blind wildcard blast radius.
  - Student `enrollment_number` is permanent (internal D2D `Diploma -> BTech S3` uses standard `Progression`).
  - `subject_code` is globally unique (`UNIQUE (lower(subject_code))`); `subject.update` fixes title typos; Basket-targeted Context Prefix CSV (`academic_group_ids[]`) + UI multi-select map existing global subjects to matching `AcademicGroup`s idempotently (no cross-batch auto-cloning).
  - `GUEST_INSTRUCTOR` allocations use `academic_group_instructor_allocations` + `special_group_instructor_allocations` via **UI multi-select only** (single-group or Prefix Basket); revoking blocks new sessions/edits while keeping read-only attribution on past sessions.
- **Dynamic Downloadable CSV / XLSX Templates & Bounded `.xlsx` Imports**: Templates referencing cohort dimensions (`Academic Group Create`, `Student Onboarding`, `Progression`, `Correction`) generate headers dynamically from `academic_hierarchy_levels` and support both CSV (`?format=csv` with UTF-8 BOM `\xEF\xBB\xBF`) and Excel (`?format=xlsx` via `xuri/excelize/v2` with `@` Text format). Server-side bounded `.xlsx` parsing (`POST /api/v1/imports/spreadsheet/parse`, `MaxBytesReader`, multi-sheet `AMBIGUOUS_WORKBOOK_SHEETS` picker) feeds the same 5-stage column mapper, preflight, and execute pipeline. Incoming CSV uploads strip leading UTF-8 BOM; CSV error/result exports sanitize formula triggers (`=`, `+`, `-`, `@`, `\t`, `\r` -> prefix `'`). Employee CSV/XLSX attaches `employee_affiliations` to an existing `Person` by email (supports `STUDENT` + `GUEST_INSTRUCTOR`). Intra-cohort sub-batch placement is supported via optional `sub_batch` columns and the `SUB_BATCH_ASSIGNMENT` operation, and `SpecialGroup` bulk roster overhaul uses atomic `Preview -> Apply` (`POST /api/v1/special-groups/roster-overhaul/{preview,apply}`).

---

## 4. Sessions, Flat Materials & Portable Storage Seam
- **Dependency Direction**: `05` (Storage & Preflight) is independent; `04` (Teaching Sessions & Material Sections) depends on `05`.
- **Portable S3 Storage (`minio-go/v7`)**: Single concrete `minio-go/v7` client configured by 4 env vars (`S3_ENDPOINT`, `S3_BUCKET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, plus `S3_REGION`/`S3_USE_SSL`). Works uniformly against local SeaweedFS (`compose.yml`), AWS S3, Cloudflare R2, and GCS XML API (HMAC keys + CORS). Zero `storage_providers` DB table.
- **Upload Integrity**: Vanilla `PresignedPutObject` (no `x-amz-checksum-sha256` signed header so GCS/R2 remain compatible) + client Web Crypto SHA-256 stored in `file_objects` + `StatObject` size/existence verification before `upload_status = 'COMPLETE'` + 24h `PENDING` orphan cleanup worker. Never treat S3/R2 `ETag` as SHA-256.
- **Depth-2 Material Upload & Preflight**:
  - Timeline drop (`+ Upload Folder(s)`): single folder `Lectures/` -> section `Lectures`; parent folder `Week_3/` with `Slides/` + `Readings/` -> sections `Slides`, `Readings` (+ `Week_3` **only** if `Week_3` has direct root files). Reject depth `>=3` (`A/B/C/file.pdf`) in client preflight.
  - Section drop (`+ Add Files`): flat files only into that section.
  - Preflight Preview Card enforces NFC + space-to-`_` normalization, `<= 200 MB` per-file cap, `409`/inline block on section or filename collisions, and server-side magic-byte archive rejection (`gabriel-vasile/mimetype`).
- **Dashboards, People Directory & Audit**:
  - **`/` (Workspace Action Hub)**: Landing launchpad with greeting, active role, link to `/persons/{me}`, `Live Now` shortcut (if an active `LIVE` session exists for caller/cohort), role-aware Day-0 workspace summary (`/api/v1/workspace-summary`), and role-filtered quick-jump tiles to sidebar pages.
  - **`/sessions` (Sessions List & Calendar View)**: Accessible across roles including `STUDENT` (`List` and `Calendar` Month/Week grid + Day Drawer backed by bounded `GET /api/v1/sessions` and `GET /api/v1/sessions/calendar-summary`), supporting `ACADEMIC` (with optional `sub_batch_id` for parallel `LIVE` sessions) and `SPECIAL` (with optional `subject_id`) sessions.
  - **`/people` (People Directory)**: Accessible in the sidebar to all 5 roles (including `STUDENT`) with uniform visibility across all `Person` records (`ACTIVE` and `DEACTIVATED`), linking to `/persons/{id}`. Operational person mutations (`person.create`, `person.deactivate`, roles, `google_sub` unlink) live separately at `/manage/people` (`MANAGEMENT`/`ADMIN`).
  - **`/persons/{id}` (Single Uniform Person Dashboard)**: Identical read-only overview for all 5 roles with **zero** `"Visitor Mode"` banners/pills, **zero** impersonation warnings, **zero** `ADMIN`/`MANAGEMENT` dashboard-only privileges, and **all clicks disabled** (navigation/work happens via sidebar pages):
    1. Identity Header: full name, email, status, granted roles, institutional ID (`enrollment_number` / `employee_id`), and college/cohort details.
    2. Uniform Counts: strictly **Active & Past Academic Groups** count and **Active Special Groups** count.
    3. Cohorts & Groups: current & past Academic Groups + Active Special Groups (non-clickable).
    4. Session Activity List (**owner-only**): rendered only when `viewer == owner` (also non-clickable); completely hidden and omitted from API responses for non-owners (including `ADMIN`/`MANAGEMENT`).
  - **Session "No Peeping" & Audit**: Group timelines/session routes enforce "No Peeping" across instructors (peer instructors see metadata only; `ADMIN`/`MANAGEMENT` can inspect sessions); `audit_log.read` granted to `ADMIN` + `MANAGEMENT`.
