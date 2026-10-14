---
name: newelearn
description: Institutional academic cohort, teaching session, and flat material archive built on a USWDS-grounded civic Operate design system.
colors:
  primary: "#005EA2"
  primary-hover: "#1A4480"
  primary-soft: "#D9E8F6"
  rail-navy: "#162E51"
  rail-navy-hover: "#1F3F6E"
  canvas: "#F7F8FA"
  surface: "#FFFFFF"
  surface-muted: "#F0F2F5"
  surface-tint: "#E8F0F8"
  ink-strong: "#1B1B1B"
  ink-body: "#2E343B"
  ink-muted: "#565C65"
  border-hairline: "#DFE1E2"
  border-control: "#71767A"
  status-green-text: "#005A32"
  status-green-soft: "#E6F4EA"
  status-green-border: "#2E8540"
  status-amber-text: "#7A4100"
  status-amber-soft: "#FFF4E5"
  status-amber-border: "#B45309"
  status-slate-text: "#3D4551"
  status-slate-soft: "#ECEEF1"
  status-slate-border: "#A9AEB1"
  status-teal-text: "#0F5257"
  status-teal-soft: "#E3F2F3"
  status-red-text: "#9E1C1C"
  status-red-soft: "#FDECEC"
  status-red-border: "#D83933"
typography:
  headline:
    fontFamily: "Public Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.75rem"
    fontWeight: 600
    lineHeight: 1.2
    letterSpacing: "-0.015em"
  title:
    fontFamily: "Public Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.25rem"
    fontWeight: 600
    lineHeight: 1.3
    letterSpacing: "-0.01em"
  body:
    fontFamily: "Public Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1rem"
    fontWeight: 400
    lineHeight: 1.6
    letterSpacing: "0em"
  ui:
    fontFamily: "Public Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 400
    lineHeight: 1.4
    letterSpacing: "0em"
  label:
    fontFamily: "Public Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.75rem"
    fontWeight: 500
    lineHeight: 1.3
    letterSpacing: "0.01em"
  mono:
    fontFamily: "ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace"
    fontSize: "0.8125rem"
    fontWeight: 400
    lineHeight: 1.4
    letterSpacing: "0em"
rounded:
  xs: "4px"
  sm: "6px"
  md: "8px"
  pill: "9999px"
spacing:
  xs: "4px"
  sm: "8px"
  md: "16px"
  lg: "24px"
  xl: "32px"
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.surface}"
    typography: "{typography.ui}"
    rounded: "{rounded.sm}"
    padding: "10px 16px"
    height: "40px"
  button-primary-hover:
    backgroundColor: "{colors.primary-hover}"
    textColor: "{colors.surface}"
  button-secondary:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink-strong}"
    typography: "{typography.ui}"
    rounded: "{rounded.sm}"
    padding: "10px 16px"
    height: "40px"
  input-field:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink-strong}"
    typography: "{typography.ui}"
    rounded: "{rounded.sm}"
    padding: "8px 12px"
    height: "40px"
  card-surface:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink-body}"
    rounded: "{rounded.md}"
    padding: "20px"
  badge-live:
    backgroundColor: "{colors.status-green-soft}"
    textColor: "{colors.status-green-text}"
    typography: "{typography.label}"
    rounded: "{rounded.xs}"
    padding: "2px 8px"
  badge-ended:
    backgroundColor: "{colors.status-amber-soft}"
    textColor: "{colors.status-amber-text}"
    typography: "{typography.label}"
    rounded: "{rounded.xs}"
    padding: "2px 8px"
  badge-locked:
    backgroundColor: "{colors.status-slate-soft}"
    textColor: "{colors.status-slate-text}"
    typography: "{typography.label}"
    rounded: "{rounded.xs}"
    padding: "2px 8px"
---

# Design System: `newelearn`

<!-- SEED: established from USWDS civic Operate architecture before web/ implementation; re-run /impeccable document once web/ components ship to generate .impeccable/design.json. -->

## Overview

**Creative North Star: "The Civic Academic Ledger"**

`newelearn` is an institutional record system for academic cohorts, teaching session timelines, and immutable course materials. Because every authenticated screen operates in **Operate** mode—students retrieving materials, faculty conducting live sessions, and management staging multi-tier cohort changes—the visual system prioritizes scannability, explicit state, and structural honesty over consumer marketplace decoration.

