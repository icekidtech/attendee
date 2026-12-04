-- name: GetClassReportMeta :one
SELECT
  cl.id AS class_id, cl.title AS class_title, cl.semester, cl.schedule,
  cl.lecturer_id, CONCAT(u.first_name, ' ', u.last_name) AS lecturer_name,
  c.id AS course_id, c.code AS course_code, c.title AS course_title, c.department_id,
  d.name AS department_name,
  COALESCE(c.attendance_threshold_pct, ss.attendance_threshold_pct) AS threshold_pct,
  COALESCE(c.count_late_as_present, ss.count_late_as_present) AS count_late_as_present,
  COALESCE(c.count_excused_as_present, ss.count_excused_as_present) AS count_excused_as_present,
  (SELECT COUNT(*) FROM attendance_sessions s WHERE s.class_id = cl.id AND s.status = 'CLOSED') AS closed_sessions,
  (SELECT COUNT(*) FROM attendance_sessions s WHERE s.class_id = cl.id) AS total_sessions,
  (SELECT COUNT(*) FROM current_enrolments ce WHERE ce.class_id = cl.id) AS total_enrolled
FROM classes cl
JOIN courses c ON cl.course_id = c.id
JOIN departments d ON c.department_id = d.id
JOIN users u ON cl.lecturer_id = u.id
CROSS JOIN school_settings ss
WHERE cl.id = $1 AND ss.id = 1;

-- name: GetClassStudentAttendanceStats :many
SELECT
  u.id AS student_id,
  u.first_name,
  u.last_name,
  u.matric_no,
  u.email,
  COUNT(s.id) FILTER (WHERE s.status = 'CLOSED') AS total_closed_sessions,
  COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'PRESENT') AS present_count,
  COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'LATE') AS late_count,
  COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'EXCUSED') AS excused_count,
  COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND (cas.status = 'ABSENT' OR cas.status IS NULL)) AS absent_count
FROM current_enrolments ce
JOIN users u ON ce.student_id = u.id
LEFT JOIN attendance_sessions s ON s.class_id = ce.class_id
LEFT JOIN current_attendance_status cas ON cas.session_id = s.id AND cas.student_id = u.id
WHERE ce.class_id = $1
GROUP BY u.id, u.first_name, u.last_name, u.matric_no, u.email
ORDER BY u.last_name ASC, u.first_name ASC;

-- name: GetClassSessionBreakdown :many
SELECT
  s.id AS session_id,
  s.opens_at,
  s.closes_at,
  s.status,
  COUNT(cas.student_id) FILTER (WHERE cas.status = 'PRESENT') AS present_count,
  COUNT(cas.student_id) FILTER (WHERE cas.status = 'LATE') AS late_count,
  COUNT(cas.student_id) FILTER (WHERE cas.status = 'EXCUSED') AS excused_count,
  COUNT(cas.student_id) FILTER (WHERE cas.status = 'ABSENT') AS absent_count,
  (SELECT COUNT(*) FROM attendance_ledger al WHERE al.session_id = s.id AND al.entry_type = 'FLAG') AS flag_count
FROM attendance_sessions s
LEFT JOIN current_attendance_status cas ON cas.session_id = s.id
WHERE s.class_id = $1
GROUP BY s.id, s.opens_at, s.closes_at, s.status
ORDER BY s.opens_at DESC;

-- name: GetDepartmentCourseStats :many
SELECT
  c.id AS course_id,
  c.code AS course_code,
  c.title AS course_title,
  COUNT(DISTINCT cl.id) AS class_count,
  COUNT(DISTINCT ce.student_id) AS enrolled_students,
  COUNT(DISTINCT s.id) FILTER (WHERE s.status = 'CLOSED') AS closed_sessions,
  COUNT(cas.ledger_entry_id) FILTER (
    WHERE s.status = 'CLOSED'
      AND (
        cas.status = 'PRESENT'
        OR (cas.status = 'LATE' AND COALESCE(c.count_late_as_present, ss.count_late_as_present))
        OR (cas.status = 'EXCUSED' AND COALESCE(c.count_excused_as_present, ss.count_excused_as_present))
      )
  ) AS attended_marks,
  COUNT(cas.ledger_entry_id) FILTER (WHERE s.status = 'CLOSED') AS total_marks
