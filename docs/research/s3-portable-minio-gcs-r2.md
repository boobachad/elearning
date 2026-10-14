# Research Dossier: Portable S3 Object Storage (`minio-go/v7` across AWS S3, Cloudflare R2, GCS, MinIO)

Synthesized from AWS, Cloudflare R2, GCS XML API, and `minio-go/v7` documentation during `/songbird-grill`.

---

## 1. Why `minio-go/v7` Over `aws-sdk-go-v2` & `gocloud.dev/blob`
- **`aws-sdk-go-v2` Caveat:** Defaults to streaming payload signatures (`STREAMING-AWS4-HMAC-SHA256-PAYLOAD`) and trailing `x-amz-checksum-sha256` headers that fail with `SignatureDoesNotMatch` / data corruption on Google Cloud Storage's S3 XML API and behave differently on Cloudflare R2.
- **`gocloud.dev/blob` Caveat:** On GCE/Cloud Run without local JSON private keys, `gcsblob.SignedURL` falls back to IAM Credentials `SignBytes` RPCs (adding per-signature network latency), while `fileblob` diverges from real browser-to-S3 CORS/`PUT` behavior.
- **`minio-go/v7` Sweet Spot:** Clean `PresignedPutObject`, `PresignedGetObject`, `StatObject`, `RemoveObject` across AWS S3, Cloudflare R2 (`<account_id>.r2.cloudflarestorage.com`), GCS XML API (`storage.googleapis.com` with HMAC keys), and local MinIO via env vars only.

## 2. Presigned PUT Checksum & CORS Rules
- **No Signed `x-amz-checksum-sha256` Header:** Issue vanilla `PresignedPutObject` (15m TTL) so GCS XML API and R2 never reject SigV4 signed headers. Compute SHA-256 on the browser client via Web Crypto (`crypto.subtle`) during preflight/upload, verify object existence and exact byte `Size` via `StatObject` before flipping `upload_status = 'COMPLETE'`, and never store S3/R2 `ETag` (MD5/multipart hash) as SHA-256.
- **GCS Bucket Setup:** Generate HMAC keys under *Cloud Storage -> Settings -> Interoperability* and configure explicit CORS (`origin`, `GET/PUT/HEAD/OPTIONS`, `responseHeader: ["*"]`) via `gcloud storage buckets update --cors-file=cors.json`; otherwise GCS drops CORS headers on failed `PUT` responses.
- **Orphan Cleanup:** Configure bucket lifecycle `AbortIncompleteMultipartUpload` (1 day) + background worker sweeping `file_objects WHERE upload_status = 'PENDING' AND created_at < now() - interval '24 hours'`.
