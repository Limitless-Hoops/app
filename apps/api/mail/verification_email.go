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
	PurposeLogin         VerificationPurpose = "login"
	PurposeOnboarding    VerificationPurpose = "onboarding"
	PurposeContactVerify VerificationPurpose = "contact_verify"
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
		recipientRow = fmt.Sprintf(`
                      <tr>
                        <td style="padding-bottom:14px;">
                          <span style="display:inline-block;padding:4px 10px;border-radius:999px;background-color:#27272A;border:1px solid #3F3F46;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:12px;color:#E4E4E7;">
                            Prepared for <strong style="color:#FFFFFF;font-weight:600;">%s</strong>
                          </span>
                        </td>
                      </tr>`, escapedRecipient)
	}

	ctaBlock := ""
	if verifyURL != "" && copySpec.CTALabel != "" {
		escapedURL := html.EscapeString(verifyURL)
		escapedCTA := html.EscapeString(copySpec.CTALabel)
		ctaBlock = fmt.Sprintf(`
                      <tr>
                        <td align="center" style="padding-top:22px;">
                          <a href="%s" target="_blank" rel="noopener noreferrer" style="display:inline-block;padding:13px 26px;background-color:#990000;border:1px solid #B91C1C;border-radius:10px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:14px;font-weight:600;color:#FFFFFF;text-decoration:none;letter-spacing:0.2px;">
                            %s &#8594;
                          </a>
                        </td>
                      </tr>`, escapedURL, escapedCTA)
	}

	htmlBody = fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <meta name="color-scheme" content="dark" />
  <meta name="supported-color-schemes" content="dark" />
  <title>%s</title>
</head>
<body style="margin:0;padding:0;background-color:#09090B;color:#F4F4F5;-webkit-font-smoothing:antialiased;">
  <div style="display:none;max-height:0;overflow:hidden;opacity:0;color:transparent;">
    Your Limitless Hoops code is %s (expires in 10 minutes).
  </div>
  <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%" style="background-color:#09090B;padding:32px 16px;">
    <tr>
      <td align="center">
        <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%" style="max-width:560px;background-color:#18181B;border:1px solid #27272A;border-radius:16px;overflow:hidden;">
          <!-- Crimson Arena Top Accent -->
          <tr>
            <td style="height:4px;background-color:#990000;font-size:0;line-height:0;">&nbsp;</td>
          </tr>

          <!-- Hero Header with Inline CID Brand Logo -->
          <tr>
            <td style="background-color:#111114;padding:24px 28px;border-bottom:1px solid #27272A;">
              <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%">
                <tr>
                  <td align="left" valign="middle">
                    <img src="cid:%s" alt="Limitless Hoops" width="168" style="display:block;height:auto;max-width:168px;border:0;" />
                  </td>
                  <td align="right" valign="middle">
                    <span style="display:inline-block;padding:5px 10px;border-radius:6px;background-color:#3B0D0C;border:1px solid #7F1D1D;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:10px;font-weight:700;letter-spacing:1.2px;color:#FCA5A5;">
                      %s
                    </span>
                  </td>
                </tr>
              </table>
            </td>
          </tr>

          <!-- Main Card Body -->
          <tr>
            <td style="padding:28px 28px 26px 28px;">
              <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%">
                %s
                <tr>
                  <td style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:22px;font-weight:700;line-height:1.25;color:#FFFFFF;padding-bottom:8px;">
                    %s
                  </td>
                </tr>
                <tr>
                  <td style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:14px;line-height:1.6;color:#A1A1AA;padding-bottom:22px;">
                    %s
                  </td>
                </tr>

                <!-- Scoreboard OTP Code Readout -->
                <tr>
                  <td>
                    <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%%" style="background-color:#09090B;border:1px solid #27272A;border-radius:12px;overflow:hidden;">
                      <tr>
                        <td style="height:3px;background-color:#990000;font-size:0;line-height:0;">&nbsp;</td>
                      </tr>
                      <tr>
                        <td align="center" style="padding:22px 16px;">
                          <div style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:10px;font-weight:700;letter-spacing:1.6px;color:#71717A;padding-bottom:10px;">
                            6-DIGIT VERIFICATION CODE
                          </div>
                          <div style="font-family:'SFMono-Regular',Consolas,'Liberation Mono',Menlo,monospace;font-size:36px;font-weight:800;letter-spacing:10px;color:#FFFFFF;line-height:1.15;padding-left:10px;">
                            <span style="user-select:all;-webkit-user-select:all;">%s</span>
                          </div>
                          <div style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:12px;color:#71717A;padding-top:12px;">
                            Expires in <strong style="color:#D4D4D8;font-weight:600;">10 minutes</strong> &bull; Valid for one-time use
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
                    <div style="padding:12px 14px;border-radius:10px;background-color:#141417;border:1px solid #27272A;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:12px;line-height:1.5;color:#71717A;">
                      Didn&rsquo;t request this code? You can safely ignore this email &mdash; no changes will be made to your account.
                    </div>
                  </td>
                </tr>
              </table>
            </td>
          </tr>

          <!-- Branded Footer -->
          <tr>
            <td style="background-color:#111114;padding:18px 28px;border-top:1px solid #27272A;text-align:center;">
              <div style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:11px;font-weight:700;letter-spacing:1.4px;color:#D4D4D8;">
                LIMITLESS HOOPS &bull; <span style="color:#EF4444;">BE YOUR OWN HERO</span>
              </div>
              <div style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:11px;color:#52525B;padding-top:4px;">
                Youth Basketball &amp; Household Portal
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
		escapedBadge,
		recipientRow,
		escapedHeadline,
		escapedLead,
		escapedCode,
		ctaBlock,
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
