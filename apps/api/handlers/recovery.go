package handlers

import (
	"fmt"
	"log"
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
	"github.com/limitless-hoops/api/services/oauth"
	"github.com/limitless-hoops/api/sms"
	"gorm.io/gorm"
)

const (
	recoveryCodeCount          = 8
	recoveryChallengeExpiry    = 10 * time.Minute
	recoveryMaxAttempts        = 5
	recoveryTicketTokenExpiry  = 24 * time.Hour
)

type recoveryOptionDTO struct {
	ChannelType  string `json:"channel_type"` // user_email | user_phone | household_contact_email | household_contact_phone
	ChannelID    string `json:"channel_id"`
	Channel      string `json:"channel"` // email | sms
	MaskedTarget string `json:"masked_target"`
	Label        string `json:"label"`
}

func maskEmailAddress(email string) string {
	parts := strings.SplitN(strings.TrimSpace(email), "@", 2)
	if len(parts) != 2 || parts[0] == "" {
		return "***"
	}
	local := parts[0]
	prefix := local[:1]
	if len(local) > 2 {
		prefix = local[:2]
	}
	return prefix + "•••@" + parts[1]
}

func maskPhoneNumber(phone string) string {
	digits := make([]byte, 0, len(phone))
	for i := 0; i < len(phone); i++ {
		if phone[i] >= '0' && phone[i] <= '9' {
			digits = append(digits, phone[i])
		}
	}
	if len(digits) < 4 {
		return "•••-••••"
	}
	last4 := string(digits[len(digits)-4:])
	return "(•••) •••-" + last4
}

func maskRecoveryTarget(channel, target string) string {
	if channel == "sms" {
		return maskPhoneNumber(target)
	}
	return maskEmailAddress(target)
}

func normalizeDOBValue(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for _, layout := range []string{"2006-01-02", "01/02/2006", "1/2/2006"} {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return trimmed
}

// findUserByRecoveryIdentifier looks up a user by email or phone (checking
// primary matches first, then verified secondary matches, then unverified).
func findUserByRecoveryIdentifier(raw string) (models.User, bool) {
	var user models.User
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return user, false
	}

	if strings.Contains(trimmed, "@") {
		email := normalizeEmail(trimmed)
		if !validEmail(email) {
			return user, false
		}
		var ue models.UserEmail
		if err := database.DB.Where("LOWER(email) = ?", email).
			Order("is_primary DESC, is_verified DESC, created_at ASC").
			First(&ue).Error; err == nil {
			if err := database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", ue.UserID).Error; err == nil {
				return user, true
			}
		}
		return user, false
	}

	phone := normalizePhone(trimmed)
	if !validPhoneE164(phone) {
		return user, false
	}
	var up models.UserPhone
	if err := database.DB.Where("phone = ?", phone).
		Order("is_primary DESC, is_verified DESC, created_at ASC").
		First(&up).Error; err == nil {
		if err := database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", up.UserID).Error; err == nil {
			return user, true
		}
	}
	return user, false
}

func buildRecoveryOptionsForUser(user models.User) []recoveryOptionDTO {
	if normalizeDOBValue(user.DOB) == "" {
		return []recoveryOptionDTO{}
	}

	options := make([]recoveryOptionDTO, 0)
	for _, em := range user.Emails {
		if !em.IsPrimary && em.IsVerified && strings.TrimSpace(em.Email) != "" {
			options = append(options, recoveryOptionDTO{
				ChannelType:  "user_email",
				ChannelID:    em.ID,
				Channel:      "email",
				MaskedTarget: maskEmailAddress(em.Email),
				Label:        "Verified secondary email",
			})
		}
	}
	if isPhoneLoginEnabled() || sms.IsConfigured() || !isProductionEnv() {
		for _, ph := range user.Phones {
			if !ph.IsPrimary && ph.IsVerified && strings.TrimSpace(ph.Phone) != "" {
				options = append(options, recoveryOptionDTO{
					ChannelType:  "user_phone",
					ChannelID:    ph.ID,
					Channel:      "sms",
					MaskedTarget: maskPhoneNumber(ph.Phone),
					Label:        "Verified secondary phone",
				})
			}
		}
	}

	var hh models.Household
	if err := database.DB.Preload("Contacts").First(&hh, "owner_id = ?", user.ID).Error; err == nil {
		for _, ct := range hh.Contacts {
			if !ct.AllowRecovery {
				continue
			}
			contactName := strings.TrimSpace(ct.FirstName)
			if contactName == "" {
				contactName = "Recovery contact"
			}
			if strings.TrimSpace(ct.Email) != "" {
				options = append(options, recoveryOptionDTO{
					ChannelType:  "household_contact_email",
					ChannelID:    ct.ID,
					Channel:      "email",
					MaskedTarget: maskEmailAddress(ct.Email),
					Label:        fmt.Sprintf("Recovery contact (%s • Email)", contactName),
				})
			}
			if ct.PhoneVerified && strings.TrimSpace(ct.Phone) != "" {
				options = append(options, recoveryOptionDTO{
					ChannelType:  "household_contact_phone",
					ChannelID:    ct.ID,
					Channel:      "sms",
					MaskedTarget: maskPhoneNumber(ct.Phone),
					Label:        fmt.Sprintf("Recovery contact (%s • Verified Phone)", contactName),
				})
			}
		}
	}

	return options
}

