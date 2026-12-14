package handlers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
)

type capturedDispatches struct {
	securityEmails []string
	billingEmails  []string
	contactNotices []string
	smsTargets     []string
}

func installCaptureHooks(t *testing.T) *capturedDispatches {
	t.Helper()
	prev := activeNotifyHooks
	cap := &capturedDispatches{}
	activeNotifyHooks = notifyDeliveryHooks{
		sync: true,
		sendSecurityEmail: func(to, title, detail, ctaURL string) error {
			cap.securityEmails = append(cap.securityEmails, to)
			return nil
		},
		sendBillingEmail: func(to, title, detail, ctaURL string) error {
			cap.billingEmails = append(cap.billingEmails, to)
			return nil
		},
		sendContactDesignationEmail: func(to, ownerName, roleSummary, ctaURL string) error {
			cap.contactNotices = append(cap.contactNotices, to+"|"+roleSummary)
			return nil
		},
		sendSMS: func(ctx context.Context, to, body string) error {
			cap.smsTargets = append(cap.smsTargets, to+"|"+body)
			return nil
		},
	}
	t.Cleanup(func() {
		activeNotifyHooks = prev
	})
	return cap
}

func signStripeTestPayload(secret string, payload []byte) string {
	ts := time.Now().Unix()
	signed := fmt.Sprintf("%d.%s", ts, string(payload))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signed))
	return fmt.Sprintf("t=%d,v1=%s", ts, hex.EncodeToString(mac.Sum(nil)))
}

