package attendance

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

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
	onCheckIn func(latency time.Duration)
}

func NewHandler(service *Service, onCheckIn func(latency time.Duration)) *Handler {
	return &Handler{service: service, onCheckIn: onCheckIn}
}

type OpenSessionRequest struct {
	DurationMins  *int32     `json:"duration_mins" validate:"omitempty,min=1,max=480"`
	LateAfterMins *int32     `json:"late_after_mins" validate:"omitempty,min=0,max=480"`
	CodeDigits    int        `json:"code_digits" validate:"omitempty,min=4,max=6"`
	ScheduledFor  *time.Time `json:"scheduled_for"`
}

type CheckInRequest struct {
	SessionCode     string     `json:"session_code" validate:"required,min=4,max=10"`
	VenueQRPayload  string     `json:"venue_qr_payload"`
	DeviceID        string     `json:"device_id" validate:"required,min=4,max=200"`
	Lat             *float64   `json:"lat"`
	Lng             *float64   `json:"lng"`
	Latitude        *float64   `json:"latitude"`
	Longitude       *float64   `json:"longitude"`
	ClientTimestamp *time.Time `json:"client_timestamp"`
	IdempotencyKey  string     `json:"idempotency_key"`
}

type ManualMarkEntry struct {
	StudentID string `json:"student_id" validate:"required,uuid"`
	Status    string `json:"status" validate:"required,oneof=PRESENT LATE EXCUSED ABSENT"`
	Reason    string `json:"reason"`
}

type ManualMarksRequest struct {
	Marks          []ManualMarkEntry `json:"marks" validate:"required,min=1,dive"`
	IdempotencyKey string            `json:"idempotency_key"`
}

type SpotCheckRequest struct {
	Count int32 `json:"count" validate:"omitempty,min=1,max=50"`
}

type SpotCheckResultEntry struct {
	StudentID     string `json:"student_id" validate:"required,uuid"`
	LedgerEntryID string `json:"ledger_entry_id" validate:"required,uuid"`
	Present       bool   `json:"present"`
	Reason        string `json:"reason"`
}

type SpotCheckResultRequest struct {
	Results []SpotCheckResultEntry `json:"results" validate:"required,min=1,dive"`
}

func (h *Handler) RegisterRoutes(protected fiber.Router, checkInRateLimiter fiber.Handler) {
	protected.Post("/classes/:id/sessions", rbac.RequirePermission(models.PermissionCreateAttendanceSession), h.handleOpenSession)
	protected.Get("/classes/:id/sessions", rbac.RequirePermission(models.PermissionReadAttendanceSession), h.handleListClassSessions)

	sessions := protected.Group("/sessions")
	sessions.Get("/:id", rbac.RequirePermission(models.PermissionReadAttendanceSession), h.handleGetSession)
	sessions.Get("/:id/live", rbac.RequirePermission(models.PermissionReadAttendanceSession), h.handleGetLive)
	sessions.Post("/:id/close", rbac.RequireAnyPermission(models.PermissionCreateAttendanceSession, models.PermissionCorrectAttendance), h.handleCloseSession)

	if checkInRateLimiter != nil {
		sessions.Post("/:id/check-in", checkInRateLimiter, rbac.RequirePermission(models.PermissionCheckIn), h.handleCheckIn)
	} else {
		sessions.Post("/:id/check-in", rbac.RequirePermission(models.PermissionCheckIn), h.handleCheckIn)
	}

	sessions.Post("/:id/manual-marks", rbac.RequirePermission(models.PermissionManualMark), h.handleManualMarks)
	sessions.Post("/:id/spot-check", rbac.RequirePermission(models.PermissionSpotCheck), h.handleSpotCheck)
	sessions.Post("/:id/spot-check/result", rbac.RequirePermission(models.PermissionSpotCheck), h.handleSpotCheckResult)

	protected.Get("/me/attendance", h.handleGetMyAttendance)
	protected.Get("/me/nearby-classes", h.handleGetNearbyClasses)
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

func (h *Handler) handleOpenSession(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	var req OpenSessionRequest
	if len(c.Body()) > 0 {
		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}
		if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
			return errors.ValidationError("validation failed", errs)
		}
	}

	res, err := h.service.OpenSession(c.UserContext(), OpenSessionInput{
		Actor:         actor,
		ClassID:       classID,
		DurationMins:  req.DurationMins,
		LateAfterMins: req.LateAfterMins,
		CodeDigits:    req.CodeDigits,
		ScheduledFor:  req.ScheduledFor,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleListClassSessions(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	classID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid class id", nil)
	}
	items, err := h.service.ListClassSessions(c.UserContext(), actor, classID)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": items, "count": len(items)})
}

func (h *Handler) handleGetSession(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	sessionID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid session id", nil)
	}
	res, err := h.service.GetSession(c.UserContext(), actor, sessionID)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleGetLive(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	sessionID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid session id", nil)
	}

	stats, err := h.service.GetLiveStats(c.UserContext(), actor, sessionID)
	if err != nil {
		return err
	}

	wantsSSE := strings.Contains(c.Get("Accept"), "text/event-stream") || c.Query("stream") == "true"
	if !wantsSSE {
		return c.JSON(stats)
	}

	c.Set("Content-Type", "text/event-stream")
	c.Set("Cache-Control", "no-cache")
	c.Set("Connection", "keep-alive")

	c.Context().SetBodyStreamWriter(func(w *bufio.Writer) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		send := func(st *LiveStatsDTO) error {
			b, _ := json.Marshal(st)
			if _, err := fmt.Fprintf(w, "event: live\ndata: %s\n\n", b); err != nil {
				return err
			}
			return w.Flush()
		}

		if err := send(stats); err != nil {
			return
		}
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cur, err := h.service.GetLiveStats(ctx, actor, sessionID)
				if err != nil {
					return
				}
				if err := send(cur); err != nil {
					return
				}
				if cur.Status == "CLOSED" {
					return
				}
			}
		}
	})
	return nil
}

