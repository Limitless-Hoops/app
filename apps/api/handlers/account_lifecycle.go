package handlers

import (
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
	"gorm.io/gorm"
)

const defaultAccountDeletionCooldownDays = 14

func accountDeletionCooldown() time.Duration {
	raw := strings.TrimSpace(os.Getenv("ACCOUNT_DELETION_COOLDOWN_DAYS"))
	if raw != "" {
		if days, err := strconv.Atoi(raw); err == nil && days >= 1 {
			return time.Duration(days) * 24 * time.Hour
		}
	}
	return defaultAccountDeletionCooldownDays * 24 * time.Hour
}

func accountDeletionCooldownDays() int {
	return int(accountDeletionCooldown() / (24 * time.Hour))
}

func revokeAllUserSessionsTx(tx *gorm.DB, userID string) error {
	return tx.Model(&models.RefreshToken{}).
		Where("user_id = ? AND revoked = ?", userID, false).
		UpdateColumn("revoked", true).Error
}

// DisableMyAccount handles POST /api/users/me/disable (protected).
// Temporarily pauses the account without voiding existing memberships or
// erasing household data, and signs out all active sessions.
func DisableMyAccount(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	var req struct {
		Confirmation string `json:"confirmation"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	if strings.TrimSpace(req.Confirmation) != "DISABLE" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": `Type "DISABLE" to confirm disabling your account.`})
	}

	now := time.Now().UTC()
	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.First(&user, "id = ?", userID).Error; err != nil {
			return fiber.NewError(fiber.StatusNotFound, "User not found")
		}
		if user.AccountStatus == "pending_deletion" {
			return fiber.NewError(fiber.StatusBadRequest, "Your account is already scheduled for deletion. Cancel deletion first if you want to disable it instead.")
		}
		if err := tx.Model(&user).Updates(map[string]interface{}{
			"account_status": "disabled",
			"disabled_at":    &now,
			"updated_at":     now,
		}).Error; err != nil {
			return err
		}
		return revokeAllUserSessionsTx(tx, userID)
	})
	if txErr != nil {
		return respondFiberError(c, txErr)
	}

	dispatchUserNotification(NotificationDispatchInput{
		UserID:          userID,
		Category:        "security",
		Priority:        "high",
		Title:           "Account disabled",
		Summary:         "Your Limitless Hoops account was disabled and signed out on all devices.",
		EmailActionHref: "/auth/login",
		AllowSMS:        true,
		HideFromBell:    true,
	})

	return c.JSON(fiber.Map{
		"ok":             true,
		"account_status": "disabled",
		"disabled_at":    now,
	})
}

// ScheduleMyAccountDeletion handles POST /api/users/me/delete (protected).
// Enforces a cooldown window before permanent erasure, revokes all active
// sessions, and notifies the account owner how to cancel before the purge date.
func ScheduleMyAccountDeletion(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	var req struct {
		Confirmation string `json:"confirmation"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	if strings.TrimSpace(req.Confirmation) != "DELETE" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": `Type "DELETE" to confirm scheduling account deletion.`})
	}

	now := time.Now().UTC()
	scheduledFor := now.Add(accountDeletionCooldown())
	cooldownDays := accountDeletionCooldownDays()

	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.First(&user, "id = ?", userID).Error; err != nil {
			return fiber.NewError(fiber.StatusNotFound, "User not found")
		}
		if err := tx.Model(&user).Updates(map[string]interface{}{
			"account_status":         "pending_deletion",
			"disabled_at":            nil,
			"deletion_requested_at":  &now,
			"deletion_scheduled_for": &scheduledFor,
			"updated_at":             now,
		}).Error; err != nil {
			return err
		}
		return revokeAllUserSessionsTx(tx, userID)
	})
	if txErr != nil {
		return respondFiberError(c, txErr)
	}

	dateLabel := scheduledFor.Format("Jan 2, 2006")
	dispatchUserNotification(NotificationDispatchInput{
		UserID:          userID,
		Category:        "security",
		Priority:        "high",
		Title:           "Account scheduled for permanent deletion",
		Summary:         "Your account was scheduled for permanent deletion on " + dateLabel + ". Permanent deletion voids all active memberships.",
		EmailActionHref: "/auth/login",
		AllowSMS:        true,
		HideFromBell:    true,
	})

	return c.JSON(fiber.Map{
		"ok":                     true,
		"account_status":         "pending_deletion",
		"deletion_requested_at":  now,
		"deletion_scheduled_for": scheduledFor,
		"cooldown_days":          cooldownDays,
	})
}

