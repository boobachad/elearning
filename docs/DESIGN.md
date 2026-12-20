---
name: elearn
description: Institutional academic cohort, teaching session, and flat material archive built on a unified warm editorial paper tonal system with high-contrast slate-cobalt actions, keyboard-first ergonomics, and sub-50ms SPA performance budgets.
colors:
  primary: "#164e87"
  primary-hover: "#0f3a66"
  primary-soft: "#dce9f5"
  rail-surface: "#efede7"
  rail-hover: "#e6e3da"
  canvas: "#f7f6f2"
  canvas-well: "#efede7"
  surface: "#ffffff"
  surface-muted: "#f2f0ea"
  surface-tint: "#eaf1f8"
  ink-strong: "#1a1c1e"
  ink-body: "#2c3136"
  ink-muted: "#575c63"
  border-hairline: "color-mix(in oklch, #1a1c1e 9%, transparent)"
  border-control: "#6f747a"
  status-green-text: "#005a32"
  status-green-soft: "#e6f4ea"
  status-green-border: "#2e8540"
  status-amber-text: "#7a4100"
  status-amber-soft: "#fff4e5"
  status-amber-border: "#b45309"
  status-slate-text: "#3d4551"
  status-slate-soft: "#eceef1"
  status-slate-border: "#a9aeb1"
  status-teal-text: "#0f5257"
  status-teal-soft: "#e3f2f3"
  status-red-text: "#9e1c1c"
  status-red-soft: "#fdecec"
  status-red-border: "#d83933"
typography:
  display:
    fontFamily: "Newsreader, Newsreader Fallback, Georgia, ui-serif, serif"
    fontSize: "1.875rem"
    fontWeight: 500
    lineHeight: 1.2
    letterSpacing: "-0.025em"
  headline:
    fontFamily: "Public Sans, Public Sans Fallback, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.5rem"
    fontWeight: 600
    lineHeight: 1.25
    letterSpacing: "-0.025em"
  title:
    fontFamily: "Public Sans, Public Sans Fallback, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.125rem"
    fontWeight: 600
    lineHeight: 1.35
    letterSpacing: "-0.015em"
  body:
    fontFamily: "Public Sans, Public Sans Fallback, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1rem"
    fontWeight: 400
    lineHeight: 1.68
    letterSpacing: "0em"
  ui:
    fontFamily: "Public Sans, Public Sans Fallback, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 400
    lineHeight: 1.428
    letterSpacing: "0em"
  label:
    fontFamily: "Public Sans, Public Sans Fallback, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.75rem"
    fontWeight: 500
    lineHeight: 1.333
    letterSpacing: "0em"
  mono:
    fontFamily: "JetBrains Mono, JetBrains Mono Fallback, ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace"
    fontSize: "0.8125rem"
    fontWeight: 400
    lineHeight: 1.45
    letterSpacing: "0em"
rounded:
  xs: "4px"
  sm: "6px"
  md: "10px"
  lg: "14px"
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
    padding: "0 14px"
    height: "36px"
  button-primary-hover:
    backgroundColor: "{colors.primary-hover}"
    textColor: "{colors.surface}"
  button-secondary:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink-strong}"
    typography: "{typography.ui}"
    rounded: "{rounded.sm}"
    padding: "0 14px"
    height: "36px"
  button-destructive:
    backgroundColor: "{colors.status-red-text}"
    textColor: "{colors.surface}"
    typography: "{typography.ui}"
    rounded: "{rounded.sm}"
    padding: "0 14px"
    height: "36px"
  input-field:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink-strong}"
    typography: "{typography.ui}"
    rounded: "{rounded.sm}"
    padding: "0 12px"
    height: "36px"
  card-surface:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink-body}"
    rounded: "{rounded.md}"
    padding: "20px"
  reading-sheet:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink-body}"
    rounded: "{rounded.lg}"
    padding: "32px"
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

