package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/config"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/server"
	"github.com/joho/godotenv"
)

func main() {
	// Load .env file
	godotenv.Load()

	// Load configuration
	cfg := config.Load()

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
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer database.Close()

	// Parse JWT TTLs
	accessTokenTTL, err := config.ParseDuration(cfg.JWT.AccessTokenTTL)
	if err != nil {
		log.Fatalf("Invalid JWT_ACCESS_TOKEN_TTL: %v", err)
	}

	refreshTokenTTL, err := config.ParseDuration(cfg.JWT.RefreshTokenTTL)
	if err != nil {
		log.Fatalf("Invalid JWT_REFRESH_TOKEN_TTL: %v", err)
	}

	// Initialize token manager
	tokenManager := auth.NewTokenManager(cfg.JWT.Secret, accessTokenTTL, refreshTokenTTL)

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

	// Register routes with database and token manager
	server.SetupRoutes(app, database, tokenManager)

	// Start server in a goroutine
	go func() {
		addr := fmt.Sprintf(":%s", cfg.Port)
		log.Printf("Starting server on http://localhost%s", addr)
		if err := app.Listen(addr); err != nil {
			log.Printf("Server error: %v", err)
		}
	}()

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := app.ShutdownWithContext(ctx); err != nil {
		log.Printf("Server forced to shutdown: %v", err)
	}
	log.Println("Server exited")
}
