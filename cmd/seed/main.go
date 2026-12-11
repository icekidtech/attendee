package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"syscall"

	"github.com/joho/godotenv"
	"golang.org/x/term"

	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/logger"
	"github.com/icekidtech/attendee/internal/models"
)

func main() {
	// Load .env
	godotenv.Load()

	// Initialize logger
	if err := logger.Init(true); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}

	// Connect to database (supports DATABASE_URL or DB_* env vars)
	var (
		database *db.DB
		err      error
	)
	if dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL")); dbURL != "" {
		database, err = db.NewFromURL(dbURL)
	} else {
		database, err = db.New(
			os.Getenv("DB_HOST"),
			os.Getenv("DB_PORT"),
			os.Getenv("DB_USER"),
			os.Getenv("DB_PASSWORD"),
			os.Getenv("DB_NAME"),
			os.Getenv("DB_SSLMODE"),
		)
	}
	if err != nil {
		logger.Fatal("Failed to connect to database", "error", err.Error())
	}
	defer database.Close()

	logger.Info("Database connected")

	// Check if Super Admin already exists
	var existingID string
	err = database.QueryRow(
		"SELECT id FROM users WHERE role = $1 LIMIT 1",
		models.RoleSuperAdmin,
	).Scan(&existingID)

	if err == nil {
		logger.Warn("Super Admin already exists", "id", existingID)
		fmt.Println("Super Admin account already exists.")
		os.Exit(0)
	}

	// Prompt for Super Admin details
	reader := bufio.NewReader(os.Stdin)

	fmt.Println("\n=== Create Super Admin Account ===")

	// First Name
	fmt.Print("First Name: ")
	firstName, _ := reader.ReadString('\n')
	firstName = strings.TrimSpace(firstName)

	if firstName == "" {
		logger.Error("First name is required")
		fmt.Println("Error: First name is required")
		os.Exit(1)
	}

	// Last Name
	fmt.Print("Last Name: ")
	lastName, _ := reader.ReadString('\n')
	lastName = strings.TrimSpace(lastName)

	if lastName == "" {
		logger.Error("Last name is required")
		fmt.Println("Error: Last name is required")
		os.Exit(1)
	}

	// Email
	fmt.Print("Email: ")
	email, _ := reader.ReadString('\n')
	email = strings.TrimSpace(email)

	if email == "" {
		logger.Error("Email is required")
		fmt.Println("Error: Email is required")
		os.Exit(1)
	}

	// Check if email already exists
	var existingEmail string
	err = database.QueryRow(
		"SELECT id FROM users WHERE email = $1 LIMIT 1",
		email,
	).Scan(&existingEmail)

	if err == nil {
		logger.Error("Email already registered", "email", email)
		fmt.Printf("Error: Email %s is already registered\n", email)
		os.Exit(1)
	}

	// Password
	fmt.Print("Password (min 8 chars): ")
	passwordBytes, err := term.ReadPassword(int(syscall.Stdin))
	if err != nil {
		logger.Error("Failed to read password", "error", err.Error())
		fmt.Println("\nError: Failed to read password")
		os.Exit(1)
	}
	fmt.Println()

	password := strings.TrimSpace(string(passwordBytes))

	if len(password) < 8 {
		logger.Error("Password too short", "length", len(password))
		fmt.Println("Error: Password must be at least 8 characters")
		os.Exit(1)
	}

	// Confirm Password
	fmt.Print("Confirm Password: ")
	confirmBytes, err := term.ReadPassword(int(syscall.Stdin))
	if err != nil {
		logger.Error("Failed to read password confirmation", "error", err.Error())
		fmt.Println("\nError: Failed to read password")
		os.Exit(1)
	}
	fmt.Println()

	confirm := strings.TrimSpace(string(confirmBytes))

	if password != confirm {
		logger.Error("Passwords do not match")
		fmt.Println("Error: Passwords do not match")
		os.Exit(1)
	}

	// Hash password
	passwordHash := auth.HashPassword(password)

	// Create Super Admin
	superAdmin := &models.User{
		FirstName:    firstName,
		LastName:     lastName,
		Email:        email,
		PasswordHash: passwordHash,
		Role:         models.RoleSuperAdmin,
		IsActive:     true,
	}

	err = database.QueryRow(
		`INSERT INTO users (role, first_name, last_name, email, password_hash, is_active)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at`,
		superAdmin.Role, superAdmin.FirstName, superAdmin.LastName,
		superAdmin.Email, superAdmin.PasswordHash, superAdmin.IsActive,
	).Scan(&superAdmin.ID, &superAdmin.CreatedAt, &superAdmin.UpdatedAt)

	if err != nil {
		logger.Error("Failed to create super admin", "error", err.Error())
		fmt.Println("Error: Failed to create Super Admin account")
		os.Exit(1)
	}

	logger.Info("Super Admin created successfully", "id", superAdmin.ID, "email", superAdmin.Email)

	fmt.Printf("\n✅ Super Admin created successfully!\n")
	fmt.Printf("ID: %s\n", superAdmin.ID)
	fmt.Printf("Email: %s\n", superAdmin.Email)
	fmt.Printf("Name: %s %s\n", superAdmin.FirstName, superAdmin.LastName)
	fmt.Printf("\nYou can now log in with these credentials.\n")
}
