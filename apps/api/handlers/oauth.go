package handlers

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
	"github.com/limitless-hoops/api/services/oauth"
	"gorm.io/gorm"
)

const (
	oauthStateTTL    = 10 * time.Minute
	oauthExchangeTTL = 60 * time.Second
	oauthPendingTTL  = 10 * time.Minute
)

var oauthRegistry = oauth.NewDefaultRegistry()

func frontendBaseURL() string {
	raw := strings.TrimSpace(os.Getenv("FRONTEND_URL"))
	if raw == "" {
		return "http://localhost:5173"
	}
	return strings.TrimRight(raw, "/")
}

func apiPublicBaseURL(c *fiber.Ctx) string {
	raw := strings.TrimSpace(os.Getenv("API_PUBLIC_URL"))
	if raw != "" {
		return strings.TrimRight(raw, "/")
	}
	if c != nil && c.BaseURL() != "" {
		return strings.TrimRight(c.BaseURL(), "/")
	}
	return "http://localhost:3000"
}

func oauthCallbackURI(c *fiber.Ctx, provider string) string {
	return apiPublicBaseURL(c) + "/api/auth/oauth/" + provider + "/callback"
}

func safeRelativeRedirect(raw, fallback string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "//") {
		return fallback
	}
	return trimmed
}

func redirectWithOAuthError(c *fiber.Ctx, path, errMsg string) error {
	target := frontendBaseURL() + path + "?error=" + url.QueryEscape(errMsg)
	return c.Redirect(target, fiber.StatusFound)
}

// GetOAuthProviders handles GET /api/auth/oauth/providers (public).
// Returns the ordered list of third-party providers and whether each is
// configured with credentials in the running environment.
func GetOAuthProviders(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{"providers": oauthRegistry.ListInfo()})
}

// StartOAuthLogin handles GET /api/auth/oauth/:provider/start (public).
// Initiates passwordless OAuth/OIDC sign-in with minimal identity scopes.
func StartOAuthLogin(c *fiber.Ctx) error {
	provider := strings.ToLower(strings.TrimSpace(c.Params("provider")))
	adapter, ok := oauthRegistry.Get(provider)
	if !ok {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Unsupported provider"})
	}
	if !adapter.IsConfigured() {
		return redirectWithOAuthError(c, "/login", fmt.Sprintf("%s login is not configured on this server yet.", adapter.Label()))
	}

	redirectTo := safeRelativeRedirect(c.Query("redirect_to"), "/dashboard")
	authURL, err := createOAuthStartURL(c, adapter, "login", "", []string{oauth.CapSignIn}, redirectTo)
	if err != nil {
		return redirectWithOAuthError(c, "/login", "Could not start "+adapter.Label()+" sign-in.")
	}
	return c.Redirect(authURL, fiber.StatusFound)
}

// StartProviderConnection handles POST /api/users/me/connections/:provider/start (protected).
// Starts an OAuth flow to connect a new third-party account (or upgrade scopes
// on an existing one) for the currently authenticated user.
func StartProviderConnection(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	provider := strings.ToLower(strings.TrimSpace(c.Params("provider")))
	adapter, ok := oauthRegistry.Get(provider)
	if !ok {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Unsupported provider"})
	}
	if !adapter.IsConfigured() {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": fmt.Sprintf("%s connection is not configured on this server yet.", adapter.Label()),
		})
	}

	var req struct {
		Capabilities []string `json:"capabilities"`
		RedirectTo   string   `json:"redirect_to"`
	}
	_ = c.BodyParser(&req)

	caps := req.Capabilities
	if len(caps) == 0 {
		caps = []string{oauth.CapSignIn}
	}
	mode := "link"
	var existing models.ConnectedAccount
	if err := database.DB.Where("user_id = ? AND provider = ? AND status != ?", userID, provider, "revoked").First(&existing).Error; err == nil {
		mode = "upgrade"
	}

	redirectTo := safeRelativeRedirect(req.RedirectTo, "/account")
	authURL, err := createOAuthStartURL(c, adapter, mode, userID, caps, redirectTo)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to start provider connection"})
	}
	return c.JSON(fiber.Map{"auth_url": authURL})
}

func createOAuthStartURL(c *fiber.Ctx, adapter oauth.Adapter, mode, userID string, capabilities []string, redirectTo string) (string, error) {
	stateToken, err := oauth.RandomURLToken(32)
	if err != nil {
		return "", err
	}
	nonce, err := oauth.RandomURLToken(24)
	if err != nil {
		return "", err
	}
	verifier, err := oauth.RandomURLToken(32)
	if err != nil {
		return "", err
	}

	scopes := adapter.ScopesFor(capabilities)
	st := models.OAuthState{
		State:           stateToken,
		Provider:        adapter.ID(),
		Mode:            mode,
		UserID:          userID,
		CodeVerifier:    verifier,
		Nonce:           nonce,
		RequestedScopes: strings.Join(scopes, " "),
		Capabilities:    strings.Join(capabilities, ","),
		RedirectTo:      redirectTo,
		ExpiresAt:       time.Now().Add(oauthStateTTL),
		CreatedAt:       time.Now(),
	}
	if err := database.DB.Create(&st).Error; err != nil {
		return "", err
	}

	return adapter.AuthURL(stateToken, nonce, oauth.PKCEChallenge(verifier), oauthCallbackURI(c, adapter.ID()), scopes)
}

