package mail

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
)

const (
	defaultPort    = "587"
	defaultFrom    = "Limitless Hoops <noreply@limitlesshoops.com>"
	defaultTLSMode = "auto"
	smtpTimeout    = 15 * time.Second
)

// ErrNotConfigured is returned when SMTP_HOST is unset.
var ErrNotConfigured = errors.New("mail: SMTP_HOST is not configured")

// Config holds SMTP delivery settings.
type Config struct {
	Host    string
	Port    string
	User    string
	Pass    string
	From    string
	TLSMode string // auto | implicit | starttls | strict | none
}

// LoadConfigFromEnv reads SMTP settings from environment variables.
func LoadConfigFromEnv() Config {
	port := strings.TrimSpace(os.Getenv("SMTP_PORT"))
	if port == "" {
		port = defaultPort
	}
	from := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if from == "" {
		from = defaultFrom
	}
	tlsMode := strings.ToLower(strings.TrimSpace(os.Getenv("SMTP_TLS")))
	if tlsMode == "" {
		tlsMode = defaultTLSMode
	}
	return Config{
		Host:    strings.TrimSpace(os.Getenv("SMTP_HOST")),
		Port:    port,
		User:    strings.TrimSpace(os.Getenv("SMTP_USER")),
		Pass:    os.Getenv("SMTP_PASS"),
		From:    from,
		TLSMode: tlsMode,
	}
}

// IsConfigured reports whether an SMTP host is configured in the environment.
func IsConfigured() bool {
	return strings.TrimSpace(os.Getenv("SMTP_HOST")) != ""
}

// InlineAttachment represents a binary asset embedded inline via Content-ID (cid:).
type InlineAttachment struct {
	ContentID   string
	ContentType string
	Filename    string
	Data        []byte
}

// Send delivers an email using SMTP configuration loaded from environment variables.
func Send(to, subject, textBody, htmlBody string) error {
	return SendWithConfigAndAttachments(LoadConfigFromEnv(), to, subject, textBody, htmlBody)
}

// SendWithAttachments delivers an email with inline CID attachments using env SMTP config.
func SendWithAttachments(to, subject, textBody, htmlBody string, attachments ...InlineAttachment) error {
	return SendWithConfigAndAttachments(LoadConfigFromEnv(), to, subject, textBody, htmlBody, attachments...)
}

// SendWithConfig delivers an RFC 5322 multipart/alternative email over SMTP.
func SendWithConfig(cfg Config, to, subject, textBody, htmlBody string) error {
	return SendWithConfigAndAttachments(cfg, to, subject, textBody, htmlBody)
}

// SendWithConfigAndAttachments delivers an RFC 5322 email supporting optional
// inline CID attachments wrapped in multipart/related.
func SendWithConfigAndAttachments(cfg Config, to, subject, textBody, htmlBody string, attachments ...InlineAttachment) error {
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return ErrNotConfigured
	}
	port := strings.TrimSpace(cfg.Port)
	if port == "" {
		port = defaultPort
	}
	fromRaw := strings.TrimSpace(cfg.From)
	if fromRaw == "" {
		fromRaw = defaultFrom
	}
	tlsMode := strings.ToLower(strings.TrimSpace(cfg.TLSMode))
	if tlsMode == "" {
		tlsMode = defaultTLSMode
	}

	if hasCRLF(to) || hasCRLF(fromRaw) || hasCRLF(subject) {
		return errors.New("mail: invalid header characters")
	}

	fromAddr, err := mail.ParseAddress(fromRaw)
	if err != nil {
		return fmt.Errorf("mail: invalid from address: %w", err)
	}
	toAddr, err := mail.ParseAddress(strings.TrimSpace(to))
	if err != nil {
		return fmt.Errorf("mail: invalid recipient address: %w", err)
	}

	addr := net.JoinHostPort(host, port)
	tlsCfg := &tls.Config{
		ServerName: host,
		MinVersion: tls.VersionTLS12,
	}

	var conn net.Conn
	implicitTLS := tlsMode == "implicit" || (tlsMode == "auto" && port == "465")
	if implicitTLS {
		dialer := &net.Dialer{Timeout: smtpTimeout}
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = net.DialTimeout("tcp", addr, smtpTimeout)
	}
	if err != nil {
		return fmt.Errorf("mail: dial %s: %w", addr, err)
	}
	defer conn.Close()

	if err := conn.SetDeadline(time.Now().Add(smtpTimeout)); err != nil {
		return fmt.Errorf("mail: set deadline: %w", err)
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("mail: create SMTP client: %w", err)
	}
	defer client.Close()

	if err := client.Hello("localhost"); err != nil {
		return fmt.Errorf("mail: EHLO/HELO: %w", err)
	}

	if !implicitTLS && tlsMode != "none" {
		supported, _ := client.Extension("STARTTLS")
		requireTLS := tlsMode == "starttls" || tlsMode == "strict"
		if supported {
			if err := client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("mail: STARTTLS: %w", err)
			}
		} else if requireTLS {
			return errors.New("mail: SMTP server does not support STARTTLS")
		}
	}

	if cfg.User != "" {
		auth := smtp.PlainAuth("", cfg.User, cfg.Pass, host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("mail: auth: %w", err)
		}
	}

	if err := client.Mail(fromAddr.Address); err != nil {
		return fmt.Errorf("mail: MAIL FROM: %w", err)
	}
	if err := client.Rcpt(toAddr.Address); err != nil {
		return fmt.Errorf("mail: RCPT TO: %w", err)
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("mail: DATA: %w", err)
	}
	msg, err := buildMessage(fromAddr, toAddr, subject, textBody, htmlBody, attachments...)
	if err != nil {
		_ = w.Close()
		return err
	}
	if _, err := w.Write(msg); err != nil {
		_ = w.Close()
		return fmt.Errorf("mail: write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail: close DATA: %w", err)
	}

	if err := client.Quit(); err != nil {
		return fmt.Errorf("mail: QUIT: %w", err)
	}
	return nil
}

