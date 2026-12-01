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

type CreateDepartmentRequest struct {
	FacultyID    string `json:"faculty_id" validate:"required,uuid"`
	Name         string `json:"name" validate:"required,min=2,max=200"`
	YearsOfStudy int    `json:"years_of_study" validate:"required,min=1,max=10"`
}

type UpdateDepartmentRequest struct {
	Name         string  `json:"name" validate:"required,min=2,max=200"`
	HodUserID    *string `json:"hod_user_id" validate:"omitempty,uuid"`
	YearsOfStudy *int    `json:"years_of_study" validate:"omitempty,min=1,max=10"`
}

type DepartmentResponse struct {
	ID           string  `json:"id"`
	FacultyID    string  `json:"faculty_id"`
	Name         string  `json:"name"`
	HodUserID    *string `json:"hod_user_id,omitempty"`
	HodName      *string `json:"hod_name,omitempty"`
	YearsOfStudy int     `json:"years_of_study"`
	CreatedAt    string  `json:"created_at"`
	UpdatedAt    string  `json:"updated_at"`
}

func departmentRoutes(router fiber.Router, database *db.DB) {
	departmentGroup := router.Group("/departments")

	// Public read endpoints
	departmentGroup.Get("", handleListDepartments(database))
	departmentGroup.Get("/:id", handleGetDepartment(database))

	// Protected write endpoints
	departmentGroup.Post("", rbac.RequirePermission(models.PermissionCreateDepartment), handleCreateDepartment(database))
	departmentGroup.Put("/:id", rbac.RequirePermission(models.PermissionUpdateDepartment), handleUpdateDepartment(database))
	departmentGroup.Delete("/:id", rbac.RequirePermission(models.PermissionDeleteDepartment), handleDeleteDepartment(database))
}

func handleListDepartments(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		facultyID := c.Query("faculty_id", "")

		query := `SELECT d.id, d.faculty_id, d.name, d.hod_user_id, d.years_of_study,
				 CASE WHEN d.hod_user_id IS NOT NULL THEN CONCAT(u.first_name, ' ', u.last_name) ELSE NULL END as hod_name,
				 d.created_at, d.updated_at
				 FROM departments d
				 LEFT JOIN users u ON d.hod_user_id = u.id`

		args := []interface{}{}

		if facultyID != "" {
			query += " WHERE d.faculty_id = $1"
			args = append(args, facultyID)
		}

		query += " ORDER BY d.name ASC"

		rows, err := database.Query(query, args...)
		if err != nil {
			return errors.DatabaseError("failed to fetch departments")
		}
		defer rows.Close()

		var departments []DepartmentResponse

		for rows.Next() {
			var dept DepartmentResponse
			err := rows.Scan(&dept.ID, &dept.FacultyID, &dept.Name, &dept.HodUserID, &dept.YearsOfStudy, &dept.HodName, &dept.CreatedAt, &dept.UpdatedAt)
			if err != nil {
				return errors.DatabaseError("failed to parse department data")
			}
			departments = append(departments, dept)
		}

		if err = rows.Err(); err != nil {
			return errors.DatabaseError("error reading department data")
		}

		return c.JSON(fiber.Map{
			"data":  departments,
			"count": len(departments),
		})
	}
}

func handleGetDepartment(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		departmentID := c.Params("id")

		var dept DepartmentResponse
		err := database.QueryRow(
			`SELECT d.id, d.faculty_id, d.name, d.hod_user_id, d.years_of_study,
			 CASE WHEN d.hod_user_id IS NOT NULL THEN CONCAT(u.first_name, ' ', u.last_name) ELSE NULL END as hod_name,
			 d.created_at, d.updated_at
			 FROM departments d
			 LEFT JOIN users u ON d.hod_user_id = u.id
			 WHERE d.id = $1`,
			departmentID,
		).Scan(&dept.ID, &dept.FacultyID, &dept.Name, &dept.HodUserID, &dept.YearsOfStudy, &dept.HodName, &dept.CreatedAt, &dept.UpdatedAt)

		if err == sql.ErrNoRows {
			return errors.NotFound("department not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch department")
		}

		return c.JSON(dept)
	}
}

func handleCreateDepartment(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req CreateDepartmentRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if faculty exists
		var facultyName string
		err := database.QueryRow(
			"SELECT name FROM faculties WHERE id = $1",
			req.FacultyID,
		).Scan(&facultyName)

		if err == sql.ErrNoRows {
			return errors.NotFound("faculty not found")
		} else if err != nil {
			return errors.DatabaseError("failed to check faculty")
		}

		// Check if department name already exists in this faculty
		var existingID string
		err = database.QueryRow(
			"SELECT id FROM departments WHERE faculty_id = $1 AND name = $2",
			req.FacultyID, req.Name,
		).Scan(&existingID)

		if err == nil {
			return errors.Conflict("department name already exists in this faculty", nil)
		} else if err != sql.ErrNoRows {
			return errors.DatabaseError("failed to check department existence")
		}

		// Create department
		var dept DepartmentResponse
		err = database.QueryRow(
			`INSERT INTO departments (faculty_id, name, years_of_study)
			VALUES ($1, $2, $3)
			RETURNING id, faculty_id, name, hod_user_id, years_of_study, created_at, updated_at`,
			req.FacultyID, req.Name, req.YearsOfStudy,
		).Scan(&dept.ID, &dept.FacultyID, &dept.Name, &dept.HodUserID, &dept.YearsOfStudy, &dept.CreatedAt, &dept.UpdatedAt)

		if err != nil {
			return errors.DatabaseError("failed to create department")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "CREATE", "department", dept.ID, req.Name, "Department created",
		)

		return c.Status(fiber.StatusCreated).JSON(dept)
	}
}

