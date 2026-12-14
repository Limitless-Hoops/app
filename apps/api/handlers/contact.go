package handlers

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
	"gorm.io/gorm"
)

// resolveUserID looks up the authenticated user's ID from the verified access token.
func resolveUserID(c *fiber.Ctx) (string, error) {
	sub, ok := c.Locals("user_id").(string)
	if !ok || sub == "" {
		return "", fiber.NewError(fiber.StatusUnauthorized, "Missing user ID in token")
	}
	return sub, nil
}

// ─── Emails ─────────────────────────────────────────────────────────────────

func GetMyEmails(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	var emails []models.UserEmail
	if err := database.DB.Where("user_id = ?", userID).Find(&emails).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch emails"})
	}

	return c.JSON(emails)
}

type AddEmailRequest struct {
	Email string `json:"email"`
	Label string `json:"label"`
}

func AddEmail(c *fiber.Ctx) error {

	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	var req AddEmailRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	req.Email = normalizeEmail(req.Email)
	if !validEmail(req.Email) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Please enter a valid email address"})
	}

	var count int64
	database.DB.Model(&models.UserEmail{}).Where("user_id = ?", userID).Count(&count)
	if count >= 2 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Maximum of 2 emails allowed per account"})
	}

	var existing models.UserEmail
	if err := database.DB.Where("LOWER(email) = ? AND user_id = ?", req.Email, userID).First(&existing).Error; err == nil {
		if existing.IsVerified {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "This email is already added and verified on your account."})
		}
		// Email already exists but unverified, just trigger resend
		otp, err := createOTP(existing.ID, "email")
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate OTP"})
		}
		if sendErr := sendEmailOTP(existing.Email, otp.Code); sendErr != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to send email. Check API logs or SMTP configuration."})
		}
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"message": "Verification email resent.",
			"email":   existing,
		})
	}

	newEmail := models.UserEmail{
		ID:             uuid.New().String(),
		UserID:         userID,
		Email:          req.Email,
		IsPrimary:      false,
		IsVerified:     false, // Verification flow handled separately
		SourceProvider: "manual",
		Label:          req.Label,
		CreatedAt:      time.Now(),
	}

	if err := database.DB.Create(&newEmail).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Failed to add email",
			"details": err.Error(),
		})
	}

	// Trigger email verification OTP via SMTP
	otp, err := createOTP(newEmail.ID, "email")
	if err != nil {
		database.DB.Delete(&newEmail)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate OTP"})
	}
	if sendErr := sendEmailOTP(newEmail.Email, otp.Code); sendErr != nil {
		// Rollback the creation if we can't deliver the OTP
		if delErr := database.DB.Delete(&newEmail).Error; delErr != nil {
			log.Printf("Failed to rollback unverified email %s: %v", newEmail.ID, delErr)
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to send email. Check API logs or SMTP configuration."})
	}

	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:   userID,
		Category: "account",
		Priority: "low",
		Title:    "Email address added",
		Summary:  fmt.Sprintf("Added email address %s (pending verification).", newEmail.Email),
	})

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"message": "Email added. Verification required before it can be used for login.",
		"email":   newEmail,
	})
}

func DeleteEmail(c *fiber.Ctx) error {

	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	id := c.Params("id")
	var target models.UserEmail
	if err := database.DB.Where("id = ? AND user_id = ?", id, userID).First(&target).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Email record not found"})
	}

	if target.IsPrimary {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot delete the primary email"})
	}

	// Guard: must not be the only email
	var count int64
	database.DB.Model(&models.UserEmail{}).Where("user_id = ?", userID).Count(&count)
	if count <= 1 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot delete the only email on the account"})
	}

	database.DB.Where("target_id = ? AND target_type = ?", target.ID, "email").Delete(&models.NotificationPreference{})
	database.DB.Where("target_id = ? AND target_type = ?", target.ID, "email").Delete(&models.ContactVerification{})
	if err := database.DB.Delete(&target).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete email"})
	}

	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:   userID,
		Category: "account",
		Priority: "low",
		Title:    "Email address removed",
		Summary:  fmt.Sprintf("Removed secondary email address %s.", target.Email),
	})

	return c.JSON(fiber.Map{"message": "Email deleted"})
}

