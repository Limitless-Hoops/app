package oauth

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
)

type XAdapter struct {
	clientID     string
	clientSecret string
	authURL      string
	tokenURL     string
	userInfoURL  string
	revokeURL    string
}

func NewXAdapter() *XAdapter {
	return &XAdapter{
		clientID:     strings.TrimSpace(os.Getenv("X_CLIENT_ID")),
		clientSecret: strings.TrimSpace(os.Getenv("X_CLIENT_SECRET")),
		authURL:      "https://x.com/i/oauth2/authorize",
		tokenURL:     "https://api.x.com/2/oauth2/token",
		userInfoURL:  "https://api.x.com/2/users/me?user.fields=profile_image_url,username,name",
		revokeURL:    "https://api.x.com/2/oauth2/revoke",
	}
}

func (x *XAdapter) ID() string          { return ProviderX }
func (x *XAdapter) Label() string       { return "X" }
func (x *XAdapter) SupportsEmail() bool { return false }
func (x *XAdapter) IsConfigured() bool  { return x.clientID != "" }
func (x *XAdapter) AvailableCapabilities() []string {
	return []string{CapSignIn, CapSocialPost}
}

func (x *XAdapter) ScopesFor(capabilities []string) []string {
	scopes := []string{"users.read", "tweet.read", "offline.access"}
	for _, capName := range capabilities {
		if capName == CapSocialPost {
			scopes = append(scopes, "tweet.write")
		}
	}
	return dedupeStrings(scopes)
}

func (x *XAdapter) AuthURL(state, _ string, codeChallenge, redirectURI string, scopes []string) (string, error) {
	if !x.IsConfigured() {
		return "", errors.New("X OAuth is not configured")
	}
	if len(scopes) == 0 {
		scopes = x.ScopesFor(nil)
	}
	q := url.Values{
		"client_id":             {x.clientID},
		"redirect_uri":          {redirectURI},
		"response_type":         {"code"},
		"scope":                 {strings.Join(scopes, " ")},
		"state":                 {state},
		"code_challenge":        {codeChallenge},
		"code_challenge_method": {"S256"},
	}
	return x.authURL + "?" + q.Encode(), nil
}

func (x *XAdapter) ExchangeCode(ctx context.Context, code, codeVerifier, redirectURI string, _ map[string]string) (TokenBundle, ProviderProfile, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {codeVerifier},
	}
	basicUser, basicPass := "", ""
	if x.clientSecret != "" {
		basicUser, basicPass = x.clientID, x.clientSecret
	} else {
		form.Set("client_id", x.clientID)
	}

	var tokResp standardTokenResponse
	if err := postFormJSON(ctx, x.tokenURL, form, basicUser, basicPass, &tokResp); err != nil {
		return TokenBundle{}, ProviderProfile{}, err
	}

	var me struct {
		Data struct {
			ID              string `json:"id"`
			Name            string `json:"name"`
			Username        string `json:"username"`
			ProfileImageURL string `json:"profile_image_url"`
		} `json:"data"`
	}
	if err := getJSONWithBearer(ctx, x.userInfoURL, tokResp.AccessToken, &me); err != nil {
		return TokenBundle{}, ProviderProfile{}, err
	}
	if me.Data.ID == "" {
		return TokenBundle{}, ProviderProfile{}, errors.New("X profile missing id")
	}

	first, last := splitDisplayName(me.Data.Name)
	bundle := TokenBundle{
		AccessToken:  tokResp.AccessToken,
		RefreshToken: tokResp.RefreshToken,
		TokenType:    tokResp.TokenType,
		Scope:        tokResp.Scope,
		ExpiresAt:    expiresInPtr(tokResp.ExpiresIn),
	}
	profile := ProviderProfile{
		ProviderUserID: me.Data.ID,
		FirstName:      first,
		LastName:       last,
		DisplayName:    me.Data.Name,
		Username:       me.Data.Username,
		AvatarURL:      me.Data.ProfileImageURL,
	}
	return bundle, profile, nil
}

func (x *XAdapter) RefreshAccessToken(ctx context.Context, refreshToken string) (TokenBundle, error) {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	}
	basicUser, basicPass := "", ""
	if x.clientSecret != "" {
		basicUser, basicPass = x.clientID, x.clientSecret
	} else {
		form.Set("client_id", x.clientID)
	}
	var tokResp standardTokenResponse
	if err := postFormJSON(ctx, x.tokenURL, form, basicUser, basicPass, &tokResp); err != nil {
		return TokenBundle{}, err
	}
	return TokenBundle{
		AccessToken:  tokResp.AccessToken,
		RefreshToken: tokResp.RefreshToken,
		TokenType:    tokResp.TokenType,
		Scope:        tokResp.Scope,
		ExpiresAt:    expiresInPtr(tokResp.ExpiresIn),
	}, nil
}

func (x *XAdapter) RevokeToken(ctx context.Context, token string) error {
	if token == "" || x.revokeURL == "" {
		return nil
	}
	form := url.Values{"token": {token}}
	basicUser, basicPass := "", ""
	if x.clientSecret != "" {
		basicUser, basicPass = x.clientID, x.clientSecret
	} else {
		form.Set("client_id", x.clientID)
	}
	var ignored map[string]interface{}
	_ = postFormJSON(ctx, x.revokeURL, form, basicUser, basicPass, &ignored)
	return nil
}
