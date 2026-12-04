package models

import "time"

// Permission represents a specific action that can be performed
type Permission struct {
	ID          string    `db:"id" json:"id"`
	Name        string    `db:"name" json:"name"`               // e.g., "CREATE_FACULTY", "READ_COURSE"
	Description string    `db:"description" json:"description"` // Human-readable description
	Category    string    `db:"category" json:"category"`       // e.g., "FACULTY", "DEPARTMENT", "COURSE"
	CreatedAt   time.Time `db:"created_at" json:"created_at"`
}

// Role represents a user role with associated permissions
type Role struct {
	ID          string    `db:"id" json:"id"`
	Name        UserRole  `db:"name" json:"name"` // SUPER_ADMIN, HOD, LECTURER, ADMIN, STUDENT
	Description string    `db:"description" json:"description"`
	CreatedAt   time.Time `db:"created_at" json:"created_at"`
}

// RolePermission links a role to permissions
type RolePermission struct {
	ID           string    `db:"id" json:"id"`
	RoleID       string    `db:"role_id" json:"role_id"`
	PermissionID string    `db:"permission_id" json:"permission_id"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
}

// Permission action constants
const (
	// Faculty permissions
	PermissionCreateFaculty = "CREATE_FACULTY"
	PermissionReadFaculty   = "READ_FACULTY"
	PermissionUpdateFaculty = "UPDATE_FACULTY"
	PermissionDeleteFaculty = "DELETE_FACULTY"

	// Department permissions
	PermissionCreateDepartment = "CREATE_DEPARTMENT"
	PermissionReadDepartment   = "READ_DEPARTMENT"
	PermissionUpdateDepartment = "UPDATE_DEPARTMENT"
	PermissionDeleteDepartment = "DELETE_DEPARTMENT"

	// Course permissions
	PermissionCreateCourse = "CREATE_COURSE"
	PermissionReadCourse   = "READ_COURSE"
	PermissionUpdateCourse = "UPDATE_COURSE"
	PermissionDeleteCourse = "DELETE_COURSE"

	// Venue permissions
	PermissionCreateVenue = "CREATE_VENUE"
	PermissionReadVenue   = "READ_VENUE"
	PermissionUpdateVenue = "UPDATE_VENUE"
	PermissionDeleteVenue = "DELETE_VENUE"

	// Class permissions
	PermissionCreateClass = "CREATE_CLASS"
	PermissionReadClass   = "READ_CLASS"
	PermissionUpdateClass = "UPDATE_CLASS"
	PermissionDeleteClass = "DELETE_CLASS"

	// Attendance permissions
	PermissionCreateAttendanceSession = "CREATE_ATTENDANCE_SESSION"
	PermissionReadAttendanceSession   = "READ_ATTENDANCE_SESSION"
	PermissionCheckIn                 = "CHECK_IN"
	PermissionManualMark              = "MANUAL_MARK"
	PermissionCorrectAttendance       = "CORRECT_ATTENDANCE"
	PermissionVoidAttendance          = "VOID_ATTENDANCE"
	PermissionSpotCheck               = "SPOT_CHECK"

	// User management & invite permissions
	PermissionCreateAdmin    = "CREATE_ADMIN"
	PermissionReadAdmin      = "READ_ADMIN"
	PermissionUpdateAdmin    = "UPDATE_ADMIN"
	PermissionDeleteAdmin    = "DELETE_ADMIN"
	PermissionInviteHOD      = "INVITE_HOD"
	PermissionInviteLecturer = "INVITE_LECTURER"

	// Enrolment permissions
	PermissionEnrolStudent   = "ENROL_STUDENT"
	PermissionUnenrolStudent = "UNENROL_STUDENT"

	// Reports & Audit & Settings permissions
	PermissionViewReports    = "VIEW_REPORTS"
	PermissionExportReports  = "EXPORT_REPORTS"
	PermissionViewAudit      = "VIEW_AUDIT"
	PermissionManageSettings = "MANAGE_SETTINGS"
)

// PermissionCategory groups permissions by resource
type PermissionCategory string

const (
	CategoryFaculty    PermissionCategory = "FACULTY"
	CategoryDepartment PermissionCategory = "DEPARTMENT"
	CategoryCourse     PermissionCategory = "COURSE"
	CategoryVenue      PermissionCategory = "VENUE"
	CategoryClass      PermissionCategory = "CLASS"
	CategoryAttendance PermissionCategory = "ATTENDANCE"
	CategoryUser       PermissionCategory = "USER"
	CategoryEnrolment  PermissionCategory = "ENROLMENT"
	CategoryReport     PermissionCategory = "REPORT"
	CategoryAudit      PermissionCategory = "AUDIT"
	CategorySettings   PermissionCategory = "SETTINGS"
)
