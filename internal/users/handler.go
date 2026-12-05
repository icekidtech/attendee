package users

import (
	"io"
	"os"
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/rbac"
	"github.com/icekidtech/attendee/internal/validation"
)

type Handler struct {
	service *Service
	storage *PictureStorage
}

func NewHandler(service *Service, storage *PictureStorage) *Handler {
	return &Handler{service: service, storage: storage}
}

type UpdateMeRequest struct {
	FirstName  *string `json:"first_name" validate:"omitempty,min=2,max=100"`
	LastName   *string `json:"last_name" validate:"omitempty,min=2,max=100"`
	OtherNames *string `json:"other_names" validate:"omitempty,max=100"`
	Email      *string `json:"email" validate:"omitempty,email"`
	Phone      *string `json:"phone" validate:"omitempty,max=20"`
}

type UpdateBioRequest struct {
	Phone        string `json:"phone" validate:"required,min=6,max=20"`
	FacultyID    string `json:"faculty_id" validate:"required,uuid"`
	DepartmentID string `json:"department_id" validate:"required,uuid"`
	Level        int    `json:"level" validate:"required,min=100,max=900"`
}

type RegisterDeviceRequest struct {
	DeviceID   string  `json:"device_id" validate:"required,min=4,max=200"`
	DeviceName *string `json:"device_name" validate:"omitempty,max=120"`
	Platform   *string `json:"platform" validate:"omitempty,max=40"`
}

type CreateLecturerRequest struct {
	FirstName    string  `json:"first_name" validate:"required,min=2,max=100"`
	LastName     string  `json:"last_name" validate:"required,min=2,max=100"`
	OtherNames   *string `json:"other_names" validate:"omitempty,max=100"`
	Email        string  `json:"email" validate:"required,email"`
	Password     *string `json:"password" validate:"omitempty,min=8,max=128"`
	DepartmentID *string `json:"department_id" validate:"omitempty,uuid"`
	Phone        *string `json:"phone" validate:"omitempty,max=20"`
}

func (h *Handler) RegisterPublicRoutes(api fiber.Router) {
	api.Get("/media/pictures/:filename", h.handleServePicture)
}

func (h *Handler) RegisterProtectedRoutes(protected fiber.Router) {
	protected.Get("/me", h.handleGetMe)
	protected.Put("/me", h.handleUpdateMe)
	protected.Put("/me/bio", h.handleUpdateBio)
	protected.Post("/me/picture", h.handleUploadPicture)
	protected.Post("/me/device", h.handleRegisterDevice)

	lecturers := protected.Group("/lecturers")
	lecturers.Get("", rbac.RequireAnyPermission(models.PermissionInviteLecturer, models.PermissionReadDepartment), h.handleListLecturers)
	lecturers.Post("", rbac.RequirePermission(models.PermissionInviteLecturer), h.handleCreateLecturer)

	protected.Put("/users/:id/academic-profile", auth.RequireRole(models.RoleSuperAdmin, models.RoleHOD, models.RoleAdmin), h.handleAdminUpdateAcademicProfile)
	protected.Get("/students", rbac.RequirePermission(models.PermissionEnrolStudent), h.handleListStudents)
}

func (h *Handler) handleListStudents(c *fiber.Ctx) error {
	claims := auth.GetClaimsFromContext(c)
	if claims == nil {
		return errors.Unauthorized("invalid token")
	}

	f := ListStudentsFilter{
		MatricNo: c.Query("matric_no"),
		Email:    c.Query("email"),
		Query:    c.Query("q"),
	}
	if raw := c.Query("department_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return errors.BadRequest("invalid department_id", nil)
		}
		f.DepartmentID = &id
	}
	if raw := c.Query("level"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 100 || v > 900 {
			return errors.BadRequest("invalid level (100-900 expected)", nil)
		}
		lvl := int32(v)
		f.Level = &lvl
	}
	if raw := c.Query("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			return errors.BadRequest("invalid limit", nil)
		}
		if v > 100 {
			v = 100
		}
		f.Limit = int32(v)
	}

	items, err := h.service.ListStudents(c.UserContext(), claims.Role, f)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": items, "count": len(items)})
}

