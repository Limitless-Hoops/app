package mail

import (
	_ "embed"
	"fmt"
	"html"
	"strings"
)

//go:embed assets/logo.png
var logoPNG []byte

const logoContentID = "lh-logo"

// VerificationPurpose identifies why a 6-digit verification code was issued so
// emails render context-aware subjects, badges, headlines, and actions.
type VerificationPurpose string

const (
	PurposeLogin          VerificationPurpose = "login"
	PurposeOnboarding     VerificationPurpose = "onboarding"
	PurposeContactVerify  VerificationPurpose = "contact_verify"
	PurposeRecoveryBackup VerificationPurpose = "recovery_backup"
)

// VerificationEmailData holds personalization fields for a verification email.
type VerificationEmailData struct {
	RecipientEmail string
	Code           string
	Purpose        VerificationPurpose
	VerifyURL      string
}

type emailCopy struct {
	Subject  string
	Badge    string
	Headline string
	Lead     string
	CTALabel string
}

func copyForPurpose(p VerificationPurpose) emailCopy {
	switch p {
	case PurposeLogin:
		return emailCopy{
			Subject:  "Your Limitless Hoops Sign-In Code",
			Badge:    "SIGN-IN CODE",
			Headline: "Step Back on the Court",
			Lead:     "Enter this 6-digit verification code to sign in to your Limitless Hoops household portal.",
			CTALabel: "Open Verification Page",
		}
	case PurposeOnboarding:
		return emailCopy{
			Subject:  "Verify Your Limitless Hoops Email",
			Badge:    "EMAIL VERIFICATION",
			Headline: "Confirm Your Parent Email",
			Lead:     "You're one step away from finishing your household setup. Enter this code to verify your email address for receipts and alerts.",
			CTALabel: "",
		}
	case PurposeRecoveryBackup:
		return emailCopy{
			Subject:  "Limitless Hoops Account Recovery Code",
			Badge:    "ACCOUNT RECOVERY",
			Headline: "Verify Backup Recovery Channel",
			Lead:     "Someone initiated account recovery using this verified backup channel. Share or enter this 6-digit code along with the account owner's date of birth to continue.",
			CTALabel: "",
		}
	default:
		return emailCopy{
			Subject:  "Confirm Your Email Address — Limitless Hoops",
			Badge:    "SECURITY CHECK",
			Headline: "Verify This Email Address",
			Lead:     "Enter the 6-digit code below to confirm this email address on your Limitless Hoops account.",
			CTALabel: "",
		}
	}
}

func blendInline(content string) string {
	return `<span class="gmail-blend-screen" style="display:inline-block;"><span class="gmail-blend-difference" style="display:inline-block;">` + content + `</span></span>`
}

func blendBlock(content string) string {
	return `<div class="gmail-blend-screen"><div class="gmail-blend-difference">` + content + `</div></div>`
}

