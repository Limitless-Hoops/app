package handlers

import (
	"bytes"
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

func TestExportMyDataPDF(t *testing.T) {
	setupHandlerTestDB(t)
	_ = database.MigrateHouseholdSchema(database.DB)
	_ = database.DB.AutoMigrate(&models.RefreshToken{}, &models.NotificationEvent{}, &models.Membership{}, &models.RecoveryCode{})

	now := time.Now().UTC()
	uid := uuid.NewString()
	hhID := uuid.NewString()
	emailAddr := "export-" + uid[:8] + "@example.com"

	database.DB.Create(&models.User{
		ID: uid, FirstName: "Jordan", LastName: "Exporter", DOB: "1986-08-20", Gender: "male", AccountStatus: "active", CreatedAt: now, UpdatedAt: now,
	})
	database.DB.Create(&models.UserEmail{
		ID: uuid.NewString(), UserID: uid, Email: emailAddr, IsPrimary: true, IsVerified: true, CreatedAt: now,
	})
	database.DB.Create(&models.Household{ID: hhID, OwnerID: uid, CreatedAt: now, UpdatedAt: now})

	secretTokenHash := "secret_hash_must_never_leak_" + uid[:8]
	database.DB.Create(&models.RefreshToken{
		ID: uuid.NewString(), UserID: uid, TokenHash: secretTokenHash,
		AuthMethod: "email", Provider: "manual", SessionEmail: emailAddr,
		IPAddress: "203.0.113.99", DeviceLabel: "Chrome on macOS", Location: "Denver, US",
		ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now,
	})
	database.DB.Create(&models.NotificationEvent{
		ID: "evt-" + uuid.NewString(), UserID: uid, Category: "security", Priority: "low",
		Title: "Sample Audit Log Event", Summary: "Export test activity summary.",
		ChannelsDelivered: "Audit only", ShowInBell: false, CreatedAt: now,
	})

	t.Cleanup(func() {
		database.DB.Delete(&models.RefreshToken{}, "user_id = ?", uid)
		cleanupTestUsers(uid)
	})

	token, err := auth.IssueAccessTokenForIdentity(uid, emailAddr, "", "email", "manual")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	app := fiber.New()
	prot := app.Group("/api", middleware.Protected())
	prot.Get("/users/me/export/pdf", ExportMyDataPDF)

	req := httptest.NewRequest(http.MethodGet, "/api/users/me/export/pdf", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET export/pdf failed: err=%v status=%d", err, resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("expected Content-Type application/pdf, got %q", ct)
	}

	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	raw := buf.Bytes()

	if !bytes.HasPrefix(raw, []byte("%PDF-1.4")) {
		t.Fatalf("expected valid %%PDF-1.4 header, got prefix %q", string(raw[:12]))
	}
	if !bytes.Contains(raw, []byte("%%EOF")) || !bytes.Contains(raw, []byte("xref")) {
		t.Fatalf("expected xref table and %%%%EOF trailer in generated PDF")
	}
	if !bytes.Contains(raw, []byte("Jordan Exporter")) || !bytes.Contains(raw, []byte("203.0.113.99")) || !bytes.Contains(raw, []byte("Sample Audit Log Event")) {
		t.Fatalf("expected user profile, session IP, and activity event in PDF body")
	}
	if bytes.Contains(raw, []byte(secretTokenHash)) {
		t.Fatalf("secret refresh token hash leaked into PDF export")
	}

	// Verify audit event recorded for export
	var exportEvents []models.NotificationEvent
	database.DB.Where("user_id = ? AND title = ?", uid, "Account data exported (PDF)").Find(&exportEvents)
	if len(exportEvents) != 1 || exportEvents[0].ShowInBell {
		t.Fatalf("expected 1 audit-only export event recorded, got %+v", exportEvents)
	}
}