Grounded in the **U.S. Web Design System (USWDS)**, the interface pairs a committed deep-navy navigation rail (`#162E51`) with a cool paper workspace (`#F7F8FA`) and crisp hairline-ruled white cards (`#FFFFFF`). High-density administrative grids, searchable tier comboboxes, and a persistent Selection Basket Drawer let staff cross-filter university hierarchies without losing context or risking silent wildcard edits.

**Key Characteristics:**
- **USWDS Civic Authority:** High-contrast blue/cool-gray system tokens following USWDS's ≥ 50 grade separation rule for WCAG 2.1 AA legibility.
- **Flat Hairline Modularity:** Dense, scannable containers separated by `1px` borders instead of drop shadows, glassmorphism, or decorative gradients.
- **Plain-Language Precision:** Direct, verb-first labels and factual system states (`Sign in`, `Change password`, `Editable for 23h 41m`) with zero marketing fluff, security theater, or negative permission disclaimers.
- **Self-Hosted Determinism:** Self-hosted `Public Sans` WOFF2 bundled inside the embedded Vite SPA (`font-src 'self'`), zero runtime CSS-in-JS.

## Colors

The palette adapts USWDS's blue and cool-gray grade scales so every surface, form boundary, and semantic badge meets WCAG 2.1 AA contrast (`>= 4.5:1` for text; `>= 3:1` for form control strokes).

### Primary
- **Civic Action Blue (`primary`):** Primary buttons, active tab indicators, links, and focus rings (`#005EA2`, USWDS `blue-60v`).
- **Deep Action Navy (`primary-hover`):** Hover/active state for primary buttons and active text links (`#1A4480`, USWDS `blue-dark`).
- **Soft Blue Selection (`primary-soft`):** Selected combobox rows, active filter chip fill, and selected basket highlights (`#D9E8F6`, USWDS `blue-10`, paired with `#162E51` text).
- **Institutional Rail Navy (`rail-navy`):** Committed background for the persistent left navigation rail and mobile slide-over drawer (`#162E51`, USWDS `blue-darker`).
- **Rail Hover Navy (`rail-navy-hover`):** Subtle hover fill inside the dark navigation rail (`#1F3F6E`).

### Neutral
- **Cool Paper Canvas (`canvas`):** Outer workspace background behind white cards and tables (`#F7F8FA`).
- **Pure Surface (`surface`):** Primary card, table, form, modal, and Selection Basket Drawer ground (`#FFFFFF`).
- **Muted Table Header (`surface-muted`):** Sticky table headers, accordion header wells, and subtle inactive segments (`#F0F2F5`).
- **Tinted Basket Wash (`surface-tint`):** Subtle surface contrast for staged Selection Basket rows and preflight drop targets (`#E8F0F8`).
- **Strong Ink (`ink-strong`):** Page titles, KPI numerals, table primary cells, and active form labels (`#1B1B1B`).
- **Body Ink (`ink-body`):** Standard prose, GFM Text Block content, and secondary table cells (`#2E343B`).
- **Muted Ink (`ink-muted`):** Secondary metadata, timestamps, breadcrumbs, helper text, and input placeholders (`#565C65`, USWDS `gray-cool-60` — passes AA on white and muted surfaces).
- **Hairline Border (`border-hairline`):** Card outlines, table row dividers, and container separators (`#DFE1E2`, USWDS `gray-cool-10`).
- **Control Stroke (`border-control`):** Visible resting border for inputs, comboboxes, and checkboxes (`#71767A`, USWDS `gray-cool-50` — guarantees ≥ 3:1 non-text contrast).

### Semantic Status
- **Live / Open / Verified (`status-green-*`):** `#005A32` text on `#E6F4EA` surface with `#2E8540` border/dot for `LIVE` sessions, `OPEN` cohorts, and `SHA-256` verified files.
- **Ended <24h / Warning / Auto-Create (`status-amber-*`):** `#7A4100` text on `#FFF4E5` surface with `#B45309` border for `ENDED` 24-hour edit countdowns, `409 SESSION_ALREADY_ACTIVE` takeover prompts, and Stage 3 CSV auto-create previews.
- **Locked / Immutable (`status-slate-*`):** `#3D4551` text on `#ECEEF1` surface with `#A9AEB1` border for `LOCKED` sessions (`> 24h`) and `CLOSED` cohorts.
- **Special Group Tag (`status-teal-*`):** `#0F5257` text on `#E3F2F3` surface for `SPECIAL` group tags and non-academic cohort indicators.
- **Error / Blocked / Deactivated (`status-red-*`):** `#9E1C1C` text on `#FDECEC` surface with `#D83933` border for preflight blockers, invalid fields, and `DEACTIVATED` status.

