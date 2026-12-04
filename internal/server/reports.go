package server

import (
	"database/sql"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/rbac"
)

// ============ Request/Response Types ============

type ClassReportMetaResponse struct {
	ClassID               string `json:"class_id"`
	ClassTitle            string `json:"class_title"`
	Semester              string `json:"semester"`
	LecturerID            string `json:"lecturer_id"`
	LecturerName          string `json:"lecturer_name"`
	CourseID              string `json:"course_id"`
	CourseCode            string `json:"course_code"`
	CourseTitle           string `json:"course_title"`
	DepartmentID          string `json:"department_id"`
	DepartmentName        string `json:"department_name"`
	ThresholdPct          int    `json:"threshold_pct"`
	CountLateAsPresent    bool   `json:"count_late_as_present"`
	CountExcusedAsPresent bool   `json:"count_excused_as_present"`
	ClosedSessions        int64  `json:"closed_sessions"`
	TotalSessions         int64  `json:"total_sessions"`
	TotalEnrolled         int64  `json:"total_enrolled"`
}

type StudentAttendanceStats struct {
	StudentID            string  `json:"student_id"`
	FirstName            string  `json:"first_name"`
	LastName             string  `json:"last_name"`
	MatricNo             string  `json:"matric_no"`
	Email                string  `json:"email"`
	TotalClosedSessions  int64   `json:"total_closed_sessions"`
	PresentCount         int64   `json:"present_count"`
	LateCount            int64   `json:"late_count"`
	ExcusedCount         int64   `json:"excused_count"`
	AbsentCount          int64   `json:"absent_count"`
	AttendancePercentage float64 `json:"attendance_percentage"`
	IsEligible           bool    `json:"is_eligible"`
}

type SessionBreakdownResponse struct {
	SessionID    string    `json:"session_id"`
	OpensAt      time.Time `json:"opens_at"`
	ClosesAt     time.Time `json:"closes_at"`
	Status       string    `json:"status"`
	PresentCount int64     `json:"present_count"`
	LateCount    int64     `json:"late_count"`
	ExcusedCount int64     `json:"excused_count"`
	AbsentCount  int64     `json:"absent_count"`
	FlagCount    int64     `json:"flag_count"`
}

type DepartmentCourseStats struct {
	CourseID         string  `json:"course_id"`
	CourseCode       string  `json:"course_code"`
	CourseTitle      string  `json:"course_title"`
	ClassCount       int64   `json:"class_count"`
	EnrolledStudents int64   `json:"enrolled_students"`
	ClosedSessions   int64   `json:"closed_sessions"`
	AttendedMarks    int64   `json:"attended_marks"`
	TotalMarks       int64   `json:"total_marks"`
	AttendanceRate   float64 `json:"attendance_rate"`
}

type DepartmentLecturerStats struct {
	LecturerID     string `json:"lecturer_id"`
	LecturerName   string `json:"lecturer_name"`
	LecturerEmail  string `json:"lecturer_email"`
	ClassID        string `json:"class_id"`
	Semester       string `json:"semester"`
	CourseCode     string `json:"course_code"`
	OpenedSessions int64  `json:"opened_sessions"`
	ClosedSessions int64  `json:"closed_sessions"`
	EnrolledCount  int64  `json:"enrolled_count"`
}

type SchoolOverviewResponse struct {
	TotalFaculties   int64 `json:"total_faculties"`
	TotalDepartments int64 `json:"total_departments"`
	TotalCourses     int64 `json:"total_courses"`
	TotalClasses     int64 `json:"total_classes"`
	TotalStudents    int64 `json:"total_students"`
	TotalLecturers   int64 `json:"total_lecturers"`
	TotalSessions    int64 `json:"total_sessions"`
	ClosedSessions   int64 `json:"closed_sessions"`
	TotalFlags       int64 `json:"total_flags"`
	TotalCorrections int64 `json:"total_corrections_voids"`
}

type DepartmentBreakdownResponse struct {
	DepartmentID   string  `json:"department_id"`
	DepartmentName string  `json:"department_name"`
	FacultyID      string  `json:"faculty_id"`
	FacultyName    string  `json:"faculty_name"`
	CourseCount    int64   `json:"course_count"`
	ClassCount     int64   `json:"class_count"`
	ClosedSessions int64   `json:"closed_sessions"`
	AttendedMarks  int64   `json:"attended_marks"`
	TotalMarks     int64   `json:"total_marks"`
	AttendanceRate float64 `json:"attendance_rate"`
}