// OAuthCallback handles GET and POST /api/auth/oauth/:provider/callback.
// Apple uses POST (response_mode=form_post); all other providers use GET query params.
func OAuthCallback(c *fiber.Ctx) error {
	provider := strings.ToLower(strings.TrimSpace(c.Params("provider")))
	adapter, ok := oauthRegistry.Get(provider)
	if !ok {
		return redirectWithOAuthError(c, "/login", "Unsupported login provider.")
	}

	param := func(name string) string {
		if v := strings.TrimSpace(c.FormValue(name)); v != "" {
			return v
		}
		return strings.TrimSpace(c.Query(name))
	}

	errPath := "/login"
	if errParam := param("error"); errParam != "" {
		desc := param("error_description")
		if desc == "" {
			desc = errParam
		}
		return redirectWithOAuthError(c, errPath, fmt.Sprintf("%s authorization was cancelled or failed: %s", adapter.Label(), desc))
	}

	stateStr := param("state")
	code := param("code")
	if stateStr == "" || code == "" {
		return redirectWithOAuthError(c, errPath, "Missing authorization state or code.")
	}

	var st models.OAuthState
	if err := database.DB.Where("state = ? AND provider = ? AND consumed = ?", stateStr, provider, false).First(&st).Error; err != nil {
		return redirectWithOAuthError(c, errPath, "Login session expired. Please try again.")
	}
	if st.Mode == "link" || st.Mode == "upgrade" {
		errPath = safeRelativeRedirect(st.RedirectTo, "/account")
	}
	if time.Now().After(st.ExpiresAt) {
		database.DB.Model(&st).UpdateColumn("consumed", true)
		return redirectWithOAuthError(c, errPath, "Login session expired. Please try again.")
	}

	// Consume state atomically before exchanging the code.
	res := database.DB.Model(&models.OAuthState{}).
		Where("state = ? AND consumed = ?", stateStr, false).
		Update("consumed", true)
	if res.Error != nil || res.RowsAffected == 0 {
		return redirectWithOAuthError(c, errPath, "Login state already used. Please try again.")
	}

	extra := map[string]string{}
	if appleUser := strings.TrimSpace(c.FormValue("user")); appleUser != "" {
		extra["apple_user"] = appleUser
	}

	bundle, profile, err := adapter.ExchangeCode(c.UserContext(), code, st.CodeVerifier, oauthCallbackURI(c, provider), extra)
	if err != nil {
		return redirectWithOAuthError(c, errPath, fmt.Sprintf("Could not complete %s authorization: %v", adapter.Label(), err))
	}

	if st.Mode == "link" || st.Mode == "upgrade" {
		return finishOAuthLink(c, st, adapter, bundle, profile)
	}
	return finishOAuthLogin(c, st, adapter, bundle, profile)
}

func finishOAuthLogin(c *fiber.Ctx, st models.OAuthState, adapter oauth.Adapter, bundle oauth.TokenBundle, profile oauth.ProviderProfile) error {
	user, conn, pendingToken, err := resolveOAuthLogin(adapter.ID(), st, bundle, profile)
	if err != nil {
		return redirectWithOAuthError(c, "/login", err.Error())
	}

	if pendingToken != "" {
		target := fmt.Sprintf("%s/auth/callback?pending=%s", frontendBaseURL(), url.QueryEscape(pendingToken))
		return c.Redirect(target, fiber.StatusFound)
	}

	exchangeCode, err := oauth.RandomURLToken(32)
	if err != nil {
		return redirectWithOAuthError(c, "/login", "Could not create login handoff code.")
	}
	rec := models.OAuthExchangeCode{
		Code:         exchangeCode,
		UserID:       user.ID,
		Provider:     adapter.ID(),
		Mode:         "login",
		ConnectionID: conn.ID,
		IsNewUser:    false,
		ExpiresAt:    time.Now().Add(oauthExchangeTTL),
		CreatedAt:    time.Now(),
	}
	if err := database.DB.Create(&rec).Error; err != nil {
		return redirectWithOAuthError(c, "/login", "Could not complete login.")
	}

	target := fmt.Sprintf("%s/auth/callback?code=%s", frontendBaseURL(), url.QueryEscape(exchangeCode))
	return c.Redirect(target, fiber.StatusFound)
}

func finishOAuthLink(c *fiber.Ctx, st models.OAuthState, adapter oauth.Adapter, bundle oauth.TokenBundle, profile oauth.ProviderProfile) error {
	redirectBase := safeRelativeRedirect(st.RedirectTo, "/account")
	if st.UserID == "" {
		return redirectWithOAuthError(c, redirectBase, "Missing account context for linking.")
	}

	conn, suggestedEmail, suggestedEmailVerified, suggestedPhone, err := linkOAuthAccountToUser(st.UserID, adapter.ID(), st, bundle, profile)
	if err != nil {
		return redirectWithOAuthError(c, redirectBase, err.Error())
	}

	notifyOAuthProviderConnected(st.UserID, adapter.ID())

	linkCode, err := oauth.RandomURLToken(32)
	if err != nil {
		return redirectWithOAuthError(c, redirectBase, "Connected account, but failed to create confirmation code.")
	}
	rec := models.OAuthExchangeCode{
		Code:                   linkCode,
		UserID:                 st.UserID,
		Provider:               adapter.ID(),
		Mode:                   st.Mode,
		ConnectionID:           conn.ID,
		SuggestedEmail:         suggestedEmail,
		SuggestedEmailVerified: suggestedEmailVerified,
		SuggestedPhone:         suggestedPhone,
		ExpiresAt:              time.Now().Add(5 * time.Minute),
		CreatedAt:              time.Now(),
	}
	if err := database.DB.Create(&rec).Error; err != nil {
		return redirectWithOAuthError(c, redirectBase, "Connected account, but failed to persist link result.")
	}

	target := fmt.Sprintf("%s%s?tab=security&connected=%s&link_code=%s",
		frontendBaseURL(),
		redirectBase,
		url.QueryEscape(adapter.ID()),
		url.QueryEscape(linkCode),
	)
	return c.Redirect(target, fiber.StatusFound)
}

