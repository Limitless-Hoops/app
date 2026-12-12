package mail

import (
	"bufio"
	"errors"
	"net"
	"strings"
	"testing"
)

func TestSendWithConfigNotConfigured(t *testing.T) {
	err := SendWithConfig(Config{}, "parent@example.com", "Code", "123456", "<p>123456</p>")
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
}

func TestSendWithConfigRejectsHeaderInjection(t *testing.T) {
	cfg := Config{Host: "127.0.0.1", Port: "2525", TLSMode: "none"}

	if err := SendWithConfig(cfg, "victim@example.com\r\nBcc: evil@example.com", "Code", "hi", "<p>hi</p>"); err == nil {
		t.Fatal("expected error for CRLF in recipient")
	}
	if err := SendWithConfig(cfg, "victim@example.com", "Code\r\nBcc: evil@example.com", "hi", "<p>hi</p>"); err == nil {
		t.Fatal("expected error for CRLF in subject")
	}
}

func TestSendWithConfigFakeSMTPServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	type captured struct {
		mailFrom string
		rcptTo   string
		data     string
		quit     bool
		err      error
	}
	done := make(chan captured, 1)

	go func() {
		var res captured
		conn, err := ln.Accept()
		if err != nil {
			res.err = err
			done <- res
			return
		}
		defer conn.Close()

		writeLine := func(s string) {
			_, _ = conn.Write([]byte(s + "\r\n"))
		}
		writeLine("220 localhost ESMTP FakeSMTP")

		reader := bufio.NewReader(conn)
		inData := false
		var dataBuf strings.Builder

		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				res.err = err
				break
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					res.data = dataBuf.String()
					writeLine("250 2.0.0 OK queued")
					continue
				}
				dataBuf.WriteString(line)
				continue
			}

			trimmed := strings.TrimRight(line, "\r\n")
			upper := strings.ToUpper(trimmed)
			switch {
			case strings.HasPrefix(upper, "EHLO ") || strings.HasPrefix(upper, "HELO "):
				writeLine("250-localhost")
				writeLine("250 8BITMIME")
			case strings.HasPrefix(upper, "MAIL FROM:"):
				res.mailFrom = strings.TrimSpace(trimmed[len("MAIL FROM:"):])
				writeLine("250 2.1.0 OK")
			case strings.HasPrefix(upper, "RCPT TO:"):
				res.rcptTo = strings.TrimSpace(trimmed[len("RCPT TO:"):])
				writeLine("250 2.1.5 OK")
			case upper == "DATA":
				inData = true
				writeLine("354 End data with <CR><LF>.<CR><LF>")
			case upper == "QUIT":
				res.quit = true
				writeLine("221 2.0.0 Bye")
				done <- res
				return
			default:
				writeLine("500 unrecognized command")
			}
		}
		done <- res
	}()

	host, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split host port: %v", err)
	}

	cfg := Config{
		Host:    host,
		Port:    port,
		From:    "Limitless Hoops <noreply@limitlesshoops.com>",
		TLSMode: "none",
	}
	err = SendWithConfig(
		cfg,
		"parent@example.com",
		"Your Verification Code",
		"Your 6-digit Limitless Hoops verification code is: 654321",
		"<p>Your 6-digit verification code is: <strong>654321</strong></p>",
	)
	if err != nil {
		t.Fatalf("SendWithConfig failed: %v", err)
	}

	got := <-done
	if got.err != nil {
		t.Fatalf("fake SMTP server error: %v", got.err)
	}
	if !got.quit {
		t.Fatal("expected client to send QUIT")
	}
	if got.mailFrom != "<noreply@limitlesshoops.com> BODY=8BITMIME" {
		t.Fatalf("unexpected MAIL FROM: %q", got.mailFrom)
	}
	if got.rcptTo != "<parent@example.com>" {
		t.Fatalf("unexpected RCPT TO: %q", got.rcptTo)
	}
	for _, want := range []string{
		`From: "Limitless Hoops" <noreply@limitlesshoops.com>`,
		`To: <parent@example.com>`,
		`Subject: Your Verification Code`,
		`multipart/alternative`,
		`text/plain; charset=UTF-8`,
		`text/html; charset=UTF-8`,
		`654321`,
	} {
		if !strings.Contains(got.data, want) {
			t.Fatalf("expected raw message to contain %q, got:\n%s", want, got.data)
		}
	}
}