func SetPrimaryEmail(c *fiber.Ctx) error {

	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	id := c.Params("id")

	var target models.UserEmail
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		// Verify target belongs to user
		if err := tx.Where("id = ? AND user_id = ?", id, userID).First(&target).Error; err != nil {
			return fiber.NewError(fiber.StatusNotFound, "Email record not found")
		}
		if !target.IsVerified {
			return fiber.NewError(fiber.StatusBadRequest, "Verify this email address before making it primary")
		}

		// Primary emails are globally unique across accounts so login always resolves unambiguously.
		var conflicting models.UserEmail
		if err := tx.Where("LOWER(email) = ? AND is_primary = ? AND user_id != ?", normalizeEmail(target.Email), true, userID).First(&conflicting).Error; err == nil {
			return fiber.NewError(fiber.StatusConflict, "This email is already the primary email on another account")
		}

		// Demote all other emails for this user
		if err := tx.Model(&models.UserEmail{}).
			Where("user_id = ? AND id != ?", userID, id).
			Update("is_primary", false).Error; err != nil {
			return err
		}

		// Promote target
		if err := tx.Model(&target).Update("is_primary", true).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		if fe, ok := err.(*fiber.Error); ok {
			return c.Status(fe.Code).JSON(fiber.Map{"error": fe.Message})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update primary email"})
	}

	dispatchUserNotification(NotificationDispatchInput{
		UserID:      userID,
		Category:    "security",
		Priority:    "medium",
		Title:       "Primary email updated",
		Summary:     fmt.Sprintf("Your primary login email was changed to %s.", target.Email),
		ActionLabel: "Review Login & Security",
		ActionHref:  "/account?tab=security&focus=emails",
		AllowSMS:    true,
	})

	return c.JSON(fiber.Map{"message": "Primary email updated"})
}

// ─── Phones ─────────────────────────────────────────────────────────────────

func GetMyPhones(c *fiber.Ctx) error {

	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	var phones []models.UserPhone
	if err := database.DB.Where("user_id = ?", userID).Find(&phones).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch phones"})
	}

	return c.JSON(phones)
}

type AddPhoneRequest struct {
	Phone string `json:"phone"`
	Label string `json:"label"`
}

func AddPhone(c *fiber.Ctx) error {

	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	var req AddPhoneRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	req.Phone = normalizePhone(req.Phone)
	if !validPhoneE164(req.Phone) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Please enter a valid 10-digit phone number"})
	}

	var count int64
	database.DB.Model(&models.UserPhone{}).Where("user_id = ?", userID).Count(&count)
	if count >= 2 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Maximum of 2 phone numbers allowed per account"})
	}

	var existing models.UserPhone
	if err := database.DB.Where("phone = ? AND user_id = ?", req.Phone, userID).First(&existing).Error; err == nil {
		if existing.IsVerified {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "This phone number is already added and verified on your account."})
		}
		// Phone already exists but unverified, just trigger resend
		otp, err := createOTP(existing.ID, "phone")
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate OTP"})
		}
		if sendErr := sendPhoneOTP(existing.Phone, otp.Code); sendErr != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to send SMS."})
		}
		resp := fiber.Map{
			"message": "Verification code resent.",
			"phone":   existing,
		}
		if isMockSMSPreviewEnabled() {
			resp["dev_sms_code"] = otp.Code
		}
		return c.Status(fiber.StatusOK).JSON(resp)
	}

	newPhone := models.UserPhone{
		ID:         uuid.New().String(),
		UserID:     userID,
		Phone:      req.Phone,
		IsPrimary:  false,
		IsVerified: false, // Verification flow handled separately
		Label:      req.Label,
		CreatedAt:  time.Now(),
	}

	if err := database.DB.Create(&newPhone).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Failed to add phone",
			"details": err.Error(),
		})
	}

	// Trigger SMS verification via Twilio
	otp, err := createOTP(newPhone.ID, "phone")
	if err != nil {
		database.DB.Delete(&newPhone)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate OTP"})
	}
	if sendErr := sendPhoneOTP(newPhone.Phone, otp.Code); sendErr != nil {
		// Rollback the creation if we can't deliver the OTP
		if delErr := database.DB.Delete(&newPhone).Error; delErr != nil {
			log.Printf("Failed to rollback unverified phone %s: %v", newPhone.ID, delErr)
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to send SMS."})
	}

	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:   userID,
		Category: "account",
		Priority: "low",
		Title:    "Phone number added",
		Summary:  fmt.Sprintf("Added phone number %s (pending verification).", newPhone.Phone),
	})

	resp := fiber.Map{
		"message": "Phone added. Verification required.",
		"phone":   newPhone,
	}
	if isMockSMSPreviewEnabled() {
		resp["dev_sms_code"] = otp.Code
	}
	return c.Status(fiber.StatusCreated).JSON(resp)
}

