package server

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/rbac"
	"github.com/icekidtech/attendee/internal/validation"
)

// ============ Request/Response Types ============

type CreateAttendanceSessionRequest struct {
	ClassID       string `json:"class_id" validate:"required,uuid"`
	LateAfterMins int    `json:"late_after_mins" validate:"min=0"`
}

type AttendanceSessionResponse struct {
	ID            string     `json:"id"`
	ClassID       string     `json:"class_id"`
	OpenedBy      string     `json:"opened_by"`
	OpensAt       time.Time  `json:"opens_at"`
	ClosesAt      time.Time  `json:"closes_at"`
	Status        string     `json:"status"`
	LateAfterMins *int       `json:"late_after_mins"`
	ClosedAt      *time.Time `json:"closed_at"`
	SessionCode   *string    `json:"session_code,omitempty"` // Only for requester once
}

type CheckInRequest struct {
	SessionCode    string  `json:"session_code" validate:"required"`
	DeviceID       string  `json:"device_id" validate:"required"`
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
	IdempotencyKey *string `json:"idempotency_key"`
}

type CheckInResponse struct {
	SessionID string    `json:"session_id"`
	StudentID string    `json:"student_id"`
	Status    string    `json:"status"` // PRESENT, LATE, EXCUSED, ABSENT
	EntryType string    `json:"entry_type"`
	CreatedAt time.Time `json:"created_at"`
	Message   string    `json:"message"`
}

type ManualMarkRequest struct {
	StudentID string  `json:"student_id" validate:"required,uuid"`
	Status    string  `json:"status" validate:"required,oneof=PRESENT LATE EXCUSED ABSENT"`
	Reason    *string `json:"reason"`
}

type AttendanceEntryResponse struct {
	ID         string    `json:"id"`
	SessionID  string    `json:"session_id"`
	StudentID  string    `json:"student_id"`
	EntryType  string    `json:"entry_type"`
	Status     *string   `json:"status"`
	CorrectsID *string   `json:"corrects_id"`
	Reason     *string   `json:"reason"`
	ActorID    string    `json:"actor_id"`
	ActorRole  string    `json:"actor_role"`
	Source     string    `json:"source"`
	DeviceID   *string   `json:"device_id"`
	Latitude   *float64  `json:"latitude"`
	Longitude  *float64  `json:"longitude"`
	CreatedAt  time.Time `json:"created_at"`
}

type LiveStatsResponse struct {
	TotalEnrolled int64 `json:"total_enrolled"`
	PresentCount  int64 `json:"present_count"`
	LateCount     int64 `json:"late_count"`
	ExcusedCount  int64 `json:"excused_count"`
	AbsentCount   int64 `json:"absent_count"`
	FlagCount     int64 `json:"flag_count"`
}

type SpotCheckStudent struct {
	StudentID     string  `json:"student_id"`
	LedgerEntryID string  `json:"ledger_entry_id"`
	Status        string  `json:"status"`
	FirstName     string  `json:"first_name"`
	LastName      string  `json:"last_name"`
	MatricNo      string  `json:"matric_no"`
	PictureURL    *string `json:"picture_url"`
}

type SpotCheckResultRequest struct {
	StudentID string `json:"student_id" validate:"required,uuid"`
	IsPresent bool   `json:"is_present"`
	Reason    string `json:"reason" validate:"required_if=IsPresent false"`
}

// ============ Routes ============

func attendanceRoutes(router fiber.Router, database *db.DB) {
	sessionGroup := router.Group("/sessions")

	// Attendance session management (lecturer/HOD only)
	sessionGroup.Post("/:class_id/attendance", rbac.RequirePermission(models.PermissionCreateAttendanceSession), handleCreateAttendanceSession(database))
	sessionGroup.Get("/:id/attendance", rbac.RequirePermission(models.PermissionReadAttendanceSession), handleGetAttendanceSession(database))
	sessionGroup.Post("/:id/close", rbac.RequirePermission(models.PermissionCreateAttendanceSession), handleCloseAttendanceSession(database))
	sessionGroup.Get("/:id/live", handleGetLiveStats(database)) // Public read

	// Check-in (student)
	sessionGroup.Post("/:id/check-in", rbac.RequirePermission(models.PermissionCheckIn), handleCheckIn(database))

	// Manual marks (lecturer)
	sessionGroup.Post("/:id/manual-marks", rbac.RequirePermission(models.PermissionManualMark), handleManualMark(database))

	// Spot check (lecturer)
	sessionGroup.Get("/:id/spot-check", rbac.RequirePermission(models.PermissionManualMark), handleGetSpotCheckStudents(database))
	sessionGroup.Post("/:id/spot-check/result", rbac.RequirePermission(models.PermissionManualMark), handleSpotCheckResult(database))

	// Ledger retrieval
	sessionGroup.Get("/:id/ledger", handleGetSessionLedger(database))

	// Corrections and voids
	sessionGroup.Post("/ledger/:entry_id/correct", rbac.RequirePermission(models.PermissionCorrectAttendance), handleCorrectAttendance(database))
	sessionGroup.Post("/ledger/:entry_id/void", rbac.RequirePermission(models.PermissionVoidAttendance), handleVoidAttendance(database))
}