func notifyOAuthProviderConnected(userID, provider string) {
	label := oauthProviderLabel(provider)
	dispatchUserNotification(NotificationDispatchInput{
		UserID:      userID,
		Category:    "security",
		Priority:    "medium",
		Title:       fmt.Sprintf("%s account connected", label),
		Summary:     fmt.Sprintf("%s was linked as a sign-in method on your Limitless Hoops account.", label),
		ActionLabel: "Manage Connected Accounts",
		ActionHref:  "/account?tab=security&focus=linked-accounts",
	})
}

func oauthProviderLabel(provider string) string {
	switch provider {
	case "google":
		return "Google"
	case "facebook":
		return "Facebook"
	case "apple":
		return "Apple"
	case "x":
		return "X"
	default:
		return provider
	}
}

// resolveOAuthLogin resolves an existing OAuth login or verified primary-email
// match, or creates a short-lived OAuthPendingSignup token so unlinked social
// logins never silently create duplicate accounts.
func resolveOAuthLogin(provider string, st models.OAuthState, bundle oauth.TokenBundle, profile oauth.ProviderProfile) (models.User, models.ConnectedAccount, string, error) {
	var user models.User
	var conn models.ConnectedAccount
	var pendingToken string
	now := time.Now()

	encAccess, err := auth.EncryptToken(bundle.AccessToken)
	if err != nil {
		return user, conn, "", fmt.Errorf("failed to secure OAuth token")
	}
	encRefresh, err := auth.EncryptToken(bundle.RefreshToken)
	if err != nil {
		return user, conn, "", fmt.Errorf("failed to secure OAuth refresh token")
	}

	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		// 1. Existing connected account for this exact (provider, provider_user_id)
		if err := tx.Where("provider = ? AND provider_user_id = ? AND status != ?", provider, profile.ProviderUserID, "revoked").First(&conn).Error; err == nil {
			if err := tx.First(&user, "id = ?", conn.UserID).Error; err != nil {
				return err
			}
			// Backfill missing name on User if empty.
			userUpdates := map[string]interface{}{}
			if user.FirstName == "" && profile.FirstName != "" {
				userUpdates["first_name"] = profile.FirstName
			}
			if user.LastName == "" && profile.LastName != "" {
				userUpdates["last_name"] = profile.LastName
			}
			if len(userUpdates) > 0 {
				userUpdates["updated_at"] = now
				if err := tx.Model(&user).Updates(userUpdates).Error; err != nil {
					return err
				}
			}
			return updateConnectedAccountTokens(tx, &conn, st, bundle, profile, encAccess, encRefresh, now)
		}

		// 2. Auto-link ONLY if the provider verified the email AND it matches a
		// PRIMARY email on an existing Limitless Hoops account. Secondary emails
		// do not resolve login so there is never ambiguity about which account
		// owns a login email.
		normEmail := normalizeEmail(profile.Email)
		if normEmail != "" && profile.EmailVerified {
			var primaryEmail models.UserEmail
			if err := tx.Where("LOWER(email) = ? AND is_primary = ?", normEmail, true).First(&primaryEmail).Error; err == nil {
				if err := tx.First(&user, "id = ?", primaryEmail.UserID).Error; err != nil {
					return err
				}
				var revokedConn models.ConnectedAccount
				if err := tx.Where("provider = ? AND provider_user_id = ?", provider, profile.ProviderUserID).First(&revokedConn).Error; err == nil {
					revokedConn.UserID = user.ID
					if err := updateConnectedAccountTokens(tx, &revokedConn, st, bundle, profile, encAccess, encRefresh, now); err != nil {
						return err
					}
					conn = revokedConn
					return nil
				}
				conn = buildNewConnectedAccount(user.ID, provider, st, bundle, profile, encAccess, encRefresh, now)
				return tx.Create(&conn).Error
			}
		}

		// 3. Unlinked OAuth login: do not silently create a new account.
		// Check whether the verified email matches a secondary email on an
		// existing account so the UI can guide the user to sign in & link.
		matchedSecondaryHint := false
		if normEmail != "" && profile.EmailVerified {
			var secondaryEmail models.UserEmail
			if err := tx.Where("LOWER(email) = ?", normEmail).First(&secondaryEmail).Error; err == nil {
				matchedSecondaryHint = true
			}
		}

		tok, tokErr := oauth.RandomURLToken(32)
		if tokErr != nil {
			return fmt.Errorf("failed to create pending OAuth confirmation")
		}
		scopes := strings.TrimSpace(bundle.Scope)
		if scopes == "" {
			scopes = st.RequestedScopes
		}
		caps := st.Capabilities
		if caps == "" {
			caps = oauth.CapSignIn
		}
		pending := models.OAuthPendingSignup{
			Token:                tok,
			Provider:             provider,
			ProviderUserID:       profile.ProviderUserID,
			Email:                normEmail,
			EmailVerified:        profile.EmailVerified,
			Phone:                normalizePhone(profile.Phone),
			FirstName:            profile.FirstName,
			LastName:             profile.LastName,
			DisplayName:          profile.DisplayName,
			Username:             profile.Username,
			AvatarURL:            profile.AvatarURL,
			Scopes:               scopes,
			Capabilities:         caps,
			AccessTokenEnc:       encAccess,
			RefreshTokenEnc:      encRefresh,
			TokenExpiresAt:       bundle.ExpiresAt,
			MatchedSecondaryHint: matchedSecondaryHint,
			ExpiresAt:            now.Add(oauthPendingTTL),
			CreatedAt:            now,
		}
		if err := tx.Create(&pending).Error; err != nil {
			return err
		}
		pendingToken = tok
		return nil
	})

	if txErr != nil {
		return user, conn, "", txErr
	}
	return user, conn, pendingToken, nil
}