### Named Rules
**The USWDS Grade Contrast Rule.** Never place muted gray (`#AFAFAF`), saturated orange, or bright yellow text on white or pastel surfaces; every text-to-background pair must maintain ≥ 4.5:1 contrast (`>= 50` lightness grades apart).
**The One-Accent Rule.** Use `primary` (`#005EA2`) strictly for interactive actions, active selection, and focus rings—never for decorative bars, multi-hue pastel category tiles, or gradient button glows.

## Typography

**Body & UI Font:** `Public Sans` (`400`, `500`, `600`, `700`), self-hosted WOFF2 in `web/public/fonts/` with `ui-sans-serif, system-ui, sans-serif` fallback (`font-display: swap`).
**Monospace Font:** System monospace (`ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace`) used exclusively for `subject_code`, `enrollment_number`, `employee_id`, `anchor_id`, SHA-256 digests, and CSV raw cell previews.

**Character:** One disciplined institutional sans-serif carries every heading, form label, button, and table with tabular numerals (`font-variant-numeric: tabular-nums`) enabled across counts, dates, sizes, and countdown timers.

### Hierarchy
- **Page Headline (`headline`):** `600`, `1.75rem` (`28px`), `1.2` line-height, `-0.015em` tracking (`ink-strong`). Concise page titles without decorative subtitles.
- **Section Title (`title`):** `600`, `1.25rem` (`20px`), `1.3` line-height (`ink-strong`). Separated from preceding content by `24px–32px` top margin, zero left accent bars.
- **Card / Group Title:** `600`, `1rem` (`16px`), `1.35` line-height.
- **Prose / GFM Text Block (`body`):** `400`, `1rem` (`16px`), `1.6` line-height, capped at `70ch` max line length (`65–75ch` reading measure).
- **UI Controls & Table Cells (`ui`):** `400`/`500`, `0.875rem` (`14px`), `1.4` line-height for form controls, nav items, and data tables.
- **Labels & Metadata (`label`):** `500`, `0.75rem` (`12px`), `1.3` line-height (`ink-muted`), with `tabular-nums` on timestamps and counts.

### Named Rules
**The Single-Family Operate Rule.** Never introduce a display serif or secondary sans face; hierarchy comes strictly from weight, size, spacing, and tabular mono identifiers.
**The Prose Measure Rule.** Long-form GFM Text Blocks never span full 1280px desktop width; constrain readable prose containers to `max-w-[70ch]`.

## Layout

Built on a structured **2-zone institutional shell** over `#F7F8FA` canvas:
- **Left Navigation Rail (`rail-navy`, `#162E51`):**
  - **Expanded (`232px`):** Default on Launchpad (`/`), `/groups`, `/subjects`, `/people`, `/manage/people`, `/imports`, `/audit-logs`, `/settings`.
  - **Collapsed Icon Rail (`64px`):** Default on dense authoring/inspection routes (`/sessions/{slug}`, `/groups/{slug}/subjects/{code}`), toggleable via sidebar button with accessible tooltips.
  - **Mobile (`< 768px`):** Collapses into a slide-over drawer triggered from the top bar menu button.
- **Sticky Top Header Bar (`56px` height, `#FFFFFF`, `1px` bottom border `#DFE1E2`):**
  - **Left:** Canonical breadcrumb trail (`Home / Groups / CS301`).
  - **Center:** Global/route search input on directory and catalog pages; omitted on focused session authoring and `/login`.
  - **Right:** Active role indicator, optional `Switch role` menu (rendered only when `person.roles.length > 1`), and user menu (`Settings`, `Sign out`).
