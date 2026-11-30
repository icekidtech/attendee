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

type UpdateBioRequest struct {
	Phone        *string `json:"phone" validate:"omitempty,max=20"`
	FacultyID    *string `json:"faculty_id" validate:"omitempty,uuid"`
	DepartmentID *string `json:"department_id" validate:"omitempty,uuid"`
	Level        *int    `json:"level" validate:"omitempty,min=1,max=7"`
	PictureURL   *string `json:"picture_url" validate:"omitempty,url"`
}

func userRoutes(router fiber.Router, database *db.DB) {
	router.Get("/me", handleGetCurrentUser(database))
	router.Put("/me/bio", handleUpdateBio(database))
}

func handleGetCurrentUser(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userID := auth.GetUserIDFromContext(c)
		if userID == "" {
			return errors.Unauthorized("invalid token")
		}

		// Fetch user
		user := &models.User{}
		err := database.QueryRow(
			`SELECT id, role, first_name, last_name, other_names, email, matric_no, is_active, created_at, updated_at
			FROM users WHERE id = $1`,
			userID,
		).Scan(
			&user.ID, &user.Role, &user.FirstName, &user.LastName, &user.OtherNames,
			&user.Email, &user.MatricNo, &user.IsActive,
			&user.CreatedAt, &user.UpdatedAt,
		)

		if err == sql.ErrNoRows {
			return errors.NotFound("user not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch user")
		}

		// Fetch profile if exists
		profile := &models.Profile{}
		err = database.QueryRow(
			`SELECT user_id, phone, faculty_id, department_id, level, picture_url, completed_at, created_at, updated_at
			FROM profiles WHERE user_id = $1`,
			userID,
		).Scan(
			&profile.UserID, &profile.Phone, &profile.FacultyID, &profile.DepartmentID,
			&profile.Level, &profile.PictureURL, &profile.CompletedAt,
			&profile.CreatedAt, &profile.UpdatedAt,
		)

		userResp := toUserResponse(user)

		if err == nil {
			userResp.Profile = profile
		} else if err != sql.ErrNoRows {
			return errors.DatabaseError("failed to fetch profile")
		}

		return c.JSON(userResp)
	}
}

func handleUpdateBio(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userID := auth.GetUserIDFromContext(c)
		if userID == "" {
			return errors.Unauthorized("invalid token")
		}

		var req UpdateBioRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if profile exists
		var profileExists bool
		err := database.QueryRow(
			"SELECT EXISTS(SELECT 1 FROM profiles WHERE user_id = $1)",
			userID,
		).Scan(&profileExists)

		if err != nil {
			return errors.DatabaseError("failed to check profile existence")
		}

		if profileExists {
			// Update existing profile
			_, err = database.Exec(
				`UPDATE profiles SET phone = COALESCE($1, phone),
				faculty_id = COALESCE($2, faculty_id),
				department_id = COALESCE($3, department_id),
				level = COALESCE($4, level),
				picture_url = COALESCE($5, picture_url),
				completed_at = now(),
				updated_at = now()
				WHERE user_id = $6`,
				req.Phone, req.FacultyID, req.DepartmentID, req.Level, req.PictureURL, userID,
			)

			if err != nil {
				return errors.DatabaseError("failed to update profile")
			}
		} else {
			// Create new profile
			_, err = database.Exec(
				`INSERT INTO profiles (user_id, phone, faculty_id, department_id, level, picture_url, completed_at)
				VALUES ($1, $2, $3, $4, $5, $6, now())`,
				userID, req.Phone, req.FacultyID, req.DepartmentID, req.Level, req.PictureURL,
			)

			if err != nil {
				return errors.DatabaseError("failed to create profile")
			}
		}

		// Fetch and return updated user with profile
		user := &models.User{}
		err = database.QueryRow(
			`SELECT id, role, first_name, last_name, other_names, email, matric_no, is_active, created_at, updated_at
			FROM users WHERE id = $1`,
			userID,
		).Scan(
			&user.ID, &user.Role, &user.FirstName, &user.LastName, &user.OtherNames,
			&user.Email, &user.MatricNo, &user.IsActive,
			&user.CreatedAt, &user.UpdatedAt,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch user")
		}

		profile := &models.Profile{}
		err = database.QueryRow(
			`SELECT user_id, phone, faculty_id, department_id, level, picture_url, completed_at, created_at, updated_at
			FROM profiles WHERE user_id = $1`,
			userID,
		).Scan(
			&profile.UserID, &profile.Phone, &profile.FacultyID, &profile.DepartmentID,
			&profile.Level, &profile.PictureURL, &profile.CompletedAt,
			&profile.CreatedAt, &profile.UpdatedAt,
		)

		userResp := toUserResponse(user)

		if err == nil {
			userResp.Profile = profile
		}

		return c.JSON(userResp)
	}
}
