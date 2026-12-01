package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/config"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/email"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/logger"
	"github.com/icekidtech/attendee/internal/rbac"
	"github.com/icekidtech/attendee/internal/server"
	"github.com/joho/godotenv"
)

func main() {
	// Load .env file
	godotenv.Load()

	// Load configuration
	cfg := config.Load()

	// Initialize logger
	isDev := cfg.Env == "development"
	if err := logger.Init(isDev); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer logger.Get().Info("Server shutdown complete")

	logger.Info("Application starting", "environment", cfg.Env, "port", cfg.Port)

	// Connect to database
	database, err := db.New(
		cfg.Database.Host,
		cfg.Database.Port,
		cfg.Database.User,
		cfg.Database.Password,
		cfg.Database.Name,
		cfg.Database.SSLMode,
	)
	if err != nil {
		logger.Fatal("Failed to connect to database", "error", err.Error())
	}
	defer database.Close()
	logger.Info("Database connected")

	// Initialize RBAC with default roles and permissions
	if err := rbac.InitializeRBAC(database); err != nil {
		logger.Error("Failed to initialize RBAC", "error", err.Error())
	}
	logger.Info("RBAC initialized")

	// Parse JWT TTLs
	accessTokenTTL, err := config.ParseDuration(cfg.JWT.AccessTokenTTL)
	if err != nil {
		logger.Fatal("Invalid JWT_ACCESS_TOKEN_TTL", "error", err.Error())
	}

	refreshTokenTTL, err := config.ParseDuration(cfg.JWT.RefreshTokenTTL)
	if err != nil {
		logger.Fatal("Invalid JWT_REFRESH_TOKEN_TTL", "error", err.Error())
	}
	logger.Debug("JWT tokens configured", "access_ttl", accessTokenTTL.String(), "refresh_ttl", refreshTokenTTL.String())

	// Initialize token manager
	tokenManager := auth.NewTokenManager(cfg.JWT.Secret, accessTokenTTL, refreshTokenTTL)

	// Create RBAC manager
	rbacManager := rbac.New(database)

	// Initialize email sender
	emailSender := email.New(
		cfg.Email.Host,
		cfg.Email.Port,
		cfg.Email.Email,
		cfg.Email.Password,
		cfg.Email.From,
	)

	// Initialize server
	app := fiber.New(fiber.Config{
		AppName: "Attendance System API v1",
	})

	// Custom error handler
	app.Use(func(c *fiber.Ctx) error {
		err := c.Next()
		if err != nil {
			return errors.Handler(c, err)
		}
		return nil
	})

	// Register routes with database, token manager, RBAC, and email sender
	server.SetupRoutes(app, database, tokenManager, rbacManager, emailSender)

	// Start server in a goroutine
	go func() {
		addr := fmt.Sprintf(":%s", cfg.Port)
		logger.Info("Starting server", "address", addr)
		if err := app.Listen(addr); err != nil {
			logger.Error("Server error", "error", err.Error())
		}
	}()

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Shutting down server")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := app.ShutdownWithContext(ctx); err != nil {
		logger.Error("Server shutdown error", "error", err.Error())
	}
}
