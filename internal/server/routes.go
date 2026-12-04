package server

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/icekidtech/attendee/internal/attendance"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/classes"
	"github.com/icekidtech/attendee/internal/config"
	"github.com/icekidtech/attendee/internal/courses"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/email"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/ledger"
	applogger "github.com/icekidtech/attendee/internal/logger"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/orgs"
	"github.com/icekidtech/attendee/internal/rbac"
	"github.com/icekidtech/attendee/internal/reports"
	"github.com/icekidtech/attendee/internal/users"
)

type Services struct {
	Ledger     *ledger.Service
	Auth       *auth.Service
	Users      *users.Service
	Orgs       *orgs.Service
	Courses    *courses.Service
	Classes    *classes.Service
	Attendance *attendance.Service
	Reports    *reports.Service
}

func SetupRoutes(
	app *fiber.App,
	database *db.DB,
	tokenManager *auth.TokenManager,
	rbacManager *rbac.RBAC,
	emailSender *email.EmailSender,
	cfg *config.Config,
) *Services {
	if cfg == nil {
		cfg = config.Load()
	}

	metrics := NewMetrics()

	// Core middleware
	app.Use(recover.New())
	app.Use(applogger.RequestIDMiddleware())
	app.Use(metrics.Middleware())
	app.Use(applogger.HTTPMiddleware())
	app.Use(rbac.Middleware(rbacManager))
	app.Use(cors.New(cors.Config{
		AllowOrigins: "*",
		AllowMethods: "GET,POST,PUT,DELETE,OPTIONS",
		AllowHeaders: "Content-Type,Authorization,Idempotency-Key",
	}))

	// Health, readiness, metrics
	app.Get("/health", healthHandler)
	app.Get("/ready", readyHandler(database))
	app.Get("/metrics", metrics.Handler())

	// Services
	picStorage := users.NewPictureStorage(cfg.UploadDir, cfg.SigningSecret)
	ledgerSvc := ledger.NewService(database)
	authSvc := auth.NewService(database, tokenManager, emailSender, cfg)
	usersSvc := users.NewService(database, ledgerSvc, authSvc, picStorage)
	orgsSvc := orgs.NewService(database, ledgerSvc)
	coursesSvc := courses.NewService(database, ledgerSvc)
	classesSvc := classes.NewService(database, ledgerSvc)
	attendanceSvc := attendance.NewService(database, ledgerSvc, picStorage, cfg.SigningSecret, cfg.ReconnectGraceMins)
	reportsSvc := reports.NewService(database)

	// Handlers
	authHandler := auth.NewHandler(authSvc, tokenManager)
	usersHandler := users.NewHandler(usersSvc, picStorage)
	orgsHandler := orgs.NewHandler(orgsSvc)
	coursesHandler := courses.NewHandler(coursesSvc)
	classesHandler := classes.NewHandler(classesSvc)
	attendanceHandler := attendance.NewHandler(attendanceSvc, metrics.RecordCheckIn)
	ledgerHandler := ledger.NewHandler(ledgerSvc)
	reportsHandler := reports.NewHandler(reportsSvc)

	var authLimiter, checkInLimiter fiber.Handler
	if cfg.RateLimitEnabled {
		authLimiter = limiter.New(limiter.Config{
			Max:        30,
			Expiration: 1 * time.Minute,
			LimitReached: func(c *fiber.Ctx) error {
				return errors.TooManyRequests("too many authentication requests; please retry shortly")
			},
		})
		checkInLimiter = limiter.New(limiter.Config{
			Max:        20,
			Expiration: 1 * time.Minute,
			KeyGenerator: func(c *fiber.Ctx) string {
				uid := auth.GetUserIDFromContext(c)
				if uid != "" {
					return "checkin:" + uid + ":" + c.Params("id")
				}
				return "checkin:" + c.IP()
			},
			LimitReached: func(c *fiber.Ctx) error {
				return errors.TooManyRequests("too many check-in attempts; please retry shortly")
			},
		})
	}

	api := app.Group("/api/v1")

	// Public routes
	authHandler.RegisterPublicRoutes(api, authLimiter)
	usersHandler.RegisterPublicRoutes(api)

	// Protected routes
	protected := api.Group("")
	protected.Use(auth.AuthMiddleware(tokenManager))

	// Invites (Super Admin & HOD)
	protected.Post("/invites", rbac.RequireAnyPermission(models.PermissionInviteHOD, models.PermissionInviteLecturer), authHandler.HandleCreateInvite)
	protected.Get("/invites", rbac.RequireAnyPermission(models.PermissionInviteHOD, models.PermissionInviteLecturer), authHandler.HandleListInvites)

	// Domain routes (register orgs before attendance so /sessions/active precedes /sessions/:id)
	usersHandler.RegisterProtectedRoutes(protected)
	orgsHandler.RegisterRoutes(protected)
	coursesHandler.RegisterRoutes(protected)
	classesHandler.RegisterRoutes(protected)
	attendanceHandler.RegisterRoutes(protected, checkInLimiter)
	ledgerHandler.RegisterRoutes(protected)
	reportsHandler.RegisterRoutes(protected)

	return &Services{
		Ledger:     ledgerSvc,
		Auth:       authSvc,
		Users:      usersSvc,
		Orgs:       orgsSvc,
		Courses:    coursesSvc,
		Classes:    classesSvc,
		Attendance: attendanceSvc,
		Reports:    reportsSvc,
	}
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
