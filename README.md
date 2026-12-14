# elearn

Single-binary institutional teaching-record executor built with Go, PostgreSQL 17+, portable S3 object storage, and an embedded React 19 SPA.

## Overview

`elearn` manages institutional cohorts, academic hierarchies, teaching sessions, and session materials without bloat:

- **Single binary deployment:** Go (`chi/v5`, `pgx/v5`, `sqlc`, `oapi-codegen/v2`) serving the API and embedded Vite + React 19 + Tailwind CSS v4 frontend (`go:embed`).
- **Configurable academic hierarchy & temporal tenure:** Dynamic multi-tier cohorts (`Academic Group`s), intra-cohort `sub-batches`, cross-cohort `Special Group`s, and PostgreSQL `btree_gist` exclusion constraints preventing overlapping active placements.
- **Role-isolated sessions & materials:** Strict single `active_role` authorization (`ADMIN`, `MANAGEMENT`, `FACULTY`, `GUEST_INSTRUCTOR`, `STUDENT`), retrospective teaching sessions (`LIVE` → `ENDED` → 24h `LOCKED`), GFM text blocks, client-preflighted direct-to-S3 file uploads (`minio-go/v7`), and self-hosted `pdfjs-dist` `<canvas>` PDF preview under strict `font-src 'self'` CSP.
- **Bulk operations & spreadsheets:** Transactional `.csv` and `.xlsx` bulk imports, Summary Box confirmation gates, and append-only PostgreSQL `audit_logs`.

See [`PRODUCT.md`](PRODUCT.md), [`openapi.yaml`](openapi.yaml), and [`docs/`](docs/) (`DESIGN.md`, `GLOSSARY.md`, `SYSTEM_PATTERNS.md`, `TECH_CONTEXT.md`, `adr/`) for architecture and specification details.

## Prerequisites

- **Go** `1.26+`
- **Bun** `1.4+`
- **Docker** (with Compose v2 for local PostgreSQL 17 + S3 and `testcontainers-go` integration tests)
- **just** (optional task runner; raw commands are listed below)

## Quickstart (Local Development)

1. Configure environment variables:

   ```bash
   cp .env.example .env
   ```

   Set `GOOGLE_CLIENT_ID` (and customize `BOOTSTRAP_ADMIN_PASSWORD` if desired).

2. Start PostgreSQL 17 and S3-compatible storage:

   ```bash
   just dev-deps
   # or: docker compose up -d --wait
   ```

3. Seed demo institutional data (idempotent) or bootstrap an admin account:

   ```bash
   just seed
   # or: go run ./cmd/seed
   ```

4. Build the frontend and run the server:

   ```bash
   just build
   ./bin/server
   ```

   For frontend hot reload during development, run `bun run --cwd web dev` alongside `go run ./cmd/server`.

## Verification & Quality Gates

Run the full parity, lint, typecheck, build, and real PostgreSQL 17 / S3 integration test suite:

```bash
just check
```

Equivalent raw commands:

```bash
bun install --frozen-lockfile --cwd web
bun run --cwd web openapi:check
bun run --cwd web lint
bun run --cwd web typecheck
bun run --cwd web test -- --maxWorkers=4
bun run --cwd web build
go tool sqlc diff
tmp_oapi=$(mktemp) && trap 'rm -f "$tmp_oapi"' EXIT && go tool oapi-codegen -config internal/api/oapi-codegen.yaml -o "$tmp_oapi" openapi.yaml && cmp -s "$tmp_oapi" internal/api/openapi.gen.go
go vet ./...
golangci-lint run ./...
go build ./...
go test -race -count=1 ./...
```

Playwright end-to-end suites (run against ephemeral Docker PostgreSQL 17 + S3 + compiled server):

```bash
just e2e-all
```

## Container Build

```bash
docker build -t elearn:local .
docker run --rm --env-file .env -p 8080:8080 elearn:local
```

## Repository Layout

- [`cmd/server/`](cmd/server/) — HTTP server entrypoint, migrations, background maintenance, graceful shutdown
- [`cmd/bootstrap-admin/`](cmd/bootstrap-admin/) — Initial administrator provisioning CLI
- [`cmd/seed/`](cmd/seed/) — Idempotent local institutional seed CLI
- [`internal/`](internal/) — Domain services (`academic`, `audit`, `auth`, `config`, `csvimport`, `db`, `person`, `session`, `storage`, `api`)
- [`migrations/`](migrations/) — Embedded PostgreSQL 17+ SQL migrations
- [`web/`](web/) — React 19 + TypeScript + Tailwind CSS v4 SPA, Vitest tests, Playwright E2E specs
- [`openapi.yaml`](openapi.yaml) & [`sqlc.yaml`](sqlc.yaml) — API and SQL codegen sources of truth
