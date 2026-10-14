# Repository Engineering & Design Rules (`elearn`)

## Version-Delta Overrides
- **Go `1.26` (`go.mod`):** Pin `sqlc` and `oapi-codegen` as `tool` directives (`go tool sqlc`, `go tool oapi-codegen`).
- **`golangci-lint` v2:** `.golangci.yml` uses `version: "2"` schema with `depguard` import boundaries.
- **OpenAPI `3.0.3`:** Single `openapi.yaml` SSOT drives `oapi-codegen/v2` strict-server (`chi/v5`) and `openapi-typescript`.
- **Frontend (`web/`):** `bun` + React `19.2` + TypeScript `5.9` + Tailwind CSS v4 (`@import "tailwindcss";` + `@theme` in `web/src/index.css` via `@tailwindcss/vite`, no `tailwind.config.js`). Self-hosted `Public Sans` WOFF2 in `web/public/fonts/` for strict `font-src 'self'` CSP.

## Architecture & Domain Invariants
- **1-vs-2 Adapter Rule:** Use concrete service structs over `pgxpool` / `sqlcgen` / `minio.Client`. Zero single-implementation repository or provider interfaces.
- **Canonical Terminology (`docs/GLOSSARY.md`):** Use `Person`, `Role`, `Active Role`, `Person Session`, `Academic Group`, `Special Group`, `Subject`, `Teaching Session`, `Material Section`, `File Object`, `Audit Log`. Never use `user`, `users`, `user_roles`, `user_sessions`, `citext`, `GORM`, or `storage_providers`.
- **Fail-Fast Boot & Real Postgres:** Zero silent env/migration fallbacks. All DB/HTTP tests run against real PostgreSQL 17 (`testcontainers-go` + `pgtestdb`) via full `chi/v5` middleware chain; zero SQLite fakes or `SKIP_INTEGRATION_TESTS`.
- **Zero Guardrail Tampering:** Fix root causes instead of weakening `.golangci.yml`, `web/biome.jsonc`, or `web/tsconfig.json` or adding `//nolint`, `@ts-ignore`, or `as any`.

## Frontend, Impeccable & Microcopy Ground Rules
- **Product & Design SSOT:** `PRODUCT.md` owns durable product truth; `docs/DESIGN.md` owns visual tokens and Operate-mode USWDS patterns. Mirror `@theme` tokens 1:1 between `docs/DESIGN.md` and `web/src/index.css`.
- **Zero Literal Tokens / AI Slop:** Never write raw hex/rgb/oklch values or arbitrary `bg-[#...]` / `text-[#...]` / `text-[<px>]` classes in `.tsx`/`.jsx` files. Never revive Unstop consumer chrome (pastel icon tiles, purple glow CTAs, marketing hero bands, glass sidebars).
- **USWDS Contrast & Form Discipline:** Maintain ≥ 4.5:1 text contrast and ≥ 3:1 control border contrast. Use searchable Comboboxes for dynamic hierarchy tiers (> 12 options), visible labels above inputs, upfront constraints, and Summary Box gates before bulk basket/import mutations.
- **Plain-Language Microcopy (Zero Fluff):** Use direct everyday phrasing (`Sign in`, `Change password`, `Delete session`). Ban security theater (`"secure system"`, `"institutional password"`), negative disclaimers (`"Visitor Mode"`, `"no impersonation"`), and decorative subtitles that restate headings.
- **Operate Mode Build Path:** Code-led implementation (`impeccable` `craft-floor.md` + `operate.md` + `clarify.md`). Shape complex new surfaces in `.impeccable/surfaces/` before coding.

## Verification Gates
Run fresh after every change before claiming completion:
1. `just check`: read-only codegen drift check (`sqlc`, `oapi-codegen`, `openapi-typescript`), `go vet ./...`, `golangci-lint run ./...`, `go test -race -count=1 ./...`, `bun --cwd web run biome check .`, `tsc --noEmit`, `vitest run`, `vite build`.
2. **UI Anti-Slop Gate:** Whenever frontend files (`.tsx`, `.jsx`, `.css`, `.html`) change, run `impeccable detect --json --changed` (exit 0) and inspect rendered `1440px` desktop + `375px` mobile views via `browser` / `impeccable-finish-reviewer`.
