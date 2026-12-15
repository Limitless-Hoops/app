package handlers

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
)

type SessionActivityItem struct {
	ID           string     `json:"id"`
	AuthMethod   string     `json:"auth_method"`
	Provider     string     `json:"provider"`
	SessionEmail string     `json:"session_email,omitempty"`
	SessionPhone string     `json:"session_phone,omitempty"`
	IPAddress    string     `json:"ip_address,omitempty"`
	DeviceLabel  string     `json:"device_label,omitempty"`
	Location     string     `json:"location,omitempty"`
	Status       string     `json:"status"` // "active" | "revoked" | "expired"
	IsCurrent    bool       `json:"is_current"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
}

func currentSessionLocals(c *fiber.Ctx) (sessionID, authMethod, provider, email, phone string) {
	sessionID, _ = c.Locals("session_id").(string)
	authMethod, _ = c.Locals("auth_method").(string)
	provider, _ = c.Locals("provider").(string)
	email, _ = c.Locals("email").(string)
	phone, _ = c.Locals("phone").(string)
	return strings.TrimSpace(sessionID), strings.TrimSpace(authMethod), strings.TrimSpace(provider), strings.TrimSpace(email), strings.TrimSpace(phone)
}

func findCurrentSessionID(rows []models.RefreshToken, sessionID, authMethod, provider, email, phone string, now time.Time) string {
	if sessionID != "" {
		for _, r := range rows {
			if r.ID == sessionID && !r.Revoked && now.Before(r.ExpiresAt) {
				return r.ID
			}
		}
	}
	for _, r := range rows {
		if r.Revoked || !now.Before(r.ExpiresAt) {
			continue
		}
		if r.AuthMethod == authMethod && r.Provider == provider {
			if (email == "" || strings.EqualFold(r.SessionEmail, email)) &&
				(phone == "" || r.SessionPhone == phone) {
				return r.ID
			}
		}
	}
	for _, r := range rows {
		if !r.Revoked && now.Before(r.ExpiresAt) {
			return r.ID
		}
	}
	return ""
}

// GetMySessions handles GET /api/users/me/sessions (protected), returning paginated
// active sessions and recent sign-in history for Your Activity.
func GetMySessions(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	page, pageSize, offset, _ := parsePaginationParams(c, 5, 50)

	var total int64
	if err := database.DB.Model(&models.RefreshToken{}).Where("user_id = ?", userID).Count(&total).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to count sessions"})
	}

	now := time.Now().UTC()
	sessionID, authMethod, provider, email, phone := currentSessionLocals(c)

	// Load active rows separately so current session detection stays accurate regardless of page.
	var activeRows []models.RefreshToken
	database.DB.
		Where("user_id = ? AND revoked = ? AND expires_at > ?", userID, false, now).
		Order("created_at DESC").
		Find(&activeRows)
	currentID := findCurrentSessionID(activeRows, sessionID, authMethod, provider, email, phone, now)

	otherActiveCount := 0
	for _, r := range activeRows {
		if r.ID != currentID {
			otherActiveCount++
		}
	}

	var rows []models.RefreshToken
	if err := database.DB.
		Where("user_id = ?", userID).
		Order("created_at DESC").
		Limit(pageSize).
		Offset(offset).
		Find(&rows).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load sessions"})
	}

	items := make([]SessionActivityItem, 0, len(rows))
	for _, r := range rows {
		status := "active"
		if r.Revoked {
			status = "revoked"
		} else if !now.Before(r.ExpiresAt) {
			status = "expired"
		}
		device := strings.TrimSpace(r.DeviceLabel)
		if device == "" {
			device = "Web Browser"
		}
		loc := strings.TrimSpace(r.Location)
		if loc == "" && r.IPAddress != "" {
			loc = resolveApproxLocation(nil, r.IPAddress)
		}
		items = append(items, SessionActivityItem{
			ID:           r.ID,
			AuthMethod:   r.AuthMethod,
			Provider:     r.Provider,
			SessionEmail: r.SessionEmail,
			SessionPhone: r.SessionPhone,
			IPAddress:    r.IPAddress,
			DeviceLabel:  device,
			Location:     loc,
			Status:       status,
			IsCurrent:    r.ID == currentID,
			LastUsedAt:   r.LastUsedAt,
			CreatedAt:    r.CreatedAt,
			ExpiresAt:    r.ExpiresAt,
		})
	}

	totalPages := totalPagesForCount(total, pageSize)
	return c.JSON(fiber.Map{
		"current_session": fiber.Map{
			"session_id":    currentID,
			"auth_method":   authMethod,
			"provider":      provider,
			"session_email": email,
			"session_phone": phone,
		},
		"sessions":           items,
		"page":               page,
		"page_size":          pageSize,
		"total":              total,
		"total_pages":        totalPages,
		"has_more":           page < totalPages,
		"other_active_count": otherActiveCount,
	})
}

// RevokeSession handles DELETE /api/users/me/sessions/:id (protected).
func RevokeSession(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	id := strings.TrimSpace(c.Params("id"))
	if id == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Session id is required"})
	}

	var target models.RefreshToken
	if err := database.DB.First(&target, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Session not found"})
	}
	if err := database.DB.Model(&target).UpdateColumn("revoked", true).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to revoke session"})
	}

	detail := target.DeviceLabel
	if detail == "" {
		detail = describeSignInMethod(target.AuthMethod, target.Provider)
	}
	if target.IPAddress != "" {
		detail += " (" + target.IPAddress + ")"
	}
	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:   userID,
		Category: "security",
		Priority: "medium",
		Title:    "Session signed out remotely",
		Summary:  "Signed out session: " + detail,
	})
	return c.JSON(fiber.Map{"ok": true})
}

// RevokeOtherSessions handles POST /api/users/me/sessions/revoke-others (protected).
func RevokeOtherSessions(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	var rows []models.RefreshToken
	database.DB.Where("user_id = ?", userID).Order("created_at DESC").Limit(25).Find(&rows)
	sessionID, authMethod, provider, email, phone := currentSessionLocals(c)
	currentID := findCurrentSessionID(rows, sessionID, authMethod, provider, email, phone, time.Now().UTC())

	q := database.DB.Model(&models.RefreshToken{}).Where("user_id = ? AND revoked = ?", userID, false)
	if currentID != "" {
		q = q.Where("id <> ?", currentID)
	}
	res := q.UpdateColumn("revoked", true)
	if res.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to revoke other sessions"})
	}
	if res.RowsAffected > 0 {
		recordAccountActivityEvent(NotificationDispatchInput{
			UserID:   userID,
			Category: "security",
			Priority: "medium",
			Title:    "Signed out of all other sessions",
			Summary:  "All other active sessions on your account were signed out.",
		})
	}
	return c.JSON(fiber.Map{"ok": true})
}
