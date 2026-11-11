---
name: newelearn
description: Institutional academic cohort, teaching session, and flat material archive built on a USWDS-grounded civic Operate design system.
colors:
  primary: "#005ea2"
  primary-hover: "#1a4480"
  primary-soft: "#d9e8f6"
  rail-navy: "#162e51"
  rail-navy-hover: "#1f3f6e"
  canvas: "#f7f8fa"
  surface: "#ffffff"
  surface-muted: "#f0f2f5"
  surface-tint: "#e8f0f8"
  ink-strong: "#1b1b1b"
  ink-body: "#2e343b"
  ink-muted: "#565c65"
  border-hairline: "#dfe1e2"
  border-control: "#71767a"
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
  headline:
    fontFamily: "Public Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.5rem"
    fontWeight: 600
    lineHeight: 1.333
    letterSpacing: "-0.025em"
  title:
    fontFamily: "Public Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.25rem"
    fontWeight: 600
    lineHeight: 1.4
    letterSpacing: "0em"
  body:
    fontFamily: "Public Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1rem"
    fontWeight: 400
    lineHeight: 1.625
    letterSpacing: "0em"
  ui:
    fontFamily: "Public Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 400
    lineHeight: 1.428
    letterSpacing: "0em"
  label:
    fontFamily: "Public Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.75rem"
    fontWeight: 500
    lineHeight: 1.333
    letterSpacing: "0em"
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
    padding: "0 16px"
    height: "40px"
  button-primary-hover:
    backgroundColor: "{colors.primary-hover}"
    textColor: "{colors.surface}"
  button-secondary:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink-strong}"
    typography: "{typography.ui}"
    rounded: "{rounded.sm}"
    padding: "0 16px"
    height: "40px"
  button-destructive:
    backgroundColor: "{colors.status-red-text}"
    textColor: "{colors.surface}"
    typography: "{typography.ui}"
    rounded: "{rounded.sm}"
    padding: "0 16px"
    height: "40px"
  input-field:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink-strong}"
    typography: "{typography.ui}"
    rounded: "{rounded.sm}"
    padding: "0 12px"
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

## Overview

**Creative North Star: "The Civic Academic Ledger"**

`newelearn` is an institutional record system for academic cohorts, teaching session timelines, and immutable course materials. Because every authenticated screen operates in **Operate** mode—students retrieving materials, faculty conducting live sessions, and management staging multi-tier cohort changes—the visual system prioritizes scannability, explicit state, and structural honesty over consumer marketplace decoration.

Grounded in the **U.S. Web Design System (USWDS)**, the shipped interface pairs a committed deep-navy navigation rail (`#162e51`) with a cool paper workspace (`#f7f8fa`) and crisp hairline-ruled white cards (`#ffffff`). Dense administrative tables, searchable tier comboboxes, and a persistent Selection Basket Drawer let staff cross-filter university hierarchies without losing context or risking silent wildcard edits.

**Key Characteristics:**
- **USWDS Civic Authority:** High-contrast blue and cool-gray `@theme` tokens in `web/src/index.css` maintaining WCAG 2.1 AA legibility across text and form boundaries.
- **Flat Hairline Modularity:** Dense, scannable containers separated by `1px` hairline borders instead of resting drop shadows, glassmorphism, or decorative gradients.
- **Plain-Language Precision:** Direct, verb-first labels and factual system states (`Sign in`, `Change password`, `Editable until ...`, `Locked — edits closed on ...`) with zero marketing fluff or negative permission disclaimers.
- **Self-Hosted Determinism:** Self-hosted `Public Sans` WOFF2 assets bundled inside `web/public/fonts/` (`font-display: swap`), zero runtime CSS-in-JS.

## Colors

The palette adapts USWDS's blue and cool-gray grade scales so every surface, form boundary, and semantic badge meets WCAG 2.1 AA contrast (`>= 4.5:1` for text; `>= 3:1` for form control strokes).

### Primary
- **Civic Action Blue (`primary`):** Primary buttons, active navigation items, links, and `:focus-visible` outlines (`#005ea2`).
- **Deep Action Navy (`primary-hover`):** Hover state for primary buttons and active text links (`#1a4480`).
- **Soft Blue Selection (`primary-soft`):** Active combobox option highlight, active role menu item fill, and rail inactive text contrast against `rail-navy` (`#d9e8f6`).
- **Institutional Rail Navy (`rail-navy`):** Committed background for the persistent left navigation rail and mobile `<dialog>` drawer (`#162e51`).
- **Rail Hover Navy (`rail-navy-hover`):** Subtle hover fill and divider stroke inside the dark navigation rail (`#1f3f6e`).