func (h *Handler) handleGetMe(c *fiber.Ctx) error {
	uid, err := uuid.Parse(auth.GetUserIDFromContext(c))
	if err != nil {
		return errors.Unauthorized("invalid token")
	}
	res, err := h.service.GetMe(c.UserContext(), uid)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleUpdateMe(c *fiber.Ctx) error {
	uid, err := uuid.Parse(auth.GetUserIDFromContext(c))
	if err != nil {
		return errors.Unauthorized("invalid token")
	}

	var req UpdateMeRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	res, err := h.service.UpdateMe(c.UserContext(), uid, UpdateMeInput{
		FirstName:  req.FirstName,
		LastName:   req.LastName,
		OtherNames: req.OtherNames,
		Email:      req.Email,
		Phone:      req.Phone,
	})
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleUpdateBio(c *fiber.Ctx) error {
	uid, err := uuid.Parse(auth.GetUserIDFromContext(c))
	if err != nil {
		return errors.Unauthorized("invalid token")
	}

	var req UpdateBioRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	facultyID, err := uuid.Parse(req.FacultyID)
	if err != nil {
		return errors.BadRequest("invalid faculty_id", nil)
	}
	deptID, err := uuid.Parse(req.DepartmentID)
	if err != nil {
		return errors.BadRequest("invalid department_id", nil)
	}

	res, err := h.service.UpdateBio(c.UserContext(), uid, UpdateBioInput{
		Phone:        req.Phone,
		FacultyID:    facultyID,
		DepartmentID: deptID,
		Level:        req.Level,
	})
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleUploadPicture(c *fiber.Ctx) error {
	uid, err := uuid.Parse(auth.GetUserIDFromContext(c))
	if err != nil {
		return errors.Unauthorized("invalid token")
	}

	var data []byte
	fileHeader, err := c.FormFile("picture")
	if err != nil {
		fileHeader, err = c.FormFile("file")
	}
	if err == nil && fileHeader != nil {
		f, openErr := fileHeader.Open()
		if openErr != nil {
			return errors.BadRequest("failed to read uploaded picture", nil)
		}
		defer f.Close()
		data, err = io.ReadAll(io.LimitReader(f, maxPictureSizeBytes+1))
		if err != nil {
			return errors.BadRequest("failed to read uploaded picture", nil)
		}
	} else {
		data = c.Body()
	}

	if len(data) == 0 {
		return errors.BadRequest("picture file is required (multipart field 'picture' or raw image body)", nil)
	}

	res, err := h.service.UploadPicture(c.UserContext(), uid, data)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleServePicture(c *fiber.Ctx) error {
	filename := c.Params("filename")
	expires := c.Query("expires")
	sig := c.Query("sig")

	if !h.storage.VerifySignature(filename, expires, sig) {
		return errors.Forbidden("invalid or expired media signature")
	}

	diskPath, err := h.storage.DiskPath(filename)
	if err != nil {
		return err
	}
	if _, err := os.Stat(diskPath); os.IsNotExist(err) {
		return errors.NotFound("picture not found")
	}
	return c.SendFile(diskPath)
}

func (h *Handler) handleRegisterDevice(c *fiber.Ctx) error {
	uid, err := uuid.Parse(auth.GetUserIDFromContext(c))
	if err != nil {
		return errors.Unauthorized("invalid token")
	}

	var req RegisterDeviceRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	dev, err := h.service.RegisterDevice(c.UserContext(), uid, RegisterDeviceInput{
		DeviceID:   req.DeviceID,
		DeviceName: req.DeviceName,
		Platform:   req.Platform,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(dev)
}

func (h *Handler) handleListLecturers(c *fiber.Ctx) error {
	claims := auth.GetClaimsFromContext(c)
	if claims == nil {
		return errors.Unauthorized("invalid token")
	}
	actorID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return errors.Unauthorized("invalid user id")
	}

	var deptID *uuid.UUID
	if raw := c.Query("department_id"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return errors.BadRequest("invalid department_id", nil)
		}
		deptID = &parsed
	}

	items, err := h.service.ListLecturers(c.UserContext(), actorID, claims.Role, deptID, c.Query("role"))
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"data":  items,
		"count": len(items),
	})
}

func (h *Handler) handleCreateLecturer(c *fiber.Ctx) error {
	claims := auth.GetClaimsFromContext(c)
	if claims == nil {
		return errors.Unauthorized("invalid token")
	}
	actorID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return errors.Unauthorized("invalid user id")
	}

	var req CreateLecturerRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	var deptID *uuid.UUID
	if req.DepartmentID != nil && *req.DepartmentID != "" {
		parsed, err := uuid.Parse(*req.DepartmentID)
		if err != nil {
			return errors.BadRequest("invalid department_id", nil)
		}
		deptID = &parsed
	}

	res, err := h.service.CreateLecturer(c.UserContext(), CreateLecturerInput{
		ActorID:      actorID,
		ActorRole:    claims.Role,
		FirstName:    req.FirstName,
		LastName:     req.LastName,
		OtherNames:   req.OtherNames,
		Email:        req.Email,
		Password:     req.Password,
		DepartmentID: deptID,
		Phone:        req.Phone,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

type AdminUpdateAcademicProfileRequest struct {
	FacultyID      string `json:"faculty_id" validate:"required,uuid"`
	DepartmentID   string `json:"department_id" validate:"required,uuid"`
	Level          int    `json:"level" validate:"required,min=100,max=900"`
	EnrollmentYear *int   `json:"enrollment_year" validate:"omitempty,min=1990,max=2100"`
}

func (h *Handler) handleAdminUpdateAcademicProfile(c *fiber.Ctx) error {
	claims := auth.GetClaimsFromContext(c)
	if claims == nil {
		return errors.Unauthorized("invalid token")
	}
	actorID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return errors.Unauthorized("invalid user id")
	}
	studentID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid user id", nil)
	}

	var req AdminUpdateAcademicProfileRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	facultyID, err := uuid.Parse(req.FacultyID)
	if err != nil {
		return errors.BadRequest("invalid faculty_id", nil)
	}
	deptID, err := uuid.Parse(req.DepartmentID)
	if err != nil {
		return errors.BadRequest("invalid department_id", nil)
	}

	res, err := h.service.AdminUpdateStudentAcademicProfile(c.UserContext(), AdminUpdateStudentProfileInput{
		ActorID:        actorID,
		ActorRole:      claims.Role,
		StudentID:      studentID,
		FacultyID:      facultyID,
		DepartmentID:   deptID,
		Level:          req.Level,
		EnrollmentYear: req.EnrollmentYear,
	})
	if err != nil {
		return err
	}
	return c.JSON(res)
}
