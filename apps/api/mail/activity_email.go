package mail

import (
	"fmt"
	"html"
	"strings"
)

func sendArenaCategoryEmail(
	to, subject, badge, headline, lead, detailHTML, textDetail, ctaLabel, ctaURL, footerNote string,
) error {
	textBody, htmlBody, attachments := renderArenaActionEmail(
		subject,
		badge,
		headline,
		lead,
		detailHTML,
		ctaLabel,
		ctaURL,
		footerNote,
	)
	if strings.TrimSpace(textDetail) != "" {
		textBody += "\n" + textDetail + "\n"
	}
	if strings.TrimSpace(ctaURL) != "" {
		textBody += "\nReview in Account Settings: " + ctaURL + "\n"
	}
	textBody += "\n" + footerNote + "\n"
	return SendWithAttachments(to, subject, textBody, htmlBody, attachments...)
}

// SendAccountSecurityEventEmail delivers a security or account activity email
// honoring the dark Arena template used across Limitless Hoops notifications.
func SendAccountSecurityEventEmail(to, title, detail, ctaURL string) error {
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		cleanTitle = "Account Security Activity"
	}
	subject := "Limitless Hoops Security Alert — " + cleanTitle
	lead := "Important account or security activity occurred on your Limitless Hoops household profile."
	detailHTML := fmt.Sprintf(`<span style="color:#E4E4E7;">%s</span>`, html.EscapeString(detail))
	footerNote := "If you did not initiate this change, open Login & Security right away to review connected sign-in methods."
	return sendArenaCategoryEmail(
		to,
		subject,
		"SECURITY ALERT",
		cleanTitle,
		lead,
		detailHTML,
		detail,
		"Review Security Settings",
		ctaURL,
		footerNote,
	)
}

// SendBillingNoticeEmail delivers a Stripe subscription, invoice, or payment
// notice to opted-in household billing recipients.
func SendBillingNoticeEmail(to, title, detail, ctaURL string) error {
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		cleanTitle = "Billing & Membership Update"
	}
	subject := "Limitless Hoops Billing — " + cleanTitle
	lead := "Here is an update on your Limitless Hoops membership and billing status."
	detailHTML := fmt.Sprintf(`<span style="color:#E4E4E7;">%s</span>`, html.EscapeString(detail))
	footerNote := "You are receiving this message because this email is enabled for Billing notifications."
	return sendArenaCategoryEmail(
		to,
		subject,
		"BILLING NOTICE",
		cleanTitle,
		lead,
		detailHTML,
		detail,
		"Manage Subscription & Billing",
		ctaURL,
		footerNote,
	)
}

// SendHouseholdContactDesignationEmail notifies an adult household contact when
// an account owner designates them as a Recovery Contact or Emergency Contact.
func SendHouseholdContactDesignationEmail(to, ownerName, roleSummary, ctaURL string) error {
	cleanOwner := strings.TrimSpace(ownerName)
	if cleanOwner == "" {
		cleanOwner = "A Limitless Hoops account holder"
	}
	cleanRole := strings.TrimSpace(roleSummary)
	if cleanRole == "" {
		cleanRole = "trusted household contact"
	}
	subject := fmt.Sprintf("Limitless Hoops — %s listed you as a %s", cleanOwner, cleanRole)
	lead := fmt.Sprintf("%s designated your contact information for their Limitless Hoops household.", cleanOwner)
	textDetail := fmt.Sprintf("Role: %s. No action is needed right now; you may be contacted in accordance with your role.", cleanRole)
	detailHTML := fmt.Sprintf(
		`<strong style="color:#FFFFFF;">Account Holder:</strong> %s<br/>`+
			`<strong style="color:#FFFFFF;">Designated Role:</strong> %s<br/>`+
			`<span style="color:#D4D4D8;">No password or sign-in is required on your end unless they request help or an emergency arises.</span>`,
		html.EscapeString(cleanOwner),
		html.EscapeString(cleanRole),
	)
	footerNote := "If you believe this designation was added by mistake, please reach out to the account holder or Limitless Hoops support."
	return sendArenaCategoryEmail(
		to,
		subject,
		"HOUSEHOLD NOTICE",
		"You Were Added as a Trusted Contact",
		lead,
		detailHTML,
		textDetail,
		"Visit Limitless Hoops",
		ctaURL,
		footerNote,
	)
}