func createUserFromPendingSignup(tx *gorm.DB, pending models.OAuthPendingSignup, now time.Time) (models.User, models.ConnectedAccount, error) {
	var user models.User
	var conn models.ConnectedAccount

	// Guard against another account claiming this (provider, provider_user_id)
	// while the confirmation screen was open.
	var existing models.ConnectedAccount
	if err := tx.Where("provider = ? AND provider_user_id = ? AND status != ?", pending.Provider, pending.ProviderUserID, "revoked").First(&existing).Error; err == nil {
		return user, conn, fmt.Errorf("This %s account is already linked to a Limitless Hoops account.", oauthProviderLabel(pending.Provider))
	}

	user = models.User{
		ID:        uuid.New().String(),
		FirstName: pending.FirstName,
		LastName:  pending.LastName,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := tx.Create(&user).Error; err != nil {
		return user, conn, err
	}

	normEmail := normalizeEmail(pending.Email)
	if normEmail != "" {
		// Only mark primary if no other account already holds it as their primary email.
		var existingPrimary models.UserEmail
		if err := tx.Where("LOWER(email) = ? AND is_primary = ?", normEmail, true).First(&existingPrimary).Error; err != nil {
			ue := models.UserEmail{
				ID:             uuid.New().String(),
				UserID:         user.ID,
				Email:          normEmail,
				IsPrimary:      true,
				IsVerified:     pending.EmailVerified,
				SourceProvider: pending.Provider,
				CreatedAt:      now,
			}
			if err := tx.Create(&ue).Error; err != nil {
				return user, conn, err
			}
			for _, cat := range notifCategories {
				pref := models.NotificationPreference{
					ID:         uuid.New().String(),
					UserID:     user.ID,
					TargetType: "email",
					TargetID:   ue.ID,
					Category:   cat,
					Enabled:    true,
				}
				if err := tx.Create(&pref).Error; err != nil {
					return user, conn, err
				}
			}
		}
	}

	var revokedConn models.ConnectedAccount
	if err := tx.Where("provider = ? AND provider_user_id = ?", pending.Provider, pending.ProviderUserID).First(&revokedConn).Error; err == nil {
		revokedConn.UserID = user.ID
		revokedConn.Email = normEmail
		revokedConn.EmailVerified = pending.EmailVerified
		revokedConn.Phone = pending.Phone
		revokedConn.DisplayName = pending.DisplayName
		revokedConn.Username = pending.Username
		revokedConn.AvatarURL = pending.AvatarURL
		revokedConn.CanLogin = true
		revokedConn.Scopes = pending.Scopes
		revokedConn.Capabilities = pending.Capabilities
		revokedConn.AccessTokenEnc = pending.AccessTokenEnc
		if pending.RefreshTokenEnc != "" {
			revokedConn.RefreshTokenEnc = pending.RefreshTokenEnc
		}
		revokedConn.TokenExpiresAt = pending.TokenExpiresAt
		revokedConn.Status = "active"
		revokedConn.LastUsedAt = &now
		revokedConn.UpdatedAt = now
		if err := tx.Save(&revokedConn).Error; err != nil {
			return user, conn, err
		}
		return user, revokedConn, nil
	}

	conn = models.ConnectedAccount{
		ID:              uuid.New().String(),
		UserID:          user.ID,
		Provider:        pending.Provider,
		ProviderUserID:  pending.ProviderUserID,
		Email:           normEmail,
		EmailVerified:   pending.EmailVerified,
		Phone:           pending.Phone,
		DisplayName:     pending.DisplayName,
		Username:        pending.Username,
		AvatarURL:       pending.AvatarURL,
		CanLogin:        true,
		Scopes:          pending.Scopes,
		Capabilities:    pending.Capabilities,
		AccessTokenEnc:  pending.AccessTokenEnc,
		RefreshTokenEnc: pending.RefreshTokenEnc,
		TokenExpiresAt:  pending.TokenExpiresAt,
		Status:          "active",
		LastUsedAt:      &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := tx.Create(&conn).Error; err != nil {
		return user, conn, err
	}
	return user, conn, nil
}

func resolveOrCreateOAuthUser(provider string, st models.OAuthState, bundle oauth.TokenBundle, profile oauth.ProviderProfile) (models.User, models.ConnectedAccount, bool, error) {
	user, conn, pendingToken, err := resolveOAuthLogin(provider, st, bundle, profile)
	if err != nil || pendingToken == "" {
		return user, conn, false, err
	}

	now := time.Now()
	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		var pending models.OAuthPendingSignup
		if err := tx.Where("token = ? AND consumed = ?", pendingToken, false).First(&pending).Error; err != nil {
			return err
		}
		if err := tx.Model(&pending).UpdateColumn("consumed", true).Error; err != nil {
			return err
		}
		var createErr error
		user, conn, createErr = createUserFromPendingSignup(tx, pending, now)
		return createErr
	})
	if txErr != nil {
		return user, conn, false, txErr
	}
	return user, conn, true, nil
}

