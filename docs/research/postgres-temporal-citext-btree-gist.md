# Research Dossier: PostgreSQL Temporal Intervals, `citext` vs `TEXT+lower()` & `btree_gist`

Synthesized from PostgreSQL documentation and verified technical references during `/songbird-grill`.

---

## 1. `citext` + `btree_gist` Incompatibility
- **Finding:** `EXCLUDE USING gist (col WITH =, period WITH &&)` fails on `citext` columns with `ERROR: operator =(citext,citext) is not a member of operator family "gist_text_ops"`.
- **Recommendation:** Use standard `TEXT` with `lower(col)` functional unique indexes (e.g., `CREATE UNIQUE INDEX uq_persons_email_active ON persons (lower(email)) WHERE deleted_at IS NULL;`, `UNIQUE (lower(subject_code))`) instead of `citext`.

## 2. `'empty'` Range Bypass Trap in `EXCLUDE USING gist`
- **Finding:** In PostgreSQL, if `started_at == ended_at`, `tstzrange(started_at, ended_at, '[)')` evaluates to `'empty'`. Because `'empty' && 'empty'` evaluates to `FALSE`, equal-timestamp intervals silently bypass `EXCLUDE USING gist` overlap protection.
- **Required Guardrail:** Pair `EXCLUDE USING gist` with a strict inequality check:
  ```sql
  CHECK (ended_at IS NULL OR ended_at > started_at)
  ```
- **Half-Open Adjacency (`[)`):** Consecutive semesters `[t1, t2)` and `[t2, NULL)` do NOT overlap under `&&`, allowing exact instant handoffs (`Progression`).

## 3. `DATE` vs `TIMESTAMPTZ` Split
- Use `DATE` (`effective_from DATE NOT NULL`, `effective_to DATE NULL`, `CHECK (effective_to IS NULL OR effective_to >= effective_from)`) for `academic_groups` & `special_groups` calendar lifecycles (avoids timezone midnight shifts).
- Use `TIMESTAMPTZ` (`started_at`, `ended_at`) for `academic_group_memberships` and `special_group_memberships` so same-day progressions (`S3` morning -> `S4` afternoon) and `session.created_at < COALESCE(ended_at, 'infinity')` tenure queries resolve accurately.

## 4. Configurable Hierarchy Tiers: Dual `JSONB` (`tiers` / `tiers_lower`) vs `ltree` & EAV
- **`ltree` Limitation:** PostgreSQL `ltree` labels permit only `[A-Za-z0-9_]` and reject hyphens, periods, and spaces (`2023-2027`, `B.Tech`, `AI & ML`).
- **EAV Join Penalty:** Splitting N dynamic tiers into an EAV table forces N self-joins per multi-tier prefix query.
- **`jsonb_path_ops` Case-Sensitivity Rule:** `CREATE INDEX ... USING gin (col jsonb_path_ops)` accelerates `@>` containment queries across arbitrary keys (`{"college": "lit", "batch": "2023-2027", "semester": "s3", "specialization": null}`), but is strictly **case-sensitive** and ignores `LOWER(...)`.
- **Adopted Pattern:** Store original casing in `tiers JSONB` and write-time lowercased/trimmed values in `tiers_lower JSONB` (explicit `null` for omitted optional tiers) indexed with `GIN (tiers_lower jsonb_path_ops)`, paired with a deterministic `position`-ordered `canonical_key TEXT UNIQUE` for composite cohort uniqueness and `ON CONFLICT` idempotency, plus `gin_trgm_ops` for `ILIKE` search.

## 5. Fast Real-Postgres Test Isolation
- Use `testcontainers-go` (1 container per test binary) + `peterldowns/pgtestdb` (`CREATE DATABASE ... TEMPLATE`) so migrations run once and isolated per-test DBs clone in ~10–50ms with `t.Parallel()`.
