# ADR-0006: Real-Postgres `pgtestdb` Parity & Full-Middleware Test Gate

- **Status:** Accepted
- **Context:** `bugsv1/` shipped `SKIP_INTEGRATION_TESTS=true` (skipping `7/9` `cmd/server` tests), tested PostgreSQL schemas against SQLite `:memory:` `AutoMigrate`, bypassed `CSRFProtection`/`ErrorHandler` via `gin.CreateTestContext`, and masked `tsc`/`biome` errors across exclusions.
- **Decision:** Ban SQLite test fakes, `SKIP_INTEGRATION_TESTS` flags, pass-through transaction/auth mocks, and bare handler context calls. Run all backend DB and HTTP tests against real PostgreSQL `17` using `testcontainers-go` + `peterldowns/pgtestdb` (migrating once into a golden template DB and cloning isolated per-test DBs in ~10–50ms for parallel `t.Parallel()`), hitting the full compiled `chi/v5` middleware chain (CSRF, auth, RBAC, error masking).
- **Alternatives Weighed:**
  - *SQLite `:memory:`*: Cannot test `btree_gist`, `tstzrange`, `lower()` functional partial indexes, `pgconn.PgError` codes, or real `golang-migrate` SQL files.
  - *Shared DB + `TRUNCATE`*: Breaks `t.Parallel()` isolation and hides sequence/lock behavior.
- **Consequences:** `just check` requires Docker (or local Postgres) and exercises true production constraints, migrations, and middleware in seconds with zero false-green skips.