// ============ Handlers ============

func handleCreateAttendanceSession(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		classID := c.Params("class_id")
		actorID := auth.GetUserIDFromContext(c)

		var req CreateAttendanceSessionRequest
		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate class belongs to lecturer
		var lecturerID string
		err := database.QueryRow(
			"SELECT lecturer_id FROM classes WHERE id = $1",
			classID,
		).Scan(&lecturerID)

		if err == sql.ErrNoRows {
			return errors.NotFound("class not found")
		} else if err != nil {
			return errors.DatabaseError("failed to verify class ownership")
		}

		if lecturerID != actorID {
			return errors.Forbidden("you do not own this class")
		}

		// Check no open session already exists
		var existingSessionID string
		err = database.QueryRow(
			"SELECT id FROM attendance_sessions WHERE class_id = $1 AND status = 'OPEN'",
			classID,
		).Scan(&existingSessionID)

		if err == nil {
			return errors.Conflict("an open attendance session already exists for this class", nil)
		} else if err != sql.ErrNoRows {
			return errors.DatabaseError("failed to check for open sessions")
		}

		// Generate session code (4-6 digits) and hash it
		sessionCode := fmt.Sprintf("%06d", uuid.New().ID()%1000000)
		codeHash := hashSessionCode(sessionCode)

		// Get school settings for default session duration
		var defaultDurationMins int
		err = database.QueryRow(
			"SELECT default_session_duration_mins FROM school_settings WHERE id = 1",
		).Scan(&defaultDurationMins)

		if err != nil {
			return errors.DatabaseError("failed to load school settings")
		}

		// Set late threshold if not provided
		var lateAfterMins sql.NullInt32
		if req.LateAfterMins > 0 {
			lateAfterMins = sql.NullInt32{Int32: int32(req.LateAfterMins), Valid: true}
		}

		now := time.Now().UTC()
		opensAt := now
		closesAt := now.Add(time.Duration(defaultDurationMins) * time.Minute)

		// Create session
		var sessionID string
		err = database.QueryRow(
			`INSERT INTO attendance_sessions (
				class_id, opened_by, opens_at, closes_at, session_code_hash, 
				status, late_after_mins
			) VALUES ($1, $2, $3, $4, $5, 'OPEN', $6)
			RETURNING id`,
			classID, actorID, opensAt, closesAt, codeHash, lateAfterMins,
		).Scan(&sessionID)

		if err != nil {
			return errors.DatabaseError("failed to create attendance session")
		}

		// Log activity
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "CREATE", "attendance_session", sessionID,
			fmt.Sprintf(`{"class_id":"%s","duration_mins":%d}`, classID, defaultDurationMins),
			"Attendance session opened",
		)

		// Return session with code (only shown once to requester)
		resp := AttendanceSessionResponse{
			ID:            sessionID,
			ClassID:       classID,
			OpenedBy:      actorID,
			OpensAt:       opensAt,
			ClosesAt:      closesAt,
			Status:        "OPEN",
			LateAfterMins: &req.LateAfterMins,
			SessionCode:   &sessionCode,
		}

		return c.Status(fiber.StatusCreated).JSON(resp)
	}
}

func handleGetAttendanceSession(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sessionID := c.Params("id")

		var sess AttendanceSessionResponse
		var lateAfterMins sql.NullInt32

		err := database.QueryRow(
			`SELECT id, class_id, opened_by, opens_at, closes_at, status, 
					late_after_mins, closed_at
			 FROM attendance_sessions
			 WHERE id = $1`,
			sessionID,
		).Scan(
			&sess.ID, &sess.ClassID, &sess.OpenedBy, &sess.OpensAt, &sess.ClosesAt,
			&sess.Status, &lateAfterMins, &sess.ClosedAt,
		)

		if err == sql.ErrNoRows {
			return errors.NotFound("attendance session not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch attendance session")
		}

		if lateAfterMins.Valid {
			late := int(lateAfterMins.Int32)
			sess.LateAfterMins = &late
		}

		return c.JSON(sess)
	}
}

