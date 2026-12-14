package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
	"github.com/limitless-hoops/api/services/oauth"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupHandlerTestDB(t *testing.T) {
	t.Helper()
	os.Setenv("JWT_SECRET", "test-jwt-secret-that-is-over-32-bytes-long!")
	if err := auth.Init(); err != nil {
		t.Fatalf("auth.Init: %v", err)
	}

	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		dsn = "host=localhost user=limitless password=limitless_test_password dbname=limitless_db port=5432 sslmode=disable TimeZone=UTC"
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Skipf("skipping Postgres handler test (DB unreachable): %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil || sqlDB.Ping() != nil {
		t.Skip("skipping Postgres handler test (ping failed)")
	}
	database.DB = db
	if err := db.AutoMigrate(
		&models.User{},
		&models.UserEmail{},
		&models.UserPhone{},
		&models.NotificationPreference{},
		&models.NotificationFeedState{},
		&models.NotificationEvent{},
		&models.ConnectedAccount{},
		&models.OAuthState{},
		&models.OAuthExchangeCode{},
		&models.OAuthPendingSignup{},
		&models.ContactVerification{},
		&models.Household{},
		&models.RefreshToken{},
		&models.AuthOTP{},
	); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	_ = db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_emails_primary_unique ON user_emails (LOWER(email)) WHERE is_primary = true`).Error
	_ = db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_phones_primary_unique ON user_phones (phone) WHERE is_primary = true`).Error
}

func cleanupTestUsers(userIDs ...string) {
	for _, id := range userIDs {
		if id == "" {
			continue
		}
		database.DB.Delete(&models.Household{}, "owner_id = ?", id)
		database.DB.Delete(&models.NotificationPreference{}, "user_id = ?", id)
		database.DB.Delete(&models.NotificationFeedState{}, "user_id = ?", id)
		database.DB.Delete(&models.NotificationEvent{}, "user_id = ?", id)
		database.DB.Delete(&models.ConnectedAccount{}, "user_id = ?", id)
		database.DB.Delete(&models.OAuthExchangeCode{}, "user_id = ?", id)
		database.DB.Delete(&models.UserEmail{}, "user_id = ?", id)
		database.DB.Delete(&models.UserPhone{}, "user_id = ?", id)
		database.DB.Delete(&models.User{}, "id = ?", id)
	}
}

