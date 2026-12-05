-- name: ListFaculties :many
SELECT id, name, created_at, updated_at
FROM faculties
ORDER BY name ASC;

-- name: GetFacultyByID :one
SELECT id, name, created_at, updated_at
FROM faculties
WHERE id = $1;

-- name: GetFacultyByName :one
SELECT id, name, created_at, updated_at
FROM faculties
WHERE name = $1;

-- name: CreateFaculty :one
INSERT INTO faculties (name)
VALUES ($1)
RETURNING id, name, created_at, updated_at;

-- name: UpdateFaculty :one
UPDATE faculties
SET name = $2, updated_at = now()
WHERE id = $1
RETURNING id, name, created_at, updated_at;

-- name: CountFacultyDepartments :one
SELECT COUNT(*) FROM departments WHERE faculty_id = $1;

-- name: DeleteFaculty :execrows
DELETE FROM faculties WHERE id = $1;

-- name: ListDepartments :many
SELECT
  d.id, d.faculty_id, d.name, d.hod_user_id, d.years_of_study,
  CASE WHEN d.hod_user_id IS NOT NULL THEN CONCAT(u.first_name, ' ', u.last_name) ELSE NULL END AS hod_name,
  d.created_at, d.updated_at
FROM departments d
LEFT JOIN users u ON d.hod_user_id = u.id
WHERE (sqlc.narg(faculty_id)::uuid IS NULL OR d.faculty_id = sqlc.narg(faculty_id)::uuid)
ORDER BY d.name ASC;

-- name: GetDepartmentByID :one
SELECT
  d.id, d.faculty_id, d.name, d.hod_user_id, d.years_of_study,
  CASE WHEN d.hod_user_id IS NOT NULL THEN CONCAT(u.first_name, ' ', u.last_name) ELSE NULL END AS hod_name,
  d.created_at, d.updated_at
FROM departments d
LEFT JOIN users u ON d.hod_user_id = u.id
WHERE d.id = $1;

-- name: GetDepartmentByHODUserID :one
SELECT
  d.id, d.faculty_id, d.name, d.hod_user_id, d.years_of_study,
  d.created_at, d.updated_at
FROM departments d
WHERE d.hod_user_id = $1
LIMIT 1;

-- name: DepartmentNameExistsInFaculty :one
SELECT EXISTS(
  SELECT 1 FROM departments
  WHERE faculty_id = $1 AND name = $2 AND (sqlc.narg(exclude_id)::uuid IS NULL OR id != sqlc.narg(exclude_id)::uuid)
);

-- name: CreateDepartment :one
INSERT INTO departments (faculty_id, name, years_of_study)
VALUES ($1, $2, $3)
RETURNING id, faculty_id, name, hod_user_id, years_of_study, created_at, updated_at;

-- name: UpdateDepartment :one
UPDATE departments
SET name = $2, hod_user_id = $3, years_of_study = $4, updated_at = now()
WHERE id = $1
RETURNING id, faculty_id, name, hod_user_id, years_of_study, created_at, updated_at;

-- name: AssignDepartmentHOD :one
UPDATE departments
SET hod_user_id = $2, updated_at = now()
WHERE id = $1
RETURNING id, faculty_id, name, hod_user_id, years_of_study, created_at, updated_at;

-- name: CountDepartmentCourses :one
SELECT COUNT(*) FROM courses WHERE department_id = $1;

-- name: DeleteDepartment :execrows
DELETE FROM departments WHERE id = $1;

-- name: ListVenues :many
SELECT id, name, lat, lng, radius_m, qr_secret, created_at, updated_at
FROM venues
ORDER BY name ASC;

-- name: GetVenueByID :one
SELECT id, name, lat, lng, radius_m, qr_secret, created_at, updated_at
FROM venues
WHERE id = $1;

-- name: VenueNameExists :one
SELECT EXISTS(
  SELECT 1 FROM venues
  WHERE name = $1 AND (sqlc.narg(exclude_id)::uuid IS NULL OR id != sqlc.narg(exclude_id)::uuid)
);

