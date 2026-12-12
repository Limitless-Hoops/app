package oauth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type GoogleAdapter struct {
	clientID     string
	clientSecret string
	authURL      string
	tokenURL     string
	userInfoURL  string
	jwksURL      string
	revokeURL    string
}

func NewGoogleAdapter() *GoogleAdapter {
	return &GoogleAdapter{
		clientID:     strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")),
		clientSecret: strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")),
		authURL:      "https://accounts.google.com/o/oauth2/v2/auth",
		tokenURL:     "https://oauth2.googleapis.com/token",
		userInfoURL:  "https://openidconnect.googleapis.com/v1/userinfo",
		jwksURL:      "https://www.googleapis.com/oauth2/v3/certs",
		revokeURL:    "https://oauth2.googleapis.com/revoke",
	}
}

func (g *GoogleAdapter) ID() string          { return ProviderGoogle }
func (g *GoogleAdapter) Label() string       { return "Google" }
func (g *GoogleAdapter) SupportsEmail() bool { return true }
func (g *GoogleAdapter) IsConfigured() bool  { return g.clientID != "" && g.clientSecret != "" }
func (g *GoogleAdapter) AvailableCapabilities() []string {
	return []string{CapSignIn, CapEmailSend, CapCalendarSync}
}

func (g *GoogleAdapter) ScopesFor(capabilities []string) []string {
	scopes := []string{"openid", "email", "profile"}
	for _, capName := range capabilities {
		switch capName {
		case CapEmailSend:
			scopes = append(scopes, "https://www.googleapis.com/auth/gmail.send")
		case CapCalendarSync:
			scopes = append(scopes, "https://www.googleapis.com/auth/calendar.events")
		}
	}
	return dedupeStrings(scopes)
}

func (g *GoogleAdapter) AuthURL(state, nonce, codeChallenge, redirectURI string, scopes []string) (string, error) {
	if !g.IsConfigured() {
		return "", errors.New("google OAuth is not configured")
	}
	if len(scopes) == 0 {
		scopes = g.ScopesFor(nil)
	}
	q := url.Values{
		"client_id":              {g.clientID},
		"redirect_uri":           {redirectURI},
		"response_type":          {"code"},
		"scope":                  {strings.Join(scopes, " ")},
		"state":                  {state},
		"nonce":                  {nonce},
		"code_challenge":         {codeChallenge},
		"code_challenge_method":  {"S256"},
		"access_type":            {"offline"},
		"include_granted_scopes": {"true"},
	}
	// Request consent when extended capabilities beyond basic sign-in are requested
	// so Google issues a refresh token cleanly.
	if len(scopes) > 3 {
		q.Set("prompt", "consent")
	}
	return g.authURL + "?" + q.Encode(), nil
}

func (g *GoogleAdapter) ExchangeCode(ctx context.Context, code, codeVerifier, redirectURI string, _ map[string]string) (TokenBundle, ProviderProfile, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {g.clientID},
		"client_secret": {g.clientSecret},
		"redirect_uri":  {redirectURI},
		"code_verifier": {codeVerifier},
	}
	var tokResp standardTokenResponse
	if err := postFormJSON(ctx, g.tokenURL, form, "", "", &tokResp); err != nil {
		return TokenBundle{}, ProviderProfile{}, err
	}

	bundle := TokenBundle{
		AccessToken:  tokResp.AccessToken,
		RefreshToken: tokResp.RefreshToken,
		IDToken:      tokResp.IDToken,
		TokenType:    tokResp.TokenType,
		Scope:        tokResp.Scope,
		ExpiresAt:    expiresInPtr(tokResp.ExpiresIn),
	}

	profile := ProviderProfile{}
	if tokResp.IDToken != "" {
		tok, err := verifyOIDCToken(ctx, tokResp.IDToken, g.jwksURL, g.clientID, "https://accounts.google.com", "accounts.google.com")
		if err != nil {
			return TokenBundle{}, ProviderProfile{}, err
		}
		sub, _ := tok.Subject()
		profile.ProviderUserID = sub
		_ = tok.Get("email", &profile.Email)
		_ = tok.Get("email_verified", &profile.EmailVerified)
		_ = tok.Get("given_name", &profile.FirstName)
		_ = tok.Get("family_name", &profile.LastName)
		_ = tok.Get("name", &profile.DisplayName)
		_ = tok.Get("picture", &profile.AvatarURL)
	}

	if profile.ProviderUserID == "" && tokResp.AccessToken != "" {
		var u struct {
			Sub           string `json:"sub"`
			Email         string `json:"email"`
			EmailVerified bool   `json:"email_verified"`
			GivenName     string `json:"given_name"`
			FamilyName    string `json:"family_name"`
			Name          string `json:"name"`
			Picture       string `json:"picture"`
		}
		if err := getJSONWithBearer(ctx, g.userInfoURL, tokResp.AccessToken, &u); err != nil {
			return TokenBundle{}, ProviderProfile{}, err
		}
		profile = ProviderProfile{
			ProviderUserID: u.Sub,
			Email:          strings.ToLower(strings.TrimSpace(u.Email)),
			EmailVerified:  u.EmailVerified,
			FirstName:      u.GivenName,
			LastName:       u.FamilyName,
			DisplayName:    u.Name,
			AvatarURL:      u.Picture,
		}
	}

	profile.Email = strings.ToLower(strings.TrimSpace(profile.Email))
	if profile.ProviderUserID == "" {
		return TokenBundle{}, ProviderProfile{}, errors.New("google profile missing subject")
	}
	return bundle, profile, nil
}

func (g *GoogleAdapter) RefreshAccessToken(ctx context.Context, refreshToken string) (TokenBundle, error) {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {g.clientID},
		"client_secret": {g.clientSecret},
	}
	var tokResp standardTokenResponse
	if err := postFormJSON(ctx, g.tokenURL, form, "", "", &tokResp); err != nil {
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

func (g *GoogleAdapter) RevokeToken(ctx context.Context, token string) error {
	if token == "" || g.revokeURL == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.revokeURL, strings.NewReader(url.Values{"token": {token}}.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}
