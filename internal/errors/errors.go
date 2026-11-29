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

// Factory functions
func BadRequest(message string, details interface{}) *CustomError {
	return &CustomError{
		StatusCode: fiber.StatusBadRequest,
		Err: &APIError{
			Code:    CodeBadRequest,
			Message: message,
			Details: details,
		},
	}
}

func Unauthorized(message string) *CustomError {
	return &CustomError{
		StatusCode: fiber.StatusUnauthorized,
		Err: &APIError{
			Code:    CodeUnauthorized,
			Message: message,
		},
	}
}

func Forbidden(message string) *CustomError {
	return &CustomError{
		StatusCode: fiber.StatusForbidden,
		Err: &APIError{
			Code:    CodeForbidden,
			Message: message,
		},
	}
}

func NotFound(message string) *CustomError {
	return &CustomError{
		StatusCode: fiber.StatusNotFound,
		Err: &APIError{
			Code:    CodeNotFound,
			Message: message,
		},
	}
}

func Conflict(message string, details interface{}) *CustomError {
	return &CustomError{
		StatusCode: fiber.StatusConflict,
		Err: &APIError{
			Code:    CodeConflict,
			Message: message,
			Details: details,
		},
	}
}

func ValidationError(message string, details interface{}) *CustomError {
	return &CustomError{
		StatusCode: fiber.StatusBadRequest,
		Err: &APIError{
			Code:    CodeValidation,
			Message: message,
			Details: details,
		},
	}
}

func UnprocessableEntity(message string, details interface{}) *CustomError {
	return &CustomError{
		StatusCode: fiber.StatusUnprocessableEntity,
		Err: &APIError{
			Code:    CodeUnprocessable,
			Message: message,
			Details: details,
		},
	}
}

func InternalError(message string) *CustomError {
	return &CustomError{
		StatusCode: fiber.StatusInternalServerError,
		Err: &APIError{
			Code:    CodeInternalError,
			Message: message,
		},
	}
}

func DatabaseError(message string) *CustomError {
	return &CustomError{
		StatusCode: fiber.StatusInternalServerError,
		Err: &APIError{
			Code:    CodeDatabaseError,
			Message: message,
		},
	}
}

// Error handler middleware
func Handler(c *fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	message := "Internal server error"

	if e, ok := err.(*fiber.Error); ok {
		code = e.Code
		message = e.Message
	} else if ce, ok := err.(*CustomError); ok {
		code = ce.StatusCode
		return c.Status(code).JSON(ce.Err)
	} else {
		return c.Status(code).JSON(fiber.Map{
			"code":    "internal_error",
			"message": err.Error(),
		})
	}

	return c.Status(code).JSON(fiber.Map{
		"code":    "internal_error",
		"message": message,
	})
}

// Wrap panics in a user-friendly error
func PanicHandler(c *fiber.Ctx, err interface{}) error {
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
		"code":    "internal_error",
		"message": "An unexpected error occurred",
	})
}