# Design System: `elearn`

## Overview

**Creative North Star: "The Editorial Academic Ledger"**

`elearn` is an institutional record system for academic cohorts, teaching session timelines, and immutable course materials. It operates simultaneously in two tightly coupled modes without visual whiplash:

- **Operate & Governance:** Management staging multi-tier cohort mutations in the Selection Basket, running 5-stage CSV and Excel (`.xlsx`) bulk imports, and inspecting Audit Logs.
- **Read & Conduct:** Instructors authoring live Teaching Sessions, and students reading chronological GFM Session Notes and previewing/downloading verified flat Material Sections.

Built on a **Unified Warm Tonal Workspace** (warm stone rail `#efede7`, warm paper canvas `#f7f6f2`, crisp `#ffffff` reading sheets and interactive controls) paired with **Deep Slate-Cobalt Action Restraint** (`#164e87`, `> 8:1` contrast on white) and **Editorial Typographic Voice** (`Newsreader` reserved strictly for Session reading titles, self-hosted `Public Sans` for crisp UI and dense tables, `JetBrains Mono` for identifiers), the interface delivers executive-grade calm, precision, and sub-50ms responsiveness—with zero consumer-marketplace ornament and full compliance with Impeccable's deterministic detector rules.

**Key Characteristics:**
- **Unified Inverted-L Tonal Chrome:** Replacing legacy dark-slab sidebars with a warm stone rail (`#efede7`) eliminates harsh visual cuts against the warm paper canvas (`#f7f6f2`). Active navigation items lift cleanly as crisp `#ffffff` pills with `1px` translucent hairlines and tactile micro-elevation—avoiding side-stripe accent borders.
- **Strict One-Accent Discipline:** Deep Slate-Cobalt (`#164e87`) is the sole interactive action, active selection, and `:focus-visible` accent across the entire system. Non-interactive metadata eyebrows use muted ink (`#575c63`) with uppercase `0.08em` tracking—never competing chromatic accents.
- **Concentric Geometry & Tactile Micro-Elevation:** A tightened radius progression (`4px` / `6px` / `10px` / `14px`) preserves concentric nesting (`outer - padding = inner`), while subtle `1px` specular highlights and micro-shadows (documented in `.impeccable/design.json`) distinguish clickable controls from passive containers.
- **Keyboard-Native & Non-Destructive Workflows:** Global `⌘K` command palette, chord navigation (`G H`, `G G`, `G S`, `G P`), explicit `[` rail toggle (no accidental hover-expand reflow), `Shift+Click` bulk range selection, and slide-over file/audit inspectors keep users in flow.
- **Self-Hosted Zero-CLS & Sub-50ms SPA Engineering:** Self-hosted WOFF2 assets in `web/public/fonts/` with exact metric-override fallbacks (`CLS === 0.000`), strict `font-src 'self'` CSP, zero runtime CSS-in-JS, intent-based prefetching, virtualized tables, isolated countdown tickers, and Web Worker SHA-256 preflighting.

### Performance Budgets (Mandatory Engineering Contract)
- **LCP:** `< 1.2s` on 4G / mid-tier desktop.
- **INP (p95):** `< 50ms` across `GroupsPage` filter typing, `SelectionBasket` toggling, `⌘K` filtering, and `SessionDetailPage` tab switching.
- **CLS:** `0.000` (enforced via metric-override fallback `@font-face` rules and fixed-geometry skeletons).
- **Perceived Route Transition:** `< 100ms` via intent-based query + route chunk prefetching.
- **Initial Bundle Ceiling:** `< 120 KB` gzipped for student read/launchpad routes (`< 150 KB` hard CI cap); GFM editor/sanitizer, syntax highlighter, `pdfjs-dist` canvas preview, and CSV/XLSX 5-stage importer remain code-split async chunks.

## Colors

