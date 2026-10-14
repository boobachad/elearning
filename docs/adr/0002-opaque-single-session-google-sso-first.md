# ADR-0002: Opaque Single-Active Session Cookie & Google SSO-First Onboarding

- **Status:** Accepted
- **Context:** `bugsv1/` mixed EdDSA JWTs with per-request DB lookups, unsigned `httpOnly: false` `last_active_context` cookies, silent `"student"` fallbacks, and deterministic `HMAC(pepper, id)` passwords that returned identical passwords on reset.
- **Decision:**
  1. Authenticate via an opaque `HttpOnly; SameSite=Lax; Secure` cookie backed by `person_sessions` (`SHA-256(token)` + server-stored `active_role`), clamped to `LEAST(now() + 14d, created_at + 30d)`.
  2. Enforce at most 1 active session per `Person` without a `uniqueIndex(person_id)`: login/SSO with an existing active session returns `409 SESSION_ALREADY_ACTIVE`; confirming with `force=true` revokes the prior session and creates the new one.
  3. Onboard pre-registered `Person` records via Google SSO first (`idtoken.Validate` + exact CSRF exemption on `/api/v1/auth/google` + `g_csrf_token`, returning `401 ACCOUNT_NOT_REGISTERED` if unknown). Logged-in users may optionally create/update an Argon2id password in Settings; zero generated temp passwords, zero forgot-password, zero email sending. `ADMIN` can unlink `google_sub`.
  4. Role removal (`person.roles.remove`) on `active_role` and account deactivation immediately revoke active sessions (fail closed `401`).
- **Alternatives Weighed:**
  - *Stateless EdDSA JWT + Refresh*: Requires Redis denylist or 15m stale window for instant `person.roles.remove` / deactivation / takeover revocation, plus dual-token cookie ceremony.
  - *Deterministic HMAC / CSPRNG Temp Passwords*: Eliminated entirely by Google SSO-first onboarding + optional in-settings password.
- **Consequences:** Instant revocation and role switching (`UPDATE person_sessions`), zero unsigned cookies, and zero email-service dependency; requires one indexed DB lookup per authenticated API request and explicit `cmd/bootstrap-admin` CLI seeding for Day-0 `ADMIN`.
