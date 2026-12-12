package handlers

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/mail"
	"github.com/limitless-hoops/api/models"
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

// Send OTP via SMTP (or log to stdout in dev when SMTP_HOST is unset)
func sendEmailOTP(email string, code string) error {
	textBody := fmt.Sprintf("Your 6-digit Limitless Hoops verification code is: %s\n\nThis code will expire in 10 minutes.", code)
	htmlBody := fmt.Sprintf("<h2>Verify your email</h2><p>Your 6-digit verification code is: <strong>%s</strong></p><p>This code will expire in 10 minutes.</p>", code)

	err := mail.Send(email, "Your Verification Code", textBody, htmlBody)
	if errors.Is(err, mail.ErrNotConfigured) {
		log.Printf("SMTP_HOST not set. Mocking email to %s with code %s\n", email, code)
		return nil
	}
	if err != nil {
		log.Printf("Failed to send email to %s: %v", email, err)
		return err
	}
	return nil
}

func isTwilioConfigured() bool {
	return strings.TrimSpace(os.Getenv("TWILIO_ACCOUNT_SID")) != "" &&
		strings.TrimSpace(os.Getenv("TWILIO_AUTH_TOKEN")) != "" &&
		strings.TrimSpace(os.Getenv("TWILIO_FROM_NUMBER")) != ""
}

func isMockSMSPreviewEnabled() bool {
	if isTwilioConfigured() {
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

// Send OTP via Twilio Messages REST API when configured, or free mock logging in dev.
func sendPhoneOTP(phone string, code string) error {
	if !isTwilioConfigured() {
		log.Printf("TWILIO not configured. Mocking SMS to %s with code %s\n", phone, code)
		return nil
	}

	sid := strings.TrimSpace(os.Getenv("TWILIO_ACCOUNT_SID"))
	token := strings.TrimSpace(os.Getenv("TWILIO_AUTH_TOKEN"))
	from := strings.TrimSpace(os.Getenv("TWILIO_FROM_NUMBER"))

	endpoint := fmt.Sprintf("https://api.twilio.com/2010-04-01/Accounts/%s/Messages.json", url.PathEscape(sid))
	form := url.Values{
		"To":   {phone},
		"From": {from},
		"Body": {fmt.Sprintf("Your Limitless Hoops verification code is: %s. It expires in 10 minutes.", code)},
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.SetBasicAuth(sid, token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("Failed to send SMS to %s: %v", phone, err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		log.Printf("Twilio SMS returned HTTP %d for %s", resp.StatusCode, phone)
		return fmt.Errorf("twilio returned status %d", resp.StatusCode)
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