func linkOAuthAccountToUser(userID, provider string, st models.OAuthState, bundle oauth.TokenBundle, profile oauth.ProviderProfile) (models.ConnectedAccount, string, bool, string, error) {
	var conn models.ConnectedAccount
	var suggestedEmail string
	var suggestedEmailVerified bool
	var suggestedPhone string
	now := time.Now()

	encAccess, err := auth.EncryptToken(bundle.AccessToken)
	if err != nil {
		return conn, "", false, "", fmt.Errorf("failed to secure OAuth token")
	}
	encRefresh, err := auth.EncryptToken(bundle.RefreshToken)
	if err != nil {
		return conn, "", false, "", fmt.Errorf("failed to secure OAuth refresh token")
	}

	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.ConnectedAccount
		if err := tx.Where("provider = ? AND provider_user_id = ?", provider, profile.ProviderUserID).First(&existing).Error; err == nil {
			if existing.UserID != userID && existing.Status != "revoked" {
				return fmt.Errorf("This %s account is already linked to another Limitless Hoops account. Please unlink it from that account before linking it here or using it to create a new account.", oauthProviderLabel(provider))
			}
			existing.UserID = userID
			if err := updateConnectedAccountTokens(tx, &existing, st, bundle, profile, encAccess, encRefresh, now); err != nil {
				return err
			}
			conn = existing
		} else {
			conn = buildNewConnectedAccount(userID, provider, st, bundle, profile, encAccess, encRefresh, now)
			if err := tx.Create(&conn).Error; err != nil {
				return err
			}
		}

		// Suggest adding any new email/phone from this connected social account
		// as a secondary contact (never auto-insert without asking the user).
		normEmail := normalizeEmail(profile.Email)
		if normEmail != "" {
			var ownEmail models.UserEmail
			if err := tx.Where("user_id = ? AND LOWER(email) = ?", userID, normEmail).First(&ownEmail).Error; err != nil {
				suggestedEmail = normEmail
				suggestedEmailVerified = profile.EmailVerified
			}
		}
		normPhone := normalizePhone(profile.Phone)
		if normPhone != "" {
			var ownPhone models.UserPhone
			if err := tx.Where("user_id = ? AND phone = ?", userID, normPhone).First(&ownPhone).Error; err != nil {
				suggestedPhone = normPhone
			}
		}
		return nil
	})

	return conn, suggestedEmail, suggestedEmailVerified, suggestedPhone, txErr
}

func buildNewConnectedAccount(userID, provider string, st models.OAuthState, bundle oauth.TokenBundle, profile oauth.ProviderProfile, encAccess, encRefresh string, now time.Time) models.ConnectedAccount {
	scopes := strings.TrimSpace(bundle.Scope)
	if scopes == "" {
		scopes = st.RequestedScopes
	}
	caps := st.Capabilities
	if caps == "" {
		caps = oauth.CapSignIn
	}
	return models.ConnectedAccount{
		ID:              uuid.New().String(),
		UserID:          userID,
		Provider:        provider,
		ProviderUserID:  profile.ProviderUserID,
		Email:           normalizeEmail(profile.Email),
		EmailVerified:   profile.EmailVerified,
		Phone:           normalizePhone(profile.Phone),
		DisplayName:     profile.DisplayName,
		Username:        profile.Username,
		AvatarURL:       profile.AvatarURL,
		CanLogin:        true,
		Scopes:          scopes,
		Capabilities:    caps,
		AccessTokenEnc:  encAccess,
		RefreshTokenEnc: encRefresh,
		TokenExpiresAt:  bundle.ExpiresAt,
		Status:          "active",
		LastUsedAt:      &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

func updateConnectedAccountTokens(tx *gorm.DB, conn *models.ConnectedAccount, st models.OAuthState, bundle oauth.TokenBundle, profile oauth.ProviderProfile, encAccess, encRefresh string, now time.Time) error {
	mergedCaps := mergeCSVTokens(conn.Capabilities, st.Capabilities)
	scopes := strings.TrimSpace(bundle.Scope)
	if scopes == "" {
		scopes = mergeSpaceTokens(conn.Scopes, st.RequestedScopes)
	} else {
		scopes = mergeSpaceTokens(conn.Scopes, scopes)
	}

	conn.Email = firstNonEmpty(normalizeEmail(profile.Email), conn.Email)
	conn.EmailVerified = conn.EmailVerified || profile.EmailVerified
	conn.Phone = firstNonEmpty(normalizePhone(profile.Phone), conn.Phone)
	conn.DisplayName = firstNonEmpty(profile.DisplayName, conn.DisplayName)
	conn.Username = firstNonEmpty(profile.Username, conn.Username)
	conn.AvatarURL = firstNonEmpty(profile.AvatarURL, conn.AvatarURL)
	conn.CanLogin = true
	conn.Scopes = scopes
	conn.Capabilities = mergedCaps
	conn.AccessTokenEnc = encAccess
	if encRefresh != "" {
		conn.RefreshTokenEnc = encRefresh
	}
	conn.TokenExpiresAt = bundle.ExpiresAt
	conn.Status = "active"
	conn.LastUsedAt = &now
	conn.UpdatedAt = now
	return tx.Save(conn).Error
}

func mergeCSVTokens(a, b string) string {
	return mergeSeparatedTokens(a, b, ",")
}

func mergeSpaceTokens(a, b string) string {
	return mergeSeparatedTokens(a, b, " ")
}

func mergeSeparatedTokens(a, b, sep string) string {
	seen := make(map[string]struct{})
	var out []string
	for _, src := range []string{a, b} {
		for _, tok := range strings.Split(src, sep) {
			trimmed := strings.TrimSpace(tok)
			if trimmed == "" {
				continue
			}
			if _, ok := seen[trimmed]; !ok {
				seen[trimmed] = struct{}{}
				out = append(out, trimmed)
			}
		}
	}
	return strings.Join(out, sep)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// ExchangeOAuthCode handles POST /api/auth/oauth/exchange (public).
// Trades a 60-second single-use OAuth handoff code for Limitless Hoops
// access and refresh tokens.
func ExchangeOAuthCode(c *fiber.Ctx) error {
	var req struct {
		Code string `json:"code"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "code is required"})
	}

	var rec models.OAuthExchangeCode
	if err := database.DB.Where("code = ? AND mode = ? AND consumed = ?", code, "login", false).First(&rec).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid or expired login code"})
	}
	if time.Now().After(rec.ExpiresAt) {
		database.DB.Model(&rec).UpdateColumn("consumed", true)
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Login code expired. Please sign in again."})
	}
	res := database.DB.Model(&models.OAuthExchangeCode{}).
		Where("code = ? AND consumed = ?", code, false).
		Update("consumed", true)
	if res.Error != nil || res.RowsAffected == 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Login code already used"})
	}

	var user models.User
	if err := database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", rec.UserID).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Account not found"})
	}

	return issueOAuthSessionResponse(c, user, rec.Provider, rec.IsNewUser)
}

func issueOAuthSessionResponse(c *fiber.Ctx, user models.User, provider string, isNewUser bool) error {
	email := primaryEmailForUser(user.ID)
	phone := primaryPhoneForUser(user.ID)
	accessToken, err := auth.IssueAccessTokenForIdentity(user.ID, email, phone, provider, provider)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not issue session"})
	}

	rawRefresh, refreshHash := auth.GenerateRefreshToken()
	rt := models.RefreshToken{
		ID:           uuid.New().String(),
		UserID:       user.ID,
		TokenHash:    refreshHash,
		AuthMethod:   provider,
		Provider:     provider,
		SessionEmail: email,
		SessionPhone: phone,
		ExpiresAt:    time.Now().Add(auth.RefreshTokenTTL()),
		CreatedAt:    time.Now(),
	}
	if err := database.DB.Create(&rt).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not issue session"})
	}

	return c.JSON(fiber.Map{
		"access_token":  accessToken,
		"refresh_token": rawRefresh,
		"user":          user,
		"household":     loadHouseholdForUser(user.ID),
		"is_new_user":   isNewUser,
		"auth_method":   provider,
		"session_email": email,
		"session_phone": phone,
	})
}

// GetPendingOAuth handles GET /api/auth/oauth/pending?token=... (public).
// Returns safe profile details for an unlinked OAuth login awaiting user
// confirmation ("Create New Account" vs "Sign in to Existing Account & Link").
func GetPendingOAuth(c *fiber.Ctx) error {
	token := strings.TrimSpace(c.Query("token"))
	if token == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "token is required"})
	}

	var pending models.OAuthPendingSignup
	if err := database.DB.Where("token = ? AND consumed = ?", token, false).First(&pending).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Confirmation session expired or not found. Please sign in again."})
	}
	if time.Now().After(pending.ExpiresAt) {
		database.DB.Model(&pending).UpdateColumn("consumed", true)
		return c.Status(fiber.StatusGone).JSON(fiber.Map{"error": "Confirmation session expired. Please sign in again."})
	}

	return c.JSON(fiber.Map{
		"token":                  pending.Token,
		"provider":               pending.Provider,
		"provider_label":         oauthProviderLabel(pending.Provider),
		"display_name":           pending.DisplayName,
		"username":               pending.Username,
		"email":                  pending.Email,
		"email_verified":         pending.EmailVerified,
		"phone":                  pending.Phone,
		"avatar_url":             pending.AvatarURL,
		"matched_secondary_hint": pending.MatchedSecondaryHint,
	})
}

// ConfirmPendingOAuthCreate handles POST /api/auth/oauth/pending/create (public).
// Explicitly creates a new Limitless Hoops account from a pending OAuth login.
func ConfirmPendingOAuthCreate(c *fiber.Ctx) error {
	var req struct {
		Token string `json:"token"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "token is required"})
	}

	var pending models.OAuthPendingSignup
	if err := database.DB.Where("token = ? AND consumed = ?", token, false).First(&pending).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Confirmation session expired or not found. Please sign in again."})
	}
	if time.Now().After(pending.ExpiresAt) {
		database.DB.Model(&pending).UpdateColumn("consumed", true)
		return c.Status(fiber.StatusGone).JSON(fiber.Map{"error": "Confirmation session expired. Please sign in again."})
	}

	var user models.User
	now := time.Now()
	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.OAuthPendingSignup{}).
			Where("token = ? AND consumed = ?", token, false).
			Update("consumed", true)
		if res.Error != nil || res.RowsAffected == 0 {
			return fmt.Errorf("confirmation session already used")
		}
		var createErr error
		user, _, createErr = createUserFromPendingSignup(tx, pending, now)
		return createErr
	})
	if txErr != nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": txErr.Error()})
	}

	var reloaded models.User
	if err := database.DB.Preload("Emails").Preload("Phones").First(&reloaded, "id = ?", user.ID).Error; err == nil {
		user = reloaded
	}
	return issueOAuthSessionResponse(c, user, pending.Provider, true)
}

