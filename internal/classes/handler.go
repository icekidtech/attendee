package classes

import (
	"bytes"
	"io"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/ledger"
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

type CreateClassRequest struct {
	CourseID   string         `json:"course_id" validate:"required,uuid"`
	LecturerID string         `json:"lecturer_id" validate:"required,uuid"`
	VenueID    *string        `json:"venue_id" validate:"omitempty,uuid"`
	Title      *string        `json:"title" validate:"omitempty,max=200"`
	Semester   string         `json:"semester" validate:"required,min=1,max=50"`
	Schedule   []ScheduleSlot `json:"schedule" validate:"required,min=1"`
}

type UpdateClassRequest struct {
	LecturerID *string        `json:"lecturer_id" validate:"omitempty,uuid"`
	VenueID    *string        `json:"venue_id" validate:"omitempty,uuid"`
	Title      *string        `json:"title" validate:"omitempty,max=200"`
	Semester   *string        `json:"semester" validate:"omitempty,min=1,max=50"`
	Schedule   []ScheduleSlot `json:"schedule" validate:"omitempty,min=1"`
}

type EnrolRequest struct {
	StudentID  *string  `json:"student_id" validate:"omitempty,uuid"`
	StudentIDs []string `json:"student_ids" validate:"omitempty,dive,uuid"`
	MatricNos  []string `json:"matric_nos" validate:"omitempty,dive,min=3,max=50"`
	Emails     []string `json:"emails" validate:"omitempty,dive,email"`
	Reason     string   `json:"reason"`
}

type DropRequest struct {
	Reason string `json:"reason"`
}

func (h *Handler) RegisterRoutes(protected fiber.Router) {
	cg := protected.Group("/classes")
	cg.Get("", rbac.RequirePermission(models.PermissionReadClass), h.handleListClasses)
	cg.Post("", rbac.RequirePermission(models.PermissionCreateClass), h.handleCreateClass)
	cg.Get("/:id", rbac.RequirePermission(models.PermissionReadClass), h.handleGetClass)
	cg.Put("/:id", rbac.RequirePermission(models.PermissionUpdateClass), h.handleUpdateClass)

	cg.Get("/:id/enrolments", rbac.RequireAnyPermission(models.PermissionEnrolStudent, models.PermissionReadClass), h.handleListEnrolments)
	cg.Post("/:id/enrolments", rbac.RequirePermission(models.PermissionEnrolStudent), h.handleEnrolStudents)
	cg.Delete("/:id/enrolments/:student", rbac.RequirePermission(models.PermissionUnenrolStudent), h.handleDropStudent)
	cg.Post("/:id/enrolments/import", rbac.RequirePermission(models.PermissionEnrolStudent), h.handleImportEnrolments)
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

func (h *Handler) handleListClasses(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}

	var deptID, lectID, courseID *uuid.UUID
	if raw := c.Query("department_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return errors.BadRequest("invalid department_id", nil)
		}
		deptID = &id
	}
	if raw := c.Query("lecturer_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return errors.BadRequest("invalid lecturer_id", nil)
		}
		lectID = &id
	}
	if raw := c.Query("course_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return errors.BadRequest("invalid course_id", nil)
		}
		courseID = &id
	}
	var sem *string
	if raw := c.Query("semester"); raw != "" {
		sem = &raw
	}

	items, err := h.service.ListClasses(c.UserContext(), actor, deptID, lectID, courseID, sem)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": items, "count": len(items)})
}

