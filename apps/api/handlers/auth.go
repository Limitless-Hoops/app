package handlers

import (
	"fmt"
	"log"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/database"
	lhmail "github.com/limitless-hoops/api/mail"
	"github.com/limitless-hoops/api/middleware"
	"github.com/limitless-hoops/api/models"
	"github.com/limitless-hoops/api/sms"
	"gorm.io/gorm"
)

const (
	authOTPExpiry   = 10 * time.Minute
	authMaxAttempts = 5
)

var notifCategories = []string{"billing", "events", "announcements", "security"}

func isPhoneLoginEnabled() bool {
	flag := strings.ToLower(strings.TrimSpace(os.Getenv("PHONE_LOGIN_ENABLED")))
	switch flag {
	case "false", "0", "off", "no":
		return false
	default:
		return true
	}
}

func isProductionEnv() bool {
	for _, key := range []string{"APP_ENV", "GO_ENV", "NODE_ENV"} {
		if strings.EqualFold(strings.TrimSpace(os.Getenv(key)), "production") {
			return true
		}
	}
	return false
}

// GetAuthConfig handles GET /api/auth/config (public) so clients know which
// login identifiers are currently enabled without exposing provider secrets.
func GetAuthConfig(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"phone_login_enabled": isPhoneLoginEnabled(),
	})
}

func validEmail(email string) bool {
	if email == "" || strings.ContainsAny(email, " \t\r\n<>") || strings.Contains(email, "..") {
		return false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return false
	}
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return false
	}
	domain := email[at+1:]
	dot := strings.LastIndex(domain, ".")
	if dot <= 0 || len(domain)-dot-1 < 2 {
		return false
	}
	return true
}

func validPhoneE164(phone string) bool {
	if len(phone) < 8 || len(phone) > 16 || phone[0] != '+' {
		return false
	}
	// North American (+1) numbers always have 10 subscriber digits (+1XXXXXXXXXX).
	if strings.HasPrefix(phone, "+1") && len(phone) != 12 {
		return false
	}
	digits := phone[1:]
	if digits[0] < '1' || digits[0] > '9' {
		return false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return false
		}
	}
	return true
}

func validRawPhoneChars(s string) bool {
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r == ' ' || r == '\t' || r == '-' || r == '(' || r == ')' || r == '.':
		case r == '+' && i == 0:
		default:
			return false
		}
	}
	return true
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

func resolveAuthIdentifier(raw string) (normalized string, channel string, errStatus int, errMsg string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if !isPhoneLoginEnabled() {
			return "", "", fiber.StatusBadRequest, "A valid email address is required"
		}
		return "", "", fiber.StatusBadRequest, "Email address or phone number is required"
	}

	if strings.Contains(trimmed, "@") {
		email := normalizeEmail(trimmed)
		if !validEmail(email) {
			return "", "", fiber.StatusBadRequest, "A valid email address is required"
		}
		return email, "email", 0, ""
	}

	if !isPhoneLoginEnabled() {
		return "", "", fiber.StatusForbidden, "Phone sign-in is currently disabled. Please use your email address or a connected account."
	}
	if !validRawPhoneChars(trimmed) {
		return "", "", fiber.StatusBadRequest, "Please enter a valid email address or phone number"
	}
	phone := normalizePhone(trimmed)
	if !validPhoneE164(phone) {
		return "", "", fiber.StatusBadRequest, "Please enter a valid phone number"
	}
	return phone, "sms", 0, ""
}