func handleCloseAttendanceSession(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sessionID := c.Params("id")
		actorID := auth.GetUserIDFromContext(c)

		// Get session details
		var classID string
		var status string
		err := database.QueryRow(
			"SELECT class_id, status FROM attendance_sessions WHERE id = $1",
			sessionID,
		).Scan(&classID, &status)

		if err == sql.ErrNoRows {
			return errors.NotFound("attendance session not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch session")
		}

		if status == "CLOSED" {
			return errors.Conflict("session is already closed", nil)
		}

		// Verify actor owns the class (lecturer only)
		var lecturerID string
		err = database.QueryRow(
			"SELECT lecturer_id FROM classes WHERE id = $1",
			classID,
		).Scan(&lecturerID)

		if err != nil || lecturerID != actorID {
			return errors.Forbidden("you do not own this class")
		}

		// Start transaction
		tx, err := database.Begin()
		if err != nil {
			return errors.DatabaseError("failed to start transaction")
		}
		defer tx.Rollback()

		now := time.Now().UTC()

		// Close session
		_, err = tx.Exec(
			`UPDATE attendance_sessions
			 SET status = 'CLOSED', closed_at = $2, closed_by = $3, updated_at = now()
			 WHERE id = $1`,
			sessionID, now, actorID,
		)

		if err != nil {
			return errors.DatabaseError("failed to close session")
		}

		// Write ABSENT entries for enrolled students with no entry
		_, err = tx.Exec(
			`INSERT INTO attendance_ledger (
				id, session_id, student_id, entry_type, status, actor_id, actor_role,
				source, created_at
			)
			SELECT
				gen_random_uuid(), $1, ce.student_id, 'MANUAL_MARK', 'ABSENT', $2, $3,
				'SYSTEM', now()
			FROM current_enrolments ce
			WHERE ce.class_id = $4
			  AND NOT EXISTS (
					SELECT 1 FROM attendance_ledger al
					WHERE al.session_id = $1 AND al.student_id = ce.student_id
					  AND al.entry_type IN ('CHECK_IN', 'MANUAL_MARK', 'CORRECTION')
				)
			`,
			sessionID, actorID, models.RoleLecturer, classID,
		)

		if err != nil {
			return errors.DatabaseError("failed to write absent entries")
		}

		if err = tx.Commit(); err != nil {
			return errors.DatabaseError("failed to commit transaction")
		}

		// Log activity
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "UPDATE", "attendance_session", sessionID,
			fmt.Sprintf(`{"status":"CLOSED","closed_at":"%s"}`, now.Format(time.RFC3339)),
			"Attendance session closed",
		)

		return c.JSON(fiber.Map{
			"message":   "session closed successfully",
			"closed_at": now,
		})
	}
}

