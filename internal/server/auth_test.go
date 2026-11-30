package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/db"
)

func setupTestApp(database *db.DB) *fiber.App {
	app := fiber.New()
	tokenManager := auth.NewTokenManager("test-secret-key", 15*time.Minute, 7*24*time.Hour)

	app.Use(func(c *fiber.Ctx) error {
		err := c.Next()
		if err != nil {
			// Simple error handler for tests
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		return nil
	})

	api := app.Group("/api/v1")
	authRoutes(api, database, tokenManager)

	protected := api.Group("")
	protected.Use(auth.AuthMiddleware(tokenManager))
	userRoutes(protected, database)

	return app
}

func TestSignupSuccess(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()

	app := setupTestApp(database)

	req := SignupRequest{
		FirstName: "John",
		LastName:  "Doe",
		Email:     "john@example.com",
		Password:  "SecurePass123",
		MatricNo:  nil,
	}

	body, _ := json.Marshal(req)
	request := httptest.NewRequest("POST", "/api/v1/auth/signup", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")

	resp, _ := app.Test(request)

	if resp.StatusCode != fiber.StatusCreated {
		t.Errorf("expected status 201, got %d", resp.StatusCode)
	}

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)

	if _, ok := result["user"]; !ok {
		t.Error("expected user in response")
	}

	if _, ok := result["tokens"]; !ok {
		t.Error("expected tokens in response")
	}
}

func TestSignupEmailAlreadyExists(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()

	app := setupTestApp(database)

	req := SignupRequest{
		FirstName: "John",
		LastName:  "Doe",
		Email:     "john@example.com",
		Password:  "SecurePass123",
	}

	body, _ := json.Marshal(req)

	// First signup
	request1 := httptest.NewRequest("POST", "/api/v1/auth/signup", bytes.NewReader(body))
	request1.Header.Set("Content-Type", "application/json")
	resp1, _ := app.Test(request1)

	if resp1.StatusCode != fiber.StatusCreated {
		t.Fatalf("first signup failed with status %d", resp1.StatusCode)
	}

	// Second signup with same email
	request2 := httptest.NewRequest("POST", "/api/v1/auth/signup", bytes.NewReader(body))
	request2.Header.Set("Content-Type", "application/json")
	resp2, _ := app.Test(request2)

	if resp2.StatusCode != fiber.StatusConflict {
		t.Errorf("expected status 409, got %d", resp2.StatusCode)
	}
}

func TestSignupValidationErrors(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()

	app := setupTestApp(database)

	testCases := []struct {
		name     string
		req      SignupRequest
		wantCode int
	}{
		{
			name:     "missing first name",
			req:      SignupRequest{FirstName: "", LastName: "Doe", Email: "john@example.com", Password: "SecurePass123"},
			wantCode: fiber.StatusBadRequest,
		},
		{
			name:     "missing last name",
			req:      SignupRequest{FirstName: "John", LastName: "", Email: "john@example.com", Password: "SecurePass123"},
			wantCode: fiber.StatusBadRequest,
		},
		{
			name:     "invalid email",
			req:      SignupRequest{FirstName: "John", LastName: "Doe", Email: "invalid-email", Password: "SecurePass123"},
			wantCode: fiber.StatusBadRequest,
		},
		{
			name:     "password too short",
			req:      SignupRequest{FirstName: "John", LastName: "Doe", Email: "john@example.com", Password: "short"},
			wantCode: fiber.StatusBadRequest,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(tc.req)
			request := httptest.NewRequest("POST", "/api/v1/auth/signup", bytes.NewReader(body))
			request.Header.Set("Content-Type", "application/json")

			resp, _ := app.Test(request)

			if resp.StatusCode != tc.wantCode {
				t.Errorf("expected status %d, got %d", tc.wantCode, resp.StatusCode)
			}
		})
	}
}

func TestLoginSuccess(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()

	app := setupTestApp(database)

	// First signup
	signupReq := SignupRequest{
		FirstName: "John",
		LastName:  "Doe",
		Email:     "john@example.com",
		Password:  "SecurePass123",
	}

	body, _ := json.Marshal(signupReq)
	request := httptest.NewRequest("POST", "/api/v1/auth/signup", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	app.Test(request)

	// Now login
	loginReq := LoginRequest{
		Email:    "john@example.com",
		Password: "SecurePass123",
	}

	body, _ = json.Marshal(loginReq)
	request = httptest.NewRequest("POST", "/api/v1/auth/login", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")

	resp, _ := app.Test(request)

	if resp.StatusCode != fiber.StatusOK {
		t.Errorf("expected status 200, got %d", resp.StatusCode)
	}

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)

	if _, ok := result["tokens"]; !ok {
		t.Error("expected tokens in response")
	}
}

func TestLoginInvalidPassword(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()

	app := setupTestApp(database)

	// Signup
	signupReq := SignupRequest{
		FirstName: "John",
		LastName:  "Doe",
		Email:     "john@example.com",
		Password:  "SecurePass123",
	}

	body, _ := json.Marshal(signupReq)
	request := httptest.NewRequest("POST", "/api/v1/auth/signup", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	app.Test(request)

	// Login with wrong password
	loginReq := LoginRequest{
		Email:    "john@example.com",
		Password: "WrongPassword",
	}

	body, _ = json.Marshal(loginReq)
	request = httptest.NewRequest("POST", "/api/v1/auth/login", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")

	resp, _ := app.Test(request)

	if resp.StatusCode != fiber.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", resp.StatusCode)
	}
}

func TestLoginUserNotFound(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()

	app := setupTestApp(database)

	loginReq := LoginRequest{
		Email:    "nonexistent@example.com",
		Password: "SecurePass123",
	}

	body, _ := json.Marshal(loginReq)
	request := httptest.NewRequest("POST", "/api/v1/auth/login", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")

	resp, _ := app.Test(request)

	if resp.StatusCode != fiber.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", resp.StatusCode)
	}
}

func setupTestDB(t *testing.T) (*db.DB, func()) {
	// Use in-memory SQLite or test database
	// For now, we'll skip database tests
	return nil, func() {}
}
