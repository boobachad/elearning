# Technical Context & Pinned Tooling

Pinned runtime versions, library idioms, and operational guardrails for `elearn/`.

---

## 1. Pinned Stack & Versions
- **Backend**: Go `1.26` (`go.mod` aligned with `Dockerfile` builder image—no `1.24` mismatch).
  - HTTP Router & Contract: `github.com/go-chi/chi/v5`, `github.com/oapi-codegen/oapi-codegen/v2`.
  - Database & Migrations: PostgreSQL `17`, `github.com/jackc/pgx/v5` (`pgxpool`), `sqlc`, `github.com/pressly/goose/v3` (`Provider` + `lock.NewPostgresSessionLocker`, `go:embed migrations/*.sql` inside `cmd/server` so container deploys never lose SQL files; atomic transactional DDL with context-aware rollback).
  - Storage: `github.com/minio/minio-go/v7` (S3-compatible endpoint via env; local dev via SeaweedFS in `compose.yml`).
  - Auth, Crypto & Files: `google.golang.org/api/idtoken`, `golang.org/x/crypto/argon2` (`m=19 MiB, t=2, p=1` OWASP minimum), `github.com/gabriel-vasile/mimetype` (magic-byte archive rejection), `github.com/xuri/excelize/v2` (`.xlsx` bounded spreadsheet parsing & template generation).
  - Testing: `github.com/peterldowns/pgtestdb` + `github.com/testcontainers/testcontainers-go` (real Postgres template cloning; zero SQLite).
- **Frontend**: `bun` package manager/runner, Vite + React `19.2`, TypeScript `5.9` (strict across 100% of `src/` + `e2e/`), Tailwind CSS v4 (`@tailwindcss/vite`), self-hosted `Public Sans` WOFF2 in `web/public/fonts/` (passes strict `font-src 'self'` CSP offline), `@tanstack/react-query` v5, `openapi-typescript` + `openapi-fetch`, `pdfjs-dist` (`<canvas>` PDF preview), `rehype-sanitize` + `remark-gfm`, Vitest + Playwright, Biome (`@biomejs/biome` pinned cleanly to match linter config, zero `src/components/ui` blind exclusions).

---

## 2. Config, Env & Security Guardrails
- **Fail-Fast Boot**: Strict env/YAML parsing (`godotenv` + typed validator; ban naive inline `#` quote stripping); process MUST exit non-zero on missing required secrets (`GOOGLE_CLIENT_ID`, `S3_*`, `DATABASE_URL`) or failed migrations.
- **No Test TTL Traps**: Separate test overrides from runtime config; production/dev session timeouts (`14d` idle, `30d` hard cap) live in explicit validated config.
- **CSRF & Headers**: Constant-time CSRF double-submit check for cookie-mutating routes with **exact-path** exemptions only (`POST /api/v1/auth/login`, `POST /api/v1/auth/google`), CSP enabled, HSTS only over HTTPS/TLS (zero `X-XSS-Protection`).
- **Logging**: Standard library `slog` with query-string / token / password redaction.

---

## 3. Quality Gate (`just check`)
Every ticket must pass `just check` fresh after the final edit:
1. `sqlc generate` / `oapi-codegen` / `openapi-typescript` verified via **read-only `git diff --exit-code`** (zero in-place drift checks).
2. `go vet ./...`, `golangci-lint` (with `depguard` boundary rules), `go test -race -count=1 ./...` against real Postgres (`pgtestdb`, zero `SKIP_INTEGRATION_TESTS`, full `chi` middleware chain active on HTTP tests).
3. `bunx biome check .` (100% workspace coverage), `bunx tsc --noEmit`, `vitest run`, `vite build`.
4. Networked CI adds `govulncheck`, `bun audit`, `actionlint`, `codeql.yml`, and Playwright E2E against real Go binary + Postgres + SeaweedFS.