- **Main Content Container:** `max-w-[1280px]` centered with `24px` (`16px` mobile) padding and consistent `8px`-grid vertical rhythm (`16px` gap between sibling controls, `24px` between sections).
- **2-Column Split Workspaces (`/groups` Selection Basket & `/sessions/{slug}` Desktop Layout):**
  - On `/groups` (`MANAGEMENT`/`ADMIN`), results occupy `flex-1` (`min-w-0`) alongside a sticky `340px` right **Selection Basket Drawer** (collapsing to a sticky bottom summary bar + sheet below `1024px`).

## Elevation & Depth

`newelearn` uses a **flat hairline-first hierarchy**. Cards, tables, accordions, and navigation panels sit directly on the `#F7F8FA` canvas bounded by `1px solid #DFE1E2`—no ambient card shadows, no blurred glass panels, and no nested cards inside cards.

### Shadow Vocabulary
- **Floating Overlay (`shadow-popover`):** `0 4px 16px rgba(27, 27, 27, 0.12)` — applied strictly to dropdown menus, combobox popovers, dialogs, and toast notifications that escape scrollable ancestors via portals.

### Named Rules
**The Flat-By-Default Rule.** Resting surfaces never carry `box-shadow`; state changes communicate through crisp border shifts (`#DFE1E2` to `#005EA2`), subtle background tints (`#E8F0F8`), and `150ms` color transitions.
**The No-Nested-Card Rule.** Do not wrap cards inside bordered cards; inside a white card, separate subsections with `1px` horizontal dividers or `#F0F2F5` header strips.

## Shapes

Sharp, predictable architectural corners replace rounded-pill clutter:
- **Cards, Panels, Tables, Drawers, Modals:** Gently rounded `8px` (`--radius-md`).
- **Buttons, Inputs, Comboboxes, Tabs, Accordion Items:** Crisp `6px` (`--radius-sm`) matching USWDS control geometry.
- **Status Badges & Applied Filter Chips:** Compact `4px` (`--radius-xs`) with `1px` semantic border.
- **Circular Indicators (`9999px`):** Reserved exclusively for the `8px` pulsing `LIVE` status dot and circular user initials avatars.
- **Focus Ring:** `:focus-visible` `2px solid #005EA2` with `2px` offset on every interactive control (`prefers-reduced-motion: reduce` disables pulse/translate animations).

## Components

### Buttons
- **Shape:** `6px` radius (`40px` height primary/secondary; `32px` compact row/table action).
- **Primary:** Solid `#005EA2` fill, `#FFFFFF` text, `font-medium` (`14px`), hover `#1A4480`. Single primary CTA per view or rail action.
- **Secondary / Outline:** `#FFFFFF` fill, `1px solid #71767A` border, `#1B1B1B` text, hover `#F0F2F5` fill.
- **Destructive:** `#9E1C1C` fill (`#FFFFFF` text) reserved for confirmed destructive actions (`Delete session`, `Deactivate person`, `Remove`), never ambiguous `Yes` / `OK` buttons.

### Combobox & Select Controls (USWDS Standard)
- **Rule:** Use standard `<select>` only for small fixed lists (`<= 12` options, e.g., lifecycle filter or role selection). Use a searchable **Combobox** (`input` + portal listbox with keyboard arrow/Enter navigation and clear button) for all dynamic `academic_hierarchy_levels` tiers, Subject pickers, and Guest Instructor multi-selects.
- **Labels & Errors:** Persistent visible label above every control (never placeholder-as-label), upfront format/rule helper text underneath (`At least 12 characters`), and inline red error copy linked via `aria-describedby`.

### Alerts & Summary Boxes (USWDS Pattern)
- **Alert Banner:** Left `4px` solid semantic accent bar (`#005EA2`, `#005A32`, `#B45309`, or `#9E1C1C`) on soft semantic fill (`#E8F0F8`, `#E6F4EA`, `#FFF4E5`, `#FDECEC`) with plain-language message and direct recovery action.
- **Summary Box (Pre-Execution Gate):** Used inside the Selection Basket and Stage 3 CSV Import confirmation to summarize exact blast radius (`"10 OPEN groups will close on 2026-05-30. 2 already CLOSED groups will be skipped."`) before triggering bulk mutations.

### Step Indicator (USWDS Pattern)
- Linear numbered progress bar for the 5-Stage CSV Import Engine (`1. Upload` → `2. Deduplicate` → `3. Review groups` → `4. Import` → `5. Results`) showing completed, active, and upcoming steps clearly at desktop and mobile widths.