All text-to-background pairings enforce WCAG 2.1 AA (`>= 4.5:1` for normal text; `>= 3:1` for control borders and focus indicators). In `web/src/index.css` `@theme`, translucent hairlines use `color-mix(in oklch, #1a1c1e 9%, transparent)` so borders adapt naturally across `#f7f6f2`, `#efede7`, and `#ffffff`. Canonical OKLCH values and tonal ramps live in `.impeccable/design.json`.

### Primary
- **Deep Slate-Cobalt (`primary`):** Primary buttons, links, active tab underlines, selected checkboxes, active rail icon tint, and `:focus-visible` outlines (`#164e87`, `> 8:1` contrast on `#ffffff`).
- **Deep Cobalt Hover (`primary-hover`):** Hover and active press state for primary buttons and interactive links (`#0f3a66`).
- **Soft Cobalt Selection (`primary-soft`):** Active combobox option highlight, active role menu row fill, and subtle selection emphasis (`#dce9f5`).

### Neutral Paper, Rail & Ink
- **Warm Stone Rail (`rail-surface`):** Persistent left navigation rail and mobile `<dialog>` drawer surface (`#efede7`).
- **Rail Hover Stone (`rail-hover`):** Subtle hover fill for inactive navigation items inside `rail-surface` (`#e6e3da`).
- **Warm Paper Canvas (`canvas`):** Outer viewport workspace background (`#f7f6f2`).
- **Stone Inset Well (`canvas-well`):** Secondary surface nesting inside cards, launchpad featured wells, date badges, and timeline tracks (`#efede7`).
- **Pure Surface (`surface`):** Primary card, reading sheet, active rail pill, data table, modal, slide-over drawer, and Selection Basket surface (`#ffffff`).
- **Warm Muted Header (`surface-muted`):** Table header wells, collapsed `MaterialSection` header strips, segmented filter tracks, and delayed loading skeletons (`#f2f0ea`).
- **Tinted Selection Wash (`surface-tint`):** Active filter chip fill, selected table/basket row wash, drag-active upload drop zones, and info alert banners (`#eaf1f8`).
- **Strong Ink (`ink-strong`):** Page titles, card headings, primary table cells, active rail labels, and form labels (`#1a1c1e`).
- **Body Ink (`ink-body`):** Long-form GFM prose and secondary table cells (`#2c3136`).
- **Muted Ink (`ink-muted`):** Section eyebrows (`uppercase tracking-[0.08em]`), timestamps, breadcrumbs, helper copy, metadata, inactive rail icons, and input placeholders (`#575c63`).
- **Translucent Hairline Border (`border-hairline`):** Card outlines, rail seam, table row dividers, and timeline spines (`color-mix(in oklch, #1a1c1e 9%, transparent)`).
- **Control Stroke (`border-control`):** Visible resting border for inputs, comboboxes, checkboxes, and secondary buttons (`#6f747a`, `>= 3:1` non-text contrast).

### Semantic Status
- **Live / Open / Verified (`status-green-*`):** `#005a32` text on `#e6f4ea` surface with `#2e8540` border/dot for `LIVE` sessions, `OPEN`/`ACTIVE` badges, `SHA-256` verified pills, and success alerts.
- **Ended <24h / Warning (`status-amber-*`):** `#7a4100` text on `#fff4e5` surface with `#b45309` border for `ENDED` session badges, 24-hour edit countdowns, `NOT_STARTED` cohorts, and `409 SESSION_ALREADY_ACTIVE` takeover prompts.
- **Locked / Immutable (`status-slate-*`):** `#3d4551` text on `#eceef1` surface with `#a9aeb1` border for `LOCKED` session badges and `CLOSED` cohorts.
- **Special Group Tag (`status-teal-*`):** `#0f5257` text on `#e3f2f3` surface for `SPECIAL` group indicators and `In basket` tags.
- **Error / Destructive (`status-red-*`):** `#9e1c1c` text on `#fdecec` surface with `#d83933` border for preflight blockers, inline validation errors, `DEACTIVATED` status, and destructive button fills (`#9e1c1c` with `#ffffff` text).