func handleCheckIn(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sessionID := c.Params("id")
		studentID := auth.GetUserIDFromContext(c)

		var req CheckInRequest
		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check idempotency
		if req.IdempotencyKey != nil && *req.IdempotencyKey != "" {
			var existingID string
			err := database.QueryRow(
				`SELECT id FROM attendance_ledger
				 WHERE session_id = $1 AND actor_id = $2 AND idempotency_key = $3
				 LIMIT 1`,
				sessionID, studentID, req.IdempotencyKey,
			).Scan(&existingID)

			if err == nil {
				// Already checked in with this key
				var status string
				_ = database.QueryRow(
					"SELECT status FROM attendance_ledger WHERE id = $1",
					existingID,
				).Scan(&status)

				return c.JSON(fiber.Map{
					"message": "already checked in",
					"status":  status,
				})
			}
		}

		// Validate session
		var classID, sessionStatus string
		var opensAt, closesAt time.Time
		var sessionCodeHash sql.NullString
		var lateAfterMins sql.NullInt32
		var classVenueID sql.NullString

		err := database.QueryRow(
			`SELECT s.class_id, s.status, s.opens_at, s.closes_at, s.session_code_hash,
					s.late_after_mins, cl.venue_id
			 FROM attendance_sessions s
			 JOIN classes cl ON s.class_id = cl.id
			 WHERE s.id = $1`,
			sessionID,
		).Scan(
			&classID, &sessionStatus, &opensAt, &closesAt, &sessionCodeHash,
			&lateAfterMins, &classVenueID,
		)

		if err == sql.ErrNoRows {
			return errors.NotFound("attendance session not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch session")
		}

		if sessionStatus != "OPEN" {
			return errors.Conflict("session is not open for check-ins", nil)
		}

		now := time.Now().UTC()
		if now.Before(opensAt) || now.After(closesAt) {
			return errors.BadRequest("session window is closed", nil)
		}

		// Verify session code
		if !sessionCodeHash.Valid || hashSessionCode(req.SessionCode) != sessionCodeHash.String {
			// Log failed attempt as FLAG
			entryID := uuid.New().String()
			_, _ = database.Exec(
				`INSERT INTO attendance_ledger (
					id, session_id, student_id, entry_type, actor_id, actor_role, source, created_at
				) VALUES ($1, $2, $3, 'FLAG', $4, $5, $6, now())`,
				entryID, sessionID, studentID, studentID, models.RoleStudent, "INVALID_CODE",
			)

			return errors.BadRequest("invalid session code", nil)
		}

		// Check student is enrolled
		var enrolled bool
		err = database.QueryRow(
			`SELECT EXISTS(
				SELECT 1 FROM current_enrolments WHERE class_id = $1 AND student_id = $2
			)`,
			classID, studentID,
		).Scan(&enrolled)

		if err != nil || !enrolled {
			return errors.Forbidden("you are not enrolled in this class")
		}

		// Check student device is registered
		var registeredDevice string
		err = database.QueryRow(
			`SELECT device_id FROM user_devices WHERE user_id = $1 AND is_active = TRUE`,
			studentID,
		).Scan(&registeredDevice)

		if err != nil {
			// Log FLAG
			entryID := uuid.New().String()
			_, _ = database.Exec(
				`INSERT INTO attendance_ledger (
					id, session_id, student_id, entry_type, actor_id, actor_role, source, created_at
				) VALUES ($1, $2, $3, 'FLAG', $4, $5, $6, now())`,
				entryID, sessionID, studentID, studentID, models.RoleStudent, "NO_DEVICE",
			)

			return errors.BadRequest("device not registered or inactive", nil)
		}

		if registeredDevice != req.DeviceID {
			// Log FLAG for device mismatch
			entryID := uuid.New().String()
			_, _ = database.Exec(
				`INSERT INTO attendance_ledger (
					id, session_id, student_id, entry_type, actor_id, actor_role, source, created_at
				) VALUES ($1, $2, $3, 'FLAG', $4, $5, $6, now())`,
				entryID, sessionID, studentID, studentID, models.RoleStudent, "DEVICE_MISMATCH",
			)

			return errors.BadRequest("device does not match registered device", nil)
		}

		// Check device hasn't been used by another student in this session
		var otherStudentUsed bool
		err = database.QueryRow(
			`SELECT EXISTS(
				SELECT 1 FROM attendance_ledger
				WHERE session_id = $1 AND device_id = $2 AND entry_type = 'CHECK_IN'
				  AND student_id != $3
			)`,
			sessionID, req.DeviceID, studentID,
		).Scan(&otherStudentUsed)

		if err == nil && otherStudentUsed {
			// Log FLAG for suspected proxy
			entryID := uuid.New().String()
			_, _ = database.Exec(
				`INSERT INTO attendance_ledger (
					id, session_id, student_id, entry_type, actor_id, actor_role, source, created_at
				) VALUES ($1, $2, $3, 'FLAG', $4, $5, $6, now())`,
				entryID, sessionID, studentID, studentID, models.RoleStudent, "DEVICE_USED_BY_OTHER",
			)

			return errors.BadRequest("this device was already used by another student in this session", nil)
		}

		// Check student hasn't already checked in
		var alreadyCheckedIn bool
		err = database.QueryRow(
			`SELECT EXISTS(
				SELECT 1 FROM attendance_ledger
				WHERE session_id = $1 AND student_id = $2 AND entry_type = 'CHECK_IN'
			)`,
			sessionID, studentID,
		).Scan(&alreadyCheckedIn)

		if err == nil && alreadyCheckedIn {
			return errors.Conflict("you have already checked in for this session", nil)
		}

		// Determine status: PRESENT or LATE
		status := "PRESENT"
		if lateAfterMins.Valid {
			minutesSinceOpen := int32(now.Sub(opensAt).Minutes())
			if minutesSinceOpen > lateAfterMins.Int32 {
				status = "LATE"
			}
		}

		// Append CHECK_IN entry to ledger
		entryID := uuid.New().String()
		err = database.QueryRow(
			`INSERT INTO attendance_ledger (
				id, session_id, student_id, entry_type, status, actor_id, actor_role, source,
				device_id, lat, lng, client_timestamp, idempotency_key, created_at
			) VALUES ($1, $2, $3, 'CHECK_IN', $4, $5, $6, 'STUDENT', $7, $8, $9, $10, $11, now())
			RETURNING created_at`,
			entryID, sessionID, studentID, status, studentID, models.RoleStudent,
			req.DeviceID, req.Latitude, req.Longitude, now, req.IdempotencyKey,
		).Scan(&now)

		if err != nil {
			return errors.DatabaseError("failed to record check-in")
		}

		return c.Status(fiber.StatusCreated).JSON(CheckInResponse{
			SessionID: sessionID,
			StudentID: studentID,
			Status:    status,
			EntryType: "CHECK_IN",
			CreatedAt: now,
			Message:   fmt.Sprintf("check-in recorded as %s", status),
		})
	}
}

