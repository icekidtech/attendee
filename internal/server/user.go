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

type UpdateProfileRequest struct {
	Email *string `json:"email" validate:"omitempty,email"`
	Phone *string `json:"phone" validate:"omitempty,max=20"`
}

func userRoutes(router fiber.Router, database *db.DB) {
	router.Get("/me", handleGetCurrentUser(database))
	router.Put("/me", handleUpdateProfile(database))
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

func handleUpdateProfile(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userID := auth.GetUserIDFromContext(c)
		if userID == "" {
			return errors.Unauthorized("invalid token")
		}

		var req UpdateProfileRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Update email if provided (check for uniqueness)
		if req.Email != nil {
			var existingEmail string
			emailErr := database.QueryRow(
				"SELECT email FROM users WHERE email = $1 AND id != $2",
				*req.Email, userID,
			).Scan(&existingEmail)

			if emailErr == nil {
				return errors.Conflict("email already in use", nil)
			} else if emailErr != sql.ErrNoRows {
				return errors.DatabaseError("failed to check email uniqueness")
			}

			_, emailErr = database.Exec(
				"UPDATE users SET email = $1, updated_at = now() WHERE id = $2",
				*req.Email, userID,
			)

			if emailErr != nil {
				return errors.DatabaseError("failed to update email")
			}
		}

		// Update phone in profile
		if req.Phone != nil {
			// Check if profile exists
			var profileExists bool
			profileErr := database.QueryRow(
				"SELECT EXISTS(SELECT 1 FROM profiles WHERE user_id = $1)",
				userID,
			).Scan(&profileExists)

			if profileErr != nil {
				return errors.DatabaseError("failed to check profile existence")
			}

			if profileExists {
				_, profileErr = database.Exec(
					"UPDATE profiles SET phone = $1, updated_at = now() WHERE user_id = $2",
					*req.Phone, userID,
				)

				if profileErr != nil {
					return errors.DatabaseError("failed to update phone")
				}
			} else {
				_, profileErr = database.Exec(
					"INSERT INTO profiles (user_id, phone) VALUES ($1, $2)",
					userID, *req.Phone,
				)

				if profileErr != nil {
					return errors.DatabaseError("failed to create profile")
				}
			}
		}

		// Fetch and return updated user with profile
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
