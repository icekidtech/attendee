package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/config"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/email"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/logger"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/rbac"
	"github.com/icekidtech/attendee/internal/server"
	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load()
	cfg := config.Load()

	isDev := cfg.Env == "development"
	if err := logger.Init(isDev); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer logger.Get().Info("Server shutdown complete")

	logger.Info("Application starting", "environment", cfg.Env, "port", cfg.Port)

	var (
		database *db.DB
		err      error
	)
	if cfg.Database.URL != "" {
		database, err = db.NewFromURL(cfg.Database.URL)
	} else {
		database, err = db.New(
			cfg.Database.Host,
			cfg.Database.Port,
			cfg.Database.User,
			cfg.Database.Password,
			cfg.Database.Name,
			cfg.Database.SSLMode,
		)
	}
	if err != nil {
		logger.Fatal("Failed to connect to database", "error", err.Error())
	}
	defer database.Close()
	logger.Info("Database connected")

	if cfg.AutoMigrate {
		if err := database.ApplyMigrations(cfg.MigrationsDir); err != nil {
			logger.Fatal("Failed to apply database migrations", "error", err.Error(), "dir", cfg.MigrationsDir)
		}
		logger.Info("Database migrations applied", "dir", cfg.MigrationsDir)
	}

	if err := rbac.InitializeRBAC(database); err != nil {
		logger.Error("Failed to initialize RBAC", "error", err.Error())
	}
	logger.Info("RBAC initialized")

	seedSuperAdminFromEnv(database)

	accessTokenTTL, err := config.ParseDuration(cfg.JWT.AccessTokenTTL)
	if err != nil {
		logger.Fatal("Invalid JWT_ACCESS_TOKEN_TTL", "error", err.Error())
	}

	refreshTokenTTL, err := config.ParseDuration(cfg.JWT.RefreshTokenTTL)
	if err != nil {
		logger.Fatal("Invalid JWT_REFRESH_TOKEN_TTL", "error", err.Error())
	}

	tokenManager := auth.NewTokenManager(cfg.JWT.Secret, accessTokenTTL, refreshTokenTTL)
	rbacManager := rbac.New(database)
	emailSender := email.New(cfg.Email.ApiKey, cfg.Email.From)

	app := fiber.New(fiber.Config{
		AppName:      "Attendance System API v1",
		ErrorHandler: errors.Handler,
	})

	services := server.SetupRoutes(app, database, tokenManager, rbacManager, emailSender, cfg)

	workerCtx, workerCancel := context.WithCancel(context.Background())
	defer workerCancel()
	services.Attendance.StartAutoCloseWorker(workerCtx, cfg.AutoCloseInterval)

	go func() {
		addr := fmt.Sprintf(":%s", cfg.Port)
		logger.Info("Starting server", "address", addr)
		if err := app.Listen(addr); err != nil {
			logger.Error("Server error", "error", err.Error())
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Shutting down server")
	workerCancel()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := app.ShutdownWithContext(ctx); err != nil {
		logger.Error("Server shutdown error", "error", err.Error())
	}
}

// seedSuperAdminFromEnv idempotently creates an initial SUPER_ADMIN when
// SEED_SUPER_ADMIN_EMAIL and SEED_SUPER_ADMIN_PASSWORD are set (useful on
// PaaS platforms like Render where first-boot interactive shells are unavailable).
func seedSuperAdminFromEnv(database *db.DB) {
	emailAddr := strings.TrimSpace(os.Getenv("SEED_SUPER_ADMIN_EMAIL"))
	password := strings.TrimSpace(os.Getenv("SEED_SUPER_ADMIN_PASSWORD"))
	if emailAddr == "" || password == "" {
		return
	}
	if len(password) < 8 {
		logger.Warn("Skipping SEED_SUPER_ADMIN bootstrap: password must be at least 8 characters")
		return
	}

	var existingID string
	if err := database.QueryRow("SELECT id FROM users WHERE role = $1 LIMIT 1", models.RoleSuperAdmin).Scan(&existingID); err == nil {
		return
	}

	firstName := strings.TrimSpace(os.Getenv("SEED_SUPER_ADMIN_FIRST_NAME"))
	if firstName == "" {
		firstName = "System"
	}
	lastName := strings.TrimSpace(os.Getenv("SEED_SUPER_ADMIN_LAST_NAME"))
	if lastName == "" {
		lastName = "Admin"
	}

	var createdID string
	err := database.QueryRow(
		`INSERT INTO users (role, first_name, last_name, email, password_hash, is_active)
		 VALUES ($1, $2, $3, $4, $5, true)
		 ON CONFLICT (email) DO NOTHING
		 RETURNING id`,
		models.RoleSuperAdmin, firstName, lastName, emailAddr, auth.HashPassword(password),
	).Scan(&createdID)
	if err != nil {
		logger.Warn("Super Admin env bootstrap did not insert", "error", err.Error())
		return
	}
	logger.Info("Bootstrapped initial Super Admin from environment", "id", createdID, "email", emailAddr)
}
