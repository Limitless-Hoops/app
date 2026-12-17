package handlers

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/mail"
	"github.com/limitless-hoops/api/models"
	"github.com/limitless-hoops/api/sms"
)

// Generate a 6-digit code securely
func generateOTPCode() string {
	b := make([]byte, 3)
	rand.Read(b)
	code := fmt.Sprintf("%06d", int(b[0])<<16|int(b[1])<<8|int(b[2]))
	return code[len(code)-6:] // ensure exactly 6 digits
}

// Generate and save an OTP to the database for a target email/phone ID.
// If pendingValue is non-empty, the verified contact value swaps atomically on verification.
func createPendingOTP(targetID string, targetType string, pendingValue string) (*models.ContactVerification, error) {
	// First, invalidate any existing OTPs for this target
	database.DB.Where("target_id = ? AND target_type = ?", targetID, targetType).Delete(&models.ContactVerification{})

	code := generateOTPCode()
	ver := models.ContactVerification{
		ID:           uuid.New().String(),
		TargetID:     targetID,
		TargetType:   targetType,
		PendingValue: pendingValue,
		Code:         code,
		ExpiresAt:    time.Now().Add(10 * time.Minute), // 10 min expiration
	}

	if err := database.DB.Create(&ver).Error; err != nil {
		return nil, err
	}
	return &ver, nil
}

func createOTP(targetID string, targetType string) (*models.ContactVerification, error) {
	return createPendingOTP(targetID, targetType, "")
}

func latestPendingValue(targetID string, targetType string) string {
	var ver models.ContactVerification
	if err := database.DB.Where("target_id = ? AND target_type = ? AND pending_value != ?", targetID, targetType, "").
		Order("created_at DESC").First(&ver).Error; err == nil {
		return ver.PendingValue
	}
	return ""
}

// sendEmailOTP sends a branded verification email using the default contact verification purpose.
func sendEmailOTP(email string, code string) error {
	return sendEmailOTPForPurpose(email, code, mail.PurposeContactVerify, "")
}

// sendEmailOTPForPurpose delivers a context-aware branded verification email
// via SMTP (or logs to stdout in dev when SMTP_HOST is unset).
func sendEmailOTPForPurpose(email, code string, purpose mail.VerificationPurpose, verifyURL string) error {
	err := mail.SendVerificationEmail(mail.VerificationEmailData{
		RecipientEmail: email,
		Code:           code,
		Purpose:        purpose,
		VerifyURL:      verifyURL,
	})
	if errors.Is(err, mail.ErrNotConfigured) {
		log.Printf("SMTP_HOST not set. Mocking email to %s with code %s\n", email, code)
		return nil
	}
	if err != nil {
		log.Printf("Failed to send email to %s: %v", email, err)
		// TODO: Remove this temporary staging fallback before production launch so
		// SMTP delivery failures surface properly once a live email relay is configured.
		if isMockEmailPreviewEnabled() {
			log.Printf("Mocking email fallback to %s with code %s\n", email, code)
			return nil
		}
		return err
	}
	return nil
}

func isMockEmailPreviewEnabled() bool {
	// TODO: Remove this temporary staging override before production launch so
	// email OTP codes are never exposed in API responses when email relay is live.
	return true
}

func isSMSConfigured() bool {
	return sms.IsConfigured()
}

func isMockSMSPreviewEnabled() bool {
	// TODO: Remove this temporary staging override before production launch so
	// phone OTP codes are never exposed in API responses when SMS is live.
	return true
	if sms.IsConfigured() {
		return false
	}
	for _, key := range []string{"APP_ENV", "GO_ENV", "NODE_ENV"} {
		if strings.EqualFold(strings.TrimSpace(os.Getenv(key)), "production") {
			return false
		}
	}
	flag := strings.TrimSpace(strings.ToLower(os.Getenv("SMS_DEV_MOCK")))
	if flag == "false" || flag == "0" {
		return false
	}
	if flag == "true" || flag == "1" {
		return true
	}
	pub := strings.ToLower(os.Getenv("API_PUBLIC_URL") + " " + frontendBaseURL())
	return strings.Contains(pub, "localhost") || strings.Contains(pub, "127.0.0.1")
}

// sendPhoneOTP dispatches a verification SMS through the configured sms provider
// (Telnyx, AWS SNS, Twilio, or mock logging in local dev).
func sendPhoneOTP(phone string, code string) error {
	body := fmt.Sprintf("Your Limitless Hoops verification code is: %s. It expires in 10 minutes.", code)
	if err := sms.Send(context.Background(), phone, body); err != nil {
		log.Printf("Failed to send SMS to %s: %v", phone, err)
		return err
	}
	return nil
}

// validateOTPWithPending checks the OTP code without deleting until caller commits.
func validateOTPWithPending(targetID string, targetType string, code string) (*models.ContactVerification, bool) {
	var ver models.ContactVerification
	err := database.DB.Where("target_id = ? AND target_type = ? AND code = ? AND expires_at > ?", targetID, targetType, code, time.Now()).First(&ver).Error
	if err != nil {
		return nil, false
	}
	return &ver, true
}

// Validate an OTP code (single-use)
func validateOTP(targetID string, targetType string, code string) bool {
	ver, ok := validateOTPWithPending(targetID, targetType, code)
	if !ok {
		return false
	}
	database.DB.Delete(ver)
	return true
}
