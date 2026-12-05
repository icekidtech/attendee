package reports

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/icekidtech/attendee/db/sqlc"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/ledger"
	"github.com/icekidtech/attendee/internal/models"
)

type Service struct {
	database *db.DB
	queries  *sqlc.Queries
}

func NewService(database *db.DB) *Service {
	return &Service{
		database: database,
		queries:  sqlc.New(database.DB),
	}
}

type StudentReportRow struct {
	StudentID           string  `json:"student_id"`
	FirstName           string  `json:"first_name"`
	LastName            string  `json:"last_name"`
	MatricNo            *string `json:"matric_no,omitempty"`
	Email               string  `json:"email"`
	TotalClosedSessions int64   `json:"total_closed_sessions"`
	PresentCount        int64   `json:"present_count"`
	LateCount           int64   `json:"late_count"`
	ExcusedCount        int64   `json:"excused_count"`
	AbsentCount         int64   `json:"absent_count"`
	AttendancePct       float64 `json:"attendance_pct"`
	Eligible            bool    `json:"eligible"`
}

type ClassSessionStatsDTO struct {
	SessionID    string    `json:"session_id"`
	OpensAt      time.Time `json:"opens_at"`
	ClosesAt     time.Time `json:"closes_at"`
	Status       string    `json:"status"`
	PresentCount int64     `json:"present_count"`
	LateCount    int64     `json:"late_count"`
	ExcusedCount int64     `json:"excused_count"`
	AbsentCount  int64     `json:"absent_count"`
	FlagCount    int64     `json:"flag_count"`
}

type ClassReportDTO struct {
	ClassID               string                 `json:"class_id"`
	ClassTitle            *string                `json:"class_title,omitempty"`
	CourseCode            string                 `json:"course_code"`
	CourseTitle           string                 `json:"course_title"`
	DepartmentID          string                 `json:"department_id"`
	DepartmentName        string                 `json:"department_name"`
	LecturerID            string                 `json:"lecturer_id"`
	LecturerName          string                 `json:"lecturer_name"`
	Semester              string                 `json:"semester"`
	ThresholdPct          int32                  `json:"threshold_pct"`
	CountLateAsPresent    bool                   `json:"count_late_as_present"`
	CountExcusedAsPresent bool                   `json:"count_excused_as_present"`
	TotalEnrolled         int64                  `json:"total_enrolled"`
	TotalSessions         int64                  `json:"total_sessions"`
	ClosedSessions        int64                  `json:"closed_sessions"`
	AverageAttendancePct  float64                `json:"average_attendance_pct"`
	Students              []StudentReportRow     `json:"students"`
	Sessions              []ClassSessionStatsDTO `json:"sessions"`
}

type EligibilityDTO struct {
	ClassID          string             `json:"class_id"`
	CourseCode       string             `json:"course_code"`
	CourseTitle      string             `json:"course_title"`
	Semester         string             `json:"semester"`
	ThresholdPct     int32              `json:"threshold_pct"`
	ClosedSessions   int64              `json:"closed_sessions"`
	EligibleCount    int                `json:"eligible_count"`
	IneligibleCount  int                `json:"ineligible_count"`
	Students         []StudentReportRow `json:"students"`
}

type DepartmentCourseStatDTO struct {
	CourseID          string  `json:"course_id"`
	CourseCode        string  `json:"course_code"`
	CourseTitle       string  `json:"course_title"`
	ClassCount        int64   `json:"class_count"`
	EnrolledStudents  int64   `json:"enrolled_students"`
	ClosedSessions    int64   `json:"closed_sessions"`
	AttendanceRatePct float64 `json:"attendance_rate_pct"`
}

type LecturerDeliveryStatDTO struct {
	LecturerID        string  `json:"lecturer_id"`
	LecturerName      string  `json:"lecturer_name"`
	LecturerEmail     string  `json:"lecturer_email"`
	ClassesAssigned   int     `json:"classes_assigned"`
	ScheduledSessions int     `json:"scheduled_sessions"`
	OpenedSessions    int64   `json:"opened_sessions"`
	ClosedSessions    int64   `json:"closed_sessions"`
	DeliveryRatePct   float64 `json:"delivery_rate_pct"`
}

type DepartmentReportDTO struct {
	DepartmentID   string                    `json:"department_id"`
	DepartmentName string                    `json:"department_name"`
	FacultyID      string                    `json:"faculty_id"`
	Courses        []DepartmentCourseStatDTO `json:"courses"`
	Lecturers      []LecturerDeliveryStatDTO `json:"lecturers"`
}