// ============ Routes ============

func reportsRoutes(router fiber.Router, database *db.DB) {
	reportsGroup := router.Group("/reports")

	// Class report (lecturer)
	reportsGroup.Get("/classes/:id", rbac.RequirePermission(models.PermissionReadAttendanceSession), handleClassReport(database))

	// Department report (HOD)
	reportsGroup.Get("/departments/:id", rbac.RequirePermission(models.PermissionViewReports), handleDepartmentReport(database))

	// School report (Super Admin)
	reportsGroup.Get("/school", rbac.RequirePermission(models.PermissionViewReports), handleSchoolReport(database))

	// Student self-report
	reportsGroup.Get("/me/attendance", handleStudentAttendanceReport(database))
}

// ============ Handlers ============

func handleClassReport(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		classID := c.Params("id")
		actorID := auth.GetUserIDFromContext(c)

		// Verify lecturer owns the class
		var lecturerID string
		err := database.QueryRow(
			"SELECT lecturer_id FROM classes WHERE id = $1",
			classID,
		).Scan(&lecturerID)

		if err == sql.ErrNoRows {
			return errors.NotFound("class not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch class")
		}

		if lecturerID != actorID {
			return errors.Forbidden("you do not own this class")
		}

		// Get class metadata
		var meta ClassReportMetaResponse

		err = database.QueryRow(
			`SELECT
				cl.id, cl.title, cl.semester, cl.lecturer_id, 
				CONCAT(u.first_name, ' ', u.last_name),
				c.id, c.code, c.title, c.department_id, d.name,
				COALESCE(c.attendance_threshold_pct, ss.attendance_threshold_pct),
				COALESCE(c.count_late_as_present, ss.count_late_as_present),
				COALESCE(c.count_excused_as_present, ss.count_excused_as_present),
				(SELECT COUNT(*) FROM attendance_sessions s WHERE s.class_id = cl.id AND s.status = 'CLOSED'),
				(SELECT COUNT(*) FROM attendance_sessions s WHERE s.class_id = cl.id),
				(SELECT COUNT(*) FROM current_enrolments ce WHERE ce.class_id = cl.id)
			 FROM classes cl
			 JOIN courses c ON cl.course_id = c.id
			 JOIN departments d ON c.department_id = d.id
			 JOIN users u ON cl.lecturer_id = u.id
			 CROSS JOIN school_settings ss
			 WHERE cl.id = $1 AND ss.id = 1`,
			classID,
		).Scan(
			&meta.ClassID, &meta.ClassTitle, &meta.Semester, &meta.LecturerID, &meta.LecturerName,
			&meta.CourseID, &meta.CourseCode, &meta.CourseTitle, &meta.DepartmentID, &meta.DepartmentName,
			&meta.ThresholdPct, &meta.CountLateAsPresent, &meta.CountExcusedAsPresent,
			&meta.ClosedSessions, &meta.TotalSessions, &meta.TotalEnrolled,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch class metadata")
		}

		// Get student attendance stats
		rows, err := database.Query(
			`SELECT
				u.id, u.first_name, u.last_name, u.matric_no, u.email,
				COUNT(s.id) FILTER (WHERE s.status = 'CLOSED'),
				COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'PRESENT'),
				COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'LATE'),
				COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'EXCUSED'),
				COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND (cas.status = 'ABSENT' OR cas.status IS NULL))
			 FROM current_enrolments ce
			 JOIN users u ON ce.student_id = u.id
			 LEFT JOIN attendance_sessions s ON s.class_id = ce.class_id
			 LEFT JOIN current_attendance_status cas ON cas.session_id = s.id AND cas.student_id = u.id
			 WHERE ce.class_id = $1
			 GROUP BY u.id, u.first_name, u.last_name, u.matric_no, u.email
			 ORDER BY u.last_name ASC, u.first_name ASC`,
			classID,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch student stats")
		}
		defer rows.Close()

		var students []StudentAttendanceStats

		for rows.Next() {
			var s StudentAttendanceStats
			if err := rows.Scan(
				&s.StudentID, &s.FirstName, &s.LastName, &s.MatricNo, &s.Email,
				&s.TotalClosedSessions, &s.PresentCount, &s.LateCount, &s.ExcusedCount, &s.AbsentCount,
			); err != nil {
				return errors.DatabaseError("failed to parse student data")
			}

			// Calculate attendance percentage with policy
			attended := s.PresentCount
			if meta.CountLateAsPresent {
				attended += s.LateCount
			}
			if meta.CountExcusedAsPresent {
				attended += s.ExcusedCount
			}

			if s.TotalClosedSessions > 0 {
				s.AttendancePercentage = (float64(attended) / float64(s.TotalClosedSessions)) * 100
				s.IsEligible = int64(s.AttendancePercentage) >= int64(meta.ThresholdPct)
			}

			students = append(students, s)
		}

		if err = rows.Err(); err != nil {
			return errors.DatabaseError("error reading student data")
		}

		// Get session breakdown
		sessionRows, err := database.Query(
			`SELECT
				s.id, s.opens_at, s.closes_at, s.status,
				COUNT(cas.student_id) FILTER (WHERE cas.status = 'PRESENT'),
				COUNT(cas.student_id) FILTER (WHERE cas.status = 'LATE'),
				COUNT(cas.student_id) FILTER (WHERE cas.status = 'EXCUSED'),
				COUNT(cas.student_id) FILTER (WHERE cas.status = 'ABSENT'),
				(SELECT COUNT(*) FROM attendance_ledger al WHERE al.session_id = s.id AND al.entry_type = 'FLAG')
			 FROM attendance_sessions s
			 LEFT JOIN current_attendance_status cas ON cas.session_id = s.id
			 WHERE s.class_id = $1
			 GROUP BY s.id, s.opens_at, s.closes_at, s.status
			 ORDER BY s.opens_at DESC`,
			classID,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch session breakdown")
		}
		defer sessionRows.Close()

		var sessions []SessionBreakdownResponse

		for sessionRows.Next() {
			var s SessionBreakdownResponse
			if err := sessionRows.Scan(
				&s.SessionID, &s.OpensAt, &s.ClosesAt, &s.Status,
				&s.PresentCount, &s.LateCount, &s.ExcusedCount, &s.AbsentCount, &s.FlagCount,
			); err != nil {
				return errors.DatabaseError("failed to parse session data")
			}
			sessions = append(sessions, s)
		}

		if err = sessionRows.Err(); err != nil {
			return errors.DatabaseError("error reading session data")
		}

		return c.JSON(fiber.Map{
			"meta":     meta,
			"students": students,
			"sessions": sessions,
		})
	}
}

