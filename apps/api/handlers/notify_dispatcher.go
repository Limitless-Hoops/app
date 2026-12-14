package handlers

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	lhmail "github.com/limitless-hoops/api/mail"
	"github.com/limitless-hoops/api/models"
	"github.com/limitless-hoops/api/sms"
)

// NotificationDispatchInput describes an account, security, household, or billing
// event to persist in the user's in-app Notification Center and fan out via
// opted-in, verified Email and SMS NotificationPreference targets.
type NotificationDispatchInput struct {
	UserID       string
	Category     string // "security" | "billing" | "account"
	PrefCategory string // optional override: "security" | "billing"
	Priority     string // "high" | "medium" | "low"
	Title        string
	Summary      string
	Detail          string
	SMSMessage      string
	ActionLabel     string
	ActionHref      string
	EmailActionHref string
	AllowSMS        bool
	HideFromBell    bool
}

type notifyDeliveryHooks struct {
	sendSecurityEmail           func(to, title, detail, ctaURL string) error
	sendBillingEmail            func(to, title, detail, ctaURL string) error
	sendContactDesignationEmail func(to, ownerName, roleSummary, ctaURL string) error
	sendSMS                     func(ctx context.Context, to, body string) error
	sync                        bool
}

var defaultNotifyHooks = notifyDeliveryHooks{
	sendSecurityEmail:           lhmail.SendAccountSecurityEventEmail,
	sendBillingEmail:            lhmail.SendBillingNoticeEmail,
	sendContactDesignationEmail: lhmail.SendHouseholdContactDesignationEmail,
	sendSMS:                     sms.Send,
	sync:                        false,
}

var activeNotifyHooks = defaultNotifyHooks

func resolveEventCategoryAndPref(category, prefCategory string) (string, string) {
	cat := strings.ToLower(strings.TrimSpace(category))
	switch cat {
	case "security", "billing", "account":
	default:
		cat = "security"
	}

	pref := strings.ToLower(strings.TrimSpace(prefCategory))
	if pref != "security" && pref != "billing" {
		if cat == "billing" {
			pref = "billing"
		} else {
			pref = "security"
		}
	}
	return cat, pref
}

func resolveNotificationPriority(priority string) string {
	switch strings.ToLower(strings.TrimSpace(priority)) {
	case "high", "medium", "low":
		return strings.ToLower(strings.TrimSpace(priority))
	default:
		return "medium"
	}
}

func buildActionURL(href string) string {
	trimmed := strings.TrimSpace(href)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return trimmed
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	return frontendBaseURL() + trimmed
}

// resolveNotificationRecipients returns deduplicated verified email addresses and
// phone numbers enabled for userID + prefCategory in NotificationPreference.
func resolveNotificationRecipients(userID, prefCategory string) ([]string, []string) {
	if database.DB == nil || userID == "" {
		return nil, nil
	}

	contactMap := ensureAllNotificationPrefsForUser(database.DB, userID)

	var prefs []models.NotificationPreference
	database.DB.Where("user_id = ? AND category = ? AND enabled = ?", userID, prefCategory, true).Find(&prefs)
	if len(prefs) == 0 {
		return nil, nil
	}

	var verifiedEmails []models.UserEmail
	database.DB.Where("user_id = ? AND is_verified = ?", userID, true).Find(&verifiedEmails)
	emailByID := make(map[string]string, len(verifiedEmails))
	for _, ue := range verifiedEmails {
		if clean := strings.ToLower(strings.TrimSpace(ue.Email)); clean != "" {
			emailByID[ue.ID] = clean
		}
	}

	var verifiedPhones []models.UserPhone
	database.DB.Where("user_id = ? AND is_verified = ?", userID, true).Find(&verifiedPhones)
	phoneByID := make(map[string]string, len(verifiedPhones))
	for _, up := range verifiedPhones {
		if clean := strings.TrimSpace(up.Phone); clean != "" {
			phoneByID[up.ID] = clean
		}
	}

	emailSeen := make(map[string]struct{})
	phoneSeen := make(map[string]struct{})
	emails := make([]string, 0, len(prefs))
	phones := make([]string, 0, len(prefs))

	appendEmail := func(addr string) {
		clean := strings.ToLower(strings.TrimSpace(addr))
		if clean == "" {
			return
		}
		if _, exists := emailSeen[clean]; exists {
			return
		}
		emailSeen[clean] = struct{}{}
		emails = append(emails, clean)
	}

	appendPhone := func(num string) {
		clean := strings.TrimSpace(num)
		if clean == "" {
			return
		}
		if _, exists := phoneSeen[clean]; exists {
			return
		}
		phoneSeen[clean] = struct{}{}
		phones = append(phones, clean)
	}

	for _, pref := range prefs {
		switch pref.TargetType {
		case "email":
			if addr, ok := emailByID[pref.TargetID]; ok {
				appendEmail(addr)
			}
		case "phone":
			if num, ok := phoneByID[pref.TargetID]; ok {
				appendPhone(num)
			}
		case "contact_email":
			if prefCategory == "billing" {
				if ct, ok := contactMap[pref.TargetID]; ok && ct.ReceiveEmail {
					appendEmail(ct.Email)
				}
			}
		case "contact_phone":
			if prefCategory == "billing" {
				if ct, ok := contactMap[pref.TargetID]; ok && ct.ReceiveSMS && ct.PhoneVerified {
					appendPhone(ct.Phone)
				}
			}
		}
	}

	return emails, phones
}

