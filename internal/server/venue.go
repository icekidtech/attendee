package server

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/rbac"
	"github.com/icekidtech/attendee/internal/validation"
)

type CreateVenueRequest struct {
	Name      string   `json:"name" validate:"required,min=2,max=200"`
	Latitude  *float64 `json:"latitude" validate:"omitempty"`
	Longitude *float64 `json:"longitude" validate:"omitempty"`
	RadiusM   *int     `json:"radius_m" validate:"omitempty,min=10,max=1000"`
}

type UpdateVenueRequest struct {
	Name      string   `json:"name" validate:"required,min=2,max=200"`
	Latitude  *float64 `json:"latitude" validate:"omitempty"`
	Longitude *float64 `json:"longitude" validate:"omitempty"`
	RadiusM   *int     `json:"radius_m" validate:"omitempty,min=10,max=1000"`
}

type VenueResponse struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
	RadiusM   int      `json:"radius_m"`
	QRSecret  string   `json:"qr_secret"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
}

func venueRoutes(router fiber.Router, database *db.DB) {
	venueGroup := router.Group("/venues")

	// Public read endpoints
	venueGroup.Get("", handleListVenues(database))
	venueGroup.Get("/:id", handleGetVenue(database))

	// Protected write endpoints
	venueGroup.Post("", rbac.RequirePermission(models.PermissionCreateVenue), handleCreateVenue(database))
	venueGroup.Put("/:id", rbac.RequirePermission(models.PermissionUpdateVenue), handleUpdateVenue(database))
	venueGroup.Delete("/:id", rbac.RequirePermission(models.PermissionDeleteVenue), handleDeleteVenue(database))
}

func handleListVenues(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		rows, err := database.Query(
			`SELECT id, name, lat, lng, radius_m, qr_secret, created_at, updated_at
			 FROM venues
			 ORDER BY name ASC`,
		)

		if err != nil {
			return errors.DatabaseError("failed to fetch venues")
		}
		defer rows.Close()

		var venues []VenueResponse

		for rows.Next() {
			var venue VenueResponse
			err := rows.Scan(&venue.ID, &venue.Name, &venue.Latitude, &venue.Longitude, &venue.RadiusM, &venue.QRSecret, &venue.CreatedAt, &venue.UpdatedAt)
			if err != nil {
				return errors.DatabaseError("failed to parse venue data")
			}
			venues = append(venues, venue)
		}

		if err = rows.Err(); err != nil {
			return errors.DatabaseError("error reading venue data")
		}

		return c.JSON(fiber.Map{
			"data":  venues,
			"count": len(venues),
		})
	}
}

func handleGetVenue(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		venueID := c.Params("id")

		var venue VenueResponse
		err := database.QueryRow(
			`SELECT id, name, lat, lng, radius_m, qr_secret, created_at, updated_at
			 FROM venues
			 WHERE id = $1`,
			venueID,
		).Scan(&venue.ID, &venue.Name, &venue.Latitude, &venue.Longitude, &venue.RadiusM, &venue.QRSecret, &venue.CreatedAt, &venue.UpdatedAt)

		if err == sql.ErrNoRows {
			return errors.NotFound("venue not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch venue")
		}

		return c.JSON(venue)
	}
}

func handleCreateVenue(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req CreateVenueRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if venue name already exists
		var existingID string
		err := database.QueryRow(
			"SELECT id FROM venues WHERE name = $1",
			req.Name,
		).Scan(&existingID)

		if err == nil {
			return errors.Conflict("venue name already exists", nil)
		} else if err != sql.ErrNoRows {
			return errors.DatabaseError("failed to check venue existence")
		}

		// Set default radius if not provided
		radiusM := 50
		if req.RadiusM != nil {
			radiusM = *req.RadiusM
		}

		// Generate QR secret
		qrSecret := generateQRSecret()

		// Create venue
		var venue VenueResponse
		err = database.QueryRow(
			`INSERT INTO venues (name, lat, lng, radius_m, qr_secret)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, name, lat, lng, radius_m, qr_secret, created_at, updated_at`,
			req.Name, req.Latitude, req.Longitude, radiusM, qrSecret,
		).Scan(&venue.ID, &venue.Name, &venue.Latitude, &venue.Longitude, &venue.RadiusM, &venue.QRSecret, &venue.CreatedAt, &venue.UpdatedAt)

		if err != nil {
			return errors.DatabaseError("failed to create venue")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "CREATE", "venue", venue.ID, req.Name, "Venue created",
		)

		return c.Status(fiber.StatusCreated).JSON(venue)
	}
}

func handleUpdateVenue(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		venueID := c.Params("id")

		var req UpdateVenueRequest

		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}

		// Validate request
		validationErrors, _ := validation.ValidateStruct(req)
		if len(validationErrors) > 0 {
			return errors.ValidationError("validation failed", validationErrors)
		}

		// Check if venue exists
		var currentName string
		err := database.QueryRow(
			"SELECT name FROM venues WHERE id = $1",
			venueID,
		).Scan(&currentName)

		if err == sql.ErrNoRows {
			return errors.NotFound("venue not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch venue")
		}

		// Check if new name already exists (excluding current venue)
		if req.Name != currentName {
			var existingID string
			err := database.QueryRow(
				"SELECT id FROM venues WHERE name = $1 AND id != $2",
				req.Name, venueID,
			).Scan(&existingID)

			if err == nil {
				return errors.Conflict("venue name already exists", nil)
			} else if err != sql.ErrNoRows {
				return errors.DatabaseError("failed to check venue existence")
			}
		}

		// Set default radius if not provided
		radiusM := 50
		if req.RadiusM != nil {
			radiusM = *req.RadiusM
		}

		// Update venue
		result, err := database.Exec(
			`UPDATE venues SET name = $1, lat = $2, lng = $3, radius_m = $4, updated_at = now()
			WHERE id = $5`,
			req.Name, req.Latitude, req.Longitude, radiusM, venueID,
		)

		if err != nil {
			return errors.DatabaseError("failed to update venue")
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected == 0 {
			return errors.NotFound("venue not found")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, after, reason)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			actorID, "UPDATE", "venue", venueID, currentName, req.Name, "Venue updated",
		)

		// Return updated venue
		var venue VenueResponse
		_ = database.QueryRow(
			`SELECT id, name, lat, lng, radius_m, qr_secret, created_at, updated_at
			 FROM venues
			 WHERE id = $1`,
			venueID,
		).Scan(&venue.ID, &venue.Name, &venue.Latitude, &venue.Longitude, &venue.RadiusM, &venue.QRSecret, &venue.CreatedAt, &venue.UpdatedAt)

		return c.JSON(venue)
	}
}

func handleDeleteVenue(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		venueID := c.Params("id")

		// Check if venue exists
		var venueName string
		err := database.QueryRow(
			"SELECT name FROM venues WHERE id = $1",
			venueID,
		).Scan(&venueName)

		if err == sql.ErrNoRows {
			return errors.NotFound("venue not found")
		} else if err != nil {
			return errors.DatabaseError("failed to fetch venue")
		}

		// Check if venue has classes
		var classCount int
		err = database.QueryRow(
			"SELECT COUNT(*) FROM classes WHERE venue_id = $1",
			venueID,
		).Scan(&classCount)

		if err == nil && classCount > 0 {
			return errors.Conflict("cannot delete venue with existing classes", fiber.Map{
				"class_count": classCount,
			})
		}

		// Delete venue
		result, err := database.Exec(
			"DELETE FROM venues WHERE id = $1",
			venueID,
		)

		if err != nil {
			return errors.DatabaseError("failed to delete venue")
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected == 0 {
			return errors.NotFound("venue not found")
		}

		// Log activity
		actorID := getActorIDFromContext(c)
		_, _ = database.Exec(
			`INSERT INTO activity_ledger (actor_id, action, entity, entity_id, before, reason)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			actorID, "DELETE", "venue", venueID, venueName, "Venue deleted",
		)

		return c.JSON(fiber.Map{
			"message": "venue deleted successfully",
		})
	}
}

// generateQRSecret generates a random secret for QR code validation
func generateQRSecret() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}
