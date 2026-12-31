[unix]
set shell := ["bash", "-euo", "pipefail", "-c"]
[windows]
set shell := ["powershell.exe", "-NoLogo", "-Command"]

default:
    @just --list

# Install frontend dependencies from frozen lockfile
web-install:
    bun install --frozen-lockfile --cwd web

# Regenerate all SQL, Go OpenAPI, and TypeScript OpenAPI artifacts
gen: web-install
    go tool sqlc generate
    go tool oapi-codegen -config internal/api/oapi-codegen.yaml -o internal/api/openapi.gen.go openapi.yaml
    bun run --cwd web openapi:gen

# Verify zero linter/type suppressions and zero raw arbitrary color/font classes in TSX
guardrail-check:
    python3 -c 'import pathlib, re, sys; pats=[("nolint",re.compile(r"//\s*nolint\b")),("biome-ignore",re.compile(r"biome-ignore")),("ts-ignore",re.compile(r"@ts-ignore")),("ts-expect-error",re.compile(r"@ts-expect-error")),("as any",re.compile(r"\bas\s+any\b")),("test .skip(",re.compile(r"\b(?:it|test|describe)\.skip\("))]; tsx_pat=re.compile(r"(?:bg|text|border|ring|outline|shadow|fill|stroke)-\[(?:#|rgba?\(|hsla?\(|oklch\()|text-\[\d+(?:px|rem)\]"); sqlstate_pat=re.compile(r"\"(?:22|23|40|42|53|55|57)[0-9A-Z]{3}\""); pgconn_pat=re.compile(r"github\.com/jackc/pgconn"); skip={".git","node_modules","dist",".vite","test-results","playwright-report"}; hits=[]; [hits.append(f"{p}:{i}: {n}") for p in pathlib.Path(".").rglob("*") if p.is_file() and not any(d in skip for d in p.parts) and p.suffix in {".go",".ts",".tsx"} for i,l in enumerate(p.read_text(errors="ignore").splitlines(),1) for n,rx in pats if rx.search(l)]; [hits.append(f"{p}:{i}: raw-tailwind-token") for p in pathlib.Path("web/src").rglob("*.tsx") for i,l in enumerate(p.read_text(errors="ignore").splitlines(),1) if tsx_pat.search(l)]; [hits.append(f"{p}:{i}: raw-sqlstate") for p in pathlib.Path(".").rglob("*.go") if p.is_file() and not any(d in skip for d in p.parts) and "internal/pgutil/" not in p.as_posix() for i,l in enumerate(p.read_text(errors="ignore").splitlines(),1) if sqlstate_pat.search(l)]; [hits.append(f"{p}:{i}: unversioned-pgconn") for p in pathlib.Path(".").rglob("*.go") if p.is_file() and not any(d in skip for d in p.parts) for i,l in enumerate(p.read_text(errors="ignore").splitlines(),1) if pgconn_pat.search(l)]; print("\n".join(hits)) if hits else print("guardrail-check: 0 violations"); sys.exit(1 if hits else 0)'

# Verify read-only codegen parity, linters, dead-code check, type checks, builds, and real PG17 tests
check: web-install guardrail-check
    bun run --cwd web openapi:check
    bun run --cwd web lint:ci
    bun run --cwd web knip
    bun run --cwd web typecheck
    bun run --cwd web test -- --maxWorkers=4
    bun run --cwd web build
    @just bundle-audit
    go tool sqlc diff
    go tool sqlc vet
    tmp_oapi=$(mktemp) && trap 'rm -f "$tmp_oapi"' EXIT && go tool oapi-codegen -config internal/api/oapi-codegen.yaml -o "$tmp_oapi" openapi.yaml && cmp -s "$tmp_oapi" internal/api/openapi.gen.go
    test -z "$(golangci-lint fmt --diff)"
    go vet ./...
    golangci-lint run ./...
    go build ./...
    go test -race -count=1 ./...

# Start local PostgreSQL 17 and SeaweedFS S3 dependencies and wait for healthchecks
dev-deps:
    docker compose up -d --wait