// ConfirmPendingOAuthLink handles POST /api/auth/oauth/pending/link (protected).
// Links a pending OAuth login to the currently authenticated Limitless Hoops
// account after the user signs in via email/phone OTP.
func ConfirmPendingOAuthLink(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "token is required"})
	}

	var pending models.OAuthPendingSignup
	if err := database.DB.Where("token = ? AND consumed = ?", token, false).First(&pending).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Confirmation session expired or not found. Please try linking from Account Settings."})
	}
	if time.Now().After(pending.ExpiresAt) {
		database.DB.Model(&pending).UpdateColumn("consumed", true)
		return c.Status(fiber.StatusGone).JSON(fiber.Map{"error": "Confirmation session expired. Please try linking from Account Settings."})
	}

	var conn models.ConnectedAccount
	var suggestedEmail string
	var suggestedEmailVerified bool
	var suggestedPhone string
	now := time.Now()

	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.OAuthPendingSignup{}).
			Where("token = ? AND consumed = ?", token, false).
			Update("consumed", true)
		if res.Error != nil || res.RowsAffected == 0 {
			return fmt.Errorf("confirmation session already used")
		}

		var existing models.ConnectedAccount
		if err := tx.Where("provider = ? AND provider_user_id = ?", pending.Provider, pending.ProviderUserID).First(&existing).Error; err == nil {
			if existing.UserID != userID && existing.Status != "revoked" {
				return fmt.Errorf("This %s account is already linked to another Limitless Hoops account. Please unlink it from that account before linking it here.", oauthProviderLabel(pending.Provider))
			}
			existing.UserID = userID
			existing.Email = firstNonEmpty(normalizeEmail(pending.Email), existing.Email)
			existing.EmailVerified = existing.EmailVerified || pending.EmailVerified
			existing.Phone = firstNonEmpty(normalizePhone(pending.Phone), existing.Phone)
			existing.DisplayName = firstNonEmpty(pending.DisplayName, existing.DisplayName)
			existing.Username = firstNonEmpty(pending.Username, existing.Username)
			existing.AvatarURL = firstNonEmpty(pending.AvatarURL, existing.AvatarURL)
			existing.CanLogin = true
			existing.Scopes = mergeSpaceTokens(existing.Scopes, pending.Scopes)
			existing.Capabilities = mergeCSVTokens(existing.Capabilities, pending.Capabilities)
			existing.AccessTokenEnc = pending.AccessTokenEnc
			if pending.RefreshTokenEnc != "" {
				existing.RefreshTokenEnc = pending.RefreshTokenEnc
			}
			existing.TokenExpiresAt = pending.TokenExpiresAt
			existing.Status = "active"
			existing.LastUsedAt = &now
			existing.UpdatedAt = now
			if err := tx.Save(&existing).Error; err != nil {
				return err
			}
			conn = existing
		} else {
			conn = models.ConnectedAccount{
				ID:              uuid.New().String(),
				UserID:          userID,
				Provider:        pending.Provider,
				ProviderUserID:  pending.ProviderUserID,
				Email:           normalizeEmail(pending.Email),
				EmailVerified:   pending.EmailVerified,
				Phone:           normalizePhone(pending.Phone),
				DisplayName:     pending.DisplayName,
				Username:        pending.Username,
				AvatarURL:       pending.AvatarURL,
				CanLogin:        true,
				Scopes:          pending.Scopes,
				Capabilities:    pending.Capabilities,
				AccessTokenEnc:  pending.AccessTokenEnc,
				RefreshTokenEnc: pending.RefreshTokenEnc,
				TokenExpiresAt:  pending.TokenExpiresAt,
				Status:          "active",
				LastUsedAt:      &now,
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			if err := tx.Create(&conn).Error; err != nil {
				return err
			}
		}

		normEmail := normalizeEmail(pending.Email)
		if normEmail != "" {
			var ownEmail models.UserEmail
			if err := tx.Where("user_id = ? AND LOWER(email) = ?", userID, normEmail).First(&ownEmail).Error; err != nil {
				suggestedEmail = normEmail
				suggestedEmailVerified = pending.EmailVerified
			}
		}
		normPhone := normalizePhone(pending.Phone)
		if normPhone != "" {
			var ownPhone models.UserPhone
			if err := tx.Where("user_id = ? AND phone = ?", userID, normPhone).First(&ownPhone).Error; err != nil {
				suggestedPhone = normPhone
			}
		}
		return nil
	})
	if txErr != nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": txErr.Error()})
	}

	notifyOAuthProviderConnected(userID, pending.Provider)

	linkCode, err := oauth.RandomURLToken(32)
	if err == nil {
		rec := models.OAuthExchangeCode{
			Code:                   linkCode,
			UserID:                 userID,
			Provider:               pending.Provider,
			Mode:                   "link",
			ConnectionID:           conn.ID,
			SuggestedEmail:         suggestedEmail,
			SuggestedEmailVerified: suggestedEmailVerified,
			SuggestedPhone:         suggestedPhone,
			ExpiresAt:              time.Now().Add(5 * time.Minute),
			CreatedAt:              time.Now(),
		}
		if err := database.DB.Create(&rec).Error; err != nil {
			linkCode = ""
		}
	}

	return c.JSON(fiber.Map{
		"ok":         true,
		"provider":   pending.Provider,
		"connection": conn.ToSummary(),
		"link_code":  linkCode,
	})
}

