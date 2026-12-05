package rbac

import (
	"fmt"

	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/models"
)

// InitializeRBAC creates default roles and assigns permissions
func InitializeRBAC(database *db.DB) error {
	r := New(database)

	superAdminRole, err := r.GetOrCreateRole(models.RoleSuperAdmin, "Super Administrator - Full access to the system")
	if err != nil {
		return fmt.Errorf("failed to create super admin role: %w", err)
	}

	hodRole, err := r.GetOrCreateRole(models.RoleHOD, "Head of Department - Manage courses, lecturers, and department stats")
	if err != nil {
		return fmt.Errorf("failed to create HOD role: %w", err)
	}

	lecturerRole, err := r.GetOrCreateRole(models.RoleLecturer, "Lecturer - Manage assigned classes and attendance sessions")
	if err != nil {
		return fmt.Errorf("failed to create lecturer role: %w", err)
	}

	adminRole, err := r.GetOrCreateRole(models.RoleAdmin, "Administrator - Manage departments, courses, and lecturers")
	if err != nil {
		return fmt.Errorf("failed to create admin role: %w", err)
	}

	studentRole, err := r.GetOrCreateRole(models.RoleStudent, "Student - Can check in and view own attendance")
	if err != nil {
		return fmt.Errorf("failed to create student role: %w", err)
	}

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
		{models.PermissionVoidAttendance, "Void attendance records", string(models.CategoryAttendance)},
		{models.PermissionSpotCheck, "Perform session spot-checks", string(models.CategoryAttendance)},

		// User management & invites
		{models.PermissionCreateAdmin, "Create admin accounts", string(models.CategoryUser)},
		{models.PermissionReadAdmin, "View admin accounts", string(models.CategoryUser)},
		{models.PermissionUpdateAdmin, "Update admin accounts", string(models.CategoryUser)},
		{models.PermissionDeleteAdmin, "Delete admin accounts", string(models.CategoryUser)},
		{models.PermissionInviteHOD, "Invite HOD accounts", string(models.CategoryUser)},
		{models.PermissionInviteLecturer, "Invite lecturer accounts", string(models.CategoryUser)},

		// Enrolment permissions
		{models.PermissionEnrolStudent, "Enrol students in classes", string(models.CategoryEnrolment)},
		{models.PermissionUnenrolStudent, "Remove students from classes", string(models.CategoryEnrolment)},

		// Report, Audit, Settings permissions
		{models.PermissionViewReports, "View reports and analytics", string(models.CategoryReport)},
		{models.PermissionExportReports, "Export reports", string(models.CategoryReport)},
		{models.PermissionViewAudit, "View activity audit ledger", string(models.CategoryAudit)},
		{models.PermissionManageSettings, "Manage school-wide attendance settings", string(models.CategorySettings)},
	}

	permissionMap := make(map[string]*models.Permission)
	for _, perm := range allPermissions {
		existingPerm, err := r.GetPermissionByName(perm.name)
		if err != nil {
			newPerm, err := r.CreatePermission(perm.name, perm.description, perm.category)
			if err != nil {
				return fmt.Errorf("failed to create permission %s: %w", perm.name, err)
			}
			permissionMap[perm.name] = newPerm
		} else {
			permissionMap[perm.name] = existingPerm
		}
	}

	assign := func(roleID string, perms []string) {
		for _, permName := range perms {
			if perm, exists := permissionMap[permName]; exists {
				_ = r.AssignPermissionToRole(roleID, perm.ID)
			}
		}
	}

	// Super Admin: all permissions
	superAdminPerms := make([]string, 0, len(allPermissions))
	for _, p := range allPermissions {
		superAdminPerms = append(superAdminPerms, p.name)
	}
	assign(superAdminRole.ID, superAdminPerms)

	// HOD: department courses, lecturers, venues, classes, enrolments, attendance corrections/voids, reports, audit
	assign(hodRole.ID, []string{
		models.PermissionReadFaculty,
		models.PermissionReadDepartment,
		models.PermissionCreateCourse, models.PermissionReadCourse, models.PermissionUpdateCourse, models.PermissionDeleteCourse,
		models.PermissionCreateVenue, models.PermissionReadVenue, models.PermissionUpdateVenue,
		models.PermissionCreateClass, models.PermissionReadClass, models.PermissionUpdateClass, models.PermissionDeleteClass,
		models.PermissionCreateAttendanceSession, models.PermissionReadAttendanceSession,
		models.PermissionManualMark, models.PermissionSpotCheck,
		models.PermissionCorrectAttendance, models.PermissionVoidAttendance,
		models.PermissionInviteLecturer,
		models.PermissionEnrolStudent, models.PermissionUnenrolStudent,
		models.PermissionViewReports, models.PermissionExportReports,
		models.PermissionViewAudit,
	})

	// Lecturer: own classes, enrolments, attendance sessions, manual mark, spot-check, within-window correction/void, class reports
	assign(lecturerRole.ID, []string{
		models.PermissionReadFaculty, models.PermissionReadDepartment, models.PermissionReadCourse, models.PermissionReadVenue,
		models.PermissionReadClass, models.PermissionUpdateClass,
		models.PermissionCreateAttendanceSession, models.PermissionReadAttendanceSession,
		models.PermissionManualMark, models.PermissionCorrectAttendance, models.PermissionVoidAttendance, models.PermissionSpotCheck,
		models.PermissionEnrolStudent, models.PermissionUnenrolStudent,
		models.PermissionViewReports, models.PermissionExportReports,
	})

	// Legacy Admin role
	assign(adminRole.ID, []string{
		models.PermissionReadFaculty,
		models.PermissionCreateDepartment, models.PermissionReadDepartment, models.PermissionUpdateDepartment,
		models.PermissionCreateCourse, models.PermissionReadCourse, models.PermissionUpdateCourse,
		models.PermissionCreateVenue, models.PermissionReadVenue, models.PermissionUpdateVenue,
		models.PermissionCreateClass, models.PermissionReadClass, models.PermissionUpdateClass,
		models.PermissionCreateAttendanceSession, models.PermissionReadAttendanceSession,
		models.PermissionManualMark, models.PermissionCorrectAttendance, models.PermissionVoidAttendance, models.PermissionSpotCheck,
		models.PermissionInviteLecturer,
		models.PermissionEnrolStudent, models.PermissionUnenrolStudent,
		models.PermissionViewReports, models.PermissionExportReports,
		models.PermissionViewAudit,
	})

	// Student
	assign(studentRole.ID, []string{
		models.PermissionReadFaculty, models.PermissionReadDepartment, models.PermissionReadCourse,
		models.PermissionReadClass,
		models.PermissionReadAttendanceSession,
		models.PermissionCheckIn,
		models.PermissionViewReports,
	})

	return nil
}