func TestOAuthPrimarySecondaryAndLockoutRules(t *testing.T) {
	setupHandlerTestDB(t)

	suffix := uuid.New().String()[:8]
	primaryA := "primary-a-" + suffix + "@example.com"
	sharedEmail := "shared-" + suffix + "@example.com"
	xHandleEmail := "x-secondary-" + suffix + "@example.com"

	// 1. User A signs in via OTP with primaryA.
	userA, err := getOrCreateUserByEmail(primaryA)
	if err != nil {
		t.Fatalf("create User A: %v", err)
	}
	t.Cleanup(func() { cleanupTestUsers(userA.ID) })

	// Add sharedEmail as a verified SECONDARY email on User A.
	secA := models.UserEmail{
		ID:             uuid.New().String(),
		UserID:         userA.ID,
		Email:          sharedEmail,
		IsPrimary:      false,
		IsVerified:     true,
		SourceProvider: "manual",
		CreatedAt:      time.Now(),
	}
	if err := database.DB.Create(&secA).Error; err != nil {
		t.Fatalf("create secondary email on User A: %v", err)
	}

	// 2. User B logs in with Google using sharedEmail (verified).
	// Because sharedEmail is only SECONDARY on User A, this must create User B
	// with sharedEmail as User B's PRIMARY email (never hijack User A).
	stLogin := models.OAuthState{
		RequestedScopes: "openid email profile",
		Capabilities:    oauth.CapSignIn,
	}
	userB, connGoogleB, isNew, err := resolveOrCreateOAuthUser(
		oauth.ProviderGoogle,
		stLogin,
		oauth.TokenBundle{AccessToken: "g-at-1", RefreshToken: "g-rt-1"},
		oauth.ProviderProfile{
			ProviderUserID: "g-sub-" + suffix,
			Email:          sharedEmail,
			EmailVerified:  true,
			FirstName:      "Bob",
			LastName:       "Hoops",
		},
	)
	if err != nil {
		t.Fatalf("resolveOrCreateOAuthUser(Google): %v", err)
	}
	t.Cleanup(func() { cleanupTestUsers(userB.ID) })

	if !isNew || userB.ID == userA.ID {
		t.Fatalf("expected new User B distinct from User A; isNew=%v userA=%s userB=%s", isNew, userA.ID, userB.ID)
	}

	// 3. Logging in with Google again returns existing User B.
	userBAgain, _, isNewAgain, err := resolveOrCreateOAuthUser(
		oauth.ProviderGoogle,
		stLogin,
		oauth.TokenBundle{AccessToken: "g-at-2"},
		oauth.ProviderProfile{ProviderUserID: "g-sub-" + suffix, Email: sharedEmail, EmailVerified: true},
	)
	if err != nil || isNewAgain || userBAgain.ID != userB.ID {
		t.Fatalf("expected same User B on repeat login; err=%v isNew=%v got=%s want=%s", err, isNewAgain, userBAgain.ID, userB.ID)
	}

	// 4. User A tries to promote sharedEmail to PRIMARY -> must fail with 409 because User B owns it as primary.
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", c.Get("X-Test-User"))
		return c.Next()
	})
	app.Put("/api/users/me/emails/:id/set-primary", SetPrimaryEmail)
	app.Post("/api/users/me/connections/:id/accept-contact", AcceptConnectionContact)
	app.Delete("/api/users/me/connections/:id", DisconnectConnection)

	reqPromote := httptest.NewRequest(http.MethodPut, "/api/users/me/emails/"+secA.ID+"/set-primary", nil)
	reqPromote.Header.Set("X-Test-User", userA.ID)
	respPromote, err := app.Test(reqPromote)
	if err != nil {
		t.Fatalf("app.Test set-primary: %v", err)
	}
	if respPromote.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict promoting shared primary email, got %d", respPromote.StatusCode)
	}

	// 5. Link Facebook to User A with xHandleEmail -> should NOT auto-add to user_emails,
	// should return suggestedEmail instead.
	connFB, sugEmail, sugVerified, _, err := linkOAuthAccountToUser(
		userA.ID,
		oauth.ProviderFacebook,
		models.OAuthState{Mode: "link", Capabilities: oauth.CapSignIn},
		oauth.TokenBundle{AccessToken: "fb-at-1"},
		oauth.ProviderProfile{
			ProviderUserID: "fb-sub-" + suffix,
			Email:          xHandleEmail,
			EmailVerified:  true,
		},
	)
	if err != nil {
		t.Fatalf("linkOAuthAccountToUser: %v", err)
	}
	if sugEmail != xHandleEmail || !sugVerified {
		t.Fatalf("expected suggested email %q verified=true, got %q %v", xHandleEmail, sugEmail, sugVerified)
	}
	var countBefore int64
	database.DB.Model(&models.UserEmail{}).Where("user_id = ? AND LOWER(email) = ?", userA.ID, xHandleEmail).Count(&countBefore)
	if countBefore != 0 {
		t.Fatalf("expected suggested email NOT to be auto-inserted, found %d rows", countBefore)
	}

	// Accept secondary contact explicitly (replacing secA to respect the 2-email DB cap) -> inserts as is_primary=false, is_verified=true.
	body, _ := json.Marshal(map[string]interface{}{"add_email": true, "replace_email_id": secA.ID})
	reqAccept := httptest.NewRequest(http.MethodPost, "/api/users/me/connections/"+connFB.ID+"/accept-contact", bytes.NewReader(body))
	reqAccept.Header.Set("Content-Type", "application/json")
	reqAccept.Header.Set("X-Test-User", userA.ID)
	respAccept, err := app.Test(reqAccept)
	if err != nil || respAccept.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on accept-contact, got status=%d err=%v", respAccept.StatusCode, err)
	}
	var addedRow models.UserEmail
	if err := database.DB.Where("user_id = ? AND LOWER(email) = ?", userA.ID, xHandleEmail).First(&addedRow).Error; err != nil {
		t.Fatalf("expected secondary email row to be created: %v", err)
	}
	if addedRow.IsPrimary || !addedRow.IsVerified || addedRow.SourceProvider != oauth.ProviderFacebook {
		t.Fatalf("unexpected secondary email attributes: %+v", addedRow)
	}

	// 6. Email-less provider (X) creates a new user cleanly with 0 emails and 1 ConnectedAccount.
	userX, connX, isNewX, err := resolveOrCreateOAuthUser(
		oauth.ProviderX,
		stLogin,
		oauth.TokenBundle{AccessToken: "x-at-1"},
		oauth.ProviderProfile{ProviderUserID: "x-sub-" + suffix, Username: "hooper" + suffix, DisplayName: "Hooper"},
	)
	if err != nil {
		t.Fatalf("resolveOrCreateOAuthUser(X): %v", err)
	}
	t.Cleanup(func() { cleanupTestUsers(userX.ID) })
	if !isNewX {
		t.Fatal("expected email-less X login to create a new user")
	}

	// Disconnecting X when it is User X's ONLY login method (0 verified emails, 0 other connections) must be blocked (400).
	reqDelOnly := httptest.NewRequest(http.MethodDelete, "/api/users/me/connections/"+connX.ID, nil)
	reqDelOnly.Header.Set("X-Test-User", userX.ID)
	respDelOnly, err := app.Test(reqDelOnly)
	if err != nil || respDelOnly.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 anti-lockout when disconnecting sole login method, got %d err=%v", respDelOnly.StatusCode, err)
	}

	// User B has Google AND verified primary email -> disconnecting Google succeeds (200) and converts source_provider to manual.
	reqDelB := httptest.NewRequest(http.MethodDelete, "/api/users/me/connections/"+connGoogleB.ID, nil)
	reqDelB.Header.Set("X-Test-User", userB.ID)
	respDelB, err := app.Test(reqDelB)
	if err != nil || respDelB.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 disconnecting Google when verified email exists, got %d err=%v", respDelB.StatusCode, err)
	}
}