func DeletePhone(c *fiber.Ctx) error {

	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	id := c.Params("id")
	var target models.UserPhone
	if err := database.DB.Where("id = ? AND user_id = ?", id, userID).First(&target).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Phone record not found"})
	}

	if target.IsPrimary {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot delete the primary phone"})
	}

	// Guard: must not be the only phone
	var count int64
	database.DB.Model(&models.UserPhone{}).Where("user_id = ?", userID).Count(&count)
	if count <= 1 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot delete the only phone on the account"})
	}

	// Guard: if this is the user's last verified phone and they are an emergency contact, block deletion
	if target.IsVerified {
		var otherVerifiedCount int64
		database.DB.Model(&models.UserPhone{}).Where("user_id = ? AND id <> ? AND is_verified = ?", userID, target.ID, true).Count(&otherVerifiedCount)
		if otherVerifiedCount == 0 {
			var emCount int64
			database.DB.Model(&models.PlayerEmergencyContact{}).Where("contact_type = 'user' AND contact_id = ?", userID).Count(&emCount)
			if emCount > 0 {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot delete your only verified phone while you are assigned as an emergency contact"})
			}
		}
	}

	database.DB.Where("target_id = ? AND target_type = ?", target.ID, "phone").Delete(&models.NotificationPreference{})
	database.DB.Where("target_id = ? AND target_type = ?", target.ID, "phone").Delete(&models.ContactVerification{})
	if err := database.DB.Delete(&target).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete phone"})
	}

	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:   userID,
		Category: "account",
		Priority: "low",
		Title:    "Phone number removed",
		Summary:  fmt.Sprintf("Removed secondary phone number %s.", target.Phone),
	})

	return c.JSON(fiber.Map{"message": "Phone deleted"})
}

func SetPrimaryPhone(c *fiber.Ctx) error {

	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	id := c.Params("id")

	var target models.UserPhone
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		// Verify target belongs to user
		if err := tx.Where("id = ? AND user_id = ?", id, userID).First(&target).Error; err != nil {
			return fiber.NewError(fiber.StatusNotFound, "Phone record not found")
		}
		if !target.IsVerified {
			return fiber.NewError(fiber.StatusBadRequest, "Verify this phone number before making it primary")
		}

		// Primary phones are globally unique across accounts.
		var conflicting models.UserPhone
		if err := tx.Where("phone = ? AND is_primary = ? AND user_id != ?", target.Phone, true, userID).First(&conflicting).Error; err == nil {
			return fiber.NewError(fiber.StatusConflict, "This phone number is already the primary phone on another account")
		}

		// Demote all other phones for this user
		if err := tx.Model(&models.UserPhone{}).
			Where("user_id = ? AND id != ?", userID, id).
			Update("is_primary", false).Error; err != nil {
			return err
		}

		// Promote target
		if err := tx.Model(&target).Update("is_primary", true).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		if fe, ok := err.(*fiber.Error); ok {
			return c.Status(fe.Code).JSON(fiber.Map{"error": fe.Message})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update primary phone"})
	}

	dispatchUserNotification(NotificationDispatchInput{
		UserID:      userID,
		Category:    "security",
		Priority:    "medium",
		Title:       "Primary phone number updated",
		Summary:     fmt.Sprintf("Your primary phone number was changed to %s.", target.Phone),
		ActionLabel: "Review Login & Security",
		ActionHref:  "/account?tab=security&focus=phones",
		AllowSMS:    true,
	})

	return c.JSON(fiber.Map{"message": "Primary phone updated"})
}

