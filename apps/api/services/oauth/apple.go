package oauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jwt"
)

type AppleAdapter struct {
	clientID   string
	teamID     string
	keyID      string
	privatePEM string
	authURL    string
	tokenURL   string
	jwksURL    string
	revokeURL  string
}

func NewAppleAdapter() *AppleAdapter {
	return &AppleAdapter{
		clientID:   strings.TrimSpace(os.Getenv("APPLE_CLIENT_ID")),
		teamID:     strings.TrimSpace(os.Getenv("APPLE_TEAM_ID")),
		keyID:      strings.TrimSpace(os.Getenv("APPLE_KEY_ID")),
		privatePEM: strings.ReplaceAll(strings.TrimSpace(os.Getenv("APPLE_PRIVATE_KEY")), `\n`, "\n"),
		authURL:    "https://appleid.apple.com/auth/authorize",
		tokenURL:   "https://appleid.apple.com/auth/token",
		jwksURL:    "https://appleid.apple.com/auth/keys",
		revokeURL:  "https://appleid.apple.com/auth/revoke",
	}
}

func (a *AppleAdapter) ID() string          { return ProviderApple }
func (a *AppleAdapter) Label() string       { return "Apple" }
func (a *AppleAdapter) SupportsEmail() bool { return true }
func (a *AppleAdapter) IsConfigured() bool {
	return a.clientID != "" && a.teamID != "" && a.keyID != "" && a.privatePEM != ""
}
func (a *AppleAdapter) AvailableCapabilities() []string { return []string{CapSignIn} }

func (a *AppleAdapter) ScopesFor(_ []string) []string {
	return []string{"name", "email"}
}

func (a *AppleAdapter) AuthURL(state, nonce, _ string, redirectURI string, scopes []string) (string, error) {
	if !a.IsConfigured() {
		return "", errors.New("apple Sign In is not configured")
	}
	if len(scopes) == 0 {
		scopes = a.ScopesFor(nil)
	}
	q := url.Values{
		"client_id":     {a.clientID},
		"redirect_uri":  {redirectURI},
		"response_type": {"code"},
		"response_mode": {"form_post"},
		"scope":         {strings.Join(scopes, " ")},
		"state":         {state},
		"nonce":         {nonce},
	}
	return a.authURL + "?" + q.Encode(), nil
}

func (a *AppleAdapter) buildClientSecret() (string, error) {
	block, _ := pem.Decode([]byte(a.privatePEM))
	if block == nil {
		return "", errors.New("apple private key is not valid PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return "", fmt.Errorf("parse apple private key: %w", err)
	}
	ecKey, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return "", errors.New("apple private key is not ECDSA")
	}

	now := time.Now()
	tok := jwt.New()
	_ = tok.Set(jwt.IssuerKey, a.teamID)
	_ = tok.Set(jwt.IssuedAtKey, now)
	_ = tok.Set(jwt.ExpirationKey, now.Add(5*time.Minute))
	_ = tok.Set(jwt.AudienceKey, "https://appleid.apple.com")
	_ = tok.Set(jwt.SubjectKey, a.clientID)

	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.ES256(), ecKey))
	if err != nil {
		return "", fmt.Errorf("sign apple client secret: %w", err)
	}
	return string(signed), nil
}

func (a *AppleAdapter) ExchangeCode(ctx context.Context, code, _ string, redirectURI string, extra map[string]string) (TokenBundle, ProviderProfile, error) {
	clientSecret, err := a.buildClientSecret()
	if err != nil {
		return TokenBundle{}, ProviderProfile{}, err
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {a.clientID},
		"client_secret": {clientSecret},
		"redirect_uri":  {redirectURI},
	}
	var tokResp standardTokenResponse
	if err := postFormJSON(ctx, a.tokenURL, form, "", "", &tokResp); err != nil {
		return TokenBundle{}, ProviderProfile{}, err
	}

	tok, err := verifyOIDCToken(ctx, tokResp.IDToken, a.jwksURL, a.clientID, "https://appleid.apple.com")
	if err != nil {
		return TokenBundle{}, ProviderProfile{}, err
	}

	sub, _ := tok.Subject()
	var email string
	_ = tok.Get("email", &email)

	// Apple puts email_verified as either bool or string "true".
	emailVerified := false
	var evBool bool
	if err := tok.Get("email_verified", &evBool); err == nil {
		emailVerified = evBool
	} else {
		var evStr string
		if err := tok.Get("email_verified", &evStr); err == nil {
			emailVerified = strings.EqualFold(evStr, "true")
		}
	}

	profile := ProviderProfile{
		ProviderUserID: sub,
		Email:          strings.ToLower(strings.TrimSpace(email)),
		EmailVerified:  emailVerified,
	}

	// Apple sends the user's name only on the very first authorization via the
	// form_post `user` JSON payload.
	if rawUser := strings.TrimSpace(extra["apple_user"]); rawUser != "" {
		var au struct {
			Name struct {
				FirstName string `json:"firstName"`
				LastName  string `json:"lastName"`
			} `json:"name"`
			Email string `json:"email"`
		}
		if json.Unmarshal([]byte(rawUser), &au) == nil {
			profile.FirstName = strings.TrimSpace(au.Name.FirstName)
			profile.LastName = strings.TrimSpace(au.Name.LastName)
			profile.DisplayName = strings.TrimSpace(profile.FirstName + " " + profile.LastName)
			if profile.Email == "" && au.Email != "" {
				profile.Email = strings.ToLower(strings.TrimSpace(au.Email))
			}
		}
	}

	if profile.ProviderUserID == "" {
		return TokenBundle{}, ProviderProfile{}, errors.New("apple id_token missing subject")
	}

	bundle := TokenBundle{
		AccessToken:  tokResp.AccessToken,
		RefreshToken: tokResp.RefreshToken,
		IDToken:      tokResp.IDToken,
		TokenType:    tokResp.TokenType,
		Scope:        tokResp.Scope,
		ExpiresAt:    expiresInPtr(tokResp.ExpiresIn),
	}
	return bundle, profile, nil
}

func (a *AppleAdapter) RefreshAccessToken(ctx context.Context, refreshToken string) (TokenBundle, error) {
	clientSecret, err := a.buildClientSecret()
	if err != nil {
		return TokenBundle{}, err
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {a.clientID},
		"client_secret": {clientSecret},
	}
	var tokResp standardTokenResponse
	if err := postFormJSON(ctx, a.tokenURL, form, "", "", &tokResp); err != nil {
		return TokenBundle{}, err
	}
	return TokenBundle{
		AccessToken:  tokResp.AccessToken,
		RefreshToken: tokResp.RefreshToken,
		IDToken:      tokResp.IDToken,
		TokenType:    tokResp.TokenType,
		Scope:        tokResp.Scope,
		ExpiresAt:    expiresInPtr(tokResp.ExpiresIn),
	}, nil
}

func (a *AppleAdapter) RevokeToken(_ context.Context, _ string) error {
	return nil
}