func TestLinkResultStrictModeExclusivityAndOnboardingOverride(t *testing.T) {
	setupHandlerTestDB(t)

	suffix := uuid.New().String()[:8]
	pulledEmail := "fb-pulled-" + suffix + "@example.com"
	customPrimary := "custom-primary-" + suffix + "@example.com"
	otherGoogleEmail := "google-other-" + suffix + "@example.com"
	googleSub := "g-excl-" + suffix

	// 1. User A signs in with Facebook (unverified email) and overrides primary email at onboarding
	// while opting to keep Facebook's pulled email as secondary.
	userA, connFB, _, err := resolveOrCreateOAuthUser(
		oauth.ProviderFacebook,
		models.OAuthState{RequestedScopes: "email,public_profile", Capabilities: oauth.CapSignIn},
		oauth.TokenBundle{AccessToken: "fb-at"},
		oauth.ProviderProfile{
			ProviderUserID: "fb-excl-" + suffix,
			Email:          pulledEmail,
			EmailVerified:  false,
			FirstName:      "Sam",
			LastName:       "Hoops",
		},
	)
	if err != nil {
		t.Fatalf("resolveOrCreateOAuthUser(Facebook): %v", err)
	}
	t.Cleanup(func() { cleanupTestUsers(userA.ID) })

	// User B links a Google account.
	userB, err := getOrCreateUserByEmail(otherGoogleEmail)
	if err != nil {
		t.Fatalf("create User B: %v", err)
	}
	t.Cleanup(func() { cleanupTestUsers(userB.ID) })

	connG, sugEmail, _, _, err := linkOAuthAccountToUser(
		userB.ID,
		oauth.ProviderGoogle,
		models.OAuthState{Mode: "link", Capabilities: oauth.CapSignIn},
		oauth.TokenBundle{AccessToken: "g-at"},
		oauth.ProviderProfile{
			ProviderUserID: googleSub,
			Email:          otherGoogleEmail,
			EmailVerified:  true,
		},
	)
	if err != nil || connG.UserID != userB.ID {
		t.Fatalf("link Google to User B failed: err=%v sugEmail=%s", err, sugEmail)
	}

	// User A attempting to link the same Google account must be rejected with clear unlink guidance.
	_, _, _, _, linkErr := linkOAuthAccountToUser(
		userA.ID,
		oauth.ProviderGoogle,
		models.OAuthState{Mode: "link", Capabilities: oauth.CapSignIn},
		oauth.TokenBundle{AccessToken: "g-at-2"},
		oauth.ProviderProfile{
			ProviderUserID: googleSub,
			Email:          otherGoogleEmail,
			EmailVerified:  true,
		},
	)
	if linkErr == nil {
		t.Fatal("expected exclusivity error linking Google account already attached to User B")
	}

	// Complete onboarding for User A with customPrimary + keep_pulled_email_as_secondary=true.
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", c.Get("X-Test-User"))
		if e := c.Get("X-Test-Email"); e != "" {
			c.Locals("email", e)
		}
		if p := c.Get("X-Test-Provider"); p != "" {
			c.Locals("provider", p)
		}
		if m := c.Get("X-Test-AuthMethod"); m != "" {
			c.Locals("auth_method", m)
		}
		return c.Next()
	})
	app.Post("/api/households", CreateHousehold)
	app.Get("/api/users/me/connections/link-result", GetLinkResult)
	app.Post("/api/users/me/connections/link-result/dismiss", DismissLinkResult)
	app.Delete("/api/users/me/connections/:id", DisconnectConnection)

	payload, _ := json.Marshal(map[string]interface{}{
		"parent": map[string]interface{}{
			"first_name":                     "Sam",
			"last_name":                      "Hoops",
			"gender":                         "female",
			"email":                          customPrimary,
			"phone":                          fmt.Sprintf("+155501%05d", time.Now().UnixNano()%100000),
			"dob":                            "1990-01-01",
			"keep_pulled_email_as_secondary": true,
		},
		"players": []interface{}{},
	})
	reqOnboard := httptest.NewRequest(http.MethodPost, "/api/households", bytes.NewReader(payload))
	reqOnboard.Header.Set("Content-Type", "application/json")
	reqOnboard.Header.Set("X-Test-User", userA.ID)
	reqOnboard.Header.Set("X-Test-Email", pulledEmail)
	reqOnboard.Header.Set("X-Test-Provider", oauth.ProviderFacebook)
	reqOnboard.Header.Set("X-Test-AuthMethod", "oauth")
	respOnboard, err := app.Test(reqOnboard)
	if err != nil || respOnboard.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 onboarding household, got status=%d err=%v", respOnboard.StatusCode, err)
	}
	var onboardOut map[string]interface{}
	_ = json.NewDecoder(respOnboard.Body).Decode(&onboardOut)
	if onboardOut["verify_email"] != customPrimary {
		t.Fatalf("expected verify_email=%q in response, got %+v", customPrimary, onboardOut)
	}

	var primaryRow, secondaryRow models.UserEmail
	if err := database.DB.Where("user_id = ? AND LOWER(email) = ?", userA.ID, customPrimary).First(&primaryRow).Error; err != nil || !primaryRow.IsPrimary {
		t.Fatalf("expected customPrimary as primary email: row=%+v err=%v", primaryRow, err)
	}
	if err := database.DB.Where("user_id = ? AND LOWER(email) = ?", userA.ID, pulledEmail).First(&secondaryRow).Error; err != nil || secondaryRow.IsPrimary {
		t.Fatalf("expected pulledEmail demoted to secondary: row=%+v err=%v", secondaryRow, err)
	}

	// Disconnecting Facebook is allowed because a primary email is on file, even before OTP verification.
	reqDelFB := httptest.NewRequest(http.MethodDelete, "/api/users/me/connections/"+connFB.ID, nil)
	reqDelFB.Header.Set("X-Test-User", userA.ID)
	respDelFB, err := app.Test(reqDelFB)
	if err != nil || respDelFB.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 disconnecting sole provider when primary email exists, got %d err=%v", respDelFB.StatusCode, err)
	}

	// Test idempotent GetLinkResult (StrictMode double-fetch) + DismissLinkResult.
	linkCode := "test-link-code-" + suffix
	rec := models.OAuthExchangeCode{
		Code:                   linkCode,
		UserID:                 userB.ID,
		Mode:                   "link",
		ConnectionID:           connG.ID,
		SuggestedEmail:         "extra-" + suffix + "@gmail.com",
		SuggestedEmailVerified: true,
		ExpiresAt:              time.Now().Add(5 * time.Minute),
		CreatedAt:              time.Now(),
	}
	if err := database.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create OAuthExchangeCode: %v", err)
	}

	for i := 0; i < 2; i++ {
		reqGet := httptest.NewRequest(http.MethodGet, "/api/users/me/connections/link-result?code="+linkCode, nil)
		reqGet.Header.Set("X-Test-User", userB.ID)
		respGet, err := app.Test(reqGet)
		if err != nil || respGet.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 on link-result fetch #%d, got %d err=%v", i+1, respGet.StatusCode, err)
		}
	}

	dismissBody, _ := json.Marshal(map[string]string{"code": linkCode})
	reqDismiss := httptest.NewRequest(http.MethodPost, "/api/users/me/connections/link-result/dismiss", bytes.NewReader(dismissBody))
	reqDismiss.Header.Set("Content-Type", "application/json")
	reqDismiss.Header.Set("X-Test-User", userB.ID)
	respDismiss, err := app.Test(reqDismiss)
	if err != nil || respDismiss.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 dismissing link-result, got %d err=%v", respDismiss.StatusCode, err)
	}

	reqAfterDismiss := httptest.NewRequest(http.MethodGet, "/api/users/me/connections/link-result?code="+linkCode, nil)
	reqAfterDismiss.Header.Set("X-Test-User", userB.ID)
	respAfter, err := app.Test(reqAfterDismiss)
	if err != nil || respAfter.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after dismissing link-result, got %d err=%v", respAfter.StatusCode, err)
	}
}