func handleDepartmentReport(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		departmentID := c.Params("id")
		actorID := auth.GetUserIDFromContext(c)

		// Verify HOD owns the department
		var hodID string
		err := database.QueryRow(
			"SELECT hod_user_id FROM departments WHERE id = $1",
			departmentID,
		).Scan(&hodID)

		if err == sql.ErrNoRows {
			return errors.NotFound("department not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch department")
		}

		if hodID != actorID {
			return errors.Forbidden("you are not the HOD of this department")
		}

		// Get course stats
		courseRows, err := database.Query(
			`SELECT
				c.id, c.code, c.title,
				COUNT(DISTINCT cl.id),
				COUNT(DISTINCT ce.student_id),
				COUNT(DISTINCT s.id) FILTER (WHERE s.status = 'CLOSED'),
				COUNT(cas.ledger_entry_id) FILTER (
					WHERE s.status = 'CLOSED'
						AND (
							cas.status = 'PRESENT'
							OR (cas.status = 'LATE' AND COALESCE(c.count_late_as_present, ss.count_late_as_present))
							OR (cas.status = 'EXCUSED' AND COALESCE(c.count_excused_as_present, ss.count_excused_as_present))
						)
				),
				COUNT(cas.ledger_entry_id) FILTER (WHERE s.status = 'CLOSED')
			 FROM courses c
			 CROSS JOIN school_settings ss
			 LEFT JOIN classes cl ON cl.course_id = c.id
			 LEFT JOIN current_enrolments ce ON ce.class_id = cl.id
			 LEFT JOIN attendance_sessions s ON s.class_id = cl.id
			 LEFT JOIN current_attendance_status cas ON cas.session_id = s.id
			 WHERE c.department_id = $1 AND ss.id = 1
			 GROUP BY c.id, c.code, c.title, c.count_late_as_present, c.count_excused_as_present, ss.count_late_as_present, ss.count_excused_as_present
			 ORDER BY c.code ASC`,
			departmentID,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch course stats")
		}
		defer courseRows.Close()

		var courses []DepartmentCourseStats

		for courseRows.Next() {
			var cs DepartmentCourseStats
			if err := courseRows.Scan(
				&cs.CourseID, &cs.CourseCode, &cs.CourseTitle,
				&cs.ClassCount, &cs.EnrolledStudents, &cs.ClosedSessions,
				&cs.AttendedMarks, &cs.TotalMarks,
			); err != nil {
				return errors.DatabaseError("failed to parse course data")
			}

			if cs.TotalMarks > 0 {
				cs.AttendanceRate = (float64(cs.AttendedMarks) / float64(cs.TotalMarks)) * 100
			}

			courses = append(courses, cs)
		}

		if err = courseRows.Err(); err != nil {
			return errors.DatabaseError("error reading course data")
		}

		// Get lecturer stats
		lecturerRows, err := database.Query(
			`SELECT
				u.id, CONCAT(u.first_name, ' ', u.last_name), u.email,
				cl.id, cl.semester, c.code,
				COUNT(DISTINCT s.id),
				COUNT(DISTINCT s.id) FILTER (WHERE s.status = 'CLOSED'),
				(SELECT COUNT(*) FROM current_enrolments ce WHERE ce.class_id = cl.id)
			 FROM classes cl
			 JOIN courses c ON cl.course_id = c.id
			 JOIN users u ON cl.lecturer_id = u.id
			 LEFT JOIN attendance_sessions s ON s.class_id = cl.id
			 WHERE c.department_id = $1
			 GROUP BY u.id, u.first_name, u.last_name, u.email, cl.id, cl.semester, c.code
			 ORDER BY u.last_name ASC, c.code ASC`,
			departmentID,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch lecturer stats")
		}
		defer lecturerRows.Close()

		var lecturers []DepartmentLecturerStats

		for lecturerRows.Next() {
			var ls DepartmentLecturerStats
			if err := lecturerRows.Scan(
				&ls.LecturerID, &ls.LecturerName, &ls.LecturerEmail,
				&ls.ClassID, &ls.Semester, &ls.CourseCode,
				&ls.OpenedSessions, &ls.ClosedSessions, &ls.EnrolledCount,
			); err != nil {
				return errors.DatabaseError("failed to parse lecturer data")
			}
			lecturers = append(lecturers, ls)
		}

		if err = lecturerRows.Err(); err != nil {
			return errors.DatabaseError("error reading lecturer data")
		}

		return c.JSON(fiber.Map{
			"courses":   courses,
			"lecturers": lecturers,
		})
	}
}

