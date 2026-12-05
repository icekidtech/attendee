package reports

import (
	"fmt"
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/ledger"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/rbac"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(protected fiber.Router) {
	rg := protected.Group("/reports")

	rg.Get("/classes/:id", rbac.RequirePermission(models.PermissionViewReports), h.handleClassReport)
	rg.Get("/classes/:id/export", rbac.RequirePermission(models.PermissionExportReports), h.handleClassReportExport)

	rg.Get("/classes/:id/eligibility", rbac.RequirePermission(models.PermissionViewReports), h.handleClassEligibility)
	rg.Get("/classes/:id/eligibility/export", rbac.RequirePermission(models.PermissionExportReports), h.handleClassEligibilityExport)

	rg.Get("/departments/:id", rbac.RequirePermission(models.PermissionViewReports), h.handleDepartmentReport)
	rg.Get("/departments/:id/export", rbac.RequirePermission(models.PermissionExportReports), h.handleDepartmentReportExport)

	rg.Get("/school", rbac.RequirePermission(models.PermissionViewReports), h.handleSchoolReport)
	rg.Get("/school/export", rbac.RequirePermission(models.PermissionExportReports), h.handleSchoolReportExport)
}

func actorFromCtx(c *fiber.Ctx) (ledger.Actor, error) {
	claims := auth.GetClaimsFromContext(c)
	if claims == nil {
		return ledger.Actor{}, errors.Unauthorized("invalid token")
	}
	uid, err := uuid.Parse(claims.UserID)
	if err != nil {
		return ledger.Actor{}, errors.Unauthorized("invalid user id")
	}
	return ledger.Actor{UserID: uid, Role: claims.Role}, nil
}

func (h *Handler) handleClassReport(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	rep, err := h.service.GetClassReport(c.UserContext(), actor, classID)
	if err != nil {
		return err
	}
	return c.JSON(rep)
}

func (h *Handler) handleClassReportExport(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	rep, err := h.service.GetClassReport(c.UserContext(), actor, classID)
	if err != nil {
		return err
	}

	headers := []string{"Matric No", "Student Name", "Present", "Late", "Excused", "Absent", "Attendance %", "Eligible"}
	rows := make([][]string, 0, len(rep.Students))
	for _, st := range rep.Students {
		matric := ""
		if st.MatricNo != nil {
			matric = *st.MatricNo
		}
		rows = append(rows, []string{
			matric,
			st.FirstName + " " + st.LastName,
			strconv.FormatInt(st.PresentCount, 10),
			strconv.FormatInt(st.LateCount, 10),
			strconv.FormatInt(st.ExcusedCount, 10),
			strconv.FormatInt(st.AbsentCount, 10),
			fmt.Sprintf("%.2f%%", st.AttendancePct),
			strconv.FormatBool(st.Eligible),
		})
	}
	title := fmt.Sprintf("Class Attendance Report - %s", rep.CourseCode)
	subtitle := fmt.Sprintf("%s | %s | Threshold: %d%%", rep.CourseTitle, rep.Semester, rep.ThresholdPct)
	return sendExport(c, "class_attendance_report", title, subtitle, headers, rows)
}

func (h *Handler) handleClassEligibility(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	elig, err := h.service.GetClassEligibility(c.UserContext(), actor, classID)
	if err != nil {
		return err
	}
	return c.JSON(elig)
}

func (h *Handler) handleClassEligibilityExport(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	elig, err := h.service.GetClassEligibility(c.UserContext(), actor, classID)
	if err != nil {
		return err
	}

	headers := []string{"Matric No", "Student Name", "Closed Sessions", "Attendance %", "Threshold %", "Eligible"}
	rows := make([][]string, 0, len(elig.Students))
	for _, st := range elig.Students {
		matric := ""
		if st.MatricNo != nil {
			matric = *st.MatricNo
		}
		rows = append(rows, []string{
			matric,
			st.FirstName + " " + st.LastName,
			strconv.FormatInt(st.TotalClosedSessions, 10),
			fmt.Sprintf("%.2f%%", st.AttendancePct),
			fmt.Sprintf("%d%%", elig.ThresholdPct),
			strconv.FormatBool(st.Eligible),
		})
	}
	title := fmt.Sprintf("Exam Eligibility Report - %s", elig.CourseCode)
	subtitle := fmt.Sprintf("%s | Eligible: %d / %d", elig.CourseTitle, elig.EligibleCount, len(elig.Students))
	return sendExport(c, "class_eligibility_report", title, subtitle, headers, rows)
}

func (h *Handler) handleDepartmentReport(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	deptID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid department id", nil)
	}
	rep, err := h.service.GetDepartmentReport(c.UserContext(), actor, deptID)
	if err != nil {
		return err
	}
	return c.JSON(rep)
}