func TestPrepareOnboardingEmailBeforeHousehold(t *testing.T) {
	setupHandlerTestDB(t)

	suffix := uuid.New().String()[:8]
	pulledEmail := "google-pulled-" + suffix + "@example.com"
	typoEmail := "typo-" + suffix + "@example.com"
	chosenEmail := "chosen-primary-" + suffix + "@example.com"

	user, _, _, err := resolveOrCreateOAuthUser(
		oauth.ProviderGoogle,
		models.OAuthState{RequestedScopes: "openid email profile", Capabilities: oauth.CapSignIn},
		oauth.TokenBundle{AccessToken: "g-prep-at"},
		oauth.ProviderProfile{
			ProviderUserID: "g-prep-" + suffix,
			Email:          pulledEmail,
			EmailVerified:  true,
			FirstName:      "Jordan",
			LastName:       "Hoops",
		},
	)
	if err != nil {
		t.Fatalf("resolveOrCreateOAuthUser(Google): %v", err)
	}
	t.Cleanup(func() { cleanupTestUsers(user.ID) })

	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", user.ID)
		c.Locals("email", pulledEmail)
		c.Locals("provider", oauth.ProviderGoogle)
		c.Locals("auth_method", "google")
		return c.Next()
	})
	app.Post("/api/households/onboarding/prepare-email", PrepareOnboardingEmail)
	app.Post("/api/users/me/emails/:id/verify", VerifyEmail)
	app.Post("/api/households", CreateHousehold)

	// 1. Prepare with a typo email first -> creates staging row, sends OTP.
	b1, _ := json.Marshal(map[string]string{"email": typoEmail})
	r1 := httptest.NewRequest(http.MethodPost, "/api/households/onboarding/prepare-email", bytes.NewReader(b1))
	r1.Header.Set("Content-Type", "application/json")
	resp1, err := app.Test(r1)
	if err != nil || resp1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 preparing typo email, got %d err=%v", resp1.StatusCode, err)
	}

	// 2. Correct typo and prepare chosenEmail -> removes unverified typo staging row cleanly.
	b2, _ := json.Marshal(map[string]string{"email": chosenEmail})
	r2 := httptest.NewRequest(http.MethodPost, "/api/households/onboarding/prepare-email", bytes.NewReader(b2))
	r2.Header.Set("Content-Type", "application/json")
	resp2, err := app.Test(r2)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 preparing chosen email, got %d err=%v", resp2.StatusCode, err)
	}
	var prepOut map[string]interface{}
	_ = json.NewDecoder(resp2.Body).Decode(&prepOut)
	if prepOut["already_verified"] != false || prepOut["verify_email"] != chosenEmail {
		t.Fatalf("unexpected prepare output: %+v", prepOut)
	}
	stagedID, _ := prepOut["verify_email_id"].(string)

	var typoCount int64
	database.DB.Model(&models.UserEmail{}).Where("user_id = ? AND LOWER(email) = ?", user.ID, typoEmail).Count(&typoCount)
	if typoCount != 0 {
		t.Fatalf("expected stale unverified typo row to be removed, found %d", typoCount)
	}

	// 3. Look up generated OTP from ContactVerification and verify via VerifyEmail.
	var otp models.ContactVerification
	if err := database.DB.Where("target_id = ? AND target_type = ?", stagedID, "email").First(&otp).Error; err != nil {
		t.Fatalf("expected OTP row for staged email: %v", err)
	}
	vb, _ := json.Marshal(map[string]string{"code": otp.Code})
	rv := httptest.NewRequest(http.MethodPost, "/api/users/me/emails/"+stagedID+"/verify", bytes.NewReader(vb))
	rv.Header.Set("Content-Type", "application/json")
	respV, err := app.Test(rv)
	if err != nil || respV.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 verifying staged email, got %d err=%v", respV.StatusCode, err)
	}

	// 4. CreateHousehold promotes verified chosenEmail to primary and demotes pulledEmail to secondary.
	uniquePhone := fmt.Sprintf("+155502%05d", time.Now().UnixNano()%100000)
	hb, _ := json.Marshal(map[string]interface{}{
		"parent": map[string]interface{}{
			"first_name":                     "Jordan",
			"last_name":                      "Hoops",
			"gender":                         "male",
			"email":                          chosenEmail,
			"phone":                          uniquePhone,
			"dob":                            "1990-01-01",
			"keep_pulled_email_as_secondary": true,
		},
		"players": []interface{}{},
	})
	rh := httptest.NewRequest(http.MethodPost, "/api/households", bytes.NewReader(hb))
	rh.Header.Set("Content-Type", "application/json")
	respH, err := app.Test(rh)
	if err != nil || respH.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating household, got %d err=%v", respH.StatusCode, err)
	}

	var primaryRow, secRow models.UserEmail
	if err := database.DB.Where("user_id = ? AND LOWER(email) = ?", user.ID, chosenEmail).First(&primaryRow).Error; err != nil || !primaryRow.IsPrimary || !primaryRow.IsVerified {
		t.Fatalf("expected verified chosenEmail promoted to primary: row=%+v err=%v", primaryRow, err)
	}
	if err := database.DB.Where("user_id = ? AND LOWER(email) = ?", user.ID, pulledEmail).First(&secRow).Error; err != nil || secRow.IsPrimary {
		t.Fatalf("expected pulledEmail kept as secondary: row=%+v err=%v", secRow, err)
	}
}