-- name: CreateVenue :one
INSERT INTO venues (name, lat, lng, radius_m, qr_secret)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, name, lat, lng, radius_m, qr_secret, created_at, updated_at;

-- name: UpdateVenue :one
UPDATE venues
SET name = $2, lat = $3, lng = $4, radius_m = $5, updated_at = now()
WHERE id = $1
RETURNING id, name, lat, lng, radius_m, qr_secret, created_at, updated_at;

-- name: CountVenueClasses :one
SELECT COUNT(*) FROM classes WHERE venue_id = $1;

-- name: DeleteVenue :execrows
DELETE FROM venues WHERE id = $1;

-- name: GetSchoolSettings :one
SELECT id, attendance_threshold_pct, count_late_as_present, count_excused_as_present,
  lecturer_correction_window_days, default_session_duration_mins, gps_leniency_m,
  location_retention_days, updated_at
FROM school_settings
WHERE id = 1;

-- name: UpdateSchoolSettings :one
UPDATE school_settings
SET
  attendance_threshold_pct = COALESCE(sqlc.narg(attendance_threshold_pct), attendance_threshold_pct),
  count_late_as_present = COALESCE(sqlc.narg(count_late_as_present), count_late_as_present),
  count_excused_as_present = COALESCE(sqlc.narg(count_excused_as_present), count_excused_as_present),
  lecturer_correction_window_days = COALESCE(sqlc.narg(lecturer_correction_window_days), lecturer_correction_window_days),
  default_session_duration_mins = COALESCE(sqlc.narg(default_session_duration_mins), default_session_duration_mins),
  gps_leniency_m = COALESCE(sqlc.narg(gps_leniency_m), gps_leniency_m),
  location_retention_days = COALESCE(sqlc.narg(location_retention_days), location_retention_days),
  updated_at = now()
WHERE id = 1
RETURNING id, attendance_threshold_pct, count_late_as_present, count_excused_as_present,
  lecturer_correction_window_days, default_session_duration_mins, gps_leniency_m,
  location_retention_days, updated_at;

-- name: CreateAcademicSession :one
INSERT INTO sessions (year, semester, start_date, end_date, is_active)
VALUES ($1, $2, $3, $4, FALSE)
RETURNING id, year, semester, start_date, end_date, is_active, created_at, updated_at;

-- name: GetAcademicSessionByYearSemester :one
SELECT id, year, semester, start_date, end_date, is_active, created_at, updated_at
FROM sessions
WHERE year = $1 AND semester = $2;

-- name: GetAcademicSessionByID :one
SELECT id, year, semester, start_date, end_date, is_active, created_at, updated_at
FROM sessions
WHERE id = $1;

-- name: ListAcademicSessions :many
SELECT id, year, semester, start_date, end_date, is_active, created_at, updated_at
FROM sessions
ORDER BY year DESC, semester DESC;

-- name: GetActiveAcademicSession :one
SELECT id, year, semester, start_date, end_date, is_active, created_at, updated_at
FROM sessions
WHERE is_active = TRUE
LIMIT 1;

-- name: DeactivateOtherAcademicSessions :exec
UPDATE sessions SET is_active = FALSE WHERE id != $1;

-- name: ActivateAcademicSession :one
UPDATE sessions SET is_active = TRUE, updated_at = now()
WHERE id = $1
RETURNING id, year, semester, start_date, end_date, is_active, created_at, updated_at;

-- name: UpdateStudentLevelsForSessionYear :exec
UPDATE profiles p
SET
  level = LEAST(
    GREATEST(
      ((sqlc.arg(session_year)::int - COALESCE(u.enrollment_year, EXTRACT(YEAR FROM u.created_at)::int)) + 1) * 100,
      100
    ),
    COALESCE((SELECT d.years_of_study FROM departments d WHERE d.id = p.department_id), 4) * 100
  ),
  updated_at = now()
FROM users u
WHERE p.user_id = u.id
  AND u.role = 'STUDENT';

-- name: DeleteAcademicSession :execrows
DELETE FROM sessions WHERE id = $1;
