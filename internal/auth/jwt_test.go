package auth

import (
	"testing"
	"time"

	"github.com/icekidtech/attendee/internal/models"
)

func TestGenerateTokens(t *testing.T) {
	tm := NewTokenManager("test-secret-key", 15*time.Minute, 7*24*time.Hour)

	user := &models.User{
		ID:    "test-user-id",
		Email: "test@example.com",
		Role:  models.RoleStudent,
	}

	tokens, err := tm.GenerateTokens(user)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if tokens.AccessToken == "" {
		t.Error("expected access_token to be non-empty")
	}

	if tokens.RefreshToken == "" {
		t.Error("expected refresh_token to be non-empty")
	}

	if tokens.ExpiresIn == 0 {
		t.Error("expected expires_in to be non-zero")
	}
}

func TestVerifyAccessToken(t *testing.T) {
	tm := NewTokenManager("test-secret-key", 15*time.Minute, 7*24*time.Hour)

	user := &models.User{
		ID:    "test-user-id",
		Email: "test@example.com",
		Role:  models.RoleStudent,
	}

	tokens, _ := tm.GenerateTokens(user)

	claims, err := tm.VerifyAccessToken(tokens.AccessToken)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if claims.UserID != user.ID {
		t.Errorf("expected user_id %s, got %s", user.ID, claims.UserID)
	}

	if claims.Email != user.Email {
		t.Errorf("expected email %s, got %s", user.Email, claims.Email)
	}

	if claims.Role != user.Role {
		t.Errorf("expected role %s, got %s", user.Role, claims.Role)
	}
}

func TestVerifyAccessTokenInvalid(t *testing.T) {
	tm := NewTokenManager("test-secret-key", 15*time.Minute, 7*24*time.Hour)

	_, err := tm.VerifyAccessToken("invalid-token")
	if err == nil {
		t.Error("expected error with invalid token")
	}
}

func TestVerifyAccessTokenWrongSecret(t *testing.T) {
	tm1 := NewTokenManager("secret1", 15*time.Minute, 7*24*time.Hour)
	tm2 := NewTokenManager("secret2", 15*time.Minute, 7*24*time.Hour)

	user := &models.User{
		ID:    "test-user-id",
		Email: "test@example.com",
		Role:  models.RoleStudent,
	}

	tokens, _ := tm1.GenerateTokens(user)

	_, err := tm2.VerifyAccessToken(tokens.AccessToken)
	if err == nil {
		t.Error("expected error when verifying token with wrong secret")
	}
}

func TestVerifyRefreshToken(t *testing.T) {
	tm := NewTokenManager("test-secret-key", 15*time.Minute, 7*24*time.Hour)

	user := &models.User{
		ID:    "test-user-id",
		Email: "test@example.com",
		Role:  models.RoleStudent,
	}

	tokens, _ := tm.GenerateTokens(user)

	claims, err := tm.VerifyRefreshToken(tokens.RefreshToken)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if claims.Subject != user.ID {
		t.Errorf("expected subject %s, got %s", user.ID, claims.Subject)
	}
}

func TestVerifyRefreshTokenExpired(t *testing.T) {
	// Create token manager with very short refresh token TTL
	tm := NewTokenManager("test-secret-key", 15*time.Minute, 1*time.Millisecond)

	user := &models.User{
		ID:    "test-user-id",
		Email: "test@example.com",
		Role:  models.RoleStudent,
	}

	tokens, _ := tm.GenerateTokens(user)

	// Wait for token to expire
	time.Sleep(2 * time.Millisecond)

	_, err := tm.VerifyRefreshToken(tokens.RefreshToken)
	if err == nil {
		t.Error("expected error with expired refresh token")
	}
}

func TestAccessTokenExpired(t *testing.T) {
	// Create token manager with very short access token TTL
	tm := NewTokenManager("test-secret-key", 1*time.Millisecond, 7*24*time.Hour)

	user := &models.User{
		ID:    "test-user-id",
		Email: "test@example.com",
		Role:  models.RoleStudent,
	}

	tokens, _ := tm.GenerateTokens(user)

	// Wait for token to expire
	time.Sleep(2 * time.Millisecond)

	_, err := tm.VerifyAccessToken(tokens.AccessToken)
	if err == nil {
		t.Error("expected error with expired access token")
	}
}