func handleSchoolReport(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var overview SchoolOverviewResponse

		err := database.QueryRow(
			`SELECT
				(SELECT COUNT(*) FROM faculties),
				(SELECT COUNT(*) FROM departments),
				(SELECT COUNT(*) FROM courses),
				(SELECT COUNT(*) FROM classes),
				(SELECT COUNT(*) FROM users WHERE role = 'STUDENT' AND is_active = TRUE),
				(SELECT COUNT(*) FROM users WHERE role IN ('LECTURER', 'HOD') AND is_active = TRUE),
				(SELECT COUNT(*) FROM attendance_sessions),
				(SELECT COUNT(*) FROM attendance_sessions WHERE status = 'CLOSED'),
				(SELECT COUNT(*) FROM attendance_ledger WHERE entry_type = 'FLAG'),
				(SELECT COUNT(*) FROM attendance_ledger WHERE entry_type IN ('CORRECTION', 'VOID'))`,
		).Scan(
			&overview.TotalFaculties, &overview.TotalDepartments, &overview.TotalCourses,
			&overview.TotalClasses, &overview.TotalStudents, &overview.TotalLecturers,
			&overview.TotalSessions, &overview.ClosedSessions, &overview.TotalFlags,
			&overview.TotalCorrections,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch school overview")
		}

		// Get department breakdown
		deptRows, err := database.Query(
			`SELECT
				d.id, d.name, f.id, f.name,
				COUNT(DISTINCT c.id),
				COUNT(DISTINCT cl.id),
				COUNT(DISTINCT s.id) FILTER (WHERE s.status = 'CLOSED'),
				COUNT(cas.ledger_entry_id) FILTER (
					WHERE s.status = 'CLOSED'
						AND (
							cas.status = 'PRESENT'
							OR (cas.status = 'LATE' AND COALESCE(c.count_late_as_present, ss.count_late_as_present))
							OR (cas.status = 'EXCUSED' AND COALESCE(c.count_excused_as_present, ss.count_excused_as_present))
						)
				),
				COUNT(cas.ledger_entry_id) FILTER (WHERE s.status = 'CLOSED')
			 FROM departments d
			 JOIN faculties f ON d.faculty_id = f.id
			 CROSS JOIN school_settings ss
			 LEFT JOIN courses c ON c.department_id = d.id
			 LEFT JOIN classes cl ON cl.course_id = c.id
			 LEFT JOIN attendance_sessions s ON s.class_id = cl.id
			 LEFT JOIN current_attendance_status cas ON cas.session_id = s.id
			 WHERE ss.id = 1
			 GROUP BY d.id, d.name, f.id, f.name
			 ORDER BY f.name ASC, d.name ASC`,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch department breakdown")
		}
		defer deptRows.Close()

		var departments []DepartmentBreakdownResponse

		for deptRows.Next() {
			var db DepartmentBreakdownResponse
			if err := deptRows.Scan(
				&db.DepartmentID, &db.DepartmentName, &db.FacultyID, &db.FacultyName,
				&db.CourseCount, &db.ClassCount, &db.ClosedSessions,
				&db.AttendedMarks, &db.TotalMarks,
			); err != nil {
				return errors.DatabaseError("failed to parse department data")
			}

			if db.TotalMarks > 0 {
				db.AttendanceRate = (float64(db.AttendedMarks) / float64(db.TotalMarks)) * 100
			}

			departments = append(departments, db)
		}

		if err = deptRows.Err(); err != nil {
			return errors.DatabaseError("error reading department data")
		}

		return c.JSON(fiber.Map{
			"overview":    overview,
			"departments": departments,
		})
	}
}

