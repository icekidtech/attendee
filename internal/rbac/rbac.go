package rbac

import (
	"database/sql"
	"fmt"
	"sync"

	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/models"
)

type RBAC struct {
	database *db.DB
	mu       sync.RWMutex
	cache    map[string][]string // roleID -> permissions
}

func New(database *db.DB) *RBAC {
	return &RBAC{
		database: database,
		cache:    make(map[string][]string),
	}
}

// HasPermission checks if a role has a specific permission
func (r *RBAC) HasPermission(roleID, permissionName string) (bool, error) {
	r.mu.RLock()
	permissions, exists := r.cache[roleID]
	r.mu.RUnlock()

	if exists {
		for _, perm := range permissions {
			if perm == permissionName {
				return true, nil
			}
		}
		return false, nil
	}

	var count int
	err := r.database.QueryRow(
		`SELECT COUNT(*) FROM role_permissions rp
		JOIN permissions p ON rp.permission_id = p.id
		WHERE rp.role_id = $1 AND p.name = $2`,
		roleID, permissionName,
	).Scan(&count)

	if err != nil {
		return false, fmt.Errorf("failed to check permission: %w", err)
	}

	return count > 0, nil
}

// GetRolePermissions returns all permissions for a role
func (r *RBAC) GetRolePermissions(roleID string) ([]string, error) {
	r.mu.RLock()
	permissions, exists := r.cache[roleID]
	r.mu.RUnlock()
	if exists {
		cp := make([]string, len(permissions))
		copy(cp, permissions)
		return cp, nil
	}

	rows, err := r.database.Query(
		`SELECT p.name FROM permissions p
		JOIN role_permissions rp ON p.id = rp.permission_id
		WHERE rp.role_id = $1
		ORDER BY p.name`,
		roleID,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get permissions: %w", err)
	}
	defer rows.Close()

	var loaded []string
	for rows.Next() {
		var permName string
		if err := rows.Scan(&permName); err != nil {
			return nil, fmt.Errorf("failed to parse permission: %w", err)
		}
		loaded = append(loaded, permName)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("error reading permissions: %w", err)
	}

	r.mu.Lock()
	r.cache[roleID] = loaded
	r.mu.Unlock()

	return loaded, nil
}

// AssignPermissionToRole assigns a permission to a role
func (r *RBAC) AssignPermissionToRole(roleID, permissionID string) error {
	_, err := r.database.Exec(
		`INSERT INTO role_permissions (role_id, permission_id)
		VALUES ($1, $2)
		ON CONFLICT DO NOTHING`,
		roleID, permissionID,
	)
	if err != nil {
		return fmt.Errorf("failed to assign permission: %w", err)
	}

	r.mu.Lock()
	delete(r.cache, roleID)
	r.mu.Unlock()

	return nil
}

// RevokePermissionFromRole removes a permission from a role
func (r *RBAC) RevokePermissionFromRole(roleID, permissionID string) error {
	_, err := r.database.Exec(
		`DELETE FROM role_permissions
		WHERE role_id = $1 AND permission_id = $2`,
		roleID, permissionID,
	)
	if err != nil {
		return fmt.Errorf("failed to revoke permission: %w", err)
	}

	r.mu.Lock()
	delete(r.cache, roleID)
	r.mu.Unlock()

	return nil
}

// CreatePermission creates a new permission
func (r *RBAC) CreatePermission(name, description, category string) (*models.Permission, error) {
	permission := &models.Permission{
		Name:        name,
		Description: description,
		Category:    category,
	}

	err := r.database.QueryRow(
		`INSERT INTO permissions (name, description, category)
		VALUES ($1, $2, $3)
		RETURNING id, created_at`,
		name, description, category,
	).Scan(&permission.ID, &permission.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("failed to create permission: %w", err)
	}

	return permission, nil
}

// GetPermissionByName retrieves a permission by name
func (r *RBAC) GetPermissionByName(name string) (*models.Permission, error) {
	permission := &models.Permission{}

	err := r.database.QueryRow(
		`SELECT id, name, description, category, created_at
		FROM permissions
		WHERE name = $1`,
		name,
	).Scan(&permission.ID, &permission.Name, &permission.Description, &permission.Category, &permission.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("permission not found")
	} else if err != nil {
		return nil, fmt.Errorf("failed to get permission: %w", err)
	}

	return permission, nil
}

// GetOrCreateRole gets or creates a role
func (r *RBAC) GetOrCreateRole(name models.UserRole, description string) (*models.Role, error) {
	role := &models.Role{}

	err := r.database.QueryRow(
		`SELECT id, name, description, created_at
		FROM roles
		WHERE name = $1`,
		name,
	).Scan(&role.ID, &role.Name, &role.Description, &role.CreatedAt)

	if err == nil {
		return role, nil
	} else if err != sql.ErrNoRows {
		return nil, fmt.Errorf("failed to get role: %w", err)
	}

	err = r.database.QueryRow(
		`INSERT INTO roles (name, description)
		VALUES ($1, $2)
		RETURNING id, name, description, created_at`,
		name, description,
	).Scan(&role.ID, &role.Name, &role.Description, &role.CreatedAt)

	if err != nil {
		return nil, fmt.Errorf("failed to create role: %w", err)
	}

	return role, nil
}

// GetRoleByName retrieves a role by name
func (r *RBAC) GetRoleByName(name models.UserRole) (*models.Role, error) {
	role := &models.Role{}

	err := r.database.QueryRow(
		`SELECT id, name, description, created_at
		FROM roles
		WHERE name = $1`,
		name,
	).Scan(&role.ID, &role.Name, &role.Description, &role.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("role not found")
	} else if err != nil {
		return nil, fmt.Errorf("failed to get role: %w", err)
	}

	return role, nil
}

// ClearCache clears the permission cache
func (r *RBAC) ClearCache() {
	r.mu.Lock()
	r.cache = make(map[string][]string)
	r.mu.Unlock()
}