func hasCRLF(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

func randomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func buildMessage(fromAddr, toAddr *mail.Address, subject, textBody, htmlBody string, attachments ...InlineAttachment) ([]byte, error) {
	altBoundary, err := randomHex(12)
	if err != nil {
		return nil, fmt.Errorf("mail: boundary entropy: %w", err)
	}
	msgIDHex, err := randomHex(12)
	if err != nil {
		return nil, fmt.Errorf("mail: message-id entropy: %w", err)
	}

	domain := "limitlesshoops.com"
	if parts := strings.SplitN(fromAddr.Address, "@", 2); len(parts) == 2 && parts[1] != "" {
		domain = parts[1]
	}

	var b bytes.Buffer
	writeHeader := func(k, v string) {
		b.WriteString(k)
		b.WriteString(": ")
		b.WriteString(v)
		b.WriteString("\r\n")
	}

	writeHeader("Date", time.Now().UTC().Format(time.RFC1123Z))
	writeHeader("From", fromAddr.String())
	writeHeader("To", toAddr.String())
	writeHeader("Subject", strings.TrimSpace(subject))
	writeHeader("Message-ID", fmt.Sprintf("<%s@%s>", msgIDHex, domain))
	writeHeader("MIME-Version", "1.0")

	var relBoundary string
	if len(attachments) > 0 {
		relBoundary, err = randomHex(12)
		if err != nil {
			return nil, fmt.Errorf("mail: related boundary entropy: %w", err)
		}
		writeHeader("Content-Type", fmt.Sprintf(`multipart/related; boundary="%s"`, relBoundary))
		b.WriteString("\r\n")
		b.WriteString("--" + relBoundary + "\r\n")
	}

	b.WriteString(fmt.Sprintf(`Content-Type: multipart/alternative; boundary="%s"`+"\r\n\r\n", altBoundary))

	b.WriteString("--" + altBoundary + "\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(normalizeCRLF(textBody))
	b.WriteString("\r\n")

	b.WriteString("--" + altBoundary + "\r\n")
	b.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(normalizeCRLF(htmlBody))
	b.WriteString("\r\n")

	b.WriteString("--" + altBoundary + "--\r\n")

	if len(attachments) > 0 {
		for _, att := range attachments {
			if len(att.Data) == 0 {
				continue
			}
			if hasCRLF(att.ContentID) || hasCRLF(att.ContentType) || hasCRLF(att.Filename) {
				return nil, errors.New("mail: invalid attachment header characters")
			}
			ct := strings.TrimSpace(att.ContentType)
			if ct == "" {
				ct = "application/octet-stream"
			}
			cid := strings.Trim(strings.TrimSpace(att.ContentID), "<>")
			b.WriteString("--" + relBoundary + "\r\n")
			b.WriteString(fmt.Sprintf("Content-Type: %s\r\n", ct))
			b.WriteString("Content-Transfer-Encoding: base64\r\n")
			if cid != "" {
				b.WriteString(fmt.Sprintf("Content-ID: <%s>\r\n", cid))
			}
			if att.Filename != "" {
				b.WriteString(fmt.Sprintf(`Content-Disposition: inline; filename="%s"`+"\r\n", strings.ReplaceAll(att.Filename, `"`, "")))
			} else {
				b.WriteString("Content-Disposition: inline\r\n")
			}
			b.WriteString("\r\n")
			writeWrappedBase64(&b, att.Data)
			b.WriteString("\r\n")
		}
		b.WriteString("--" + relBoundary + "--\r\n")
	}

	return b.Bytes(), nil
}

func writeWrappedBase64(b *bytes.Buffer, raw []byte) {
	encoded := base64.StdEncoding.EncodeToString(raw)
	const lineLen = 76
	for i := 0; i < len(encoded); i += lineLen {
		end := i + lineLen
		if end > len(encoded) {
			end = len(encoded)
		}
		b.WriteString(encoded[i:end])
		b.WriteString("\r\n")
	}
}

func normalizeCRLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}
