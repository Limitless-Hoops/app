package handlers

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
	"gorm.io/gorm/clause"
)

// NotificationCenterItem represents an entry in the extensible top-bar
// Notification Bell feed and Account Settings recommendations panel.
type NotificationCenterItem struct {
	ID                string `json:"id"`
	Category          string `json:"category"`       // account | security | billing | events | announcements
	CategoryLabel     string `json:"category_label"` // Human-readable filter label
	Priority          string `json:"priority"`       // high (urgent) | medium (quiet) | low (one-time/quiet)
	Title             string `json:"title"`
	Summary           string `json:"summary"`      // Brief line shown in the bell popover
	Why               string `json:"why"`          // Detailed rationale shown in Account Settings
	ActionLabel       string `json:"action_label"` // Button CTA
	ActionHref        string `json:"action_href"`  // Deep link (/account?tab=...&focus=...)
	TabID             string `json:"tab_id,omitempty"`
	SettingID         string `json:"setting_id,omitempty"`
	ChannelsDelivered string `json:"channels_delivered,omitempty"`
	Dismissible       bool   `json:"dismissible"`
	OneTime           bool   `json:"one_time,omitempty"`
	Read              bool   `json:"read"`
	Dismissed         bool   `json:"dismissed"`
	CreatedAt         string `json:"created_at,omitempty"`
}