### Dark Mode (`:root[data-theme="dark"]`)
- **True Neutral Charcoal Surfaces:** `canvas` `#0a0a0a`, `rail-surface` `#0f0f0f`, `rail-hover` `#1a1a1a`, `canvas-well` `#111111`, `surface` `#141414`, `surface-muted` `#1f1f1f`, `surface-tint` `#222222`.
- **High-Contrast Ink & Neutral Accent:** `ink-strong` `#ededed`, `ink-body` `#c4c4c4`, `ink-muted` `#8a8a8a`, `primary` `#ededed`, `primary-hover` `#d4d4d4`, `primary-soft` `#262626`, `border-hairline` `rgba(255, 255, 255, 0.09)`, `border-strong` `rgba(255, 255, 255, 0.16)`, `border-control` `#666666`.
- **Semantic Status (Dark):** green `#4ade80` on `#0f2419` (`#256f46`), amber `#f5b95b` on `#261d0f` (`#9a6518`), slate `#a3a3a3` on `#1f1f1f` (`#525252`), teal `#5eead4` on `#102424`, red `#f87171` on `#291314` (`#9e3232`).
- **No-FOUC Initialization:** `web/public/theme-init.js` applies `data-theme` and `<meta name="theme-color">` synchronously before first paint under strict `script-src 'self'` CSP.

### Named Rules
- **The WCAG Grade Contrast Rule.** Never place low-contrast taupe, bright orange, or yellow text on white or warm paper grounds; all text pairs must pass `>= 4.5:1` and control boundaries `>= 3:1`.
- **The True One-Accent Rule.** Use `primary` (`#164e87`) exclusively for interactive actions, active selection, and focus outlines. Do not introduce secondary decorative brand hues; reserve green/amber/red/teal strictly for semantic system states.

## Typography

All font files are self-hosted WOFF2 assets in `web/public/fonts/` (`font-src 'self'` CSP compliant, `font-display: swap`) paired with exact metric-override fallback `@font-face` rules in `web/src/index.css` so initial render achieves `0.000` CLS.

- **UI & Dense Data Font:** `Public Sans` (`400–700`, self-hosted in `web/public/fonts/`—avoids overused default sans-serifs while preserving crisp institutional neutrality) with `Public Sans Fallback` (`Arial`, `size-adjust: 102%`, `ascent-override: 92%`, `descent-override: 22%`).
- **Editorial Reading Display Font:** `Newsreader` (`400–600` variable optical size) reserved strictly for `SessionDetailPage` `h1` session titles and `h2` block headings inside reading sheets, paired with `Newsreader Fallback` (`Georgia`, `size-adjust: 93.88%`, `ascent-override: 78%`, `descent-override: 22%`). GFM body prose remains `Public Sans` for multi-hour technical legibility.
- **Monospace Font:** `JetBrains Mono` (`400`, `500` variable) paired with `JetBrains Mono Fallback` (`Courier New`, `size-adjust: 99.98%`, `ascent-override: 102.02%`, `descent-override: 30%`, `0.00%` measured shift). Declare `font-variant-ligatures: none` on all data identifiers (`subject_code`, `enrollment_number`, `employee_id`, `anchor_id`, filenames, `SHA-256` digests, keyboard shortcut chips `⌘K`, and GFM inline code).
- **Tabular Numerals:** `font-variant-numeric: tabular-nums` is mandatory on all counts, dates, file sizes, pagination totals, elapsed timers, and 24-hour edit countdowns.

