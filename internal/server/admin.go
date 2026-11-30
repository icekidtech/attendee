package server

import (
	"database/sql"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/validation"
)

type CreateAdminRequest struct {
	FirstName  string  `json:"first_name" validate:"required,min=2,max=100"`
	LastName   string  `json:"last_name" validate:"required,min=2,max=100"`
	OtherNames *string `json:"other_names" validate:"omitempty,max=100"`
	Email      string  `json:"email" validate:"required,email"`
	Password   string  `json:"password" validate:"required,min=8,max=128"`
}

type AdminResponse struct {
	ID         string    `json:"id"`
	FirstName  string    `json:"first_name"`
	LastName   string    `json:"last_name"`
	OtherNames *string   `json:"other_names,omitempty"`
	Email      string    `json:"email"`
	IsActive   bool      `json:"is_active"`
	CreatedAt  string    `json:"created_at"`
}

func adminRoutes(router fiber.Router, database *db.DB) {
	adminGroup := router.Group("/admins")

	// Only Super Admin can create admins
	adminGroup.Post("", auth.RequireRole(models.RoleSuperAdmin), handleCreateAdmin(database))
	adminGroup.Get("", auth.RequireRole(models.RoleSuperAdmin), handleListAdmins(database))
	adminGroup.Get("/:id", auth.RequireRole(models.RoleSuperAdmin), handleGetAdmin(database))
	adminGroup.Delete("/:id", auth.RequireRole(models.RoleSuperAdmin), handleDeactivateAdmin(database))
}

func handleCreateAdmin(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req CreateAdminRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if email already exists
		var existingUserID string
		err := database.QueryRow(
			"SELECT id FROM users WHERE email = $1",
			req.Email,
		).Scan(&existingUserID)

		if err == nil {
			return errors.Conflict("email already registered", nil)
		} else if err != sql.ErrNoRows {
			return errors.DatabaseError("failed to check user existence")
		}

		// Hash password
		passwordHash := auth.HashPassword(req.Password)

		// Create admin user
		admin := &models.User{
			FirstName:    req.FirstName,
			LastName:     req.LastName,
			OtherNames:   req.OtherNames,
			Email:        req.Email,
			PasswordHash: passwordHash,
			Role:         models.RoleAdmin,
			IsActive:     true,
		}

		err = database.QueryRow(
			`INSERT INTO users (role, first_name, last_name, other_names, email, password_hash, is_active)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id, created_at, updated_at`,
			admin.Role, admin.FirstName, admin.LastName, admin.OtherNames,
			admin.Email, admin.PasswordHash, admin.IsActive,
		).Scan(&admin.ID, &admin.CreatedAt, &admin.UpdatedAt)

		if err != nil {
			return errors.DatabaseError("failed to create admin")
		}

		// Log admin creation
		actorID := auth.GetUserIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "CREATE", "user", admin.ID, admin.Email, "Admin account created",
		)

		return c.Status(fiber.StatusCreated).JSON(toAdminResponse(admin))
	}
}

func handleListAdmins(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		rows, err := database.Query(
			`SELECT id, first_name, last_name, other_names, email, is_active, created_at
			FROM users
			WHERE role = $1 AND is_active = true
			ORDER BY created_at DESC`,
			models.RoleAdmin,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch admins")
		}
		defer rows.Close()

		var admins []AdminResponse

		for rows.Next() {
			var admin AdminResponse
			err := rows.Scan(
				&admin.ID, &admin.FirstName, &admin.LastName, &admin.OtherNames,
				&admin.Email, &admin.IsActive, &admin.CreatedAt,
			)
			if err != nil {
				return errors.DatabaseError("failed to parse admin data")
			}
			admins = append(admins, admin)
		}

		if err = rows.Err(); err != nil {
			return errors.DatabaseError("error reading admin data")
		}

		return c.JSON(fiber.Map{
			"data": admins,
			"count": len(admins),
		})
	}
}

func handleGetAdmin(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		adminID := c.Params("id")

		var admin AdminResponse
		err := database.QueryRow(
			`SELECT id, first_name, last_name, other_names, email, is_active, created_at
			FROM users
			WHERE id = $1 AND role = $2`,
			adminID, models.RoleAdmin,
		).Scan(
			&admin.ID, &admin.FirstName, &admin.LastName, &admin.OtherNames,
			&admin.Email, &admin.IsActive, &admin.CreatedAt,
		)

		if err == sql.ErrNoRows {
			return errors.NotFound("admin not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch admin")
		}

		return c.JSON(admin)
	}
}

func handleDeactivateAdmin(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		adminID := c.Params("id")
		actorID := auth.GetUserIDFromContext(c)

		// Prevent deactivating self
		if adminID == actorID {
			return errors.BadRequest("cannot deactivate your own account", nil)
		}

		// Soft delete - set is_active to false
		result, err := database.Exec(
			`UPDATE users SET is_active = false, updated_at = now()
			WHERE id = $1 AND role = $2`,
			adminID, models.RoleAdmin,
		)

		if err != nil {
			return errors.DatabaseError("failed to deactivate admin")
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected == 0 {
			return errors.NotFound("admin not found")
		}

		// Log admin deactivation
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, reason)
			VALUES ($1, $2, $3, $4, $5)`,
			actorID, "DEACTIVATE", "user", adminID, "Admin account deactivated",
		)

		return c.JSON(fiber.Map{
			"message": "admin deactivated successfully",
		})
	}
}

func toAdminResponse(admin *models.User) AdminResponse {
	return AdminResponse{
		ID:         admin.ID,
		FirstName:  admin.FirstName,
		LastName:   admin.LastName,
		OtherNames: admin.OtherNames,
		Email:      admin.Email,
		IsActive:   admin.IsActive,
		CreatedAt:  admin.CreatedAt.Format("2006-01-02T15:04:05Z"),
	}
}
