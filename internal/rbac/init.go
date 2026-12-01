package rbac

import (
	"fmt"

	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/models"
)

// InitializeRBAC creates default roles and assigns permissions
func InitializeRBAC(database *db.DB) error {
	rbac := New(database)

	// Create roles
	superAdminRole, err := rbac.GetOrCreateRole(models.RoleSuperAdmin, "Super Administrator - Full access to the system")
	if err != nil {
		return fmt.Errorf("failed to create super admin role: %w", err)
	}

	adminRole, err := rbac.GetOrCreateRole(models.RoleAdmin, "Administrator - Manage departments, courses, and lecturers")
	if err != nil {
		return fmt.Errorf("failed to create admin role: %w", err)
	}

	studentRole, err := rbac.GetOrCreateRole(models.RoleStudent, "Student - Can check in and view own attendance")
	if err != nil {
		return fmt.Errorf("failed to create student role: %w", err)
	}

	// Define all permissions
	allPermissions := []struct {
		name        string
		description string
		category    string
	}{
		// Faculty permissions
		{models.PermissionCreateFaculty, "Create new faculty", string(models.CategoryFaculty)},
		{models.PermissionReadFaculty, "View faculties", string(models.CategoryFaculty)},
		{models.PermissionUpdateFaculty, "Update faculty details", string(models.CategoryFaculty)},
		{models.PermissionDeleteFaculty, "Delete faculty", string(models.CategoryFaculty)},

		// Department permissions
		{models.PermissionCreateDepartment, "Create new department", string(models.CategoryDepartment)},
		{models.PermissionReadDepartment, "View departments", string(models.CategoryDepartment)},
		{models.PermissionUpdateDepartment, "Update department details", string(models.CategoryDepartment)},
		{models.PermissionDeleteDepartment, "Delete department", string(models.CategoryDepartment)},

		// Course permissions
		{models.PermissionCreateCourse, "Create new course", string(models.CategoryCourse)},
		{models.PermissionReadCourse, "View courses", string(models.CategoryCourse)},
		{models.PermissionUpdateCourse, "Update course details", string(models.CategoryCourse)},
		{models.PermissionDeleteCourse, "Delete course", string(models.CategoryCourse)},

		// Venue permissions
		{models.PermissionCreateVenue, "Create new venue", string(models.CategoryVenue)},
		{models.PermissionReadVenue, "View venues", string(models.CategoryVenue)},
		{models.PermissionUpdateVenue, "Update venue details", string(models.CategoryVenue)},
		{models.PermissionDeleteVenue, "Delete venue", string(models.CategoryVenue)},

		// Class permissions
		{models.PermissionCreateClass, "Create new class", string(models.CategoryClass)},
		{models.PermissionReadClass, "View classes", string(models.CategoryClass)},
		{models.PermissionUpdateClass, "Update class details", string(models.CategoryClass)},
		{models.PermissionDeleteClass, "Delete class", string(models.CategoryClass)},

		// Attendance permissions
		{models.PermissionCreateAttendanceSession, "Create attendance session", string(models.CategoryAttendance)},
		{models.PermissionReadAttendanceSession, "View attendance sessions", string(models.CategoryAttendance)},
		{models.PermissionCheckIn, "Check in to attendance session", string(models.CategoryAttendance)},
		{models.PermissionManualMark, "Manually mark attendance", string(models.CategoryAttendance)},
		{models.PermissionCorrectAttendance, "Correct attendance records", string(models.CategoryAttendance)},

		// User management permissions
		{models.PermissionCreateAdmin, "Create admin accounts", string(models.CategoryUser)},
		{models.PermissionReadAdmin, "View admin accounts", string(models.CategoryUser)},
		{models.PermissionUpdateAdmin, "Update admin accounts", string(models.CategoryUser)},
		{models.PermissionDeleteAdmin, "Delete admin accounts", string(models.CategoryUser)},

		// Enrolment permissions
		{models.PermissionEnrolStudent, "Enrol students in classes", string(models.CategoryEnrolment)},
		{models.PermissionUnenrolStudent, "Remove students from classes", string(models.CategoryEnrolment)},

		// Report permissions
		{models.PermissionViewReports, "View reports and analytics", string(models.CategoryReport)},
		{models.PermissionExportReports, "Export reports", string(models.CategoryReport)},
	}

	// Create permissions
	permissionMap := make(map[string]*models.Permission)
	for _, perm := range allPermissions {
		existingPerm, err := rbac.GetPermissionByName(perm.name)
		if err != nil {
			// Permission doesn't exist, create it
			newPerm, err := rbac.CreatePermission(perm.name, perm.description, perm.category)
			if err != nil {
				return fmt.Errorf("failed to create permission %s: %w", perm.name, err)
			}
			permissionMap[perm.name] = newPerm
		} else {
			permissionMap[perm.name] = existingPerm
		}
	}

	// Assign permissions to Super Admin (all permissions)
	superAdminPermissions := []string{
		models.PermissionCreateFaculty, models.PermissionReadFaculty, models.PermissionUpdateFaculty, models.PermissionDeleteFaculty,
		models.PermissionCreateDepartment, models.PermissionReadDepartment, models.PermissionUpdateDepartment, models.PermissionDeleteDepartment,
		models.PermissionCreateCourse, models.PermissionReadCourse, models.PermissionUpdateCourse, models.PermissionDeleteCourse,
		models.PermissionCreateVenue, models.PermissionReadVenue, models.PermissionUpdateVenue, models.PermissionDeleteVenue,
		models.PermissionCreateClass, models.PermissionReadClass, models.PermissionUpdateClass, models.PermissionDeleteClass,
		models.PermissionCreateAttendanceSession, models.PermissionReadAttendanceSession, models.PermissionCheckIn,
		models.PermissionManualMark, models.PermissionCorrectAttendance,
		models.PermissionCreateAdmin, models.PermissionReadAdmin, models.PermissionUpdateAdmin, models.PermissionDeleteAdmin,
		models.PermissionEnrolStudent, models.PermissionUnenrolStudent,
		models.PermissionViewReports, models.PermissionExportReports,
	}

	for _, permName := range superAdminPermissions {
		if perm, exists := permissionMap[permName]; exists {
			_ = rbac.AssignPermissionToRole(superAdminRole.ID, perm.ID)
		}
	}

	// Assign permissions to Admin
	adminPermissions := []string{
		models.PermissionReadFaculty,
		models.PermissionCreateDepartment, models.PermissionReadDepartment, models.PermissionUpdateDepartment,
		models.PermissionCreateCourse, models.PermissionReadCourse, models.PermissionUpdateCourse,
		models.PermissionCreateVenue, models.PermissionReadVenue, models.PermissionUpdateVenue,
		models.PermissionCreateClass, models.PermissionReadClass, models.PermissionUpdateClass,
		models.PermissionCreateAttendanceSession, models.PermissionReadAttendanceSession,
		models.PermissionManualMark, models.PermissionCorrectAttendance,
		models.PermissionEnrolStudent, models.PermissionUnenrolStudent,
		models.PermissionViewReports, models.PermissionExportReports,
	}

	for _, permName := range adminPermissions {
		if perm, exists := permissionMap[permName]; exists {
			_ = rbac.AssignPermissionToRole(adminRole.ID, perm.ID)
		}
	}

	// Assign permissions to Student
	studentPermissions := []string{
		models.PermissionReadClass,
		models.PermissionReadAttendanceSession,
		models.PermissionCheckIn,
		models.PermissionViewReports,
	}

	for _, permName := range studentPermissions {
		if perm, exists := permissionMap[permName]; exists {
			_ = rbac.AssignPermissionToRole(studentRole.ID, perm.ID)
		}
	}

	return nil
}