type SchoolDepartmentStatDTO struct {
	DepartmentID      string  `json:"department_id"`
	DepartmentName    string  `json:"department_name"`
	FacultyID         string  `json:"faculty_id"`
	FacultyName       string  `json:"faculty_name"`
	CourseCount       int64   `json:"course_count"`
	ClassCount        int64   `json:"class_count"`
	ClosedSessions    int64   `json:"closed_sessions"`
	AttendanceRatePct float64 `json:"attendance_rate_pct"`
}

type SchoolReportDTO struct {
	TotalFaculties        int64                     `json:"total_faculties"`
	TotalDepartments      int64                     `json:"total_departments"`
	TotalCourses          int64                     `json:"total_courses"`
	TotalClasses          int64                     `json:"total_classes"`
	TotalStudents         int64                     `json:"total_students"`
	TotalLecturers        int64                     `json:"total_lecturers"`
	TotalSessions         int64                     `json:"total_sessions"`
	ClosedSessions        int64                     `json:"closed_sessions"`
	TotalFlags            int64                     `json:"total_flags"`
	TotalCorrectionsVoids int64                     `json:"total_corrections_voids"`
	OverallAttendancePct  float64                   `json:"overall_attendance_pct"`
	Departments           []SchoolDepartmentStatDTO `json:"departments"`
}

func (s *Service) GetClassReport(ctx context.Context, actor ledger.Actor, classID uuid.UUID) (*ClassReportDTO, error) {
	meta, err := s.queries.GetClassReportMeta(ctx, classID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("class not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch class report metadata")
	}

	if err := s.enforceClassReportScope(ctx, actor, meta.DepartmentID, meta.LecturerID); err != nil {
		return nil, err
	}

	studentRows, err := s.queries.GetClassStudentAttendanceStats(ctx, classID)
	if err != nil {
		return nil, errors.DatabaseError("failed to compute student attendance stats")
	}

	sessionRows, err := s.queries.GetClassSessionBreakdown(ctx, classID)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch session breakdown")
	}

	students := make([]StudentReportRow, 0, len(studentRows))
	var sumPct float64
	for _, r := range studentRows {
		attended := r.PresentCount
		if meta.CountLateAsPresent {
			attended += r.LateCount
		}
		if meta.CountExcusedAsPresent {
			attended += r.ExcusedCount
		}
		pct := 100.0
		if r.TotalClosedSessions > 0 {
			pct = round2((float64(attended) / float64(r.TotalClosedSessions)) * 100)
		}
		sumPct += pct
		row := StudentReportRow{
			StudentID:           r.StudentID.String(),
			FirstName:           r.FirstName,
			LastName:            r.LastName,
			Email:               r.Email,
			TotalClosedSessions: r.TotalClosedSessions,
			PresentCount:        r.PresentCount,
			LateCount:           r.LateCount,
			ExcusedCount:        r.ExcusedCount,
			AbsentCount:         r.AbsentCount,
			AttendancePct:       pct,
			Eligible:            pct >= float64(meta.ThresholdPct),
		}
		if r.MatricNo.Valid {
			v := r.MatricNo.String
			row.MatricNo = &v
		}
		students = append(students, row)
	}

	avgPct := 0.0
	if len(students) > 0 {
		avgPct = round2(sumPct / float64(len(students)))
	}

	sessions := make([]ClassSessionStatsDTO, 0, len(sessionRows))
	for _, sr := range sessionRows {
		sessions = append(sessions, ClassSessionStatsDTO{
			SessionID:    sr.SessionID.String(),
			OpensAt:      sr.OpensAt.UTC(),
			ClosesAt:     sr.ClosesAt.UTC(),
			Status:       sr.Status,
			PresentCount: sr.PresentCount,
			LateCount:    sr.LateCount,
			ExcusedCount: sr.ExcusedCount,
			AbsentCount:  sr.AbsentCount,
			FlagCount:    sr.FlagCount,
		})
	}

	rep := &ClassReportDTO{
		ClassID:               meta.ClassID.String(),
		CourseCode:            meta.CourseCode,
		CourseTitle:           meta.CourseTitle,
		DepartmentID:          meta.DepartmentID.String(),
		DepartmentName:        meta.DepartmentName,
		LecturerID:            meta.LecturerID.String(),
		LecturerName:          fmt.Sprint(meta.LecturerName),
		Semester:              meta.Semester,
		ThresholdPct:          meta.ThresholdPct,
		CountLateAsPresent:    meta.CountLateAsPresent,
		CountExcusedAsPresent: meta.CountExcusedAsPresent,
		TotalEnrolled:         meta.TotalEnrolled,
		TotalSessions:         meta.TotalSessions,
		ClosedSessions:        meta.ClosedSessions,
		AverageAttendancePct:  avgPct,
		Students:              students,
		Sessions:              sessions,
	}
	if meta.ClassTitle.Valid {
		v := meta.ClassTitle.String
		rep.ClassTitle = &v
	}
	return rep, nil
}