FROM courses c
CROSS JOIN school_settings ss
LEFT JOIN classes cl ON cl.course_id = c.id
LEFT JOIN current_enrolments ce ON ce.class_id = cl.id
LEFT JOIN attendance_sessions s ON s.class_id = cl.id
LEFT JOIN current_attendance_status cas ON cas.session_id = s.id
WHERE c.department_id = $1 AND ss.id = 1
GROUP BY c.id, c.code, c.title, c.count_late_as_present, c.count_excused_as_present, ss.count_late_as_present, ss.count_excused_as_present
ORDER BY c.code ASC;

-- name: GetDepartmentLecturerClasses :many
SELECT
  u.id AS lecturer_id,
  CONCAT(u.first_name, ' ', u.last_name) AS lecturer_name,
  u.email AS lecturer_email,
  cl.id AS class_id,
  cl.semester,
  cl.schedule,
  c.code AS course_code,
  COUNT(DISTINCT s.id) AS opened_sessions,
  COUNT(DISTINCT s.id) FILTER (WHERE s.status = 'CLOSED') AS closed_sessions,
  (SELECT COUNT(*) FROM current_enrolments ce WHERE ce.class_id = cl.id) AS enrolled_count
FROM classes cl
JOIN courses c ON cl.course_id = c.id
JOIN users u ON cl.lecturer_id = u.id
LEFT JOIN attendance_sessions s ON s.class_id = cl.id
WHERE c.department_id = $1
GROUP BY u.id, u.first_name, u.last_name, u.email, cl.id, cl.semester, cl.schedule, c.code
ORDER BY u.last_name ASC, c.code ASC;

-- name: GetSchoolOverviewCounts :one
SELECT
  (SELECT COUNT(*) FROM faculties) AS total_faculties,
  (SELECT COUNT(*) FROM departments) AS total_departments,
  (SELECT COUNT(*) FROM courses) AS total_courses,
  (SELECT COUNT(*) FROM classes) AS total_classes,
  (SELECT COUNT(*) FROM users WHERE role = 'STUDENT' AND is_active = TRUE) AS total_students,
  (SELECT COUNT(*) FROM users WHERE role IN ('LECTURER', 'HOD') AND is_active = TRUE) AS total_lecturers,
  (SELECT COUNT(*) FROM attendance_sessions) AS total_sessions,
  (SELECT COUNT(*) FROM attendance_sessions WHERE status = 'CLOSED') AS closed_sessions,
  (SELECT COUNT(*) FROM attendance_ledger WHERE entry_type = 'FLAG') AS total_flags,
  (SELECT COUNT(*) FROM attendance_ledger WHERE entry_type IN ('CORRECTION', 'VOID')) AS total_corrections_voids;

-- name: GetSchoolDepartmentBreakdown :many
SELECT
  d.id AS department_id,
  d.name AS department_name,
  f.id AS faculty_id,
  f.name AS faculty_name,
  COUNT(DISTINCT c.id) AS course_count,
  COUNT(DISTINCT cl.id) AS class_count,
  COUNT(DISTINCT s.id) FILTER (WHERE s.status = 'CLOSED') AS closed_sessions,
  COUNT(cas.ledger_entry_id) FILTER (
    WHERE s.status = 'CLOSED'
      AND (
        cas.status = 'PRESENT'
        OR (cas.status = 'LATE' AND COALESCE(c.count_late_as_present, ss.count_late_as_present))
        OR (cas.status = 'EXCUSED' AND COALESCE(c.count_excused_as_present, ss.count_excused_as_present))
      )
  ) AS attended_marks,
  COUNT(cas.ledger_entry_id) FILTER (WHERE s.status = 'CLOSED') AS total_marks
FROM departments d
JOIN faculties f ON d.faculty_id = f.id
CROSS JOIN school_settings ss
LEFT JOIN courses c ON c.department_id = d.id
LEFT JOIN classes cl ON cl.course_id = c.id
LEFT JOIN attendance_sessions s ON s.class_id = cl.id
LEFT JOIN current_attendance_status cas ON cas.session_id = s.id
WHERE ss.id = 1
GROUP BY d.id, d.name, f.id, f.name
ORDER BY f.name ASC, d.name ASC;