### Hierarchy
- **Editorial Session Title (`display`):** `Newsreader`, `500`, `clamp(1.5rem, 1.25rem + 1vw, 1.875rem)`, `1.2` line-height, `-0.025em` tracking (`ink-strong`). Used exclusively on `SessionDetailPage`.
- **Page Headline (`headline`):** `Public Sans`, `600`, `1.5rem` (`24px`), `1.25` line-height, `-0.025em` tracking (`ink-strong`).
- **Section Title (`title`):** `Public Sans`, `600`, `1.125rem` (`18px`) for Launchpad headers, timeline groups, and modal titles; `1rem` (`16px`) for cards and drawer headers.
- **Prose / GFM Text Block (`body`):** `Public Sans`, `400`, `1rem` (`16px`), `1.68` line-height, constrained to `max-w-[65ch]` centered inside reading sheets.
- **UI Controls & Table Cells (`ui`):** `Public Sans`, `400`/`500`, `0.875rem` (`14px`), `1.428` line-height.
- **Labels, Eyebrows & Metadata (`label`):** `Public Sans`, `500`/`600`, `0.75rem` (`12px`), `1.333` line-height (`ink-muted`), `tabular-nums`. Section eyebrows apply `uppercase tracking-[0.08em]`.

### Named Rules
- **The Prose Measure & Zero-CLS Rule.** GFM Text Blocks never stretch across full `1280px` containers; constrain readable prose to `max-w-[65ch]` and pair every self-hosted font with metric-override fallback descriptors.
- **The Tabular & No-Ligature Rule.** Every numeric countdown, file size, and badge counter declares `tabular-nums`, and every monospace identifier declares `font-variant-ligatures: none` so characters never jitter or merge.

## Layout

Built on a unified inverted-L institutional shell over `#f7f6f2` canvas:

- **Left Navigation Rail (`rail-surface`, `#efede7`, `1px` right `border-hairline`):**
  - **Expanded (`224px` / `w-56`):** Default on Launchpad (`/`), `/groups`, `/groups/{slug}`, `/special-groups`, `/subjects`, `/sessions`, `/people`, `/persons/{id}`, `/manage/people`, `/imports`, `/audit-logs`, `/settings`.
  - **Collapsed Icon Rail (`60px`):** Default on dense reading/authoring routes (`/sessions/{slug}`, `/groups/{slug}/subjects/{code}`).
  - **Explicit Toggle Only (No Hover-Expand):** Toggled strictly via the rail toggle button or `[` keyboard shortcut (persisted per user in `localStorage`). Hovering collapsed icons displays an instant floating tooltip (`150ms` initial delay, `0ms` across adjacent items)—never expanding rail width or shifting workspace layout.
  - **Active Item Styling:** Crisp `#ffffff` pill (`rounded-sm` / `6px`) with `1px` `border-hairline`, `shadow-control`, `ink-strong` text, and `primary` icon tint—no thick left accent stripe.
  - **Mobile (`< 768px`):** Fixed 5-slot bottom quick-bar (Home, primary cohort/sessions route, People, Search, and Menu trigger opening the full `<dialog>` drawer) with safe-area bottom padding.
- **Sticky Top Header Bar (`56px` / `h-14`, `#f7f6f2/90` with subtle blur, `1px` bottom `border-hairline`):**
  - **Left:** Rail toggle trigger + canonical breadcrumb trail (`Home / Academic Groups / Group`).
  - **Center (Desktop):** First-class `⌘K` Command Palette pill (`max-w-sm`, `rounded-full`, `#ffffff` surface with `border-hairline` and `⌘K` `kbd` chip) opening a keyboard-driven navigation & action `<dialog>` strictly respecting `active_role` and "No Peeping".
  - **Right:** `active_role` badge, `Switch role` dropdown (`Shift+R` shortcut, only when `person.roles.length > 1`), and user menu (`Settings`, `Sign out`).
