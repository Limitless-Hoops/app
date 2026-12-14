package middleware

import (
	"crypto/subtle"
	"os"
	"strings"

	"github.com/gofiber/fiber/v2"
)

const minAdminSecretLength = 16

// AdminSecretRequired protects internal staff/CLI endpoints (such as Tier 3
// account recovery ticket review) with a constant-time X-Admin-Secret check.
// Fails closed when ADMIN_API_SECRET is not configured.
func AdminSecretRequired() fiber.Handler {
	return func(c *fiber.Ctx) error {
		expected := strings.TrimSpace(os.Getenv("ADMIN_API_SECRET"))
		if len(expected) < minAdminSecretLength {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"error": "Admin API secret is not configured on the server",
			})
		}
		provided := strings.TrimSpace(c.Get("X-Admin-Secret"))
		if len(provided) == 0 || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Invalid or missing admin credentials",
			})
		}
		return c.Next()
	}
}
