package server

import (
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/email"
	applogger "github.com/icekidtech/attendee/internal/logger"
	"github.com/icekidtech/attendee/internal/rbac"
)

func SetupRoutes(app *fiber.App, database *db.DB, tokenManager *auth.TokenManager, rbacManager *rbac.RBAC, emailSender *email.EmailSender) {
	// Middleware
	app.Use(recover.New())
	app.Use(applogger.RequestIDMiddleware())
	app.Use(applogger.HTTPMiddleware())
	app.Use(rbac.Middleware(rbacManager))
	app.Use(cors.New(cors.Config{
		AllowOrigins: "*",
		AllowMethods: "GET,POST,PUT,DELETE,OPTIONS",
		AllowHeaders: "Content-Type,Authorization",
	}))

	// Health check
	app.Get("/health", healthHandler)
	app.Get("/ready", readyHandler(database))

	// API v1 routes
	api := app.Group("/api/v1")

	// Auth routes (public)
	authRoutes(api, database, tokenManager, emailSender)

	// Protected routes
	protected := api.Group("")
	protected.Use(auth.AuthMiddleware(tokenManager))

	// Admin routes (Super Admin only)
	adminRoutes(protected, database)

	// Faculty routes
	facultyRoutes(protected, database)

	// Department routes
	departmentRoutes(protected, database)

	// Course routes
	courseRoutes(protected, database)

	// Venue routes
	venueRoutes(protected, database)

	// User routes (protected)
	userRoutes(protected, database)

	// Session routes (academic sessions)
	sessionRoutes(protected, database)

	// Attendance routes (attendance sessions, check-in, ledger)
	attendanceRoutes(protected, database)

	// Reports routes
	reportsRoutes(protected, database)
}

func healthHandler(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"status": "ok",
	})
}

func readyHandler(database *db.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if err := database.Ping(); err != nil {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"status": "not_ready",
				"error":  err.Error(),
			})
		}
		return c.JSON(fiber.Map{
			"status": "ready",
		})
	}
}
