package server

import (
	"database/sql"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/email"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/validation"
)

type SignupRequest struct {
	FirstName  string  `json:"first_name" validate:"required,min=2,max=100"`
	LastName   string  `json:"last_name" validate:"required,min=2,max=100"`
	OtherNames *string `json:"other_names" validate:"omitempty,max=100"`
	Email      string  `json:"email" validate:"required,email"`
	Password   string  `json:"password" validate:"required,min=8,max=128"`
	MatricNo   *string `json:"matric_no" validate:"omitempty,max=50"`
}

type LoginRequest struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" validate:"required"`
}

func authRoutes(router fiber.Router, database *db.DB, tokenManager *auth.TokenManager, emailSender *email.EmailSender) {
	authGroup := router.Group("/auth")

	// Student auth
	authGroup.Post("/signup", handleSignup(database, tokenManager, emailSender))
	authGroup.Post("/login", handleLogin(database, tokenManager))
	authGroup.Post("/refresh", handleRefresh(database, tokenManager))

	// Admin auth
	authGroup.Post("/admin/login", handleAdminLogin(database, tokenManager))

	// Password reset (public)
	passwordResetRoutes(authGroup, database, emailSender)
}

func handleSignup(database *db.DB, tokenManager *auth.TokenManager, emailSender *email.EmailSender) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req SignupRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if user already exists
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

		// Create user with STUDENT role
		user := &models.User{
			FirstName:    req.FirstName,
			LastName:     req.LastName,
			OtherNames:   req.OtherNames,
			Email:        req.Email,
			PasswordHash: passwordHash,
			MatricNo:     req.MatricNo,
			Role:         models.RoleStudent,
			IsActive:     true,
		}

		err = database.QueryRow(
			`INSERT INTO users (role, first_name, last_name, other_names, email, password_hash, matric_no, is_active, enrollment_year)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id, created_at, updated_at`,
			user.Role, user.FirstName, user.LastName, user.OtherNames,
			user.Email, user.PasswordHash, user.MatricNo, user.IsActive, time.Now().Year(),
		).Scan(&user.ID, &user.CreatedAt, &user.UpdatedAt)

		if err != nil {
			return errors.DatabaseError("failed to create user")
		}

		// Send welcome email
		dashboardURL := c.Locals("frontend_url")
		if dashboardURL == nil {
			dashboardURL = "http://localhost:3000/student/dashboard"
		}

		emailSender.SendWelcomeEmail(user.Email, email.WelcomeData{
			FirstName:    user.FirstName,
			LastName:     user.LastName,
			Email:        user.Email,
			Role:         string(user.Role),
			MatricNo:     *user.MatricNo,
			DashboardURL: dashboardURL.(string),
		})

		// Generate tokens
		tokens, err := tokenManager.GenerateTokens(user)
		if err != nil {
			return errors.InternalError("failed to generate tokens")
		}

		return c.Status(fiber.StatusCreated).JSON(fiber.Map{
			"user":   toUserResponse(user),
			"tokens": tokens,
		})
	}
}

func handleLogin(database *db.DB, tokenManager *auth.TokenManager) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req LoginRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Fetch user by email
		user := &models.User{}
		err := database.QueryRow(
			`SELECT id, role, first_name, last_name, other_names, email, password_hash, matric_no, is_active, created_at, updated_at
			FROM users WHERE email = $1`,
			req.Email,
		).Scan(
			&user.ID, &user.Role, &user.FirstName, &user.LastName, &user.OtherNames,
			&user.Email, &user.PasswordHash, &user.MatricNo, &user.IsActive,
			&user.CreatedAt, &user.UpdatedAt,
		)

		if err == sql.ErrNoRows {
			return errors.Unauthorized("invalid email or password")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch user")
		}

		if !user.IsActive {
			return errors.Unauthorized("account is inactive")
		}

		// Verify password
		if !auth.VerifyPassword(user.PasswordHash, req.Password) {
			return errors.Unauthorized("invalid email or password")
		}

		// Generate tokens
		tokens, err := tokenManager.GenerateTokens(user)
		if err != nil {
			return errors.InternalError("failed to generate tokens")
		}

		return c.JSON(fiber.Map{
			"tokens": tokens,
		})
	}
}

func handleRefresh(database *db.DB, tokenManager *auth.TokenManager) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req RefreshRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Verify refresh token
		claims, err := tokenManager.VerifyRefreshToken(req.RefreshToken)
		if err != nil {
			return errors.Unauthorized("invalid or expired refresh token")
		}

		// Fetch user
		user := &models.User{}
		err = database.QueryRow(
			`SELECT id, role, first_name, last_name, other_names, email, password_hash, matric_no, is_active, created_at, updated_at
			FROM users WHERE id = $1`,
			claims.Subject,
		).Scan(
			&user.ID, &user.Role, &user.FirstName, &user.LastName, &user.OtherNames,
			&user.Email, &user.PasswordHash, &user.MatricNo, &user.IsActive,
			&user.CreatedAt, &user.UpdatedAt,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch user")
		}

		if !user.IsActive {
			return errors.Unauthorized("account is inactive")
		}

		// Generate new tokens
		tokens, err := tokenManager.GenerateTokens(user)
		if err != nil {
			return errors.InternalError("failed to generate tokens")
		}

		return c.JSON(fiber.Map{
			"tokens": tokens,
		})
	}
}

func toUserResponse(user *models.User) *models.UserResponse {
	return &models.UserResponse{
		ID:         user.ID,
		Role:       user.Role,
		FirstName:  user.FirstName,
		LastName:   user.LastName,
		OtherNames: user.OtherNames,
		Email:      user.Email,
		MatricNo:   user.MatricNo,
		IsActive:   user.IsActive,
		CreatedAt:  user.CreatedAt,
	}
}

func handleAdminLogin(database *db.DB, tokenManager *auth.TokenManager) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req LoginRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Fetch user by email
		user := &models.User{}
		err := database.QueryRow(
			`SELECT id, role, first_name, last_name, other_names, email, password_hash, matric_no, is_active, created_at, updated_at
			FROM users WHERE email = $1`,
			req.Email,
		).Scan(
			&user.ID, &user.Role, &user.FirstName, &user.LastName, &user.OtherNames,
			&user.Email, &user.PasswordHash, &user.MatricNo, &user.IsActive,
			&user.CreatedAt, &user.UpdatedAt,
		)

		if err == sql.ErrNoRows {
			return errors.Unauthorized("invalid email or password")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch user")
		}

		// Check if user is SUPER_ADMIN or ADMIN
		if user.Role != models.RoleSuperAdmin && user.Role != models.RoleAdmin {
			return errors.Unauthorized("admin access required")
		}

		if !user.IsActive {
			return errors.Unauthorized("account is inactive")
		}

		// Verify password
		if !auth.VerifyPassword(user.PasswordHash, req.Password) {
			return errors.Unauthorized("invalid email or password")
		}

		// Generate tokens
		tokens, err := tokenManager.GenerateTokens(user)
		if err != nil {
			return errors.InternalError("failed to generate tokens")
		}

		return c.JSON(fiber.Map{
			"tokens": tokens,
		})
	}
}