// BuildVerificationEmail renders the branded Hybrid Arena HTML & plaintext
// verification email along with the CID-embedded Limitless Hoops logo PNG.
func BuildVerificationEmail(data VerificationEmailData) (subject, textBody, htmlBody string, attachments []InlineAttachment) {
	copySpec := copyForPurpose(data.Purpose)
	subject = copySpec.Subject

	recipient := strings.TrimSpace(data.RecipientEmail)
	code := strings.TrimSpace(data.Code)
	verifyURL := strings.TrimSpace(data.VerifyURL)

	var textBuf strings.Builder
	textBuf.WriteString("LIMITLESS HOOPS — BE YOUR OWN HERO\n")
	textBuf.WriteString("=================================\n\n")
	textBuf.WriteString(copySpec.Headline + "\n\n")
	textBuf.WriteString(copySpec.Lead + "\n\n")
	if recipient != "" {
		textBuf.WriteString("Account email: " + recipient + "\n")
	}
	textBuf.WriteString("Your 6-digit verification code: " + code + "\n")
	textBuf.WriteString("Expires in 10 minutes (one-time use).\n")
	if verifyURL != "" && copySpec.CTALabel != "" {
		textBuf.WriteString("\n" + copySpec.CTALabel + ": " + verifyURL + "\n")
	}
	textBuf.WriteString("\nDidn't request this code? You can safely ignore this email — your account stays secure.\n")
	textBody = textBuf.String()

	escapedRecipient := html.EscapeString(recipient)
	escapedCode := html.EscapeString(code)
	escapedBadge := html.EscapeString(copySpec.Badge)
	escapedHeadline := html.EscapeString(copySpec.Headline)
	escapedLead := html.EscapeString(copySpec.Lead)

	recipientRow := ""
	if escapedRecipient != "" {
		recipientPill := blendInline(fmt.Sprintf(
			`<span style="color:#D4D4D8;">Prepared for </span><strong style="color:#FFFFFF;font-weight:600;text-decoration:none;">%s</strong>`,
			escapedRecipient,
		))
		recipientRow = fmt.Sprintf(`
                      <tr>
                        <td style="padding-bottom:14px;">
                          <span style="display:inline-block;padding:5px 12px;border-radius:999px;background-color:#27272A;background-image:linear-gradient(#27272A,#27272A);border:1px solid #3F3F46;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:12px;color:#E4E4E7;">
                            %s
                          </span>
                        </td>
                      </tr>`, recipientPill)
	}

	ctaBlock := ""
	if verifyURL != "" && copySpec.CTALabel != "" {
		escapedURL := html.EscapeString(verifyURL)
		escapedCTA := html.EscapeString(copySpec.CTALabel)
		ctaBlock = fmt.Sprintf(`
                      <tr>
                        <td align="center" style="padding-top:22px;">
                          <a href="%s" target="_blank" rel="noopener noreferrer" style="display:inline-block;padding:13px 26px;background-color:#990000;background-image:linear-gradient(#990000,#990000);border:1px solid #B91C1C;border-radius:10px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:14px;font-weight:600;color:#FFFFFF;text-decoration:none;letter-spacing:0.2px;">
                            %s
                          </a>
                        </td>
                      </tr>`, escapedURL, blendInline(fmt.Sprintf(`<span style="color:#FFFFFF;">%s &#8594;</span>`, escapedCTA)))
	}

	htmlBody = fmt.Sprintf(`<!DOCTYPE html>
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
    @media (prefers-color-scheme: dark) {
      .lh-outer { background-color: #09090B !important; }
      .lh-card { background-color: #18181B !important; border-color: #27272A !important; }
      .lh-hero, .lh-footer { background-color: #111114 !important; }
      .lh-scoreboard { background-color: #09090B !important; }
      .lh-white { color: #FFFFFF !important; }
      .lh-muted { color: #D4D4D8 !important; }
    }
    /* Prevent Gmail iOS/Android dark mode from inverting light text to dark */
    u + .body .gmail-blend-screen { background: #000000; mix-blend-mode: screen; }
    u + .body .gmail-blend-difference { background: #000000; mix-blend-mode: difference; }
    [data-ogsc] .lh-outer { background-color: #09090B !important; }
    [data-ogsc] .lh-card { background-color: #18181B !important; }
    [data-ogsc] .lh-white { color: #FFFFFF !important; }
  </style>
</head>
<body class="body lh-outer" bgcolor="#09090B" style="margin:0;padding:0;background-color:#09090B;background-image:linear-gradient(#09090B,#09090B);color:#F4F4F5;-webkit-font-smoothing:antialiased;">
  <div style="display:none;max-height:0;overflow:hidden;opacity:0;color:transparent;">
    Your Limitless Hoops code is %s (expires in 10 minutes).
  </div>
  <table class="lh-outer" role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%" bgcolor="#09090B" style="background-color:#09090B;background-image:linear-gradient(#09090B,#09090B);padding:32px 16px;">
    <tr>
      <td align="center" bgcolor="#09090B" style="background-color:#09090B;background-image:linear-gradient(#09090B,#09090B);">
        <table class="lh-card" role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%" bgcolor="#18181B" style="max-width:560px;background-color:#18181B;background-image:linear-gradient(#18181B,#18181B);border:1px solid #3F3F46;border-radius:16px;overflow:hidden;">
          <!-- Crimson Arena Top Accent -->
          <tr>
            <td bgcolor="#990000" style="height:4px;background-color:#990000;background-image:linear-gradient(#990000,#990000);font-size:0;line-height:0;">&nbsp;</td>
          </tr>

          <!-- Hero Header with Inline White-on-Black LH Mark -->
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

          <!-- Main Card Body -->
          <tr>
            <td bgcolor="#18181B" style="background-color:#18181B;background-image:linear-gradient(#18181B,#18181B);padding:28px 24px 26px 24px;">
              <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%">
                %s
                <tr>
                  <td class="lh-white" style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:22px;font-weight:700;line-height:1.25;color:#FFFFFF;padding-bottom:8px;">
                    %s
                  </td>
                </tr>
                <tr>
                  <td class="lh-muted" style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:14px;line-height:1.6;color:#D4D4D8;padding-bottom:22px;">
                    %s
                  </td>
                </tr>

                <!-- Scoreboard OTP Code Readout -->
                <tr>
                  <td>
                    <table class="lh-scoreboard" role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%" bgcolor="#09090B" style="background-color:#09090B;background-image:linear-gradient(#09090B,#09090B);border:1px solid #3F3F46;border-radius:12px;overflow:hidden;">
                      <tr>
                        <td bgcolor="#990000" style="height:3px;background-color:#990000;background-image:linear-gradient(#990000,#990000);font-size:0;line-height:0;">&nbsp;</td>
                      </tr>
                      <tr>
                        <td align="center" bgcolor="#09090B" style="background-color:#09090B;background-image:linear-gradient(#09090B,#09090B);padding:22px 16px;">
                          <div style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:10px;font-weight:700;letter-spacing:1.6px;color:#D4D4D8;padding-bottom:10px;">
                            %s
                          </div>
                          <div class="lh-white" style="font-family:'SFMono-Regular',Consolas,'Liberation Mono',Menlo,monospace;font-size:36px;font-weight:800;letter-spacing:10px;color:#FFFFFF;line-height:1.15;padding-left:10px;">
                            %s
                          </div>
                          <div style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:12px;color:#D4D4D8;padding-top:12px;">
                            %s
                          </div>
                        </td>
                      </tr>
                    </table>
                  </td>
                </tr>

                %s

                <!-- Security Note -->
                <tr>
                  <td style="padding-top:24px;">
                    <div style="padding:12px 14px;border-radius:10px;background-color:#111114;background-image:linear-gradient(#111114,#111114);border:1px solid #3F3F46;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:12px;line-height:1.5;color:#D4D4D8;">
                      %s
                    </div>
                  </td>
                </tr>
              </table>
            </td>
          </tr>

          <!-- Branded Footer (Company Name & Motto Only) -->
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
		html.EscapeString(copySpec.Subject),
		escapedCode,
		logoContentID,
		blendInline(`<span class="lh-white" style="color:#FFFFFF;">LIMITLESS</span>`),
		blendInline(fmt.Sprintf(`<span style="color:#FFFFFF;">%s</span>`, escapedBadge)),
		recipientRow,
		blendBlock(escapedHeadline),
		blendBlock(fmt.Sprintf(`<span style="color:#D4D4D8;">%s</span>`, escapedLead)),
		blendInline(`<span style="color:#D4D4D8;">6-DIGIT VERIFICATION CODE</span>`),
		blendInline(fmt.Sprintf(`<span style="user-select:all;-webkit-user-select:all;color:#FFFFFF;">%s</span>`, escapedCode)),
		blendInline(`<span style="color:#D4D4D8;">Expires in <strong style="color:#FFFFFF;font-weight:600;">10 minutes</strong> &bull; Valid for one-time use</span>`),
		ctaBlock,
		blendBlock(`<span style="color:#D4D4D8;">Didn&rsquo;t request this code? You can safely ignore this email &mdash; no changes will be made to your account.</span>`),
		blendInline(`<span style="color:#FFFFFF;">LIMITLESS HOOPS &bull; BE YOUR OWN</span>`),
	)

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

	return subject, textBody, htmlBody, attachments
}

// SendVerificationEmail sends a branded, context-aware verification code email.
func SendVerificationEmail(data VerificationEmailData) error {
	subject, textBody, htmlBody, attachments := BuildVerificationEmail(data)
	return SendWithAttachments(data.RecipientEmail, subject, textBody, htmlBody, attachments...)
}
