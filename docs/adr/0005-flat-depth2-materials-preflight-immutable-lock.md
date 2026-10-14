# ADR-0005: Flat Depth-2 Material Sections, Preflight Validation & 24h Immutable Lock

- **Status:** Accepted
- **Context:** `bugsv1` specs contained a `04 <-> 05` dependency cycle, `legacy-elearning` modeled prohibited nested folders (`material_entry.parent_id`), and `04`/`05` left folder-promotion collisions, size limits, and archive spoofing underspecified.
- **Decision:**
  1. Break the spec cycle: `05` (Storage & Preflight) is independent; `04` (Teaching Sessions & Material Sections) depends on `05`.
  2. Enforce flat 1-level `MaterialSection` containers (`1 Folder = 1 MaterialSection`, zero nested subfolders in DB). Timeline folder drops enforce max client depth `= 2`: single folder `Lectures/` creates `Lectures`; parent folder `Week_3/` with subfolders `Slides/` + `Readings/` promotes `Slides` and `Readings` (creating `Week_3` only if direct root files exist); depth `>= 3` is rejected in preflight.
  3. Preflight Preview Card normalizes names (Unicode NFC + whitespace -> `_`), caps files at `200 MB`, blocks section/filename collisions (`409`/inline error, no silent overwrite), and rejects archives (`.zip`, `.tar`, `.gz`, `.tgz`, `.bz2`, `.xz`, `.7z`, `.rar`) on client and server via `gabriel-vasile/mimetype` magic-byte inspection.
  4. Enforce `LIVE -> ENDED -> LOCKED` (auto-locked 24h after `ended_at`, permanently immutable to all roles incl. `ADMIN`; `LIVE` sessions must be ended before deletion).
- **Alternatives Weighed:**
  - *Recursive folder tree (`parent_id`)*: Explicitly prohibited by domain model; bloats queries and UI traversal.
  - *Auto-renaming collisions (`Notes_2`)*: Masks duplicate uploads; explicit `409` preflight error keeps materials authoritative.
- **Consequences:** Eliminates Zip Slip/Zip Bomb vectors, keeps session timelines predictable, and prevents post-24h audit tampering.
