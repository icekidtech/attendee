package errors

import (
	"github.com/gofiber/fiber/v2"
)

type ErrorCode string

const (
	CodeBadRequest    ErrorCode = "bad_request"
	CodeUnauthorized  ErrorCode = "unauthorized"
	CodeForbidden     ErrorCode = "forbidden"
	CodeNotFound      ErrorCode = "not_found"
	CodeConflict      ErrorCode = "conflict"
	CodeValidation    ErrorCode = "validation_error"
	CodeInternalError ErrorCode = "internal_error"
	CodeDatabaseError ErrorCode = "database_error"
	CodeUnprocessable ErrorCode = "unprocessable_entity"
	CodeTooManyReqs   ErrorCode = "too_many_requests"

	// Domain error codes (PRD Section 7 & 11)
	CodeBioIncomplete           ErrorCode = "bio_incomplete"
	CodeSessionClosed           ErrorCode = "session_closed"
	CodeOutsideWindow           ErrorCode = "outside_window"
	CodeNotEnrolled             ErrorCode = "not_enrolled"
	CodeAlreadyCheckedIn        ErrorCode = "already_checked_in"
	CodeInvalidSessionCode      ErrorCode = "invalid_session_code"
	CodeInvalidVenueQR          ErrorCode = "invalid_venue_qr"
	CodeOutsideVenueRadius      ErrorCode = "outside_venue_radius"
	CodeUnregisteredDevice      ErrorCode = "unregistered_device"
	CodeDeviceAlreadyUsed       ErrorCode = "device_already_used"
	CodeCorrectionWindowExpired ErrorCode = "correction_window_expired"
)

type APIError struct {
	Code    ErrorCode   `json:"code"`
	Message string      `json:"message"`
	Details interface{} `json:"details,omitempty"`
}

type CustomError struct {
	StatusCode int
	Err        *APIError
}

func (e *CustomError) Error() string {
	return e.Err.Message
}

func Custom(statusCode int, code ErrorCode, message string, details interface{}) *CustomError {
	return &CustomError{
		StatusCode: statusCode,
		Err: &APIError{
			Code:    code,
			Message: message,
			Details: details,
		},
	}
}

// Factory functions
func BadRequest(message string, details interface{}) *CustomError {
	return Custom(fiber.StatusBadRequest, CodeBadRequest, message, details)
}

func Unauthorized(message string) *CustomError {
	return Custom(fiber.StatusUnauthorized, CodeUnauthorized, message, nil)
}

func Forbidden(message string) *CustomError {
	return Custom(fiber.StatusForbidden, CodeForbidden, message, nil)
}

func NotFound(message string) *CustomError {
	return Custom(fiber.StatusNotFound, CodeNotFound, message, nil)
}

func Conflict(message string, details interface{}) *CustomError {
	return Custom(fiber.StatusConflict, CodeConflict, message, details)
}

func ValidationError(message string, details interface{}) *CustomError {
	return Custom(fiber.StatusBadRequest, CodeValidation, message, details)
}

func UnprocessableEntity(message string, details interface{}) *CustomError {
	return Custom(fiber.StatusUnprocessableEntity, CodeUnprocessable, message, details)
}

func TooManyRequests(message string) *CustomError {
	return Custom(fiber.StatusTooManyRequests, CodeTooManyReqs, message, nil)
}

func InternalError(message string) *CustomError {
	return Custom(fiber.StatusInternalServerError, CodeInternalError, message, nil)
}

func DatabaseError(message string) *CustomError {
	return Custom(fiber.StatusInternalServerError, CodeDatabaseError, message, nil)
}

// Error handler middleware
func Handler(c *fiber.Ctx, err error) error {
	if ce, ok := err.(*CustomError); ok {
		return c.Status(ce.StatusCode).JSON(ce.Err)
	}
	if e, ok := err.(*fiber.Error); ok {
		code := CodeInternalError
		switch e.Code {
		case fiber.StatusBadRequest:
			code = CodeBadRequest
		case fiber.StatusUnauthorized:
			code = CodeUnauthorized
		case fiber.StatusForbidden:
			code = CodeForbidden
		case fiber.StatusNotFound:
			code = CodeNotFound
		case fiber.StatusConflict:
			code = CodeConflict
		case fiber.StatusTooManyRequests:
			code = CodeTooManyReqs
		}
		return c.Status(e.Code).JSON(APIError{
			Code:    code,
			Message: e.Message,
		})
	}
	return c.Status(fiber.StatusInternalServerError).JSON(APIError{
		Code:    CodeInternalError,
		Message: err.Error(),
	})
}

// Wrap panics in a user-friendly error
func PanicHandler(c *fiber.Ctx, err interface{}) error {
	return c.Status(fiber.StatusInternalServerError).JSON(APIError{
		Code:    CodeInternalError,
		Message: "An unexpected error occurred",
	})
}
