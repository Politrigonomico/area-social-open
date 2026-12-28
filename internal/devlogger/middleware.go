// Package devlogger - Fiber middleware that feeds the in-memory dev logger.
package devlogger

import (
	"time"

	"github.com/gofiber/fiber/v2"
)

// Middleware returns a Fiber middleware that logs every HTTP request to the dev logger.
// It should be registered AFTER the auth middleware so we can capture the user email.
func Middleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		start := time.Now()

		// Continue request chain
		err := c.Next()

		latency := time.Since(start)

		// Capture user email if authenticated
		userEmail := ""
		if u, ok := c.Locals("UserEmail").(string); ok {
			userEmail = u
		}

		// Capture error string
		errStr := ""
		if err != nil {
			errStr = err.Error()
		}

		Logger.LogRequest(RequestEntry{
			Timestamp:  start,
			Method:     c.Method(),
			Path:       c.Path(),
			StatusCode: c.Response().StatusCode(),
			Latency:    latency,
			IP:         c.IP(),
			UserAgent:  c.Get("User-Agent"),
			UserEmail:  userEmail,
			Error:      errStr,
		})

		return err
	}
}
