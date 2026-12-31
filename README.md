# elearn

A self-contained teaching-record platform built with Go, PostgreSQL 17+, S3-compatible object storage, and an embedded React 19 web app.

## Overview

`elearn` keeps institutional cohorts, academic structures, teaching sessions, and class materials in one place:

- **Single binary:** One Go server (`chi/v5`, `pgx/v5`, `sqlc`, `oapi-codegen/v2`) serves both the API and the embedded React 19 + Tailwind CSS v4 frontend (`go:embed`).
- **Academic hierarchy & placements:** Configurable multi-tier cohorts (`Academic Group`s), `sub-batches`, cross-cohort `Special Group`s, and PostgreSQL `btree_gist` constraints to prevent overlapping active placements.
- **Role-scoped sessions & materials:** Single active role per session (`ADMIN`, `MANAGEMENT`, `FACULTY`, `GUEST_INSTRUCTOR`, `STUDENT`), session lifecycle (`LIVE` -> `ENDED` -> 24h `LOCKED`), Markdown notes, direct-to-S3 file uploads (`minio-go/v7`), and self-hosted `pdfjs-dist` PDF previews.
- **Bulk imports & audit trail:** Transactional `.csv` and `.xlsx` imports with preview confirmation and an append-only `audit_logs` table.

For design and API details, see [`PRODUCT.md`](PRODUCT.md), [`openapi.yaml`](openapi.yaml), and [`docs/`](docs/) (`DESIGN.md`, `GLOSSARY.md`, `SYSTEM_PATTERNS.md`, `TECH_CONTEXT.md`).

## Quickstart (Docker — Any OS)

Run PostgreSQL 17, SeaweedFS S3, and `elearn` inside containers with no local Go or Bun installation needed (works on macOS Apple Silicon/Intel, Windows, and Linux).

