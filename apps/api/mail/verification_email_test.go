package mail

import (
	"bytes"
	netmail "net/mail"
	"strings"
	"testing"
)

func TestBuildVerificationEmailPurposesAndEscaping(t *testing.T) {
	subject, textBody, htmlBody, atts := BuildVerificationEmail(VerificationEmailData{
		RecipientEmail: "parent@example.com",
		Code:           "482910",
		Purpose:        PurposeLogin,
		VerifyURL:      "http://localhost:5173/auth/verify?id=parent%40example.com",
	})

	if !strings.Contains(subject, "Sign-In") {
		t.Fatalf("unexpected login subject: %q", subject)
	}
	if !strings.Contains(textBody, "482910") || !strings.Contains(textBody, "parent@example.com") {
		t.Fatalf("plaintext missing code or recipient: %s", textBody)
	}
	if !strings.Contains(htmlBody, "cid:lh-logo") || !strings.Contains(htmlBody, "482910") || !strings.Contains(htmlBody, "Open Verification Page") {
		t.Fatal("HTML missing logo cid, code, or CTA")
	}
	if len(atts) != 1 || atts[0].ContentID != "lh-logo" || len(atts[0].Data) == 0 {
		t.Fatalf("expected embedded PNG CID attachment, got %+v", atts)
	}

	// Verify onboarding & contact_verify omit login CTA and tailor copy.
	subOnb, _, htmlOnb, _ := BuildVerificationEmail(VerificationEmailData{
		RecipientEmail: "parent+<tag>@example.com",
		Code:           "111222",
		Purpose:        PurposeOnboarding,
	})
	if !strings.Contains(subOnb, "Verify Your Limitless Hoops Email") {
		t.Fatalf("unexpected onboarding subject: %q", subOnb)
	}
	if strings.Contains(htmlOnb, "<tag>") || !strings.Contains(htmlOnb, "&lt;tag&gt;") {
		t.Fatal("expected HTML escaping on recipient email")
	}
	if strings.Contains(htmlOnb, "Open Verification Page") {
		t.Fatal("onboarding email should not show login CTA")
	}
}

func TestBuildMessageWithInlineCIDAttachment(t *testing.T) {
	from := &netmail.Address{Name: "Limitless Hoops", Address: "noreply@limitlesshoops.com"}
	to := &netmail.Address{Address: "parent@example.com"}

	raw, err := buildMessage(
		from,
		to,
		"Your Code",
		"Plain text",
		"<html><img src=\"cid:lh-logo\"/></html>",
		InlineAttachment{
			ContentID:   "lh-logo",
			ContentType: "image/png",
			Filename:    "limitless-hoops-logo.png",
			Data:        []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A},
		},
	)
	if err != nil {
		t.Fatalf("buildMessage failed: %v", err)
	}

	msg := string(raw)
	if !strings.Contains(msg, "multipart/related;") || !strings.Contains(msg, "multipart/alternative;") {
		t.Fatal("expected multipart/related wrapping multipart/alternative")
	}
	if !strings.Contains(msg, "Content-ID: <lh-logo>") || !strings.Contains(msg, "Content-Transfer-Encoding: base64") {
		t.Fatal("expected inline CID base64 attachment headers")
	}
	if !bytes.Contains(raw, []byte("iVBORw0KGgo=")) {
		t.Fatal("expected base64 PNG header in MIME body")
	}
}
