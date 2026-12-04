-- name: ListCourses :many
SELECT id, department_id, code, title, created_at, updated_at, attendance_threshold_pct, count_late_as_present, count_excused_as_present
FROM courses
WHERE (sqlc.narg(department_id)::uuid IS NULL OR department_id = sqlc.narg(department_id)::uuid)
ORDER BY code ASC;

-- name: GetCourseByID :one
SELECT id, department_id, code, title, created_at, updated_at, attendance_threshold_pct, count_late_as_present, count_excused_as_present
FROM courses
WHERE id = $1;

-- name: CourseCodeExistsInDepartment :one
SELECT EXISTS(
  SELECT 1 FROM courses
  WHERE department_id = $1 AND code = $2 AND (sqlc.narg(exclude_id)::uuid IS NULL OR id != sqlc.narg(exclude_id)::uuid)
);

-- name: CreateCourse :one
INSERT INTO courses (
  department_id, code, title, attendance_threshold_pct, count_late_as_present, count_excused_as_present
) VALUES (
  $1, $2, $3, $4, $5, $6
)
RETURNING id, department_id, code, title, created_at, updated_at, attendance_threshold_pct, count_late_as_present, count_excused_as_present;

-- name: UpdateCourse :one
UPDATE courses
SET
  code = $2,
  title = $3,
  attendance_threshold_pct = $4,
  count_late_as_present = $5,
  count_excused_as_present = $6,
  updated_at = now()
WHERE id = $1
RETURNING id, department_id, code, title, created_at, updated_at, attendance_threshold_pct, count_late_as_present, count_excused_as_present;

-- name: CountCourseClasses :one
SELECT COUNT(*) FROM classes WHERE course_id = $1;

-- name: DeleteCourse :execrows
DELETE FROM courses WHERE id = $1;
