# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Stack

Go `1.26` single binary (`chi/v5`, `oapi-codegen/v2`, `sqlc`, `pgx/v5`, `minio-go/v7`, `xuri/excelize/v2`) embedding a Vite + React `19.2` + TypeScript `5.9` + Tailwind CSS v4 (`@tailwindcss/vite`) SPA via `go:embed` (with `pdfjs-dist` `<canvas>` PDF preview), managed with `bun` and self-hosted WOFF2 fonts (`web/public/fonts/`). Confirmed from [SYSTEM_PATTERNS.md](docs/SYSTEM_PATTERNS.md) and [TECH_CONTEXT.md](docs/TECH_CONTEXT.md).

## Users

- **`STUDENT`:** Views enrolled and historical Academic Cohorts (and intra-cohort sub-batches), Special Groups, assigned Subjects, Teaching Session timelines and Calendar view, and flat downloadable/previewable materials (read-only), plus the People Directory and their own Profile Dashboard.
- **`FACULTY` & `GUEST_INSTRUCTOR`:** Conducts Teaching Sessions (`LIVE -> ENDED -> LOCKED`), authors GFM Text Blocks, uploads depth-2 folders of materials, and browses allocated cohorts (`FACULTY` sees all Academic Groups; `GUEST_INSTRUCTOR` requires explicit allocation).
- **`MANAGEMENT`:** Configures institutional tiers, creates Academic/Special Groups and intra-cohort sub-batches, runs 5-stage CSV and Excel (`.xlsx`) bulk imports, runs Special Group bulk roster overhauls (`Preview -> Apply`), accumulates cohorts via Academic Context Prefix + Selection Basket for bulk term close/reopen, Subject mapping, and Guest Instructor allocation, manages non-admin/mgmt `Person` records, and inspects Sessions and Audit Logs.
- **`ADMIN`:** Holds all `MANAGEMENT` capabilities plus role governance, `ADMIN`/`MANAGEMENT` account management, and Google `sub` unlinking.

## Product Purpose

Provide an authoritative, auditable, permanently lockable record of institutional teaching sessions and flat course materials across configurable academic and special cohorts.

## Positioning

- **Authoritative Cohort & Placement Integrity:** Non-overlapping temporal student placements (`btree_gist`), dynamic university-configured hierarchy levels, and explicit Selection Basket staging prevent accidental cross-batch or blind wildcard mutations.
- **24-Hour Immutable Teaching Record:** Combined single-type Teaching Sessions (`ACADEMIC` xor `SPECIAL`) transition from `LIVE` to `ENDED` (24-hour edit window) to `LOCKED` (permanently immutable to every role, including `ADMIN`), paired with cross-instructor "No Peeping" isolation.
- **Flat Depth-2 Material Promotion:** Folder drops promote depth-2 subfolders into top-level `MaterialSection`s with client preflight SHA-256 verification and server magic-byte archive rejection, eliminating nested-folder drift and Zip Slip risks.

## Operating Context

- Single-origin institutional web application used on campus/remote desktops (`1440px`) and mobile viewports (`375px`).
- Google SSO-first authentication with optional self-set Argon2id passwords (`>= 12` chars) and single-active-session enforcement (`409` takeover confirmation).
- High-frequency administrative workflows rely on multi-tier prefix filtering, persistent multi-query Selection Baskets, and UTF-8 BOM / formula-safe CSV and `.xlsx` bulk imports and error exports.

## Capabilities and Constraints

- **Strict Canonical Vocabulary:** Enforce [GLOSSARY.md](docs/GLOSSARY.md) terms (`Person`, `Active Role`, `Academic Group`, `Special Group`, `Subject`, `Teaching Session`, `Material Section`, `File Object`, `Audit Log`). Never use banned synonyms (`user`, `users`, `Visitor Mode`, `Operating Context`).
- **Strict Non-Goals:** Zero grades, GPA, exams, quizzes, submissions, timetables, attendance, multi-stage approval drafts, file revision history, open self-signup, `login as` impersonation, forgot-password emails, nested folders (`depth >= 3`), or compressed archives (`.zip`, `.tar`, `.gz`, `.7z`, `.rar`).
- **Zero Role Blending:** UI navigation and capabilities reflect `session.active_role` strictly.
- **CSP & Offline Parity:** Strict `font-src 'self'` CSP prohibits external font CDNs; all fonts ship as local WOFF2 assets.

## Brand Commitments

- **Plain-Language Institutional Voice:** Write direct, concise, USWDS-style microcopy. State facts, limits, and next actions plainly without marketing hype, security theater (`"Sign in"`, not `"Sign in to our secure system"`), redundant qualifiers (`"Change password"`, not `"Change your institutional password"`), or negative disclaimers (`"no impersonation"`, `"Visitor Mode"`).
- **Functional Honesty:** Routine greetings (e.g., `"Welcome, <Name>"`) are welcome; filler subtitles that restate headings or explain disabled features are prohibited.

## Evidence on Hand

- Architecture, design system, domain glossary, ADRs, and technical context exist in `docs/` (`DESIGN.md`, `GLOSSARY.md`, `SYSTEM_PATTERNS.md`, `TECH_CONTEXT.md`, `adr/0001..0006`).
- Full Go backend (`cmd/`, `internal/`, `migrations/`) and React SPA (`web/`) are implemented with intra-cohort sub-batches, `.xlsx`/CSV bulk imports, `SpecialGroup` bulk roster overhaul, student `/sessions` Calendar view, and `pdfjs-dist` `<canvas>` PDF preview.

## Product Principles

1. **Clarity over ornament:** Every visual element, label, and interaction serves task completion and scannability.
2. **Explicit blast radius:** Multi-cohort operations stage confirmed IDs in a visible Selection Basket and summarize exact impact before execution.
3. **Truthful system states:** `LIVE`, `ENDED` (with exact lock deadline), `LOCKED`, `409` active session takeover, and preflight upload blocks are unmistakable at a glance.
4. **Uniform person visibility:** `/people` and `/persons/{id}` render identically across roles without role-exclusive chrome or impersonation banners.

## Accessibility & Inclusion

- Target **WCAG 2.1 Level AA**: minimum `4.5:1` contrast for all body copy, labels, placeholders, and status badges; `3:1` for large text and UI boundaries.
- Full keyboard operability across comboboxes, modals, accordions, and tables with visible `:focus-visible` indicators and `prefers-reduced-motion: reduce` support.
- Actionable, context-clear error messages and link labels without relying on color or icons alone.
