# ADR-0001: Single Go Binary with Embedded Vite React SPA (`chi/v5` + `oapi-codegen` + `sqlc`)

- **Status:** Accepted
- **Context:** `bugsv1/` stalled for 6 weeks in Next.js App Router RSC `Set-Cookie` limitations (`dal.ts` ping-pong across 11 commits), 3-way OpenAPI/Swagger drift, `GORM` runtime errors, and 83% monorepo/Storybook/package bloat. The application is an auth-gated institutional platform with zero public SEO requirement.
- **Decision:** Build a single Go `1.26` binary (`cmd/server`) serving `/api/v1/*` via `chi/v5` + `oapi-codegen` (driven by one `openapi.yaml`), `sqlc` + `pgx/v5` for PostgreSQL queries, and embedding a Vite + React 19 + TypeScript SPA via `go:embed` on the same origin. TS client types derive via `openapi-typescript`.
- **Alternatives Weighed:**
  - *Next.js 16 + Go BFF*: Adds CORS/proxy cookie forwarding tax, second runtime, and RSC `Set-Cookie` constraints for zero SEO gain.
  - *Go + `templ` + HTMX*: Eliminates JSON boundary, but Folder Promotion preflight (client directory traversal + Web Crypto SHA-256), live GFM preview, and CSV partial-error tables push past HTMX ergonomics.
  - *Go + `Huma v2`*: Enforces a 1 MiB default body limit and abstracts away `http.ResponseWriter` cookies needed for opaque cookie/CSRF middleware.
  - *Raw `pgx/v5` or `GORM`*: `GORM` lacks compile-time SQL safety and `tstzrange` ergonomics; raw `pgx` let column/enum typos slip in `legacy-elearning`.
- **Consequences:** Single deployable binary, zero CORS, compile-time SQL & strict OpenAPI contract parity (`git diff --exit-code`), and full React interactivity. Requires running `sqlc` + `oapi-codegen` + `openapi-typescript` codegen in `just check`.