func (s *Service) GetClassEligibility(ctx context.Context, actor ledger.Actor, classID uuid.UUID) (*EligibilityDTO, error) {
	rep, err := s.GetClassReport(ctx, actor, classID)
	if err != nil {
		return nil, err
	}

	eligibleCount := 0
	ineligibleCount := 0
	for _, st := range rep.Students {
		if st.Eligible {
			eligibleCount++
		} else {
			ineligibleCount++
		}
	}

	return &EligibilityDTO{
		ClassID:         rep.ClassID,
		CourseCode:      rep.CourseCode,
		CourseTitle:     rep.CourseTitle,
		Semester:        rep.Semester,
		ThresholdPct:    rep.ThresholdPct,
		ClosedSessions:  rep.ClosedSessions,
		EligibleCount:   eligibleCount,
		IneligibleCount: ineligibleCount,
		Students:        rep.Students,
	}, nil
}

func (s *Service) GetDepartmentReport(ctx context.Context, actor ledger.Actor, deptID uuid.UUID) (*DepartmentReportDTO, error) {
	dept, err := s.queries.GetDepartmentByID(ctx, deptID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("department not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch department")
	}

	switch actor.Role {
	case models.RoleSuperAdmin, models.RoleAdmin:
	case models.RoleHOD:
		hodDept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actor.UserID, Valid: true})
		if err != nil || hodDept.ID != deptID {
			return nil, errors.Forbidden("HOD can only view reports for their own department")
		}
	default:
		return nil, errors.Forbidden("only Super Admin or HOD can view department reports")
	}

	courseRows, err := s.queries.GetDepartmentCourseStats(ctx, deptID)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch department course stats")
	}
	courses := make([]DepartmentCourseStatDTO, 0, len(courseRows))
	for _, r := range courseRows {
		rate := 0.0
		if r.TotalMarks > 0 {
			rate = round2((float64(r.AttendedMarks) / float64(r.TotalMarks)) * 100)
		}
		courses = append(courses, DepartmentCourseStatDTO{
			CourseID:          r.CourseID.String(),
			CourseCode:        r.CourseCode,
			CourseTitle:       r.CourseTitle,
			ClassCount:        r.ClassCount,
			EnrolledStudents:  r.EnrolledStudents,
			ClosedSessions:    r.ClosedSessions,
			AttendanceRatePct: rate,
		})
	}

	// Determine semester window for scheduled session calculation (active academic session or 12 weeks).
	windowStart := time.Now().UTC().AddDate(0, 0, -84)
	windowEnd := time.Now().UTC()
	if activeSess, err := s.queries.GetActiveAcademicSession(ctx); err == nil {
		windowStart = activeSess.StartDate.UTC()
		if activeSess.EndDate.UTC().Before(windowEnd) {
			windowEnd = activeSess.EndDate.UTC()
		}
	}

	lectRows, err := s.queries.GetDepartmentLecturerClasses(ctx, deptID)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch department lecturer delivery stats")
	}

	byLect := make(map[string]*LecturerDeliveryStatDTO)
	order := []string{}
	for _, r := range lectRows {
		lid := r.LecturerID.String()
		item, ok := byLect[lid]
		if !ok {
			item = &LecturerDeliveryStatDTO{
				LecturerID:    lid,
				LecturerName:  fmt.Sprint(r.LecturerName),
				LecturerEmail: r.LecturerEmail,
			}
			byLect[lid] = item
			order = append(order, lid)
		}
		item.ClassesAssigned++
		item.OpenedSessions += r.OpenedSessions
		item.ClosedSessions += r.ClosedSessions
		item.ScheduledSessions += countScheduledOccurrences(r.Schedule, windowStart, windowEnd)
	}

	lecturers := make([]LecturerDeliveryStatDTO, 0, len(order))
	for _, lid := range order {
		item := byLect[lid]
		if item.ScheduledSessions > 0 {
			rate := (float64(item.OpenedSessions) / float64(item.ScheduledSessions)) * 100
			if rate > 100 {
				rate = 100
			}
			item.DeliveryRatePct = round2(rate)
		} else if item.OpenedSessions > 0 {
			item.DeliveryRatePct = 100.0
		}
		lecturers = append(lecturers, *item)
	}

	return &DepartmentReportDTO{
		DepartmentID:   dept.ID.String(),
		DepartmentName: dept.Name,
		FacultyID:      dept.FacultyID.String(),
		Courses:        courses,
		Lecturers:      lecturers,
	}, nil
}