func TestPrepareOnboardingEmailAndPhoneAndStagedEdits(t *testing.T) {
	setupHandlerTestDB(t)
	os.Setenv("SMS_DEV_MOCK", "true")
	defer os.Unsetenv("SMS_DEV_MOCK")

	suffix := uuid.New().String()[:8]
	pulledEmail := "x-start-" + suffix + "@example.com"
	newPrimaryEmail := "verified-new-" + suffix + "@example.com"
	phone1 := fmt.Sprintf("+155503%05d", time.Now().UnixNano()%100000)
	phone2 := fmt.Sprintf("+155504%05d", time.Now().UnixNano()%100000)

	user, _, _, err := resolveOrCreateOAuthUser(
		oauth.ProviderGoogle,
		models.OAuthState{RequestedScopes: "openid email profile", Capabilities: oauth.CapSignIn},
		oauth.TokenBundle{AccessToken: "g-prep2"},
		oauth.ProviderProfile{
			ProviderUserID: "g-prep2-" + suffix,
			Email:          pulledEmail,
			EmailVerified:  true,
		},
	)
	if err != nil {
		t.Fatalf("resolveOrCreateOAuthUser: %v", err)
	}
	t.Cleanup(func() { cleanupTestUsers(user.ID) })

	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", user.ID)
		c.Locals("email", pulledEmail)
		c.Locals("provider", oauth.ProviderGoogle)
		c.Locals("auth_method", "google")
		return c.Next()
	})
	app.Post("/api/households/onboarding/prepare", PrepareOnboardingContacts)
	app.Post("/api/users/me/emails/:id/verify", VerifyEmail)
	app.Post("/api/users/me/emails/:id/resend", ResendEmailVerification)
	app.Put("/api/users/me/emails/:id", UpdateEmail)
	app.Post("/api/users/me/phones/:id/verify", VerifyPhone)
	app.Post("/api/users/me/phones/:id/resend", ResendPhoneVerification)
	app.Put("/api/users/me/phones/:id", UpdatePhone)
	app.Post("/api/households", CreateHousehold)

	// 1. Prepare both changed email and new phone -> returns email + mocked SMS phone step.
	prepBody, _ := json.Marshal(map[string]interface{}{
		"email":                newPrimaryEmail,
		"phone":                phone1,
		"require_email_verify": true,
		"require_phone_verify": true,
	})
	reqPrep := httptest.NewRequest(http.MethodPost, "/api/households/onboarding/prepare", bytes.NewReader(prepBody))
	reqPrep.Header.Set("Content-Type", "application/json")
	respPrep, err := app.Test(reqPrep)
	if err != nil || respPrep.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 prepare, got %d err=%v", respPrep.StatusCode, err)
	}
	var prepOut struct {
		VerifyEmail *preparedContactResult `json:"verify_email"`
		VerifyPhone *preparedContactResult `json:"verify_phone"`
	}
	_ = json.NewDecoder(respPrep.Body).Decode(&prepOut)
	if prepOut.VerifyEmail == nil || prepOut.VerifyPhone == nil || prepOut.VerifyPhone.DevCode == "" {
		t.Fatalf("expected both verify_email and verify_phone with dev_code, got %+v", prepOut)
	}

	// Verify both staged email & phone before finalizing household.
	var emailOTP models.ContactVerification
	if err := database.DB.Where("target_id = ? AND target_type = ?", prepOut.VerifyEmail.ID, "email").First(&emailOTP).Error; err != nil {
		t.Fatalf("missing staged email OTP: %v", err)
	}
	veb, _ := json.Marshal(map[string]string{"code": emailOTP.Code})
	rve := httptest.NewRequest(http.MethodPost, "/api/users/me/emails/"+prepOut.VerifyEmail.ID+"/verify", bytes.NewReader(veb))
	rve.Header.Set("Content-Type", "application/json")
	if resp, err := app.Test(rve); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("verify staged email failed: %v", err)
	}

	vpb, _ := json.Marshal(map[string]string{"code": prepOut.VerifyPhone.DevCode})
	rvp := httptest.NewRequest(http.MethodPost, "/api/users/me/phones/"+prepOut.VerifyPhone.ID+"/verify", bytes.NewReader(vpb))
	rvp.Header.Set("Content-Type", "application/json")
	if resp, err := app.Test(rvp); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("verify staged phone failed: %v", err)
	}

	// Complete household -> both verified contacts become primary.
	hhBody, _ := json.Marshal(map[string]interface{}{
		"parent": map[string]interface{}{
			"first_name":                     "Chris",
			"last_name":                      "Hoops",
			"gender":                         "male",
			"email":                          newPrimaryEmail,
			"phone":                          phone1,
			"dob":                            "1990-02-02",
			"keep_pulled_email_as_secondary": false,
		},
		"players": []interface{}{},
	})
	rh := httptest.NewRequest(http.MethodPost, "/api/households", bytes.NewReader(hhBody))
	rh.Header.Set("Content-Type", "application/json")
	if resp, err := app.Test(rh); err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create household failed: %v", err)
	}

	// 2. Staged edit-in-place typo safety on verified primary email & phone in Account Settings.
	typoEditedEmail := "typo-edit-" + suffix + "@example.com"
	ubEmail, _ := json.Marshal(map[string]string{"value": typoEditedEmail})
	rue := httptest.NewRequest(http.MethodPut, "/api/users/me/emails/"+prepOut.VerifyEmail.ID, bytes.NewReader(ubEmail))
	rue.Header.Set("Content-Type", "application/json")
	respUE, err := app.Test(rue)
	if err != nil || respUE.StatusCode != http.StatusOK {
		t.Fatalf("staged UpdateEmail failed: status=%d err=%v", respUE.StatusCode, err)
	}
	var ueOut map[string]interface{}
	_ = json.NewDecoder(respUE.Body).Decode(&ueOut)
	if ueOut["verification_required"] != true || ueOut["pending_value"] != typoEditedEmail || ueOut["email"] != newPrimaryEmail {
		t.Fatalf("expected original email intact with pending_value=%s, got %+v", typoEditedEmail, ueOut)
	}

	// Verify DB row STILL holds newPrimaryEmail & IsVerified=true until OTP confirms.
	var persistedEmail models.UserEmail
	database.DB.First(&persistedEmail, "id = ?", prepOut.VerifyEmail.ID)
	if persistedEmail.Email != newPrimaryEmail || !persistedEmail.IsVerified {
		t.Fatalf("primary email should remain untouched until OTP verified: %+v", persistedEmail)
	}

	// Stage UpdatePhone -> resend -> confirm OTP -> phone updates atomically.
	ubPhone, _ := json.Marshal(map[string]string{"value": phone2})
	rup := httptest.NewRequest(http.MethodPut, "/api/users/me/phones/"+prepOut.VerifyPhone.ID, bytes.NewReader(ubPhone))
	rup.Header.Set("Content-Type", "application/json")
	respUP, err := app.Test(rup)
	if err != nil || respUP.StatusCode != http.StatusOK {
		t.Fatalf("staged UpdatePhone failed: %v", err)
	}
	rResendP := httptest.NewRequest(http.MethodPost, "/api/users/me/phones/"+prepOut.VerifyPhone.ID+"/resend", nil)
	respResendP, err := app.Test(rResendP)
	if err != nil || respResendP.StatusCode != http.StatusOK {
		t.Fatalf("resend phone failed: %v", err)
	}
	var resendOut map[string]interface{}
	_ = json.NewDecoder(respResendP.Body).Decode(&resendOut)
	newSMSCode, _ := resendOut["dev_sms_code"].(string)
	if newSMSCode == "" {
		t.Fatal("expected dev_sms_code on resend")
	}

	// Old phone should STILL be intact before verify!
	var beforeVerifyPhone models.UserPhone
	database.DB.First(&beforeVerifyPhone, "id = ?", prepOut.VerifyPhone.ID)
	if beforeVerifyPhone.Phone != phone1 || !beforeVerifyPhone.IsVerified {
		t.Fatalf("phone changed prematurely before verify: %+v", beforeVerifyPhone)
	}

	vpb2, _ := json.Marshal(map[string]string{"code": newSMSCode})
	rvp2 := httptest.NewRequest(http.MethodPost, "/api/users/me/phones/"+prepOut.VerifyPhone.ID+"/verify", bytes.NewReader(vpb2))
	rvp2.Header.Set("Content-Type", "application/json")
	if resp, err := app.Test(rvp2); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("verify staged phone edit failed: %v", err)
	}
	var afterVerifyPhone models.UserPhone
	database.DB.First(&afterVerifyPhone, "id = ?", prepOut.VerifyPhone.ID)
	if afterVerifyPhone.Phone != phone2 || !afterVerifyPhone.IsVerified {
		t.Fatalf("expected phone updated to %s after verify: %+v", phone2, afterVerifyPhone)
	}
}