func resolveBackupTargetForUser(user models.User, channelType, channelID string) (channel string, target string, ok bool) {
	if normalizeDOBValue(user.DOB) == "" {
		return "", "", false
	}
	switch channelType {
	case "user_email":
		for _, em := range user.Emails {
			if em.ID == channelID && !em.IsPrimary && em.IsVerified && strings.TrimSpace(em.Email) != "" {
				return "email", normalizeEmail(em.Email), true
			}
		}
	case "user_phone":
		for _, ph := range user.Phones {
			if ph.ID == channelID && !ph.IsPrimary && ph.IsVerified && strings.TrimSpace(ph.Phone) != "" {
				return "sms", ph.Phone, true
			}
		}
	case "household_contact_email", "household_contact_phone":
		var hh models.Household
		if err := database.DB.First(&hh, "owner_id = ?", user.ID).Error; err != nil {
			return "", "", false
		}
		var ct models.HouseholdContact
		if err := database.DB.Where("id = ? AND household_id = ? AND allow_recovery = ?", channelID, hh.ID, true).First(&ct).Error; err != nil {
			return "", "", false
		}
		if channelType == "household_contact_email" && strings.TrimSpace(ct.Email) != "" {
			return "email", normalizeEmail(ct.Email), true
		}
		if channelType == "household_contact_phone" && ct.PhoneVerified && strings.TrimSpace(ct.Phone) != "" {
			return "sms", ct.Phone, true
		}
	}
	return "", "", false
}

func sendSecurityAlertToUserEmails(user models.User, detail string) {
	sent := map[string]bool{}
	for _, em := range user.Emails {
		addr := normalizeEmail(em.Email)
		if addr == "" || !em.IsVerified || sent[addr] {
			continue
		}
		sent[addr] = true
		if err := lhmail.SendRecoverySecurityAlertEmail(addr, detail); err != nil {
			if err != lhmail.ErrNotConfigured {
				log.Printf("recovery: security alert failed for %s: %v", addr, err)
			}
		}
	}
}

func finalizeRecoverySession(c *fiber.Ctx, user models.User, recoveryMethod, alertDetail string) error {
	now := time.Now()
	_ = database.DB.Model(&models.RefreshToken{}).
		Where("user_id = ? AND revoked = ?", user.ID, false).
		UpdateColumn("revoked", true).Error

	_ = database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", user.ID)
	sendSecurityAlertToUserEmails(user, alertDetail)

	sessionEmail := primaryEmailForUser(user.ID)
	sessionPhone := primaryPhoneForUser(user.ID)
	accessToken, err := auth.IssueAccessTokenForIdentity(user.ID, sessionEmail, sessionPhone, "recovery", recoveryMethod)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not issue recovery session"})
	}

	rawRefresh, refreshHash := auth.GenerateRefreshToken()
	rt := models.RefreshToken{
		ID:           uuid.New().String(),
		UserID:       user.ID,
		TokenHash:    refreshHash,
		AuthMethod:   "recovery",
		Provider:     recoveryMethod,
		SessionEmail: sessionEmail,
		SessionPhone: sessionPhone,
		ExpiresAt:    now.Add(auth.RefreshTokenTTL()),
		CreatedAt:    now,
	}
	if err := database.DB.Create(&rt).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not persist recovery session"})
	}

	return c.JSON(fiber.Map{
		"access_token":  accessToken,
		"refresh_token": rawRefresh,
		"user":          user,
		"household":     loadHouseholdForUser(user.ID),
		"connections":   loadConnectionsForUser(user.ID),
		"recovery_mode": true,
		"auth_method":   "recovery",
		"session_email": sessionEmail,
		"session_phone": sessionPhone,
	})
}

