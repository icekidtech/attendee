package auth

import (
	"crypto/rand"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory      uint32 = 64 * 1024 // 64MB
	argonIterations  uint32 = 3
	argonParallelism uint8  = 2
	argonSaltLength  uint32 = 16
	argonKeyLength   uint32 = 32
)

func HashPassword(password string) string {
	salt := make([]byte, argonSaltLength)
	if _, err := rand.Read(salt); err != nil {
		panic("failed to generate random salt")
	}

	hash := argon2.IDKey(
		[]byte(password),
		salt,
		argonIterations,
		argonMemory,
		argonParallelism,
		argonKeyLength,
	)

	// Return salt+hash as a string in format: salt:hash
	return string(salt) + ":" + string(hash)
}

func VerifyPassword(hashedPassword, plainPassword string) bool {
	parts := strings.Split(hashedPassword, ":")
	if len(parts) != 2 {
		return false
	}

	salt := []byte(parts[0])
	hash := []byte(parts[1])

	computedHash := argon2.IDKey(
		[]byte(plainPassword),
		salt,
		argonIterations,
		argonMemory,
		argonParallelism,
		argonKeyLength,
	)

	return string(hash) == string(computedHash)
}
