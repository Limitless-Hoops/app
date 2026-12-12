package handlers

import (
	"log"
	"net/mail"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
	"gorm.io/gorm"
)

const (
	authOTPExpiry   = 10 * time.Minute
	authMaxAttempts = 5
)

var notifCategories = []string{"billing", "events", "announcements", "security"}

func validEmail(email string) bool {
	if _, err := mail.ParseAddress(email); err != nil {
		return false
	}
	return strings.Contains(email, "@") && strings.Contains(email, ".")
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func normalizePhone(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var digits strings.Builder
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	if len(d) == 10 {
		return "+1" + d
	}
	if len(d) == 11 && d[0] == '1' {
		return "+" + d
	}
	if strings.HasPrefix(trimmed, "+") {
		return "+" + d
	}
	return trimmed
}

// RequestAuthOTP handles POST /api/auth/otp/request.
// Issues a 6-digit code for the given email and sends it via SMTP.
// Always returns 200 to avoid leaking which emails are registered.
func RequestAuthOTP(c *fiber.Ctx) error {
	var req struct {
		Email string `json:"email"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	email := normalizeEmail(req.Email)
	if !validEmail(email) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "A valid email address is required"})
	}

	code := generateOTPCode()

	// Invalidate any prior unconsumed codes for this identifier, then store the new one.
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("identifier = ? AND consumed = ?", email, false).
			Delete(&models.AuthOTP{}).Error; err != nil {
			return err
		}
		otp := models.AuthOTP{
			ID:         uuid.New().String(),
			Identifier: email,
			Channel:    "email",
			Code:       code,
			ExpiresAt:  time.Now().Add(authOTPExpiry),
			CreatedAt:  time.Now(),
		}
		return tx.Create(&otp).Error
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not issue code"})
	}

	// sendEmailOTP logs the code in dev when SMTP_HOST is unset.
	if err := sendEmailOTP(email, code); err != nil {
		// Delivery failure shouldn't 500 the request in dev; log and continue.
		log.Printf("auth: OTP email delivery failed for %s: %v", email, err)
	}

	return c.JSON(fiber.Map{"ok": true, "message": "If that email is valid, a code is on its way."})
}

// VerifyAuthOTP handles POST /api/auth/otp/verify.
// Checks the code, get-or-creates the user, and returns access + refresh tokens.
func VerifyAuthOTP(c *fiber.Ctx) error {
	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	email := normalizeEmail(req.Email)
	code := strings.TrimSpace(req.Code)
	if !validEmail(email) || code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Email and code are required"})
	}

	var otp models.AuthOTP
	if err := database.DB.Where("identifier = ? AND consumed = ?", email, false).
		Order("created_at DESC").First(&otp).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "No pending code for this email. Request a new one."})
	}

	if time.Now().After(otp.ExpiresAt) {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "That code has expired. Request a new one."})
	}

	if otp.Code != code {
		// Increment attempts; lock after the max to blunt brute force.
		database.DB.Model(&otp).UpdateColumn("attempts", otp.Attempts+1)
		if otp.Attempts+1 >= authMaxAttempts {
			database.DB.Model(&otp).UpdateColumn("consumed", true)
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Too many incorrect attempts. Request a new code."})
		}
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Incorrect code"})
	}

	// Code is good — consume it so it can't be replayed.
	database.DB.Model(&otp).UpdateColumn("consumed", true)

	user, err := getOrCreateUserByEmail(email)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not sign you in"})
	}

	accessToken, err := auth.IssueAccessToken(user.ID, email, "email", "manual")
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not sign you in"})
	}

	rawRefresh, refreshHash := auth.GenerateRefreshToken()
	rt := models.RefreshToken{
		ID:         uuid.New().String(),
		UserID:     user.ID,
		TokenHash:  refreshHash,
		AuthMethod: "email",
		Provider:   "manual",
		ExpiresAt:  time.Now().Add(auth.RefreshTokenTTL()),
		CreatedAt:  time.Now(),
	}
	if err := database.DB.Create(&rt).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not sign you in"})
	}

	// Include household (if any) so the client knows whether onboarding is needed.
	household := loadHouseholdForUser(user.ID)

	return c.JSON(fiber.Map{
		"access_token":  accessToken,
		"refresh_token": rawRefresh,
		"user":          user,
		"household":     household,
	})
}

// RefreshToken handles POST /api/auth/refresh. Exchanges a valid refresh
// token for a fresh access token.
func RefreshToken(c *fiber.Ctx) error {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	raw := strings.TrimSpace(req.RefreshToken)
	if raw == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "refresh_token is required"})
	}

	var rt models.RefreshToken
	if err := database.DB.Where("token_hash = ?", auth.HashToken(raw)).First(&rt).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid refresh token"})
	}
	if rt.Revoked {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Refresh token revoked"})
	}
	if time.Now().After(rt.ExpiresAt) {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Refresh token expired"})
	}

	var user models.User
	if err := database.DB.First(&user, "id = ?", rt.UserID).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Account no longer exists"})
	}

	email := primaryEmailForUser(user.ID)
	authMethod := rt.AuthMethod
	if authMethod == "" {
		authMethod = "email"
	}
	provider := rt.Provider
	if provider == "" {
		provider = "manual"
	}
	accessToken, err := auth.IssueAccessToken(user.ID, email, authMethod, provider)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not refresh"})
	}
	return c.JSON(fiber.Map{"access_token": accessToken})
}

// Logout handles POST /api/auth/logout. Revokes the provided refresh token.
// Access tokens remain valid until expiry (stateless); the client discards them.
func Logout(c *fiber.Ctx) error {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	raw := strings.TrimSpace(req.RefreshToken)
	if raw != "" {
		database.DB.Model(&models.RefreshToken{}).
			Where("token_hash = ?", auth.HashToken(raw)).
			UpdateColumn("revoked", true)
	}
	return c.JSON(fiber.Map{"ok": true})
}

// GetMe handles GET /api/auth/me (protected). Returns the current user with
// contacts and household.
func GetMe(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(string)
	if !ok || userID == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	var user models.User
	if err := database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}
	return c.JSON(fiber.Map{
		"user":        user,
		"household":   loadHouseholdForUser(userID),
		"connections": loadConnectionsForUser(userID),
	})
}

// getOrCreateUserByEmail returns the user owning the given verified email,
// creating the user + primary email + notification prefs on first login.
func getOrCreateUserByEmail(email string) (models.User, error) {
	var user models.User
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.UserEmail
		// Only match a PRIMARY email on an existing account so a secondary contact
		// on someone else's account can still be used as a primary login here.
		if err := tx.Where("LOWER(email) = ? AND is_primary = ?", email, true).First(&existing).Error; err == nil {
			// Existing account — load the user.
			return tx.First(&user, "id = ?", existing.UserID).Error
		}

		// New account.
		user = models.User{
			ID:        uuid.New().String(),
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		if err := tx.Create(&user).Error; err != nil {
			return err
		}

		userEmail := models.UserEmail{
			ID:             uuid.New().String(),
			UserID:         user.ID,
			Email:          email,
			IsPrimary:      true,
			IsVerified:     true, // they just proved ownership via OTP
			SourceProvider: "email",
			CreatedAt:      time.Now(),
		}
		if err := tx.Create(&userEmail).Error; err != nil {
			return err
		}

		for _, cat := range notifCategories {
			pref := models.NotificationPreference{
				ID:         uuid.New().String(),
				UserID:     user.ID,
				TargetType: "email",
				TargetID:   userEmail.ID,
				Category:   cat,
				Enabled:    true,
			}
			if err := tx.Create(&pref).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return user, err
}

func loadHouseholdForUser(userID string) *models.Household {
	var hh models.Household
	if err := database.DB.Preload("Players").Where("owner_id = ?", userID).First(&hh).Error; err == nil {
		return &hh
	}
	return nil
}

func primaryEmailForUser(userID string) string {
	var ue models.UserEmail
	if err := database.DB.Where("user_id = ? AND is_primary = ?", userID, true).First(&ue).Error; err == nil {
		return ue.Email
	}
	var fallback models.UserEmail
	if err := database.DB.Where("user_id = ?", userID).Order("created_at ASC").First(&fallback).Error; err == nil {
		return fallback.Email
	}
	return ""
}