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

type CreateCourseRequest struct {
	DepartmentID string `json:"department_id" validate:"required,uuid"`
	Code         string `json:"code" validate:"required,min=2,max=20"`
	Title        string `json:"title" validate:"required,min=2,max=200"`
}

type UpdateCourseRequest struct {
	Code  string `json:"code" validate:"required,min=2,max=20"`
	Title string `json:"title" validate:"required,min=2,max=200"`
}

type CourseResponse struct {
	ID           string `json:"id"`
	DepartmentID string `json:"department_id"`
	Code         string `json:"code"`
	Title        string `json:"title"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

func courseRoutes(router fiber.Router, database *db.DB) {
	courseGroup := router.Group("/courses")

	// Public read endpoints
	courseGroup.Get("", handleListCourses(database))
	courseGroup.Get("/:id", handleGetCourse(database))

	// Protected write endpoints
	courseGroup.Post("", rbac.RequirePermission(models.PermissionCreateCourse), handleCreateCourse(database))
	courseGroup.Put("/:id", rbac.RequirePermission(models.PermissionUpdateCourse), handleUpdateCourse(database))
	courseGroup.Delete("/:id", rbac.RequirePermission(models.PermissionDeleteCourse), handleDeleteCourse(database))
}

func handleListCourses(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		departmentID := c.Query("department_id", "")

		query := `SELECT id, department_id, code, title, created_at, updated_at
				 FROM courses`

		args := []interface{}{}

		if departmentID != "" {
			query += " WHERE department_id = $1"
			args = append(args, departmentID)
		}

		query += " ORDER BY code ASC"

		rows, err := database.Query(query, args...)
		if err != nil {
			return errors.DatabaseError("failed to fetch courses")
		}
		defer rows.Close()

		var courses []CourseResponse

		for rows.Next() {
			var course CourseResponse
			err := rows.Scan(&course.ID, &course.DepartmentID, &course.Code, &course.Title, &course.CreatedAt, &course.UpdatedAt)
			if err != nil {
				return errors.DatabaseError("failed to parse course data")
			}
			courses = append(courses, course)
		}

		if err = rows.Err(); err != nil {
			return errors.DatabaseError("error reading course data")
		}

		return c.JSON(fiber.Map{
			"data":  courses,
			"count": len(courses),
		})
	}
}

func handleGetCourse(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		courseID := c.Params("id")

		var course CourseResponse
		err := database.QueryRow(
			`SELECT id, department_id, code, title, created_at, updated_at
			 FROM courses
			 WHERE id = $1`,
			courseID,
		).Scan(&course.ID, &course.DepartmentID, &course.Code, &course.Title, &course.CreatedAt, &course.UpdatedAt)

		if err == sql.ErrNoRows {
			return errors.NotFound("course not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch course")
		}

		return c.JSON(course)
	}
}

func handleCreateCourse(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req CreateCourseRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if department exists
		var deptName string
		err := database.QueryRow(
			"SELECT name FROM departments WHERE id = $1",
			req.DepartmentID,
		).Scan(&deptName)

		if err == sql.ErrNoRows {
			return errors.NotFound("department not found")
		} else if err != nil {
			return errors.DatabaseError("failed to check department")
		}

		// Check if course code already exists in this department
		var existingID string
		err = database.QueryRow(
			"SELECT id FROM courses WHERE department_id = $1 AND code = $2",
			req.DepartmentID, req.Code,
		).Scan(&existingID)

		if err == nil {
			return errors.Conflict("course code already exists in this department", nil)
		} else if err != sql.ErrNoRows {
			return errors.DatabaseError("failed to check course existence")
		}

		// Create course
		var course CourseResponse
		err = database.QueryRow(
			`INSERT INTO courses (department_id, code, title)
			VALUES ($1, $2, $3)
			RETURNING id, department_id, code, title, created_at, updated_at`,
			req.DepartmentID, req.Code, req.Title,
		).Scan(&course.ID, &course.DepartmentID, &course.Code, &course.Title, &course.CreatedAt, &course.UpdatedAt)

		if err != nil {
			return errors.DatabaseError("failed to create course")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "CREATE", "course", course.ID, req.Code, "Course created",
		)

		return c.Status(fiber.StatusCreated).JSON(course)
	}
}

func handleUpdateCourse(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		courseID := c.Params("id")

		var req UpdateCourseRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if course exists
		var currentCode string
		var deptID string
		err := database.QueryRow(
			"SELECT code, department_id FROM courses WHERE id = $1",
			courseID,
		).Scan(&currentCode, &deptID)

		if err == sql.ErrNoRows {
			return errors.NotFound("course not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch course")
		}

		// Check if new code already exists (excluding current course)
		if req.Code != currentCode {
			var existingID string
			err := database.QueryRow(
				"SELECT id FROM courses WHERE department_id = $1 AND code = $2 AND id != $3",
				deptID, req.Code, courseID,
			).Scan(&existingID)

			if err == nil {
				return errors.Conflict("course code already exists in this department", nil)
			} else if err != sql.ErrNoRows {
				return errors.DatabaseError("failed to check course existence")
			}
		}

		// Update course
		result, err := database.Exec(
			`UPDATE courses SET code = $1, title = $2, updated_at = now()
			WHERE id = $3`,
			req.Code, req.Title, courseID,
		)

		if err != nil {
			return errors.DatabaseError("failed to update course")
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected == 0 {
			return errors.NotFound("course not found")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			actorID, "UPDATE", "course", courseID, currentCode, req.Code, "Course updated",
		)

		// Return updated course
		var course CourseResponse
		_ = database.QueryRow(
			`SELECT id, department_id, code, title, created_at, updated_at
			 FROM courses
			 WHERE id = $1`,
			courseID,
		).Scan(&course.ID, &course.DepartmentID, &course.Code, &course.Title, &course.CreatedAt, &course.UpdatedAt)

		return c.JSON(course)
	}
}

func handleDeleteCourse(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		courseID := c.Params("id")

		// Check if course exists
		var courseCode string
		err := database.QueryRow(
			"SELECT code FROM courses WHERE id = $1",
			courseID,
		).Scan(&courseCode)

		if err == sql.ErrNoRows {
			return errors.NotFound("course not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch course")
		}

		// Check if course has classes
		var classCount int
		err = database.QueryRow(
			"SELECT COUNT(*) FROM classes WHERE course_id = $1",
			courseID,
		).Scan(&classCount)

		if err == nil && classCount > 0 {
			return errors.Conflict("cannot delete course with existing classes", fiber.Map{
				"class_count": classCount,
			})
		}

		// Delete course
		result, err := database.Exec(
			"DELETE FROM courses WHERE id = $1",
			courseID,
		)

		if err != nil {
			return errors.DatabaseError("failed to delete course")
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected == 0 {
			return errors.NotFound("course not found")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "DELETE", "course", courseID, courseCode, "Course deleted",
		)

		return c.JSON(fiber.Map{
			"message": "course deleted successfully",
		})
	}
}
