# ADR-0004: Portable S3 Object Storage via `minio-go/v7` Env Config

- **Status:** Accepted
- **Context:** Educational files (up to `200 MB`) must avoid proxying bytes through Go API memory and remain portable across AWS S3, Cloudflare R2, Google Cloud Storage (GCS), and local dev—without building the complex multi-provider `storage_providers` DB routing table from `bugsv1/docs/project_idea/05`. Also, `aws-sdk-go-v2` streaming/trailing `x-amz-checksum-sha256` headers fail with `SignatureDoesNotMatch` on GCS XML API and differ on R2.
- **Decision:** Use a single concrete `minio-go/v7` client configured strictly via env vars (`S3_ENDPOINT`, `S3_BUCKET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_REGION`, `S3_USE_SSL`), running against MinIO in local `compose.yml` and AWS S3 / R2 / GCS S3-interop (HMAC keys + CORS) in production. Issue vanilla `PresignedPutObject` / `PresignedGetObject` URLs without `x-amz-checksum-sha256` signed headers; verify client-computed Web Crypto SHA-256 + `StatObject` size/existence before marking `file_objects.upload_status = 'COMPLETE'` (never storing S3 `ETag` as SHA-256), plus a 24h `PENDING` orphan sweeper.
- **Alternatives Weighed:**
  - *`storage_providers` multi-tier DB table*: Violates simplicity and 1-vs-2 Adapter Rule (single concrete S3-interop client handles all providers via env).
  - *`aws-sdk-go-v2`*: Breaks on GCS XML API chunked payload/checksum signing; higher boilerplate for custom endpoints.
  - *`gocloud.dev/blob`*: Adds `SignBytes` IAM RPC latency on Cloud Run for GCS and `fileblob` parity mismatches vs real S3 CORS/PUT flows.
  - *Phase 1 Local Disk*: Forces a second storage rewrite later; local MinIO keeps dev == prod from Day 1.
- **Consequences:** Zero provider lock-in across AWS S3, R2, GCS, and local MinIO with zero multi-provider DB complexity; GCS buckets require explicit HMAC keys and `cors.json` configuration.