func handleUpdateDepartment(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		departmentID := c.Params("id")

		var req UpdateDepartmentRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if department exists
		var currentName string
		var currentFacultyID string
		var currentYearsOfStudy int
		err := database.QueryRow(
			"SELECT name, faculty_id, years_of_study FROM departments WHERE id = $1",
			departmentID,
		).Scan(&currentName, &currentFacultyID, &currentYearsOfStudy)

		if err == sql.ErrNoRows {
			return errors.NotFound("department not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch department")
		}

		// If HOD is provided, verify the admin user exists and is an ADMIN
		if req.HodUserID != nil {
			var userRole models.UserRole
			err := database.QueryRow(
				"SELECT role FROM users WHERE id = $1",
				*req.HodUserID,
			).Scan(&userRole)

			if err == sql.ErrNoRows {
				return errors.NotFound("admin user not found")
			} else if err != nil {
				return errors.DatabaseError("failed to verify admin user")
			}

			if userRole != models.RoleAdmin {
				return errors.BadRequest("user must have ADMIN role to be HOD", nil)
			}
		}

		// Check if new name already exists (excluding current department)
		if req.Name != currentName {
			var existingID string
			err := database.QueryRow(
				"SELECT id FROM departments WHERE faculty_id = $1 AND name = $2 AND id != $3",
				currentFacultyID, req.Name, departmentID,
			).Scan(&existingID)

			if err == nil {
				return errors.Conflict("department name already exists in this faculty", nil)
			} else if err != sql.ErrNoRows {
				return errors.DatabaseError("failed to check department existence")
			}
		}

		// Update years_of_study only if provided and user has permission
		yearsOfStudy := currentYearsOfStudy
		if req.YearsOfStudy != nil {
			yearsOfStudy = *req.YearsOfStudy
		}

		// Update department
		result, err := database.Exec(
			`UPDATE departments SET name = $1, hod_user_id = $2, years_of_study = $3, updated_at = now()
			WHERE id = $4`,
			req.Name, req.HodUserID, yearsOfStudy, departmentID,
		)

		if err != nil {
			return errors.DatabaseError("failed to update department")
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected == 0 {
			return errors.NotFound("department not found")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			actorID, "UPDATE", "department", departmentID, currentName, req.Name, "Department updated",
		)

		// Return updated department
		var dept DepartmentResponse
		_ = database.QueryRow(
			`SELECT d.id, d.faculty_id, d.name, d.hod_user_id, d.years_of_study,
			 CASE WHEN d.hod_user_id IS NOT NULL THEN CONCAT(u.first_name, ' ', u.last_name) ELSE NULL END as hod_name,
			 d.created_at, d.updated_at
			 FROM departments d
			 LEFT JOIN users u ON d.hod_user_id = u.id
			 WHERE d.id = $1`,
			departmentID,
		).Scan(&dept.ID, &dept.FacultyID, &dept.Name, &dept.HodUserID, &dept.YearsOfStudy, &dept.HodName, &dept.CreatedAt, &dept.UpdatedAt)

		return c.JSON(dept)
	}
}

func handleDeleteDepartment(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		departmentID := c.Params("id")

		// Check if department exists
		var deptName string
		err := database.QueryRow(
			"SELECT name FROM departments WHERE id = $1",
			departmentID,
		).Scan(&deptName)

		if err == sql.ErrNoRows {
			return errors.NotFound("department not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch department")
		}

		// Check if department has courses
		var courseCount int
		err = database.QueryRow(
			"SELECT COUNT(*) FROM courses WHERE department_id = $1",
			departmentID,
		).Scan(&courseCount)

		if err == nil && courseCount > 0 {
			return errors.Conflict("cannot delete department with existing courses", fiber.Map{
				"course_count": courseCount,
			})
		}

		// Delete department
		result, err := database.Exec(
			"DELETE FROM departments WHERE id = $1",
			departmentID,
		)

		if err != nil {
			return errors.DatabaseError("failed to delete department")
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected == 0 {
			return errors.NotFound("department not found")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "DELETE", "department", departmentID, deptName, "Department deleted",
		)

		return c.JSON(fiber.Map{
			"message": "department deleted successfully",
		})
	}
}
