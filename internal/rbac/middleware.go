package rbac

import (
	"github.com/gofiber/fiber/v2"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/errors"
)

const (
	ContextRBAC = "rbac"
)

// Middleware initializes RBAC context
func Middleware(rbac *RBAC) fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Locals(ContextRBAC, rbac)
		return c.Next()
	}
}

// RequirePermission checks if user has a specific permission
func RequirePermission(permissionName string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// Get RBAC instance
		rbac, ok := c.Locals(ContextRBAC).(*RBAC)
		if !ok {
			return errors.InternalError("RBAC not initialized")
		}

		// Get user role from token
		claims := auth.GetClaimsFromContext(c)
		if claims == nil {
			return errors.Unauthorized("invalid token")
		}

		// Get role ID from role name
		role, err := rbac.GetRoleByName(claims.Role)
		if err != nil {
			return errors.InternalError("role not found")
		}

		// Check permission
		hasPermission, err := rbac.HasPermission(role.ID, permissionName)
		if err != nil {
			return errors.InternalError("failed to check permission")
		}

		if !hasPermission {
			return errors.Forbidden("insufficient permissions: " + permissionName)
		}

		return c.Next()
	}
}

// RequireAnyPermission checks if user has at least one of the permissions
func RequireAnyPermission(permissions ...string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		rbac, ok := c.Locals(ContextRBAC).(*RBAC)
		if !ok {
			return errors.InternalError("RBAC not initialized")
		}

		claims := auth.GetClaimsFromContext(c)
		if claims == nil {
			return errors.Unauthorized("invalid token")
		}

		role, err := rbac.GetRoleByName(claims.Role)
		if err != nil {
			return errors.InternalError("role not found")
		}

		for _, permission := range permissions {
			hasPermission, err := rbac.HasPermission(role.ID, permission)
			if err == nil && hasPermission {
				return c.Next()
			}
		}

		return errors.Forbidden("insufficient permissions")
	}
}

// RequireAllPermissions checks if user has all the permissions
func RequireAllPermissions(permissions ...string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		rbac, ok := c.Locals(ContextRBAC).(*RBAC)
		if !ok {
			return errors.InternalError("RBAC not initialized")
		}

		claims := auth.GetClaimsFromContext(c)
		if claims == nil {
			return errors.Unauthorized("invalid token")
		}

		role, err := rbac.GetRoleByName(claims.Role)
		if err != nil {
			return errors.InternalError("role not found")
		}

		for _, permission := range permissions {
			hasPermission, err := rbac.HasPermission(role.ID, permission)
			if err != nil || !hasPermission {
				return errors.Forbidden("insufficient permissions: " + permission)
			}
		}

		return c.Next()
	}
}

// GetRBAC retrieves RBAC from context
func GetRBAC(c *fiber.Ctx) *RBAC {
	rbac, ok := c.Locals(ContextRBAC).(*RBAC)
	if !ok {
		return nil
	}
	return rbac
}