You only need [Docker](https://docs.docker.com/get-docker/) with Compose v2 (`docker compose`).

1. Create your environment file:

   ```bash
   cp .env.example .env
   ```

   Edit `BOOTSTRAP_ADMIN_PASSWORD` in `.env` (at least 12 characters) if you want your own admin password.

2. Start the database and S3 storage:

   ```bash
   docker compose up -d --wait
   ```

3. Set up your database (pick one option; user-supplied passwords from `.env`/`--password-stdin` are redacted in output, while `seed --allow-dev-defaults` prints the local dev default password):

   - **Option 1 — Admin account only (fresh empty system):**

     ```bash
     docker compose --profile tools run --rm --build --entrypoint /app/bootstrap-admin tools
     ```

   - **Option 2 — Full demo data (sample persons for every role, groups, subjects, and sessions):**

     ```bash
     docker compose --profile tools run --rm --build --entrypoint /app/seed tools --allow-dev-defaults
     ```

   If you already ran one option or changed records in the database and want to switch or start over, wipe the containers first:

   ```bash
   docker compose --profile app --profile tools down -v && docker compose up -d --wait
   ```

4. Start the app and open `http://127.0.0.1:8080/login`:

   ```bash
   docker compose --profile app up -d --build app
   ```

   Sign in using **Sign in with password** with the accounts printed in step 3 (admin password comes from `BOOTSTRAP_ADMIN_PASSWORD` in `.env`). (The **Continue with Google** button only works if you set `GOOGLE_CLIENT_ID` in `.env` to a real Google OAuth client ID; leaving it blank is valid for email + password sign-in.)

## Local Development (Go + Bun)

### Prerequisites

- **Docker** with Compose v2 (for local PostgreSQL 17, SeaweedFS S3, and `testcontainers-go` tests)
  - **macOS (Docker Desktop):** Turn on **Settings -> Advanced -> Allow the default Docker socket to be used** so Go tests can reach `/var/run/docker.sock`.
  - **macOS (Colima):** Run `docker context use colima` and export `DOCKER_HOST="unix://${HOME}/.colima/default/docker.sock"` and `TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE="/var/run/docker.sock"`.
- **Go** `1.26.12+` (or `1.26+` with the default `GOTOOLCHAIN=auto`)
- **Bun** `1.4+`
- **golangci-lint** `v2+` (needed for `just check`)
- **just** (optional; plain commands are listed below)

### Setup

1. Create your environment file:

   ```bash
   cp .env.example .env
   ```

   Set `BOOTSTRAP_ADMIN_PASSWORD` (at least 12 characters) if desired. Only change `GOOGLE_CLIENT_ID` if you are setting up real Google sign-in.

2. Start local PostgreSQL 17 and SeaweedFS:

   ```bash
   just dev-deps
   # without just: docker compose up -d --wait
   ```

3. Set up your database (pick one option; user-supplied passwords from `.env`/`--password-stdin` are redacted, while `seed --allow-dev-defaults` prints the local dev default password):

   - **Option 1 — Admin account only (fresh empty system):**

     ```bash
     just bootstrap-admin
     # without just: go run ./cmd/bootstrap-admin
     ```

   - **Option 2 — Full demo data (sample persons for every role, groups, subjects, and sessions; safe to re-run):**

     ```bash
     just seed
     # without just: go run ./cmd/seed --allow-dev-defaults
     ```

   To wipe the local database and start over from scratch:

   ```bash
   just dev-deps-reset && just dev-deps
   # without just: docker compose --profile app --profile tools down -v && docker compose up -d --wait
   ```

4. Build the frontend, compile the server, and run it:

   ```bash
   just build
   ./bin/server
   ```

   Without `just`:

   ```bash
   bun install --frozen-lockfile --cwd web
   bun run --cwd web build
   go build -o bin/server ./cmd/server
   ./bin/server
   ```

   Open `http://127.0.0.1:8080/login` and sign in with the accounts printed in step 3 (admin password comes from `BOOTSTRAP_ADMIN_PASSWORD` in `.env`).

   If you want live frontend hot reload (`http://127.0.0.1:5173`), build `web/dist` once first (`web/embed.go` embeds `web/dist` when Go compiles), then run `bun run --cwd web dev` alongside `go run ./cmd/server`.

## Updating After `git pull`

Run **either** the Docker `app` container **or** `./bin/server` (both bind port `8080`). Check `.env.example` for any newly added keys before restarting. Migrations run automatically on boot, so only wipe volumes when you want a clean slate.

- **Docker (keep existing data):**

  ```bash
  git pull
  docker compose --profile app up -d --build app
  # Optional: rebuild and re-run idempotent demo seed
  docker compose --profile tools run --rm --build --entrypoint /app/seed tools --allow-dev-defaults
  ```

- **Local Go + Bun (keep existing data):**

  ```bash
  git pull
  just dev-deps
  just build
  ./bin/server
  ```

- **Full wipe / clean slate (erases DB and S3 volumes):**

  ```bash
  docker compose --profile app --profile tools down -v
  docker compose up -d --wait
  docker compose --profile tools run --rm --build --entrypoint /app/seed tools --allow-dev-defaults   # or /app/bootstrap-admin
  docker compose --profile app up -d --build app                                                      # or `just build && ./bin/server`
  ```

## Verification & Quality Gates

Run all codegen checks, linters, type checks, frontend unit tests, and Go + PostgreSQL 17 / S3 integration tests:

```bash
just check
```

Without `just`:

```bash
bun install --frozen-lockfile --cwd web
bun run --cwd web openapi:check
bun run --cwd web lint:ci   # reports issues only; run `bun run --cwd web format` to auto-fix formatting/lint/imports
bun run --cwd web knip
bun run --cwd web typecheck
bun run --cwd web test -- --maxWorkers=4
bun run --cwd web build
go tool sqlc diff
go tool sqlc vet
tmp_oapi=$(mktemp) && trap 'rm -f "$tmp_oapi"' EXIT && go tool oapi-codegen -config internal/api/oapi-codegen.yaml -o "$tmp_oapi" openapi.yaml && cmp -s "$tmp_oapi" internal/api/openapi.gen.go
test -z "$(golangci-lint fmt --diff)"
go vet ./...
golangci-lint run ./...
go build ./...
go test -race -count=1 ./...
```

*(Note: `just check` also runs the inline `guardrail-check` Python check and `bundle-audit` 150 KiB gzip ceiling check defined in [`justfile`](justfile).)*

Playwright end-to-end tests (spins up temporary Docker PostgreSQL 17, SeaweedFS, and server instances automatically):

```bash
just e2e-install   # first time only: downloads Chromium for Playwright
just e2e-all
```

## Standalone Container Build

If you build and run the server container manually outside `compose.yml`, point `DATABASE_URL` and `S3_ENDPOINT` at `host.docker.internal` so the container can reach your host-mapped services, and keep `S3_PUBLIC_ENDPOINT` on `127.0.0.1:8333` for browser uploads (`bootstrap-admin` and `seed` live in the separate `--target tools` stage, not in the runtime image):

```bash
docker build -t elearn:local .
docker run --rm --env-file .env \
  --add-host=host.docker.internal:host-gateway \
  -e DATABASE_URL=postgres://elearn:elearn_dev_password@host.docker.internal:5435/elearn?sslmode=disable \
  -e S3_ENDPOINT=host.docker.internal:8333 \
  -e S3_PUBLIC_ENDPOINT=127.0.0.1:8333 \
  -p 8080:8080 elearn:local
```

## Repository Layout

- [`cmd/server/`](cmd/server/) — Web server entrypoint, migrations, background cleanup, and graceful shutdown
- [`cmd/bootstrap-admin/`](cmd/bootstrap-admin/) — Creates the first admin account on an empty database
- [`cmd/seed/`](cmd/seed/) — Idempotent demo data seeder (people, academic/special groups, sub-batches, subjects, sessions, S3 materials, and audit logs; requires `SEED_PASSWORD`, `--password-stdin`, or `--allow-dev-defaults`)
- [`internal/`](internal/) — Backend packages (`academic`, `api`, `apperr`, `audit`, `auth`, `config`, `csvimport`, `csvutil`, `db`, `person`, `pgutil`, `session`, `slugutil`, `storage`, `ziputil`)
- [`migrations/`](migrations/) — Embedded PostgreSQL 17+ SQL migrations
- [`web/`](web/) — React 19 + TypeScript + Tailwind CSS v4 frontend, Vitest tests, and Playwright E2E specs
- [`openapi.yaml`](openapi.yaml) & [`sqlc.yaml`](sqlc.yaml) — API and SQL codegen definitions