func evaluateAccountRecommendations(userID string) ([]NotificationCenterItem, error) {
	var user models.User
	if err := database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", userID).Error; err != nil {
		return nil, err
	}

	var hh models.Household
	hasHousehold := database.DB.
		Preload("Players.EmergencyContacts").
		Preload("Contacts").
		First(&hh, "owner_id = ?", userID).Error == nil

	var unusedRecoveryCount int64
	database.DB.Model(&models.RecoveryCode{}).
		Where("user_id = ? AND used_at IS NULL", userID).
		Count(&unusedRecoveryCount)

	var activeConns []models.ConnectedAccount
	database.DB.Where("user_id = ? AND status = ?", userID, "active").Find(&activeConns)
	linkedProviders := make(map[string]bool, len(activeConns))
	for _, c := range activeConns {
		linkedProviders[strings.ToLower(c.Provider)] = true
	}

	nowISO := time.Now().UTC().Format(time.RFC3339)
	items := make([]NotificationCenterItem, 0, 8)

	// 1. Primary email verified check (Urgent)
	var primaryEmail *models.UserEmail
	verifiedSecondaryCount := 0
	for i := range user.Emails {
		em := &user.Emails[i]
		if em.IsPrimary {
			primaryEmail = em
		} else if em.IsVerified && strings.TrimSpace(em.Email) != "" {
			verifiedSecondaryCount++
		}
	}
	for _, ph := range user.Phones {
		if !ph.IsPrimary && ph.IsVerified && strings.TrimSpace(ph.Phone) != "" {
			verifiedSecondaryCount++
		}
	}

	if primaryEmail == nil || !primaryEmail.IsVerified {
		items = append(items, NotificationCenterItem{
			ID:            "rec-verify-primary-email",
			Category:      "account",
			CategoryLabel: "Account",
			Priority:      "high",
			Title:         "Verify your primary email address",
			Summary:       "Confirm your main sign-in email so billing receipts and security alerts reach you reliably.",
			Why:           "A verified primary email ensures you can always receive sign-in codes, Stripe billing receipts, and critical account recovery alerts even if your phone number changes.",
			ActionLabel:   "Verify primary email",
			ActionHref:    "/account?tab=security&focus=emails",
			TabID:         "security",
			SettingID:     "emails",
			Dismissible:   false,
			CreatedAt:     nowISO,
		})
	}

	// 2. Household safety: dependents missing emergency contacts (Urgent)
	if hasHousehold && len(hh.Players) > 0 {
		missingECNames := make([]string, 0)
		for _, p := range hh.Players {
			if len(p.EmergencyContacts) == 0 {
				name := strings.TrimSpace(p.FirstName)
				if name == "" {
					name = "Dependent"
				}
				missingECNames = append(missingECNames, name)
			}
		}
		if len(missingECNames) > 0 {
			items = append(items, NotificationCenterItem{
				ID:            "rec-player-emergency-contact",
				Category:      "account",
				CategoryLabel: "Account",
				Priority:      "high",
				Title:         "Assign an emergency contact for your player",
				Summary:       fmt.Sprintf("%s still need%s a verified emergency contact for practice and game-day safety.", strings.Join(missingECNames, ", "), map[bool]string{true: "s", false: ""}[len(missingECNames) == 1]),
				Why:           "Coaches and Limitless Hoops staff rely on prioritized emergency contacts with verified phone numbers so an adult can always be reached quickly during clinics, leagues, or travel.",
				ActionLabel:   "Assign emergency contact",
				ActionHref:    "/account?tab=household&focus=dependents",
				TabID:         "household",
				SettingID:     "dependents",
				Dismissible:   false,
				CreatedAt:     nowISO,
			})
		}
	}

	// 3. Emergency recovery codes check (Urgent)
	if unusedRecoveryCount == 0 {
		items = append(items, NotificationCenterItem{
			ID:            "rec-emergency-recovery-codes",
			Category:      "account",
			CategoryLabel: "Account",
			Priority:      "high",
			Title:         "Generate emergency recovery codes",
			Summary:       "Save 8 single-use backup codes in case you lose access to your email, phone, and social logins.",
			Why:           "If you ever lose your phone number or primary email inbox at the same time, printable recovery codes let you restore household access immediately without waiting on manual staff review.",
			ActionLabel:   "Generate codes",
			ActionHref:    "/account?tab=security&focus=recovery-codes",
			TabID:         "security",
			SettingID:     "recovery-codes",
			Dismissible:   true,
			CreatedAt:     nowISO,
		})
	}

	// 4. Recommend at least one secondary email or phone number (Quiet persistent)
	if verifiedSecondaryCount == 0 {
		items = append(items, NotificationCenterItem{
			ID:            "rec-secondary-contact-method",
			Category:      "account",
			CategoryLabel: "Account",
			Priority:      "medium",
			Title:         "Add a secondary email or phone number",
			Summary:       "Keep at least one verified backup email or phone number on your account.",
			Why:           "A secondary email or phone number gives you a fast self-service way to recover your account if you lose your main inbox or number, and lets you route billing or schedule alerts to a second device.",
			ActionLabel:   "Add backup contact",
			ActionHref:    "/account?tab=security&focus=emails",
			TabID:         "security",
			SettingID:     "emails",
			Dismissible:   true,
			CreatedAt:     nowISO,
		})
	}

	// 5. Recommend adding at least one household contact other than themselves (Quiet persistent)
	if !hasHousehold || len(hh.Contacts) == 0 {
		items = append(items, NotificationCenterItem{
			ID:            "rec-add-household-contact",
			Category:      "account",
			CategoryLabel: "Account",
			Priority:      "medium",
			Title:         "Add another adult household contact",
			Summary:       "Add a spouse, co-parent, or trusted adult to your household.",
			Why:           "Adding another trusted adult ensures coaches and staff have someone else to call in an emergency, lets them receive schedule updates, and optionally allows them to help with account recovery.",
			ActionLabel:   "Add household contact",
			ActionHref:    "/account?tab=household&focus=household-contacts",
			TabID:         "household",
			SettingID:     "household-contacts",
			Dismissible:   true,
			CreatedAt:     nowISO,
		})
	} else {
		// Check for unverified household contact phones
		unverifiedNames := make([]string, 0)
		for _, ct := range hh.Contacts {
			if strings.TrimSpace(ct.Phone) != "" && !ct.PhoneVerified {
				name := strings.TrimSpace(ct.FirstName)
				if name == "" {
					name = "A household contact"
				}
				unverifiedNames = append(unverifiedNames, name)
			}
		}
		if len(unverifiedNames) > 0 {
			items = append(items, NotificationCenterItem{
				ID:            "rec-verify-household-contact-phone",
				Category:      "account",
				CategoryLabel: "Account",
				Priority:      "medium",
				Title:         "Verify a household contact's phone number",
				Summary:       fmt.Sprintf("Verify the phone number for %s so they can serve as an emergency or recovery contact.", strings.Join(unverifiedNames, ", ")),
				Why:           "Phone verification confirms we can reach your trusted adult contacts via SMS or call before they can be prioritized as an emergency contact or used for account recovery.",
				ActionLabel:   "Review contacts",
				ActionHref:    "/account?tab=household&focus=household-contacts",
				TabID:         "household",
				SettingID:     "household-contacts",
				Dismissible:   true,
				CreatedAt:     nowISO,
			})
		}
	}

	// 6. Personal info completeness check (Quiet persistent)
	if strings.TrimSpace(user.FirstName) == "" || strings.TrimSpace(user.LastName) == "" || strings.TrimSpace(user.DOB) == "" || strings.TrimSpace(user.Gender) == "" {
		items = append(items, NotificationCenterItem{
			ID:            "rec-complete-personal-info",
			Category:      "account",
			CategoryLabel: "Account",
			Priority:      "medium",
			Title:         "Complete your personal profile",
			Summary:       "Add your name, date of birth, and gender to unlock full household safety and recovery checks.",
			Why:           "Your profile details verify you meet the 18+ account holder requirement, identify your household during registration check-in, and enable self-service date-of-birth recovery verification.",
			ActionLabel:   "Update personal info",
			ActionHref:    "/account?tab=personal&focus=personal-info",
			TabID:         "personal",
			SettingID:     "personal-info",
			Dismissible:   true,
			CreatedAt:     nowISO,
		})
	}

	// 7. Unlinked social accounts (Quiet one-time suggestion)
	unlinkedLabels := make([]string, 0)
	for _, prov := range oauthRegistry.ListInfo() {
		if prov.Enabled && !linkedProviders[strings.ToLower(prov.ID)] {
			unlinkedLabels = append(unlinkedLabels, prov.Label)
		}
	}
	if len(unlinkedLabels) > 0 {
		items = append(items, NotificationCenterItem{
			ID:            "rec-link-social-accounts",
			Category:      "account",
			CategoryLabel: "Account",
			Priority:      "low",
			Title:         "Link a social login for faster sign-in",
			Summary:       fmt.Sprintf("You can connect %s for quick one-tap sign-in.", strings.Join(unlinkedLabels, ", ")),
			Why:           "Linking a social provider gives you a convenient one-tap sign-in option alongside your email or phone — completely optional, and you can disconnect it anytime.",
			ActionLabel:   "View linked accounts",
			ActionHref:    "/account?tab=security&focus=connections",
			TabID:         "security",
			SettingID:     "connections",
			Dismissible:   true,
			OneTime:       true,
			CreatedAt:     nowISO,
		})
	}

	return items, nil
}

