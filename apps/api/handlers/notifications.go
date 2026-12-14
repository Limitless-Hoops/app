package handlers

import (
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var defaultNotificationCategories = []string{"billing", "events", "announcements", "security"}
var contactNotificationCategories = []string{"billing", "events", "announcements"}

func channelOfTargetType(targetType string) string {
	switch targetType {
	case "email", "contact_email":
		return "email"
	case "phone", "contact_phone":
		return "phone"
	default:
		return ""
	}
}

func targetTypesForChannel(channel string) []string {
	if channel == "email" {
		return []string{"email", "contact_email"}
	}
	if channel == "phone" {
		return []string{"phone", "contact_phone"}
	}
	return nil
}

func categoryChannelLimit(category string) int {
	switch category {
	case "billing":
		return 2
	case "events", "announcements":
		return 5
	default:
		return 0
	}
}

func countEnabledForCategoryChannel(tx *gorm.DB, userID, category, channel, excludePrefID string) int64 {
	types := targetTypesForChannel(channel)
	if len(types) == 0 {
		return 0
	}
	q := tx.Model(&models.NotificationPreference{}).
		Where("user_id = ? AND category = ? AND target_type IN ? AND enabled = ?", userID, category, types, true)
	if excludePrefID != "" {
		q = q.Where("id <> ?", excludePrefID)
	}
	var count int64
	q.Count(&count)
	return count
}

// ensureNotificationPrefsForTargetTx idempotently creates missing notification
// preference rows for an owner email/phone or household contact email/phone.
func ensureNotificationPrefsForTargetTx(tx *gorm.DB, userID, targetType, targetID string) error {
	if userID == "" || targetType == "" || targetID == "" {
		return nil
	}

	categories := defaultNotificationCategories
	isContact := targetType == "contact_email" || targetType == "contact_phone"
	if isContact {
		categories = contactNotificationCategories
	}

	var existing []models.NotificationPreference
	if err := tx.Select("category").
		Where("user_id = ? AND target_type = ? AND target_id = ?", userID, targetType, targetID).
		Find(&existing).Error; err != nil {
		return err
	}
	have := make(map[string]struct{}, len(existing))
	for _, p := range existing {
		have[p.Category] = struct{}{}
	}

	channel := channelOfTargetType(targetType)
	for _, cat := range categories {
		if _, ok := have[cat]; ok {
			continue
		}
		enabled := true
		if isContact && cat == "billing" {
			// Billing is capped at 2 per channel and should be opted-in explicitly for contacts.
			enabled = false
		} else if limit := categoryChannelLimit(cat); limit > 0 && channel != "" {
			if countEnabledForCategoryChannel(tx, userID, cat, channel, "") >= int64(limit) {
				enabled = false
			}
		}

		if err := tx.Model(&models.NotificationPreference{}).
			Clauses(clause.OnConflict{DoNothing: true}).
			Create(map[string]interface{}{
				"id":          uuid.New().String(),
				"user_id":     userID,
				"target_id":   targetID,
				"target_type": targetType,
				"category":    cat,
				"enabled":     enabled,
			}).Error; err != nil {
			return err
		}
	}
	return nil
}

// ensureAllNotificationPrefsForUser initializes missing notification preference rows
// for all verified owner emails/phones and household contacts owned by userID.
func ensureAllNotificationPrefsForUser(tx *gorm.DB, userID string) map[string]models.HouseholdContact {
	contactMap := make(map[string]models.HouseholdContact)
	if tx == nil || userID == "" {
		return contactMap
	}

	var verifiedEmails []models.UserEmail
	_ = tx.Where("user_id = ? AND is_verified = ?", userID, true).Find(&verifiedEmails).Error
	for _, ue := range verifiedEmails {
		_ = ensureNotificationPrefsForTargetTx(tx, userID, "email", ue.ID)
	}
	var verifiedPhones []models.UserPhone
	_ = tx.Where("user_id = ? AND is_verified = ?", userID, true).Find(&verifiedPhones).Error
	for _, up := range verifiedPhones {
		_ = ensureNotificationPrefsForTargetTx(tx, userID, "phone", up.ID)
	}

	var hh models.Household
	if err := tx.Select("id").Where("owner_id = ?", userID).First(&hh).Error; err == nil {
		var contacts []models.HouseholdContact
		_ = tx.Where("household_id = ?", hh.ID).Order("created_at ASC").Find(&contacts).Error
		for _, ct := range contacts {
			contactMap[ct.ID] = ct
			if ct.Email != "" {
				_ = ensureNotificationPrefsForTargetTx(tx, userID, "contact_email", ct.ID)
			}
			if ct.Phone != "" {
				_ = ensureNotificationPrefsForTargetTx(tx, userID, "contact_phone", ct.ID)
			}
		}
	}
	return contactMap
}

// NotificationPreferenceEnriched adds contact label and value for display in the UI.
type NotificationPreferenceEnriched struct {
	models.NotificationPreference
	ContactName  string `json:"contact_name,omitempty"`
	ContactLabel string `json:"contact_label"`
	ContactValue string `json:"contact_value"` // email address or phone number
	IsPrimary    bool   `json:"is_primary"`
}

func GetMyNotifications(c *fiber.Ctx) error {

	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	// Ensure every verified owner email/phone and household contact has preference rows.
	contactMap := ensureAllNotificationPrefsForUser(database.DB, userID)

	var prefs []models.NotificationPreference
	if err := database.DB.Where("user_id = ?", userID).Order("target_type ASC, target_id ASC, category ASC").Find(&prefs).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch preferences"})
	}

	// Build enriched response by joining contact details
	enriched := make([]NotificationPreferenceEnriched, 0, len(prefs))
	for _, pref := range prefs {
		row := NotificationPreferenceEnriched{NotificationPreference: pref}
		switch pref.TargetType {
		case "email":
			var ue models.UserEmail
			if err := database.DB.First(&ue, "id = ?", pref.TargetID).Error; err == nil {
				row.ContactLabel = ue.Label
				row.ContactValue = ue.Email
				row.IsPrimary = ue.IsPrimary
			}
		case "phone":
			var up models.UserPhone
			if err := database.DB.First(&up, "id = ?", pref.TargetID).Error; err == nil {
				row.ContactLabel = up.Label
				row.ContactValue = up.Phone
				row.IsPrimary = up.IsPrimary
			}
		case "contact_email":
			ct, ok := contactMap[pref.TargetID]
			if !ok || ct.Email == "" {
				continue
			}
			row.ContactName = ct.FirstName + " " + ct.LastName
			row.ContactLabel = "Household Contact"
			row.ContactValue = ct.Email
		case "contact_phone":
			ct, ok := contactMap[pref.TargetID]
			if !ok || ct.Phone == "" {
				continue
			}
			row.ContactName = ct.FirstName + " " + ct.LastName
			row.ContactLabel = "Household Contact"
			row.ContactValue = ct.Phone
		}
		enriched = append(enriched, row)
	}

	return c.JSON(enriched)
}

