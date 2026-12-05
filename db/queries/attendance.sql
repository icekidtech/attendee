-- name: AcquireSessionLedgerLock :exec
SELECT pg_advisory_xact_lock(hashtext($1::text));

-- name: CreateAttendanceSession :one
INSERT INTO attendance_sessions (
  class_id, opened_by, opens_at, closes_at, session_code_hash, status, late_after_mins, scheduled_for
) VALUES (
  $1, $2, $3, $4, $5, 'OPEN', $6, $7
)
RETURNING id, class_id, opened_by, opens_at, closes_at, session_code_hash, status, late_after_mins, scheduled_for, closed_at, closed_by, created_at, updated_at;

-- name: GetAttendanceSessionByID :one
SELECT
  s.id, s.class_id, s.opened_by, s.opens_at, s.closes_at, s.session_code_hash, s.status,
  s.late_after_mins, s.scheduled_for, s.closed_at, s.closed_by, s.created_at, s.updated_at,
  cl.course_id, cl.lecturer_id, cl.venue_id, cl.title AS class_title, cl.semester,
  c.department_id, c.code AS course_code, c.title AS course_title
FROM attendance_sessions s
JOIN classes cl ON s.class_id = cl.id
JOIN courses c ON cl.course_id = c.id
WHERE s.id = $1;

-- name: GetAttendanceSessionForUpdate :one
SELECT
  s.id, s.class_id, s.opened_by, s.opens_at, s.closes_at, s.session_code_hash, s.status,
  s.late_after_mins, s.scheduled_for, s.closed_at, s.closed_by, s.created_at, s.updated_at,
  cl.course_id, cl.lecturer_id, cl.venue_id, c.department_id
FROM attendance_sessions s
JOIN classes cl ON s.class_id = cl.id
JOIN courses c ON cl.course_id = c.id
WHERE s.id = $1
FOR UPDATE OF s;

-- name: HasOpenSessionForClass :one
SELECT EXISTS(
  SELECT 1 FROM attendance_sessions
  WHERE class_id = $1 AND status = 'OPEN'
);

-- name: ListClassAttendanceSessions :many
SELECT id, class_id, opened_by, opens_at, closes_at, status, late_after_mins, scheduled_for, closed_at, closed_by, created_at, updated_at
FROM attendance_sessions
WHERE class_id = $1
ORDER BY opens_at DESC;

-- name: CloseAttendanceSession :one
UPDATE attendance_sessions
SET status = 'CLOSED', closed_at = $2, closed_by = $3, updated_at = now()
WHERE id = $1
RETURNING id, class_id, opened_by, opens_at, closes_at, session_code_hash, status, late_after_mins, scheduled_for, closed_at, closed_by, created_at, updated_at;

-- name: ListExpiredOpenSessionIDs :many
SELECT id
FROM attendance_sessions
WHERE status = 'OPEN'
  AND closes_at + ($1::int * INTERVAL '1 minute') <= now()
ORDER BY closes_at ASC;

-- name: GetLatestAttendanceRowHash :one
SELECT row_hash
FROM attendance_ledger
WHERE session_id = $1
ORDER BY seq DESC
LIMIT 1;

-- name: AppendAttendanceLedger :one
INSERT INTO attendance_ledger (
  id, session_id, student_id, entry_type, status, corrects_id, reason,
  actor_id, actor_role, source, device_id, lat, lng,
  client_timestamp, idempotency_key, prev_hash, row_hash, created_at
) VALUES (
  $1, $2, $3, $4, $5, $6, $7,
  $8, $9, $10, $11, $12, $13,
  $14, $15, $16, $17, $18
)
RETURNING seq, id, session_id, student_id, entry_type, status, corrects_id, reason,
  actor_id, actor_role, source, device_id, lat, lng, client_timestamp, idempotency_key,
  prev_hash, row_hash, created_at;

-- name: IsLedgerEntryVoided :one
SELECT EXISTS(
  SELECT 1 FROM attendance_ledger
  WHERE corrects_id = $1 AND entry_type = 'VOID'
);

-- name: GetAttendanceLedgerEntryByID :one
SELECT
  al.seq, al.id, al.session_id, al.student_id, al.entry_type, al.status, al.corrects_id, al.reason,
  al.actor_id, al.actor_role, al.source, al.device_id, al.lat, al.lng,
  al.client_timestamp, al.idempotency_key, al.prev_hash, al.row_hash, al.created_at,
  s.class_id, s.opens_at, s.closes_at, s.status AS session_status,
  cl.lecturer_id, c.department_id