// ReactivateMyAccount handles POST /api/users/me/reactivate (protected).
// Restores a temporarily disabled account to active status.
func ReactivateMyAccount(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	var user models.User
	if err := database.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}
	if user.AccountStatus == "pending_deletion" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Your account is scheduled for deletion. Use cancel deletion to restore it.",
		})
	}

	now := time.Now().UTC()
	if err := database.DB.Model(&user).Updates(map[string]interface{}{
		"account_status": "active",
		"disabled_at":    nil,
		"updated_at":     now,
	}).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to reactivate account"})
	}

	_ = database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", userID)
	dispatchUserNotification(NotificationDispatchInput{
		UserID:      userID,
		Category:    "security",
		Priority:    "medium",
		Title:       "Account reactivated",
		Summary:     "Your Limitless Hoops account was reactivated and is active again.",
		ActionLabel: "View Your Activity",
		ActionHref:  "/account?tab=activity&focus=sessions",
	})

	return c.JSON(fiber.Map{
		"ok":   true,
		"user": user,
	})
}

// CancelMyAccountDeletion handles POST /api/users/me/delete/cancel (protected).
// Aborts a pending deletion within the cooldown window and restores active status.
func CancelMyAccountDeletion(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	var user models.User
	if err := database.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}
	if user.AccountStatus != "pending_deletion" {
		return c.JSON(fiber.Map{"ok": true, "user": user})
	}
	if user.DeletionScheduledFor != nil && !time.Now().UTC().Before(*user.DeletionScheduledFor) {
		if purgeErr := ExecuteAccountDeletion(userID); purgeErr != nil {
			log.Printf("lifecycle: failed purging expired user %s: %v", userID, purgeErr)
		}
		return c.Status(fiber.StatusGone).JSON(fiber.Map{
			"error": "The deletion cooldown has expired. Your account and its memberships have been permanently deleted.",
		})
	}

	now := time.Now().UTC()
	if err := database.DB.Model(&user).Updates(map[string]interface{}{
		"account_status":         "active",
		"deletion_requested_at":  nil,
		"deletion_scheduled_for": nil,
		"updated_at":             now,
	}).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to cancel account deletion"})
	}

	_ = database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", userID)
	dispatchUserNotification(NotificationDispatchInput{
		UserID:      userID,
		Category:    "security",
		Priority:    "medium",
		Title:       "Scheduled account deletion cancelled",
		Summary:     "Your account deletion request was cancelled and your household access remains active.",
		ActionLabel: "View Your Activity",
		ActionHref:  "/account?tab=activity&focus=sessions",
	})

	return c.JSON(fiber.Map{
		"ok":   true,
		"user": user,
	})
}

// enforceExpiredDeletion checks whether a user's cooldown has elapsed and
// executes permanent deletion immediately if so. Returns true if purged.
func enforceExpiredDeletion(user models.User) bool {
	if user.AccountStatus != "pending_deletion" || user.DeletionScheduledFor == nil {
		return false
	}
	if time.Now().UTC().Before(*user.DeletionScheduledFor) {
		return false
	}
	if err := ExecuteAccountDeletion(user.ID); err != nil {
		log.Printf("lifecycle: failed purging expired deletion for %s: %v", user.ID, err)
		return false
	}
	return true
}