func eventCategoryLabel(category string) string {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "security":
		return "Security"
	case "billing":
		return "Billing"
	case "account":
		return "Account"
	default:
		return "Account"
	}
}

func buildNotificationFeedForUser(userID string, includeDismissed bool, eventLimit ...int) ([]NotificationCenterItem, int, int, int, bool, error) {
	recItems, err := evaluateAccountRecommendations(userID)
	if err != nil {
		return nil, 0, 0, 0, false, err
	}

	var states []models.NotificationFeedState
	database.DB.Where("user_id = ?", userID).Find(&states)
	stateMap := make(map[string]models.NotificationFeedState, len(states))
	for _, s := range states {
		stateMap[s.NotificationID] = s
	}

	limit := 50
	if len(eventLimit) > 0 && eventLimit[0] > 0 {
		limit = eventLimit[0]
		if limit > 200 {
			limit = 200
		}
	}

	var totalBellEvents int64
	eventCountQ := database.DB.Model(&models.NotificationEvent{}).
		Where("user_id = ? AND show_in_bell = ?", userID, true)
	if !includeDismissed {
		eventCountQ = eventCountQ.Where("dismissed_at IS NULL")
	}
	eventCountQ.Count(&totalBellEvents)

	var events []models.NotificationEvent
	eventQ := database.DB.Where("user_id = ? AND show_in_bell = ?", userID, true)
	if !includeDismissed {
		eventQ = eventQ.Where("dismissed_at IS NULL")
	}
	eventQ.Order("created_at DESC").Limit(limit).Find(&events)

	var dismissedEventCount int64
	database.DB.Model(&models.NotificationEvent{}).
		Where("user_id = ? AND show_in_bell = ? AND dismissed_at IS NOT NULL", userID, true).
		Count(&dismissedEventCount)

	var unreadEventCount int64
	database.DB.Model(&models.NotificationEvent{}).
		Where("user_id = ? AND show_in_bell = ? AND dismissed_at IS NULL AND read_at IS NULL", userID, true).
		Count(&unreadEventCount)

	visibleHighRecs := make([]NotificationCenterItem, 0, len(recItems))
	visibleOtherRecs := make([]NotificationCenterItem, 0, len(recItems))
	unreadCount := int(unreadEventCount)
	accountRecCount := 0
	dismissedCount := int(dismissedEventCount)

	for _, item := range recItems {
		if st, ok := stateMap[item.ID]; ok {
			item.Read = st.ReadAt != nil
			item.Dismissed = st.DismissedAt != nil && item.Dismissible
		}
		if item.Dismissed {
			dismissedCount++
			if !includeDismissed {
				continue
			}
		} else {
			if !item.Read {
				unreadCount++
			}
			if item.Category == "account" && strings.HasPrefix(item.ID, "rec-") {
				accountRecCount++
			}
		}
		if item.Priority == "high" {
			visibleHighRecs = append(visibleHighRecs, item)
		} else {
			visibleOtherRecs = append(visibleOtherRecs, item)
		}
	}

	visibleEvents := make([]NotificationCenterItem, 0, len(events))
	for _, ev := range events {
		dismissed := ev.DismissedAt != nil
		read := ev.ReadAt != nil
		visibleEvents = append(visibleEvents, NotificationCenterItem{
			ID:                ev.ID,
			Category:          ev.Category,
			CategoryLabel:     eventCategoryLabel(ev.Category),
			Priority:          ev.Priority,
			Title:             ev.Title,
			Summary:           ev.Summary,
			ActionLabel:       ev.ActionLabel,
			ActionHref:        ev.ActionHref,
			ChannelsDelivered: ev.ChannelsDelivered,
			Dismissible:       true,
			Read:              read,
			Dismissed:         dismissed,
			CreatedAt:         ev.CreatedAt.UTC().Format(time.RFC3339),
		})
	}

	visible := make([]NotificationCenterItem, 0, len(visibleHighRecs)+len(visibleEvents)+len(visibleOtherRecs))
	visible = append(visible, visibleHighRecs...)
	visible = append(visible, visibleEvents...)
	visible = append(visible, visibleOtherRecs...)

	hasMore := int64(len(events)) < totalBellEvents
	return visible, unreadCount, accountRecCount, dismissedCount, hasMore, nil
}