func TestNotificationDispatcherAndEvents(t *testing.T) {
	setupHandlerTestDB(t)
	_ = database.MigrateHouseholdSchema(database.DB)
	_ = database.DB.AutoMigrate(
		&models.RecoveryCode{},
		&models.Membership{},
		&models.StripeEvent{},
		&models.NotificationFeedState{},
		&models.NotificationEvent{},
	)

	cap := installCaptureHooks(t)
	now := time.Now()
	uid := uuid.New().String()
	hhID := uuid.New().String()
	playerID := uuid.New().String()
	stripeCustomerID := "cus_test_" + uid[:8]
	stripeEventIDs := []string{
		"evt_chk_" + uid[:8],
		"evt_fail_" + uid[:8],
	}

	user := models.User{
		ID:               uid,
		FirstName:        "Jordan",
		LastName:         "Coach",
		DOB:              "1985-04-12",
		Gender:           "male",
		StripeCustomerID: stripeCustomerID,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}

	primEmail := models.UserEmail{
		ID: uuid.New().String(), UserID: uid, Email: "primary-" + uid[:8] + "@example.com",
		IsPrimary: true, IsVerified: true, Label: "Primary", CreatedAt: now,
	}
	secEmail := models.UserEmail{
		ID: uuid.New().String(), UserID: uid, Email: "secondary-" + uid[:8] + "@example.com",
		IsPrimary: false, IsVerified: true, Label: "Secondary", CreatedAt: now.Add(time.Second),
	}
	suffix := fmt.Sprintf("%04d", time.Now().UnixNano()%10000)
	primPhone := models.UserPhone{
		ID: uuid.New().String(), UserID: uid, Phone: "+1555100" + suffix,
		IsPrimary: true, IsVerified: true, Label: "Mobile", CreatedAt: now,
	}
	unverifiedPhone := models.UserPhone{
		ID: uuid.New().String(), UserID: uid, Phone: "+1555200" + suffix,
		IsPrimary: false, IsVerified: false, Label: "Unverified", CreatedAt: now.Add(time.Second),
	}

	database.DB.Create(&primEmail)
	database.DB.Create(&secEmail)
	database.DB.Create(&primPhone)
	database.DB.Create(&unverifiedPhone)
	database.DB.Create(&models.Household{ID: hhID, OwnerID: uid, CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.Player{ID: playerID, FirstName: "Sam", LastName: "Coach", CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.HouseholdPlayer{HouseholdID: hhID, PlayerID: playerID, Relationship: "parent_guardian"})

	contactID := uuid.New().String()
	contact := models.HouseholdContact{
		ID:            contactID,
		HouseholdID:   hhID,
		FirstName:     "Casey",
		LastName:      "Partner",
		DOB:           "1987-06-15",
		Gender:        "female",
		Email:         "spouse-" + uid[:8] + "@example.com",
		Phone:         "+1555300" + suffix,
		PhoneVerified: true,
		ReceiveEmail:  true,
		ReceiveSMS:    true,
		AllowRecovery: false,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	database.DB.Create(&contact)

	defer func() {
		database.DB.Delete(&models.StripeEvent{}, "stripe_event_id IN ?", stripeEventIDs)
		database.DB.Delete(&models.Membership{}, "person_id = ?", playerID)
		database.DB.Delete(&models.PlayerEmergencyContact{}, "household_id = ?", hhID)
		database.DB.Delete(&models.HouseholdPlayer{}, "household_id = ?", hhID)
		database.DB.Delete(&models.Player{}, "id = ?", playerID)
		database.DB.Delete(&models.HouseholdContact{}, "household_id = ?", hhID)
		database.DB.Delete(&models.RecoveryCode{}, "user_id = ?", uid)
		database.DB.Delete(&models.NotificationFeedState{}, "user_id = ?", uid)
		database.DB.Delete(&models.NotificationEvent{}, "user_id = ?", uid)
		cleanupTestUsers(uid)
	}()

	ensureAllNotificationPrefsForUser(database.DB, uid)

	// Configure explicit preferences:
	// - secondary email: security OFF, billing OFF (freeing the 2nd billing email slot for the household contact)
	// - primary phone: security ON, billing OFF
	// - contact email/phone: billing ON
	if err := database.DB.Model(&models.NotificationPreference{}).
		Where("user_id = ? AND target_id = ? AND category = ?", uid, secEmail.ID, "security").
		Update("enabled", false).Error; err != nil {
		t.Fatalf("disable secEmail security pref: %v", err)
	}
	if err := database.DB.Model(&models.NotificationPreference{}).
		Where("user_id = ? AND target_id = ? AND category = ?", uid, secEmail.ID, "billing").
		Update("enabled", false).Error; err != nil {
		t.Fatalf("disable secEmail billing pref: %v", err)
	}
	if err := database.DB.Model(&models.NotificationPreference{}).
		Where("user_id = ? AND target_id = ? AND category = ?", uid, primPhone.ID, "billing").
		Update("enabled", false).Error; err != nil {
		t.Fatalf("disable primPhone billing pref: %v", err)
	}
	if err := database.DB.Model(&models.NotificationPreference{}).
		Where("user_id = ? AND target_id = ? AND category = ?", uid, contactID, "billing").
		Update("enabled", true).Error; err != nil {
		t.Fatalf("enable contact billing pref: %v", err)
	}

	// 1. Dispatch a security event (via SetPrimaryEmail) -> reaches primary email & primary phone, NOT disabled secondary email or unverified phone
	app := fiber.New()
	prot := app.Group("/api", func(c *fiber.Ctx) error {
		c.Locals("user_id", uid)
		return c.Next()
	})
	prot.Put("/users/me/emails/:id/set-primary", SetPrimaryEmail)
	prot.Put("/households/:id/contacts/:contactId", UpdateHouseholdContact)
	prot.Get("/users/me/notifications/center", GetNotificationCenter)
	prot.Get("/users/me/notifications/events", GetNotificationEvents)
	prot.Post("/users/me/notifications/center/:id/read", MarkNotificationCenterRead)
	prot.Post("/users/me/notifications/center/:id/dismiss", DismissNotificationCenterItem)
	prot.Post("/users/me/notifications/center/restore", RestoreNotificationCenterItems)
	app.Post("/api/stripe/webhook", HandleStripeWebhook)

	// Switch primary email to secEmail (which has security disabled, primEmail has security enabled)
	reqSetPrim := httptest.NewRequest(http.MethodPut, "/api/users/me/emails/"+secEmail.ID+"/set-primary", nil)
	respSetPrim, err := app.Test(reqSetPrim)
	if err != nil || respSetPrim.StatusCode != http.StatusOK {
		t.Fatalf("SetPrimaryEmail failed: err=%v status=%d", err, respSetPrim.StatusCode)
	}

	if len(cap.securityEmails) != 1 || cap.securityEmails[0] != primEmail.Email {
		t.Fatalf("expected security alert ONLY to primary enabled email %s, got %v", primEmail.Email, cap.securityEmails)
	}
	if len(cap.smsTargets) != 1 || !strings.HasPrefix(cap.smsTargets[0], primPhone.Phone+"|") {
		t.Fatalf("expected SMS ONLY to verified security-enabled phone %s, got %v", primPhone.Phone, cap.smsTargets)
	}

	// 2. Signed Stripe webhook (checkout.session.completed + invoice.payment_failed) -> routes billing to opted-in owner emails + adult contact
	cap.billingEmails = nil
	cap.smsTargets = nil
	prevWebhookSecret := os.Getenv("STRIPE_WEBHOOK_SECRET")
	secret := "whsec_test_notif_dispatcher_secret"
	os.Setenv("STRIPE_WEBHOOK_SECRET", secret)
	t.Cleanup(func() { os.Setenv("STRIPE_WEBHOOK_SECRET", prevWebhookSecret) })

	checkoutPayload, _ := json.Marshal(map[string]interface{}{
		"id":          stripeEventIDs[0],
		"api_version": "2023-10-16",
		"created":     now.Unix(),
		"type":        "checkout.session.completed",
		"data": map[string]interface{}{
			"object": map[string]interface{}{
				"id":       "cs_test_" + uid[:8],
				"customer": stripeCustomerID,
				"mode":     "subscription",
				"metadata": map[string]string{
					"player_id": playerID,
					"plan_type": "annual_varsity",
				},
			},
		},
	})
	reqStripe := httptest.NewRequest(http.MethodPost, "/api/stripe/webhook", bytes.NewReader(checkoutPayload))
	reqStripe.Header.Set("Stripe-Signature", signStripeTestPayload(secret, checkoutPayload))
	respStripe, err := app.Test(reqStripe)
	if err != nil || respStripe.StatusCode != http.StatusOK {
		t.Fatalf("HandleStripeWebhook failed: err=%v status=%d", err, respStripe.StatusCode)
	}

	joinedBilling := strings.Join(cap.billingEmails, ",")
	if !strings.Contains(joinedBilling, primEmail.Email) || !strings.Contains(joinedBilling, contact.Email) {
		t.Fatalf("expected billing emails to include owner and opted-in household contact, got %v", cap.billingEmails)
	}
	if len(cap.smsTargets) != 0 {
		t.Fatalf("expected 0 SMS for routine checkout completion, got %v", cap.smsTargets)
	}

	// Urgent invoice.payment_failed DOES trigger billing SMS to opted-in contact
	failPayload, _ := json.Marshal(map[string]interface{}{
		"id":          stripeEventIDs[1],
		"api_version": "2023-10-16",
		"created":     now.Unix(),
		"type":        "invoice.payment_failed",
		"data": map[string]interface{}{
			"object": map[string]interface{}{
				"id":         "in_test_" + uid[:8],
				"customer":   stripeCustomerID,
				"amount_due": 12500,
			},
		},
	})
	reqFail := httptest.NewRequest(http.MethodPost, "/api/stripe/webhook", bytes.NewReader(failPayload))
	reqFail.Header.Set("Stripe-Signature", signStripeTestPayload(secret, failPayload))
	if respFail, failErr := app.Test(reqFail); failErr != nil || respFail.StatusCode != http.StatusOK {
		t.Fatalf("HandleStripeWebhook payment_failed error: err=%v status=%d", failErr, respFail.StatusCode)
	}
	if len(cap.smsTargets) != 1 || !strings.HasPrefix(cap.smsTargets[0], contact.Phone+"|") {
		t.Fatalf("expected urgent payment_failed SMS ONLY to opted-in contact %s, got %v", contact.Phone, cap.smsTargets)
	}

	// 3. Household contact designation notice when allow_recovery flips false -> true
	cap.smsTargets = nil
	bodyUpdateContact, _ := json.Marshal(map[string]interface{}{
		"first_name":     contact.FirstName,
		"last_name":      contact.LastName,
		"dob":            contact.DOB,
		"gender":         contact.Gender,
		"phone":          contact.Phone,
		"email":          contact.Email,
		"receive_sms":    true,
		"receive_email":  true,
		"allow_recovery": true,
	})
	reqContact := httptest.NewRequest(http.MethodPut, "/api/households/"+hhID+"/contacts/"+contactID, bytes.NewReader(bodyUpdateContact))
	reqContact.Header.Set("Content-Type", "application/json")
	respContact, err := app.Test(reqContact)
	if err != nil || respContact.StatusCode != http.StatusOK {
		t.Fatalf("UpdateHouseholdContact failed: err=%v status=%d", err, respContact.StatusCode)
	}
	if len(cap.contactNotices) != 1 || !strings.Contains(cap.contactNotices[0], contact.Email) {
		t.Fatalf("expected contact recovery designation email to %s, got %v", contact.Email, cap.contactNotices)
	}
	joinedContactSMS := strings.Join(cap.smsTargets, "\n")
	if !strings.Contains(joinedContactSMS, contact.Phone+"|") || !strings.Contains(joinedContactSMS, "Recovery Contact") {
		t.Fatalf("expected contact recovery designation SMS to %s, got %v", contact.Phone, cap.smsTargets)
	}

	// 4. Verify persisted NotificationEvents appear in /notifications/events and /notifications/center, and support read/dismiss/restore
	respEvents, _ := app.Test(httptest.NewRequest(http.MethodGet, "/api/users/me/notifications/events", nil))
	if respEvents.StatusCode != http.StatusOK {
		t.Fatalf("GET events status=%d", respEvents.StatusCode)
	}
	var events []models.NotificationEvent
	_ = json.NewDecoder(respEvents.Body).Decode(&events)
	if len(events) < 3 {
		t.Fatalf("expected >=3 persisted notification events (primary email, stripe, recovery contact), got %d", len(events))
	}

	targetEventID := events[0].ID
	respRead, _ := app.Test(httptest.NewRequest(http.MethodPost, "/api/users/me/notifications/center/"+targetEventID+"/read", nil))
	if respRead.StatusCode != http.StatusOK {
		t.Fatalf("mark event read status=%d", respRead.StatusCode)
	}
	respDismiss, _ := app.Test(httptest.NewRequest(http.MethodPost, "/api/users/me/notifications/center/"+targetEventID+"/dismiss", nil))
	if respDismiss.StatusCode != http.StatusOK {
		t.Fatalf("dismiss event status=%d", respDismiss.StatusCode)
	}

	respCenter, _ := app.Test(httptest.NewRequest(http.MethodGet, "/api/users/me/notifications/center", nil))
	var center struct {
		Items          []NotificationCenterItem `json:"items"`
		DismissedCount int                      `json:"dismissed_count"`
	}
	_ = json.NewDecoder(respCenter.Body).Decode(&center)
	for _, it := range center.Items {
		if it.ID == targetEventID {
			t.Fatalf("expected dismissed event %s to be hidden from active center feed", targetEventID)
		}
	}
	if center.DismissedCount < 1 {
		t.Fatalf("expected dismissed_count >= 1, got %d", center.DismissedCount)
	}

	_, _ = app.Test(httptest.NewRequest(http.MethodPost, "/api/users/me/notifications/center/restore", nil))
	respRestored, _ := app.Test(httptest.NewRequest(http.MethodGet, "/api/users/me/notifications/center", nil))
	center = struct {
		Items          []NotificationCenterItem `json:"items"`
		DismissedCount int                      `json:"dismissed_count"`
	}{}
	_ = json.NewDecoder(respRestored.Body).Decode(&center)
	foundRestored := false
	for _, it := range center.Items {
		if it.ID == targetEventID {
			foundRestored = true
			break
		}
	}
	if !foundRestored {
		t.Fatalf("expected restored event %s back in center feed", targetEventID)
	}
}