type VerifyCodeRequest struct {
	Code string `json:"code"`
}

func VerifyEmail(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	id := c.Params("id")
	var req VerifyCodeRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	ver, ok := validateOTPWithPending(id, "email", strings.TrimSpace(req.Code))
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid or expired verification code."})
	}

	wasEmailEdit := strings.TrimSpace(ver.PendingValue) != ""
	var target models.UserEmail
	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND user_id = ?", id, userID).First(&target).Error; err != nil {
			return fiber.NewError(fiber.StatusNotFound, "Email record not found")
		}

		if ver.PendingValue != "" {
			nextEmail := normalizeEmail(ver.PendingValue)
			var sameUser models.UserEmail
			if err := tx.First(&sameUser, "LOWER(email) = ? AND user_id = ? AND id != ?", nextEmail, userID, target.ID).Error; err == nil {
				return fiber.NewError(fiber.StatusConflict, "This email is already on your account")
			}
			if target.IsPrimary {
				var primaryConflict models.UserEmail
				if err := tx.First(&primaryConflict, "LOWER(email) = ? AND is_primary = ? AND user_id != ?", nextEmail, true, userID).Error; err == nil {
					return fiber.NewError(fiber.StatusConflict, "This email is already the primary email on another account")
				}
			}
			if err := tx.Model(&target).Updates(map[string]interface{}{
				"email":           nextEmail,
				"is_verified":     true,
				"source_provider": "manual",
			}).Error; err != nil {
				return err
			}
			target.Email = nextEmail
			target.SourceProvider = "manual"
		} else {
			if err := tx.Model(&target).Update("is_verified", true).Error; err != nil {
				return err
			}
		}
		target.IsVerified = true
		if err := ensureNotificationPrefsForTargetTx(tx, userID, "email", target.ID); err != nil {
			return err
		}
		return tx.Delete(ver).Error
	})
	if txErr != nil {
		if fe, ok := txErr.(*fiber.Error); ok {
			return c.Status(fe.Code).JSON(fiber.Map{"error": fe.Message})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to verify email"})
	}

	if wasEmailEdit {
		dispatchUserNotification(NotificationDispatchInput{
			UserID:      userID,
			Category:    "security",
			Priority:    "medium",
			Title:       "Email address updated",
			Summary:     fmt.Sprintf("Your account email address was verified and updated to %s.", target.Email),
			ActionLabel: "Review Login & Security",
			ActionHref:  "/account?tab=security&focus=emails",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Email verified successfully",
		"email":   target,
	})
}

func ResendEmailVerification(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	id := c.Params("id")
	var target models.UserEmail
	if err := database.DB.Where("id = ? AND user_id = ?", id, userID).First(&target).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Email not found"})
	}

	pending := latestPendingValue(target.ID, "email")
	recipient := target.Email
	if pending != "" {
		recipient = pending
	}

	// Trigger email verification OTP via SMTP
	otp, err := createPendingOTP(target.ID, "email", pending)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate OTP"})
	}
	if sendErr := sendEmailOTP(recipient, otp.Code); sendErr != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to send email. Check API logs or SMTP configuration."})
	}

	return c.JSON(fiber.Map{"message": "Verification code resent"})
}

