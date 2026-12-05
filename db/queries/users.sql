-- name: GetProfileByUserID :one
SELECT user_id, phone, faculty_id, department_id, level, picture_url, completed_at, created_at, updated_at
FROM profiles
WHERE user_id = $1;

-- name: EnsureProfile :one
INSERT INTO profiles (user_id)
VALUES ($1)
ON CONFLICT (user_id) DO UPDATE SET user_id = profiles.user_id
RETURNING user_id, phone, faculty_id, department_id, level, picture_url, completed_at, created_at, updated_at;

-- name: UpdateProfilePhone :one
INSERT INTO profiles (user_id, phone)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE
SET phone = EXCLUDED.phone, updated_at = now()
RETURNING user_id, phone, faculty_id, department_id, level, picture_url, completed_at, created_at, updated_at;

-- name: UpsertProfileBio :one
INSERT INTO profiles (user_id, phone, faculty_id, department_id, level, completed_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id) DO UPDATE
SET
  phone = EXCLUDED.phone,
  faculty_id = EXCLUDED.faculty_id,
  department_id = EXCLUDED.department_id,
  level = EXCLUDED.level,
  completed_at = COALESCE(profiles.completed_at, EXCLUDED.completed_at),
  updated_at = now()
RETURNING user_id, phone, faculty_id, department_id, level, picture_url, completed_at, created_at, updated_at;

-- name: UpdateProfilePicture :one
INSERT INTO profiles (user_id, picture_url, completed_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO UPDATE
SET
  picture_url = EXCLUDED.picture_url,
  completed_at = COALESCE(profiles.completed_at, EXCLUDED.completed_at),
  updated_at = now()
RETURNING user_id, phone, faculty_id, department_id, level, picture_url, completed_at, created_at, updated_at;

-- name: MarkProfileCompleted :one
UPDATE profiles
SET completed_at = COALESCE(completed_at, now()), updated_at = now()
WHERE user_id = $1
RETURNING user_id, phone, faculty_id, department_id, level, picture_url, completed_at, created_at, updated_at;

-- name: GetActiveDeviceByUser :one
SELECT id, user_id, device_id, device_name, platform, is_active, registered_at, revoked_at
FROM user_devices
WHERE user_id = $1 AND is_active = TRUE;

-- name: DeactivateUserDevices :exec
UPDATE user_devices
SET is_active = FALSE, revoked_at = now()
WHERE user_id = $1 AND is_active = TRUE;

-- name: RegisterUserDevice :one
INSERT INTO user_devices (user_id, device_id, device_name, platform, is_active)
VALUES ($1, $2, $3, $4, TRUE)
RETURNING id, user_id, device_id, device_name, platform, is_active, registered_at, revoked_at;

-- name: ListLecturers :many
SELECT
  u.id, u.role, u.first_name, u.last_name, u.other_names, u.email, u.is_active, u.created_at, u.updated_at,
  p.department_id, d.name AS department_name, p.faculty_id, p.phone
FROM users u
LEFT JOIN profiles p ON u.id = p.user_id
LEFT JOIN departments d ON p.department_id = d.id
WHERE u.role IN ('LECTURER', 'HOD')
  AND (sqlc.narg(department_id)::uuid IS NULL OR p.department_id = sqlc.narg(department_id)::uuid)
ORDER BY u.last_name ASC, u.first_name ASC;

-- name: GetUserByIdentifier :one
SELECT id, role, first_name, last_name, other_names, email, matric_no, is_active, created_at, updated_at
FROM users
WHERE matric_no = $1 OR email = $1;


-- name: AdminUpdateStudentProfile :one
INSERT INTO profiles (user_id, faculty_id, department_id, level)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id) DO UPDATE
SET
  faculty_id = EXCLUDED.faculty_id,
  department_id = EXCLUDED.department_id,
  level = EXCLUDED.level,
  updated_at = now()
RETURNING user_id, phone, faculty_id, department_id, level, picture_url, completed_at, created_at, updated_at;

-- name: ListStudents :many
SELECT
  u.id, u.first_name, u.last_name, u.other_names, u.email, u.matric_no, u.is_active,
  u.enrollment_year, u.created_at,
  p.faculty_id, p.department_id, d.name AS department_name, p.level, p.completed_at
FROM users u
LEFT JOIN profiles p ON u.id = p.user_id
LEFT JOIN departments d ON p.department_id = d.id
WHERE u.role = 'STUDENT'
  AND (sqlc.narg(department_id)::uuid IS NULL OR p.department_id = sqlc.narg(department_id)::uuid)
  AND (sqlc.narg(level)::int IS NULL OR p.level = sqlc.narg(level)::int)
  AND (sqlc.narg(matric_no)::text IS NULL OR u.matric_no = sqlc.narg(matric_no)::text)
  AND (sqlc.narg(email)::text IS NULL OR lower(u.email::text) = lower(sqlc.narg(email)::text))
  AND (
    sqlc.narg(q)::text IS NULL
    OR u.matric_no ILIKE '%' || sqlc.narg(q)::text || '%'
    OR u.email::text ILIKE '%' || sqlc.narg(q)::text || '%'
    OR CONCAT_WS(' ', u.first_name, u.last_name, u.other_names) ILIKE '%' || sqlc.narg(q)::text || '%'
  )
ORDER BY u.last_name ASC, u.first_name ASC
LIMIT sqlc.arg(page_limit);

-- name: UpdateUserEnrollmentYear :exec
UPDATE users
SET enrollment_year = $2, updated_at = now()
WHERE id = $1;