func (h *Handler) handleCloseSession(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	sessionID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid session id", nil)
	}
	res, err := h.service.CloseSession(c.UserContext(), &actor, sessionID)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleCheckIn(c *fiber.Ctx) error {
	start := time.Now()
	defer func() {
		if h.onCheckIn != nil {
			h.onCheckIn(time.Since(start))
		}
	}()

	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	if actor.Role != models.RoleStudent {
		return errors.Forbidden("only students can submit check-ins")
	}
	sessionID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid session id", nil)
	}

	var req CheckInRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	idemKey := strings.TrimSpace(c.Get("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(req.IdempotencyKey)
	}

	lat := req.Lat
	if lat == nil {
		lat = req.Latitude
	}
	lng := req.Lng
	if lng == nil {
		lng = req.Longitude
	}

	res, err := h.service.CheckIn(c.UserContext(), CheckInInput{
		StudentID:       actor.UserID,
		SessionID:       sessionID,
		SessionCode:     req.SessionCode,
		VenueQRPayload:  req.VenueQRPayload,
		DeviceID:        req.DeviceID,
		Lat:             lat,
		Lng:             lng,
		ClientTimestamp: req.ClientTimestamp,
		IdempotencyKey:  idemKey,
	})
	if err != nil {
		return err
	}
	if replay, ok := res["idempotent_replay"].(bool); ok && replay {
		return c.Status(fiber.StatusOK).JSON(res)
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) handleManualMarks(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	sessionID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid session id", nil)
	}

	var req ManualMarksRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	items := make([]ManualMarkItem, 0, len(req.Marks))
	for _, m := range req.Marks {
		sid, err := uuid.Parse(m.StudentID)
		if err != nil {
			return errors.BadRequest("invalid student_id in marks", nil)
		}
		items = append(items, ManualMarkItem{
			StudentID: sid,
			Status:    m.Status,
			Reason:    m.Reason,
		})
	}

	idemKey := strings.TrimSpace(c.Get("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(req.IdempotencyKey)
	}

	res, err := h.service.ManualMarks(c.UserContext(), actor, sessionID, items, idemKey)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"session_id": sessionID.String(),
		"data":       res,
		"count":      len(res),
	})
}

func (h *Handler) handleSpotCheck(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	sessionID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid session id", nil)
	}
	var req SpotCheckRequest
	if len(c.Body()) > 0 {
		if err := c.BodyParser(&req); err != nil {
			return errors.BadRequest("invalid request body", nil)
		}
		if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
			return errors.ValidationError("validation failed", errs)
		}
	}

	items, err := h.service.SpotCheck(c.UserContext(), actor, sessionID, req.Count)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"session_id": sessionID.String(),
		"students":   items,
		"count":      len(items),
	})
}

func (h *Handler) handleSpotCheckResult(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	sessionID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return errors.BadRequest("invalid session id", nil)
	}
	var req SpotCheckResultRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	items := make([]SpotCheckResultItem, 0, len(req.Results))
	for _, r := range req.Results {
		sid, err := uuid.Parse(r.StudentID)
		if err != nil {
			return errors.BadRequest("invalid student_id", nil)
		}
		eid, err := uuid.Parse(r.LedgerEntryID)
		if err != nil {
			return errors.BadRequest("invalid ledger_entry_id", nil)
		}
		items = append(items, SpotCheckResultItem{
			StudentID:     sid,
			LedgerEntryID: eid,
			Present:       r.Present,
			Reason:        r.Reason,
		})
	}

	res, err := h.service.RecordSpotCheckResult(c.UserContext(), actor, sessionID, items)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleGetMyAttendance(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}

	var classID *uuid.UUID
	if raw := c.Query("class_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return errors.BadRequest("invalid class_id", nil)
		}
		classID = &id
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

	res, err := h.service.GetMyAttendance(c.UserContext(), actor.UserID, classID, cursor, limit)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleGetNearbyClasses(c *fiber.Ctx) error {
	actor, err := actorFromCtx(c)
	if err != nil {
		return err
	}
	if actor.Role != models.RoleStudent {
		return errors.Forbidden("only students can discover nearby classes")
	}

	latRaw := c.Query("lat")
	lngRaw := c.Query("lng")
	if latRaw == "" || lngRaw == "" {
		return errors.BadRequest("lat and lng query parameters are required", nil)
	}
	lat, err := strconv.ParseFloat(latRaw, 64)
	if err != nil || lat < -90 || lat > 90 {
		return errors.BadRequest("invalid lat (-90 to 90 expected)", nil)
	}
	lng, err := strconv.ParseFloat(lngRaw, 64)
	if err != nil || lng < -180 || lng > 180 {
		return errors.BadRequest("invalid lng (-180 to 180 expected)", nil)
	}

	discoveryRadiusM := 250.0
	if raw := c.Query("radius_m"); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 50 || v > 1000 {
			return errors.BadRequest("invalid radius_m (50 to 1000 expected)", nil)
		}
		discoveryRadiusM = v
	}

	items, err := h.service.GetNearbyClasses(c.UserContext(), actor.UserID, lat, lng, discoveryRadiusM)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"data":                items,
		"count":               len(items),
		"discovery_radius_m":  discoveryRadiusM,
	})
}
