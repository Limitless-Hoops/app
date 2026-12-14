package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/middleware"
	"github.com/limitless-hoops/api/models"
)

func setupRecoveryTestApp(userID string) *fiber.App {
	app := fiber.New()
	app.Post("/api/auth/recovery/backup/options", LookupRecoveryOptions)
	app.Post("/api/auth/recovery/backup/start", StartBackupRecovery)
	app.Post("/api/auth/recovery/backup/verify", VerifyBackupRecovery)
	app.Post("/api/auth/recovery/code/verify", VerifyRecoveryCode)
	app.Post("/api/auth/recovery/request", SubmitRecoveryRequest)
	app.Post("/api/auth/recovery/token/redeem", RedeemApprovedRecoveryToken)

	prot := app.Group("/api/users/me", func(c *fiber.Ctx) error {
		c.Locals("user_id", userID)
		return c.Next()
	})
	prot.Get("/recovery-codes", GetRecoveryCodesStatus)
	prot.Post("/recovery-codes/regenerate", RegenerateRecoveryCodes)
	prot.Post("/recovery/complete", CompleteAccountRecovery)

	adm := app.Group("/api/admin", middleware.AdminSecretRequired())
	adm.Get("/recovery-requests", AdminListRecoveryRequests)
	adm.Post("/recovery-requests/:id/approve", AdminApproveRecoveryRequest)
	adm.Post("/recovery-requests/:id/deny", AdminDenyRecoveryRequest)
	return app
}

