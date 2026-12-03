-- name: CreateClass :one
INSERT INTO classes (course_id, lecturer_id, venue_id, title, semester, schedule)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, course_id, lecturer_id, venue_id, title, semester, schedule, created_at, updated_at;

-- name: UpdateClass :one
UPDATE classes
SET
  lecturer_id = COALESCE(sqlc.narg(lecturer_id)::uuid, lecturer_id),
  venue_id = sqlc.arg(venue_id),
  title = sqlc.arg(title),
  semester = COALESCE(sqlc.narg(semester)::text, semester),
  schedule = COALESCE(NULLIF(sqlc.narg(schedule)::text, '')::jsonb, schedule),
  updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING id, course_id, lecturer_id, venue_id, title, semester, schedule, created_at, updated_at;

-- name: GetClassDetailByID :one
SELECT
  cl.id, cl.course_id, cl.lecturer_id, cl.venue_id, cl.title, cl.semester, cl.schedule,
  cl.created_at, cl.updated_at,
  c.department_id, c.code AS course_code, c.title AS course_title,
  CONCAT(u.first_name, ' ', u.last_name) AS lecturer_name,
  v.name AS venue_name
FROM classes cl
JOIN courses c ON cl.course_id = c.id
JOIN users u ON cl.lecturer_id = u.id
LEFT JOIN venues v ON cl.venue_id = v.id
WHERE cl.id = $1;

-- name: ListClasses :many
SELECT
  cl.id, cl.course_id, cl.lecturer_id, cl.venue_id, cl.title, cl.semester, cl.schedule,
  cl.created_at, cl.updated_at,
  c.department_id, c.code AS course_code, c.title AS course_title,
  CONCAT(u.first_name, ' ', u.last_name) AS lecturer_name,
  v.name AS venue_name
FROM classes cl
JOIN courses c ON cl.course_id = c.id
JOIN users u ON cl.lecturer_id = u.id
LEFT JOIN venues v ON cl.venue_id = v.id
WHERE (sqlc.narg(department_id)::uuid IS NULL OR c.department_id = sqlc.narg(department_id)::uuid)
  AND (sqlc.narg(lecturer_id)::uuid IS NULL OR cl.lecturer_id = sqlc.narg(lecturer_id)::uuid)
  AND (sqlc.narg(course_id)::uuid IS NULL OR cl.course_id = sqlc.narg(course_id)::uuid)
  AND (sqlc.narg(semester)::text IS NULL OR cl.semester = sqlc.narg(semester)::text)
ORDER BY cl.created_at DESC;

-- name: ListEnrolledClassesForStudent :many
SELECT
  cl.id, cl.course_id, cl.lecturer_id, cl.venue_id, cl.title, cl.semester, cl.schedule,
  cl.created_at, cl.updated_at,
  c.department_id, c.code AS course_code, c.title AS course_title,
  CONCAT(u.first_name, ' ', u.last_name) AS lecturer_name,
  v.name AS venue_name
FROM current_enrolments ce
JOIN classes cl ON ce.class_id = cl.id
JOIN courses c ON cl.course_id = c.id
JOIN users u ON cl.lecturer_id = u.id
LEFT JOIN venues v ON cl.venue_id = v.id
WHERE ce.student_id = $1
ORDER BY cl.created_at DESC;

-- name: AppendEnrolmentLedger :one
INSERT INTO enrolment_ledger (class_id, student_id, action, actor_id, reason)
VALUES ($1, $2, $3, $4, $5)
RETURNING seq, id, class_id, student_id, action, actor_id, reason, created_at;

-- name: IsStudentEnrolled :one
SELECT EXISTS(
  SELECT 1 FROM current_enrolments
  WHERE class_id = $1 AND student_id = $2
);

-- name: CountClassEnrolments :one
SELECT COUNT(*) FROM current_enrolments WHERE class_id = $1;

-- name: ListClassEnrolments :many
SELECT
  ce.class_id, ce.student_id, ce.seq, ce.actor_id, ce.created_at AS enrolled_at,
  u.first_name, u.last_name, u.other_names, u.email, u.matric_no, u.is_active
FROM current_enrolments ce
JOIN users u ON ce.student_id = u.id
WHERE ce.class_id = $1
ORDER BY u.last_name ASC, u.first_name ASC;

-- name: ListEnrolmentHistory :many
SELECT
  el.seq, el.id, el.class_id, el.student_id, el.action, el.actor_id, el.reason, el.created_at,
  u.first_name, u.last_name, u.email, u.matric_no
FROM enrolment_ledger el
JOIN users u ON el.student_id = u.id
WHERE el.class_id = $1
ORDER BY el.seq DESC;
