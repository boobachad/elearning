-- name: InsertAuditLog :one
INSERT INTO audit_logs (
    actor_id,
    actor_name,
    actor_email,
    actor_active_role,
    operation,
    target_type,
    target_id,
    outcome,
    metadata,
    request_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id, actor_id, actor_name, actor_email, actor_active_role, operation, target_type, target_id, outcome, metadata, request_id, created_at;

-- name: ListAuditLogs :many
SELECT id, actor_id, actor_name, actor_email, actor_active_role, operation, target_type, target_id, outcome, metadata, request_id, created_at
FROM audit_logs
WHERE (sqlc.narg(outcome)::text IS NULL OR outcome = sqlc.narg(outcome)::text)
  AND (sqlc.narg(operation_like)::text IS NULL OR operation LIKE sqlc.narg(operation_like)::text ESCAPE '\')
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR actor_name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR actor_email ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR operation ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR target_type ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR target_id ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  )
  AND (sqlc.narg(from_ts)::timestamptz IS NULL OR created_at >= sqlc.narg(from_ts)::timestamptz)
  AND (sqlc.narg(to_ts)::timestamptz IS NULL OR created_at <= sqlc.narg(to_ts)::timestamptz)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_limit)
OFFSET sqlc.arg(page_offset);

-- name: CountAuditLogs :one
SELECT count(*)::bigint
FROM audit_logs
WHERE (sqlc.narg(outcome)::text IS NULL OR outcome = sqlc.narg(outcome)::text)
  AND (sqlc.narg(operation_like)::text IS NULL OR operation LIKE sqlc.narg(operation_like)::text ESCAPE '\')
  AND (
      sqlc.narg(search_like)::text IS NULL
      OR actor_name ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR actor_email ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR operation ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR target_type ILIKE sqlc.narg(search_like)::text ESCAPE '\'
      OR target_id ILIKE sqlc.narg(search_like)::text ESCAPE '\'
  )
  AND (sqlc.narg(from_ts)::timestamptz IS NULL OR created_at >= sqlc.narg(from_ts)::timestamptz)
  AND (sqlc.narg(to_ts)::timestamptz IS NULL OR created_at <= sqlc.narg(to_ts)::timestamptz);