func TestPendingOAuthConfirmationAndLink(t *testing.T) {
	setupHandlerTestDB(t)
	now := time.Now()
	primaryEmail := "pending-primary-" + uuid.New().String()[:8] + "@example.com"
	secondaryEmail := "pending-secondary-" + uuid.New().String()[:8] + "@example.com"
	fbSub := "fb-pending-" + uuid.New().String()[:8]

	userA := models.User{ID: uuid.New().String(), FirstName: "Parent", LastName: "One", CreatedAt: now, UpdatedAt: now}
	if err := database.DB.Create(&userA).Error; err != nil {
		t.Fatalf("create userA: %v", err)
	}
	var createdUserIDs = []string{userA.ID}
	defer func() {
		database.DB.Delete(&models.OAuthPendingSignup{}, "provider_user_id LIKE ?", "%pending-%")
		cleanupTestUsers(createdUserIDs...)
	}()

	database.DB.Create(&models.UserEmail{
		ID: uuid.New().String(), UserID: userA.ID, Email: primaryEmail,
		IsPrimary: true, IsVerified: true, SourceProvider: "email", CreatedAt: now,
	})
	database.DB.Create(&models.UserEmail{
		ID: uuid.New().String(), UserID: userA.ID, Email: secondaryEmail,
		IsPrimary: false, IsVerified: true, SourceProvider: "facebook", CreatedAt: now,
	})
	// Previously linked, then revoked (unlinked) Facebook account.
	database.DB.Create(&models.ConnectedAccount{
		ID: uuid.New().String(), UserID: userA.ID, Provider: "facebook", ProviderUserID: fbSub,
		Email: secondaryEmail, EmailVerified: true, Status: "revoked", CreatedAt: now, UpdatedAt: now,
	})

	// 1. Signing in with unlinked Facebook must NOT silently create a new user.
	var usersBefore int64
	database.DB.Model(&models.User{}).Count(&usersBefore)

	_, _, pendingToken, err := resolveOAuthLogin(
		"facebook",
		models.OAuthState{RequestedScopes: "email public_profile", Capabilities: oauth.CapSignIn},
		oauth.TokenBundle{AccessToken: "fb-tok"},
		oauth.ProviderProfile{
			ProviderUserID: fbSub, Email: secondaryEmail, EmailVerified: true,
			DisplayName: "Parent One FB",
		},
	)
	if err != nil {
		t.Fatalf("resolveOAuthLogin: %v", err)
	}
	if pendingToken == "" {
		t.Fatal("expected pendingToken for unlinked OAuth login with secondary email")
	}

	var usersAfter int64
	database.DB.Model(&models.User{}).Count(&usersAfter)
	if usersAfter != usersBefore {
		t.Fatalf("expected no silent user creation, before=%d after=%d", usersBefore, usersAfter)
	}

	// 2. GET /api/auth/oauth/pending returns matched_secondary_hint=true
	app := fiber.New()
	app.Get("/api/auth/oauth/pending", GetPendingOAuth)
	app.Post("/api/auth/oauth/pending/create", ConfirmPendingOAuthCreate)
	app.Post("/api/auth/oauth/pending/link", func(c *fiber.Ctx) error {
		c.Locals("user_id", userA.ID)
		return ConfirmPendingOAuthLink(c)
	})

	rGet := httptest.NewRequest(http.MethodGet, "/api/auth/oauth/pending?token="+pendingToken, nil)
	respGet, err := app.Test(rGet)
	if err != nil || respGet.StatusCode != http.StatusOK {
		t.Fatalf("GET pending failed: %v status=%d", err, respGet.StatusCode)
	}
	var getOut struct {
		Provider             string `json:"provider"`
		MatchedSecondaryHint bool   `json:"matched_secondary_hint"`
	}
	_ = json.NewDecoder(respGet.Body).Decode(&getOut)
	if getOut.Provider != "facebook" || !getOut.MatchedSecondaryHint {
		t.Fatalf("expected facebook + matched_secondary_hint=true, got %+v", getOut)
	}

	// 3. POST /api/auth/oauth/pending/link re-links Facebook to userA cleanly
	linkBody, _ := json.Marshal(map[string]string{"token": pendingToken})
	rLink := httptest.NewRequest(http.MethodPost, "/api/auth/oauth/pending/link", bytes.NewReader(linkBody))
	rLink.Header.Set("Content-Type", "application/json")
	respLink, err := app.Test(rLink)
	if err != nil || respLink.StatusCode != http.StatusOK {
		t.Fatalf("POST pending/link failed: %v status=%d", err, respLink.StatusCode)
	}
	var relinked models.ConnectedAccount
	if err := database.DB.Where("provider = ? AND provider_user_id = ? AND status = ?", "facebook", fbSub, "active").First(&relinked).Error; err != nil {
		t.Fatalf("expected active relinked ConnectedAccount: %v", err)
	}
	if relinked.UserID != userA.ID {
		t.Fatalf("expected relinked to userA %s, got %s", userA.ID, relinked.UserID)
	}

	// 4. Explicit ConfirmPendingOAuthCreate creates a new account when chosen
	gSub := "g-pending-" + uuid.New().String()[:8]
	_, _, createTok, err := resolveOAuthLogin(
		"google",
		models.OAuthState{RequestedScopes: "openid email", Capabilities: oauth.CapSignIn},
		oauth.TokenBundle{AccessToken: "g-tok"},
		oauth.ProviderProfile{
			ProviderUserID: gSub, Email: "brand-new-" + gSub + "@example.com",
			EmailVerified: true, FirstName: "New", LastName: "User",
		},
	)
	if err != nil || createTok == "" {
		t.Fatalf("expected pending token for new google login, err=%v", err)
	}
	createBody, _ := json.Marshal(map[string]string{"token": createTok})
	rCreate := httptest.NewRequest(http.MethodPost, "/api/auth/oauth/pending/create", bytes.NewReader(createBody))
	rCreate.Header.Set("Content-Type", "application/json")
	respCreate, err := app.Test(rCreate)
	if err != nil || respCreate.StatusCode != http.StatusOK {
		t.Fatalf("POST pending/create failed: %v status=%d", err, respCreate.StatusCode)
	}
	var createOut struct {
		IsNewUser bool `json:"is_new_user"`
		User      struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	_ = json.NewDecoder(respCreate.Body).Decode(&createOut)
	if !createOut.IsNewUser || createOut.User.ID == "" {
		t.Fatalf("expected new user created, got %+v", createOut)
	}
	createdUserIDs = append(createdUserIDs, createOut.User.ID)
}

func TestDBEmailPhoneLimitAndAcceptConnectionContactReplace(t *testing.T) {
	setupHandlerTestDB(t)
	database.ApplySchemaConstraintsAndBackfill(database.DB)

	now := time.Now()
	uid := uuid.New().String()
	user := models.User{ID: uid, FirstName: "Cap", LastName: "Test", CreatedAt: now, UpdatedAt: now}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	defer cleanupTestUsers(uid)

	e1 := models.UserEmail{ID: uuid.New().String(), UserID: uid, Email: "cap1-" + uid[:8] + "@example.com", IsPrimary: true, IsVerified: true, CreatedAt: now}
	e2 := models.UserEmail{ID: uuid.New().String(), UserID: uid, Email: "cap2-" + uid[:8] + "@example.com", IsPrimary: false, IsVerified: true, CreatedAt: now}
	if err := database.DB.Create(&e1).Error; err != nil {
		t.Fatalf("create e1: %v", err)
	}
	if err := database.DB.Create(&e2).Error; err != nil {
		t.Fatalf("create e2: %v", err)
	}

	// 1. Direct DB insert of a 3rd email must be rejected by Postgres trigger
	e3 := models.UserEmail{ID: uuid.New().String(), UserID: uid, Email: "cap3-" + uid[:8] + "@example.com", IsPrimary: false, CreatedAt: now}
	if err := database.DB.Create(&e3).Error; err == nil {
		t.Fatal("expected DB trigger to block inserting a 3rd email for the same user")
	}

	// 2. AcceptConnectionContact without replace_email_id must return 400
	conn := models.ConnectedAccount{
		ID: uuid.New().String(), UserID: uid, Provider: "google", ProviderUserID: "g-cap-" + uid[:8],
		Email: "cap-social-" + uid[:8] + "@example.com", EmailVerified: true, Status: "active",
		CreatedAt: now, UpdatedAt: now,
	}
	database.DB.Create(&conn)

	app := fiber.New()
	app.Post("/api/users/me/connections/:id/accept-contact", func(c *fiber.Ctx) error {
		c.Locals("user_id", uid)
		return AcceptConnectionContact(c)
	})

	badBody, _ := json.Marshal(map[string]interface{}{"add_email": true})
	rBad := httptest.NewRequest(http.MethodPost, "/api/users/me/connections/"+conn.ID+"/accept-contact", bytes.NewReader(badBody))
	rBad.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(rBad); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when at 2-email limit without replace_email_id, got %d", resp.StatusCode)
	}

	// 3. AcceptConnectionContact with replace_email_id=e2 succeeds and keeps count at 2
	okBody, _ := json.Marshal(map[string]interface{}{"add_email": true, "replace_email_id": e2.ID})
	rOk := httptest.NewRequest(http.MethodPost, "/api/users/me/connections/"+conn.ID+"/accept-contact", bytes.NewReader(okBody))
	rOk.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(rOk); resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 replacing secondary email, got %d", resp.StatusCode)
	}

	var count int64
	database.DB.Model(&models.UserEmail{}).Where("user_id = ?", uid).Count(&count)
	if count != 2 {
		t.Fatalf("expected exactly 2 emails after replacement, got %d", count)
	}
}