// RequestAuthOTP handles POST /api/auth/otp/request.
// Issues a 6-digit code for the given email or phone number and sends it via
// SMTP or the configured SMS provider, protected by per-IP and per-identifier rate limits.
func RequestAuthOTP(c *fiber.Ctx) error {
	if ok, wait := middleware.OTPRequestIPLimiter.Allow(middleware.ClientIPKey(c)); !ok {
		return middleware.TooManyRequests(c, wait, "Too many verification code requests from this network. Please wait before trying again.")
	}

	var req struct {
		Identifier string `json:"identifier"`
		Email      string `json:"email"`
		Phone      string `json:"phone"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	rawIdentifier := firstNonEmpty(strings.TrimSpace(req.Identifier), firstNonEmpty(strings.TrimSpace(req.Email), strings.TrimSpace(req.Phone)))
	identifier, channel, errStatus, errMsg := resolveAuthIdentifier(rawIdentifier)
	if errStatus != 0 {
		return c.Status(errStatus).JSON(fiber.Map{"error": errMsg})
	}

	if ok, wait := middleware.OTPRequestIdentifierLimiter.Allow(channel + ":" + identifier); !ok {
		return middleware.TooManyRequests(c, wait, "Too many verification codes requested recently. Please wait a few minutes and try again.")
	}

	if channel == "sms" && !sms.IsConfigured() && isProductionEnv() {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "SMS login is temporarily unavailable. Please sign in with your email address or a connected account.",
		})
	}

	code := generateOTPCode()

	// Invalidate any prior unconsumed codes for this identifier+channel, then store the new one.
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("identifier = ? AND channel = ? AND consumed = ?", identifier, channel, false).
			Delete(&models.AuthOTP{}).Error; err != nil {
			return err
		}
		otp := models.AuthOTP{
			ID:         uuid.New().String(),
			Identifier: identifier,
			Channel:    channel,
			Code:       code,
			ExpiresAt:  time.Now().Add(authOTPExpiry),
			CreatedAt:  time.Now(),
		}
		return tx.Create(&otp).Error
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not issue code"})
	}

	if channel == "sms" {
		if err := sendPhoneOTP(identifier, code); err != nil {
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
				"error": "Could not deliver text message right now. Please try again or sign in with email.",
			})
		}
		resp := fiber.Map{
			"ok":      true,
			"channel": "sms",
			"message": "If that phone number is valid, a code is on its way.",
		}
		if isMockSMSPreviewEnabled() {
			resp["dev_sms_code"] = code
		}
		return c.JSON(resp)
	}

	// sendEmailOTPForPurpose sends the branded sign-in email (or logs in dev when SMTP_HOST is unset).
	verifyURL := fmt.Sprintf("%s/auth/verify?id=%s", frontendBaseURL(), url.QueryEscape(identifier))
	if err := sendEmailOTPForPurpose(identifier, code, lhmail.PurposeLogin, verifyURL); err != nil {
		// Delivery failure shouldn't 500 the request in dev; log and continue.
		log.Printf("auth: OTP email delivery failed for %s: %v", identifier, err)
	}

	resp := fiber.Map{"ok": true, "channel": "email", "message": "If that email is valid, a code is on its way."}
	if isMockEmailPreviewEnabled() {
		// TODO: Remove temporary email dev_code exposure before production launch.
		resp["dev_email_code"] = code
	}
	return c.JSON(resp)
}

// VerifyAuthOTP handles POST /api/auth/otp/verify.
// Checks the code for an email or phone identifier, get-or-creates the user,
// and returns access + refresh tokens.
func VerifyAuthOTP(c *fiber.Ctx) error {
	if ok, wait := middleware.OTPVerifyIPLimiter.Allow(middleware.ClientIPKey(c)); !ok {
		return middleware.TooManyRequests(c, wait, "Too many verification attempts from this network. Please wait before trying again.")
	}

	var req struct {
		Identifier string `json:"identifier"`
		Email      string `json:"email"`
		Phone      string `json:"phone"`
		Code       string `json:"code"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	rawIdentifier := firstNonEmpty(strings.TrimSpace(req.Identifier), firstNonEmpty(strings.TrimSpace(req.Email), strings.TrimSpace(req.Phone)))
	identifier, channel, errStatus, errMsg := resolveAuthIdentifier(rawIdentifier)
	if errStatus != 0 {
		return c.Status(errStatus).JSON(fiber.Map{"error": errMsg})
	}

	code := strings.TrimSpace(req.Code)
	if code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Verification code is required"})
	}

	var otp models.AuthOTP
	if err := database.DB.Where("identifier = ? AND channel = ? AND consumed = ?", identifier, channel, false).
		Order("created_at DESC").First(&otp).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "No pending code for this contact. Request a new one."})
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

	var (
		user       models.User
		err        error
		authMethod = "email"
	)
	if channel == "sms" {
		authMethod = "phone"
		user, err = getOrCreateUserByPhone(identifier)
	} else {
		user, err = getOrCreateUserByEmail(identifier)
	}
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not sign you in"})
	}

	_ = database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", user.ID)
	if enforceExpiredDeletion(user) {
		return c.Status(fiber.StatusGone).JSON(fiber.Map{
			"error": "This account completed its scheduled deletion and any prior memberships were permanently voided. Sign up again to create a new account.",
		})
	}
	sessionEmail := primaryEmailForUser(user.ID)
	sessionPhone := primaryPhoneForUser(user.ID)
	if authMethod == "phone" && identifier != "" {
		sessionPhone = identifier
	} else if authMethod == "email" && identifier != "" {
		sessionEmail = identifier
	}

	accessToken, rawRefresh, meta, err := createPersistedSession(c, user.ID, sessionEmail, sessionPhone, authMethod, "manual")
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not sign you in"})
	}
	recordSignInActivity(user.ID, authMethod, "manual", meta)

	// Include household (if any) so the client knows whether onboarding is needed.
	household := loadHouseholdForUser(user.ID)

	return c.JSON(fiber.Map{
		"access_token":  accessToken,
		"refresh_token": rawRefresh,
		"user":          user,
		"household":     household,
		"auth_method":   authMethod,
		"session_email": sessionEmail,
		"session_phone": sessionPhone,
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
	if enforceExpiredDeletion(user) {
		return c.Status(fiber.StatusGone).JSON(fiber.Map{"error": "Account permanently deleted"})
	}
	if user.AccountStatus == "disabled" || user.AccountStatus == "pending_deletion" {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Account is inactive. Please sign in to reactivate."})
	}

	email := rt.SessionEmail
	if email == "" {
		email = primaryEmailForUser(user.ID)
	}
	phone := rt.SessionPhone
	if phone == "" {
		phone = primaryPhoneForUser(user.ID)
	}
	authMethod := rt.AuthMethod
	if authMethod == "" {
		authMethod = "email"
	}
	provider := rt.Provider
	if provider == "" {
		provider = "manual"
	}
	now := time.Now().UTC()
	meta := extractSessionMetadata(c)
	_ = database.DB.Model(&rt).Updates(map[string]interface{}{
		"last_used_at": &now,
		"ip_address":   firstNonEmpty(meta.IPAddress, rt.IPAddress),
		"device_label": firstNonEmpty(meta.DeviceLabel, rt.DeviceLabel),
		"location":     firstNonEmpty(meta.Location, rt.Location),
	}).Error
	accessToken, err := auth.IssueAccessTokenForSession(user.ID, email, phone, authMethod, provider, rt.ID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not refresh"})
	}
	return c.JSON(fiber.Map{"access_token": accessToken})
}

// Logout handles POST /api/auth/logout. Revokes the provided refresh token.
func Logout(c *fiber.Ctx) error {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	raw := strings.TrimSpace(req.RefreshToken)
	if raw != "" {
		var rt models.RefreshToken
		if err := database.DB.Where("token_hash = ?", auth.HashToken(raw)).First(&rt).Error; err == nil {
			database.DB.Model(&rt).UpdateColumn("revoked", true)
			detail := firstNonEmpty(rt.DeviceLabel, describeSignInMethod(rt.AuthMethod, rt.Provider))
			recordAccountActivityEvent(NotificationDispatchInput{
				UserID:   rt.UserID,
				Category: "account",
				Priority: "low",
				Title:    "Signed out",
				Summary:  "Signed out from " + detail,
			})
		}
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
		"user":          user,
		"household":     loadHouseholdForUser(userID),
		"connections":   loadConnectionsForUser(userID),
		"auth_method":   c.Locals("auth_method"),
		"session_email": c.Locals("email"),
		"session_phone": c.Locals("phone"),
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
	if err := database.DB.
		Preload("Players").
		Preload("Players.Contacts").
		Preload("Players.EmergencyContacts", func(db *gorm.DB) *gorm.DB { return db.Order("priority ASC") }).
		Preload("Contacts", func(db *gorm.DB) *gorm.DB { return db.Order("created_at ASC") }).
		Preload("Relationships", func(db *gorm.DB) *gorm.DB { return db.Order("created_at ASC") }).
		Where("owner_id = ?", userID).
		First(&hh).Error; err == nil {
		populateHouseholdRelations(&hh)
		return &hh
	}
	return nil
}

// getOrCreateUserByPhone returns the user owning the given primary phone,
// creating the user + verified primary phone + notification prefs on first login.
func getOrCreateUserByPhone(phone string) (models.User, error) {
	var user models.User
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.UserPhone
		// Only match a PRIMARY phone on an existing account so a secondary contact
		// on someone else's account can still be used as a primary login here.
		if err := tx.Where("phone = ? AND is_primary = ?", phone, true).First(&existing).Error; err == nil {
			if !existing.IsVerified {
				if err := tx.Model(&existing).Update("is_verified", true).Error; err != nil {
					return err
				}
			}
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

		userPhone := models.UserPhone{
			ID:         uuid.New().String(),
			UserID:     user.ID,
			Phone:      phone,
			IsPrimary:  true,
			IsVerified: true, // they just proved ownership via SMS OTP
			Label:      "Personal",
			CreatedAt:  time.Now(),
		}
		if err := tx.Create(&userPhone).Error; err != nil {
			return err
		}

		for _, cat := range notifCategories {
			pref := models.NotificationPreference{
				ID:         uuid.New().String(),
				UserID:     user.ID,
				TargetType: "phone",
				TargetID:   userPhone.ID,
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

func primaryPhoneForUser(userID string) string {
	var up models.UserPhone
	if err := database.DB.Where("user_id = ? AND is_primary = ?", userID, true).First(&up).Error; err == nil {
		return up.Phone
	}
	var fallback models.UserPhone
	if err := database.DB.Where("user_id = ?", userID).Order("created_at ASC").First(&fallback).Error; err == nil {
		return fallback.Phone
	}
	return ""
}