func (s *Service) GetSchoolReport(ctx context.Context, actor ledger.Actor) (*SchoolReportDTO, error) {
	if actor.Role != models.RoleSuperAdmin {
		return nil, errors.Forbidden("only Super Admin can view school-wide reports")
	}

	counts, err := s.queries.GetSchoolOverviewCounts(ctx)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch school overview counts")
	}

	deptRows, err := s.queries.GetSchoolDepartmentBreakdown(ctx)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch school department breakdown")
	}

	var totalAttended, totalMarks int64
	depts := make([]SchoolDepartmentStatDTO, 0, len(deptRows))
	for _, r := range deptRows {
		rate := 0.0
		if r.TotalMarks > 0 {
			rate = round2((float64(r.AttendedMarks) / float64(r.TotalMarks)) * 100)
		}
		totalAttended += r.AttendedMarks
		totalMarks += r.TotalMarks
		depts = append(depts, SchoolDepartmentStatDTO{
			DepartmentID:      r.DepartmentID.String(),
			DepartmentName:    r.DepartmentName,
			FacultyID:         r.FacultyID.String(),
			FacultyName:       r.FacultyName,
			CourseCount:       r.CourseCount,
			ClassCount:        r.ClassCount,
			ClosedSessions:    r.ClosedSessions,
			AttendanceRatePct: rate,
		})
	}

	overall := 0.0
	if totalMarks > 0 {
		overall = round2((float64(totalAttended) / float64(totalMarks)) * 100)
	}

	return &SchoolReportDTO{
		TotalFaculties:        counts.TotalFaculties,
		TotalDepartments:      counts.TotalDepartments,
		TotalCourses:          counts.TotalCourses,
		TotalClasses:          counts.TotalClasses,
		TotalStudents:         counts.TotalStudents,
		TotalLecturers:        counts.TotalLecturers,
		TotalSessions:         counts.TotalSessions,
		ClosedSessions:        counts.ClosedSessions,
		TotalFlags:            counts.TotalFlags,
		TotalCorrectionsVoids: counts.TotalCorrectionsVoids,
		OverallAttendancePct:  overall,
		Departments:           depts,
	}, nil
}

func (s *Service) enforceClassReportScope(ctx context.Context, actor ledger.Actor, deptID, lecturerID uuid.UUID) error {
	switch actor.Role {
	case models.RoleSuperAdmin, models.RoleAdmin:
		return nil
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actor.UserID, Valid: true})
		if err != nil || dept.ID != deptID {
			return errors.Forbidden("HOD can only view reports for classes in their department")
		}
		return nil
	case models.RoleLecturer:
		if lecturerID != actor.UserID {
			return errors.Forbidden("lecturer can only view reports for their own classes")
		}
		return nil
	default:
		return errors.Forbidden("insufficient permissions")
	}
}

func countScheduledOccurrences(schedJSON json.RawMessage, start, end time.Time) int {
	if len(schedJSON) == 0 || end.Before(start) {
		return 0
	}
	var slots []struct {
		Weekday string `json:"weekday"`
	}
	if err := json.Unmarshal(schedJSON, &slots); err != nil || len(slots) == 0 {
		return 0
	}

	targetDays := make(map[time.Weekday]int)
	for _, s := range slots {
		if wd, ok := parseWeekday(s.Weekday); ok {
			targetDays[wd]++
		}
	}
	if len(targetDays) == 0 {
		return 0
	}

	count := 0
	cur := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	endDay := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	for !cur.After(endDay) {
		count += targetDays[cur.Weekday()]
		cur = cur.AddDate(0, 0, 1)
	}
	return count
}

func parseWeekday(raw string) (time.Weekday, bool) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "0", "SUN", "SUNDAY":
		return time.Sunday, true
	case "1", "MON", "MONDAY":
		return time.Monday, true
	case "2", "TUE", "TUESDAY":
		return time.Tuesday, true
	case "3", "WED", "WEDNESDAY":
		return time.Wednesday, true
	case "4", "THU", "THURSDAY":
		return time.Thursday, true
	case "5", "FRI", "FRIDAY":
		return time.Friday, true
	case "6", "SAT", "SATURDAY":
		return time.Saturday, true
	default:
		return 0, false
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