// ── Owner Recovery Codes (Tier 2 Management) ──────────────────────────────────

// GetRecoveryCodesStatus handles GET /api/users/me/recovery-codes (protected).
func GetRecoveryCodesStatus(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(string)
	if !ok || userID == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	var codes []models.RecoveryCode
	database.DB.Where("user_id = ?", userID).Order("created_at DESC").Find(&codes)

	remaining := 0
	var generatedAt *time.Time
	for i := range codes {
		if generatedAt == nil {
			t := codes[i].CreatedAt
			generatedAt = &t
		}
		if codes[i].UsedAt == nil {
			remaining++
		}
	}

	return c.JSON(fiber.Map{
		"remaining_count": remaining,
		"total_count":     len(codes),
		"generated_at":    generatedAt,
	})
}

// RegenerateRecoveryCodes handles POST /api/users/me/recovery-codes/regenerate (protected).
func RegenerateRecoveryCodes(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(string)
	if !ok || userID == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	plainCodes, hashes := auth.GenerateRecoveryCodes(recoveryCodeCount)
	now := time.Now()

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", userID).Delete(&models.RecoveryCode{}).Error; err != nil {
			return err
		}
		for _, h := range hashes {
			row := models.RecoveryCode{
				ID:        uuid.New().String(),
				UserID:    userID,
				CodeHash:  h,
				CreatedAt: now,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate recovery codes"})
	}

	var user models.User
	if err := database.DB.Preload("Emails").First(&user, "id = ?", userID).Error; err == nil {
		sendSecurityAlertToUserEmails(user, "New one-time emergency recovery codes were generated on your Limitless Hoops account. Any previous recovery codes have been invalidated.")
	}

	return c.JSON(fiber.Map{
		"codes":           plainCodes,
		"total_count":     len(plainCodes),
		"remaining_count": len(plainCodes),
		"generated_at":    now,
	})
}

// ── Public Tier 1: Backup Contact + Owner DOB ─────────────────────────────────

// LookupRecoveryOptions handles POST /api/auth/recovery/backup/options (public).
func LookupRecoveryOptions(c *fiber.Ctx) error {
	if ok, wait := middleware.OTPRequestIPLimiter.Allow(middleware.ClientIPKey(c)); !ok {
		return middleware.TooManyRequests(c, wait, "Too many recovery lookups. Please wait before trying again.")
	}

	var req struct {
		Identifier string `json:"identifier"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	rawID := strings.TrimSpace(req.Identifier)
	if rawID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Please enter your account email or phone number"})
	}

	user, found := findUserByRecoveryIdentifier(rawID)
	if !found {
		return c.JSON(fiber.Map{
			"options": []recoveryOptionDTO{},
			"message": "If eligible backup recovery channels are configured for this account, they will appear below.",
		})
	}

	options := buildRecoveryOptionsForUser(user)
	return c.JSON(fiber.Map{
		"options": options,
		"message": "If eligible backup recovery channels are configured for this account, they will appear below.",
	})
}

// StartBackupRecovery handles POST /api/auth/recovery/backup/start (public).
func StartBackupRecovery(c *fiber.Ctx) error {
	if ok, wait := middleware.OTPRequestIPLimiter.Allow(middleware.ClientIPKey(c)); !ok {
		return middleware.TooManyRequests(c, wait, "Too many recovery attempts. Please wait before trying again.")
	}

	var req struct {
		Identifier  string `json:"identifier"`
		ChannelType string `json:"channel_type"`
		ChannelID   string `json:"channel_id"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	user, found := findUserByRecoveryIdentifier(req.Identifier)
	if !found {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Could not start backup recovery for this selection."})
	}

	channel, target, ok := resolveBackupTargetForUser(user, strings.TrimSpace(req.ChannelType), strings.TrimSpace(req.ChannelID))
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Selected recovery channel is not eligible."})
	}

	if okLimit, wait := middleware.OTPRequestIdentifierLimiter.Allow("recovery:" + channel + ":" + target); !okLimit {
		return middleware.TooManyRequests(c, wait, "Too many recovery codes sent recently. Please wait before trying again.")
	}

	code := generateOTPCode()
	challenge := models.RecoveryChallenge{
		ID:          uuid.New().String(),
		UserID:      user.ID,
		ChannelType: strings.TrimSpace(req.ChannelType),
		ChannelID:   strings.TrimSpace(req.ChannelID),
		Channel:     channel,
		Target:      target,
		Code:        code,
		ExpiresAt:   time.Now().Add(recoveryChallengeExpiry),
		CreatedAt:   time.Now(),
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		tx.Model(&models.RecoveryChallenge{}).
			Where("user_id = ? AND channel_id = ? AND consumed = ?", user.ID, challenge.ChannelID, false).
			UpdateColumn("consumed", true)
		return tx.Create(&challenge).Error
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to start backup recovery"})
	}

	if channel == "sms" {
		if err := sendPhoneOTP(target, code); err != nil {
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": "Could not deliver SMS recovery code. Try an email backup channel or support request."})
		}
		resp := fiber.Map{
			"ok":           true,
			"challenge_id": challenge.ID,
			"channel":      "sms",
		}
		if isMockSMSPreviewEnabled() {
			resp["dev_sms_code"] = code
		}
		return c.JSON(resp)
	}

	if err := sendEmailOTPForPurpose(target, code, lhmail.PurposeRecoveryBackup, ""); err != nil {
		log.Printf("recovery: email OTP failed for %s: %v", target, err)
	}
	return c.JSON(fiber.Map{
		"ok":           true,
		"challenge_id": challenge.ID,
		"channel":      "email",
	})
}