func upsertFeedState(userID, notificationID string, setRead, setDismiss bool) error {
	now := time.Now()
	var existing models.NotificationFeedState
	err := database.DB.Where("user_id = ? AND notification_id = ?", userID, notificationID).First(&existing).Error
	if err == nil {
		updates := map[string]interface{}{"updated_at": now}
		if setRead && existing.ReadAt == nil {
			updates["read_at"] = &now
		}
		if setDismiss {
			updates["dismissed_at"] = &now
			if existing.ReadAt == nil {
				updates["read_at"] = &now
			}
		}
		return database.DB.Model(&existing).Updates(updates).Error
	}

	row := models.NotificationFeedState{
		ID:             uuid.New().String(),
		UserID:         userID,
		NotificationID: notificationID,
		UpdatedAt:      now,
	}
	if setRead || setDismiss {
		row.ReadAt = &now
	}
	if setDismiss {
		row.DismissedAt = &now
	}
	return database.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
}

// GetNotificationCenter handles GET /api/users/me/notifications/center (protected).
func GetNotificationCenter(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(string)
	if !ok || userID == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	includeDismissed := c.Query("include_dismissed") == "true"
	limit := 50
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		if parsed, parseErr := strconv.Atoi(rawLimit); parseErr == nil && parsed > 0 {
			limit = parsed
		}
	}
	items, unreadCount, accountRecCount, dismissedCount, hasMore, err := buildNotificationFeedForUser(userID, includeDismissed, limit)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load notifications"})
	}

	return c.JSON(fiber.Map{
		"items":                         items,
		"unread_count":                  unreadCount,
		"account_recommendations_count": accountRecCount,
		"dismissed_count":               dismissedCount,
		"has_more":                      hasMore,
	})
}