func handleManualMark(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sessionID := c.Params("id")
		actorID := auth.GetUserIDFromContext(c)

		var req ManualMarkRequest
		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Verify session exists and actor owns the class
		var classID, sessionStatus string
		err := database.QueryRow(
			`SELECT s.class_id, s.status
			 FROM attendance_sessions s
			 WHERE s.id = $1`,
			sessionID,
		).Scan(&classID, &sessionStatus)

		if err == sql.ErrNoRows {
			return errors.NotFound("attendance session not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch session")
		}

		var lecturerID string
		err = database.QueryRow(
			"SELECT lecturer_id FROM classes WHERE id = $1",
			classID,
		).Scan(&lecturerID)

		if err != nil || lecturerID != actorID {
			return errors.Forbidden("you do not own this class")
		}

		// Append MANUAL_MARK entry
		entryID := uuid.New().String()
		now := time.Now().UTC()

		err = database.QueryRow(
			`INSERT INTO attendance_ledger (
				id, session_id, student_id, entry_type, status, actor_id, actor_role, source, reason, created_at
			) VALUES ($1, $2, $3, 'MANUAL_MARK', $4, $5, $6, 'LECTURER', $7, now())
			RETURNING created_at`,
			entryID, sessionID, req.StudentID, req.Status, actorID, string(models.RoleLecturer), req.Reason,
		).Scan(&now)

		if err != nil {
			return errors.DatabaseError("failed to record manual mark")
		}

		return c.Status(fiber.StatusCreated).JSON(AttendanceEntryResponse{
			ID:        entryID,
			SessionID: sessionID,
			StudentID: req.StudentID,
			EntryType: "MANUAL_MARK",
			Status:    &req.Status,
			ActorID:   actorID,
			ActorRole: string(models.RoleLecturer),
			Source:    "LECTURER",
			CreatedAt: now,
		})
	}
}

func handleGetLiveStats(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sessionID := c.Params("id")

		// Get class for student count
		var classID string
		err := database.QueryRow(
			"SELECT class_id FROM attendance_sessions WHERE id = $1",
			sessionID,
		).Scan(&classID)

		if err == sql.ErrNoRows {
			return errors.NotFound("attendance session not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch session")
		}

		var stats LiveStatsResponse

		err = database.QueryRow(
			`SELECT
				(SELECT COUNT(*) FROM current_enrolments ce WHERE ce.class_id = $2) AS total_enrolled,
				(SELECT COUNT(*) FROM current_attendance_status cas WHERE cas.session_id = $1 AND cas.status = 'PRESENT') AS present_count,
				(SELECT COUNT(*) FROM current_attendance_status cas WHERE cas.session_id = $1 AND cas.status = 'LATE') AS late_count,
				(SELECT COUNT(*) FROM current_attendance_status cas WHERE cas.session_id = $1 AND cas.status = 'EXCUSED') AS excused_count,
				(SELECT COUNT(*) FROM current_attendance_status cas WHERE cas.session_id = $1 AND cas.status = 'ABSENT') AS absent_count,
				(SELECT COUNT(*) FROM attendance_ledger al WHERE al.session_id = $1 AND al.entry_type = 'FLAG') AS flag_count`,
			sessionID, classID,
		).Scan(
			&stats.TotalEnrolled, &stats.PresentCount, &stats.LateCount,
			&stats.ExcusedCount, &stats.AbsentCount, &stats.FlagCount,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch live stats")
		}

		return c.JSON(stats)
	}
}

