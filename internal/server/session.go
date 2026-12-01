package server

import (
	"database/sql"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/validation"
)

type CreateSessionRequest struct {
	Year      int       `json:"year" validate:"required,min=1900,max=2100"`
	Semester  int       `json:"semester" validate:"required,min=1,max=2"`
	StartDate time.Time `json:"start_date" validate:"required"`
	EndDate   time.Time `json:"end_date" validate:"required"`
}

type SessionResponse struct {
	ID        string    `json:"id"`
	Year      int       `json:"year"`
	Semester  int       `json:"semester"`
	StartDate time.Time `json:"start_date"`
	EndDate   time.Time `json:"end_date"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func sessionRoutes(router fiber.Router, database *db.DB) {
	sessionGroup := router.Group("/sessions")

	// All routes require SUPER_ADMIN
	sessionGroup.Post("", auth.RequireRole(models.RoleSuperAdmin), handleCreateSession(database))
	sessionGroup.Get("", auth.RequireRole(models.RoleSuperAdmin), handleListSessions(database))
	sessionGroup.Get("/active", handleGetActiveSession(database)) // Public read
	sessionGroup.Put("/:id/activate", auth.RequireRole(models.RoleSuperAdmin), handleActivateSession(database))
	sessionGroup.Delete("/:id", auth.RequireRole(models.RoleSuperAdmin), handleDeleteSession(database))
}

func handleCreateSession(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req CreateSessionRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Validate dates
		if req.StartDate.After(req.EndDate) {
			return errors.BadRequest("start_date must be before end_date", nil)
		}

		if req.StartDate.Equal(req.EndDate) {
			return errors.BadRequest("start_date and end_date cannot be the same", nil)
		}

		// Check if session already exists for year and semester
		var existingID string
		err := database.QueryRow(
			"SELECT id FROM sessions WHERE year = $1 AND semester = $2",
			req.Year, req.Semester,
		).Scan(&existingID)

		if err == nil {
			return errors.Conflict("session already exists for this year and semester", nil)
		} else if err != sql.ErrNoRows {
			return errors.DatabaseError("failed to check session existence")
		}

		// Create session
		var sess SessionResponse
		err = database.QueryRow(
			`INSERT INTO sessions (year, semester, start_date, end_date, is_active)
			VALUES ($1, $2, $3, $4, false)
			RETURNING id, year, semester, start_date, end_date, is_active, created_at, updated_at`,
			req.Year, req.Semester, req.StartDate, req.EndDate,
		).Scan(&sess.ID, &sess.Year, &sess.Semester, &sess.StartDate, &sess.EndDate, &sess.IsActive, &sess.CreatedAt, &sess.UpdatedAt)

		if err != nil {
			return errors.DatabaseError("failed to create session")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "CREATE", "session", sess.ID, sess.Year, "Session created",
		)

		return c.Status(fiber.StatusCreated).JSON(sess)
	}
}

func handleListSessions(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		rows, err := database.Query(
			`SELECT id, year, semester, start_date, end_date, is_active, created_at, updated_at
			FROM sessions
			ORDER BY year DESC, semester DESC`,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch sessions")
		}
		defer rows.Close()

		var sessions []SessionResponse

		for rows.Next() {
			var sess SessionResponse
			err := rows.Scan(
				&sess.ID, &sess.Year, &sess.Semester, &sess.StartDate, &sess.EndDate,
				&sess.IsActive, &sess.CreatedAt, &sess.UpdatedAt,
			)
			if err != nil {
				return errors.DatabaseError("failed to parse session data")
			}
			sessions = append(sessions, sess)
		}

		if err = rows.Err(); err != nil {
			return errors.DatabaseError("error reading session data")
		}

		return c.JSON(fiber.Map{
			"data":  sessions,
			"count": len(sessions),
		})
	}
}

func handleGetActiveSession(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var sess SessionResponse
		err := database.QueryRow(
			`SELECT id, year, semester, start_date, end_date, is_active, created_at, updated_at
			FROM sessions
			WHERE is_active = true
			LIMIT 1`,
		).Scan(
			&sess.ID, &sess.Year, &sess.Semester, &sess.StartDate, &sess.EndDate,
			&sess.IsActive, &sess.CreatedAt, &sess.UpdatedAt,
		)

		if err == sql.ErrNoRows {
			return errors.NotFound("no active session found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch active session")
		}

		return c.JSON(sess)
	}
}

func handleActivateSession(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sessionID := c.Params("id")

		// Check if session exists
		var sessionExists bool
		err := database.QueryRow(
			"SELECT EXISTS(SELECT 1 FROM sessions WHERE id = $1)",
			sessionID,
		).Scan(&sessionExists)

		if err != nil {
			return errors.DatabaseError("failed to check session existence")
		}

		if !sessionExists {
			return errors.NotFound("session not found")
		}

		// Start transaction
		tx, err := database.Begin()
		if err != nil {
			return errors.DatabaseError("failed to start transaction")
		}
		defer tx.Rollback()

		// Deactivate all other sessions
		_, err = tx.Exec(
			"UPDATE sessions SET is_active = false WHERE id != $1",
			sessionID,
		)

		if err != nil {
			return errors.DatabaseError("failed to deactivate other sessions")
		}

		// Activate the target session
		_, err = tx.Exec(
			"UPDATE sessions SET is_active = true, updated_at = now() WHERE id = $1",
			sessionID,
		)

		if err != nil {
			return errors.DatabaseError("failed to activate session")
		}

		// Get the activated session details to calculate enrollment years
		var sessionYear int
		err = tx.QueryRow(
			"SELECT year FROM sessions WHERE id = $1",
			sessionID,
		).Scan(&sessionYear)

		if err != nil {
			return errors.DatabaseError("failed to fetch session year")
		}

		// Auto-update student levels: level = current_session_year - enrollment_year
		// If enrollment_year is null, calculate from EXTRACT(YEAR FROM created_at)
		_, err = tx.Exec(
			`UPDATE profiles
			SET level = $1 - COALESCE(
				(SELECT enrollment_year FROM users WHERE users.id = profiles.user_id),
				EXTRACT(YEAR FROM (SELECT created_at FROM users WHERE users.id = profiles.user_id))
			)
			WHERE (SELECT role FROM users WHERE users.id = profiles.user_id) = 'STUDENT'`,
			sessionYear,
		)

		if err != nil {
			return errors.DatabaseError("failed to update student levels")
		}

		// Commit transaction
		err = tx.Commit()
		if err != nil {
			return errors.DatabaseError("failed to commit transaction")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "UPDATE", "session", sessionID, sessionYear, "Session activated and student levels updated",
		)

		// Fetch and return activated session
		var sess SessionResponse
		err = database.QueryRow(
			`SELECT id, year, semester, start_date, end_date, is_active, created_at, updated_at
			FROM sessions
			WHERE id = $1`,
			sessionID,
		).Scan(
			&sess.ID, &sess.Year, &sess.Semester, &sess.StartDate, &sess.EndDate,
			&sess.IsActive, &sess.CreatedAt, &sess.UpdatedAt,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch activated session")
		}

		return c.JSON(sess)
	}
}

func handleDeleteSession(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sessionID := c.Params("id")

		// Check if session exists and is active
		var isActive bool
		err := database.QueryRow(
			"SELECT is_active FROM sessions WHERE id = $1",
			sessionID,
		).Scan(&isActive)

		if err == sql.ErrNoRows {
			return errors.NotFound("session not found")
		} else if err != nil {
			return errors.DatabaseError("failed to check session")
		}

		if isActive {
			return errors.Conflict("cannot delete an active session", nil)
		}

		// Delete session
		result, err := database.Exec(
			"DELETE FROM sessions WHERE id = $1",
			sessionID,
		)

		if err != nil {
			return errors.DatabaseError("failed to delete session")
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected == 0 {
			return errors.NotFound("session not found")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "DELETE", "session", sessionID, sessionID, "Session deleted",
		)

		return c.JSON(fiber.Map{
			"message": "session deleted successfully",
		})
	}
}