// GetMyConnections handles GET /api/users/me/connections (protected).
func GetMyConnections(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	return c.JSON(loadConnectionsForUser(userID))
}

func loadConnectionsForUser(userID string) []models.ConnectedAccountSummary {
	var rows []models.ConnectedAccount
	database.DB.Where("user_id = ? AND status != ?", userID, "revoked").
		Order("created_at ASC").
		Find(&rows)
	out := make([]models.ConnectedAccountSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ToSummary())
	}
	return out
}

// GetLinkResult handles GET /api/users/me/connections/link-result (protected).
// Returns any new email or phone surfaced by a recently linked provider so the UI
// can prompt the user before adding it as a secondary contact. Reads are idempotent
// while unexpired so React StrictMode double-mounts never drop the prompt; callers
// mark the code consumed via DismissLinkResult or AcceptConnectionContact.
func GetLinkResult(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	code := strings.TrimSpace(c.Query("code"))
	if code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "code is required"})
	}

	var rec models.OAuthExchangeCode
	if err := database.DB.Where("code = ? AND user_id = ? AND consumed = ?", code, userID, false).First(&rec).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Link confirmation expired or not found"})
	}
	if rec.Mode != "link" && rec.Mode != "upgrade" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid link code"})
	}
	if time.Now().After(rec.ExpiresAt) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Link confirmation expired or not found"})
	}

	var conn models.ConnectedAccount
	if err := database.DB.First(&conn, "id = ? AND user_id = ?", rec.ConnectionID, userID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Connection not found"})
	}

	var emailCount int64
	var phoneCount int64
	database.DB.Model(&models.UserEmail{}).Where("user_id = ?", userID).Count(&emailCount)
	database.DB.Model(&models.UserPhone{}).Where("user_id = ?", userID).Count(&phoneCount)

	return c.JSON(fiber.Map{
		"link_code":                rec.Code,
		"connection":               conn.ToSummary(),
		"suggested_email":          rec.SuggestedEmail,
		"suggested_email_verified": rec.SuggestedEmailVerified,
		"suggested_phone":          rec.SuggestedPhone,
		"email_limit_reached":      emailCount >= 2,
		"phone_limit_reached":      phoneCount >= 2,
	})
}

