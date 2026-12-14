package mail

import (
	"fmt"
	"html"
	"strings"
)

func renderArenaActionEmail(subject, badge, headline, lead, bodyHTML, ctaLabel, ctaURL, footerNote string) (string, string, []InlineAttachment) {
	escapedSubject := html.EscapeString(subject)
	escapedBadge := html.EscapeString(badge)
	escapedHeadline := html.EscapeString(headline)
	escapedLead := html.EscapeString(lead)
	escapedFooterNote := html.EscapeString(footerNote)

	ctaBlock := ""
	if strings.TrimSpace(ctaURL) != "" && strings.TrimSpace(ctaLabel) != "" {
		ctaBlock = fmt.Sprintf(`
                      <tr>
                        <td align="center" style="padding-top:22px;">
                          <a href="%s" target="_blank" rel="noopener noreferrer" style="display:inline-block;padding:13px 26px;background-color:#990000;background-image:linear-gradient(#990000,#990000);border:1px solid #B91C1C;border-radius:10px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:14px;font-weight:600;color:#FFFFFF;text-decoration:none;letter-spacing:0.2px;">
                            %s
                          </a>
                        </td>
                      </tr>`, html.EscapeString(ctaURL), blendInline(fmt.Sprintf(`<span style="color:#FFFFFF;">%s &#8594;</span>`, html.EscapeString(ctaLabel))))
	}

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <meta name="color-scheme" content="dark only" />
  <meta name="supported-color-schemes" content="dark only" />
  <title>%s</title>
  <style>
    :root { color-scheme: dark only; supported-color-schemes: dark only; }
    a[x-apple-data-detectors] { color: #FFFFFF !important; text-decoration: none !important; }
    u + .body .gmail-blend-screen { background: #000000; mix-blend-mode: screen; }
    u + .body .gmail-blend-difference { background: #000000; mix-blend-mode: difference; }
  </style>
</head>
<body class="body lh-outer" bgcolor="#09090B" style="margin:0;padding:0;background-color:#09090B;background-image:linear-gradient(#09090B,#09090B);color:#F4F4F5;-webkit-font-smoothing:antialiased;">
  <table class="lh-outer" role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%" bgcolor="#09090B" style="background-color:#09090B;background-image:linear-gradient(#09090B,#09090B);padding:32px 16px;">
    <tr>
      <td align="center" bgcolor="#09090B" style="background-color:#09090B;background-image:linear-gradient(#09090B,#09090B);">
        <table class="lh-card" role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%" bgcolor="#18181B" style="max-width:560px;background-color:#18181B;background-image:linear-gradient(#18181B,#18181B);border:1px solid #3F3F46;border-radius:16px;overflow:hidden;">
          <tr>
            <td bgcolor="#990000" style="height:4px;background-color:#990000;background-image:linear-gradient(#990000,#990000);font-size:0;line-height:0;">&nbsp;</td>
          </tr>
          <tr>
            <td class="lh-hero" bgcolor="#111114" style="background-color:#111114;background-image:linear-gradient(#111114,#111114);padding:22px 24px;border-bottom:1px solid #27272A;">
              <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%">
                <tr>
                  <td align="left" valign="middle">
                    <table role="presentation" cellpadding="0" cellspacing="0" border="0">
                      <tr>
                        <td valign="middle" bgcolor="#000000" style="background-color:#000000;background-image:linear-gradient(#000000,#000000);border:1px solid #3F3F46;border-radius:8px;padding:4px;">
                          <img src="cid:%s" alt="LH" width="28" height="28" style="display:block;width:28px;height:28px;border:0;" />
                        </td>
                        <td valign="middle" style="padding-left:10px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:15px;font-weight:800;letter-spacing:1.2px;color:#FFFFFF;white-space:nowrap;">
                          %s <span style="color:#F87171;">HOOPS</span>
                        </td>
                      </tr>
                    </table>
                  </td>
                  <td align="right" valign="middle">
                    <span style="display:inline-block;padding:5px 10px;border-radius:6px;background-color:#5C0F0F;background-image:linear-gradient(#5C0F0F,#5C0F0F);border:1px solid #991B1B;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:10px;font-weight:700;letter-spacing:1.1px;color:#FFFFFF;white-space:nowrap;">
                      %s
                    </span>
                  </td>
                </tr>
              </table>
            </td>
          </tr>
          <tr>
            <td bgcolor="#18181B" style="background-color:#18181B;background-image:linear-gradient(#18181B,#18181B);padding:28px 24px 26px 24px;">
              <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%">
                <tr>
                  <td class="lh-white" style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:22px;font-weight:700;line-height:1.25;color:#FFFFFF;padding-bottom:8px;">
                    %s
                  </td>
                </tr>
                <tr>
                  <td class="lh-muted" style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:14px;line-height:1.6;color:#D4D4D8;padding-bottom:16px;">
                    %s
                  </td>
                </tr>
                <tr>
                  <td>
                    <div style="padding:14px 16px;border-radius:10px;background-color:#09090B;background-image:linear-gradient(#09090B,#09090B);border:1px solid #3F3F46;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:13px;line-height:1.6;color:#E4E4E7;">
                      %s
                    </div>
                  </td>
                </tr>
                %s
                <tr>
                  <td style="padding-top:20px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:12px;line-height:1.5;color:#A1A1AA;">
                    %s
                  </td>
                </tr>
              </table>
            </td>
          </tr>
          <tr>
            <td class="lh-footer" bgcolor="#111114" style="background-color:#111114;background-image:linear-gradient(#111114,#111114);padding:18px 24px;border-top:1px solid #27272A;text-align:center;">
              <div style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:11px;font-weight:700;letter-spacing:1.4px;color:#FFFFFF;">
                %s <span style="color:#F87171;">HERO</span><span style="color:#F87171;font-size:18px;line-height:0.6;font-weight:900;">.</span>
              </div>
            </td>
          </tr>
        </table>
      </td>
    </tr>
  </table>
</body>
</html>`,
		escapedSubject,
		logoContentID,
		blendInline(`<span class="lh-white" style="color:#FFFFFF;">LIMITLESS</span>`),
		blendInline(fmt.Sprintf(`<span style="color:#FFFFFF;">%s</span>`, escapedBadge)),
		blendBlock(escapedHeadline),
		blendBlock(fmt.Sprintf(`<span style="color:#D4D4D8;">%s</span>`, escapedLead)),
		bodyHTML,
		ctaBlock,
		blendBlock(fmt.Sprintf(`<span style="color:#A1A1AA;">%s</span>`, escapedFooterNote)),
		blendInline(`<span style="color:#FFFFFF;">LIMITLESS HOOPS &bull; BE YOUR OWN</span>`),
	)

	var attachments []InlineAttachment
	if len(logoPNG) > 0 {
		attachments = []InlineAttachment{
			{
				ContentID:   logoContentID,
				ContentType: "image/png",
				Filename:    "limitless-hoops-logo.png",
				Data:        logoPNG,
			},
		}
	}
	return fmt.Sprintf("LIMITLESS HOOPS — %s\n\n%s\n", badge, lead), htmlBody, attachments
}

// SendRecoverySecurityAlertEmail alerts existing account emails when account
// recovery actions occur (recovery sign-in, session revocation, or code rotation).
func SendRecoverySecurityAlertEmail(to, detail string) error {
	subject := "Limitless Hoops Security Alert — Account Recovery Activity"
	lead := "Important security activity occurred on your Limitless Hoops household account."
	bodyHTML := fmt.Sprintf(`<span style="color:#E4E4E7;">%s</span>`, html.EscapeString(detail))
	footerNote := "If you did not initiate this action, please contact Limitless Hoops support immediately."
	textBody, htmlBody, attachments := renderArenaActionEmail(
		subject,
		"SECURITY ALERT",
		"Account Recovery Activity",
		lead,
		bodyHTML,
		"",
		"",
		footerNote,
	)
	textBody += "\n" + detail + "\n\n" + footerNote + "\n"
	return SendWithAttachments(to, subject, textBody, htmlBody, attachments...)
}

// SendRecoveryStaffNoticeEmail notifies support staff when a parent submits a
// Tier 3 manual recovery ticket.
func SendRecoveryStaffNoticeEmail(supportEmail, ticketID, claimedName, oldIdentifier, newEmail string) error {
	subject := fmt.Sprintf("[Action Required] Account Recovery Ticket %s", ticketID)
	lead := "A user submitted a staff-assisted account recovery request."
	bodyHTML := fmt.Sprintf(
		`<strong style="color:#FFFFFF;">Ticket ID:</strong> %s<br/>`+
			`<strong style="color:#FFFFFF;">Claimed Name:</strong> %s<br/>`+
			`<strong style="color:#FFFFFF;">Previous Contact:</strong> %s<br/>`+
			`<strong style="color:#FFFFFF;">Requested New Email:</strong> %s`,
		html.EscapeString(ticketID),
		html.EscapeString(claimedName),
		html.EscapeString(oldIdentifier),
		html.EscapeString(newEmail),
	)
	footerNote := fmt.Sprintf("Review via `make recovery-list` and approve with `make recovery-approve ID=%s` after verifying household identity.", ticketID)
	textBody, htmlBody, attachments := renderArenaActionEmail(
		subject,
		"STAFF RECOVERY",
		"New Account Recovery Request",
		lead,
		bodyHTML,
		"",
		"",
		footerNote,
	)
	textBody += fmt.Sprintf("\nTicket ID: %s\nName: %s\nOld Contact: %s\nNew Email: %s\n", ticketID, claimedName, oldIdentifier, newEmail)
	return SendWithAttachments(supportEmail, subject, textBody, htmlBody, attachments...)
}

// SendRecoveryApprovedEmail sends the single-use 24h recovery link to the
// requester's verified new email after staff approves a Tier 3 ticket.
func SendRecoveryApprovedEmail(to, recoverURL string) error {
	subject := "Complete Your Limitless Hoops Account Recovery"
	lead := "Our support team verified your recovery request. Use the single-use link below within 24 hours to restore access and set your primary login email."
	bodyHTML := `<span style="color:#E4E4E7;">Once you open this link, all older sessions on your account will be signed out for your protection.</span>`
	footerNote := "This link expires in 24 hours and can only be used once."
	textBody, htmlBody, attachments := renderArenaActionEmail(
		subject,
		"RECOVERY APPROVED",
		"Restore Access to Your Account",
		lead,
		bodyHTML,
		"Complete Account Recovery",
		recoverURL,
		footerNote,
	)
	textBody += "\nComplete Account Recovery: " + recoverURL + "\n\n" + footerNote + "\n"
	return SendWithAttachments(to, subject, textBody, htmlBody, attachments...)
}
