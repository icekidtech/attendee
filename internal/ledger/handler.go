package ledger

import (
	"strconv"
	"time"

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

type CorrectEntryRequest struct {
	Status    string `json:"status" validate:"omitempty,oneof=PRESENT LATE EXCUSED ABSENT"`
	NewStatus string `json:"new_status" validate:"omitempty,oneof=PRESENT LATE EXCUSED ABSENT"`
	Reason    string `json:"reason" validate:"required,min=3,max=500"`
}

type VoidEntryRequest struct {
	Reason string `json:"reason" validate:"required,min=3,max=500"`
}

func (h *Handler) RegisterRoutes(protected fiber.Router) {
	protected.Post("/ledger/:entry_id/correct", rbac.RequirePermission(models.PermissionCorrectAttendance), h.handleCorrectEntry)
	protected.Post("/ledger/:entry_id/void", rbac.RequirePermission(models.PermissionVoidAttendance), h.handleVoidEntry)
	protected.Get("/sessions/:id/ledger", rbac.RequirePermission(models.PermissionReadAttendanceSession), h.handleGetSessionLedger)
	protected.Get("/audit/activity", rbac.RequirePermission(models.PermissionViewAudit), h.handleGetAuditActivity)
}

func actorFromContext(c *fiber.Ctx) (Actor, error) {
	claims := auth.GetClaimsFromContext(c)
	if claims == nil {
		return Actor{}, errors.Unauthorized("invalid token")
	}
	uid, err := uuid.Parse(claims.UserID)
	if err != nil {
		return Actor{}, errors.Unauthorized("invalid user id in token")
	}
	return Actor{UserID: uid, Role: claims.Role}, nil
}

func (h *Handler) handleCorrectEntry(c *fiber.Ctx) error {
	actor, err := actorFromContext(c)
	if err != nil {
		return err
	}
	entryID, err := uuid.Parse(c.Params("entry_id"))
	if err != nil {
		return errors.BadRequest("invalid entry_id", nil)
	}
	var req CorrectEntryRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}
	status := req.Status
	if status == "" {
		status = req.NewStatus
	}
	if status == "" {
		return errors.ValidationError("validation failed", []map[string]string{
			{"field": "status", "message": "status is required (PRESENT, LATE, EXCUSED, or ABSENT)"},
		})
	}

	entry, err := h.service.CorrectEntry(c.UserContext(), actor, entryID, status, req.Reason)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(entry)
}

func (h *Handler) handleVoidEntry(c *fiber.Ctx) error {
	actor, err := actorFromContext(c)
	if err != nil {
		return err
	}
	entryID, err := uuid.Parse(c.Params("entry_id"))
	if err != nil {
		return errors.BadRequest("invalid entry_id", nil)
	}
	var req VoidEntryRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	entry, err := h.service.VoidEntry(c.UserContext(), actor, entryID, req.Reason)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(entry)
}

func (h *Handler) handleGetSessionLedger(c *fiber.Ctx) error {
	actor, err := actorFromContext(c)
	if err != nil {
		return err
	}
	sessionID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid session id", nil)
	}

	var cursor *int64
	if raw := c.Query("cursor"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return errors.BadRequest("invalid cursor", nil)
		}
		cursor = &v
	}

	var limit int32 = 50
	if raw := c.Query("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			return errors.BadRequest("invalid limit", nil)
		}
		limit = int32(v)
	}

	verify := c.Query("verify") == "true" || c.Query("verify") == "1"

	result, err := h.service.ListSessionLedger(c.UserContext(), actor, sessionID, cursor, limit, verify)
	if err != nil {
		return err
	}
	return c.JSON(result)
}

func (h *Handler) handleGetAuditActivity(c *fiber.Ctx) error {
	actor, err := actorFromContext(c)
	if err != nil {
		return err
	}

	filter := AuditFilter{Limit: 50}
	if raw := c.Query("actor_id"); raw != "" {
		uid, err := uuid.Parse(raw)
		if err != nil {
			return errors.BadRequest("invalid actor_id", nil)
		}
		filter.ActorID = &uid
	}
	if raw := c.Query("entity"); raw != "" {
		filter.Entity = &raw
	}
	if raw := c.Query("entity_id"); raw != "" {
		uid, err := uuid.Parse(raw)
		if err != nil {
			return errors.BadRequest("invalid entity_id", nil)
		}
		filter.EntityID = &uid
	}
	if raw := c.Query("action"); raw != "" {
		filter.Action = &raw
	}
	if raw := c.Query("from"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return errors.BadRequest("invalid from timestamp (RFC3339 expected)", nil)
		}
		filter.From = &t
	}
	if raw := c.Query("to"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return errors.BadRequest("invalid to timestamp (RFC3339 expected)", nil)
		}
		filter.To = &t
	}
	if raw := c.Query("cursor"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return errors.BadRequest("invalid cursor", nil)
		}
		filter.CursorSeq = &v
	}
	if raw := c.Query("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			return errors.BadRequest("invalid limit", nil)
		}
		filter.Limit = int32(v)
	}

	result, err := h.service.ListAuditActivity(c.UserContext(), actor, filter)
	if err != nil {
		return err
	}
	return c.JSON(result)
}
