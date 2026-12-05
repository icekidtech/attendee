package orgs

import (
	"database/sql"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/icekidtech/attendee/db/sqlc"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/rbac"
	"github.com/icekidtech/attendee/internal/validation"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

type FacultyRequest struct {
	Name string `json:"name" validate:"required,min=2,max=200"`
}

type CreateDepartmentRequest struct {
	FacultyID    string `json:"faculty_id" validate:"required,uuid"`
	Name         string `json:"name" validate:"required,min=2,max=200"`
	YearsOfStudy int32  `json:"years_of_study" validate:"required,min=1,max=10"`
}

type UpdateDepartmentRequest struct {
	Name         string  `json:"name" validate:"required,min=2,max=200"`
	HodUserID    *string `json:"hod_user_id" validate:"omitempty,uuid"`
	YearsOfStudy *int32  `json:"years_of_study" validate:"omitempty,min=1,max=10"`
}

type AssignHODRequest struct {
	HodUserID string `json:"hod_user_id" validate:"required,uuid"`
}

type VenueRequest struct {
	Name      string   `json:"name" validate:"required,min=2,max=200"`
	Lat       *float64 `json:"lat" validate:"omitempty"`
	Lng       *float64 `json:"lng" validate:"omitempty"`
	Latitude  *float64 `json:"latitude" validate:"omitempty"`
	Longitude *float64 `json:"longitude" validate:"omitempty"`
	RadiusM   *int32   `json:"radius_m" validate:"omitempty,min=10,max=2000"`
}

func (r VenueRequest) coords() (*float64, *float64) {
	lat := r.Lat
	if lat == nil {
		lat = r.Latitude
	}
	lng := r.Lng
	if lng == nil {
		lng = r.Longitude
	}
	return lat, lng
}

type UpdateSettingsRequest struct {
	AttendanceThresholdPct       *int32 `json:"attendance_threshold_pct" validate:"omitempty,min=0,max=100"`
	CountLateAsPresent           *bool  `json:"count_late_as_present"`
	CountExcusedAsPresent        *bool  `json:"count_excused_as_present"`
	LecturerCorrectionWindowDays *int32 `json:"lecturer_correction_window_days" validate:"omitempty,min=0,max=365"`
	DefaultSessionDurationMins   *int32 `json:"default_session_duration_mins" validate:"omitempty,min=1,max=480"`
	GpsLeniencyM                 *int32 `json:"gps_leniency_m" validate:"omitempty,min=0,max=500"`
	LocationRetentionDays        *int32 `json:"location_retention_days" validate:"omitempty,min=0,max=3650"`
}

type CreateAcademicSessionRequest struct {
	Year      int32     `json:"year" validate:"required,min=1900,max=2100"`
	Semester  int32     `json:"semester" validate:"required,min=1,max=2"`
	StartDate time.Time `json:"start_date" validate:"required"`
	EndDate   time.Time `json:"end_date" validate:"required"`
}

type CreateAdminRequest struct {
	FirstName  string  `json:"first_name" validate:"required,min=2,max=100"`
	LastName   string  `json:"last_name" validate:"required,min=2,max=100"`
	OtherNames *string `json:"other_names" validate:"omitempty,max=100"`
	Email      string  `json:"email" validate:"required,email"`
	Password   string  `json:"password" validate:"required,min=8,max=128"`
}

func (h *Handler) RegisterPublicRoutes(api fiber.Router) {
	api.Get("/academic-sessions/active", h.handleGetActiveAcademicSession)
}

func (h *Handler) RegisterRoutes(protected fiber.Router) {
	// Faculties
	fac := protected.Group("/faculties")
	fac.Get("", h.handleListFaculties)
	fac.Get("/:id", h.handleGetFaculty)
	fac.Post("", rbac.RequirePermission(models.PermissionCreateFaculty), h.handleCreateFaculty)
	fac.Put("/:id", rbac.RequirePermission(models.PermissionUpdateFaculty), h.handleUpdateFaculty)
	fac.Delete("/:id", rbac.RequirePermission(models.PermissionDeleteFaculty), h.handleDeleteFaculty)

	// Departments
	dept := protected.Group("/departments")
	dept.Get("", h.handleListDepartments)
	dept.Get("/:id", h.handleGetDepartment)
	dept.Post("", rbac.RequirePermission(models.PermissionCreateDepartment), h.handleCreateDepartment)
	dept.Put("/:id", rbac.RequirePermission(models.PermissionUpdateDepartment), h.handleUpdateDepartment)
	dept.Put("/:id/hod", auth.RequireRole(models.RoleSuperAdmin), h.handleAssignHOD)
	dept.Delete("/:id", rbac.RequirePermission(models.PermissionDeleteDepartment), h.handleDeleteDepartment)

	// Venues
	venues := protected.Group("/venues")
	venues.Get("", h.handleListVenues)
	venues.Get("/:id", h.handleGetVenue)
	venues.Get("/:id/qr-payload", rbac.RequireAnyPermission(models.PermissionCreateVenue, models.PermissionUpdateVenue, models.PermissionCreateAttendanceSession), h.handleGetVenueQR)
	venues.Post("", rbac.RequirePermission(models.PermissionCreateVenue), h.handleCreateVenue)
	venues.Put("/:id", rbac.RequirePermission(models.PermissionUpdateVenue), h.handleUpdateVenue)
	venues.Delete("/:id", rbac.RequirePermission(models.PermissionDeleteVenue), h.handleDeleteVenue)

	// School settings
	settings := protected.Group("/settings")
	settings.Get("", h.handleGetSettings)
	settings.Put("", rbac.RequirePermission(models.PermissionManageSettings), h.handleUpdateSettings)

	// Academic sessions (separate from attendance /sessions/:id)
	sg := protected.Group("/academic-sessions")
	sg.Post("", auth.RequireRole(models.RoleSuperAdmin), h.handleCreateAcademicSession)
	sg.Get("", auth.RequireRole(models.RoleSuperAdmin), h.handleListAcademicSessions)
	sg.Put("/:id/activate", auth.RequireRole(models.RoleSuperAdmin), h.handleActivateAcademicSession)
	sg.Delete("/:id", auth.RequireRole(models.RoleSuperAdmin), h.handleDeleteAcademicSession)

	// Legacy /admins endpoints
	admins := protected.Group("/admins")
	admins.Post("", auth.RequireRole(models.RoleSuperAdmin), h.handleCreateAdmin)
	admins.Get("", auth.RequireRole(models.RoleSuperAdmin), h.handleListAdmins)
	admins.Get("/:id", auth.RequireRole(models.RoleSuperAdmin), h.handleGetAdmin)
	admins.Delete("/:id", auth.RequireRole(models.RoleSuperAdmin), h.handleDeactivateAdmin)
}

func actorIDFromCtx(c *fiber.Ctx) (uuid.UUID, error) {
	uid, err := uuid.Parse(auth.GetUserIDFromContext(c))
	if err != nil {
		return uuid.Nil, errors.Unauthorized("invalid token")
	}
	return uid, nil
}

func (h *Handler) handleListFaculties(c *fiber.Ctx) error {
	items, err := h.service.ListFaculties(c.UserContext())
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": items, "count": len(items)})
}

func (h *Handler) handleGetFaculty(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid faculty id", nil)
	}
	res, err := h.service.GetFaculty(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleCreateFaculty(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	var req FacultyRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	res, err := h.service.CreateFaculty(c.UserContext(), actorID, req.Name)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleUpdateFaculty(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid faculty id", nil)
	}
	var req FacultyRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	res, err := h.service.UpdateFaculty(c.UserContext(), actorID, id, req.Name)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleDeleteFaculty(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid faculty id", nil)
	}
	if err := h.service.DeleteFaculty(c.UserContext(), actorID, id); err != nil {
		return err
	}
	return c.JSON(fiber.Map{"message": "faculty deleted successfully"})
}

func (h *Handler) handleListDepartments(c *fiber.Ctx) error {
	var facID *uuid.UUID
	if raw := c.Query("faculty_id"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return errors.BadRequest("invalid faculty_id", nil)
		}
		facID = &parsed
	}
	items, err := h.service.ListDepartments(c.UserContext(), facID)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": items, "count": len(items)})
}

func (h *Handler) handleGetDepartment(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid department id", nil)
	}
	res, err := h.service.GetDepartment(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleCreateDepartment(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	var req CreateDepartmentRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	facID, err := uuid.Parse(req.FacultyID)
	if err != nil {
		return errors.BadRequest("invalid faculty_id", nil)
	}
	res, err := h.service.CreateDepartment(c.UserContext(), actorID, facID, req.Name, req.YearsOfStudy)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleUpdateDepartment(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid department id", nil)
	}
	var req UpdateDepartmentRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	var hodID *uuid.UUID
	if req.HodUserID != nil && *req.HodUserID != "" {
		parsed, err := uuid.Parse(*req.HodUserID)
		if err != nil {
			return errors.BadRequest("invalid hod_user_id", nil)
		}
		hodID = &parsed
	}
	res, err := h.service.UpdateDepartment(c.UserContext(), actorID, id, req.Name, hodID, req.YearsOfStudy)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleAssignHOD(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	deptID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid department id", nil)
	}
	var req AssignHODRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	hodID, err := uuid.Parse(req.HodUserID)
	if err != nil {
		return errors.BadRequest("invalid hod_user_id", nil)
	}
	res, err := h.service.AssignDepartmentHOD(c.UserContext(), actorID, deptID, hodID)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleDeleteDepartment(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid department id", nil)
	}
	if err := h.service.DeleteDepartment(c.UserContext(), actorID, id); err != nil {
		return err
	}
	return c.JSON(fiber.Map{"message": "department deleted successfully"})
}

func (h *Handler) handleListVenues(c *fiber.Ctx) error {
	role := auth.GetRoleFromContext(c)
	items, err := h.service.ListVenues(c.UserContext(), role)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": items, "count": len(items)})
}

func (h *Handler) handleGetVenue(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid venue id", nil)
	}
	res, err := h.service.GetVenue(c.UserContext(), id, auth.GetRoleFromContext(c))
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleGetVenueQR(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid venue id", nil)
	}
	res, err := h.service.GetVenueQRPayload(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleCreateVenue(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	var req VenueRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	lat, lng := req.coords()
	res, err := h.service.CreateVenue(c.UserContext(), actorID, req.Name, lat, lng, req.RadiusM)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleUpdateVenue(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid venue id", nil)
	}
	var req VenueRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	lat, lng := req.coords()
	res, err := h.service.UpdateVenue(c.UserContext(), actorID, id, req.Name, lat, lng, req.RadiusM)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleDeleteVenue(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid venue id", nil)
	}
	if err := h.service.DeleteVenue(c.UserContext(), actorID, id); err != nil {
		return err
	}
	return c.JSON(fiber.Map{"message": "venue deleted successfully"})
}

func (h *Handler) handleGetSettings(c *fiber.Ctx) error {
	res, err := h.service.GetSchoolSettings(c.UserContext())
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleUpdateSettings(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	var req UpdateSettingsRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	params := sqlc.UpdateSchoolSettingsParams{}
	if req.AttendanceThresholdPct != nil {
		params.AttendanceThresholdPct = sql.NullInt32{Int32: *req.AttendanceThresholdPct, Valid: true}
	}
	if req.CountLateAsPresent != nil {
		params.CountLateAsPresent = sql.NullBool{Bool: *req.CountLateAsPresent, Valid: true}
	}
	if req.CountExcusedAsPresent != nil {
		params.CountExcusedAsPresent = sql.NullBool{Bool: *req.CountExcusedAsPresent, Valid: true}
	}
	if req.LecturerCorrectionWindowDays != nil {
		params.LecturerCorrectionWindowDays = sql.NullInt32{Int32: *req.LecturerCorrectionWindowDays, Valid: true}
	}
	if req.DefaultSessionDurationMins != nil {
		params.DefaultSessionDurationMins = sql.NullInt32{Int32: *req.DefaultSessionDurationMins, Valid: true}
	}
	if req.GpsLeniencyM != nil {
		params.GpsLeniencyM = sql.NullInt32{Int32: *req.GpsLeniencyM, Valid: true}
	}
	if req.LocationRetentionDays != nil {
		params.LocationRetentionDays = sql.NullInt32{Int32: *req.LocationRetentionDays, Valid: true}
	}

	res, err := h.service.UpdateSchoolSettings(c.UserContext(), actorID, params)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleCreateAcademicSession(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	var req CreateAcademicSessionRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	res, err := h.service.CreateAcademicSession(c.UserContext(), actorID, req.Year, req.Semester, req.StartDate, req.EndDate)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleListAcademicSessions(c *fiber.Ctx) error {
	items, err := h.service.ListAcademicSessions(c.UserContext())
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": items, "count": len(items)})
}

func (h *Handler) handleGetActiveAcademicSession(c *fiber.Ctx) error {
	res, err := h.service.GetActiveAcademicSession(c.UserContext())
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleActivateAcademicSession(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid session id", nil)
	}
	res, err := h.service.ActivateAcademicSession(c.UserContext(), actorID, id)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleDeleteAcademicSession(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid session id", nil)
	}
	if err := h.service.DeleteAcademicSession(c.UserContext(), actorID, id); err != nil {
		return err
	}
	return c.JSON(fiber.Map{"message": "session deleted successfully"})
}

func (h *Handler) handleCreateAdmin(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	var req CreateAdminRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	res, err := h.service.CreateAdmin(c.UserContext(), actorID, req.FirstName, req.LastName, req.OtherNames, req.Email, req.Password)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleListAdmins(c *fiber.Ctx) error {
	items, err := h.service.ListAdmins(c.UserContext())
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": items, "count": len(items)})
}

func (h *Handler) handleGetAdmin(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid admin id", nil)
	}
	res, err := h.service.GetAdmin(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleDeactivateAdmin(c *fiber.Ctx) error {
	actorID, err := actorIDFromCtx(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid admin id", nil)
	}
	if err := h.service.DeactivateAdmin(c.UserContext(), actorID, id); err != nil {
		return err
	}
	return c.JSON(fiber.Map{"message": "admin deactivated successfully"})
}