- **Main Content Container:** `max-w-7xl` (`1280px`) centered with `p-4 md:p-6` padding and `space-y-6` rhythm.
- **Launchpad (`/`):** Asymmetric 12-column grid (`8` cols primary: Live/Editable priority inset card + Date-Badged Recent Sessions timeline; `4` cols secondary: compact role-scoped Workspace directory + active cohort counts).
- **2-Column Split Workspace (`/groups`):** Virtualized `@tanstack/react-table` (`flex-1 min-w-0`) with `Compact (36px)` | `Comfortable (44px)` density toggle alongside sticky `340px` right `SelectionBasket` (`lg:w-[340px] sticky top-20`).
- **Session Workspace (`/sessions/{slug}`):** Sticky sub-navigation bar (`Notes | Materials | Groups` + live state/action dock) above a wide `#ffffff` reading sheet (`rounded-lg`, `p-6 md:p-10`) framing the `max-w-[65ch]` GFM timeline and flat `MaterialSection` accordions.

## Elevation & Depth

`elearn` pairs flat hairline-and-tone resting containers with subtle optical micro-elevation on interactive controls, giving buttons, active tabs, and floating overlays crisp physical affordance without card-shadow noise or glassmorphism. Full shadow and motion tokens are stored in `web/src/index.css` and `.impeccable/design.json`.

### Shadow Vocabulary
- **Resting Containers:** `none` — cards, tables, and reading sheets sit cleanly on `#f7f6f2` or `#efede7` bounded by `1px solid var(--color-border-hairline)`.
- **Interactive Control (`shadow-control`):** `0 1px 2px rgba(26, 28, 30, 0.05), inset 0 1px 0 rgba(255, 255, 255, 0.85)` — applied to secondary buttons, active segmented pills, active rail items, and toggle controls.
- **Primary Action (`shadow-primary`):** `0 1px 2px rgba(15, 58, 102, 0.22), inset 0 1px 0 rgba(255, 255, 255, 0.16)` — applied to primary and destructive buttons alongside a tactile `active:scale-[0.97]` (`160ms var(--ease-out)`) press transform.
- **Floating Overlay (`shadow-popover`):** `0 8px 24px -4px rgba(26, 28, 30, 0.12), 0 2px 6px -1px rgba(26, 28, 30, 0.06)` — applied strictly to dropdown menus (`TopBar`, `All tiers` filter popover), combobox listboxes, `⌘K` Command Palette, `<dialog>` modals, slide-over drawers, and sticky mobile bars.

### Motion & Perceived Latency
- **GPU-Only Micro-Motion & Custom Curves:** Animate strictly `transform` and `opacity` using `--ease-out: cubic-bezier(0.23, 1, 0.32, 1)` (entrances/press feedback, `150ms–200ms`), `--ease-in-out: cubic-bezier(0.77, 0, 0.175, 1)` (in-place state morphs), and `--ease-drawer: cubic-bezier(0.32, 0.72, 0, 1)` (slide-over sheets, `250ms`). Never use `ease-in` or `scale(0)` on UI, and never animate `width`, `height`, `top`, `left`, or `box-shadow` (use CSS Grid `grid-template-rows: 0fr -> 1fr` for accordions).
- **Zero-Animation High-Frequency & Keyboard Actions:** Keyboard chords (`G H`, `G G`, `G S`, `G P`), Command Palette (`⌘K`) navigation, sidebar rail width toggles (`[`), and persistent `LIVE` dots do not animate—keeping 100+/day actions instantaneous and zero-jitter.
- **Delayed Skeleton Threshold (`150ms`):** Suppress loading skeletons until pending fetches exceed `150ms` so cached or prefetched transitions never flicker.

### Named Rules
- **The Tonal Nesting Rule.** Separate nested contexts (e.g., an active `LIVE` session callout inside the Launchpad card, or a section header inside a `MaterialSectionAccordion`) using `#efede7` / `#f2f0ea` surface tone shifts rather than stacked `1px` card borders.

## Shapes

Concentric radius progression (`outer - padding = inner`) ensures nested controls and badges sit harmoniously inside containers:

