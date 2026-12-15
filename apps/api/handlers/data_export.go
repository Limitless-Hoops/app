package handlers

import (
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
)

func boolLabel(v bool, yes, no string) string {
	if v {
		return yes
	}
	return no
}

func firstNonEmptyAny(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func formatExportTimestamp(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format("2006-01-02 15:04:05 UTC")
}

// ExportMyDataPDF handles GET /api/users/me/export/pdf (protected), generating a
// multi-page PDF containing the authenticated user's profile, contacts,
// household members, memberships, notification settings, sessions, and activity logs.
func ExportMyDataPDF(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	var user models.User
	if err := database.DB.Preload("Emails").Preload("Phones").First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Account not found"})
	}

	hh := loadHouseholdForUser(userID)

	var connections []models.ConnectedAccount
	database.DB.Where("user_id = ? AND status != ?", userID, "revoked").Order("created_at ASC").Find(&connections)

	var recoveryUnused int64
	var recoveryTotal int64
	database.DB.Model(&models.RecoveryCode{}).Where("user_id = ?", userID).Count(&recoveryTotal)
	database.DB.Model(&models.RecoveryCode{}).Where("user_id = ? AND used_at IS NULL", userID).Count(&recoveryUnused)

	var prefs []models.NotificationPreference
	database.DB.Where("user_id = ? AND enabled = ?", userID, true).Order("category ASC").Find(&prefs)

	var sessions []models.RefreshToken
	database.DB.Where("user_id = ?", userID).Order("created_at DESC").Find(&sessions)

	var events []models.NotificationEvent
	database.DB.Where("user_id = ?", userID).Order("created_at DESC").Find(&events)

	var memberships []models.Membership
	var playerIDs []string
	if hh != nil {
		for _, p := range hh.Players {
			playerIDs = append(playerIDs, p.ID)
		}
	}
	if len(playerIDs) > 0 && user.StripeCustomerID != "" {
		database.DB.Where("person_id IN ? OR stripe_customer_id = ?", playerIDs, user.StripeCustomerID).Find(&memberships)
	} else if len(playerIDs) > 0 {
		database.DB.Where("person_id IN ?", playerIDs).Find(&memberships)
	} else if user.StripeCustomerID != "" {
		database.DB.Where("stripe_customer_id = ?", user.StripeCustomerID).Find(&memberships)
	}

	now := time.Now().UTC()
	fullName := strings.TrimSpace(user.FirstName + " " + user.LastName)
	if fullName == "" {
		fullName = user.ID
	}

	doc := newPDFDoc(
		"Limitless Hoops - Account Data Export",
		fmt.Sprintf("Prepared for %s  |  Exported %s", fullName, formatExportTimestamp(now)),
	)

	// 1. Account Profile
	doc.addSection("1. Account Profile & Contact Methods")
	doc.addKeyValue("Account ID", user.ID)
	doc.addKeyValue("Full Name", fullName)
	doc.addKeyValue("Account Status", strings.ReplaceAll(user.AccountStatus, "_", " "))
	doc.addKeyValue("Date of Birth", user.DOB)
	doc.addKeyValue("Gender", user.Gender)
	doc.addKeyValue("Created", formatExportTimestamp(user.CreatedAt))
	doc.addKeyValue("Recovery Codes", fmt.Sprintf("%d unused of %d total (codes omitted for security)", recoveryUnused, recoveryTotal))

	if len(user.Emails) > 0 {
		parts := make([]string, 0, len(user.Emails))
		for _, em := range user.Emails {
			tags := make([]string, 0, 2)
			if em.IsPrimary {
				tags = append(tags, "Primary")
			}
			tags = append(tags, boolLabel(em.IsVerified, "Verified", "Unverified"))
			parts = append(parts, fmt.Sprintf("%s (%s)", em.Email, strings.Join(tags, ", ")))
		}
		doc.addKeyValue("Email Addresses", strings.Join(parts, "; "))
	}

	if len(user.Phones) > 0 {
		parts := make([]string, 0, len(user.Phones))
		for _, ph := range user.Phones {
			tags := make([]string, 0, 2)
			if ph.IsPrimary {
				tags = append(tags, "Primary")
			}
			tags = append(tags, boolLabel(ph.IsVerified, "Verified", "Unverified"))
			parts = append(parts, fmt.Sprintf("%s (%s)", ph.Phone, strings.Join(tags, ", ")))
		}
		doc.addKeyValue("Phone Numbers", strings.Join(parts, "; "))
	}

	// 2. Connected Providers
	doc.addSection("2. Connected Sign-In Providers")
	if len(connections) == 0 {
		doc.addParagraph("No external social login providers currently connected.", false, true)
	} else {
		for _, conn := range connections {
			ident := firstNonEmptyAny(conn.Email, conn.Username, conn.DisplayName, conn.ProviderUserID)
			doc.addBulletItem(
				fmt.Sprintf("%s (%s)", oauthProviderLabel(conn.Provider), conn.Status),
				fmt.Sprintf("Account: %s  |  Linked: %s", ident, formatExportTimestamp(conn.CreatedAt)),
				"",
			)
		}
	}

	// 3. Household & Dependents
	doc.addSection("3. Household, Contacts & Dependents")
	if hh == nil {
		doc.addParagraph("No household record has been created yet.", false, true)
	} else {
		doc.addKeyValue("Household ID", hh.ID)
		if len(hh.Contacts) == 0 {
			doc.addParagraph("Adult Household Contacts: None recorded.", false, true)
		} else {
			doc.addParagraph(fmt.Sprintf("Adult Household Contacts (%d):", len(hh.Contacts)), true, false)
			for _, ct := range hh.Contacts {
				name := strings.TrimSpace(ct.FirstName + " " + ct.LastName)
				meta := fmt.Sprintf(
					"Email: %s  |  Phone: %s (%s)  |  Recovery Contact: %s",
					firstNonEmpty(ct.Email, "-"),
					firstNonEmpty(ct.Phone, "-"),
					boolLabel(ct.PhoneVerified, "Verified", "Unverified"),
					boolLabel(ct.AllowRecovery, "Enabled", "Disabled"),
				)
				doc.addBulletItem(name, meta, "")
			}
		}

		if len(hh.Players) == 0 {
			doc.addParagraph("Dependents / Players: None recorded.", false, true)
		} else {
			doc.addParagraph(fmt.Sprintf("Dependents / Players (%d):", len(hh.Players)), true, false)
			for _, pl := range hh.Players {
				name := strings.TrimSpace(pl.FirstName + " " + pl.LastName)
				grad := firstNonEmpty(pl.GraduationYear, "-")
				meta := fmt.Sprintf(
					"DOB: %s  |  Gender: %s  |  Graduation Year: %s  |  Emergency Contacts: %d",
					firstNonEmpty(pl.DOB, "-"),
					firstNonEmpty(pl.Gender, "-"),
					grad,
					len(pl.EmergencyContacts),
				)
				doc.addBulletItem(name, meta, "")
			}
		}
	}

	// 4. Memberships & Notification Preferences
	doc.addSection("4. Memberships & Enabled Notification Preferences")
	if len(memberships) == 0 {
		doc.addParagraph("Memberships: No membership records on file.", false, true)
	} else {
		for _, m := range memberships {
			doc.addBulletItem(
				fmt.Sprintf("Plan: %s  (%s)", firstNonEmpty(m.PlanType, "Standard"), firstNonEmpty(m.MembershipStatus, "unknown")),
				fmt.Sprintf("Membership ID: %s  |  Payment Status: %s  |  Start: %s", m.MembershipID, firstNonEmpty(m.PaymentStatus, "-"), firstNonEmpty(m.MembershipStart, "-")),
				"",
			)
		}
	}
	if len(prefs) == 0 {
		doc.addParagraph("Enabled Notification Channels: None enabled.", false, true)
	} else {
		byCat := make(map[string]int)
		for _, p := range prefs {
			byCat[p.Category]++
		}
		parts := make([]string, 0, len(byCat))
		for cat, cnt := range byCat {
			parts = append(parts, fmt.Sprintf("%s (%d target%s)", cat, cnt, boolLabel(cnt == 1, "", "s")))
		}
		doc.addKeyValue("Enabled Alerts", strings.Join(parts, ", "))
	}

	// 5. Sessions & Sign-In History
	doc.addSection(fmt.Sprintf("5. Sessions & Sign-In History (%d)", len(sessions)))
	if len(sessions) == 0 {
		doc.addParagraph("No sessions recorded.", false, true)
	} else {
		sessionID, _, _, _, _ := currentSessionLocals(c)
		for _, s := range sessions {
			status := "Active"
			if s.Revoked {
				status = "Signed out"
			} else if !now.Before(s.ExpiresAt) {
				status = "Expired"
			}
			if s.ID == sessionID && status == "Active" {
				status = "Current Session"
			}
			device := firstNonEmpty(s.DeviceLabel, "Web Browser")
			method := describeSignInMethod(s.AuthMethod, s.Provider)
			ident := firstNonEmptyAny(s.SessionEmail, s.SessionPhone, "-")
			lastAct := "-"
			if s.LastUsedAt != nil {
				lastAct = formatExportTimestamp(*s.LastUsedAt)
			}
			heading := fmt.Sprintf("%s (%s) - %s", device, method, status)
			meta := fmt.Sprintf("Identity: %s  |  Location: %s  |  IP: %s", ident, firstNonEmpty(s.Location, "-"), firstNonEmpty(s.IPAddress, "-"))
			body := fmt.Sprintf("Signed in: %s  |  Last active: %s  |  Expires: %s", formatExportTimestamp(s.CreatedAt), lastAct, formatExportTimestamp(s.ExpiresAt))
			doc.addBulletItem(heading, meta, body)
		}
	}

	// 6. Account Activity Log
	doc.addSection(fmt.Sprintf("6. Account Activity Log (%d)", len(events)))
	if len(events) == 0 {
		doc.addParagraph("No activity log entries recorded.", false, true)
	} else {
		for _, ev := range events {
			heading := fmt.Sprintf("[%s] %s", strings.ToUpper(ev.Category), ev.Title)
			meta := fmt.Sprintf("Timestamp: %s  |  Delivery: %s", formatExportTimestamp(ev.CreatedAt), firstNonEmpty(ev.ChannelsDelivered, "Audit only"))
			doc.addBulletItem(heading, meta, ev.Summary)
		}
	}

	pdfBytes := doc.bytes()

	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:   userID,
		Category: "account",
		Priority: "low",
		Title:    "Account data exported (PDF)",
		Summary:  "Generated and downloaded a PDF archive of account, session, and activity log data.",
	})

	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", `inline; filename="limitless-hoops-account-data.pdf"`)
	c.Set("Cache-Control", "no-store")
	return c.Send(pdfBytes)
}
