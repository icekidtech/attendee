-- name: InsertActivityLedger :one
INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, after, reason)
VALUES ($1, $2, $3, $4, NULLIF(sqlc.narg(before)::text, '')::jsonb, NULLIF(sqlc.narg(after)::text, '')::jsonb, $5)
RETURNING seq, id, actor_id, action, entity, entity_id, before, after, reason, created_at;

-- name: InsertRoleLedger :one
INSERT INTO role_ledger (user_id, action, role, department_id, permission_name, actor_id, reason)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING seq, id, user_id, action, role, department_id, permission_name, actor_id, reason, created_at;

-- name: InsertDomainEvent :one
INSERT INTO domain_events (event_type, recipient_user_id, payload)
VALUES ($1, $2, $3)
RETURNING seq, id, event_type, recipient_user_id, payload, created_at;

-- name: ListDomainEventsByRecipient :many
SELECT seq, id, event_type, recipient_user_id, payload, created_at
FROM domain_events
WHERE recipient_user_id = $1
ORDER BY seq DESC
LIMIT $2;

-- name: ListActivityAuditCursor :many
SELECT
  al.seq, al.id, al.actor_id, al.action, al.entity, al.entity_id,
  al.before, al.after, al.reason, al.created_at,
  CONCAT(u.first_name, ' ', u.last_name) AS actor_name,
  u.email AS actor_email,
  u.role AS actor_role
FROM activity_ledger al
LEFT JOIN users u ON al.actor_id = u.id
LEFT JOIN profiles p ON al.actor_id = p.user_id
WHERE (sqlc.narg(actor_id)::uuid IS NULL OR al.actor_id = sqlc.narg(actor_id)::uuid)
  AND (sqlc.narg(entity)::text IS NULL OR al.entity = sqlc.narg(entity)::text)
  AND (sqlc.narg(entity_id)::uuid IS NULL OR al.entity_id = sqlc.narg(entity_id)::uuid)
  AND (sqlc.narg(action)::text IS NULL OR al.action = sqlc.narg(action)::text)
  AND (sqlc.narg(from_ts)::timestamptz IS NULL OR al.created_at >= sqlc.narg(from_ts)::timestamptz)
  AND (sqlc.narg(to_ts)::timestamptz IS NULL OR al.created_at <= sqlc.narg(to_ts)::timestamptz)
  AND (sqlc.narg(department_id)::uuid IS NULL OR p.department_id = sqlc.narg(department_id)::uuid)
  AND (sqlc.narg(cursor_seq)::bigint IS NULL OR al.seq < sqlc.narg(cursor_seq)::bigint)
ORDER BY al.seq DESC
LIMIT sqlc.arg(page_limit);
