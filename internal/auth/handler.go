package auth

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/validation"
)

type Handler struct {
	service      *Service
	tokenManager *TokenManager
}

func NewHandler(service *Service, tm *TokenManager) *Handler {
	return &Handler{service: service, tokenManager: tm}
}

type SignupRequest struct {
	FirstName      string  `json:"first_name" validate:"required,min=2,max=100"`
	LastName       string  `json:"last_name" validate:"required,min=2,max=100"`
	OtherNames     *string `json:"other_names" validate:"omitempty,max=100"`
	Email          string  `json:"email" validate:"required,email"`
	Password       string  `json:"password" validate:"required,min=8,max=128"`
	MatricNo       *string `json:"matric_no" validate:"required,min=3,max=50"`
	EnrollmentYear *int    `json:"enrollment_year" validate:"omitempty,min=1990,max=2100"`
}

type LoginRequest struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" validate:"required"`
}

type LogoutRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type ForgotPasswordRequest struct {
	Email string `json:"email" validate:"required,email"`
}

type VerifyResetTokenRequest struct {
	Token string `json:"token" validate:"required"`
}

type ResetPasswordRequest struct {
	Token       string `json:"token" validate:"required"`
	NewPassword string `json:"new_password" validate:"required,min=8,max=128"`
}

type CreateInviteRequest struct {
	Email        string  `json:"email" validate:"required,email"`
	Role         string  `json:"role" validate:"required,oneof=HOD LECTURER"`
	DepartmentID *string `json:"department_id" validate:"omitempty,uuid"`
}

type AcceptInviteRequest struct {
	Token      string  `json:"token" validate:"required"`
	FirstName  string  `json:"first_name" validate:"required,min=2,max=100"`
	LastName   string  `json:"last_name" validate:"required,min=2,max=100"`
	OtherNames *string `json:"other_names" validate:"omitempty,max=100"`
	Password   string  `json:"password" validate:"required,min=8,max=128"`
	Phone      *string `json:"phone" validate:"omitempty,max=20"`
}

func (h *Handler) RegisterPublicRoutes(api fiber.Router, authRateLimiter fiber.Handler) {
	authGroup := api.Group("/auth")

	if authRateLimiter != nil {
		authGroup.Post("/signup", authRateLimiter, h.handleSignup)
		authGroup.Post("/login", authRateLimiter, h.handleLogin)
		authGroup.Post("/admin/login", authRateLimiter, h.handleAdminLogin)
		authGroup.Post("/forgot-password", authRateLimiter, h.handleForgotPassword)
		authGroup.Post("/password/request", authRateLimiter, h.handleForgotPassword)
	} else {
		authGroup.Post("/signup", h.handleSignup)
		authGroup.Post("/login", h.handleLogin)
		authGroup.Post("/admin/login", h.handleAdminLogin)
		authGroup.Post("/forgot-password", h.handleForgotPassword)
		authGroup.Post("/password/request", h.handleForgotPassword)
	}

	authGroup.Post("/refresh", h.handleRefresh)
	authGroup.Post("/logout", h.handleLogout)
	authGroup.Post("/reset-password", h.handleResetPassword)
	authGroup.Post("/password/reset", h.handleResetPassword)
	authGroup.Post("/password/verify", h.handleVerifyResetToken)
	authGroup.Post("/accept-invite", h.handleAcceptInvite)
}

func (h *Handler) HandleCreateInvite(c *fiber.Ctx) error {
	claims := GetClaimsFromContext(c)
	if claims == nil {
		return errors.Unauthorized("invalid token")
	}
	actorID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return errors.Unauthorized("invalid user id")
	}

	var req CreateInviteRequest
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

	res, err := h.service.CreateInvite(c.UserContext(), CreateInviteInput{
		ActorID:      actorID,
		ActorRole:    claims.Role,
		Email:        req.Email,
		Role:         models.UserRole(req.Role),
		DepartmentID: deptID,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(res)
}

func (h *Handler) HandleListInvites(c *fiber.Ctx) error {
	claims := GetClaimsFromContext(c)
	if claims == nil {
		return errors.Unauthorized("invalid token")
	}
	actorID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return errors.Unauthorized("invalid user id")
	}

	items, err := h.service.ListInvites(c.UserContext(), actorID, claims.Role)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"data":  items,
		"count": len(items),
	})
}

func (h *Handler) handleSignup(c *fiber.Ctx) error {
	var req SignupRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	userResp, tokens, err := h.service.SignupStudent(c.UserContext(), SignupInput{
		FirstName:      req.FirstName,
		LastName:       req.LastName,
		OtherNames:     req.OtherNames,
		Email:          req.Email,
		Password:       req.Password,
		MatricNo:       req.MatricNo,
		EnrollmentYear: req.EnrollmentYear,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"user":   userResp,
		"tokens": tokens,
	})
}

func (h *Handler) handleLogin(c *fiber.Ctx) error {
	var req LoginRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	userResp, tokens, err := h.service.Login(c.UserContext(), req.Email, req.Password, false)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"user":   userResp,
		"tokens": tokens,
	})
}

func (h *Handler) handleAdminLogin(c *fiber.Ctx) error {
	var req LoginRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	userResp, tokens, err := h.service.Login(c.UserContext(), req.Email, req.Password, true)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"user":   userResp,
		"tokens": tokens,
	})
}

func (h *Handler) handleRefresh(c *fiber.Ctx) error {
	var req RefreshRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	tokens, err := h.service.Refresh(c.UserContext(), req.RefreshToken)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"tokens": tokens,
	})
}

func (h *Handler) handleLogout(c *fiber.Ctx) error {
	var req LogoutRequest
	_ = c.BodyParser(&req)

	var uid *uuid.UUID
	authHeader := c.Get(AuthHeaderKey)
	if strings.HasPrefix(authHeader, BearerScheme+" ") {
		if claims, err := h.tokenManager.VerifyAccessToken(strings.TrimPrefix(authHeader, BearerScheme+" ")); err == nil {
			if parsed, err := uuid.Parse(claims.UserID); err == nil {
				uid = &parsed
			}
		}
	}

	if err := h.service.Logout(c.UserContext(), req.RefreshToken, uid); err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"message": "logged out successfully",
	})
}

func (h *Handler) handleForgotPassword(c *fiber.Ctx) error {
	var req ForgotPasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	if err := h.service.ForgotPassword(c.UserContext(), req.Email); err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"message": "If an account with this email exists, a password reset link has been sent.",
	})
}

func (h *Handler) handleVerifyResetToken(c *fiber.Ctx) error {
	var req VerifyResetTokenRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	res, err := h.service.VerifyResetToken(c.UserContext(), req.Token)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) handleResetPassword(c *fiber.Ctx) error {
	var req ResetPasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	if err := h.service.ResetPassword(c.UserContext(), req.Token, req.NewPassword); err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"message": "Password reset successfully. You can now login with your new password.",
	})
}

func (h *Handler) handleAcceptInvite(c *fiber.Ctx) error {
	var req AcceptInviteRequest
	if err := c.BodyParser(&req); err != nil {
		return errors.BadRequest("invalid request body", nil)
	}
	if errs, _ := validation.ValidateStruct(req); len(errs) > 0 {
		return errors.ValidationError("validation failed", errs)
	}

	userResp, tokens, err := h.service.AcceptInvite(c.UserContext(), AcceptInviteInput{
		Token:      req.Token,
		FirstName:  req.FirstName,
		LastName:   req.LastName,
		OtherNames: req.OtherNames,
		Password:   req.Password,
		Phone:      req.Phone,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"user":   userResp,
		"tokens": tokens,
	})
}