type UpdateNotificationRequest struct {
	Enabled bool `json:"enabled"`
}

func UpdateNotificationPreference(c *fiber.Ctx) error {

	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	id := c.Params("id")
	var pref models.NotificationPreference
	if err := database.DB.Where("id = ? AND user_id = ?", id, userID).First(&pref).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Preference not found"})
	}

	var req UpdateNotificationRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	// Business rule: security notifications cannot be disabled on the primary contact
	if pref.Category == "security" && !req.Enabled {
		// Check if the target contact is primary
		isPrimary := false
		switch pref.TargetType {
		case "email":
			var ue models.UserEmail
			if err := database.DB.First(&ue, "id = ?", pref.TargetID).Error; err == nil {
				isPrimary = ue.IsPrimary
			}
		case "phone":
			var up models.UserPhone
			if err := database.DB.First(&up, "id = ?", pref.TargetID).Error; err == nil {
				isPrimary = up.IsPrimary
			}
		}
		if isPrimary {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Security notifications cannot be disabled on your primary contact",
			})
		}
	}

	// Enforce per-category, per-channel limits across the household to prevent notification cost sprawl.
	if req.Enabled {
		limit := categoryChannelLimit(pref.Category)
		channel := channelOfTargetType(pref.TargetType)
		if limit > 0 && channel != "" {
			if countEnabledForCategoryChannel(database.DB, userID, pref.Category, channel, pref.ID) >= int64(limit) {
				channelLabel := "email addresses"
				if channel == "phone" {
					channelLabel = "phone numbers"
				}
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": fmt.Sprintf("Limit reached: at most %d %s can receive %s notifications per account. Disable another one first.", limit, channelLabel, pref.Category),
				})
			}
		}
	}

	if err := database.DB.Model(&pref).Update("enabled", req.Enabled).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update preference"})
	}

	statusWord := "disabled"
	if req.Enabled {
		statusWord = "enabled"
	}
	catLabel := pref.Category
	if len(catLabel) > 0 {
		catLabel = strings.ToUpper(catLabel[:1]) + catLabel[1:]
	}
	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:   userID,
		Category: "account",
		Priority: "low",
		Title:    "Notification preferences updated",
		Summary:  fmt.Sprintf("%s notifications %s.", catLabel, statusWord),
	})

	return c.JSON(fiber.Map{"message": "Preference updated", "enabled": req.Enabled})
}