### Neutral
- **Cool Paper Canvas (`canvas`):** Outer workspace background behind cards, tables, and the `/login` centered shell (`#f7f8fa`).
- **Pure Surface (`surface`):** Primary card, table, form, modal, and Selection Basket ground (`#ffffff`).
- **Muted Table Header (`surface-muted`):** Table header wells, collapsed `MaterialSection` accordion backgrounds, segmented filter tracks, and loading skeletons (`#f0f2f5`).
- **Tinted Basket Wash (`surface-tint`):** Active filter chip fill, selected combobox rows, drag-active upload drop zones, and info alert banners (`#e8f0f8`).
- **Strong Ink (`ink-strong`):** Page titles, card headings, table primary cells, and form labels (`#1b1b1b`).
- **Body Ink (`ink-body`):** Standard prose, GFM Text Block content, and secondary table cells (`#2e343b`).
- **Muted Ink (`ink-muted`):** Secondary metadata, timestamps, breadcrumbs, helper text, and input placeholders (`#565c65`).
- **Hairline Border (`border-hairline`):** Card outlines, table row dividers, and container separators (`#dfe1e2`).
- **Control Stroke (`border-control`):** Visible resting border for inputs, comboboxes, secondary buttons, and segmented filter borders (`#71767a`).

### Semantic Status
- **Live / Open / Verified (`status-green-*`):** `#005a32` text on `#e6f4ea` surface with `#2e8540` border/dot for `LIVE` sessions, `OPEN`/`ACTIVE` badges, `SHA-256` verified badges, and success alerts.
- **Ended <24h / Warning (`status-amber-*`):** `#7a4100` text on `#fff4e5` surface with `#b45309` border for `ENDED` session badges, 24-hour edit countdowns, `NOT_STARTED` cohorts, and `409 SESSION_ALREADY_ACTIVE` takeover prompts.
- **Locked / Immutable (`status-slate-*`):** `#3d4551` text on `#eceef1` surface with `#a9aeb1` border for `LOCKED` session badges and `CLOSED` cohorts.
- **Special Group Tag (`status-teal-*`):** `#0f5257` text on `#e3f2f3` surface for `SPECIAL` group indicators.
- **Error / Destructive (`status-red-*`):** `#9e1c1c` text on `#fdecec` surface with `#d83933` border for preflight blockers, inline form errors, `DEACTIVATED` status, and destructive button fills (`#9e1c1c` with `#ffffff` text).

### Named Rules
**The USWDS Grade Contrast Rule.** Never place low-contrast gray, saturated orange, or bright yellow text on white or pastel surfaces; every text-to-background pair must maintain `>= 4.5:1` contrast.
**The One-Accent Rule.** Use `primary` (`#005ea2`) strictly for interactive actions, active selection, and focus rings—never for decorative bars, multi-hue pastel category tiles, or gradient button glows.

## Typography

**Body & UI Font:** `Public Sans` (`400`, `500`, `600`, `700`), self-hosted WOFF2 in `web/public/fonts/` with `ui-sans-serif, system-ui, sans-serif` fallback (`font-display: swap`).
**Monospace Font:** System monospace (`ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace`) used exclusively for `subject_code`, `enrollment_number`, `employee_id`, `anchor_id`, filenames, SHA-256 digests, and inline GFM code blocks.

**Character:** One disciplined institutional sans-serif carries every heading, form label, button, and table with tabular numerals (`tabular-nums`) enabled across counts, dates, file sizes, and countdown timers.

### Hierarchy
- **Page Headline (`headline`):** `600`, `1.5rem` (`24px`, `text-2xl`), `1.333` line-height, `-0.025em` tracking (`ink-strong`). Concise page titles without decorative subtitles.
- **Section Title (`title`):** `600`, `1.25rem` (`20px`, `text-xl`) for major timeline sections (`Session notes`, `Materials`), `1.125rem` (`18px`, `text-lg`) for Launchpad sections and modal headers, and `1rem` (`16px`, `text-base`) for card and drawer titles (`ink-strong`).
- **Prose / GFM Text Block (`body`):** `400`, `1rem` (`16px`, `text-base`), `1.625` line-height (`leading-relaxed`), constrained to `70ch` max line length (`max-w-[70ch]`).
- **UI Controls & Table Cells (`ui`):** `400`/`500`, `0.875rem` (`14px`, `text-sm`), `1.428` line-height for form controls, nav items, and data tables.
- **Labels & Metadata (`label`):** `500`/`600`, `0.75rem` (`12px`, `text-xs`), `1.333` line-height (`ink-muted`), with `tabular-nums` on timestamps and counts.

