package server

import (
	"database/sql"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/rbac"
	"github.com/icekidtech/attendee/internal/validation"
)

type CreateFacultyRequest struct {
	Name string `json:"name" validate:"required,min=2,max=200"`
}

type UpdateFacultyRequest struct {
	Name string `json:"name" validate:"required,min=2,max=200"`
}

type FacultyResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func facultyRoutes(router fiber.Router, database *db.DB) {
	facultyGroup := router.Group("/faculties")

	// Public read endpoints
	facultyGroup.Get("", handleListFaculties(database))
	facultyGroup.Get("/:id", handleGetFaculty(database))

	// Protected write endpoints (require permission)
	facultyGroup.Post("", rbac.RequirePermission(models.PermissionCreateFaculty), handleCreateFaculty(database))
	facultyGroup.Put("/:id", rbac.RequirePermission(models.PermissionUpdateFaculty), handleUpdateFaculty(database))
	facultyGroup.Delete("/:id", rbac.RequirePermission(models.PermissionDeleteFaculty), handleDeleteFaculty(database))
}

func handleListFaculties(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		rows, err := database.Query(
			`SELECT id, name, created_at, updated_at
			FROM faculties
			ORDER BY name ASC`,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch faculties")
		}
		defer rows.Close()

		var faculties []FacultyResponse

		for rows.Next() {
			var faculty FacultyResponse
			err := rows.Scan(&faculty.ID, &faculty.Name, &faculty.CreatedAt, &faculty.UpdatedAt)
			if err != nil {
				return errors.DatabaseError("failed to parse faculty data")
			}
			faculties = append(faculties, faculty)
		}

		if err = rows.Err(); err != nil {
			return errors.DatabaseError("error reading faculty data")
		}

		return c.JSON(fiber.Map{
			"data":  faculties,
			"count": len(faculties),
		})
	}
}

func handleGetFaculty(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		facultyID := c.Params("id")

		var faculty FacultyResponse
		err := database.QueryRow(
			`SELECT id, name, created_at, updated_at
			FROM faculties
			WHERE id = $1`,
			facultyID,
		).Scan(&faculty.ID, &faculty.Name, &faculty.CreatedAt, &faculty.UpdatedAt)

		if err == sql.ErrNoRows {
			return errors.NotFound("faculty not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch faculty")
		}

		return c.JSON(faculty)
	}
}

func handleCreateFaculty(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req CreateFacultyRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if faculty name already exists
		var existingID string
		err := database.QueryRow(
			"SELECT id FROM faculties WHERE name = $1",
			req.Name,
		).Scan(&existingID)

		if err == nil {
			return errors.Conflict("faculty name already exists", nil)
		} else if err != sql.ErrNoRows {
			return errors.DatabaseError("failed to check faculty existence")
		}

		// Create faculty
		var faculty FacultyResponse
		err = database.QueryRow(
			`INSERT INTO faculties (name)
			VALUES ($1)
			RETURNING id, name, created_at, updated_at`,
			req.Name,
		).Scan(&faculty.ID, &faculty.Name, &faculty.CreatedAt, &faculty.UpdatedAt)

		if err != nil {
			return errors.DatabaseError("failed to create faculty")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "CREATE", "faculty", faculty.ID, req.Name, "Faculty created",
		)

		return c.Status(fiber.StatusCreated).JSON(faculty)
	}
}

func handleUpdateFaculty(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		facultyID := c.Params("id")

		var req UpdateFacultyRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if faculty exists
		var currentName string
		err := database.QueryRow(
			"SELECT name FROM faculties WHERE id = $1",
			facultyID,
		).Scan(&currentName)

		if err == sql.ErrNoRows {
			return errors.NotFound("faculty not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch faculty")
		}

		// Check if new name already exists (excluding current faculty)
		if req.Name != currentName {
			var existingID string
			err := database.QueryRow(
				"SELECT id FROM faculties WHERE name = $1 AND id != $2",
				req.Name, facultyID,
			).Scan(&existingID)

			if err == nil {
				return errors.Conflict("faculty name already exists", nil)
			} else if err != sql.ErrNoRows {
				return errors.DatabaseError("failed to check faculty existence")
			}
		}

		// Update faculty
		result, err := database.Exec(
			`UPDATE faculties SET name = $1, updated_at = now()
			WHERE id = $2`,
			req.Name, facultyID,
		)

		if err != nil {
			return errors.DatabaseError("failed to update faculty")
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected == 0 {
			return errors.NotFound("faculty not found")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			actorID, "UPDATE", "faculty", facultyID, currentName, req.Name, "Faculty updated",
		)

		// Return updated faculty
		var faculty FacultyResponse
		_ = database.QueryRow(
			`SELECT id, name, created_at, updated_at
			FROM faculties
			WHERE id = $1`,
			facultyID,
		).Scan(&faculty.ID, &faculty.Name, &faculty.CreatedAt, &faculty.UpdatedAt)

		return c.JSON(faculty)
	}
}

func handleDeleteFaculty(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		facultyID := c.Params("id")

		// Check if faculty exists
		var facultyName string
		err := database.QueryRow(
			"SELECT name FROM faculties WHERE id = $1",
			facultyID,
		).Scan(&facultyName)

		if err == sql.ErrNoRows {
			return errors.NotFound("faculty not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch faculty")
		}

		// Check if faculty has departments
		var departmentCount int
		err = database.QueryRow(
			"SELECT COUNT(*) FROM departments WHERE faculty_id = $1",
			facultyID,
		).Scan(&departmentCount)

		if err == nil && departmentCount > 0 {
			return errors.Conflict("cannot delete faculty with existing departments", fiber.Map{
				"department_count": departmentCount,
			})
		}

		// Soft delete - actually delete for faculties (no active records)
		result, err := database.Exec(
			"DELETE FROM faculties WHERE id = $1",
			facultyID,
		)

		if err != nil {
			return errors.DatabaseError("failed to delete faculty")
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected == 0 {
			return errors.NotFound("faculty not found")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "DELETE", "faculty", facultyID, facultyName, "Faculty deleted",
		)

		return c.JSON(fiber.Map{
			"message": "faculty deleted successfully",
		})
	}
}

func getActorIDFromContext(c *fiber.Ctx) string {
	claims := getClaimsFromContext(c)
	if claims != nil {
		return claims.UserID
	}
	return ""
}

func getClaimsFromContext(c *fiber.Ctx) *AuthClaims {
	claims, ok := c.Locals("claims").(*AuthClaims)
	if !ok {
		return nil
	}
	return claims
}

type AuthClaims struct {
	UserID string
}
