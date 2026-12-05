-- name: CreateUser :one
INSERT INTO users (
  role, first_name, last_name, other_names, email, password_hash, matric_no, is_active, enrollment_year
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING id, role, first_name, last_name, other_names, email, password_hash, matric_no, is_active, created_at, updated_at, enrollment_year;

-- name: GetUserByEmail :one
SELECT id, role, first_name, last_name, other_names, email, password_hash, matric_no, is_active, created_at, updated_at, enrollment_year
FROM users
WHERE email = $1;

-- name: GetUserByID :one
SELECT id, role, first_name, last_name, other_names, email, password_hash, matric_no, is_active, created_at, updated_at, enrollment_year
FROM users
WHERE id = $1;

-- name: GetUserByMatricNo :one
SELECT id, role, first_name, last_name, other_names, email, password_hash, matric_no, is_active, created_at, updated_at, enrollment_year
FROM users
WHERE matric_no = $1;

-- name: EmailExistsForOtherUser :one
SELECT EXISTS(SELECT 1 FROM users WHERE email = $1 AND id != $2);

-- name: MatricExists :one
SELECT EXISTS(SELECT 1 FROM users WHERE matric_no = $1);

-- name: UpdateUserDetails :one
UPDATE users
SET
  first_name = COALESCE(sqlc.narg(first_name), first_name),
  last_name = COALESCE(sqlc.narg(last_name), last_name),
  other_names = COALESCE(sqlc.narg(other_names), other_names),
  email = COALESCE(sqlc.narg(email), email),
  updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING id, role, first_name, last_name, other_names, email, password_hash, matric_no, is_active, created_at, updated_at, enrollment_year;

-- name: UpdateUserPassword :exec
UPDATE users
SET password_hash = $2, updated_at = now()
WHERE id = $1;

-- name: SetUserActive :exec
UPDATE users
SET is_active = $2, updated_at = now()
WHERE id = $1;

-- name: ListAdmins :many
SELECT id, role, first_name, last_name, other_names, email, is_active, created_at, updated_at
FROM users
WHERE role = $1 AND is_active = TRUE
ORDER BY created_at DESC;

-- name: GetAdminByID :one
SELECT id, role, first_name, last_name, other_names, email, is_active, created_at, updated_at
FROM users
WHERE id = $1 AND role = $2;

-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (user_id, token_hash, family_id, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING id, user_id, token_hash, family_id, expires_at, revoked_at, replaced_by_id, created_at;

-- name: GetRefreshTokenByHash :one
SELECT id, user_id, token_hash, family_id, expires_at, revoked_at, replaced_by_id, created_at
FROM refresh_tokens
WHERE token_hash = $1;

-- name: RevokeAndReplaceRefreshToken :exec
UPDATE refresh_tokens
SET revoked_at = now(), replaced_by_id = $2
WHERE id = $1;

-- name: RevokeRefreshTokenByHash :exec
UPDATE refresh_tokens
SET revoked_at = now()
WHERE token_hash = $1 AND revoked_at IS NULL;

-- name: RevokeRefreshTokenFamily :exec
UPDATE refresh_tokens
SET revoked_at = now()
WHERE family_id = $1 AND revoked_at IS NULL;

-- name: RevokeAllUserRefreshTokens :exec
UPDATE refresh_tokens
SET revoked_at = now()
WHERE user_id = $1 AND revoked_at IS NULL;

-- name: UpsertPasswordResetToken :exec
INSERT INTO password_reset_tokens (user_id, token, expires_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO UPDATE
SET token = EXCLUDED.token, expires_at = EXCLUDED.expires_at, created_at = now();

-- name: GetValidPasswordResetToken :one
SELECT prt.user_id, u.email, u.role, u.first_name, u.last_name
FROM password_reset_tokens prt
JOIN users u ON prt.user_id = u.id
WHERE prt.token = $1 AND prt.expires_at > now();

-- name: DeletePasswordResetTokenByUser :exec
DELETE FROM password_reset_tokens WHERE user_id = $1;

-- name: CreateInvite :one
INSERT INTO invites (email, role, department_id, token_hash, invited_by, expires_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, email, role, department_id, token_hash, invited_by, expires_at, accepted_at, created_at;

-- name: GetInviteByTokenHash :one
SELECT id, email, role, department_id, token_hash, invited_by, expires_at, accepted_at, created_at
FROM invites
WHERE token_hash = $1;

-- name: MarkInviteAccepted :exec
UPDATE invites
SET accepted_at = now()
WHERE id = $1 AND accepted_at IS NULL;

-- name: ListInvites :many
SELECT
  i.id, i.email, i.role, i.department_id, d.name AS department_name,
  i.invited_by, i.expires_at, i.accepted_at, i.created_at,
  au.id AS accepted_user_id
FROM invites i
LEFT JOIN departments d ON i.department_id = d.id
LEFT JOIN users au ON i.accepted_at IS NOT NULL AND lower(au.email::text) = lower(i.email::text)
WHERE (sqlc.narg(department_id)::uuid IS NULL OR i.department_id = sqlc.narg(department_id)::uuid)
ORDER BY i.created_at DESC;