func handleGetSpotCheckStudents(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sessionID := c.Params("id")
		countStr := c.Query("count", "5")

		var count int
		if _, err := fmt.Sscanf(countStr, "%d", &count); err != nil || count <= 0 {
			count = 5
		}

		if count > 50 {
			count = 50 // Cap to prevent abuse
		}

		var students []SpotCheckStudent

		rows, err := database.Query(
			`SELECT
				cas.student_id, cas.ledger_entry_id, cas.status,
				u.first_name, u.last_name, u.matric_no,
				p.picture_url
			 FROM current_attendance_status cas
			 JOIN users u ON cas.student_id = u.id
			 LEFT JOIN profiles p ON u.id = p.user_id
			 WHERE cas.session_id = $1 AND cas.status IN ('PRESENT', 'LATE')
			 ORDER BY random()
			 LIMIT $2`,
			sessionID, count,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch spot-check students")
		}
		defer rows.Close()

		for rows.Next() {
			var s SpotCheckStudent
			var pictureURL sql.NullString

			if err := rows.Scan(
				&s.StudentID, &s.LedgerEntryID, &s.Status,
				&s.FirstName, &s.LastName, &s.MatricNo, &pictureURL,
			); err != nil {
				return errors.DatabaseError("failed to parse student data")
			}

			if pictureURL.Valid {
				s.PictureURL = &pictureURL.String
			}

			students = append(students, s)
		}

		if err = rows.Err(); err != nil {
			return errors.DatabaseError("error reading student data")
		}

		return c.JSON(fiber.Map{
			"data":  students,
			"count": len(students),
		})
	}
}

func handleSpotCheckResult(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sessionID := c.Params("id")
		actorID := auth.GetUserIDFromContext(c)

		var req SpotCheckResultRequest
		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Verify lecturer owns the class
		var classID string
		err := database.QueryRow(
			`SELECT s.class_id FROM attendance_sessions s WHERE s.id = $1`,
			sessionID,
		).Scan(&classID)

		if err == sql.ErrNoRows {
			return errors.NotFound("attendance session not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch session")
		}

		var lecturerID string
		err = database.QueryRow(
			"SELECT lecturer_id FROM classes WHERE id = $1",
			classID,
		).Scan(&lecturerID)

		if err != nil || lecturerID != actorID {
			return errors.Forbidden("you do not own this class")
		}

		if req.IsPresent {
			// Student confirmed present, no action needed
			return c.JSON(fiber.Map{
				"message": "spot check passed",
			})
		}

		// Student not present: void the CHECK_IN entry and add FLAG
		tx, err := database.Begin()
		if err != nil {
			return errors.DatabaseError("failed to start transaction")
		}
		defer tx.Rollback()

		// Find the CHECK_IN entry for this student in this session
		var checkInID string
		err = tx.QueryRow(
			`SELECT id FROM attendance_ledger
			 WHERE session_id = $1 AND student_id = $2 AND entry_type = 'CHECK_IN'
			 ORDER BY created_at DESC LIMIT 1`,
			sessionID, req.StudentID,
		).Scan(&checkInID)

		if err == sql.ErrNoRows {
			tx.Rollback()
			return errors.NotFound("no check-in entry found for this student")
		} else if err != nil {
			tx.Rollback()
			return errors.DatabaseError("failed to find check-in entry")
		}

		// Create VOID entry
		voidID := uuid.New().String()
		_, err = tx.Exec(
			`INSERT INTO attendance_ledger (
				id, session_id, student_id, entry_type, corrects_id, reason, actor_id, actor_role, source, created_at
			) VALUES ($1, $2, $3, 'VOID', $4, $5, $6, $7, 'LECTURER', now())`,
			voidID, sessionID, req.StudentID, checkInID, req.Reason, actorID, models.RoleLecturer,
		)

		if err != nil {
			tx.Rollback()
			return errors.DatabaseError("failed to create void entry")
		}

		// Create FLAG entry
		flagID := uuid.New().String()
		_, err = tx.Exec(
			`INSERT INTO attendance_ledger (
				id, session_id, student_id, entry_type, actor_id, actor_role, source, reason, created_at
			) VALUES ($1, $2, $3, 'FLAG', $4, $5, 'LECTURER', $6, now())`,
			flagID, sessionID, req.StudentID, actorID, models.RoleLecturer,
			fmt.Sprintf("Spot check failed: %s", req.Reason),
		)

		if err != nil {
			tx.Rollback()
			return errors.DatabaseError("failed to create flag entry")
		}

		if err = tx.Commit(); err != nil {
			return errors.DatabaseError("failed to commit transaction")
		}

		return c.JSON(fiber.Map{
			"message":       "spot check result recorded",
			"void_entry_id": voidID,
			"flag_entry_id": flagID,
		})
	}
}