// recordAccountActivityEvent persists an in-app activity log entry visible in
// Your Activity without triggering email/SMS notifications.
func recordAccountActivityEvent(in NotificationDispatchInput) {
	if database.DB == nil || strings.TrimSpace(in.UserID) == "" || strings.TrimSpace(in.Title) == "" {
		return
	}
	cat, _ := resolveEventCategoryAndPref(in.Category, in.PrefCategory)
	priority := resolveNotificationPriority(in.Priority)
	now := time.Now().UTC()

	ev := models.NotificationEvent{
		ID:                "evt-" + uuid.New().String(),
		UserID:            in.UserID,
		Category:          cat,
		Priority:          priority,
		Title:             strings.TrimSpace(in.Title),
		Summary:           strings.TrimSpace(in.Summary),
		ActionLabel:       strings.TrimSpace(in.ActionLabel),
		ActionHref:        strings.TrimSpace(in.ActionHref),
		ChannelsDelivered: "Audit only",
		ShowInBell:        false,
		ReadAt:            &now,
		CreatedAt:         now,
	}
	if err := database.DB.Select("*").Create(&ev).Error; err != nil {
		log.Printf("notifications: failed persisting activity event %q for user %s: %v", ev.Title, in.UserID, err)
	}
}

// dispatchUserNotification persists an in-app NotificationEvent and dispatches
// email/SMS alerts exclusively to verified contacts opted in via NotificationPreference.
func dispatchUserNotification(in NotificationDispatchInput) {
	if database.DB == nil || strings.TrimSpace(in.UserID) == "" || strings.TrimSpace(in.Title) == "" {
		return
	}

	cat, prefCat := resolveEventCategoryAndPref(in.Category, in.PrefCategory)
	priority := resolveNotificationPriority(in.Priority)
	emails, phones := resolveNotificationRecipients(in.UserID, prefCat)
	if !in.AllowSMS {
		phones = nil
	}

	channels := make([]string, 0, 3)
	if len(emails) > 0 {
		channels = append(channels, "Email")
	}
	if len(phones) > 0 {
		channels = append(channels, "SMS")
	}
	if !in.HideFromBell {
		channels = append(channels, "Bell")
	}
	if len(channels) == 0 {
		channels = append(channels, "Audit only")
	}

	ev := models.NotificationEvent{
		ID:                "evt-" + uuid.New().String(),
		UserID:            in.UserID,
		Category:          cat,
		Priority:          priority,
		Title:             strings.TrimSpace(in.Title),
		Summary:           strings.TrimSpace(in.Summary),
		ActionLabel:       strings.TrimSpace(in.ActionLabel),
		ActionHref:        strings.TrimSpace(in.ActionHref),
		ChannelsDelivered: strings.Join(channels, " • "),
		ShowInBell:        !in.HideFromBell,
		CreatedAt:         time.Now().UTC(),
	}
	if err := database.DB.Select("*").Create(&ev).Error; err != nil {
		log.Printf("notifications: failed persisting event %q for user %s: %v", ev.Title, in.UserID, err)
	}

	if len(emails) == 0 && len(phones) == 0 {
		return
	}

	detail := strings.TrimSpace(in.Detail)
	if detail == "" {
		detail = ev.Summary
	}
	smsText := strings.TrimSpace(in.SMSMessage)
	if smsText == "" {
		smsText = "Limitless Hoops: " + ev.Title
		if ev.Summary != "" {
			smsText += " — " + ev.Summary
		}
	}
	emailHref := strings.TrimSpace(in.EmailActionHref)
	if emailHref == "" {
		emailHref = in.ActionHref
	}
	actionURL := buildActionURL(emailHref)
	hooks := activeNotifyHooks

	deliver := func() {
		for _, to := range emails {
			var err error
			if prefCat == "billing" {
				err = hooks.sendBillingEmail(to, ev.Title, detail, actionURL)
			} else {
				err = hooks.sendSecurityEmail(to, ev.Title, detail, actionURL)
			}
			if err != nil {
				if err == lhmail.ErrNotConfigured {
					log.Printf("[mail:mock] category=%s to=%s title=%q", cat, to, ev.Title)
				} else {
					log.Printf("notifications: email dispatch failed (%s -> %s): %v", cat, to, err)
				}
			}
		}

		for _, num := range phones {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := hooks.sendSMS(ctx, num, smsText)
			cancel()
			if err != nil {
				log.Printf("notifications: SMS dispatch failed (%s -> %s): %v", cat, num, err)
			}
		}
	}

	if hooks.sync {
		deliver()
	} else {
		go deliver()
	}
}

