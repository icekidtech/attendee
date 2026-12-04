package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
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

// HashPassword hashes a password using Argon2id and encodes it in valid UTF-8 PHC string format.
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

	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(hash)

	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonIterations, argonParallelism, b64Salt, b64Hash)
}

// VerifyPassword verifies a plain password against an Argon2id PHC hash (or legacy salt:hash format).
func VerifyPassword(hashedPassword, plainPassword string) bool {
	if strings.HasPrefix(hashedPassword, "$argon2id$") {
		parts := strings.Split(hashedPassword, "$")
		if len(parts) != 6 {
			return false
		}

		var version int
		if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
			return false
		}

		var memory, iterations uint32
		var parallelism uint8
		if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
			return false
		}

		salt, err := base64.RawStdEncoding.DecodeString(parts[4])
		if err != nil {
			return false
		}
		expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
		if err != nil {
			return false
		}

		computedHash := argon2.IDKey(
			[]byte(plainPassword),
			salt,
			iterations,
			memory,
			parallelism,
			uint32(len(expectedHash)),
		)

		return subtle.ConstantTimeCompare(expectedHash, computedHash) == 1
	}

	// Legacy fallback for raw salt:hash format
	parts := strings.SplitN(hashedPassword, ":", 2)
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

	return subtle.ConstantTimeCompare(hash, computedHash) == 1
}
