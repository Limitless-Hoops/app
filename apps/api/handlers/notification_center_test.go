package handlers

import (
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

func setupNotificationCenterTestApp(userID string) *fiber.App {
	app := fiber.New()
	prot := app.Group("/api/users/me", func(c *fiber.Ctx) error {
		c.Locals("user_id", userID)
		return c.Next()
	})
	prot.Get("/notifications/center", GetNotificationCenter)
	prot.Post("/notifications/center/read-all", MarkAllNotificationCenterRead)
	prot.Post("/notifications/center/restore", RestoreNotificationCenterItems)
	prot.Post("/notifications/center/:id/read", MarkNotificationCenterRead)
	prot.Post("/notifications/center/:id/dismiss", DismissNotificationCenterItem)
	return app
}

func TestNotificationCenterDynamicRecommendationsAndState(t *testing.T) {
	setupHandlerTestDB(t)
	_ = database.DB.AutoMigrate(
		&models.RecoveryCode{},
		&models.NotificationFeedState{},
		&models.Player{},
		&models.HouseholdPlayer{},
		&models.PlayerEmergencyContact{},
		&models.HouseholdContact{},
	)

	now := time.Now()
	uid := uuid.New().String()
	hhID := uuid.New().String()
	playerID := uuid.New().String()

	user := models.User{
		ID:        uid,
		FirstName: "Taylor",
		LastName:  "",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	defer func() {
		database.DB.Delete(&models.NotificationFeedState{}, "user_id = ?", uid)
		database.DB.Delete(&models.RecoveryCode{}, "user_id = ?", uid)
		database.DB.Delete(&models.PlayerEmergencyContact{}, "household_id = ?", hhID)
		database.DB.Delete(&models.HouseholdPlayer{}, "household_id = ?", hhID)
		database.DB.Delete(&models.Player{}, "id = ?", playerID)
		database.DB.Delete(&models.HouseholdContact{}, "household_id = ?", hhID)
		cleanupTestUsers(uid)
	}()

	primEmail := models.UserEmail{
		ID: uuid.New().String(), UserID: uid, Email: "nc-" + uid[:8] + "@example.com",
		IsPrimary: true, IsVerified: false, CreatedAt: now,
	}
	database.DB.Create(&primEmail)
	database.DB.Create(&models.Household{ID: hhID, OwnerID: uid, CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.Player{ID: playerID, FirstName: "Jordan", LastName: "Test", CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.HouseholdPlayer{HouseholdID: hhID, PlayerID: playerID, Relationship: "parent_guardian"})

	app := setupNotificationCenterTestApp(uid)

	// 1. Fetch center -> should report unread recommendations including unverified email, recovery codes, player emergency contact, backup channel, personal info
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/users/me/notifications/center", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET center failed: %v status=%d", err, resp.StatusCode)
	}
	var out struct {
		Items                       []NotificationCenterItem `json:"items"`
		UnreadCount                 int                      `json:"unread_count"`
		AccountRecommendationsCount int                      `json:"account_recommendations_count"`
		DismissedCount              int                      `json:"dismissed_count"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.AccountRecommendationsCount < 5 || out.UnreadCount != out.AccountRecommendationsCount {
		t.Fatalf("expected >=5 unread recommendations, got %+v", out)
	}

	// 2. Non-dismissible recommendation rejects dismiss (400)
	respBadDismiss, _ := app.Test(httptest.NewRequest(http.MethodPost, "/api/users/me/notifications/center/rec-verify-primary-email/dismiss", nil))
	if respBadDismiss.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 dismissing required item, got %d", respBadDismiss.StatusCode)
	}

	// 3. Dismissible recommendation succeeds and mark-all-read zeroes unread_count
	respDismiss, _ := app.Test(httptest.NewRequest(http.MethodPost, "/api/users/me/notifications/center/rec-emergency-recovery-codes/dismiss", nil))
	if respDismiss.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 dismissing recovery codes rec, got %d", respDismiss.StatusCode)
	}
	_, _ = app.Test(httptest.NewRequest(http.MethodPost, "/api/users/me/notifications/center/read-all", nil))

	respAfter, _ := app.Test(httptest.NewRequest(http.MethodGet, "/api/users/me/notifications/center", nil))
	out = struct {
		Items                       []NotificationCenterItem `json:"items"`
		UnreadCount                 int                      `json:"unread_count"`
		AccountRecommendationsCount int                      `json:"account_recommendations_count"`
		DismissedCount              int                      `json:"dismissed_count"`
	}{}
	_ = json.NewDecoder(respAfter.Body).Decode(&out)
	if out.UnreadCount != 0 || out.DismissedCount != 1 {
		t.Fatalf("expected unread=0 and dismissed=1, got %+v", out)
	}

	// 4. Resolve all underlying issues -> recommendations count drops to 0
	database.DB.Model(&models.User{}).Where("id = ?", uid).Updates(map[string]interface{}{
		"last_name": "Parent", "dob": "1988-01-01", "gender": "female",
	})
	database.DB.Model(&models.UserEmail{}).Where("id = ?", primEmail.ID).Update("is_verified", true)
	database.DB.Create(&models.UserEmail{
		ID: uuid.New().String(), UserID: uid, Email: "nc-sec-" + uid[:8] + "@example.com",
		IsPrimary: false, IsVerified: true, CreatedAt: now,
	})
	database.DB.Create(&models.RecoveryCode{
		ID: uuid.New().String(), UserID: uid, CodeHash: "hash", CreatedAt: now,
	})
	database.DB.Create(&models.PlayerEmergencyContact{
		ID: uuid.New().String(), HouseholdID: hhID, PlayerID: playerID,
		ContactType: "user", ContactID: uid, Priority: 1, CreatedAt: now, UpdatedAt: now,
	})
	database.DB.Create(&models.HouseholdContact{
		ID: uuid.New().String(), HouseholdID: hhID, FirstName: "Alex", LastName: "Partner",
		DOB: "1989-01-01", Gender: "male", Phone: "+15551112222", PhoneVerified: true,
		CreatedAt: now, UpdatedAt: now,
	})

	respClean, _ := app.Test(httptest.NewRequest(http.MethodGet, "/api/users/me/notifications/center", nil))
	out = struct {
		Items                       []NotificationCenterItem `json:"items"`
		UnreadCount                 int                      `json:"unread_count"`
		AccountRecommendationsCount int                      `json:"account_recommendations_count"`
		DismissedCount              int                      `json:"dismissed_count"`
	}{}
	_ = json.NewDecoder(respClean.Body).Decode(&out)
	for _, it := range out.Items {
		if it.ID != "rec-link-social-accounts" {
			t.Fatalf("expected 0 non-social recommendations when account healthy, got %+v", out.Items)
		}
	}
}