func TestRecoveryThreeTierFlow(t *testing.T) {
	setupHandlerTestDB(t)
	_ = database.DB.AutoMigrate(
		&models.RecoveryCode{},
		&models.RecoveryChallenge{},
		&models.RecoveryRequest{},
		&models.HouseholdContact{},
	)
	os.Setenv("ADMIN_API_SECRET", "super-secret-admin-test-key-32bytes")

	now := time.Now()
	uid := uuid.New().String()
	hhID := uuid.New().String()
	primaryEmail := "rec-primary-" + uid[:8] + "@example.com"
	secondaryEmail := "rec-secondary-" + uid[:8] + "@example.com"
	contactEmailAllowed := "rec-spouse-" + uid[:8] + "@example.com"
	contactEmailBlocked := "rec-babysitter-" + uid[:8] + "@example.com"

	user := models.User{
		ID:        uid,
		FirstName: "Pat",
		LastName:  "Parent",
		DOB:       "1988-05-14",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	defer func() {
		database.DB.Delete(&models.RecoveryCode{}, "user_id = ?", uid)
		database.DB.Delete(&models.RecoveryChallenge{}, "user_id = ?", uid)
		database.DB.Delete(&models.RecoveryRequest{}, "user_id = ?", uid)
		database.DB.Delete(&models.HouseholdContact{}, "household_id = ?", hhID)
		database.DB.Delete(&models.RefreshToken{}, "user_id = ?", uid)
		cleanupTestUsers(uid)
	}()

	primRow := models.UserEmail{
		ID: uuid.New().String(), UserID: uid, Email: primaryEmail,
		IsPrimary: true, IsVerified: true, CreatedAt: now,
	}
	secRow := models.UserEmail{
		ID: uuid.New().String(), UserID: uid, Email: secondaryEmail,
		IsPrimary: false, IsVerified: true, CreatedAt: now,
	}
	database.DB.Create(&primRow)
	database.DB.Create(&secRow)
	database.DB.Create(&models.Household{ID: hhID, OwnerID: uid, CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.HouseholdContact{
		ID: uuid.New().String(), HouseholdID: hhID, FirstName: "Sam", LastName: "Spouse",
		DOB: "1989-02-10", Gender: "female", Email: contactEmailAllowed, AllowRecovery: true,
		CreatedAt: now, UpdatedAt: now,
	})
	database.DB.Create(&models.HouseholdContact{
		ID: uuid.New().String(), HouseholdID: hhID, FirstName: "Ben", LastName: "Sitter",
		DOB: "1998-07-20", Gender: "male", Email: contactEmailBlocked, AllowRecovery: false,
		CreatedAt: now, UpdatedAt: now,
	})
	database.DB.Create(&models.RefreshToken{
		ID: uuid.New().String(), UserID: uid, TokenHash: auth.HashToken("old-session-tok"),
		ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now,
	})

	app := setupRecoveryTestApp(uid)

	// ── Tier 2: Generate 8 Recovery Codes ──
	rGen := httptest.NewRequest(http.MethodPost, "/api/users/me/recovery-codes/regenerate", nil)
	respGen, err := app.Test(rGen)
	if err != nil || respGen.StatusCode != http.StatusOK {
		t.Fatalf("regenerate failed: %v status=%d", err, respGen.StatusCode)
	}
	var genOut struct {
		Codes      []string `json:"codes"`
		TotalCount int      `json:"total_count"`
	}
	_ = json.NewDecoder(respGen.Body).Decode(&genOut)
	if genOut.TotalCount != 8 || len(genOut.Codes) != 8 {
		t.Fatalf("expected 8 codes, got %+v", genOut)
	}

	// Redeem code #1 -> should succeed, mark used, revoke old refresh tokens.
	codeBody, _ := json.Marshal(map[string]string{
		"identifier":    primaryEmail,
		"recovery_code": strings.ToLower(strings.ReplaceAll(genOut.Codes[0], "-", " ")),
	})
	rCode := httptest.NewRequest(http.MethodPost, "/api/auth/recovery/code/verify", bytes.NewReader(codeBody))
	rCode.Header.Set("Content-Type", "application/json")
	respCode, err := app.Test(rCode)
	if err != nil || respCode.StatusCode != http.StatusOK {
		t.Fatalf("verify recovery code failed: %v status=%d", err, respCode.StatusCode)
	}

	var oldRT models.RefreshToken
	database.DB.First(&oldRT, "token_hash = ?", auth.HashToken("old-session-tok"))
	if !oldRT.Revoked {
		t.Fatal("expected old refresh token to be revoked after recovery")
	}

	// Reusing code #1 must fail.
	rCodeReuse := httptest.NewRequest(http.MethodPost, "/api/auth/recovery/code/verify", bytes.NewReader(codeBody))
	rCodeReuse.Header.Set("Content-Type", "application/json")
	if respReuse, _ := app.Test(rCodeReuse); respReuse.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on reused recovery code, got %d", respReuse.StatusCode)
	}

	// ── Tier 1: Backup Contact Options + Wrong DOB Rejected + Valid DOB Accepted ──
	optBody, _ := json.Marshal(map[string]string{"identifier": primaryEmail})
	rOpt := httptest.NewRequest(http.MethodPost, "/api/auth/recovery/backup/options", bytes.NewReader(optBody))
	rOpt.Header.Set("Content-Type", "application/json")
	respOpt, err := app.Test(rOpt)
	if err != nil || respOpt.StatusCode != http.StatusOK {
		t.Fatalf("lookup backup options failed: %v", err)
	}
	var optOut struct {
		Options []recoveryOptionDTO `json:"options"`
	}
	_ = json.NewDecoder(respOpt.Body).Decode(&optOut)
	// Expected exactly 2 options: secondary email + opted-in spouse (NOT sitter).
	if len(optOut.Options) != 2 {
		t.Fatalf("expected 2 backup options (secondary + opted-in contact), got %d: %+v", len(optOut.Options), optOut.Options)
	}

	startBody, _ := json.Marshal(map[string]string{
		"identifier":   primaryEmail,
		"channel_type": optOut.Options[0].ChannelType,
		"channel_id":   optOut.Options[0].ChannelID,
	})
	rStart := httptest.NewRequest(http.MethodPost, "/api/auth/recovery/backup/start", bytes.NewReader(startBody))
	rStart.Header.Set("Content-Type", "application/json")
	respStart, _ := app.Test(rStart)
	var startOut struct {
		ChallengeID string `json:"challenge_id"`
	}
	_ = json.NewDecoder(respStart.Body).Decode(&startOut)

	var ch models.RecoveryChallenge
	database.DB.First(&ch, "id = ?", startOut.ChallengeID)

	badDobBody, _ := json.Marshal(map[string]string{
		"challenge_id": ch.ID,
		"code":         ch.Code,
		"owner_dob":    "1999-01-01",
	})
	rBadDob := httptest.NewRequest(http.MethodPost, "/api/auth/recovery/backup/verify", bytes.NewReader(badDobBody))
	rBadDob.Header.Set("Content-Type", "application/json")
	if respBad, _ := app.Test(rBadDob); respBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong DOB, got %d", respBad.StatusCode)
	}

	goodDobBody, _ := json.Marshal(map[string]string{
		"challenge_id": ch.ID,
		"code":         ch.Code,
		"owner_dob":    "1988-05-14",
	})
	rGoodDob := httptest.NewRequest(http.MethodPost, "/api/auth/recovery/backup/verify", bytes.NewReader(goodDobBody))
	rGoodDob.Header.Set("Content-Type", "application/json")
	if respGood, _ := app.Test(rGoodDob); respGood.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on valid OTP + DOB, got %d", respGood.StatusCode)
	}

	// ── Tier 3: Staff Request -> Admin Auth Guard -> Approve -> Redeem -> Complete ──
	reqBody, _ := json.Marshal(map[string]string{
		"claimed_name":   "Pat Parent",
		"old_identifier": primaryEmail,
		"new_email":      "brandnew-" + uid[:8] + "@example.com",
	})
	rReq := httptest.NewRequest(http.MethodPost, "/api/auth/recovery/request", bytes.NewReader(reqBody))
	rReq.Header.Set("Content-Type", "application/json")
	respReq, _ := app.Test(rReq)
	if respReq.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating ticket, got %d", respReq.StatusCode)
	}
	var ticketOut struct {
		TicketID string `json:"ticket_id"`
	}
	_ = json.NewDecoder(respReq.Body).Decode(&ticketOut)

	// Without X-Admin-Secret must return 401
	rUnauth := httptest.NewRequest(http.MethodGet, "/api/admin/recovery-requests", nil)
	if respUnauth, _ := app.Test(rUnauth); respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without admin secret, got %d", respUnauth.StatusCode)
	}

	// Approve with valid X-Admin-Secret
	rApprove := httptest.NewRequest(http.MethodPost, "/api/admin/recovery-requests/"+ticketOut.TicketID+"/approve", nil)
	rApprove.Header.Set("X-Admin-Secret", "super-secret-admin-test-key-32bytes")
	respApprove, _ := app.Test(rApprove)
	if respApprove.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 approving ticket, got %d", respApprove.StatusCode)
	}
	var approveOut struct {
		DevRecoveryURL string `json:"dev_recovery_url"`
	}
	_ = json.NewDecoder(respApprove.Body).Decode(&approveOut)
	parts := strings.SplitN(approveOut.DevRecoveryURL, "?token=", 2)
	if len(parts) != 2 || parts[1] == "" {
		t.Fatalf("expected dev_recovery_url with ?token=, got %q", approveOut.DevRecoveryURL)
	}

	redeemBody, _ := json.Marshal(map[string]string{"token": parts[1]})
	rRedeem := httptest.NewRequest(http.MethodPost, "/api/auth/recovery/token/redeem", bytes.NewReader(redeemBody))
	rRedeem.Header.Set("Content-Type", "application/json")
	if respRedeem, _ := app.Test(rRedeem); respRedeem.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 redeeming approved token, got %d", respRedeem.StatusCode)
	}

	// Complete recovery by promoting secondary verified email to primary
	compBody, _ := json.Marshal(map[string]interface{}{"promote_email_id": secRow.ID})
	rComp := httptest.NewRequest(http.MethodPost, "/api/users/me/recovery/complete", bytes.NewReader(compBody))
	rComp.Header.Set("Content-Type", "application/json")
	if respComp, _ := app.Test(rComp); respComp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 completing recovery, got %d", respComp.StatusCode)
	}
	var reloadedSec models.UserEmail
	database.DB.First(&reloadedSec, "id = ?", secRow.ID)
	if !reloadedSec.IsPrimary {
		t.Fatal("expected secondary email promoted to primary after CompleteAccountRecovery")
	}
}
