package sms

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestResolveProviderPriorityAndValidation(t *testing.T) {
	t.Run("auto falls back to mock when nothing configured", func(t *testing.T) {
		p, live, err := (Config{}).ResolveProvider()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if p != ProviderMock || live {
			t.Fatalf("got (%s, %v), want (mock, false)", p, live)
		}
	})

	t.Run("auto prefers telnyx over aws_sns and twilio", func(t *testing.T) {
		cfg := Config{
			TelnyxAPIKey:       "key_test",
			TelnyxFromNumber:   "+15551112222",
			AWSRegion:          "us-east-1",
			AWSAccessKeyID:     "AKIA_TEST",
			AWSSecretAccessKey: "secret",
			TwilioAccountSID:   "AC123",
			TwilioAuthToken:    "tok",
			TwilioFromNumber:   "+15553334444",
		}
		p, live, err := cfg.ResolveProvider()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if p != ProviderTelnyx || !live {
			t.Fatalf("got (%s, %v), want (telnyx, true)", p, live)
		}
	})

	t.Run("auto selects aws_sns when telnyx absent", func(t *testing.T) {
		cfg := Config{
			AWSRegion:          "us-west-2",
			AWSAccessKeyID:     "AKIA_TEST",
			AWSSecretAccessKey: "secret",
			TwilioAccountSID:   "AC123",
			TwilioAuthToken:    "tok",
			TwilioFromNumber:   "+15553334444",
		}
		p, live, err := cfg.ResolveProvider()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if p != ProviderAWSSNS || !live {
			t.Fatalf("got (%s, %v), want (aws_sns, true)", p, live)
		}
	})

	t.Run("explicit provider reports unconfigured error when missing credentials", func(t *testing.T) {
		err := SendWithConfig(context.Background(), Config{Provider: "telnyx"}, "+13035550100", "hello")
		if !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("got err=%v, want ErrNotConfigured", err)
		}
	})

	t.Run("unknown provider is rejected", func(t *testing.T) {
		err := SendWithConfig(context.Background(), Config{Provider: "carrier_pigeon"}, "+13035550100", "hello")
		if !errors.Is(err, ErrUnsupportedProvider) {
			t.Fatalf("got err=%v, want ErrUnsupportedProvider", err)
		}
	})
}

func TestSendTelnyx(t *testing.T) {
	var authHeader, contentType string
	var gotBody map[string]string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		contentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":{"id":"msg_123"}}`))
	}))
	defer srv.Close()

	cfg := Config{
		Provider:         "telnyx",
		TelnyxAPIKey:     "KEY_SECRET",
		TelnyxFromNumber: "+13035550001",
		TelnyxEndpoint:   srv.URL,
	}
	if err := SendWithConfig(context.Background(), cfg, "+13035550199", "Your code is 123456"); err != nil {
		t.Fatalf("SendWithConfig failed: %v", err)
	}
	if authHeader != "Bearer KEY_SECRET" {
		t.Fatalf("Authorization = %q, want Bearer KEY_SECRET", authHeader)
	}
	if contentType != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", contentType)
	}
	if gotBody["from"] != "+13035550001" || gotBody["to"] != "+13035550199" || gotBody["text"] != "Your code is 123456" {
		t.Fatalf("unexpected Telnyx payload: %+v", gotBody)
	}
}

func TestSendAWSSNS(t *testing.T) {
	var gotAuth, gotDate, gotToken string
	var gotForm url.Values

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotDate = r.Header.Get("X-Amz-Date")
		gotToken = r.Header.Get("X-Amz-Security-Token")
		raw, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(raw))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<PublishResponse/>`))
	}))
	defer srv.Close()

	fixedTime := time.Date(2026, 12, 12, 18, 30, 0, 0, time.UTC)
	cfg := Config{
		Provider:           "aws_sns",
		AWSRegion:          "us-east-1",
		AWSAccessKeyID:     "AKIAEXAMPLE",
		AWSSecretAccessKey: "secretEXAMPLE",
		AWSSessionToken:    "sess_tok_123",
		AWSSNSSMSType:      "Transactional",
		AWSSNSEndpoint:     srv.URL + "/",
		Now:                func() time.Time { return fixedTime },
	}
	if err := SendWithConfig(context.Background(), cfg, "+13035550199", "Code: 654321"); err != nil {
		t.Fatalf("SendWithConfig failed: %v", err)
	}

	if gotDate != "20261212T183000Z" {
		t.Fatalf("X-Amz-Date = %q, want 20261212T183000Z", gotDate)
	}
	if gotToken != "sess_tok_123" {
		t.Fatalf("X-Amz-Security-Token = %q, want sess_tok_123", gotToken)
	}
	wantPrefix := "AWS4-HMAC-SHA256 Credential=AKIAEXAMPLE/20261212/us-east-1/sns/aws4_request, SignedHeaders=content-type;host;x-amz-date;x-amz-security-token, Signature="
	if !strings.HasPrefix(gotAuth, wantPrefix) {
		t.Fatalf("Authorization = %q, want prefix %q", gotAuth, wantPrefix)
	}
	if len(gotAuth) != len(wantPrefix)+64 {
		t.Fatalf("unexpected signature length in Authorization %q", gotAuth)
	}
	if gotForm.Get("Action") != "Publish" || gotForm.Get("PhoneNumber") != "+13035550199" || gotForm.Get("Message") != "Code: 654321" {
		t.Fatalf("unexpected SNS form params: %v", gotForm)
	}
	if gotForm.Get("MessageAttributes.entry.1.Name") != "AWS.SNS.SMS.SMSType" || gotForm.Get("MessageAttributes.entry.1.Value.StringValue") != "Transactional" {
		t.Fatalf("missing SMS transactional attribute: %v", gotForm)
	}
}

func TestSendTwilioAndFailurePropagation(t *testing.T) {
	var user, pass string
	var gotForm url.Values

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2010-04-01/Accounts/AC_TEST/Messages.json" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		user, pass, _ = r.BasicAuth()
		raw, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(raw))
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	cfg := Config{
		Provider:         "twilio",
		TwilioAccountSID: "AC_TEST",
		TwilioAuthToken:  "AUTH_TOK",
		TwilioFromNumber: "+13035550002",
		TwilioAPIBase:    srv.URL,
	}
	if err := SendWithConfig(context.Background(), cfg, "+13035550188", "Hi there"); err != nil {
		t.Fatalf("SendWithConfig failed: %v", err)
	}
	if user != "AC_TEST" || pass != "AUTH_TOK" {
		t.Fatalf("basic auth = (%q, %q), want (AC_TEST, AUTH_TOK)", user, pass)
	}
	if gotForm.Get("To") != "+13035550188" || gotForm.Get("From") != "+13035550002" || gotForm.Get("Body") != "Hi there" {
		t.Fatalf("unexpected Twilio form: %v", gotForm)
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("rate limited"))
	}))
	defer errSrv.Close()

	cfg.TwilioAPIBase = errSrv.URL
	if err := SendWithConfig(context.Background(), cfg, "+13035550188", "Hi"); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected 429 error, got %v", err)
	}
}