FROM attendance_ledger al
JOIN attendance_sessions s ON al.session_id = s.id
JOIN classes cl ON s.class_id = cl.id
JOIN courses c ON cl.course_id = c.id
WHERE al.id = $1;

-- name: GetAttendanceLedgerByIdempotencyKey :one
SELECT
  seq, id, session_id, student_id, entry_type, status, corrects_id, reason,
  actor_id, actor_role, source, device_id, lat, lng, client_timestamp, idempotency_key,
  prev_hash, row_hash, created_at
FROM attendance_ledger
WHERE session_id = $1 AND actor_id = $2 AND idempotency_key = $3
LIMIT 1;

-- name: HasStudentCheckedIn :one
SELECT EXISTS(
  SELECT 1 FROM attendance_ledger
  WHERE session_id = $1 AND student_id = $2 AND entry_type = 'CHECK_IN'
);

-- name: DeviceUsedByOtherStudentInSession :one
SELECT EXISTS(
  SELECT 1 FROM attendance_ledger
  WHERE session_id = $1
    AND device_id = $2
    AND entry_type = 'CHECK_IN'
    AND student_id != $3
);

-- name: ListSessionLedgerCursor :many
SELECT
  al.seq, al.id, al.session_id, al.student_id, al.entry_type, al.status, al.corrects_id, al.reason,
  al.actor_id, al.actor_role, al.source, al.device_id, al.lat, al.lng,
  al.client_timestamp, al.idempotency_key, al.prev_hash, al.row_hash, al.created_at,
  CONCAT(stu.first_name, ' ', stu.last_name) AS student_name,
  stu.matric_no AS student_matric_no,
  CONCAT(act.first_name, ' ', act.last_name) AS actor_name
FROM attendance_ledger al
JOIN users stu ON al.student_id = stu.id
JOIN users act ON al.actor_id = act.id
WHERE al.session_id = sqlc.arg(session_id)
  AND (sqlc.narg(cursor_seq)::bigint IS NULL OR al.seq > sqlc.narg(cursor_seq)::bigint)
ORDER BY al.seq ASC
LIMIT sqlc.arg(page_limit);

-- name: ListAllSessionLedgerAsc :many
SELECT
  seq, id, session_id, student_id, entry_type, status, corrects_id, reason,
  actor_id, actor_role, source, device_id, lat, lng, client_timestamp, idempotency_key,
  prev_hash, row_hash, created_at
FROM attendance_ledger
WHERE session_id = $1
ORDER BY seq ASC;

-- name: GetSessionLiveStats :one
SELECT
  (SELECT COUNT(*) FROM current_enrolments ce WHERE ce.class_id = $2) AS total_enrolled,
  (SELECT COUNT(*) FROM current_attendance_status cas WHERE cas.session_id = $1 AND cas.status = 'PRESENT') AS present_count,
  (SELECT COUNT(*) FROM current_attendance_status cas WHERE cas.session_id = $1 AND cas.status = 'LATE') AS late_count,
  (SELECT COUNT(*) FROM current_attendance_status cas WHERE cas.session_id = $1 AND cas.status = 'EXCUSED') AS excused_count,
  (SELECT COUNT(*) FROM current_attendance_status cas WHERE cas.session_id = $1 AND cas.status = 'ABSENT') AS absent_count,
  (SELECT COUNT(*) FROM attendance_ledger al WHERE al.session_id = $1 AND al.entry_type = 'FLAG') AS flag_count;

-- name: ListRandomCheckedInStudentsForSpotCheck :many
SELECT
  cas.student_id, cas.ledger_entry_id, cas.status,
  u.first_name, u.last_name, u.matric_no,
  p.picture_url
FROM current_attendance_status cas
JOIN users u ON cas.student_id = u.id
LEFT JOIN profiles p ON u.id = p.user_id
WHERE cas.session_id = $1
  AND cas.status IN ('PRESENT', 'LATE')
ORDER BY random()
LIMIT $2;

