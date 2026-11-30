package auth

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
)

const (
	ContextUser   = "user"
	ContextClaims = "claims"
	AuthHeaderKey = "Authorization"
	BearerScheme  = "Bearer"
)

func AuthMiddleware(tm *TokenManager) fiber.Handler {
	return func(c *fiber.Ctx) error {
		authHeader := c.Get(AuthHeaderKey)
		if authHeader == "" {
			return errors.Unauthorized("missing authorization header")
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || parts[0] != BearerScheme {
			return errors.Unauthorized("invalid authorization header format")
		}

		tokenString := parts[1]

		claims, err := tm.VerifyAccessToken(tokenString)
		if err != nil {
			return errors.Unauthorized("invalid or expired token")
		}

		c.Locals(ContextClaims, claims)
		return c.Next()
	}
}

func RequireRole(allowedRoles ...models.UserRole) fiber.Handler {
	return func(c *fiber.Ctx) error {
		claims := c.Locals(ContextClaims).(*Claims)

		for _, role := range allowedRoles {
			if claims.Role == role {
				return c.Next()
			}
		}

		return errors.Forbidden("insufficient permissions for this action")
	}
}

func GetClaimsFromContext(c *fiber.Ctx) *Claims {
	claims, ok := c.Locals(ContextClaims).(*Claims)
	if !ok {
		return nil
	}
	return claims
}

func GetUserIDFromContext(c *fiber.Ctx) string {
	claims := GetClaimsFromContext(c)
	if claims == nil {
		return ""
	}
	return claims.UserID
}

func GetRoleFromContext(c *fiber.Ctx) models.UserRole {
	claims := GetClaimsFromContext(c)
	if claims == nil {
		return ""
	}
	return claims.Role
}