// VerifyBackupRecovery handles POST /api/auth/recovery/backup/verify (public).
func VerifyBackupRecovery(c *fiber.Ctx) error {
	if ok, wait := middleware.OTPVerifyIPLimiter.Allow(middleware.ClientIPKey(c)); !ok {
		return middleware.TooManyRequests(c, wait, "Too many verification attempts. Please wait before trying again.")
	}

	var req struct {
		ChallengeID string `json:"challenge_id"`
		Code        string `json:"code"`
		OwnerDOB    string `json:"owner_dob"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	challengeID := strings.TrimSpace(req.ChallengeID)
	code := strings.TrimSpace(req.Code)
	dob := normalizeDOBValue(req.OwnerDOB)
	if challengeID == "" || code == "" || dob == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Verification code and account owner date of birth are required"})
	}

	var ch models.RecoveryChallenge
	if err := database.DB.Where("id = ? AND consumed = ?", challengeID, false).First(&ch).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Recovery session expired or invalid. Please start again."})
	}
	if time.Now().After(ch.ExpiresAt) {
		database.DB.Model(&ch).UpdateColumn("consumed", true)
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Recovery code expired. Please request a new one."})
	}

	var user models.User
	if err := database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", ch.UserID).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid verification code or date of birth"})
	}

	expectedDOB := normalizeDOBValue(user.DOB)
	if expectedDOB == "" || ch.Code != code || dob != expectedDOB {
		attempts := ch.Attempts + 1
		updates := map[string]interface{}{"attempts": attempts}
		if attempts >= recoveryMaxAttempts {
			updates["consumed"] = true
		}
		database.DB.Model(&ch).Updates(updates)
		if attempts >= recoveryMaxAttempts {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Too many failed attempts. Please start recovery again."})
		}
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid verification code or date of birth"})
	}

	database.DB.Model(&ch).UpdateColumn("consumed", true)
	detail := fmt.Sprintf("Account access was restored via your verified backup channel (%s) and all previous sessions were signed out.", maskRecoveryTarget(ch.Channel, ch.Target))
	return finalizeRecoverySession(c, user, "recovery_backup", detail)
}

// ── Public Tier 2: One-Time Recovery Code ─────────────────────────────────────

// VerifyRecoveryCode handles POST /api/auth/recovery/code/verify (public).
func VerifyRecoveryCode(c *fiber.Ctx) error {
	if ok, wait := middleware.OTPVerifyIPLimiter.Allow(middleware.ClientIPKey(c)); !ok {
		return middleware.TooManyRequests(c, wait, "Too many recovery code attempts. Please wait before trying again.")
	}

	var req struct {
		Identifier   string `json:"identifier"`
		RecoveryCode string `json:"recovery_code"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	rawID := strings.TrimSpace(req.Identifier)
	normalizedCode := auth.NormalizeRecoveryCode(req.RecoveryCode)
	if rawID == "" || len(normalizedCode) < 6 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Account email/phone and recovery code are required"})
	}

	if okLimit, wait := middleware.OTPRequestIdentifierLimiter.Allow("recovery_code:" + strings.ToLower(rawID)); !okLimit {
		return middleware.TooManyRequests(c, wait, "Too many recovery code attempts for this account. Please wait before trying again.")
	}

	user, found := findUserByRecoveryIdentifier(rawID)
	if !found {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid account identifier or recovery code."})
	}

	codeHash := auth.HashToken(normalizedCode)
	now := time.Now()
	res := database.DB.Model(&models.RecoveryCode{}).
		Where("user_id = ? AND code_hash = ? AND used_at IS NULL", user.ID, codeHash).
		Update("used_at", &now)
	if res.Error != nil || res.RowsAffected == 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid account identifier or recovery code."})
	}

	return finalizeRecoverySession(
		c,
		user,
		"recovery_code",
		"Account access was restored using one of your one-time emergency recovery codes and all previous sessions were signed out.",
	)
}

