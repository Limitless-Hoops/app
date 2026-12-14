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
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
)

func TestServerAndDBInvariants(t *testing.T) {
	setupHandlerTestDB(t)
	_ = database.DB.AutoMigrate(
		&models.RecoveryCode{},
		&models.RecoveryRequest{},
		&models.HouseholdContact{},
		&models.NotificationPreference{},
	)
	database.ApplySchemaConstraintsAndBackfill(database.DB)

	now := time.Now()
	uid := uuid.New().String()
	hhID := uuid.New().String()
	user := models.User{
		ID:        uid,
		FirstName: "Adult",
		LastName:  "Owner",
		DOB:       "1985-04-10",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	defer func() {
		database.DB.Delete(&models.RecoveryCode{}, "user_id = ?", uid)
		database.DB.Delete(&models.HouseholdContact{}, "household_id = ?", hhID)
		cleanupTestUsers(uid)
	}()

	// 1. DB Trigger: Under-18 User DOB must be rejected at DB level
	under18DOB := time.Now().AddDate(-16, 0, 0).Format("2006-01-02")
	if err := database.DB.Model(&models.User{}).Where("id = ?", uid).Update("dob", under18DOB).Error; err == nil {
		t.Fatal("expected DB trigger to block updating user DOB to under 18")
	}

	// 2. DB Trigger: Under-17 HouseholdContact DOB must be rejected at DB level
	database.DB.Create(&models.Household{ID: hhID, OwnerID: uid, CreatedAt: now, UpdatedAt: now})
	if err := database.DB.Create(&models.HouseholdContact{
		ID: uuid.New().String(), HouseholdID: hhID, FirstName: "Young", LastName: "Sibling",
		DOB: under18DOB, Gender: "male", CreatedAt: now, UpdatedAt: now,
	}).Error; err == nil {
		t.Fatal("expected DB trigger to block household contact under 17")
	}

	// 3. DB Index: Single primary email per user
	e1 := models.UserEmail{ID: uuid.New().String(), UserID: uid, Email: "inv-e1-" + uid[:8] + "@example.com", IsPrimary: true, IsVerified: true, CreatedAt: now}
	e2 := models.UserEmail{ID: uuid.New().String(), UserID: uid, Email: "inv-e2-" + uid[:8] + "@example.com", IsPrimary: true, IsVerified: true, CreatedAt: now}
	if err := database.DB.Create(&e1).Error; err != nil {
		t.Fatalf("create e1: %v", err)
	}
	if err := database.DB.Create(&e2).Error; err == nil {
		t.Fatal("expected DB unique index to block 2nd primary email for same user")
	}

	// 4. DB Index: Single household per owner
	hh2 := models.Household{ID: uuid.New().String(), OwnerID: uid, CreatedAt: now, UpdatedAt: now}
	if err := database.DB.Create(&hh2).Error; err == nil {
		t.Fatal("expected DB unique index to block 2nd household for same owner")
	}

	// 5. DB Trigger: Billing notification preference cap (max 2 enabled emails)
	for i := 0; i < 2; i++ {
		if err := database.DB.Create(&models.NotificationPreference{
			ID: uuid.New().String(), UserID: uid, TargetType: "email", TargetID: uuid.New().String(),
			Category: "billing", Enabled: true,
		}).Error; err != nil {
			t.Fatalf("create billing pref %d: %v", i, err)
		}
	}
	if err := database.DB.Create(&models.NotificationPreference{
		ID: uuid.New().String(), UserID: uid, TargetType: "contact_email", TargetID: uuid.New().String(),
		Category: "billing", Enabled: true,
	}).Error; err == nil {
		t.Fatal("expected DB trigger to block 3rd enabled billing email notification")
	}

	// 6. Backend API: UpdateMyPersonalInfo rejects <18, AddEmail/AddPhone validate format, SetPrimaryPhone rejects unverified phone
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", uid)
		return c.Next()
	})
	app.Put("/api/users/me", UpdateMyPersonalInfo)
	app.Post("/api/users/me/emails", AddEmail)
	app.Post("/api/users/me/phones", AddPhone)
	app.Put("/api/users/me/phones/:id/set-primary", SetPrimaryPhone)

	dobBody, _ := json.Marshal(map[string]string{"dob": under18DOB})
	rDOB := httptest.NewRequest(http.MethodPut, "/api/users/me", bytes.NewReader(dobBody))
	rDOB.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(rDOB); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on under-18 UpdateMyPersonalInfo, got %d", resp.StatusCode)
	}

	badEmailBody, _ := json.Marshal(map[string]string{"email": "not-an-email"})
	rEmail := httptest.NewRequest(http.MethodPost, "/api/users/me/emails", bytes.NewReader(badEmailBody))
	rEmail.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(rEmail); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on malformed AddEmail, got %d", resp.StatusCode)
	}

	badPhoneBody, _ := json.Marshal(map[string]string{"phone": "123"})
	rPhone := httptest.NewRequest(http.MethodPost, "/api/users/me/phones", bytes.NewReader(badPhoneBody))
	rPhone.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(rPhone); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid AddPhone, got %d", resp.StatusCode)
	}

	unverifiedPhone := models.UserPhone{
		ID: uuid.New().String(), UserID: uid, Phone: "+15559990001", IsPrimary: false, IsVerified: false, CreatedAt: now,
	}
	database.DB.Create(&unverifiedPhone)
	rSetPrim := httptest.NewRequest(http.MethodPut, "/api/users/me/phones/"+unverifiedPhone.ID+"/set-primary", nil)
	if resp, _ := app.Test(rSetPrim); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 promoting unverified phone to primary, got %d", resp.StatusCode)
	}
}
