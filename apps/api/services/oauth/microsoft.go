package oauth

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
)

type MicrosoftAdapter struct {
	clientID     string
	clientSecret string
	tenant       string
	authURL      string
	tokenURL     string
	userInfoURL  string
}

func NewMicrosoftAdapter() *MicrosoftAdapter {
	tenant := strings.TrimSpace(os.Getenv("MICROSOFT_TENANT_ID"))
	if tenant == "" {
		tenant = "common"
	}
	base := "https://login.microsoftonline.com/" + tenant + "/oauth2/v2.0"
	return &MicrosoftAdapter{
		clientID:     strings.TrimSpace(os.Getenv("MICROSOFT_CLIENT_ID")),
		clientSecret: strings.TrimSpace(os.Getenv("MICROSOFT_CLIENT_SECRET")),
		tenant:       tenant,
		authURL:      base + "/authorize",
		tokenURL:     base + "/token",
		userInfoURL:  "https://graph.microsoft.com/v1.0/me",
	}
}

func (m *MicrosoftAdapter) ID() string          { return ProviderMicrosoft }
func (m *MicrosoftAdapter) Label() string       { return "Microsoft" }
func (m *MicrosoftAdapter) SupportsEmail() bool { return true }
func (m *MicrosoftAdapter) IsConfigured() bool  { return m.clientID != "" && m.clientSecret != "" }
func (m *MicrosoftAdapter) AvailableCapabilities() []string {
	return []string{CapSignIn, CapEmailSend, CapCalendarSync}
}

func (m *MicrosoftAdapter) ScopesFor(capabilities []string) []string {
	scopes := []string{"openid", "profile", "email", "offline_access", "User.Read"}
	for _, capName := range capabilities {
		switch capName {
		case CapEmailSend:
			scopes = append(scopes, "Mail.Send")
		case CapCalendarSync:
			scopes = append(scopes, "Calendars.ReadWrite")
		}
	}
	return dedupeStrings(scopes)
}

func (m *MicrosoftAdapter) AuthURL(state, nonce, codeChallenge, redirectURI string, scopes []string) (string, error) {
	if !m.IsConfigured() {
		return "", errors.New("microsoft OAuth is not configured")
	}
	if len(scopes) == 0 {
		scopes = m.ScopesFor(nil)
	}
	q := url.Values{
		"client_id":             {m.clientID},
		"redirect_uri":          {redirectURI},
		"response_type":         {"code"},
		"response_mode":         {"query"},
		"scope":                 {strings.Join(scopes, " ")},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {codeChallenge},
		"code_challenge_method": {"S256"},
	}
	return m.authURL + "?" + q.Encode(), nil
}

func (m *MicrosoftAdapter) ExchangeCode(ctx context.Context, code, codeVerifier, redirectURI string, _ map[string]string) (TokenBundle, ProviderProfile, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {m.clientID},
		"client_secret": {m.clientSecret},
		"redirect_uri":  {redirectURI},
		"code_verifier": {codeVerifier},
	}
	var tokResp standardTokenResponse
	if err := postFormJSON(ctx, m.tokenURL, form, "", "", &tokResp); err != nil {
		return TokenBundle{}, ProviderProfile{}, err
	}

	var me struct {
		ID                string `json:"id"`
		DisplayName       string `json:"displayName"`
		GivenName         string `json:"givenName"`
		Surname           string `json:"surname"`
		Mail              string `json:"mail"`
		UserPrincipalName string `json:"userPrincipalName"`
	}
	if err := getJSONWithBearer(ctx, m.userInfoURL, tokResp.AccessToken, &me); err != nil {
		return TokenBundle{}, ProviderProfile{}, err
	}
	if me.ID == "" {
		return TokenBundle{}, ProviderProfile{}, errors.New("microsoft profile missing id")
	}

	email := strings.ToLower(strings.TrimSpace(me.Mail))
	if email == "" && strings.Contains(me.UserPrincipalName, "@") && !strings.Contains(me.UserPrincipalName, "#EXT#") {
		email = strings.ToLower(strings.TrimSpace(me.UserPrincipalName))
	}

	bundle := TokenBundle{
		AccessToken:  tokResp.AccessToken,
		RefreshToken: tokResp.RefreshToken,
		IDToken:      tokResp.IDToken,
		TokenType:    tokResp.TokenType,
		Scope:        tokResp.Scope,
		ExpiresAt:    expiresInPtr(tokResp.ExpiresIn),
	}
	profile := ProviderProfile{
		ProviderUserID: me.ID,
		Email:          email,
		EmailVerified:  email != "",
		FirstName:      me.GivenName,
		LastName:       me.Surname,
		DisplayName:    me.DisplayName,
	}
	return bundle, profile, nil
}

func (m *MicrosoftAdapter) RefreshAccessToken(ctx context.Context, refreshToken string) (TokenBundle, error) {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {m.clientID},
		"client_secret": {m.clientSecret},
	}
	var tokResp standardTokenResponse
	if err := postFormJSON(ctx, m.tokenURL, form, "", "", &tokResp); err != nil {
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

func (m *MicrosoftAdapter) RevokeToken(_ context.Context, _ string) error {
	return nil
}