// ── Public Tier 3: Staff-Assisted Ticket + Approved Link ──────────────────────

func supportRecoveryInbox() string {
	for _, key := range []string{"SUPPORT_RECOVERY_EMAIL", "SMTP_USER"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

// SubmitRecoveryRequest handles POST /api/auth/recovery/request (public).
func SubmitRecoveryRequest(c *fiber.Ctx) error {
	if ok, wait := middleware.OTPRequestIPLimiter.Allow(middleware.ClientIPKey(c)); !ok {
		return middleware.TooManyRequests(c, wait, "Too many recovery requests from this network. Please wait before trying again.")
	}

	var req struct {
		ClaimedName      string `json:"claimed_name"`
		OldIdentifier    string `json:"old_identifier"`
		NewEmail         string `json:"new_email"`
		ContactPhone     string `json:"contact_phone"`
		OwnerDOBClaim    string `json:"owner_dob_claim"`
		DependentDetails string `json:"dependent_details"`
		Notes            string `json:"notes"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	claimedName := strings.TrimSpace(req.ClaimedName)
	oldIdentifier := strings.TrimSpace(req.OldIdentifier)
	newEmail := normalizeEmail(req.NewEmail)
	if claimedName == "" || oldIdentifier == "" || !validEmail(newEmail) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Full name, previous email/phone, and a valid new email address are required"})
	}

	var matchedUserID string
	if matched, ok := findUserByRecoveryIdentifier(oldIdentifier); ok {
		matchedUserID = matched.ID
	}

	ticket := models.RecoveryRequest{
		ID:               "rec_" + uuid.New().String()[:12],
		UserID:           matchedUserID,
		ClaimedName:      claimedName,
		OldIdentifier:    oldIdentifier,
		NewEmail:         newEmail,
		ContactPhone:     normalizePhone(req.ContactPhone),
		OwnerDOBClaim:    strings.TrimSpace(req.OwnerDOBClaim),
		DependentDetails: strings.TrimSpace(req.DependentDetails),
		Notes:            strings.TrimSpace(req.Notes),
		Status:           "pending",
		CreatedAt:        time.Now(),
	}
	if err := database.DB.Create(&ticket).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to submit recovery request"})
	}

	if supportEmail := supportRecoveryInbox(); supportEmail != "" {
		if err := lhmail.SendRecoveryStaffNoticeEmail(supportEmail, ticket.ID, claimedName, oldIdentifier, newEmail); err != nil {
			if err == lhmail.ErrNotConfigured {
				log.Printf("SMTP_HOST not set. Mocking staff recovery alert to %s for ticket %s", supportEmail, ticket.ID)
			} else {
				log.Printf("recovery: failed to email staff inbox %s for ticket %s: %v", supportEmail, ticket.ID, err)
			}
		}
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"ok":        true,
		"ticket_id": ticket.ID,
		"message":   "Your recovery request has been submitted. Once verified by Limitless Hoops staff, recovery instructions will be sent to your new email.",
	})
}

// RedeemApprovedRecoveryToken handles POST /api/auth/recovery/token/redeem (public).
func RedeemApprovedRecoveryToken(c *fiber.Ctx) error {
	if ok, wait := middleware.OTPVerifyIPLimiter.Allow(middleware.ClientIPKey(c)); !ok {
		return middleware.TooManyRequests(c, wait, "Too many attempts. Please wait before trying again.")
	}

	var req struct {
		Token string `json:"token"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	rawToken := strings.TrimSpace(req.Token)
	if rawToken == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Recovery token is required"})
	}

	tokenHash := auth.HashToken(rawToken)
	var ticket models.RecoveryRequest
	if err := database.DB.Where("approved_token_hash = ? AND status = ?", tokenHash, "approved").First(&ticket).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid or already used recovery link"})
	}
	if ticket.ApprovedExpiresAt == nil || time.Now().After(*ticket.ApprovedExpiresAt) {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "This recovery link has expired. Please submit a new recovery request."})
	}

	now := time.Now()
	res := database.DB.Model(&models.RecoveryRequest{}).
		Where("id = ? AND status = ? AND approved_token_hash = ?", ticket.ID, "approved", tokenHash).
		Updates(map[string]interface{}{
			"status":              "completed",
			"completed_at":        &now,
			"approved_token_hash": "",
		})
	if res.Error != nil || res.RowsAffected == 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Recovery link has already been used"})
	}

	var user models.User
	if err := database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", ticket.UserID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Target account not found"})
	}

	detail := fmt.Sprintf("Staff-approved account recovery (ticket %s) was completed and all previous sessions were signed out.", ticket.ID)
	return finalizeRecoverySession(c, user, "recovery_staff", detail)
}