### Selection Basket Panel
- Persistent multi-query manifest (`340px` desktop rail / bottom summary sheet on mobile) holding explicitly staged `academic_group_id`s across searches. Each item shows canonical tier path, lifecycle badge, and `×` remove button. Matching rows in the main list display a clear `In basket` indicator so users never double-add.

### Flat `MaterialSection` Accordion & Preflight Uploader
- Expandable `1px`-bordered section container (`#F0F2F5` header well when collapsed, `#FFFFFF` open state) displaying normalized folder name, file count (`N files`), A–Z sorted flat rows, `SHA-256` verified indicator, `Download`, and unlocked `Replace` / `Move` / `Delete` actions.
- **Preflight Drop Zone:** States limits upfront (`Max 200 MB per file. Folders up to 2 levels. No .zip or archive files.`). Dropping folders renders an immediate Preflight Preview listing promoted sections, normalized names, and inline red error rows for violations before any S3 presign request is sent.

### Data Tables (`@tanstack/react-table`)
- Sticky `#F0F2F5` header row, `1px solid #DFE1E2` row borders, `14px` cells (`tabular-nums` on counts/dates, monospace on IDs), horizontal scroll container on `< 768px`, and explicit empty/zero-result states.

### Token SSOT (`web/src/index.css`)
```css
@import "tailwindcss";

@theme {
  --font-sans: "Public Sans", ui-sans-serif, system-ui, sans-serif;
  --font-mono: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;

  --color-primary: #005EA2;
  --color-primary-hover: #1A4480;
  --color-primary-soft: #D9E8F6;
  --color-rail-navy: #162E51;
  --color-rail-navy-hover: #1F3F6E;

  --color-canvas: #F7F8FA;
  --color-surface: #FFFFFF;
  --color-surface-muted: #F0F2F5;
  --color-surface-tint: #E8F0F8;

  --color-ink-strong: #1B1B1B;
  --color-ink-body: #2E343B;
  --color-ink-muted: #565C65;

  --color-border-hairline: #DFE1E2;
  --color-border-control: #71767A;

  --color-status-green-text: #005A32;
  --color-status-green-soft: #E6F4EA;
  --color-status-green-border: #2E8540;
  --color-status-amber-text: #7A4100;
  --color-status-amber-soft: #FFF4E5;
  --color-status-amber-border: #B45309;
  --color-status-slate-text: #3D4551;
  --color-status-slate-soft: #ECEEF1;
  --color-status-slate-border: #A9AEB1;
  --color-status-teal-text: #0F5257;
  --color-status-teal-soft: #E3F2F3;
  --color-status-red-text: #9E1C1C;
  --color-status-red-soft: #FDECEC;
  --color-status-red-border: #D83933;

  --radius-xs: 4px;
  --radius-sm: 6px;
  --radius-md: 8px;
  --radius-pill: 9999px;

  --shadow-popover: 0 4px 16px rgba(27, 27, 27, 0.12);
}
```

### Plain-Language Microcopy Standard (USWDS + GOV.UK)
| Surface | Prohibited AI / Security Fluff | Canonical Copy |
| :--- | :--- | :--- |
| **`/login`** | `"Sign in to our secure institutional system"`, `"Trusted academic portal"` | Heading: `Sign in` · Primary: `Continue with Google` · Secondary: `Sign in with password` (`Email`, `Password`, `Show`/`Hide`, `Sign in`) |
| **`/login` errors** | `"Error 401: ACCOUNT_NOT_REGISTERED"` | `"This email isn't registered. Contact an administrator."` |
| **`/login` `409` takeover** | `"Concurrent authentication conflict detected"` | `"You're signed in on another browser or device. Signing in here will sign out that session."` · CTA: `End other session & sign in` |
| **`/settings` password** | `"Update your institutional security credentials"` | Heading: `Change password` (or `Set password`) · Helper: `At least 12 characters.` |
| **`/persons/{id}`** | `"Visitor Mode"`, `"Read-only audit — no impersonation"` | No banner or disclaimer. Show identity header, counts, and cohort lists directly. |
| **Section headings (`H2`)** | `"Manage and orchestrate cohorts efficiently"` (restating heading) | Plain heading only (`Academic groups`), adding helper text solely when stating a rule or constraint. |
| **Destructive modals** | `"Are you sure?"` + `Yes` / `No` | `"Delete <Session Title>? This removes all text blocks and uploaded files."` · CTAs: `Delete session` / `Cancel` |