func VerifyPhone(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	id := c.Params("id")
	var req VerifyCodeRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	ver, ok := validateOTPWithPending(id, "phone", strings.TrimSpace(req.Code))
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid or expired verification code."})
	}

	wasPhoneEdit := strings.TrimSpace(ver.PendingValue) != ""
	var target models.UserPhone
	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND user_id = ?", id, userID).First(&target).Error; err != nil {
			return fiber.NewError(fiber.StatusNotFound, "Phone record not found")
		}

		if ver.PendingValue != "" {
			nextPhone := normalizePhone(ver.PendingValue)
			var sameUser models.UserPhone
			if err := tx.First(&sameUser, "phone = ? AND user_id = ? AND id != ?", nextPhone, userID, target.ID).Error; err == nil {
				return fiber.NewError(fiber.StatusConflict, "This phone number is already on your account")
			}
			if target.IsPrimary {
				var primaryConflict models.UserPhone
				if err := tx.First(&primaryConflict, "phone = ? AND is_primary = ? AND user_id != ?", nextPhone, true, userID).Error; err == nil {
					return fiber.NewError(fiber.StatusConflict, "This phone number is already the primary phone on another account")
				}
			}
			if err := tx.Model(&target).Updates(map[string]interface{}{
				"phone":       nextPhone,
				"is_verified": true,
			}).Error; err != nil {
				return err
			}
			target.Phone = nextPhone
		} else {
			if err := tx.Model(&target).Update("is_verified", true).Error; err != nil {
				return err
			}
		}
		target.IsVerified = true
		if err := ensureNotificationPrefsForTargetTx(tx, userID, "phone", target.ID); err != nil {
			return err
		}
		return tx.Delete(ver).Error
	})
	if txErr != nil {
		if fe, ok := txErr.(*fiber.Error); ok {
			return c.Status(fe.Code).JSON(fiber.Map{"error": fe.Message})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to verify phone"})
	}

	if wasPhoneEdit {
		dispatchUserNotification(NotificationDispatchInput{
			UserID:      userID,
			Category:    "security",
			Priority:    "medium",
			Title:       "Phone number updated",
			Summary:     fmt.Sprintf("Your account phone number was verified and updated to %s.", target.Phone),
			ActionLabel: "Review Login & Security",
			ActionHref:  "/account?tab=security&focus=phones",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Phone verified successfully",
		"phone":   target,
	})
}

func ResendPhoneVerification(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}

	id := c.Params("id")
	var target models.UserPhone
	if err := database.DB.Where("id = ? AND user_id = ?", id, userID).First(&target).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Phone not found"})
	}

	pending := latestPendingValue(target.ID, "phone")
	recipient := target.Phone
	if pending != "" {
		recipient = pending
	}

	// Trigger SMS OTP (Twilio when configured, or free mock in local dev)
	otp, err := createPendingOTP(target.ID, "phone", pending)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate OTP"})
	}
	if sendErr := sendPhoneOTP(recipient, otp.Code); sendErr != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to send SMS."})
	}

	resp := fiber.Map{"message": "Verification code resent"}
	if isMockSMSPreviewEnabled() {
		resp["dev_sms_code"] = otp.Code
	}
	return c.JSON(resp)
}

// --- UPDATE HANDLERS ---

type UpdateContactRequest struct {
	Value string `json:"value"`
}