// ExecuteAccountDeletion permanently deletes a user, their household links,
// contacts, and orphaned dependents, and voids any active memberships so they
// cannot be recovered without creating a new account and purchasing again.
func ExecuteAccountDeletion(userID string) error {
	if database.DB == nil || strings.TrimSpace(userID) == "" {
		return nil
	}

	nowISO := time.Now().UTC().Format(time.RFC3339)

	return database.DB.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.First(&user, "id = ?", userID).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return nil
			}
			return err
		}

		var emailRows []models.UserEmail
		tx.Select("id").Where("user_id = ?", userID).Find(&emailRows)
		var phoneRows []models.UserPhone
		tx.Select("id").Where("user_id = ?", userID).Find(&phoneRows)
		targetIDs := make([]string, 0, len(emailRows)+len(phoneRows))
		for _, e := range emailRows {
			targetIDs = append(targetIDs, e.ID)
		}
		for _, p := range phoneRows {
			targetIDs = append(targetIDs, p.ID)
		}

		var hh models.Household
		hasHH := tx.Where("owner_id = ?", userID).First(&hh).Error == nil

		var playerIDs []string
		if hasHH {
			var hpRows []models.HouseholdPlayer
			tx.Select("player_id").Where("household_id = ?", hh.ID).Find(&hpRows)
			for _, hp := range hpRows {
				playerIDs = append(playerIDs, hp.PlayerID)
			}

			var ctRows []models.HouseholdContact
			tx.Select("id").Where("household_id = ?", hh.ID).Find(&ctRows)
			for _, ct := range ctRows {
				targetIDs = append(targetIDs, ct.ID)
			}
		}

		// Void all memberships associated with this user's dependents or Stripe customer.
		voidUpdates := map[string]interface{}{
			"membership_status": "voided",
			"payment_status":    "voided",
			"cancelled_at":      nowISO,
			"parent_name":       "[Deleted Account]",
			"parent_email":      "",
			"notes":             "Voided due to permanent account deletion",
		}
		if len(playerIDs) > 0 {
			if err := tx.Model(&models.Membership{}).
				Where("person_id IN ?", playerIDs).
				Updates(voidUpdates).Error; err != nil {
				return err
			}
		}
		if strings.TrimSpace(user.StripeCustomerID) != "" {
			if err := tx.Model(&models.Membership{}).
				Where("stripe_customer_id = ?", user.StripeCustomerID).
				Updates(voidUpdates).Error; err != nil {
				return err
			}
		}

		if hasHH {
			if err := tx.Where("household_id = ?", hh.ID).Delete(&models.PlayerEmergencyContact{}).Error; err != nil {
				return err
			}
			if err := tx.Where("household_id = ?", hh.ID).Delete(&models.PersonRelationship{}).Error; err != nil {
				return err
			}
			if len(playerIDs) > 0 {
				if err := tx.Where("player_id IN ?", playerIDs).Delete(&models.HouseholdContactPlayer{}).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("household_id = ?", hh.ID).Delete(&models.HouseholdContact{}).Error; err != nil {
				return err
			}
			if err := tx.Where("household_id = ?", hh.ID).Delete(&models.HouseholdPlayer{}).Error; err != nil {
				return err
			}
			if err := tx.Where("id = ?", hh.ID).Delete(&models.Household{}).Error; err != nil {
				return err
			}

			for _, pid := range playerIDs {
				var remainingLinks int64
				tx.Model(&models.HouseholdPlayer{}).Where("player_id = ?", pid).Count(&remainingLinks)
				if remainingLinks == 0 {
					_ = tx.Where("player_id = ?", pid).Delete(&models.PlayerContact{}).Error
					if err := tx.Where("id = ?", pid).Delete(&models.Player{}).Error; err != nil {
						return err
					}
				}
			}
		}

		if len(targetIDs) > 0 {
			_ = tx.Where("target_id IN ?", targetIDs).Delete(&models.ContactVerification{}).Error
		}
		for _, model := range []interface{}{
			&models.NotificationPreference{},
			&models.NotificationFeedState{},
			&models.NotificationEvent{},
			&models.RecoveryCode{},
			&models.RecoveryChallenge{},
			&models.RecoveryRequest{},
			&models.ConnectedAccount{},
			&models.RefreshToken{},
			&models.UserEmail{},
			&models.UserPhone{},
		} {
			if err := tx.Where("user_id = ?", userID).Delete(model).Error; err != nil {
				return err
			}
		}

		return tx.Where("id = ?", userID).Delete(&models.User{}).Error
	})
}

// PurgeExpiredAccountDeletions finds all accounts whose deletion cooldown has
// elapsed and permanently deletes them.
func PurgeExpiredAccountDeletions() int {
	if database.DB == nil {
		return 0
	}
	var users []models.User
	database.DB.Select("id").
		Where("account_status = ? AND deletion_scheduled_for IS NOT NULL AND deletion_scheduled_for <= ?", "pending_deletion", time.Now().UTC()).
		Find(&users)

	purged := 0
	for _, u := range users {
		if err := ExecuteAccountDeletion(u.ID); err != nil {
			log.Printf("lifecycle: purge failed for user %s: %v", u.ID, err)
			continue
		}
		purged++
		log.Printf("lifecycle: permanently purged expired account %s", u.ID)
	}
	return purged
}

// StartAccountDeletionSweeper runs an immediate purge check and schedules
// periodic background sweeps so expired deletions execute even without logins.
func StartAccountDeletionSweeper(interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	go func() {
		PurgeExpiredAccountDeletions()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for range ticker.C {
			PurgeExpiredAccountDeletions()
		}
	}()
}