// MarkNotificationCenterRead handles POST /api/users/me/notifications/center/:id/read (protected).
func MarkNotificationCenterRead(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(string)
	if !ok || userID == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	notifID := strings.TrimSpace(c.Params("id"))
	if notifID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Notification id is required"})
	}

	if strings.HasPrefix(notifID, "evt-") {
		now := time.Now()
		res := database.DB.Model(&models.NotificationEvent{}).
			Where("id = ? AND user_id = ? AND read_at IS NULL", notifID, userID).
			UpdateColumn("read_at", &now)
		if res.Error != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update notification state"})
		}
		return c.JSON(fiber.Map{"ok": true})
	}

	// One-time suggestions auto-dismiss once the user interacts/reads them.
	alsoDismiss := notifID == "rec-link-social-accounts"
	if err := upsertFeedState(userID, notifID, true, alsoDismiss); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update notification state"})
	}
	return c.JSON(fiber.Map{"ok": true})
}

// MarkAllNotificationCenterRead handles POST /api/users/me/notifications/center/read-all (protected).
func MarkAllNotificationCenterRead(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(string)
	if !ok || userID == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	items, _, _, _, _, err := buildNotificationFeedForUser(userID, false)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load notifications"})
	}
	now := time.Now()
	database.DB.Model(&models.NotificationEvent{}).
		Where("user_id = ? AND dismissed_at IS NULL AND read_at IS NULL", userID).
		UpdateColumn("read_at", &now)
	for _, item := range items {
		if strings.HasPrefix(item.ID, "evt-") {
			continue
		}
		if !item.Read || item.OneTime {
			_ = upsertFeedState(userID, item.ID, true, item.OneTime)
		}
	}
	return c.JSON(fiber.Map{"ok": true})
}

// DismissNotificationCenterItem handles POST /api/users/me/notifications/center/:id/dismiss (protected).
func DismissNotificationCenterItem(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(string)
	if !ok || userID == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	notifID := strings.TrimSpace(c.Params("id"))
	if notifID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Notification id is required"})
	}

	if strings.HasPrefix(notifID, "evt-") {
		now := time.Now()
		database.DB.Model(&models.NotificationEvent{}).
			Where("id = ? AND user_id = ?", notifID, userID).
			Updates(map[string]interface{}{
				"dismissed_at": &now,
				"read_at":      &now,
			})
		return c.JSON(fiber.Map{"ok": true})
	}

	items, _, _, _, _, err := buildNotificationFeedForUser(userID, true)
	if err == nil {
		for _, item := range items {
			if item.ID == notifID && !item.Dismissible {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "This action item cannot be dismissed until completed"})
			}
		}
	}

	if err := upsertFeedState(userID, notifID, true, true); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to dismiss notification"})
	}
	return c.JSON(fiber.Map{"ok": true})
}

// RestoreNotificationCenterItems handles POST /api/users/me/notifications/center/restore (protected).
func RestoreNotificationCenterItems(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(string)
	if !ok || userID == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	database.DB.Model(&models.NotificationFeedState{}).
		Where("user_id = ?", userID).
		UpdateColumn("dismissed_at", nil)
	database.DB.Model(&models.NotificationEvent{}).
		Where("user_id = ?", userID).
		UpdateColumn("dismissed_at", nil)
	return c.JSON(fiber.Map{"ok": true})
}

// GetNotificationEvents handles GET /api/users/me/notifications/events (protected),
// returning persisted security, account, and billing activity logs for Your Activity.
func GetNotificationEvents(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(string)
	if !ok || userID == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	page, pageSize, offset, explicit := parsePaginationParams(c, 10, 50)
	category := strings.ToLower(strings.TrimSpace(c.Query("category")))

	q := database.DB.Model(&models.NotificationEvent{}).Where("user_id = ?", userID)
	if category == "security" || category == "billing" || category == "account" {
		q = q.Where("category = ?", category)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load notification activity"})
	}

	var events []models.NotificationEvent
	findQ := database.DB.Where("user_id = ?", userID)
	if category == "security" || category == "billing" || category == "account" {
		findQ = findQ.Where("category = ?", category)
	}
	if !explicit {
		pageSize = 25
		offset = 0
	}
	if err := findQ.Order("created_at DESC").Limit(pageSize).Offset(offset).Find(&events).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load notification activity"})
	}

	if !explicit {
		return c.JSON(events)
	}

	totalPages := totalPagesForCount(total, pageSize)
	return c.JSON(fiber.Map{
		"items":       events,
		"page":        page,
		"page_size":   pageSize,
		"total":       total,
		"total_pages": totalPages,
		"has_more":    page < totalPages,
	})
}
