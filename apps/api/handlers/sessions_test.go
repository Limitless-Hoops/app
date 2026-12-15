package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/middleware"
	"github.com/limitless-hoops/api/models"
)

func TestSessionMetadataAndImmediateRevocation(t *testing.T) {
	setupHandlerTestDB(t)
	_ = database.DB.AutoMigrate(&models.RefreshToken{}, &models.NotificationEvent{})

	now := time.Now().UTC()
	uid := uuid.NewString()
	emailAddr := "sess-" + uid[:8] + "@example.com"

	database.DB.Create(&models.User{
		ID: uid, FirstName: "Alex", LastName: "Session", AccountStatus: "active", CreatedAt: now, UpdatedAt: now,
	})
	database.DB.Create(&models.UserEmail{
		ID: uuid.NewString(), UserID: uid, Email: emailAddr, IsPrimary: true, IsVerified: true, CreatedAt: now,
	})
	t.Cleanup(func() {
		database.DB.Delete(&models.RefreshToken{}, "user_id = ?", uid)
		cleanupTestUsers(uid)
	})

	app := fiber.New()
	app.Post("/test/mint", func(c *fiber.Ctx) error {
		at, rt, _, err := createPersistedSession(c, uid, emailAddr, "", "email", "manual")
		if err != nil {
			return c.Status(500).JSON(fiber.Map{"error": err.Error()})
		}
		recordSignInActivity(uid, "email", "manual", extractSessionMetadata(c))
		return c.JSON(fiber.Map{"access_token": at, "refresh_token": rt})
	})
	prot := app.Group("/api", middleware.Protected())
	prot.Get("/auth/me", GetMe)
	prot.Get("/users/me/sessions", GetMySessions)
	prot.Delete("/users/me/sessions/:id", RevokeSession)
	prot.Post("/users/me/sessions/revoke-others", RevokeOtherSessions)
	prot.Get("/users/me/notifications/events", GetNotificationEvents)
	prot.Get("/users/me/notifications/center", GetNotificationCenter)

	// Mint Session 1 (from CDN geo header + Chrome/macOS)
	req1 := httptest.NewRequest(http.MethodPost, "/test/mint", nil)
	req1.Header.Set("CF-Connecting-IP", "203.0.113.42")
	req1.Header.Set("CF-IPCity", "Denver")
	req1.Header.Set("CF-IPCountry", "US")
	req1.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/128.0.0.0 Safari/537.36")
	resp1, _ := app.Test(req1)
	var tok1 struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.NewDecoder(resp1.Body).Decode(&tok1)

	// Mint Session 2 (from private IP + Safari/iPhone)
	req2 := httptest.NewRequest(http.MethodPost, "/test/mint", nil)
	req2.Header.Set("X-Real-IP", "192.168.1.50")
	req2.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Safari/604.1")
	resp2, _ := app.Test(req2)
	var tok2 struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.NewDecoder(resp2.Body).Decode(&tok2)

	// List sessions from Session 1
	listReq := httptest.NewRequest(http.MethodGet, "/api/users/me/sessions", nil)
	listReq.Header.Set("Authorization", "Bearer "+tok1.AccessToken)
	listResp, err := app.Test(listReq)
	if err != nil || listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /sessions failed: err=%v status=%d", err, listResp.StatusCode)
	}
	var out struct {
		Sessions []SessionActivityItem `json:"sessions"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&out)
	if len(out.Sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(out.Sessions))
	}

	var currentCount int
	var otherID string
	for _, s := range out.Sessions {
		if s.IsCurrent {
			currentCount++
			if s.DeviceLabel != "Chrome on macOS" || s.Location != "Denver, US" || s.IPAddress != "203.0.113.42" {
				t.Fatalf("unexpected current session metadata: %+v", s)
			}
		} else {
			otherID = s.ID
			if s.DeviceLabel != "Safari on iPhone" || s.Location != "Local Network" || s.IPAddress != "192.168.1.50" {
				t.Fatalf("unexpected other session metadata: %+v", s)
			}
		}
	}
	if currentCount != 1 || otherID == "" {
		t.Fatalf("expected exactly 1 current session and 1 other session, got %+v", out.Sessions)
	}

	// Revoke Session 2 from Session 1 -> Session 2's JWT must be immediately rejected (401)
	revReq := httptest.NewRequest(http.MethodDelete, "/api/users/me/sessions/"+otherID, nil)
	revReq.Header.Set("Authorization", "Bearer "+tok1.AccessToken)
	revResp, _ := app.Test(revReq)
	if revResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 revoking other session, got %d", revResp.StatusCode)
	}

	meReq2 := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	meReq2.Header.Set("Authorization", "Bearer "+tok2.AccessToken)
	meResp2, _ := app.Test(meReq2)
	if meResp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected immediate 401 on revoked session JWT, got %d", meResp2.StatusCode)
	}

	// Session 1 remains valid and activity events include sign-in + sign-out
	meReq1 := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	meReq1.Header.Set("Authorization", "Bearer "+tok1.AccessToken)
	meResp1, _ := app.Test(meReq1)
	if meResp1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on active session 1, got %d", meResp1.StatusCode)
	}

	// Audit-only events (sign-in, remote sign-out) appear in /events with "Audit only", NOT in Bell /center
	evReq := httptest.NewRequest(http.MethodGet, "/api/users/me/notifications/events", nil)
	evReq.Header.Set("Authorization", "Bearer "+tok1.AccessToken)
	evResp, _ := app.Test(evReq)
	var evs []models.NotificationEvent
	_ = json.NewDecoder(evResp.Body).Decode(&evs)
	if len(evs) < 3 {
		t.Fatalf("expected >=3 audit events (2 sign-ins + 1 remote sign-out), got %d", len(evs))
	}
	for _, ev := range evs {
		if ev.ChannelsDelivered != "Audit only" || ev.ShowInBell {
			t.Fatalf("expected Audit only & ShowInBell=false for %q, got delivered=%q bell=%v", ev.Title, ev.ChannelsDelivered, ev.ShowInBell)
		}
	}

	centerReq := httptest.NewRequest(http.MethodGet, "/api/users/me/notifications/center", nil)
	centerReq.Header.Set("Authorization", "Bearer "+tok1.AccessToken)
	centerResp, _ := app.Test(centerReq)
	var centerOut struct {
		Items []NotificationCenterItem `json:"items"`
	}
	_ = json.NewDecoder(centerResp.Body).Decode(&centerOut)
	for _, it := range centerOut.Items {
		if it.Category != "account" || !strings.HasPrefix(it.ID, "rec-") {
			t.Fatalf("expected no audit-only evt-* items in Bell feed, got %+v", it)
		}
	}

	// Verify server pagination on /sessions and /notifications/events
	pSessReq := httptest.NewRequest(http.MethodGet, "/api/users/me/sessions?page=2&page_size=1", nil)
	pSessReq.Header.Set("Authorization", "Bearer "+tok1.AccessToken)
	pSessResp, _ := app.Test(pSessReq)
	var pSessOut struct {
		Sessions   []SessionActivityItem `json:"sessions"`
		Page       int                   `json:"page"`
		TotalPages int                   `json:"total_pages"`
		Total      int64                 `json:"total"`
	}
	_ = json.NewDecoder(pSessResp.Body).Decode(&pSessOut)
	if len(pSessOut.Sessions) != 1 || pSessOut.Page != 2 || pSessOut.TotalPages != 2 || pSessOut.Total != 2 {
		t.Fatalf("unexpected paginated sessions payload: %+v", pSessOut)
	}

	pEvReq := httptest.NewRequest(http.MethodGet, "/api/users/me/notifications/events?page=1&page_size=2&category=account", nil)
	pEvReq.Header.Set("Authorization", "Bearer "+tok1.AccessToken)
	pEvResp, _ := app.Test(pEvReq)
	var pEvOut struct {
		Items      []models.NotificationEvent `json:"items"`
		Page       int                        `json:"page"`
		TotalPages int                        `json:"total_pages"`
		Total      int64                      `json:"total"`
		HasMore    bool                       `json:"has_more"`
	}
	_ = json.NewDecoder(pEvResp.Body).Decode(&pEvOut)
	if len(pEvOut.Items) != 2 || pEvOut.Page != 1 || pEvOut.Total != 2 || pEvOut.TotalPages != 1 || pEvOut.HasMore {
		t.Fatalf("unexpected paginated events payload: %+v", pEvOut)
	}
}
