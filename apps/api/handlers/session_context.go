package handlers

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
)

type sessionMetadata struct {
	IPAddress   string
	UserAgent   string
	DeviceLabel string
	Location    string
}

func extractClientIP(c *fiber.Ctx) string {
	if c == nil {
		return ""
	}
	for _, header := range []string{"CF-Connecting-IP", "X-Real-IP", "X-Forwarded-For"} {
		val := strings.TrimSpace(c.Get(header))
		if val == "" {
			continue
		}
		if header == "X-Forwarded-For" {
			if idx := strings.Index(val, ","); idx >= 0 {
				val = strings.TrimSpace(val[:idx])
			}
		}
		if val != "" {
			return val
		}
	}
	return strings.TrimSpace(c.IP())
}

func parseDeviceLabel(ua string) string {
	low := strings.ToLower(strings.TrimSpace(ua))
	if low == "" {
		return "Web Browser"
	}

	browser := "Browser"
	switch {
	case strings.Contains(low, "edg/"):
		browser = "Edge"
	case strings.Contains(low, "opr/") || strings.Contains(low, "opera"):
		browser = "Opera"
	case strings.Contains(low, "chrome/") && !strings.Contains(low, "edg/"):
		browser = "Chrome"
	case strings.Contains(low, "firefox/"):
		browser = "Firefox"
	case strings.Contains(low, "safari/") && !strings.Contains(low, "chrome/"):
		browser = "Safari"
	case strings.Contains(low, "curl/"):
		browser = "CLI / API"
	}

	osName := ""
	switch {
	case strings.Contains(low, "iphone"):
		osName = "iPhone"
	case strings.Contains(low, "ipad"):
		osName = "iPad"
	case strings.Contains(low, "android"):
		osName = "Android"
	case strings.Contains(low, "mac os x") || strings.Contains(low, "macintosh"):
		osName = "macOS"
	case strings.Contains(low, "windows"):
		osName = "Windows"
	case strings.Contains(low, "linux"):
		osName = "Linux"
	}

	if osName != "" {
		return browser + " on " + osName
	}
	return browser
}

func isPrivateOrLocalIP(ipStr string) bool {
	if ipStr == "" {
		return true
	}
	host := ipStr
	if h, _, err := net.SplitHostPort(ipStr); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return strings.EqualFold(host, "localhost")
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast()
}

func resolveApproxLocation(c *fiber.Ctx, ipStr string) string {
	if c != nil {
		for _, pair := range [][2]string{
			{"CF-IPCity", "CF-IPCountry"},
			{"X-Vercel-IP-City", "X-Vercel-IP-Country"},
			{"X-AppEngine-City", "X-AppEngine-Country"},
		} {
			city := strings.TrimSpace(c.Get(pair[0]))
			country := strings.TrimSpace(c.Get(pair[1]))
			if city != "" && country != "" {
				return city + ", " + country
			}
			if city != "" {
				return city
			}
			if country != "" {
				return country
			}
		}
		if flyRegion := strings.TrimSpace(c.Get("Fly-Region")); flyRegion != "" {
			return "Region " + strings.ToUpper(flyRegion)
		}
	}
	if isPrivateOrLocalIP(ipStr) {
		return "Local Network"
	}
	return "Approximate location unavailable"
}

func extractSessionMetadata(c *fiber.Ctx) sessionMetadata {
	ip := extractClientIP(c)
	ua := ""
	if c != nil {
		ua = strings.TrimSpace(c.Get("User-Agent"))
	}
	if len(ua) > 500 {
		ua = ua[:500]
	}
	return sessionMetadata{
		IPAddress:   ip,
		UserAgent:   ua,
		DeviceLabel: parseDeviceLabel(ua),
		Location:    resolveApproxLocation(c, ip),
	}
}

func formatSessionActivityDetail(meta sessionMetadata) string {
	parts := make([]string, 0, 3)
	if meta.DeviceLabel != "" {
		parts = append(parts, meta.DeviceLabel)
	}
	if meta.Location != "" {
		parts = append(parts, meta.Location)
	}
	if meta.IPAddress != "" {
		parts = append(parts, meta.IPAddress)
	}
	return strings.Join(parts, " • ")
}

// createPersistedSession inserts a RefreshToken carrying IP, device, and
// location metadata and returns a sid-bound access token plus raw refresh token.
func createPersistedSession(c *fiber.Ctx, userID, email, phone, authMethod, provider string) (string, string, sessionMetadata, error) {
	now := time.Now().UTC()
	sessionID := uuid.NewString()
	rawRefresh, refreshHash := auth.GenerateRefreshToken()
	meta := extractSessionMetadata(c)

	rt := models.RefreshToken{
		ID:           sessionID,
		UserID:       userID,
		TokenHash:    refreshHash,
		AuthMethod:   authMethod,
		Provider:     provider,
		SessionEmail: email,
		SessionPhone: phone,
		IPAddress:    meta.IPAddress,
		UserAgent:    meta.UserAgent,
		DeviceLabel:  meta.DeviceLabel,
		Location:     meta.Location,
		LastUsedAt:   &now,
		ExpiresAt:    now.Add(auth.RefreshTokenTTL()),
		CreatedAt:    now,
	}
	if err := database.DB.Create(&rt).Error; err != nil {
		return "", "", meta, err
	}

	accessToken, err := auth.IssueAccessTokenForSession(userID, email, phone, authMethod, provider, sessionID)
	if err != nil {
		return "", "", meta, err
	}
	return accessToken, rawRefresh, meta, nil
}

func describeSignInMethod(authMethod, provider string) string {
	if provider != "" && provider != "manual" {
		return oauthProviderLabel(provider)
	}
	switch authMethod {
	case "phone":
		return "Phone code"
	case "recovery":
		return "Account recovery"
	default:
		return "Email code"
	}
}

func recordSignInActivity(userID, authMethod, provider string, meta sessionMetadata) {
	label := describeSignInMethod(authMethod, provider)
	detail := formatSessionActivityDetail(meta)
	summary := fmt.Sprintf("Signed in with %s", label)
	if detail != "" {
		summary += " (" + detail + ")"
	}
	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:      userID,
		Category:    "account",
		Priority:    "low",
		Title:       "Signed in (" + label + ")",
		Summary:     summary,
		ActionLabel: "View Active Sessions",
		ActionHref:  "/account?tab=activity&focus=sessions",
	})
}