func UpdateEmail(c *fiber.Ctx) error {
	id := c.Params("id")
	sub, _ := c.Locals("user_id").(string)

	var req UpdateContactRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	var email models.UserEmail
	if err := database.DB.First(&email, "id = ? AND user_id = ?", id, sub).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Email not found"})
	}

	nextEmail := normalizeEmail(req.Value)
	if !validEmail(nextEmail) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Please enter a valid email address"})
	}

	if email.Email != nextEmail {
		// Prevent duplicates on the same user account.
		var sameUser models.UserEmail
		if err := database.DB.First(&sameUser, "LOWER(email) = ? AND user_id = ? AND id != ?", nextEmail, sub, email.ID).Error; err == nil {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "This email is already on your account"})
		}
		// Primary emails must remain unique across all accounts; secondary emails may be shared.
		if email.IsPrimary {
			var primaryConflict models.UserEmail
			if err := database.DB.First(&primaryConflict, "LOWER(email) = ? AND is_primary = ? AND user_id != ?", nextEmail, true, sub).Error; err == nil {
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "This email is already the primary email on another account"})
			}
		}

		// Protect verified or primary emails with verify-before-replace so a typo never locks out the account.
		if email.IsPrimary || email.IsVerified {
			otp, otpErr := createPendingOTP(email.ID, "email", nextEmail)
			if otpErr != nil {
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate verification code"})
			}
			if sendErr := sendEmailOTP(nextEmail, otp.Code); sendErr != nil {
				database.DB.Delete(otp)
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to send verification code"})
			}
			return c.JSON(fiber.Map{
				"id":                    email.ID,
				"user_id":               email.UserID,
				"email":                 email.Email,
				"is_primary":            email.IsPrimary,
				"is_verified":           email.IsVerified,
				"source_provider":       email.SourceProvider,
				"label":                 email.Label,
				"created_at":            email.CreatedAt,
				"pending_value":         nextEmail,
				"verification_required": true,
			})
		}

		email.Email = nextEmail
		email.IsVerified = false
		email.SourceProvider = "manual"
		if err := database.DB.Save(&email).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update email"})
		}
		if otp, otpErr := createOTP(email.ID, "email"); otpErr == nil {
			_ = sendEmailOTP(email.Email, otp.Code)
		}
	}

	return c.JSON(email)
}

func UpdatePhone(c *fiber.Ctx) error {
	id := c.Params("id")
	sub, _ := c.Locals("user_id").(string)

	var req UpdateContactRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	var phone models.UserPhone
	if err := database.DB.First(&phone, "id = ? AND user_id = ?", id, sub).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Phone not found"})
	}

	normalizedPhone := normalizePhone(req.Value)
	if !validPhoneE164(normalizedPhone) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Please enter a valid 10-digit phone number"})
	}

	if phone.Phone != normalizedPhone {
		var sameUser models.UserPhone
		if err := database.DB.First(&sameUser, "phone = ? AND user_id = ? AND id != ?", normalizedPhone, sub, phone.ID).Error; err == nil {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "This phone number is already on your account"})
		}
		if phone.IsPrimary {
			var primaryConflict models.UserPhone
			if err := database.DB.First(&primaryConflict, "phone = ? AND is_primary = ? AND user_id != ?", normalizedPhone, true, sub).Error; err == nil {
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "This phone number is already the primary phone on another account"})
			}
		}

		if phone.IsPrimary || phone.IsVerified {
			otp, otpErr := createPendingOTP(phone.ID, "phone", normalizedPhone)
			if otpErr != nil {
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate verification code"})
			}
			if sendErr := sendPhoneOTP(normalizedPhone, otp.Code); sendErr != nil {
				database.DB.Delete(otp)
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to send SMS."})
			}
			resp := fiber.Map{
				"id":                    phone.ID,
				"user_id":               phone.UserID,
				"phone":                 phone.Phone,
				"is_primary":            phone.IsPrimary,
				"is_verified":           phone.IsVerified,
				"label":                 phone.Label,
				"created_at":            phone.CreatedAt,
				"pending_value":         normalizedPhone,
				"verification_required": true,
			}
			if isMockSMSPreviewEnabled() {
				resp["dev_sms_code"] = otp.Code
			}
			return c.JSON(resp)
		}

		phone.Phone = normalizedPhone
		phone.IsVerified = false
		if err := database.DB.Save(&phone).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update phone"})
		}
		if otp, otpErr := createOTP(phone.ID, "phone"); otpErr == nil {
			_ = sendPhoneOTP(phone.Phone, otp.Code)
			if isMockSMSPreviewEnabled() {
				return c.JSON(fiber.Map{
					"id":           phone.ID,
					"user_id":      phone.UserID,
					"phone":        phone.Phone,
					"is_primary":   phone.IsPrimary,
					"is_verified":  phone.IsVerified,
					"label":        phone.Label,
					"created_at":   phone.CreatedAt,
					"dev_sms_code": otp.Code,
				})
			}
		}
	}

	return c.JSON(phone)
}
