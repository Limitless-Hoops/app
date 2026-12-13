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

func resetAuthLimiters() {
	middleware.OTPRequestIPLimiter.Reset()
	middleware.OTPRequestIdentifierLimiter.Reset()
	middleware.OTPVerifyIPLimiter.Reset()
}

func TestGetAuthConfigFlag(t *testing.T) {
	app := fiber.New()
	app.Get("/api/auth/config", GetAuthConfig)

	t.Setenv("PHONE_LOGIN_ENABLED", "")
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/auth/config", nil))
	if err != nil {
		t.Fatalf("app.Test failed: %v", err)
	}
	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if body["phone_login_enabled"] != true {
		t.Fatalf("expected phone_login_enabled=true by default, got %v", body["phone_login_enabled"])
	}
	if len(body) != 1 {
		t.Fatalf("expected minimal public config without internal provider details, got %v", body)
	}

	t.Setenv("PHONE_LOGIN_ENABLED", "false")
	resp, err = app.Test(httptest.NewRequest(http.MethodGet, "/api/auth/config", nil))
	if err != nil {
		t.Fatalf("app.Test failed: %v", err)
	}
	body = map[string]interface{}{}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if body["phone_login_enabled"] != false {
		t.Fatalf("expected phone_login_enabled=false when disabled, got %v", body["phone_login_enabled"])
	}
}

func TestResolveAuthIdentifier(t *testing.T) {
	t.Setenv("PHONE_LOGIN_ENABLED", "true")

	id, ch, status, _ := resolveAuthIdentifier(" (303) 555-0199 ")
	if status != 0 || ch != "sms" || id != "+13035550199" {
		t.Fatalf("got (%q, %q, %d), want (+13035550199, sms, 0)", id, ch, status)
	}

	id, ch, status, _ = resolveAuthIdentifier(" Parent@Example.com ")
	if status != 0 || ch != "email" || id != "parent@example.com" {
		t.Fatalf("got (%q, %q, %d), want (parent@example.com, email, 0)", id, ch, status)
	}

	// Reject invalid emails and strings with letters, symbols, or wrong digit counts.
	for _, bad := range []string{
		"",
		"303-555-0199abc",
		"303!555#0199",
		"12345",
		"+130355501",
		"not-an-email",
		"bad@domain.",
		"bad@.com",
		"bad@domain.c",
		"Name <a@b.com>",
	} {
		if _, _, st, _ := resolveAuthIdentifier(bad); st != fiber.StatusBadRequest {
			t.Fatalf("input %q: got status %d, want 400", bad, st)
		}
	}

	t.Setenv("PHONE_LOGIN_ENABLED", "false")
	if _, _, st, _ := resolveAuthIdentifier("(303) 555-0199"); st != fiber.StatusForbidden {
		t.Fatalf("disabled phone login: got status %d, want 403", st)
	}
	if id, ch, st, _ := resolveAuthIdentifier("parent@example.com"); st != 0 || ch != "email" || id != "parent@example.com" {
		t.Fatalf("email login should remain active when phone login disabled: got (%q, %q, %d)", id, ch, st)
	}
}

func TestRequestAndVerifyRateLimitEnforcement(t *testing.T) {
	resetAuthLimiters()
	defer resetAuthLimiters()
	t.Setenv("PHONE_LOGIN_ENABLED", "true")

	app := fiber.New()
	app.Post("/api/auth/otp/request", RequestAuthOTP)
	app.Post("/api/auth/otp/verify", VerifyAuthOTP)

	// Exhaust identifier quota before hitting database to verify HTTP 429 + Retry-After.
	for i := 0; i < 5; i++ {
		if ok, _ := middleware.OTPRequestIdentifierLimiter.Allow("sms:+13035550199"); !ok {
			t.Fatalf("limiter exhausted early on iteration %d", i)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/otp/request", bytes.NewBufferString(`{"identifier":"(303) 555-0199"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test failed: %v", err)
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}

	// Exhaust verify IP limiter (fiber test requests come from 0.0.0.0).
	for i := 0; i < 25; i++ {
		_, _ = middleware.OTPVerifyIPLimiter.Allow("0.0.0.0")
	}
	vreq := httptest.NewRequest(http.MethodPost, "/api/auth/otp/verify", bytes.NewBufferString(`{"identifier":"3035550199","code":"123456"}`))
	vreq.Header.Set("Content-Type", "application/json")
	vresp, err := app.Test(vreq)
	if err != nil {
		t.Fatalf("app.Test failed: %v", err)
	}
	if vresp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("verify status = %d, want 429", vresp.StatusCode)
	}
}

