package oauth

import (
	"context"
	"time"
)

const (
	ProviderGoogle    = "google"
	ProviderFacebook  = "facebook"
	ProviderApple     = "apple"
	ProviderMicrosoft = "microsoft"
	ProviderX         = "x"
)

const (
	CapSignIn       = "sign_in"
	CapEmailSend    = "email_send"
	CapSocialPost   = "social_post"
	CapCalendarSync = "calendar_sync"
)

// ProviderInfo describes a third-party provider and whether it is configured
// with credentials in the running environment.
type ProviderInfo struct {
	ID                    string   `json:"id"`
	Label                 string   `json:"label"`
	Enabled               bool     `json:"enabled"`
	SupportsEmail         bool     `json:"supports_email"`
	AvailableCapabilities []string `json:"available_capabilities"`
}

// ProviderProfile is the normalized identity returned by an OAuth/OIDC provider.
type ProviderProfile struct {
	ProviderUserID string
	Email          string
	EmailVerified  bool
	Phone          string
	FirstName      string
	LastName       string
	DisplayName    string
	Username       string
	AvatarURL      string
}

// TokenBundle holds the raw OAuth tokens returned by a token exchange or refresh.
type TokenBundle struct {
	AccessToken  string
	RefreshToken string
	IDToken      string
	TokenType    string
	Scope        string
	ExpiresAt    *time.Time
}

// Adapter defines the contract every third-party OAuth/OIDC provider implements.
type Adapter interface {
	ID() string
	Label() string
	IsConfigured() bool
	SupportsEmail() bool
	AvailableCapabilities() []string
	ScopesFor(capabilities []string) []string
	AuthURL(state, nonce, codeChallenge, redirectURI string, scopes []string) (string, error)
	ExchangeCode(ctx context.Context, code, codeVerifier, redirectURI string, extra map[string]string) (TokenBundle, ProviderProfile, error)
	RefreshAccessToken(ctx context.Context, refreshToken string) (TokenBundle, error)
	RevokeToken(ctx context.Context, token string) error
}
