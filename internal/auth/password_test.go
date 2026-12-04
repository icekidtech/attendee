package auth

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHashPassword(t *testing.T) {
	password := "TestPassword123!"

	hash := HashPassword(password)

	if hash == "" {
		t.Fatal("expected hash to be non-empty")
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$") {
		t.Errorf("expected PHC argon2id prefix, got %q", hash)
	}
	if !utf8.ValidString(hash) {
		t.Error("expected hash to be valid UTF-8 for PostgreSQL TEXT storage")
	}
}

func TestVerifyPasswordCorrect(t *testing.T) {
	password := "TestPassword123!"
	hash := HashPassword(password)

	if !VerifyPassword(hash, password) {
		t.Error("expected password verification to succeed with correct password")
	}
}

func TestVerifyPasswordIncorrect(t *testing.T) {
	password := "TestPassword123!"
	wrongPassword := "WrongPassword123!"
	hash := HashPassword(password)

	if VerifyPassword(hash, wrongPassword) {
		t.Error("expected password verification to fail with wrong password")
	}
}

func TestVerifyPasswordEmpty(t *testing.T) {
	password := "TestPassword123!"
	hash := HashPassword(password)

	if VerifyPassword(hash, "") {
		t.Error("expected password verification to fail with empty password")
	}
}

func TestHashesDifferent(t *testing.T) {
	password := "TestPassword123!"

	hash1 := HashPassword(password)
	hash2 := HashPassword(password)

	if hash1 == hash2 {
		t.Error("expected different hashes for same password (different salts)")
	}
	if !VerifyPassword(hash1, password) {
		t.Error("first hash should verify with correct password")
	}
	if !VerifyPassword(hash2, password) {
		t.Error("second hash should verify with correct password")
	}
}
