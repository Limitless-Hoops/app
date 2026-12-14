package handlers

import (
	"fmt"

	"github.com/gofiber/fiber/v2"
	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
	"gorm.io/gorm"
)

func countAlternativeLoginMethods(userID string, excludeConnIDs []string) int64 {
	// Primary login is email (plus verified primary phone when phone login is
	// enabled); any account with an active fallback method can disconnect OAuth.
	var primaryEmails int64
	database.DB.Model(&models.UserEmail{}).
		Where("user_id = ? AND is_primary = ?", userID, true).
		Count(&primaryEmails)

	var primaryPhones int64
	if isPhoneLoginEnabled() {
		database.DB.Model(&models.UserPhone{}).
			Where("user_id = ? AND is_primary = ? AND is_verified = ?", userID, true, true).
			Count(&primaryPhones)
	}

	var otherConnections int64
	q := database.DB.Model(&models.ConnectedAccount{}).
		Where("user_id = ? AND status = ? AND can_login = ?", userID, "active", true)
	if len(excludeConnIDs) > 0 {
		q = q.Where("id NOT IN ?", excludeConnIDs)
	}
	q.Count(&otherConnections)

	return primaryEmails + primaryPhones + otherConnections
}

func revokeAndConvertConnection(c *fiber.Ctx, userID string, conns []models.ConnectedAccount, provider string) error {
	if len(conns) > 0 {
		ids := make([]string, 0, len(conns))
		for _, conn := range conns {
			ids = append(ids, conn.ID)
		}
		if countAlternativeLoginMethods(userID, ids) == 0 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "You must have at least one verified email or another connected login provider before disconnecting this account.",
			})
		}

		// Best-effort upstream token revocation.
		if adapter, ok := oauthRegistry.Get(provider); ok {
			for _, conn := range conns {
				if tok, err := auth.DecryptToken(conn.AccessTokenEnc); err == nil && tok != "" {
					_ = adapter.RevokeToken(c.UserContext(), tok)
				}
			}
		}

		err := database.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Delete(&models.ConnectedAccount{}, "id IN ? AND user_id = ?", ids, userID).Error; err != nil {
				return err
			}
			return tx.Model(&models.UserEmail{}).
				Where("user_id = ? AND source_provider = ?", userID, provider).
				Update("source_provider", "manual").Error
		})
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to disconnect provider"})
		}
	} else {
		// Legacy fallback when no ConnectedAccount row exists for this provider.
		if countAlternativeLoginMethods(userID, nil) == 0 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "You must have at least one verified email or phone number to disconnect this provider.",
			})
		}
		if err := database.DB.Model(&models.UserEmail{}).
			Where("user_id = ? AND source_provider = ?", userID, provider).
			Update("source_provider", "manual").Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update provider email"})
		}
	}

	dispatchUserNotification(NotificationDispatchInput{
		UserID:      userID,
		Category:    "security",
		Priority:    "medium",
		Title:       fmt.Sprintf("%s account disconnected", oauthProviderLabel(provider)),
		Summary:     fmt.Sprintf("%s was removed from your connected sign-in methods.", oauthProviderLabel(provider)),
		ActionLabel: "Manage Connected Accounts",
		ActionHref:  "/account?tab=security&focus=linked-accounts",
	})

	return c.JSON(fiber.Map{
		"message": "Provider disconnected successfully from Limitless Hoops.",
	})
}

// DisconnectConnection handles DELETE /api/users/me/connections/:id (protected).
func DisconnectConnection(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	id := c.Params("id")
	var conn models.ConnectedAccount
	if err := database.DB.First(&conn, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Connected account not found"})
	}
	return revokeAndConvertConnection(c, userID, []models.ConnectedAccount{conn}, conn.Provider)
}

// DisconnectProvider handles POST /api/users/me/providers/:provider/disconnect (protected).
func DisconnectProvider(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}
	provider := c.Params("provider")
	if provider == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Provider is required"})
	}

	var conns []models.ConnectedAccount
	database.DB.Where("user_id = ? AND provider = ?", userID, provider).Find(&conns)
	return revokeAndConvertConnection(c, userID, conns, provider)
}
