# Research Dossier: Go Contract, Auth/Crypto, Material Upload & CSV Hardening

Synthesized from Go, Google Identity Services, OWASP, and browser API documentation during `/songbird-grill`.

---

## 1. `chi/v5` + `oapi-codegen` vs `Huma v2`
- `Huma v2` defaults `MaxBodyBytes` to `1 MiB` (requiring explicit overrides on CSV/file routes), requires context-value injection for handler DI, and abstracts away direct `http.ResponseWriter` cookie writes.
- `chi/v5` + `oapi-codegen` (strict server) keeps a single `openapi.yaml` SSOT (`openapi-typescript` on frontend, checked with read-only `git diff --exit-code`) while preserving idiomatic Go `http.Cookie` / CSRF middleware and `multipart.Reader` streaming.

## 2. Google Identity Services & Argon2id
- **GIS ID-Token POST:** Validate `credential` JWT using `google.golang.org/api/idtoken.Validate(ctx, token, googleClientID)` (verifies RS256 JWKS, `exp`, `iss`, `aud`). Because GIS POSTs directly to `/api/v1/auth/google`, exempt exact path `/api/v1/auth/google` from standard app CSRF and verify `g_csrf_token` cookie == body field.
- **Argon2id (`golang.org/x/crypto/argon2`):** For optional user-created passwords in Settings, enforce OWASP minimum parameters: memory `19 MiB` (`19456 KiB`), iterations `t = 2`, parallelism `p = 1`, CSPRNG salt (`crypto/rand`), min 12-char length.

## 3. Browser Folder Upload & Magic-Byte Archive Rejection
- **Click-to-upload:** `<input type="file" webkitdirectory multiple />` (`File.webkitRelativePath`) works across Chrome, Firefox, and Safari.
- **Drag-and-drop:** Check `DataTransferItem.getAsFileSystemHandle()` first (Chromium), fall back to `item.webkitGetAsEntry()` (Firefox/Safari), then `item.getAsFile()`.
- **Archive Ban (`gabriel-vasile/mimetype`):** Extension checks alone are spoofable (`malware.zip` renamed to `.pdf`). Inspect initial magic bytes via `mimetype.DetectReader` / `DetectFile` in Go to reject `application/zip`, `application/x-tar`, `application/gzip`, `application/x-7z-compressed`, `application/vnd.rar`, `application/x-bzip2`, `application/x-xz` (and `.zip`/`.tar`/`.gz`/`.tgz`/`.bz2`/`.xz`/`.7z`/`.rar` extensions).
- **GFM Sanitization:** Render Text Blocks via `remark-gfm` + `rehype-sanitize` to strip raw `<script>` / `<iframe>` / `on*` handlers.

## 4. CSV Templates & Formula Injection Mitigation
- **Excel UTF-8 BOM:** Prepend `\xEF\xBB\xBF` on downloadable CSV templates/exports so Microsoft Excel preserves UTF-8 characters; strip `\xEF\xBB\xBF` before Stage-1 header validation on incoming CSV uploads.
- **OWASP CSV Injection:** In CSV error/result exports, prepend `'` to any cell whose trimmed value starts with `=`, `+`, `-`, `@`, `\t`, `\r`, `\n`, or full-width equivalents (`＝`, `＋`, `－`, `＠`).