# Stop local dependencies and any running Compose app/tools containers
dev-deps-down:
    docker compose --profile app --profile tools down

# Wipe local PostgreSQL 17 and SeaweedFS volumes for a fresh clean slate
dev-deps-reset:
    docker compose --profile app --profile tools down -v

# Build production single binary and bootstrap CLI (pass `seed` or `all` to also build bin/seed)
build *targets: web-install
    bun run --cwd web build
    go build -o bin/server ./cmd/server
    go build -o bin/bootstrap-admin ./cmd/bootstrap-admin
    @for target in {{targets}}; do \
        case "$target" in \
            seed|all) echo "go build -o bin/seed ./cmd/seed" && go build -o bin/seed ./cmd/seed ;; \
            *) echo "Unknown build target: $target (valid: seed, all)" >&2; exit 1 ;; \
        esac; \
    done

# Option 1: Bootstrap a clean-slate system with only the initial ADMIN account
bootstrap-admin:
    go run ./cmd/bootstrap-admin

# Option 2: Populate local PostgreSQL 17 and SeaweedFS S3 with full demo institutional seed data (idempotent)
seed:
    go run ./cmd/seed --allow-dev-defaults

# Install Chromium browser binary required for Playwright E2E suites
e2e-install: web-install
    bunx --cwd web playwright install chromium

# Verify main launchpad JS bundle stays under the 150 KB gzipped hard ceiling
bundle-audit: web-install
    bun run --cwd web build
    python3 -c 'import gzip, pathlib, sys; matches = list(pathlib.Path("web/dist/assets").glob("index-*.js")); sys.exit("No index-*.js bundle found in web/dist/assets") if not matches else None; p = max(matches, key=lambda x: x.stat().st_size); sz = len(gzip.compress(p.read_bytes())); print(f"{p.name}: {sz / 1024:.2f} KiB gzipped"); sys.exit(0 if sz <= 150 * 1024 else 1)'

# Run constrained Playwright E2E suite (4x CPU, 1.5 Mbps) against ephemeral PG17, SeaweedFS S3, and compiled server
e2e-academic: build
    @just _e2e-run e2e/perf-3000-preflight.spec.ts

# Run all 9 Playwright E2E specs sequentially against isolated ephemeral PG17, SeaweedFS S3, and compiled server instances
e2e-all: build
    @just _e2e-run e2e/a11y-layout.spec.ts
    @just _e2e-run e2e/audit-rbac.spec.ts
    @just _e2e-run e2e/groups-taxonomy.spec.ts
    @just _e2e-run e2e/imports-bulk.spec.ts
    @just _e2e-run e2e/mobile-overflow-attendance.spec.ts
    @just _e2e-run e2e/perf-3000-preflight.spec.ts
    @just _e2e-run e2e/sessions-pdf-tenure.spec.ts
    @just _e2e-run e2e/special-groups.spec.ts
    @just _e2e-run e2e/theme-and-empty-states.spec.ts