func resolveOwnerDisplayName(userID string) string {
	if database.DB == nil || userID == "" {
		return "A Limitless Hoops account holder"
	}
	var user models.User
	if err := database.DB.Preload("Emails").First(&user, "id = ?", userID).Error; err == nil {
		full := strings.TrimSpace(user.FirstName + " " + user.LastName)
		if full != "" {
			return full
		}
		for _, em := range user.Emails {
			if em.IsPrimary && strings.TrimSpace(em.Email) != "" {
				return strings.TrimSpace(em.Email)
			}
		}
	}
	return "A Limitless Hoops account holder"
}

// notifyHouseholdContactDesignation sends a courteous confirmation directly to
// an adult household contact when newly designated as an Emergency or Recovery Contact,
// respecting their receive_email / verified receive_sms preferences.
func notifyHouseholdContactDesignation(ownerID string, contact models.HouseholdContact, roleSummary string) {
	if contact.ID == "" || (!contact.ReceiveEmail && !contact.ReceiveSMS) {
		return
	}
	emailAddr := strings.ToLower(strings.TrimSpace(contact.Email))
	phoneNum := strings.TrimSpace(contact.Phone)
	sendEmail := contact.ReceiveEmail && emailAddr != ""
	sendPhone := contact.ReceiveSMS && contact.PhoneVerified && phoneNum != ""
	if !sendEmail && !sendPhone {
		return
	}

	ownerName := resolveOwnerDisplayName(ownerID)
	ctaURL := buildActionURL("/auth/login")
	hooks := activeNotifyHooks

	deliver := func() {
		if sendEmail {
			if err := hooks.sendContactDesignationEmail(emailAddr, ownerName, roleSummary, ctaURL); err != nil {
				if err == lhmail.ErrNotConfigured {
					log.Printf("[mail:mock] household_designation to=%s role=%q", emailAddr, roleSummary)
				} else {
					log.Printf("notifications: contact designation email failed (%s): %v", emailAddr, err)
				}
			}
		}
		if sendPhone {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			body := "Limitless Hoops: " + ownerName + " listed you as a " + roleSummary + " for their household."
			err := hooks.sendSMS(ctx, phoneNum, body)
			cancel()
			if err != nil {
				log.Printf("notifications: contact designation SMS failed (%s): %v", phoneNum, err)
			}
		}
	}

	if hooks.sync {
		deliver()
	} else {
		go deliver()
	}
}
