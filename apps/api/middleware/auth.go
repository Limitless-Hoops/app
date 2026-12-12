package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/limitless-hoops/api/auth"
)

// Protected verifies a locally-signed access token (HS256) and attaches the
// caller's identity to the request context. There is no external key fetch:
// tokens are verified with the same secret used to sign them.
func Protected() fiber.Handler {
	return func(c *fiber.Ctx) error {
		authHeader := c.Get("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Missing or invalid authorization header",
			})
		}

		tokenString := strings.TrimPrefix(authHeader, "Bearer ")

		claims, err := auth.ParseAccessToken(tokenString)
		if err != nil {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error":   "Invalid token",
				"details": err.Error(),
			})
		}

		c.Locals("user_id", claims.UserID)
		c.Locals("email", claims.Email)
		c.Locals("phone", claims.Phone)
		c.Locals("auth_method", claims.AuthMethod)
		c.Locals("provider", claims.Provider)

		return c.Next()
	}
}