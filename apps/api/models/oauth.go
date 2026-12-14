package models

import (
	"strings"
	"time"
)

// ConnectedAccount represents a linked third-party identity/service account
// (Google, Facebook, Apple, X, etc.). OAuth tokens are stored
// encrypted at rest and never serialized in API responses.
type ConnectedAccount struct {
	ID              string     `gorm:"primaryKey;type:varchar(255)" json:"id"`
	UserID          string     `gorm:"type:varchar(255);index" json:"user_id"`
	Provider        string     `gorm:"type:varchar(50);uniqueIndex:idx_provider_subject" json:"provider"`
	ProviderUserID  string     `gorm:"type:varchar(255);uniqueIndex:idx_provider_subject" json:"provider_user_id"`
	Email           string     `gorm:"type:varchar(255)" json:"email"`
	EmailVerified   bool       `gorm:"default:false" json:"email_verified"`
	Phone           string     `gorm:"type:varchar(255)" json:"phone"`
	DisplayName     string     `gorm:"type:varchar(255)" json:"display_name"`
	Username        string     `gorm:"type:varchar(255)" json:"username"`
	AvatarURL       string     `gorm:"type:text" json:"avatar_url"`
	CanLogin        bool       `gorm:"default:true" json:"can_login"`
	Scopes          string     `gorm:"type:text" json:"scopes"`
	Capabilities    string     `gorm:"type:text" json:"capabilities"`
	AccessTokenEnc  string     `gorm:"type:text" json:"-"`
	RefreshTokenEnc string     `gorm:"type:text" json:"-"`
	TokenExpiresAt  *time.Time `json:"token_expires_at,omitempty"`
	Status          string     `gorm:"type:varchar(32);default:'active'" json:"status"` // active | needs_reauth | revoked
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// ConnectedAccountSummary is the safe public representation returned to the UI.
type ConnectedAccountSummary struct {
	ID            string   `json:"id"`
	Provider      string   `json:"provider"`
	Email         string   `json:"email,omitempty"`
	EmailVerified bool     `json:"email_verified"`
	Phone         string   `json:"phone,omitempty"`
	DisplayName   string   `json:"display_name,omitempty"`
	Username      string   `json:"username,omitempty"`
	AvatarURL     string   `json:"avatar_url,omitempty"`
	CanLogin      bool     `json:"can_login"`
	Scopes        []string `json:"scopes"`
	Capabilities  []string `json:"capabilities"`
	Status        string   `json:"status"`
	CreatedAt     string   `json:"created_at"`
}

// ToSummary converts a ConnectedAccount into its safe API representation.
func (ca ConnectedAccount) ToSummary() ConnectedAccountSummary {
	return ConnectedAccountSummary{
		ID:            ca.ID,
		Provider:      ca.Provider,
		Email:         ca.Email,
		EmailVerified: ca.EmailVerified,
		Phone:         ca.Phone,
		DisplayName:   ca.DisplayName,
		Username:      ca.Username,
		AvatarURL:     ca.AvatarURL,
		CanLogin:      ca.CanLogin,
		Scopes:        splitNonEmpty(ca.Scopes, " "),
		Capabilities:  splitNonEmpty(ca.Capabilities, ","),
		Status:        ca.Status,
		CreatedAt:     ca.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func splitNonEmpty(raw, sep string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.Split(raw, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// OAuthState is a short-lived CSRF/PKCE state record for an in-flight OAuth redirect.
type OAuthState struct {
	State           string    `gorm:"primaryKey;type:varchar(128)" json:"state"`
	Provider        string    `gorm:"type:varchar(50)" json:"provider"`
	Mode            string    `gorm:"type:varchar(20)" json:"mode"` // login | link | upgrade
	UserID          string    `gorm:"type:varchar(255)" json:"user_id"`
	CodeVerifier    string    `gorm:"type:varchar(255)" json:"-"`
	Nonce           string    `gorm:"type:varchar(255)" json:"-"`
	RequestedScopes string    `gorm:"type:text" json:"requested_scopes"`
	Capabilities    string    `gorm:"type:text" json:"capabilities"`
	RedirectTo      string    `gorm:"type:varchar(512)" json:"redirect_to"`
	ExpiresAt       time.Time `json:"expires_at"`
	Consumed        bool      `gorm:"default:false" json:"consumed"`
	CreatedAt       time.Time `json:"created_at"`
}

// OAuthExchangeCode is a 60-second single-use handoff code issued after an OAuth
// callback so JWT/refresh tokens are never placed in URL query strings.
type OAuthExchangeCode struct {
	Code                   string    `gorm:"primaryKey;type:varchar(128)" json:"code"`
	UserID                 string    `gorm:"type:varchar(255)" json:"user_id"`
	Provider               string    `gorm:"type:varchar(50)" json:"provider"`
	Mode                   string    `gorm:"type:varchar(20)" json:"mode"`
	ConnectionID           string    `gorm:"type:varchar(255)" json:"connection_id"`
	SuggestedEmail         string    `gorm:"type:varchar(255)" json:"suggested_email"`
	SuggestedEmailVerified bool      `gorm:"default:false" json:"suggested_email_verified"`
	SuggestedPhone         string    `gorm:"type:varchar(255)" json:"suggested_phone"`
	IsNewUser              bool      `gorm:"default:false" json:"is_new_user"`
	ExpiresAt              time.Time `json:"expires_at"`
	Consumed               bool      `gorm:"default:false" json:"consumed"`
	CreatedAt              time.Time `json:"created_at"`
}

// OAuthPendingSignup holds an unlinked OAuth login profile for 10 minutes
// until the user explicitly chooses to create a new Limitless Hoops account
// or sign in to an existing account to link it.
type OAuthPendingSignup struct {
	Token                string     `gorm:"primaryKey;type:varchar(128)" json:"token"`
	Provider             string     `gorm:"type:varchar(50)" json:"provider"`
	ProviderUserID       string     `gorm:"type:varchar(255)" json:"provider_user_id"`
	Email                string     `gorm:"type:varchar(255)" json:"email"`
	EmailVerified        bool       `gorm:"default:false" json:"email_verified"`
	Phone                string     `gorm:"type:varchar(255)" json:"phone"`
	FirstName            string     `gorm:"type:varchar(255)" json:"first_name"`
	LastName             string     `gorm:"type:varchar(255)" json:"last_name"`
	DisplayName          string     `gorm:"type:varchar(255)" json:"display_name"`
	Username             string     `gorm:"type:varchar(255)" json:"username"`
	AvatarURL            string     `gorm:"type:text" json:"avatar_url"`
	Scopes               string     `gorm:"type:text" json:"scopes"`
	Capabilities         string     `gorm:"type:text" json:"capabilities"`
	AccessTokenEnc       string     `gorm:"type:text" json:"-"`
	RefreshTokenEnc      string     `gorm:"type:text" json:"-"`
	TokenExpiresAt       *time.Time `json:"token_expires_at,omitempty"`
	MatchedSecondaryHint bool       `gorm:"default:false" json:"matched_secondary_hint"`
	ExpiresAt            time.Time  `json:"expires_at"`
	Consumed             bool       `gorm:"default:false" json:"consumed"`
	CreatedAt            time.Time  `json:"created_at"`
}
