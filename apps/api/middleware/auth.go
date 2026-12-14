package middleware

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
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

		if database.DB != nil {
			var u models.User
			if err := database.DB.Select("id, account_status").First(&u, "id = ?", claims.UserID).Error; err != nil {
				return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
					"error": "Account no longer exists",
				})
			}
			if u.AccountStatus == "disabled" || u.AccountStatus == "pending_deletion" {
				p := c.Path()
				allowed := p == "/api/auth/me" ||
					p == "/api/auth/logout" ||
					p == "/api/users/me/reactivate" ||
					p == "/api/users/me/delete/cancel"
				if !allowed {
					code := "account_disabled"
					msg := "Your account is disabled. Reactivate your account to continue."
					if u.AccountStatus == "pending_deletion" {
						code = "account_pending_deletion"
						msg = "Your account is scheduled for permanent deletion. Cancel deletion to continue."
					}
					return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
						"error": msg,
						"code":  code,
					})
				}
			}

			if claims.SessionID != "" {
				var rt models.RefreshToken
				if err := database.DB.Select("id, revoked, expires_at").First(&rt, "id = ? AND user_id = ?", claims.SessionID, claims.UserID).Error; err != nil || rt.Revoked || !time.Now().Before(rt.ExpiresAt) {
					return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
						"error": "Session has been signed out",
					})
				}
			}
		}

		c.Locals("user_id", claims.UserID)
		c.Locals("email", claims.Email)
		c.Locals("phone", claims.Phone)
		c.Locals("auth_method", claims.AuthMethod)
		c.Locals("provider", claims.Provider)
		c.Locals("session_id", claims.SessionID)

		return c.Next()
	}
}