- **Reading Sheets (`/sessions/{slug}` prose & materials container):** `14px` (`--radius-lg`, `rounded-lg`).
- **Cards, Panels, Tables, Slide-Over Drawers, Modals:** `10px` (`--radius-md`, `rounded-md`).
- **Buttons, Inputs, Comboboxes, Active Rail Items, Drop Zones:** `6px` (`--radius-sm`, `rounded-sm`).
- **Filter Chips, Segmented Tabs, `⌘K` Trigger:** Pill `9999px` (`--radius-pill`, `rounded-full`).
- **Status Badges, Code Pills, Date Squares, `kbd` Chips, Skeleton Bars:** `4px` (`--radius-xs`, `rounded-xs`) with `1px` semantic or hairline border.
- **Focus Ring:** `:focus-visible` `2px solid #164e87` with `2px` offset (`motion-reduce:animate-none` disables `LIVE` pulse).

## Components

### Command Palette (`⌘K`) & Chord Navigation
- Native `<dialog>` invoked via `⌘K` / `Ctrl+K` or `TopBar` pill, supporting fuzzy jump to Academic Groups, Special Groups, Subjects, Teaching Sessions, People, and role switching (`Shift+R`), strictly scoped to `active_role` and "No Peeping" boundaries.
- Global chord shortcuts (`G H` Home, `G G` Academic Groups, `G S` Sessions, `G P` People, `[` toggle rail) disabled automatically while focus is inside text inputs or editors.

### Date-Badged Session Timeline
- Used on `HomePage`, `SessionsPage`, `GroupDetailPage`, and `GroupSubjectPage`.
- Pairs a compact square date badge (`MMM` / `DD`, `tabular-nums`, `#efede7` well) connected by a `1px` vertical hairline spine to the session title, semantic `SessionStatusBadge` (`LIVE` / `ENDED` / `LOCKED`), monospace `subject_code`, instructor, and participating group chips.
- Every row prefetches the session route chunk and query payload on `onPointerEnter` / `onFocus`.

### Sticky Session Sub-Nav, Reading Sheet & Isolated `<CountdownClock/>` (`SessionDetailPage`)
- Sticky top strip (`top-14`) exposes section jump pills (`Session notes`, `Materials`, `Groups`) with counts, plus immediate access to `End session` (`LIVE`) or the live `tabular-nums` edit deadline (`ENDED`).
- Live 1-second timers (`ENDED` 24-hour edit countdowns and `LIVE` elapsed durations) live strictly inside a standalone leaf `<CountdownClock/>` component so ticks never re-render parent GFM trees.
- When `text_blocks.length >= 3`, a collapsible `"In this session"` index pill enables direct heading jumps without scrolling.
- In authoring mode (`canEdit`), block controls stay tucked in a quiet hover/focus gutter (`Alt+ArrowUp` / `Alt+ArrowDown` keyboard reorder, `⌘E` write/preview toggle) paired with a calm `sessionStorage`-backed draft status (`Saved` / `Unsaved` / `Saving...`), `⌘S` explicit `PATCH`, and `beforeunload` guard.

### Slide-Over Inspector Drawer (`<dialog>` / Sheet)
- Non-destructive `480px–640px` right-aligned overlay (`shadow-popover`, `Escape` dismissal, focus return) used in two contexts:
  - **Material Preview (`MaterialSectionAccordion`):** Inline preview of File Objects (PDF via lazy `pdfjs-dist` `<canvas>`, sanitized Markdown/code, images) with verified `SHA-256` metadata, direct download button, and `J`/`K` previous/next stepping.
  - **Audit Inspection (`AuditLogsPage`):** Structured `AuditLogEntry` inspection (`metadata`, `request_id`, actor, target, outcome) without leaving the filtered audit table.

### Progressive Hierarchy Filter Bar (`PrefixFilterBar`)
- Displays Search (deferred via `useDeferredValue`) + Lifecycle segmented pills (`All` | `Open` | `Not started` | `Closed`) + the top 2–3 `academic_hierarchy_levels` comboboxes inline.
- When an institution configures `>= 4` levels, remaining tiers live inside an `All tiers (N)` popover/dialog with active count badge, `Clear filters`, and `Escape` dismissal—keeping the `GroupsPage` table above the fold.