func (h *Handler) handleDepartmentReportExport(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	deptID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid department id", nil)
	}
	rep, err := h.service.GetDepartmentReport(c.UserContext(), actor, deptID)
	if err != nil {
		return err
	}

	headers := []string{"Course Code", "Course Title", "Classes", "Enrolled", "Closed Sessions", "Attendance %"}
	rows := make([][]string, 0, len(rep.Courses))
	for _, cr := range rep.Courses {
		rows = append(rows, []string{
			cr.CourseCode,
			cr.CourseTitle,
			strconv.FormatInt(cr.ClassCount, 10),
			strconv.FormatInt(cr.EnrolledStudents, 10),
			strconv.FormatInt(cr.ClosedSessions, 10),
			fmt.Sprintf("%.2f%%", cr.AttendanceRatePct),
		})
	}
	title := fmt.Sprintf("Department Report - %s", rep.DepartmentName)
	subtitle := fmt.Sprintf("Courses: %d | Lecturers: %d", len(rep.Courses), len(rep.Lecturers))
	return sendExport(c, "department_report", title, subtitle, headers, rows)
}

func (h *Handler) handleSchoolReport(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	rep, err := h.service.GetSchoolReport(c.UserContext(), actor)
	if err != nil {
		return err
	}
	return c.JSON(rep)
}

func (h *Handler) handleSchoolReportExport(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	rep, err := h.service.GetSchoolReport(c.UserContext(), actor)
	if err != nil {
		return err
	}

	headers := []string{"Faculty", "Department", "Courses", "Classes", "Closed Sessions", "Attendance %"}
	rows := make([][]string, 0, len(rep.Departments))
	for _, d := range rep.Departments {
		rows = append(rows, []string{
			d.FacultyName,
			d.DepartmentName,
			strconv.FormatInt(d.CourseCount, 10),
			strconv.FormatInt(d.ClassCount, 10),
			strconv.FormatInt(d.ClosedSessions, 10),
			fmt.Sprintf("%.2f%%", d.AttendanceRatePct),
		})
	}
	title := "School-Wide Attendance Overview"
	subtitle := fmt.Sprintf("Students: %d | Lecturers: %d | Overall: %.2f%%", rep.TotalStudents, rep.TotalLecturers, rep.OverallAttendancePct)
	return sendExport(c, "school_report", title, subtitle, headers, rows)
}

func sendExport(c *fiber.Ctx, basename, title, subtitle string, headers []string, rows [][]string) error {
	format := c.Query("format", "csv")
	switch format {
	case "csv":
		data, err := RenderCSV(headers, rows)
		if err != nil {
			return errors.InternalError("failed to render CSV export")
		}
		c.Set("Content-Type", "text/csv; charset=utf-8")
		c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.csv"`, basename))
		return c.Send(data)
	case "pdf":
		data := RenderTablePDF(title, subtitle, headers, rows)
		c.Set("Content-Type", "application/pdf")
		c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, basename))
		return c.Send(data)
	default:
		return errors.BadRequest("unsupported export format; allowed: csv, pdf", nil)
	}
}