// DismissLinkResult handles POST /api/users/me/connections/link-result/dismiss (protected).
// Marks a link_code as consumed once the user completes or dismisses the secondary contact prompt.
func DismissLinkResult(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "code is required"})
	}

	database.DB.Model(&models.OAuthExchangeCode{}).
		Where("code = ? AND user_id = ?", code, userID).
		UpdateColumn("consumed", true)

	return c.JSON(fiber.Map{"ok": true})
}

// AcceptConnectionContact handles POST /api/users/me/connections/:id/accept-contact (protected).
// Adds the email and/or phone from a connected social account as a secondary
// contact on the user's account after explicit confirmation.
func AcceptConnectionContact(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	connID := c.Params("id")
	var conn models.ConnectedAccount
	if err := database.DB.First(&conn, "id = ? AND user_id = ? AND status != ?", connID, userID, "revoked").Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Connected account not found"})
	}

	var req struct {
		AddEmail       bool   `json:"add_email"`
		AddPhone       bool   `json:"add_phone"`
		ReplaceEmailID string `json:"replace_email_id"`
		ReplacePhoneID string `json:"replace_phone_id"`
		LinkCode       string `json:"link_code"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	var addedEmail *models.UserEmail
	var addedPhone *models.UserPhone
	now := time.Now()

	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		if req.AddEmail && conn.Email != "" {
			var existing models.UserEmail
			if err := tx.Where("user_id = ? AND LOWER(email) = ?", userID, normalizeEmail(conn.Email)).First(&existing).Error; err != nil {
				var emailCount int64
				tx.Model(&models.UserEmail{}).Where("user_id = ?", userID).Count(&emailCount)
				if emailCount >= 2 {
					repID := strings.TrimSpace(req.ReplaceEmailID)
					if repID == "" {
						return fiber.NewError(fiber.StatusBadRequest, "Maximum of 2 emails allowed per account. Remove an existing email or select a secondary email to replace.")
					}
					var rep models.UserEmail
					if err := tx.Where("id = ? AND user_id = ?", repID, userID).First(&rep).Error; err != nil {
						return fiber.NewError(fiber.StatusNotFound, "Selected email to replace was not found")
					}
					if rep.IsPrimary {
						return fiber.NewError(fiber.StatusBadRequest, "Cannot replace your primary email address")
					}
					if err := tx.Where("user_id = ? AND target_type = ? AND target_id = ?", userID, "email", rep.ID).Delete(&models.NotificationPreference{}).Error; err != nil {
						return err
					}
					if err := tx.Delete(&rep).Error; err != nil {
						return err
					}
				}
				ue := models.UserEmail{
					ID:             uuid.New().String(),
					UserID:         userID,
					Email:          normalizeEmail(conn.Email),
					IsPrimary:      false,
					IsVerified:     conn.EmailVerified,
					SourceProvider: conn.Provider,
					CreatedAt:      now,
				}
				if err := tx.Create(&ue).Error; err != nil {
					return err
				}
				for _, cat := range notifCategories {
					pref := models.NotificationPreference{
						ID:         uuid.New().String(),
						UserID:     userID,
						TargetType: "email",
						TargetID:   ue.ID,
						Category:   cat,
						Enabled:    true,
					}
					if err := tx.Create(&pref).Error; err != nil {
						return err
					}
				}
				addedEmail = &ue
			}
		}

		if req.AddPhone && conn.Phone != "" {
			var existing models.UserPhone
			if err := tx.Where("user_id = ? AND phone = ?", userID, conn.Phone).First(&existing).Error; err != nil {
				var phoneCount int64
				tx.Model(&models.UserPhone{}).Where("user_id = ?", userID).Count(&phoneCount)
				if phoneCount >= 2 {
					repID := strings.TrimSpace(req.ReplacePhoneID)
					if repID == "" {
						return fiber.NewError(fiber.StatusBadRequest, "Maximum of 2 phone numbers allowed per account. Remove an existing phone or select a secondary phone to replace.")
					}
					var rep models.UserPhone
					if err := tx.Where("id = ? AND user_id = ?", repID, userID).First(&rep).Error; err != nil {
						return fiber.NewError(fiber.StatusNotFound, "Selected phone number to replace was not found")
					}
					if rep.IsPrimary {
						return fiber.NewError(fiber.StatusBadRequest, "Cannot replace your primary phone number")
					}
					if err := tx.Where("user_id = ? AND target_type = ? AND target_id = ?", userID, "phone", rep.ID).Delete(&models.NotificationPreference{}).Error; err != nil {
						return err
					}
					if err := tx.Delete(&rep).Error; err != nil {
						return err
					}
				}
				up := models.UserPhone{
					ID:         uuid.New().String(),
					UserID:     userID,
					Phone:      conn.Phone,
					IsPrimary:  false,
					IsVerified: false,
					CreatedAt:  now,
				}
				if err := tx.Create(&up).Error; err != nil {
					return err
				}
				for _, cat := range notifCategories {
					pref := models.NotificationPreference{
						ID:         uuid.New().String(),
						UserID:     userID,
						TargetType: "phone",
						TargetID:   up.ID,
						Category:   cat,
						Enabled:    true,
					}
					if err := tx.Create(&pref).Error; err != nil {
						return err
					}
				}
				addedPhone = &up
			}
		}
		return nil
	})
	if txErr != nil {
		return respondFiberError(c, txErr)
	}

	if code := strings.TrimSpace(req.LinkCode); code != "" {
		database.DB.Model(&models.OAuthExchangeCode{}).
			Where("code = ? AND user_id = ?", code, userID).
			UpdateColumn("consumed", true)
	}

	return c.JSON(fiber.Map{
		"ok":          true,
		"added_email": addedEmail,
		"added_phone": addedPhone,
	})
}