### Named Rules
**The Single-Family Operate Rule.** Never introduce a display serif or secondary sans face; hierarchy comes strictly from weight, size, spacing, and tabular mono identifiers.
**The Prose Measure Rule.** Long-form GFM Text Blocks never span full 1280px desktop width; constrain readable prose containers to `max-w-[70ch]`.

## Layout

Built on a structured **2-zone institutional shell** over `#f7f8fa` canvas:
- **Left Navigation Rail (`rail-navy`, `#162e51`):**
  - **Expanded (`232px` / `w-58`):** Default on Launchpad (`/`), `/groups`, `/groups/{slug}`, `/special-groups`, `/subjects`, `/sessions`, `/people`, `/persons/{id}`, `/manage/people`, `/settings`. (Phase 2 `/imports` and `/audit-logs` routes are not yet shipped.)
  - **Collapsed Icon Rail (`64px` / `w-16`):** Automatically defaulted on dense authoring/inspection routes (`/sessions/{slug}`, `/groups/{slug}/subjects/{code}`), toggleable via header rail button with `title` and `sr-only` accessible labels.
  - **Mobile (`< 768px`):** Collapses into a native `<dialog>` slide-over drawer (`max-w-[80vw]`) triggered from the top bar menu button.
- **Sticky Top Header Bar (`56px` / `h-14`, `#ffffff`, `1px` bottom border `#dfe1e2`):**
  - **Left:** Mobile drawer button (`< 768px`) and canonical breadcrumb trail (`Home / Academic Groups / Group`).
  - **Right:** Active role badge (`person.active_role`), optional `Switch role` dropdown menu (rendered only when `person.roles.length > 1`), and user menu (`Settings`, `Sign out`). Route search inputs live inside each page's filter bar rather than the global top bar.
- **Main Content Container:** `max-w-7xl` (`1280px`) centered with `16px` mobile / `24px` desktop (`p-4 md:p-6`) padding and `24px` (`space-y-6`) vertical section rhythm.
- **2-Column Split Workspace (`/groups`):**
  - On `/groups` (`MANAGEMENT`/`ADMIN`), results occupy `flex-1 min-w-0` alongside a sticky `340px` right **Selection Basket** (`lg:w-[340px] sticky top-20`), collapsing to a fixed bottom summary bar and modal `<dialog>` below `1024px`.

## Elevation & Depth

`newelearn` uses a **flat hairline-first hierarchy**. Cards, tables, accordions, and navigation panels sit directly on the `#f7f8fa` canvas bounded by `1px solid #dfe1e2`—no ambient card shadows, no blurred glass panels, and no nested cards inside cards.

### Shadow Vocabulary
- **Floating Overlay (`shadow-popover`):** `0 4px 16px rgba(27, 27, 27, 0.12)` — applied strictly to dropdown menus (`TopBar`), combobox listboxes (`Combobox`), `<dialog>` modals, and the mobile sticky bottom basket bar (`SelectionBasket`).

### Named Rules
**The Flat-By-Default Rule.** Resting surfaces never carry `box-shadow`; state changes communicate through crisp border shifts (`#dfe1e2` to `#005ea2`), subtle background tints (`#e8f0f8` or `#f0f2f5`), and `150ms` color transitions.
**The No-Nested-Card Rule.** Do not wrap cards inside bordered cards; inside a white card, separate subsections with `1px` horizontal dividers (`divide-y divide-border-hairline`) or `#f0f2f5` header strips.

## Shapes

Sharp, predictable architectural corners replace rounded-pill clutter:
- **Cards, Panels, Tables, Drawers, Modals:** Gently rounded `8px` (`--radius-md`, `rounded-md`).
- **Buttons, Inputs, Comboboxes, Segmented Controls, Drop Zones:** Crisp `6px` (`--radius-sm`, `rounded-sm`) matching USWDS control geometry.
- **Status Badges, Filter Chips, Code Pills, Skeleton Bars:** Compact `4px` (`--radius-xs`, `rounded-xs`) with `1px` semantic or hairline border.
- **Circular Indicators (`9999px`):** Reserved exclusively for the `8px`/`10px` pulsing `LIVE` status dot (`rounded-pill`).
- **Focus Ring:** `:focus-visible` `2px solid #005ea2` (`outline-primary`, or `outline-surface` on dark rail) with `2px` offset on every interactive control (`motion-reduce:animate-none` disables pulse animations under `prefers-reduced-motion: reduce`).

## Components