## Do's and Don'ts

### Do:
- **Do** consume semantic tokens (`bg-surface`, `text-ink-muted`, `border-border-hairline`) mapped 1:1 from `@theme` in `web/src/index.css`.
- **Do** keep `1px` hairline borders and generous tabular alignment across all administrative lists, prefix results, and audit tables.
- **Do** show explicit loading skeletons, zero-result recovery actions (e.g., `Clear filters`), and upfront upload/password constraints before submission.
- **Do** use verb-first, object-specific button labels (`Start session`, `End session`, `Close 10 open groups`, `Download error CSV`).
- **Do** run `impeccable detect --json --changed` and `just check` after every UI change before closing work.

### Don't:
- **Don't** put raw hex/rgb/oklch values or arbitrary `bg-[#...]`, `text-[#...]`, or `text-[<px>]` classes in `.tsx`/`.jsx` files.
- **Don't** revive Unstop consumer patterns: rainbow pastel icon-tile grids, purple gradient glow CTAs, `#110646` marketing hero banners, tilted login promo cards, or blurred glass sidebars.
- **Don't** invent security theater copy (`"secure system"`, `"institutional password"`, `"no impersonation"`), `"Visitor Mode"` badges, or filler subtitles under headings.
- **Don't** nest cards inside cards, use `transition: all`, animate layout properties (`width`, `height`, `top`, `left`), or rely on color alone for status.
- **Don't** use generic `Submit`, `Proceed`, `OK`, or `Click here` labels.

---

## Route & Workflow Specifications

### 1. Role-Filtered Navigation (`session.active_role` — Zero Blending)
- **`STUDENT`:** `Home` (`/`), `My Profile` (`/persons/{me}`), `Academic Cohort`, `Subjects`, `Special Groups`, `People` (`/people`).
- **`FACULTY` / `GUEST_INSTRUCTOR`:** Primary rail CTA `+ Start session` · `Home`, `My Profile`, `My Sessions`, `Academic Groups` (all for `FACULTY`; allocated-only for `GUEST_INSTRUCTOR`), `Special Groups` (allocated-only), `People`.
- **`MANAGEMENT`:** Primary rail CTA `+ Create group` · `Home`, `My Profile`, `Academic Groups`, `Special Groups`, `Subjects`, `Sessions`, `CSV Imports` (`/imports`), `Manage People` (`/manage/people`), `People` (`/people`), `Audit Logs` (`/audit-logs`).
- **`ADMIN`:** All `MANAGEMENT` items plus Role Governance and `ADMIN`/`MANAGEMENT` account controls inside `/manage/people`.

### 2. `/login` (Google SSO-First + Single-Session Takeover)
- Centered single institutional card (`max-w-[460px]`) on `#F7F8FA` canvas with compact wordmark above—no split marketing banner or tilted cards.
- Primary `Continue with Google` button (`POST /api/v1/auth/google`), followed by an `or` divider and clean `Email` + `Password` form (`Show`/`Hide` toggle, `Sign in`). Zero self-signup, zero OTP, zero forgot-password links.
- `409 SESSION_ALREADY_ACTIVE` swaps the submit area for an inline amber Alert box with `End other session & sign in` (`force=true`), retaining the GIS `credential` or form credentials in React memory for 1-click completion.

### 3. `/` (Launchpad) & `/persons/{id}` (Uniform Person Dashboard)
- **Launchpad (`/`):** Routine greeting (`Welcome, <Name>`), `View profile` link (`/persons/{me}`), prominent `Live now` session banner when an active `LIVE` session exists for the user or cohort, and clean role-scoped quick links / recent sessions table (zero pastel tile grids).
- **Uniform Person Dashboard (`/persons/{id}`):** Identical non-clickable read-only view across all 5 roles (`ADMIN` through `STUDENT`):
  1. Identity Header (name, email, `ACTIVE`/`DEACTIVATED` badge, role tags, `enrollment_number`/`employee_id`, configured tier path).
  2. Two summary figures (`Academic groups`, `Special groups`).
  3. Current & past Academic Groups + Active Special Groups (non-clickable).
  4. `Session activity` list rendered **only** when `viewer == owner` (omitted from DOM and API payload otherwise).

