set shell := ["bash", "-euo", "pipefail", "-c"]

default:
    @just --list

# Regenerate all SQL, Go OpenAPI, and TypeScript OpenAPI artifacts
gen:
    go tool sqlc generate
    go tool oapi-codegen -config internal/api/oapi-codegen.yaml -o internal/api/openapi.gen.go openapi.yaml
    bun run --cwd web openapi:gen

# Verify read-only codegen parity, linters, type checks, builds, and real PG17 tests
check:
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

# Start local PostgreSQL 17 and SeaweedFS S3 dependencies and wait for healthchecks
dev-deps:
    docker compose up -d --wait

# Stop local dependencies
dev-deps-down:
    docker compose down

# Build production single binary and bootstrap CLI (pass `seed` or `all` to also build bin/seed)
build *targets:
    bun run --cwd web build
    go build -o bin/server ./cmd/server
    go build -o bin/bootstrap-admin ./cmd/bootstrap-admin
    @for target in {{targets}}; do \
        case "$target" in \
            seed|all) echo "go build -o bin/seed ./cmd/seed" && go build -o bin/seed ./cmd/seed ;; \
            *) echo "Unknown build target: $target (valid: seed, all)" >&2; exit 1 ;; \
        esac; \
    done

# Populate local PostgreSQL 17 and SeaweedFS S3 with realistic institutional seed data (idempotent)
seed:
    go run ./cmd/seed

# Verify main launchpad JS bundle stays under the 150 KB gzipped hard ceiling
bundle-audit:
    bun run --cwd web build
    python3 -c 'import gzip, pathlib, sys; p = sorted(pathlib.Path("web/dist/assets").glob("index-*.js"))[0]; sz = len(gzip.compress(p.read_bytes())); print(f"{p.name}: {sz / 1024:.2f} KiB gzipped"); sys.exit(0 if sz <= 150 * 1024 else 1)'

# Run constrained Playwright E2E suite (4x CPU, 1.5 Mbps) against ephemeral PG17, SeaweedFS S3, and compiled server
e2e-academic: build
    @just _e2e-run e2e/academic-onboarding-perf.spec.ts

# Run all 4 Playwright E2E specs sequentially against isolated ephemeral PG17, SeaweedFS S3, and compiled server instances
e2e-all: build
    @just _e2e-run e2e/phase1.spec.ts
    @just _e2e-run e2e/design_v2.spec.ts
    @just _e2e-run e2e/elearning.spec.ts
    @just _e2e-run e2e/academic-onboarding-perf.spec.ts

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

    pg_cid="$(docker run -d --rm \
        -e POSTGRES_USER=elearn \
        -e POSTGRES_PASSWORD=elearn_dev_password \
        -e POSTGRES_DB=elearn \
        -p 127.0.0.1:15435:5432 \
        postgres:17-alpine)"

    s3_cid="$(docker run -d --rm \
        -e AWS_ACCESS_KEY_ID=seaweedadmin \
        -e AWS_SECRET_ACCESS_KEY=seaweedadmin_dev_password \
        -e S3_BUCKET=elearning-e2e \
        -p 127.0.0.1:18333:8333 \
        chrislusf/seaweedfs:4.55 mini -dir=/data -admin.allowInsecureBind=false)"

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
        if curl -fsS http://127.0.0.1:18333/healthz >/dev/null 2>&1; then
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

    export DATABASE_URL="postgres://elearn:elearn_dev_password@127.0.0.1:15435/elearn?sslmode=disable"
    export GOOGLE_CLIENT_ID="e2e-local-client-id"
    export S3_ENDPOINT="127.0.0.1:18333"
    export S3_BUCKET="elearning-e2e"
    export S3_ACCESS_KEY="seaweedadmin"
    export S3_SECRET_KEY="seaweedadmin_dev_password"
    export S3_REGION="us-east-1"
    export S3_USE_SSL="false"
    export PORT="18080"
    export SESSION_COOKIE_SECURE="false"
    export LOG_LEVEL="warn"
    export BOOTSTRAP_ADMIN_NAME="E2E Admin"
    export BOOTSTRAP_ADMIN_EMAIL="admin@elearning.local"
    export BOOTSTRAP_ADMIN_PASSWORD="elearn-local-admin-2026"

    ./bin/bootstrap-admin

    ./bin/server >"$server_log" 2>&1 &
    server_pid=$!

    ready=0
    for _ in $(seq 1 60); do
        if curl -fsS http://127.0.0.1:18080/health/ready >/dev/null 2>&1; then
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

    E2E_BASE_URL="http://127.0.0.1:18080" \
    E2E_ADMIN_EMAIL="$BOOTSTRAP_ADMIN_EMAIL" \
    E2E_ADMIN_PASSWORD="$BOOTSTRAP_ADMIN_PASSWORD" \
    bun run --cwd web e2e "{{spec}}" --output /tmp/elearn-pw-results
