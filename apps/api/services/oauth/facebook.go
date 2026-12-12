package oauth

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
)

type FacebookAdapter struct {
	clientID     string
	clientSecret string
	authURL      string
	tokenURL     string
	userInfoURL  string
}

func NewFacebookAdapter() *FacebookAdapter {
	return &FacebookAdapter{
		clientID:     strings.TrimSpace(os.Getenv("FACEBOOK_CLIENT_ID")),
		clientSecret: strings.TrimSpace(os.Getenv("FACEBOOK_CLIENT_SECRET")),
		authURL:      "https://www.facebook.com/v21.0/dialog/oauth",
		tokenURL:     "https://graph.facebook.com/v21.0/oauth/access_token",
		userInfoURL:  "https://graph.facebook.com/v21.0/me?fields=id,name,first_name,last_name,email,picture.type(large)",
	}
}

func (f *FacebookAdapter) ID() string          { return ProviderFacebook }
func (f *FacebookAdapter) Label() string       { return "Facebook" }
func (f *FacebookAdapter) SupportsEmail() bool { return true }
func (f *FacebookAdapter) IsConfigured() bool  { return f.clientID != "" && f.clientSecret != "" }
func (f *FacebookAdapter) AvailableCapabilities() []string {
	return []string{CapSignIn, CapSocialPost}
}

func (f *FacebookAdapter) ScopesFor(capabilities []string) []string {
	scopes := []string{"public_profile", "email"}
	for _, capName := range capabilities {
		if capName == CapSocialPost {
			scopes = append(scopes, "pages_manage_posts")
		}
	}
	return dedupeStrings(scopes)
}

func (f *FacebookAdapter) AuthURL(state, _ string, _ string, redirectURI string, scopes []string) (string, error) {
	if !f.IsConfigured() {
		return "", errors.New("facebook OAuth is not configured")
	}
	if len(scopes) == 0 {
		scopes = f.ScopesFor(nil)
	}
	q := url.Values{
		"client_id":     {f.clientID},
		"redirect_uri":  {redirectURI},
		"response_type": {"code"},
		"scope":         {strings.Join(scopes, ",")},
		"state":         {state},
	}
	return f.authURL + "?" + q.Encode(), nil
}

func (f *FacebookAdapter) ExchangeCode(ctx context.Context, code, _ string, redirectURI string, _ map[string]string) (TokenBundle, ProviderProfile, error) {
	form := url.Values{
		"client_id":     {f.clientID},
		"client_secret": {f.clientSecret},
		"redirect_uri":  {redirectURI},
		"code":          {code},
	}
	var tokResp standardTokenResponse
	if err := postFormJSON(ctx, f.tokenURL, form, "", "", &tokResp); err != nil {
		return TokenBundle{}, ProviderProfile{}, err
	}

	var me struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Email     string `json:"email"`
		Picture   struct {
			Data struct {
				URL string `json:"url"`
			} `json:"data"`
		} `json:"picture"`
	}
	if err := getJSONWithBearer(ctx, f.userInfoURL, tokResp.AccessToken, &me); err != nil {
		return TokenBundle{}, ProviderProfile{}, err
	}
	if me.ID == "" {
		return TokenBundle{}, ProviderProfile{}, errors.New("facebook profile missing id")
	}

	email := strings.ToLower(strings.TrimSpace(me.Email))
	bundle := TokenBundle{
		AccessToken:  tokResp.AccessToken,
		RefreshToken: tokResp.RefreshToken,
		TokenType:    tokResp.TokenType,
		Scope:        tokResp.Scope,
		ExpiresAt:    expiresInPtr(tokResp.ExpiresIn),
	}
	profile := ProviderProfile{
		ProviderUserID: me.ID,
		Email:          email,
		// Facebook only exposes verified emails via /me?fields=email.
		EmailVerified: email != "",
		FirstName:     me.FirstName,
		LastName:      me.LastName,
		DisplayName:   me.Name,
		AvatarURL:     me.Picture.Data.URL,
	}
	return bundle, profile, nil
}

func (f *FacebookAdapter) RefreshAccessToken(_ context.Context, _ string) (TokenBundle, error) {
	return TokenBundle{}, errors.New("facebook does not use standard OAuth refresh tokens")
}

func (f *FacebookAdapter) RevokeToken(_ context.Context, _ string) error {
	return nil
}
