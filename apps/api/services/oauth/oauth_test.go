package oauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRegistryAndAuthURLs(t *testing.T) {
	r := NewDefaultRegistry()
	infos := r.ListInfo()
	if len(infos) != 5 {
		t.Fatalf("expected 5 providers, got %d", len(infos))
	}
	wantOrder := []string{ProviderFacebook, ProviderX, ProviderMicrosoft, ProviderApple, ProviderGoogle}
	for i, want := range wantOrder {
		if infos[i].ID != want {
			t.Fatalf("index %d: want %q, got %q", i, want, infos[i].ID)
		}
	}

	// Google incremental scopes
	g := &GoogleAdapter{
		clientID:     "g-id",
		clientSecret: "g-sec",
		authURL:      "https://accounts.google.com/o/oauth2/v2/auth",
	}
	loginScopes := g.ScopesFor([]string{CapSignIn})
	if len(loginScopes) != 3 {
		t.Fatalf("expected 3 minimal login scopes, got %v", loginScopes)
	}
	extScopes := g.ScopesFor([]string{CapSignIn, CapEmailSend, CapCalendarSync})
	if len(extScopes) != 5 {
		t.Fatalf("expected 5 extended scopes, got %v", extScopes)
	}
	u, err := g.AuthURL("st1", "n1", PKCEChallenge("ver1"), "http://localhost:3000/api/auth/oauth/google/callback", extScopes)
	if err != nil {
		t.Fatalf("Google AuthURL failed: %v", err)
	}
	parsed, _ := url.Parse(u)
	if parsed.Query().Get("prompt") != "consent" || parsed.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("unexpected google auth URL params: %s", u)
	}

	// Apple form_post check
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ECDSA key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal PKCS8 key: %v", err)
	}
	pemStr := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))

	a := &AppleAdapter{
		clientID:   "com.limitlesshoops.web",
		teamID:     "TEAM123456",
		keyID:      "KEY1234567",
		privatePEM: pemStr,
		authURL:    "https://appleid.apple.com/auth/authorize",
	}
	if !a.IsConfigured() {
		t.Fatal("expected AppleAdapter to report configured")
	}
	appleURL, err := a.AuthURL("st2", "n2", "", "https://api.limitlesshoops.com/api/auth/oauth/apple/callback", nil)
	if err != nil {
		t.Fatalf("Apple AuthURL failed: %v", err)
	}
	if !strings.Contains(appleURL, "response_mode=form_post") {
		t.Fatalf("expected response_mode=form_post in Apple URL: %s", appleURL)
	}
	secretJWT, err := a.buildClientSecret()
	if err != nil || len(strings.Split(secretJWT, ".")) != 3 {
		t.Fatalf("expected valid ES256 client_secret JWT, err=%v", err)
	}
}

func TestXAdapterExchangeAndEmailLessProfile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			user, pass, ok := r.BasicAuth()
			if !ok || user != "x-client" || pass != "x-secret" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = r.ParseForm()
			if r.Form.Get("code_verifier") != "ver-xyz" {
				http.Error(w, "missing verifier", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token":  "x-at-123",
				"refresh_token": "x-rt-456",
				"scope":         "users.read tweet.read offline.access",
				"expires_in":    7200,
			})
		case "/users/me":
			if r.Header.Get("Authorization") != "Bearer x-at-123" {
				http.Error(w, "bad bearer", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"data": map[string]string{
					"id":                "x-999",
					"name":              "Jordan Hoop",
					"username":          "jhoop",
					"profile_image_url": "https://pbs.twimg.com/profile_images/1.jpg",
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	x := &XAdapter{
		clientID:     "x-client",
		clientSecret: "x-secret",
		tokenURL:     srv.URL + "/token",
		userInfoURL:  srv.URL + "/users/me",
	}

	bundle, profile, err := x.ExchangeCode(context.Background(), "code-1", "ver-xyz", "http://localhost:3000/api/auth/oauth/x/callback", nil)
	if err != nil {
		t.Fatalf("X ExchangeCode failed: %v", err)
	}
	if bundle.AccessToken != "x-at-123" || bundle.RefreshToken != "x-rt-456" {
		t.Fatalf("unexpected token bundle: %+v", bundle)
	}
	if profile.ProviderUserID != "x-999" || profile.Username != "jhoop" || profile.FirstName != "Jordan" || profile.LastName != "Hoop" || profile.Email != "" {
		t.Fatalf("unexpected X profile: %+v", profile)
	}
}

func TestMicrosoftAndFacebookExchange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ms/token":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token":  "ms-at",
				"refresh_token": "ms-rt",
				"expires_in":    3600,
			})
		case "/ms/me":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"id":                "ms-user-1",
				"displayName":       "Alex Coach",
				"givenName":         "Alex",
				"surname":           "Coach",
				"mail":              "Alex.Coach@Outlook.com",
				"userPrincipalName": "alex.coach@outlook.com",
			})
		case "/fb/token":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token": "fb-at",
				"expires_in":   5184000,
			})
		case "/fb/me":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"id":         "fb-user-1",
				"name":       "Sam Parent",
				"first_name": "Sam",
				"last_name":  "Parent",
				"email":      "Sam@Example.com",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ms := &MicrosoftAdapter{
		clientID:     "ms-id",
		clientSecret: "ms-sec",
		tokenURL:     srv.URL + "/ms/token",
		userInfoURL:  srv.URL + "/ms/me",
	}
	_, msProf, err := ms.ExchangeCode(context.Background(), "c", "v", "http://localhost:3000/cb", nil)
	if err != nil {
		t.Fatalf("Microsoft ExchangeCode failed: %v", err)
	}
	if msProf.Email != "alex.coach@outlook.com" || !msProf.EmailVerified || msProf.FirstName != "Alex" {
		t.Fatalf("unexpected Microsoft profile: %+v", msProf)
	}

	fb := &FacebookAdapter{
		clientID:     "fb-id",
		clientSecret: "fb-sec",
		tokenURL:     srv.URL + "/fb/token",
		userInfoURL:  srv.URL + "/fb/me",
	}
	_, fbProf, err := fb.ExchangeCode(context.Background(), "c", "", "http://localhost:3000/cb", nil)
	if err != nil {
		t.Fatalf("Facebook ExchangeCode failed: %v", err)
	}
	if fbProf.Email != "sam@example.com" || !fbProf.EmailVerified || fbProf.ProviderUserID != "fb-user-1" {
		t.Fatalf("unexpected Facebook profile: %+v", fbProf)
	}
}