// ── Protected Post-Recovery Completion ────────────────────────────────────────

// CompleteAccountRecovery handles POST /api/users/me/recovery/complete (protected).
// Lets a recovered session promote an existing verified email to Primary,
// optionally remove compromised linked OAuth accounts, and issue a clean
// standard session token.
func CompleteAccountRecovery(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(string)
	if !ok || userID == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	var req struct {
		PromoteEmailID      string   `json:"promote_email_id"`
		RevokeConnectionIDs []string `json:"revoke_connection_ids"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		if promoID := strings.TrimSpace(req.PromoteEmailID); promoID != "" {
			var target models.UserEmail
			if err := tx.Where("id = ? AND user_id = ?", promoID, userID).First(&target).Error; err != nil {
				return fiber.NewError(fiber.StatusNotFound, "Selected email address was not found on your account")
			}
			if !target.IsVerified {
				return fiber.NewError(fiber.StatusBadRequest, "Please verify this email address before setting it as your primary login")
			}
			if err := tx.Model(&models.UserEmail{}).Where("user_id = ?", userID).Update("is_primary", false).Error; err != nil {
				return err
			}
			if err := tx.Model(&target).Update("is_primary", true).Error; err != nil {
				return err
			}
		}

		for _, connID := range req.RevokeConnectionIDs {
			cid := strings.TrimSpace(connID)
			if cid == "" {
				continue
			}
			tx.Model(&models.ConnectedAccount{}).
				Where("id = ? AND user_id = ?", cid, userID).
				Update("status", "revoked")
		}
		return nil
	})
	if txErr != nil {
		return respondFiberError(c, txErr)
	}

	var user models.User
	if err := database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	sessionEmail := primaryEmailForUser(user.ID)
	sessionPhone := primaryPhoneForUser(user.ID)
	accessToken, err := auth.IssueAccessTokenForIdentity(user.ID, sessionEmail, sessionPhone, "email", "manual")
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not refresh session"})
	}

	rawRefresh, refreshHash := auth.GenerateRefreshToken()
	rt := models.RefreshToken{
		ID:           uuid.New().String(),
		UserID:       user.ID,
		TokenHash:    refreshHash,
		AuthMethod:   "email",
		Provider:     "manual",
		SessionEmail: sessionEmail,
		SessionPhone: sessionPhone,
		ExpiresAt:    time.Now().Add(auth.RefreshTokenTTL()),
		CreatedAt:    time.Now(),
	}
	if err := database.DB.Create(&rt).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not persist refreshed session"})
	}

	return c.JSON(fiber.Map{
		"ok":            true,
		"access_token":  accessToken,
		"refresh_token": rawRefresh,
		"user":          user,
		"household":     loadHouseholdForUser(user.ID),
		"connections":   loadConnectionsForUser(user.ID),
		"auth_method":   "email",
		"session_email": sessionEmail,
		"session_phone": sessionPhone,
	})
}

// ── Admin / Staff Recovery Ticket Review (X-Admin-Secret) ─────────────────────

// AdminListRecoveryRequests handles GET /api/admin/recovery-requests.
func AdminListRecoveryRequests(c *fiber.Ctx) error {
	status := strings.TrimSpace(c.Query("status"))
	q := database.DB.Model(&models.RecoveryRequest{})
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var tickets []models.RecoveryRequest
	q.Order("created_at DESC").Limit(100).Find(&tickets)
	return c.JSON(tickets)
}

// AdminApproveRecoveryRequest handles POST /api/admin/recovery-requests/:id/approve.
func AdminApproveRecoveryRequest(c *fiber.Ctx) error {
	ticketID := strings.TrimSpace(c.Params("id"))
	var ticket models.RecoveryRequest
	if err := database.DB.First(&ticket, "id = ?", ticketID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Recovery ticket not found"})
	}
	if ticket.Status != "pending" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Only pending tickets can be approved"})
	}

	var req struct {
		UserID     string `json:"user_id"`
		ReviewNote string `json:"review_note"`
	}
	_ = c.BodyParser(&req)

	targetUserID := strings.TrimSpace(req.UserID)
	if targetUserID == "" {
		targetUserID = ticket.UserID
	}
	if targetUserID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Ticket has no matched user_id; pass user_id in request body to approve"})
	}

	var user models.User
	if err := database.DB.First(&user, "id = ?", targetUserID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Target user not found"})
	}

	rawToken, err := oauth.RandomURLToken(32)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate recovery link token"})
	}

	now := time.Now()
	exp := now.Add(recoveryTicketTokenExpiry)
	err = database.DB.Model(&ticket).Updates(map[string]interface{}{
		"user_id":             user.ID,
		"status":              "approved",
		"review_note":         strings.TrimSpace(req.ReviewNote),
		"approved_token_hash": auth.HashToken(rawToken),
		"approved_expires_at": &exp,
		"reviewed_at":         &now,
	}).Error
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to approve recovery ticket"})
	}

	recoverURL := fmt.Sprintf("%s/auth/recover?token=%s", frontendBaseURL(), rawToken)
	emailSent := false
	if sendErr := lhmail.SendRecoveryApprovedEmail(ticket.NewEmail, recoverURL); sendErr != nil {
		if sendErr == lhmail.ErrNotConfigured {
			log.Printf("SMTP_HOST not set. Mocking approved recovery link to %s: %s", ticket.NewEmail, recoverURL)
		} else {
			log.Printf("recovery: failed sending approved link to %s: %v", ticket.NewEmail, sendErr)
		}
	} else {
		emailSent = true
	}

	database.DB.First(&ticket, "id = ?", ticket.ID)
	resp := fiber.Map{
		"ok":         true,
		"ticket":     ticket,
		"email_sent": emailSent,
	}
	if !lhmail.IsConfigured() && !isProductionEnv() {
		resp["dev_recovery_url"] = recoverURL
	}
	return c.JSON(resp)
}

// AdminDenyRecoveryRequest handles POST /api/admin/recovery-requests/:id/deny.
func AdminDenyRecoveryRequest(c *fiber.Ctx) error {
	ticketID := strings.TrimSpace(c.Params("id"))
	var ticket models.RecoveryRequest
	if err := database.DB.First(&ticket, "id = ?", ticketID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Recovery ticket not found"})
	}
	if ticket.Status != "pending" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Only pending tickets can be denied"})
	}

	var req struct {
		ReviewNote string `json:"review_note"`
	}
	_ = c.BodyParser(&req)

	now := time.Now()
	if err := database.DB.Model(&ticket).Updates(map[string]interface{}{
		"status":      "denied",
		"review_note": strings.TrimSpace(req.ReviewNote),
		"reviewed_at": &now,
	}).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to deny recovery ticket"})
	}

	database.DB.First(&ticket, "id = ?", ticket.ID)
	return c.JSON(fiber.Map{"ok": true, "ticket": ticket})
}