func handleGetSessionLedger(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sessionID := c.Params("id")

		rows, err := database.Query(
			`SELECT
				al.id, al.session_id, al.student_id, al.entry_type, al.status,
				al.corrects_id, al.reason, al.actor_id, al.actor_role, al.source,
				al.device_id, al.lat, al.lng, al.created_at,
				CONCAT(stu.first_name, ' ', stu.last_name) AS student_name,
				stu.matric_no AS student_matric_no,
				CONCAT(act.first_name, ' ', act.last_name) AS actor_name
			 FROM attendance_ledger al
			 JOIN users stu ON al.student_id = stu.id
			 JOIN users act ON al.actor_id = act.id
			 WHERE al.session_id = $1
			 ORDER BY al.seq ASC`,
			sessionID,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch ledger")
		}
		defer rows.Close()

		var entries []fiber.Map

		for rows.Next() {
			var entry AttendanceEntryResponse
			var studentName, studentMatricNo, actorName string
			var status, corrects_id, reason sql.NullString
			var lat, lng sql.NullFloat64
			var device_id sql.NullString

			if err := rows.Scan(
				&entry.ID, &entry.SessionID, &entry.StudentID, &entry.EntryType, &status,
				&corrects_id, &reason, &entry.ActorID, &entry.ActorRole, &entry.Source,
				&device_id, &lat, &lng, &entry.CreatedAt,
				&studentName, &studentMatricNo, &actorName,
			); err != nil {
				return errors.DatabaseError("failed to parse ledger entry")
			}

			if status.Valid {
				entry.Status = &status.String
			}
			if corrects_id.Valid {
				entry.CorrectsID = &corrects_id.String
			}
			if reason.Valid {
				entry.Reason = &reason.String
			}
			if device_id.Valid {
				entry.DeviceID = &device_id.String
			}
			if lat.Valid {
				entry.Latitude = &lat.Float64
			}
			if lng.Valid {
				entry.Longitude = &lng.Float64
			}

			entries = append(entries, fiber.Map{
				"id":                entry.ID,
				"session_id":        entry.SessionID,
				"student_id":        entry.StudentID,
				"student_name":      studentName,
				"student_matric_no": studentMatricNo,
				"entry_type":        entry.EntryType,
				"status":            entry.Status,
				"corrects_id":       entry.CorrectsID,
				"reason":            entry.Reason,
				"actor_id":          entry.ActorID,
				"actor_name":        actorName,
				"actor_role":        entry.ActorRole,
				"source":            entry.Source,
				"device_id":         entry.DeviceID,
				"latitude":          entry.Latitude,
				"longitude":         entry.Longitude,
				"created_at":        entry.CreatedAt,
			})
		}

		if err = rows.Err(); err != nil {
			return errors.DatabaseError("error reading ledger data")
		}

		return c.JSON(fiber.Map{
			"data":  entries,
			"count": len(entries),
		})
	}
}