### Virtualized Cohort Table, Selection Basket (`SelectionBasket`) & `SummaryGateModal`
- `@tanstack/react-table` paired with `@tanstack/react-virtual` (keeping DOM node count `< 800`), horizontal scroll-fade edges, sticky column headers, and a `Compact (36px)` | `Comfortable (44px)` row density toggle.
- Leading selection checkboxes support `Shift+Click` range selection backed by an `O(1)` `Set<string>` store so toggling a row re-renders only that row and the basket badge.
- Persistent `340px` right rail (mobile bottom summary bar + `<dialog>` sheet `< 1024px`) stages explicit `academic_group_ids` across prefix queries alongside `Add all matching`.
- `SummaryGateModal` always previews exact blast radius via an `AlertBanner` before executing `Map subjects`, `Assign guest instructors`, or `Close terms`.

### Flat `MaterialSectionAccordion` & Worker-Backed `PreflightUploader`
- `1px`-bordered collapsible section container (`#f2f0ea` header strip, `#ffffff` body, `content-visibility: auto` on offscreen rows) displaying normalized folder name, `N files` (`tabular-nums`), A–Z sorted flat rows, `SHA-256` verified badge, slide-over preview trigger, and unlocked file actions.
- `PreflightUploader` states limits upfront (`Max 200 MB per file. Folders up to 2 levels. No .zip or archive files.`) and executes directory depth checks, archive rejection, and chunked streaming `SHA-256` hashing inside a dedicated Web Worker (`100ms` throttled progress posts) so main-thread scrolling stays `> 55fps`.

## Do's and Don'ts

### Do:
- **Do** consume `@theme` semantic tokens (`bg-canvas`, `bg-rail-surface`, `bg-canvas-well`, `bg-surface`, `text-ink-muted`, `border-border-hairline`) mapped 1:1 in `web/src/index.css`.
- **Do** use self-hosted `Public Sans` (UI & prose), `Newsreader` (`SessionDetailPage` reading headings only), and `JetBrains Mono` (identifiers & code) with metric-override fallback `@font-face` declarations.
- **Do** apply `tabular-nums` to every countdown, date, file size, and record count, and `font-variant-ligatures: none` to monospace identifiers.
- **Do** preserve `GLOSSARY.md` terms strictly (`Person`, `Active Role`, `Academic Group`, `Special Group`, `Subject`, `Teaching Session`, `Material Section`, `File Object`, `Audit Log`).
- **Do** isolate ticking intervals in leaf components, offload `SHA-256` preflighting to a Web Worker, and virtualize tables/lists exceeding 50 rows.
- **Do** support `Escape` dismissal, keyboard focus return, and `prefers-reduced-motion: reduce` on every modal, popover, drawer, and `LIVE` indicator.

### Don't:
- **Don't** put raw hex/rgb/oklch literals or arbitrary `bg-[#...]` / `text-[#...]` / `text-[<px>]` classes in `.tsx`/`.jsx` files.
- **Don't** switch to overused default sans-serifs or generic system sans defaults.
- **Don't** add thick one-sided left accent stripes (`side-stripe` borders) to active navigation items or cards.
- **Don't** auto-expand the left navigation rail on pointer hover—always require an explicit click or `[` shortcut.
- **Don't** introduce consumer marketplace clutter: pastel category-tile grids, promo banners, `Featured` ribbons, or multi-pill metadata overload (`> 4` pills per row).
- **Don't** invent security theater copy, `"Visitor Mode"` badges, filler subtitles, or role-exclusive chrome on `/people` / `/persons/{id}`.
- **Don't** nest bordered cards inside bordered cards—use `canvas-well` tonal shifts or `1px` `divide-y` rules.
