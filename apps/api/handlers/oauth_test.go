package handlers

import (
	"bytes"
	"encoding/json"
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
		&models.ConnectedAccount{},
		&models.OAuthState{},
		&models.OAuthExchangeCode{},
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
		database.DB.Delete(&models.NotificationPreference{}, "user_id = ?", id)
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

	// 5. Link Microsoft to User A with xHandleEmail -> should NOT auto-add to user_emails,
	// should return suggestedEmail instead.
	connMS, sugEmail, sugVerified, _, err := linkOAuthAccountToUser(
		userA.ID,
		oauth.ProviderMicrosoft,
		models.OAuthState{Mode: "link", Capabilities: oauth.CapSignIn},
		oauth.TokenBundle{AccessToken: "ms-at-1"},
		oauth.ProviderProfile{
			ProviderUserID: "ms-sub-" + suffix,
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

	// Accept secondary contact explicitly -> inserts as is_primary=false, is_verified=true.
	body, _ := json.Marshal(map[string]bool{"add_email": true})
	reqAccept := httptest.NewRequest(http.MethodPost, "/api/users/me/connections/"+connMS.ID+"/accept-contact", bytes.NewReader(body))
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
	if addedRow.IsPrimary || !addedRow.IsVerified || addedRow.SourceProvider != oauth.ProviderMicrosoft {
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