-- name: ListEnrolledStudentsWithoutStatus :many
SELECT ce.student_id
FROM current_enrolments ce
WHERE ce.class_id = $2
  AND NOT EXISTS (
    SELECT 1 FROM current_attendance_status cas
    WHERE cas.session_id = $1 AND cas.student_id = ce.student_id
  );

-- name: GetStudentEffectiveStatusInSession :one
SELECT ledger_entry_id, seq, entry_type, status, created_at
FROM current_attendance_status
WHERE session_id = $1 AND student_id = $2;

-- name: ListStudentAttendanceHistoryCursor :many
SELECT
  cas.session_id, cas.ledger_entry_id, cas.seq, cas.entry_type, cas.status, cas.created_at,
  s.class_id, s.opens_at, s.closes_at, s.status AS session_status,
  c.code AS course_code, c.title AS course_title, cl.semester
FROM current_attendance_status cas
JOIN attendance_sessions s ON cas.session_id = s.id
JOIN classes cl ON s.class_id = cl.id
JOIN courses c ON cl.course_id = c.id
WHERE cas.student_id = sqlc.arg(student_id)
  AND (sqlc.narg(class_id)::uuid IS NULL OR s.class_id = sqlc.narg(class_id)::uuid)
  AND (sqlc.narg(cursor_seq)::bigint IS NULL OR cas.seq < sqlc.narg(cursor_seq)::bigint)
ORDER BY cas.seq DESC
LIMIT sqlc.arg(page_limit);

-- name: ListStudentClassSummaries :many
SELECT
  cl.id AS class_id,
  cl.semester,
  c.id AS course_id,
  c.code AS course_code,
  c.title AS course_title,
  COALESCE(c.attendance_threshold_pct, ss.attendance_threshold_pct) AS threshold_pct,
  COALESCE(c.count_late_as_present, ss.count_late_as_present) AS count_late_as_present,
  COALESCE(c.count_excused_as_present, ss.count_excused_as_present) AS count_excused_as_present,
  COUNT(s.id) FILTER (WHERE s.status = 'CLOSED') AS total_closed_sessions,
  COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'PRESENT') AS present_count,
  COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'LATE') AS late_count,
  COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'EXCUSED') AS excused_count,
  COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND (cas.status = 'ABSENT' OR cas.status IS NULL)) AS absent_count
FROM current_enrolments ce
JOIN classes cl ON ce.class_id = cl.id
JOIN courses c ON cl.course_id = c.id
CROSS JOIN school_settings ss
LEFT JOIN attendance_sessions s ON s.class_id = cl.id
LEFT JOIN current_attendance_status cas ON cas.session_id = s.id AND cas.student_id = ce.student_id
WHERE ce.student_id = $1 AND ss.id = 1
GROUP BY
  cl.id, cl.semester, c.id, c.code, c.title,
  c.attendance_threshold_pct, ss.attendance_threshold_pct,
  c.count_late_as_present, ss.count_late_as_present,
  c.count_excused_as_present, ss.count_excused_as_present
ORDER BY c.code ASC;


-- name: ListStudentOpenEnrolledSessionsWithVenue :many
SELECT
  s.id AS session_id,
  s.class_id,
  s.opens_at,
  s.closes_at,
  cl.title AS class_title,
  cl.semester,
  c.id AS course_id,
  c.code AS course_code,
  c.title AS course_title,
  CONCAT(lect.first_name, ' ', lect.last_name) AS lecturer_name,
  v.id AS venue_id,
  v.name AS venue_name,
  v.lat AS venue_lat,
  v.lng AS venue_lng,
  v.radius_m AS venue_radius_m,
  EXISTS(
    SELECT 1 FROM current_attendance_status cas
    WHERE cas.session_id = s.id AND cas.student_id = ce.student_id
  ) AS already_checked_in
FROM current_enrolments ce
JOIN classes cl ON ce.class_id = cl.id
JOIN courses c ON cl.course_id = c.id
JOIN users lect ON cl.lecturer_id = lect.id
JOIN venues v ON cl.venue_id = v.id
JOIN attendance_sessions s ON s.class_id = cl.id
WHERE ce.student_id = $1
  AND s.status = 'OPEN'
  AND now() >= s.opens_at
  AND now() <= s.closes_at
  AND v.lat IS NOT NULL
  AND v.lng IS NOT NULL
ORDER BY s.opens_at DESC;