func TestPhoneLoginEndToEndDB(t *testing.T) {
	setupHandlerTestDB(t)
	resetAuthLimiters()
	defer resetAuthLimiters()

	t.Setenv("PHONE_LOGIN_ENABLED", "true")
	t.Setenv("SMS_PROVIDER", "mock")
	t.Setenv("SMS_DEV_MOCK", "true")
	t.Setenv("APP_ENV", "development")

	app := fiber.New()
	app.Post("/api/auth/otp/request", RequestAuthOTP)
	app.Post("/api/auth/otp/verify", VerifyAuthOTP)

	// 1. Request SMS OTP in dev mock mode -> should return 200 with dev_sms_code.
	req := httptest.NewRequest(http.MethodPost, "/api/auth/otp/request", bytes.NewBufferString(`{"identifier":"(303) 555-0142"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request OTP failed: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("request OTP status = %d, want 200", resp.StatusCode)
	}
	var reqBody map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&reqBody)
	code, _ := reqBody["dev_sms_code"].(string)
	if len(code) != 6 {
		t.Fatalf("expected 6-digit dev_sms_code in mock dev mode, got %q", code)
	}

	// 2. Verify SMS OTP -> creates user + verified primary phone + JWT carrying phone & auth_method=phone.
	verifyPayload, _ := json.Marshal(map[string]string{
		"identifier": "303-555-0142",
		"code":       code,
	})
	vreq := httptest.NewRequest(http.MethodPost, "/api/auth/otp/verify", bytes.NewReader(verifyPayload))
	vreq.Header.Set("Content-Type", "application/json")
	vresp, err := app.Test(vreq)
	if err != nil {
		t.Fatalf("verify OTP failed: %v", err)
	}
	if vresp.StatusCode != http.StatusOK {
		t.Fatalf("verify OTP status = %d, want 200", vresp.StatusCode)
	}
	var verifyBody struct {
		AccessToken string      `json:"access_token"`
		AuthMethod  string      `json:"auth_method"`
		User        models.User `json:"user"`
	}
	_ = json.NewDecoder(vresp.Body).Decode(&verifyBody)
	if verifyBody.AuthMethod != "phone" {
		t.Fatalf("auth_method = %q, want phone", verifyBody.AuthMethod)
	}
	claims, err := auth.ParseAccessToken(verifyBody.AccessToken)
	if err != nil {
		t.Fatalf("ParseAccessToken failed: %v", err)
	}
	if claims.Phone != "+13035550142" || claims.AuthMethod != "phone" {
		t.Fatalf("unexpected JWT claims: %+v", claims)
	}

	// 3. Verify primary phone prevents OAuth disconnect lockout only when PHONE_LOGIN_ENABLED=true.
	if countAlternativeLoginMethods(verifyBody.User.ID, nil) != 1 {
		t.Fatalf("expected 1 alternative login method for verified primary phone")
	}
	t.Setenv("PHONE_LOGIN_ENABLED", "false")
	if countAlternativeLoginMethods(verifyBody.User.ID, nil) != 0 {
		t.Fatalf("expected 0 login methods when phone login disabled and no email/OAuth present")
	}

	// 4. Secondary phone on another account must not block creating a primary phone login.
	otherUser := models.User{ID: uuid.New().String(), CreatedAt: time.Now(), UpdatedAt: time.Now()}
	_ = database.DB.Create(&otherUser)
	_ = database.DB.Create(&models.UserPhone{
		ID:         uuid.New().String(),
		UserID:     otherUser.ID,
		Phone:      "+13035550199",
		IsPrimary:  false,
		IsVerified: true,
		CreatedAt:  time.Now(),
	})
	phoneUser, err := getOrCreateUserByPhone("+13035550199")
	if err != nil {
		t.Fatalf("getOrCreateUserByPhone failed: %v", err)
	}
	if phoneUser.ID == otherUser.ID {
		t.Fatal("secondary phone hijacked another user's login")
	}
}