func (h *Handler) handleGetClass(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	res, err := h.service.GetClass(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleCreateClass(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	var req CreateClassRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	courseID, err := uuid.Parse(req.CourseID)
	if err != nil {
		return errors.BadRequest("invalid course_id", nil)
	}
	lectID, err := uuid.Parse(req.LecturerID)
	if err != nil {
		return errors.BadRequest("invalid lecturer_id", nil)
	}
	var venueID *uuid.UUID
	if req.VenueID != nil && *req.VenueID != "" {
		parsed, err := uuid.Parse(*req.VenueID)
		if err != nil {
			return errors.BadRequest("invalid venue_id", nil)
		}
		venueID = &parsed
	}

	res, err := h.service.CreateClass(c.UserContext(), CreateClassInput{
		ActorID:    actor.UserID,
		ActorRole:  actor.Role,
		CourseID:   courseID,
		LecturerID: lectID,
		VenueID:    venueID,
		Title:      req.Title,
		Semester:   req.Semester,
		Schedule:   req.Schedule,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleUpdateClass(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	var req UpdateClassRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	var lectID, venueID *uuid.UUID
	if req.LecturerID != nil && *req.LecturerID != "" {
		id, err := uuid.Parse(*req.LecturerID)
		if err != nil {
			return errors.BadRequest("invalid lecturer_id", nil)
		}
		lectID = &id
	}
	if req.VenueID != nil && *req.VenueID != "" {
		id, err := uuid.Parse(*req.VenueID)
		if err != nil {
			return errors.BadRequest("invalid venue_id", nil)
		}
		venueID = &id
	}

	res, err := h.service.UpdateClass(c.UserContext(), UpdateClassInput{
		ActorID:    actor.UserID,
		ActorRole:  actor.Role,
		ClassID:    classID,
		LecturerID: lectID,
		VenueID:    venueID,
		Title:      req.Title,
		Semester:   req.Semester,
		Schedule:   req.Schedule,
	})
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleListEnrolments(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	history := c.Query("history") == "true" || c.Query("history") == "1"

	res, err := h.service.ListEnrolments(c.UserContext(), actor, classID, history)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": res})
}

func (h *Handler) handleEnrolStudents(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	var req EnrolRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	var ids []uuid.UUID
	if req.StudentID != nil && *req.StudentID != "" {
		id, err := uuid.Parse(*req.StudentID)
		if err != nil {
			return errors.BadRequest("invalid student_id", nil)
		}
		ids = append(ids, id)
	}
	for _, s := range req.StudentIDs {
		id, err := uuid.Parse(s)
		if err != nil {
			return errors.BadRequest("invalid student_id in student_ids", nil)
		}
		ids = append(ids, id)
	}
	identifiers := make([]string, 0, len(req.MatricNos)+len(req.Emails))
	identifiers = append(identifiers, req.MatricNos...)
	identifiers = append(identifiers, req.Emails...)
	if len(identifiers) > 0 {
		resolved, err := h.service.ResolveStudentIdentifiers(c.UserContext(), identifiers)
		if err != nil {
			return err
		}
		ids = append(ids, resolved...)
	}
	if len(ids) == 0 {
		return errors.BadRequest("one of student_id, student_ids, matric_nos or emails is required", nil)
	}

	res, err := h.service.EnrolStudents(c.UserContext(), actor, classID, ids, req.Reason)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleDropStudent(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	studentID, err := uuid.Parse(c.Params("student"))
	if err != nil {
		return errors.BadRequest("invalid student id", nil)
	}

	var req DropRequest
	_ = c.BodyParser(&req)

	if err := h.service.DropStudent(c.UserContext(), actor, classID, studentID, req.Reason); err != nil {
		return err
	}
	return c.JSON(fiber.Map{"message": "student dropped from class"})
}

func (h *Handler) handleImportEnrolments(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}

	var reader io.Reader
	if fileHeader, err := c.FormFile("file"); err == nil && fileHeader != nil {
		f, openErr := fileHeader.Open()
		if openErr != nil {
			return errors.BadRequest("failed to read uploaded CSV file", nil)
		}
		defer f.Close()
		reader = f
	} else {
		body := c.Body()
		if len(body) == 0 {
			return errors.BadRequest("CSV file ('file' form field) or raw CSV body is required", nil)
		}
		reader = bytes.NewReader(body)
	}

	res, err := h.service.ImportEnrolmentsCSV(c.UserContext(), actor, classID, reader)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}