func handleCorrectAttendance(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		entryID := c.Params("entry_id")
		actorID := auth.GetUserIDFromContext(c)

		var req struct {
			NewStatus string `json:"new_status" validate:"required,oneof=PRESENT LATE EXCUSED ABSENT"`
			Reason    string `json:"reason" validate:"required"`
		}

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Get original entry
		var originalStatus, sessionID, studentID, originalActorRole string
		err := database.QueryRow(
			`SELECT status, session_id, student_id, actor_role FROM attendance_ledger WHERE id = $1`,
			entryID,
		).Scan(&originalStatus, &sessionID, &studentID, &originalActorRole)

		if err == sql.ErrNoRows {
			return errors.NotFound("ledger entry not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch ledger entry")
		}

		// Verify permissions: lecturer within 7 days, or HOD/admin anytime
		var classID string
		var closedAt sql.NullTime

		err = database.QueryRow(
			`SELECT s.class_id, s.closed_at FROM attendance_sessions s WHERE s.id = $1`,
			sessionID,
		).Scan(&classID, &closedAt)

		if err != nil {
			return errors.DatabaseError("failed to verify session")
		}

		var lecturerID string
		err = database.QueryRow(
			"SELECT lecturer_id FROM classes WHERE id = $1",
			classID,
		).Scan(&lecturerID)

		if err != nil {
			return errors.DatabaseError("failed to verify class")
		}

		// Check permissions
		actorRole := auth.GetRoleFromContext(c)
		if string(actorRole) == string(models.RoleLecturer) && lecturerID != actorID {
			return errors.Forbidden("you do not own this class")
		}

		if string(actorRole) == string(models.RoleLecturer) && closedAt.Valid {
			correctionWindowDays := 7
			var windowDays int
			_ = database.QueryRow(
				"SELECT lecturer_correction_window_days FROM school_settings WHERE id = 1",
			).Scan(&windowDays)

			if windowDays > 0 {
				correctionWindowDays = windowDays
			}

			if time.Now().Sub(closedAt.Time) > time.Duration(correctionWindowDays)*24*time.Hour {
				return errors.Forbidden("correction window has closed")
			}
		}

		// Create CORRECTION entry
		correctionID := uuid.New().String()

		_, err = database.Exec(
			`INSERT INTO attendance_ledger (
				id, session_id, student_id, entry_type, status, corrects_id, reason, actor_id, actor_role, source, created_at
			) VALUES ($1, $2, $3, 'CORRECTION', $4, $5, $6, $7, $8, 'SYSTEM', now())`,
			correctionID, sessionID, studentID, req.NewStatus, entryID, req.Reason, actorID, actorRole,
		)

		if err != nil {
			return errors.DatabaseError("failed to create correction entry")
		}

		// Log activity
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			actorID, "CORRECT", "attendance_entry", entryID,
			fmt.Sprintf(`{"status":"%s"}`, originalStatus),
			fmt.Sprintf(`{"status":"%s"}`, req.NewStatus),
			req.Reason,
		)

		// Create domain event for notification
		payload := fmt.Sprintf(
			`{"student_id":"%s","session_id":"%s","original_status":"%s","new_status":"%s","reason":"%s"}`,
			studentID, sessionID, originalStatus, req.NewStatus, req.Reason,
		)
		_, _ = database.Exec(
			`INSERT INTO domain_events (event_type, recipient_user_id, payload) VALUES ($1, $2, $3)`,
			"ATTENDANCE_CORRECTED", studentID, payload,
		)

		return c.Status(fiber.StatusCreated).JSON(fiber.Map{
			"correction_entry_id": correctionID,
			"message":             "attendance corrected",
		})
	}
}

func handleVoidAttendance(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		entryID := c.Params("entry_id")
		actorID := auth.GetUserIDFromContext(c)

		var req struct {
			Reason string `json:"reason" validate:"required"`
		}

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Get original entry
		var sessionID, studentID string
		err := database.QueryRow(
			`SELECT session_id, student_id FROM attendance_ledger WHERE id = $1`,
			entryID,
		).Scan(&sessionID, &studentID)

		if err == sql.ErrNoRows {
			return errors.NotFound("ledger entry not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch ledger entry")
		}

		// Create VOID entry
		voidID := uuid.New().String()
		actorRole := auth.GetRoleFromContext(c)

		_, err = database.Exec(
			`INSERT INTO attendance_ledger (
				id, session_id, student_id, entry_type, corrects_id, reason, actor_id, actor_role, source, created_at
			) VALUES ($1, $2, $3, 'VOID', $4, $5, $6, $7, 'SYSTEM', now())`,
			voidID, sessionID, studentID, entryID, req.Reason, actorID, actorRole,
		)

		if err != nil {
			return errors.DatabaseError("failed to create void entry")
		}

		// Log activity
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "VOID", "attendance_entry", entryID,
			fmt.Sprintf(`{"entry_id":"%s","student_id":"%s"}`, entryID, studentID),
			req.Reason,
		)

		// Create domain event for notification
		payload := fmt.Sprintf(
			`{"student_id":"%s","session_id":"%s","reason":"%s"}`,
			studentID, sessionID, req.Reason,
		)
		_, _ = database.Exec(
			`INSERT INTO domain_events (event_type, recipient_user_id, payload) VALUES ($1, $2, $3)`,
			"ATTENDANCE_VOIDED", studentID, payload,
		)

		return c.Status(fiber.StatusCreated).JSON(fiber.Map{
			"void_entry_id": voidID,
			"message":       "attendance entry voided",
		})
	}
}

// ============ Helpers ============

func hashSessionCode(code string) string {
	hash := sha256.Sum256([]byte(code))
	return hex.EncodeToString(hash[:])
}