### 4. `/groups` (Academic Context Prefix + Selection Basket) & Group Detail
- **Prefix Filter Bar:** One USWDS-style searchable Combobox per configured `academic_hierarchy_levels` entry + Lifecycle segmented filter (`All`, `OPEN`, `NOT_STARTED`, `CLOSED`).
  - Optional tiers explicitly support `(None)` alongside `Any`.
  - Active selections render as dismissible filter tags (`Branch: CSE ×`, `Clear all`). Changing an upper tier preserves compatible lower-tier selections and clearly indicates or clears incompatible ones—never silently discarding matches.
- **Persistent Selection Basket (`MANAGEMENT` / `ADMIN`):** Accumulates explicit `academic_group_id`s across separate prefix queries (`Add all matching`, per-row `In basket` indicator, individual `×` remove, `Clear basket`). Unlocks `Close terms`, `Map subjects`, and `Assign guest instructors`, each gated by a USWDS Summary Box previewing exact counts and excluded statuses before execution.
- **Group Detail (`/groups/{slug}`):** Canonical tier path, `[effective_from, effective_to]` status badge, copyable canonical link, and horizontal tabs: `Sessions` (peer instructor sessions show metadata only per No Peeping), `Subjects` (links to subject view), `Roster` (`Progression`, `Correction`, `Conclude` modal triggers), and `Instructors` (`GUEST_INSTRUCTOR` allocation picker).

### 5. `/sessions/{slug}` (Timeline, Depth-2 Uploader & 24h Lock)
- **Compact Header:** H1 session title, subject tag, author, participating group tags (with `×` disabled when 1 group remains), and inline status alert:
  - `LIVE`: green dot badge + `End session` button.
  - `ENDED`: amber alert (`"Editable until <timestamp> (<remaining>)."` + `Delete session` when permitted).
  - `LOCKED`: slate banner (`"Locked — edits closed on <timestamp>."`). Zero edit, reorder, upload, replace, or delete controls render for any role including `ADMIN`.
- **Timeline (`max-w-[70ch]` prose + full-width sections):** Chronological GFM `Text Block`s (`remark-gfm` + `rehype-sanitize`, `1..32,768` chars with live USWDS character count) and flat `MaterialSection` accordions.
- **Depth-2 Folder Preflight Uploader:** Dropping folders promotes depth-2 subfolders to top-level `MaterialSection`s (omitting empty folders; creating root section only if root has direct files), normalizes names (Unicode NFC + spaces to underscores), and blocks depth `>= 3`, archive extensions/magic bytes, `> 200 MB` files, and `409` collisions inline in the Preflight Preview Card before any presign request.

### 6. `/imports` (5-Stage CSV Bulk Import Engine) & `/audit-logs`
- **CSV Imports (`/imports`):** Template selector cards for all 7 operations with `Download CSV template` (UTF-8 BOM, dynamic hierarchy headers), 5-step indicator (`Upload` → `Deduplicate` → `Review groups` → `Import` → `Results`), amber Summary Box listing any auto-created groups before execution, and `Download error CSV` (formula-sanitized).
- **Audit Logs (`/audit-logs`):** Outcome filter (`All`, `SUCCESS`, `FAILURE`), operation prefix filter, actor/target search, date range, and dense hairline table with monospace IDs and active role tags.

### 7. Implementation & Verification Guardrails
- **Component Sourcing:** Add headless/Radix or `shadcn/ui` primitives (`Dialog`, `Popover`, `Combobox`, `Tabs`, `Tooltip`) strictly on demand when an active route uses them, styled via Section 1 tokens. Use `@tanstack/react-table`, `remark-gfm` + `rehype-sanitize`, `lucide-react`, and `sonner`. Zero unused UI packages or Storybook.
- **Type & Auth Safety:** All HTTP calls use `openapi-fetch` generated from `openapi.yaml`; single root `<AuthProvider>` querying `/api/v1/persons/me`; zero `any`, `@ts-ignore`, or `localStorage` tokens.
- **Responsive Breakpoints:** Verify every surface at `375px` mobile and `1440px` desktop before completion.
