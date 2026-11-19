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
    bun run --cwd web test
    bun run --cwd web build
    go tool sqlc diff
    tmp_oapi=$(mktemp) && trap 'rm -f "$tmp_oapi"' EXIT && go tool oapi-codegen -config internal/api/oapi-codegen.yaml -o "$tmp_oapi" openapi.yaml && cmp -s "$tmp_oapi" internal/api/openapi.gen.go
    go vet ./...
    golangci-lint run ./...
    go build ./...
    go test -race -count=1 ./...

# Start local PostgreSQL 17 and MinIO dependencies
dev-deps:
    docker compose up -d

# Stop local dependencies
dev-deps-down:
    docker compose down

# Build production single binary and bootstrap CLI
build:
    bun run --cwd web build
    go build -o bin/server ./cmd/server
    go build -o bin/bootstrap-admin ./cmd/bootstrap-admin

# Verify main launchpad JS bundle stays under the 150 KB gzipped hard ceiling
bundle-audit:
    bun run --cwd web build
    python3 -c 'import gzip, pathlib, sys; p = sorted(pathlib.Path("web/dist/assets").glob("index-*.js"))[0]; sz = len(gzip.compress(p.read_bytes())); print(f"{p.name}: {sz / 1024:.2f} KiB gzipped"); sys.exit(0 if sz <= 150 * 1024 else 1)'
