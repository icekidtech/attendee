package logger

import (
	"time"

	"github.com/gofiber/fiber/v2"
)

// HTTPMiddleware logs HTTP requests and responses
func HTTPMiddleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		startTime := time.Now()

		// Get request info
		method := c.Method()
		path := c.Path()
		query := c.Query("")
		userAgent := c.Get("User-Agent")
		requestID := c.Get("X-Request-ID")

		// Add request ID to context
		if requestID == "" {
			requestID = c.Locals("requestID").(string)
		}

		// Proceed with request
		err := c.Next()

		// Calculate latency
		latency := time.Since(startTime)
		latencyMs := float64(latency.Microseconds()) / 1000

		// Get response status
		statusCode := c.Response().StatusCode()

		// Log the request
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
	return "req-" + time.Now().Format("20060102150405-9999")
}
