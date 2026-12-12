package oauth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/models"
	"gorm.io/gorm"
)

var orderedProviderIDs = []string{
	ProviderFacebook,
	ProviderX,
	ProviderMicrosoft,
	ProviderApple,
	ProviderGoogle,
}

// Registry holds all configured third-party OAuth/OIDC provider adapters.
type Registry struct {
	adapters map[string]Adapter
}

// NewDefaultRegistry initializes the registry from environment variables.
func NewDefaultRegistry() *Registry {
	r := &Registry{adapters: make(map[string]Adapter)}
	r.Register(NewGoogleAdapter())
	r.Register(NewFacebookAdapter())
	r.Register(NewAppleAdapter())
	r.Register(NewMicrosoftAdapter())
	r.Register(NewXAdapter())
	return r
}

// Register adds or replaces an adapter (useful in tests and future providers).
func (r *Registry) Register(a Adapter) {
	r.adapters[a.ID()] = a
}

// Get returns the adapter for the given provider ID.
func (r *Registry) Get(provider string) (Adapter, bool) {
	a, ok := r.adapters[strings.ToLower(strings.TrimSpace(provider))]
	return a, ok
}

// ListInfo returns provider metadata in canonical UI display order.
func (r *Registry) ListInfo() []ProviderInfo {
	out := make([]ProviderInfo, 0, len(r.adapters))
	seen := make(map[string]struct{}, len(r.adapters))
	for _, id := range orderedProviderIDs {
		if a, ok := r.adapters[id]; ok {
			seen[id] = struct{}{}
			out = append(out, ProviderInfo{
				ID:                    a.ID(),
				Label:                 a.Label(),
				Enabled:               a.IsConfigured(),
				SupportsEmail:         a.SupportsEmail(),
				AvailableCapabilities: a.AvailableCapabilities(),
			})
		}
	}
	for id, a := range r.adapters {
		if _, ok := seen[id]; ok {
			continue
		}
		out = append(out, ProviderInfo{
			ID:                    a.ID(),
			Label:                 a.Label(),
			Enabled:               a.IsConfigured(),
			SupportsEmail:         a.SupportsEmail(),
			AvailableCapabilities: a.AvailableCapabilities(),
		})
	}
	return out
}

// GetValidAccessToken decrypts and returns a fresh OAuth access token for a
// connected account, automatically refreshing and re-encrypting if expiring soon.
// Future integration services (email, social sharing, calendar) call this helper.
func (r *Registry) GetValidAccessToken(ctx context.Context, db *gorm.DB, connectionID string) (string, error) {
	var conn models.ConnectedAccount
	if err := db.First(&conn, "id = ?", connectionID).Error; err != nil {
		return "", err
	}
	if conn.Status == "revoked" {
		return "", errors.New("connection has been revoked")
	}

	accessToken, err := auth.DecryptToken(conn.AccessTokenEnc)
	if err != nil {
		return "", fmt.Errorf("decrypt access token: %w", err)
	}
	if conn.TokenExpiresAt == nil || time.Until(*conn.TokenExpiresAt) > 2*time.Minute {
		return accessToken, nil
	}

	adapter, ok := r.Get(conn.Provider)
	if !ok {
		return "", fmt.Errorf("unknown provider %q", conn.Provider)
	}
	refreshToken, err := auth.DecryptToken(conn.RefreshTokenEnc)
	if err != nil || refreshToken == "" {
		db.Model(&conn).Update("status", "needs_reauth")
		return "", errors.New("connection token expired and cannot be refreshed")
	}

	refreshed, err := adapter.RefreshAccessToken(ctx, refreshToken)
	if err != nil {
		db.Model(&conn).Update("status", "needs_reauth")
		return "", fmt.Errorf("refresh provider token: %w", err)
	}

	encAccess, err := auth.EncryptToken(refreshed.AccessToken)
	if err != nil {
		return "", err
	}
	updates := map[string]interface{}{
		"access_token_enc": encAccess,
		"token_expires_at": refreshed.ExpiresAt,
		"status":           "active",
		"updated_at":       time.Now(),
	}
	if refreshed.RefreshToken != "" {
		if encRefresh, err := auth.EncryptToken(refreshed.RefreshToken); err == nil {
			updates["refresh_token_enc"] = encRefresh
		}
	}
	if refreshed.Scope != "" {
		updates["scopes"] = refreshed.Scope
	}
	if err := db.Model(&conn).Updates(updates).Error; err != nil {
		return "", err
	}
	return refreshed.AccessToken, nil
}