[private]
_e2e-run spec:
    #!/usr/bin/env bash
    set -euo pipefail

    pg_cid=""
    s3_cid=""
    server_pid=""
    server_log="$(mktemp)"

    cleanup() {
        if [[ -n "$server_pid" ]] && kill -0 "$server_pid" 2>/dev/null; then
            kill "$server_pid" >/dev/null 2>&1 || true
            wait "$server_pid" >/dev/null 2>&1 || true
        fi
        if [[ -n "$pg_cid" ]]; then
            docker rm -f "$pg_cid" >/dev/null 2>&1 || true
        fi
        if [[ -n "$s3_cid" ]]; then
            docker rm -f "$s3_cid" >/dev/null 2>&1 || true
        fi
        rm -f "$server_log"
    }
    trap cleanup EXIT

    e2e_pg_port="${E2E_PG_PORT:-15435}"
    e2e_s3_port="${E2E_S3_PORT:-18333}"
    e2e_app_port="${E2E_APP_PORT:-18080}"
    e2e_pg_pass="${E2E_PG_PASSWORD:-elearn_dev_password}"
    e2e_s3_secret="${E2E_S3_SECRET_KEY:-seaweedadmin_dev_password}"
    e2e_admin_pass="${E2E_ADMIN_PASSWORD:-elearn-local-admin-2026}"

    pg_cid="$(docker run -d --rm \
        -e POSTGRES_USER=elearn \
        -e POSTGRES_PASSWORD="$e2e_pg_pass" \
        -e POSTGRES_DB=elearn \
        -p "127.0.0.1:${e2e_pg_port}:5432" \
        postgres:17-alpine)"

    s3_cid="$(docker run -d --rm \
        -e AWS_ACCESS_KEY_ID=seaweedadmin \
        -e AWS_SECRET_ACCESS_KEY="$e2e_s3_secret" \
        -e S3_BUCKET=elearning-e2e \
        -p "127.0.0.1:${e2e_s3_port}:8333" \
        chrislusf/seaweedfs:4.55 mini -dir=/data -admin.allowInsecureBind=false -webdav=false)"

    pg_ready=0
    for _ in $(seq 1 60); do
        if docker exec "$pg_cid" pg_isready -h 127.0.0.1 -p 5432 -U elearn -d elearn >/dev/null 2>&1; then
            pg_ready=1
            break
        fi
        sleep 0.5
    done
    if [[ "$pg_ready" -ne 1 ]]; then
        echo "Timed out waiting for ephemeral PostgreSQL 17" >&2
        docker logs "$pg_cid" >&2 || true
        exit 1
    fi

    s3_ready=0
    for _ in $(seq 1 60); do
        if curl -fsS http://127.0.0.1:${e2e_s3_port}/healthz >/dev/null 2>&1; then
            s3_ready=1
            break
        fi
        sleep 0.5
    done
    if [[ "$s3_ready" -ne 1 ]]; then
        echo "Timed out waiting for ephemeral SeaweedFS" >&2
        docker logs "$s3_cid" >&2 || true
        exit 1
    fi

    export DATABASE_URL="postgres://elearn:${e2e_pg_pass}@127.0.0.1:${e2e_pg_port}/elearn?sslmode=disable"
    export GOOGLE_CLIENT_ID="e2e-local-client-id"
    export S3_ENDPOINT="127.0.0.1:${e2e_s3_port}"
    export S3_BUCKET="elearning-e2e"
    export S3_ACCESS_KEY="seaweedadmin"
    export S3_SECRET_KEY="$e2e_s3_secret"
    export S3_REGION="us-east-1"
    export S3_USE_SSL="false"
    export PORT="$e2e_app_port"
    export SESSION_COOKIE_SECURE="false"
    export LOG_LEVEL="warn"
    export BOOTSTRAP_ADMIN_NAME="E2E Admin"
    export BOOTSTRAP_ADMIN_EMAIL="admin@elearning.local"
    export BOOTSTRAP_ADMIN_PASSWORD="$e2e_admin_pass"

    ./bin/bootstrap-admin

    ./bin/server >"$server_log" 2>&1 &
    server_pid=$!

    ready=0
    for _ in $(seq 1 60); do
        if curl -fsS http://127.0.0.1:${e2e_app_port}/health/ready >/dev/null 2>&1; then
            ready=1
            break
        fi
        if ! kill -0 "$server_pid" 2>/dev/null; then
            cat "$server_log" >&2
            exit 1
        fi
        sleep 0.5
    done
    if [[ "$ready" -ne 1 ]]; then
        cat "$server_log" >&2
        exit 1
    fi

    E2E_BASE_URL="http://127.0.0.1:${e2e_app_port}" \
    E2E_ADMIN_EMAIL="$BOOTSTRAP_ADMIN_EMAIL" \
    E2E_ADMIN_PASSWORD="$BOOTSTRAP_ADMIN_PASSWORD" \
    bun run --cwd web e2e "{{spec}}" --output test-results