func handleStudentAttendanceReport(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		studentID := auth.GetUserIDFromContext(c)

		// Get all classes with attendance stats
		rows, err := database.Query(
			`SELECT
				cl.id, cl.semester, c.id, c.code, c.title,
				COALESCE(c.attendance_threshold_pct, ss.attendance_threshold_pct),
				COALESCE(c.count_late_as_present, ss.count_late_as_present),
				COALESCE(c.count_excused_as_present, ss.count_excused_as_present),
				COUNT(s.id) FILTER (WHERE s.status = 'CLOSED'),
				COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'PRESENT'),
				COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'LATE'),
				COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND cas.status = 'EXCUSED'),
				COUNT(s.id) FILTER (WHERE s.status = 'CLOSED' AND (cas.status = 'ABSENT' OR cas.status IS NULL))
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
			 ORDER BY c.code ASC`,
			studentID,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch attendance records")
		}
		defer rows.Close()

		var classAttendance []fiber.Map

		for rows.Next() {
			var classID, semester, courseID, courseCode, courseTitle string
			var threshold int
			var countLate, countExcused bool
			var totalSessions, presentCount, lateCount, excusedCount, absentCount int64

			if err := rows.Scan(
				&classID, &semester, &courseID, &courseCode, &courseTitle,
				&threshold, &countLate, &countExcused,
				&totalSessions, &presentCount, &lateCount, &excusedCount, &absentCount,
			); err != nil {
				return errors.DatabaseError("failed to parse attendance data")
			}

			attended := presentCount
			if countLate {
				attended += lateCount
			}
			if countExcused {
				attended += excusedCount
			}

			percentage := 0.0
			if totalSessions > 0 {
				percentage = (float64(attended) / float64(totalSessions)) * 100
			}

			classAttendance = append(classAttendance, fiber.Map{
				"class_id":              classID,
				"semester":              semester,
				"course_id":             courseID,
				"course_code":           courseCode,
				"course_title":          courseTitle,
				"threshold_pct":         threshold,
				"total_closed_sessions": totalSessions,
				"present_count":         presentCount,
				"late_count":            lateCount,
				"excused_count":         excusedCount,
				"absent_count":          absentCount,
				"attendance_percentage": percentage,
				"is_eligible":           percentage >= float64(threshold),
			})
		}

		if err = rows.Err(); err != nil {
			return errors.DatabaseError("error reading attendance data")
		}

		return c.JSON(fiber.Map{
			"data":  classAttendance,
			"count": len(classAttendance),
		})
	}
}
