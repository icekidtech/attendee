package server

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/email"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/validation"
)

type PasswordResetRequestRequest struct {
	Email string `json:"email" validate:"required,email"`
}

type PasswordResetVerifyRequest struct {
	Token       string `json:"token" validate:"required"`
	NewPassword string `json:"new_password" validate:"required,min=8,max=128"`
}

type PasswordResetResponse struct {
	Message string `json:"message"`
}

func passwordResetRoutes(router fiber.Router, database *db.DB, emailSender *email.EmailSender) {
	resetGroup := router.Group("/auth/password")

	// Public endpoints - no authentication required
	resetGroup.Post("/request", handlePasswordResetRequest(database, emailSender))
	resetGroup.Post("/reset", handlePasswordReset(database))
	resetGroup.Post("/verify", handleVerifyResetToken(database))
}

func handlePasswordResetRequest(database *db.DB, emailSender *email.EmailSender) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req PasswordResetRequestRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Find user by email
		user := &models.User{}
		err := database.QueryRow(
			`SELECT id, role, first_name, last_name, email, is_active FROM users WHERE email = $1`,
			req.Email,
		).Scan(&user.ID, &user.Role, &user.FirstName, &user.LastName, &user.Email, &user.IsActive)

		if err == sql.ErrNoRows {
			// Don't reveal if email exists - return success anyway
			return c.JSON(fiber.Map{
				"message": "If an account with this email exists, a password reset link has been sent.",
			})
		} else if err != nil {
			return errors.DatabaseError("failed to fetch user")
		}

		// Check if user is active
		if !user.IsActive {
			return c.JSON(fiber.Map{
				"message": "If an account with this email exists, a password reset link has been sent.",
			})
		}

		// Generate reset token
		token := generateResetToken()
		expiresAt := time.Now().Add(2 * time.Hour) // 2 hour expiry

		// Store reset token in database
		_, err = database.Exec(
			`INSERT INTO password_reset_tokens (user_id, token, expires_at) 
			VALUES ($1, $2, $3) 
			ON CONFLICT (user_id) DO UPDATE SET token = $2, expires_at = $3, created_at = now()`,
			user.ID, token, expiresAt,
		)
		if err != nil {
			return errors.DatabaseError("failed to create reset token")
		}

		// Determine dashboard URL based on role
		dashboardBase := c.Locals("frontend_url")
		if dashboardBase == nil {
			dashboardBase = "http://localhost:3000"
		}

		var resetURL string
		if user.Role == models.RoleSuperAdmin || user.Role == models.RoleAdmin {
			resetURL = fmt.Sprintf("%s/admin/reset-password?token=%s", dashboardBase, url.QueryEscape(token))
		} else {
			resetURL = fmt.Sprintf("%s/student/reset-password?token=%s", dashboardBase, url.QueryEscape(token))
		}

		// Send reset email
		emailSender.SendPasswordResetEmail(user.Email, email.PasswordResetData{
			FirstName:   user.FirstName,
			LastName:    user.LastName,
			Email:       user.Email,
			ResetURL:    resetURL,
			ExpiryHours: 2,
		})

		// Always return success (don't leak email existence)
		return c.JSON(fiber.Map{
			"message": "If an account with this email exists, a password reset link has been sent.",
		})
	}
}

func handleVerifyResetToken(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		type VerifyRequest struct {
			Token string `json:"token" validate:"required"`
		}

		var req VerifyRequest
		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if token exists and is not expired
		var userID string
		var email string
		var role string
		var firstName string
		var lastName string

		err := database.QueryRow(
			`SELECT prt.user_id, u.email, u.role, u.first_name, u.last_name 
			FROM password_reset_tokens prt
			JOIN users u ON prt.user_id = u.id
			WHERE prt.token = $1 AND prt.expires_at > now()`,
			req.Token,
		).Scan(&userID, &email, &role, &firstName, &lastName)

		if err == sql.ErrNoRows {
			return errors.BadRequest("invalid or expired reset token", nil)
		} else if err != nil {
			return errors.DatabaseError("failed to verify token")
		}

		// Token is valid
		return c.JSON(fiber.Map{
			"valid": true,
			"user": fiber.Map{
				"id":        userID,
				"email":     email,
				"role":      role,
				"firstName": firstName,
				"lastName":  lastName,
			},
		})
	}
}

func handlePasswordReset(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req PasswordResetVerifyRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Find user by token
		var userID string
		var email string
		var firstName string
		var lastName string

		err := database.QueryRow(
			`SELECT prt.user_id, u.email, u.first_name, u.last_name 
			FROM password_reset_tokens prt
			JOIN users u ON prt.user_id = u.id
			WHERE prt.token = $1 AND prt.expires_at > now()`,
			req.Token,
		).Scan(&userID, &email, &firstName, &lastName)

		if err == sql.ErrNoRows {
			return errors.BadRequest("invalid or expired reset token", nil)
		} else if err != nil {
			return errors.DatabaseError("failed to verify token")
		}

		// Hash new password
		passwordHash := auth.HashPassword(req.NewPassword)

		// Update user password
		_, err = database.Exec(
			`UPDATE users SET password_hash = $1, updated_at = now() WHERE id = $2`,
			passwordHash, userID,
		)
		if err != nil {
			return errors.DatabaseError("failed to update password")
		}

		// Delete used token
		_, err = database.Exec(
			`DELETE FROM password_reset_tokens WHERE user_id = $1`,
			userID,
		)
		if err != nil {
			// Log but don't fail - password was already updated
			return c.JSON(fiber.Map{
				"message": "Password reset successfully",
			})
		}

		return c.JSON(fiber.Map{
			"message": "Password reset successfully. You can now login with your new password.",
		})
	}
}

// generateResetToken generates a secure reset token
func generateResetToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}
