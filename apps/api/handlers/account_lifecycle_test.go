package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/middleware"
	"github.com/limitless-hoops/api/models"
)

func setupLifecycleTestApp() *fiber.App {
	app := fiber.New()
	app.Post("/api/auth/refresh", RefreshToken)
	prot := app.Group("/api", middleware.Protected())
	prot.Get("/auth/me", GetMe)
	prot.Put("/users/me", UpdateMyPersonalInfo)
	prot.Post("/users/me/disable", DisableMyAccount)
	prot.Post("/users/me/reactivate", ReactivateMyAccount)
	prot.Post("/users/me/delete", ScheduleMyAccountDeletion)
	prot.Post("/users/me/delete/cancel", CancelMyAccountDeletion)
	return app
}

func TestAccountDisableReactivateAndCooldownDeletion(t *testing.T) {
	setupHandlerTestDB(t)
	_ = database.MigrateHouseholdSchema(database.DB)
	_ = database.DB.AutoMigrate(&models.Membership{}, &models.RecoveryCode{}, &models.RecoveryRequest{}, &models.NotificationFeedState{})

	now := time.Now().UTC()
	uid := uuid.NewString()
	hhID := uuid.NewString()
	playerID := uuid.NewString()
	membershipID := "mem_life_" + uid[:8]
	emailAddr := "life-" + uid[:8] + "@example.com"

	user := models.User{
		ID:            uid,
		FirstName:     "Morgan",
		LastName:      "Parent",
		DOB:           "1984-05-01",
		Gender:        "female",
		AccountStatus: "active",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	database.DB.Create(&models.UserEmail{
		ID: uuid.NewString(), UserID: uid, Email: emailAddr,
		IsPrimary: true, IsVerified: true, CreatedAt: now,
	})
	database.DB.Create(&models.Household{ID: hhID, OwnerID: uid, CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.Player{ID: playerID, FirstName: "Kid", LastName: "Parent", CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.HouseholdPlayer{HouseholdID: hhID, PlayerID: playerID, Relationship: "parent_guardian"})
	database.DB.Create(&models.Membership{
		MembershipID:     membershipID,
		PersonID:         playerID,
		PlanType:         "annual_varsity",
		ParentName:       "Morgan Parent",
		ParentEmail:      emailAddr,
		MembershipStatus: "active",
		PaymentStatus:    "paid",
	})

	rawRefresh, refreshHash := auth.GenerateRefreshToken()
	database.DB.Create(&models.RefreshToken{
		ID:        uuid.NewString(),
		UserID:    uid,
		TokenHash: refreshHash,
		ExpiresAt: now.Add(24 * time.Hour),
		CreatedAt: now,
	})

	t.Cleanup(func() {
		database.DB.Delete(&models.Membership{}, "membership_id = ?", membershipID)
		database.DB.Delete(&models.HouseholdPlayer{}, "household_id = ?", hhID)
		database.DB.Delete(&models.Player{}, "id = ?", playerID)
		cleanupTestUsers(uid)
	})

	accessToken, err := auth.IssueAccessTokenForIdentity(uid, emailAddr, "", "email", "manual")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	app := setupLifecycleTestApp()

	// 1. Disable requires exact confirmation "DISABLE"
	badDisable, _ := json.Marshal(map[string]string{"confirmation": "nope"})
	reqBadDisable := httptest.NewRequest(http.MethodPost, "/api/users/me/disable", bytes.NewReader(badDisable))
	reqBadDisable.Header.Set("Authorization", "Bearer "+accessToken)
	reqBadDisable.Header.Set("Content-Type", "application/json")
	respBadDisable, _ := app.Test(reqBadDisable)
	if respBadDisable.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid disable confirmation, got %d", respBadDisable.StatusCode)
	}

	// 2. Disable succeeds, revokes refresh tokens, and blocks normal API routes while allowing /auth/me + /reactivate
	okDisable, _ := json.Marshal(map[string]string{"confirmation": "DISABLE"})
	reqDisable := httptest.NewRequest(http.MethodPost, "/api/users/me/disable", bytes.NewReader(okDisable))
	reqDisable.Header.Set("Authorization", "Bearer "+accessToken)
	reqDisable.Header.Set("Content-Type", "application/json")
	respDisable, _ := app.Test(reqDisable)
	if respDisable.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 disabling account, got %d", respDisable.StatusCode)
	}

	// Refresh token should be revoked
	refBody, _ := json.Marshal(map[string]string{"refresh_token": rawRefresh})
	reqRef := httptest.NewRequest(http.MethodPost, "/api/auth/refresh", bytes.NewReader(refBody))
	reqRef.Header.Set("Content-Type", "application/json")
	respRef, _ := app.Test(reqRef)
	if respRef.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected revoked refresh token (401), got %d", respRef.StatusCode)
	}

	// Normal API route should return 403 while disabled
	reqBlocked := httptest.NewRequest(http.MethodPut, "/api/users/me", bytes.NewReader([]byte(`{"first_name":"X","last_name":"Y"}`)))
	reqBlocked.Header.Set("Authorization", "Bearer "+accessToken)
	reqBlocked.Header.Set("Content-Type", "application/json")
	respBlocked, _ := app.Test(reqBlocked)
	if respBlocked.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for disabled user on /api/users/me, got %d", respBlocked.StatusCode)
	}

	// Reactivate restores active status and preserves membership intact
	reqReactivate := httptest.NewRequest(http.MethodPost, "/api/users/me/reactivate", nil)
	reqReactivate.Header.Set("Authorization", "Bearer "+accessToken)
	respReactivate, _ := app.Test(reqReactivate)
	if respReactivate.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 reactivating account, got %d", respReactivate.StatusCode)
	}

	var memAfterDisable models.Membership
	database.DB.First(&memAfterDisable, "membership_id = ?", membershipID)
	if memAfterDisable.MembershipStatus != "active" {
		t.Fatalf("expected membership to remain active across disable/reactivate, got %q", memAfterDisable.MembershipStatus)
	}

	// 3. Schedule deletion -> sets 14-day cooldown, blocks protected routes, allows cancel within cooldown
	okDelete, _ := json.Marshal(map[string]string{"confirmation": "DELETE"})
	reqDelete := httptest.NewRequest(http.MethodPost, "/api/users/me/delete", bytes.NewReader(okDelete))
	reqDelete.Header.Set("Authorization", "Bearer "+accessToken)
	reqDelete.Header.Set("Content-Type", "application/json")
	respDelete, _ := app.Test(reqDelete)
	if respDelete.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 scheduling deletion, got %d", respDelete.StatusCode)
	}
	var delOut struct {
		AccountStatus string `json:"account_status"`
		CooldownDays  int    `json:"cooldown_days"`
	}
	_ = json.NewDecoder(respDelete.Body).Decode(&delOut)
	if delOut.AccountStatus != "pending_deletion" || delOut.CooldownDays != 14 {
		t.Fatalf("unexpected schedule deletion response: %+v", delOut)
	}

	reqCancel := httptest.NewRequest(http.MethodPost, "/api/users/me/delete/cancel", nil)
	reqCancel.Header.Set("Authorization", "Bearer "+accessToken)
	respCancel, _ := app.Test(reqCancel)
	if respCancel.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 cancelling deletion within cooldown, got %d", respCancel.StatusCode)
	}

	// 4. Once cooldown elapses, PurgeExpiredAccountDeletions voids membership and deletes user & household
	reqDelete2 := httptest.NewRequest(http.MethodPost, "/api/users/me/delete", bytes.NewReader(okDelete))
	reqDelete2.Header.Set("Authorization", "Bearer "+accessToken)
	reqDelete2.Header.Set("Content-Type", "application/json")
	_, _ = app.Test(reqDelete2)

	past := time.Now().UTC().Add(-1 * time.Hour)
	database.DB.Model(&models.User{}).Where("id = ?", uid).Update("deletion_scheduled_for", &past)

	if purged := PurgeExpiredAccountDeletions(); purged < 1 {
		t.Fatalf("expected >=1 account purged, got %d", purged)
	}

	var deletedUser models.User
	if err := database.DB.First(&deletedUser, "id = ?", uid).Error; err == nil {
		t.Fatalf("expected user %s to be deleted after cooldown", uid)
	}
	var voidedMem models.Membership
	if err := database.DB.First(&voidedMem, "membership_id = ?", membershipID).Error; err != nil {
		t.Fatalf("expected voided membership audit row to remain, got err: %v", err)
	}
	if voidedMem.MembershipStatus != "voided" || voidedMem.PaymentStatus != "voided" {
		t.Fatalf("expected membership status & payment_status to be voided, got status=%q payment=%q", voidedMem.MembershipStatus, voidedMem.PaymentStatus)
	}
}
