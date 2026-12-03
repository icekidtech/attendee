package logger

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/icekidtech/attendee/internal/errors"
)

// HTTPMiddleware logs HTTP requests and responses
func HTTPMiddleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		startTime := time.Now()

		method := c.Method()
		path := c.Path()
		query := string(c.Request().URI().QueryString())
		userAgent := c.Get("User-Agent")
		requestID := c.Get("X-Request-ID")

		if requestID == "" {
			if id, ok := c.Locals("requestID").(string); ok {
				requestID = id
			}
		}

		err := c.Next()

		latency := time.Since(startTime)
		latencyMs := float64(latency.Microseconds()) / 1000
		// Get response status (account for errors before Fiber's ErrorHandler runs)
		statusCode := c.Response().StatusCode()
		if err != nil {
			if ce, ok := err.(*errors.CustomError); ok {
				statusCode = ce.StatusCode
			} else if fe, ok := err.(*fiber.Error); ok {
				statusCode = fe.Code
			} else if statusCode < 400 {
				statusCode = fiber.StatusInternalServerError
			}
		}

		args := []interface{}{
			"request_id", requestID,
			"method", method,
			"path", path,
			"status_code", statusCode,
			"latency_ms", latencyMs,
			"user_agent", userAgent,
		}

		if query != "" {
			args = append(args, "query", query)
		}

		if statusCode >= 500 {
			Get().Error("HTTP request", args...)
		} else if statusCode >= 400 {
			Get().Warn("HTTP request", args...)
		} else {
			Get().Info("HTTP request", args...)
		}

		return err
	}
}

// RequestIDMiddleware generates and adds request IDs
func RequestIDMiddleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		requestID := c.Get("X-Request-ID")
		if requestID == "" {
			requestID = generateRequestID()
		}

		c.Locals("requestID", requestID)
		c.Set("X-Request-ID", requestID)

		return c.Next()
	}
}

func generateRequestID() string {
	return uuid.NewString()
}
