package server

import (
	"sync/atomic"
	"time"

	"github.com/gofiber/fiber/v2"
)

type Metrics struct {
	requestsTotal    atomic.Int64
	errorsTotal      atomic.Int64
	checkinsTotal    atomic.Int64
	checkinLatencyNs atomic.Int64
	startTime        time.Time
}

func NewMetrics() *Metrics {
	return &Metrics{startTime: time.Now().UTC()}
}

func (m *Metrics) Middleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		m.requestsTotal.Add(1)
		err := c.Next()
		if err != nil || c.Response().StatusCode() >= 500 {
			m.errorsTotal.Add(1)
		}
		return err
	}
}

func (m *Metrics) RecordCheckIn(d time.Duration) {
	m.checkinsTotal.Add(1)
	m.checkinLatencyNs.Add(d.Nanoseconds())
}

func (m *Metrics) Handler() fiber.Handler {
	return func(c *fiber.Ctx) error {
		totalCheckins := m.checkinsTotal.Load()
		var avgCheckinMs float64
		if totalCheckins > 0 {
			avgCheckinMs = float64(m.checkinLatencyNs.Load()) / float64(totalCheckins) / 1e6
		}
		return c.JSON(fiber.Map{
			"uptime_seconds":     int64(time.Since(m.startTime).Seconds()),
			"requests_total":     m.requestsTotal.Load(),
			"errors_5xx_total":   m.errorsTotal.Load(),
			"checkins_total":     totalCheckins,
			"checkin_avg_ms":     avgCheckinMs,
		})
	}
}
