package courses

import (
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
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

type CreateCourseRequest struct {
	DepartmentID           string `json:"department_id" validate:"required,uuid"`
	Code                   string `json:"code" validate:"required,min=2,max=20"`
	Title                  string `json:"title" validate:"required,min=2,max=200"`
	AttendanceThresholdPct *int32 `json:"attendance_threshold_pct" validate:"omitempty,min=0,max=100"`
	CountLateAsPresent     *bool  `json:"count_late_as_present"`
	CountExcusedAsPresent  *bool  `json:"count_excused_as_present"`
}

type UpdateCourseRequest struct {
	Code                   string `json:"code" validate:"required,min=2,max=20"`
	Title                  string `json:"title" validate:"required,min=2,max=200"`
	AttendanceThresholdPct *int32 `json:"attendance_threshold_pct" validate:"omitempty,min=0,max=100"`
	CountLateAsPresent     *bool  `json:"count_late_as_present"`
	CountExcusedAsPresent  *bool  `json:"count_excused_as_present"`
}

func (h *Handler) RegisterRoutes(protected fiber.Router) {
	cg := protected.Group("/courses")
	cg.Get("", h.handleListCourses)
	cg.Get("/:id", h.handleGetCourse)
	cg.Post("", rbac.RequirePermission(models.PermissionCreateCourse), h.handleCreateCourse)
	cg.Put("/:id", rbac.RequirePermission(models.PermissionUpdateCourse), h.handleUpdateCourse)
	cg.Delete("/:id", rbac.RequirePermission(models.PermissionDeleteCourse), h.handleDeleteCourse)
}

func (h *Handler) handleListCourses(c *fiber.Ctx) error {
	var deptID *uuid.UUID
	if raw := c.Query("department_id"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return errors.BadRequest("invalid department_id", nil)
		}
		deptID = &parsed
	}
	items, err := h.service.ListCourses(c.UserContext(), deptID)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": items, "count": len(items)})
}

func (h *Handler) handleGetCourse(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid course id", nil)
	}
	res, err := h.service.GetCourse(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleCreateCourse(c *fiber.Ctx) error {
	claims := auth.GetClaimsFromContext(c)
	if claims == nil {
		return errors.Unauthorized("invalid token")
	}
	actorID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return errors.Unauthorized("invalid user id")
	}

	var req CreateCourseRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	deptID, err := uuid.Parse(req.DepartmentID)
	if err != nil {
		return errors.BadRequest("invalid department_id", nil)
	}

	res, err := h.service.CreateCourse(c.UserContext(), CreateCourseInput{
		ActorID:                actorID,
		ActorRole:              claims.Role,
		DepartmentID:           deptID,
		Code:                   req.Code,
		Title:                  req.Title,
		AttendanceThresholdPct: req.AttendanceThresholdPct,
		CountLateAsPresent:     req.CountLateAsPresent,
		CountExcusedAsPresent:  req.CountExcusedAsPresent,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleUpdateCourse(c *fiber.Ctx) error {
	claims := auth.GetClaimsFromContext(c)
	if claims == nil {
		return errors.Unauthorized("invalid token")
	}
	actorID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return errors.Unauthorized("invalid user id")
	}
	courseID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid course id", nil)
	}

	var req UpdateCourseRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	res, err := h.service.UpdateCourse(c.UserContext(), UpdateCourseInput{
		ActorID:                actorID,
		ActorRole:              claims.Role,
		CourseID:               courseID,
		Code:                   req.Code,
		Title:                  req.Title,
		AttendanceThresholdPct: req.AttendanceThresholdPct,
		CountLateAsPresent:     req.CountLateAsPresent,
		CountExcusedAsPresent:  req.CountExcusedAsPresent,
	})
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleDeleteCourse(c *fiber.Ctx) error {
	claims := auth.GetClaimsFromContext(c)
	if claims == nil {
		return errors.Unauthorized("invalid token")
	}
	actorID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return errors.Unauthorized("invalid user id")
	}
	courseID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid course id", nil)
	}

	if err := h.service.DeleteCourse(c.UserContext(), actorID, claims.Role, courseID); err != nil {
		return err
	}
	return c.JSON(fiber.Map{"message": "course deleted successfully"})
}