### Buttons
- **Shape:** `6px` radius (`40px` height `h-10` for primary form/header actions; `36px` `h-9` and `32px` `h-8` for compact bar/row actions).
- **Primary:** Solid `#005ea2` fill, `#ffffff` text, `font-medium` (`14px`), hover `#1a4480`.
- **Secondary / Outline:** `#ffffff` fill, `1px solid #71767a` border, `#1b1b1b` text, hover `#f0f2f5` fill.
- **Destructive:** `#9e1c1c` fill (`#ffffff` text) for confirmed destructive actions (`Delete session`, `Deactivate`, `Remove`), or `#ffffff` fill with `#d83933` border and `#9e1c1c` text (`hover:bg-status-red-soft`) for compact inline row delete triggers.

### Combobox & Select Controls (`Combobox`)
- **Rule:** Standard `<select>` is used for small fixed lists (lifecycle filter, role selection), while `Combobox` (`role="combobox"` input + listbox dropdown with arrow/Enter/Escape navigation and clear button) serves dynamic `academic_hierarchy_levels` tiers, Subject pickers, and group selectors.
- **Labels & Errors:** Persistent visible `<label>` above every control, helper text underneath, and inline `#9e1c1c` error copy linked via `aria-describedby`.

### Alerts & Summary Modals (`AlertBanner`, `SummaryGateModal`)
- **Alert Banner:** Left `4px` solid semantic accent bar (`#005ea2`, `#2e8540`, `#b45309`, or `#d83933`) on soft semantic fill (`#e8f0f8`, `#e6f4ea`, `#fff4e5`, `#fdecec`) with Lucide icon, plain-language message, and optional inline actions. Note: on `/sessions/{slug}`, `LOCKED` banners render with the `info` (`#005ea2` / `#e8f0f8`) variant paired with the slate `LOCKED` badge.
- **Summary Gate Modal (`SummaryGateModal`):** Native `<dialog>` modal used inside the Selection Basket for `Close terms`, `Map subjects`, and `Assign guest instructors`, displaying an `AlertBanner` blast-radius preview before execution.

### Selection Basket (`SelectionBasket`)
- Persistent multi-query manifest (`340px` desktop sticky rail / fixed bottom summary bar + `<dialog>` sheet below `1024px`) holding explicitly staged `academic_group_id`s across prefix queries. Each item shows group label, lifecycle badge, monospace `anchor_id`, and `×` remove button; matching rows in the main list display an `In basket` indicator.

### Flat `MaterialSectionAccordion` & `PreflightUploader`
- Expandable `1px`-bordered section container (`#f0f2f5` background when collapsed, `#ffffff` with `#f0f2f5` header strip when open) displaying normalized folder name, `N files` count (`tabular-nums`), A–Z sorted flat rows, `SHA-256` verified badge, `Download`, and unlocked `Rename` / `Add files` / `Replace` / `Move` / `Delete` actions.
- **Preflight Drop Zone:** States limits upfront (`Max 200 MB per file. Folders up to 2 levels. No .zip or archive files.`). Dropping folders renders an immediate Preflight Preview listing promoted sections, normalized names, and inline red error rows for depth/archive/size violations before any presign request.

### Data Tables (`@tanstack/react-table`)
- `#f0f2f5` header row, `1px solid #dfe1e2` row dividers, `14px` cells (`tabular-nums` on counts/dates, `font-mono` on IDs/codes), horizontal scroll wrapper (`overflow-x-auto`), and explicit empty/zero-result states.

## Do's and Don'ts

### Do:
- **Do** consume semantic tokens (`bg-surface`, `text-ink-muted`, `border-border-hairline`) mapped 1:1 from `@theme` in `web/src/index.css`.
- **Do** keep `1px` hairline borders and generous tabular alignment across all administrative lists, prefix results, and tables.
- **Do** show explicit loading skeletons, zero-result recovery actions (e.g., `Clear filters`), and upfront upload/password constraints before submission.
- **Do** use verb-first, object-specific button labels (`Start session`, `End session`, `Delete session`, `Map subjects`).
- **Do** run `impeccable detect --json --changed` and `just check` after every UI change before closing work.

### Don't:
- **Don't** put raw hex/rgb/oklch values or arbitrary `bg-[#...]`, `text-[#...]`, or `text-[<px>]` classes in `.tsx`/`.jsx` files.
- **Don't** revive consumer marketplace patterns: rainbow pastel icon-tile grids, gradient glow CTAs, marketing hero banners, tilted login promo cards, or blurred glass sidebars.
- **Don't** invent security theater copy (`"secure system"`, `"institutional password"`, `"no impersonation"`), `"Visitor Mode"` badges, or filler subtitles under headings.
- **Don't** nest cards inside cards, use `transition: all`, animate layout properties (`width`, `height`, `top`, `left`), or rely on color alone for status.
- **Don't** use generic `Submit`, `Proceed`, `OK`, or `Click here` labels.
