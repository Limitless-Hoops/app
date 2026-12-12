// Package sms provides a lightweight, dependency-free SMS delivery client
// supporting swappable providers (Telnyx, AWS SNS, Twilio, and a zero-cost
// local development mock transport) via environment configuration.
package sms

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// Provider identifies the active SMS transport backend.
type Provider string

const (
	ProviderAuto   Provider = "auto"
	ProviderMock   Provider = "mock"
	ProviderTelnyx Provider = "telnyx"
	ProviderAWSSNS Provider = "aws_sns"
	ProviderTwilio Provider = "twilio"
)

var (
	// ErrNotConfigured is returned when an explicit SMS provider is selected
	// without its required credentials, or when no live provider is configured in
	// strict mode.
	ErrNotConfigured = errors.New("sms: provider is not configured")

	// ErrUnsupportedProvider is returned when SMS_PROVIDER has an unknown value.
	ErrUnsupportedProvider = errors.New("sms: unsupported SMS_PROVIDER")
)

// Config holds SMS transport configuration across supported providers.
type Config struct {
	Provider string // auto | mock | telnyx | aws_sns | twilio

	// Telnyx REST v2
	TelnyxAPIKey             string
	TelnyxFromNumber         string
	TelnyxMessagingProfileID string
	TelnyxEndpoint           string

	// AWS SNS (direct SigV4 HTTPS Query API)
	AWSRegion               string
	AWSAccessKeyID          string
	AWSSecretAccessKey      string
	AWSSessionToken         string
	AWSSNSSenderID          string
	AWSSNSOriginationNumber string
	AWSSNSSMSType           string // defaults to "Transactional"
	AWSSNSEndpoint          string

	// Twilio REST
	TwilioAccountSID string
	TwilioAuthToken  string
	TwilioFromNumber string
	TwilioAPIBase    string

	// Injectable hooks for tests; nil uses production defaults.
	HTTPClient *http.Client
	Now        func() time.Time
}

// LoadConfigFromEnv loads SMS provider configuration from environment variables.
func LoadConfigFromEnv() Config {
	region := strings.TrimSpace(os.Getenv("AWS_REGION"))
	if region == "" {
		region = strings.TrimSpace(os.Getenv("AWS_DEFAULT_REGION"))
	}
	smsType := strings.TrimSpace(os.Getenv("AWS_SNS_SMS_TYPE"))
	if smsType == "" {
		smsType = "Transactional"
	}

	return Config{
		Provider: strings.ToLower(strings.TrimSpace(os.Getenv("SMS_PROVIDER"))),

		TelnyxAPIKey:             strings.TrimSpace(os.Getenv("TELNYX_API_KEY")),
		TelnyxFromNumber:         strings.TrimSpace(os.Getenv("TELNYX_FROM_NUMBER")),
		TelnyxMessagingProfileID: strings.TrimSpace(os.Getenv("TELNYX_MESSAGING_PROFILE_ID")),
		TelnyxEndpoint:           strings.TrimSpace(os.Getenv("TELNYX_API_URL")),

		AWSRegion:               region,
		AWSAccessKeyID:          strings.TrimSpace(os.Getenv("AWS_ACCESS_KEY_ID")),
		AWSSecretAccessKey:      strings.TrimSpace(os.Getenv("AWS_SECRET_ACCESS_KEY")),
		AWSSessionToken:         strings.TrimSpace(os.Getenv("AWS_SESSION_TOKEN")),
		AWSSNSSenderID:          strings.TrimSpace(os.Getenv("AWS_SNS_SENDER_ID")),
		AWSSNSOriginationNumber: strings.TrimSpace(os.Getenv("AWS_SNS_ORIGINATION_NUMBER")),
		AWSSNSSMSType:           smsType,
		AWSSNSEndpoint:          strings.TrimSpace(os.Getenv("AWS_SNS_ENDPOINT")),

		TwilioAccountSID: strings.TrimSpace(os.Getenv("TWILIO_ACCOUNT_SID")),
		TwilioAuthToken:  strings.TrimSpace(os.Getenv("TWILIO_AUTH_TOKEN")),
		TwilioFromNumber: strings.TrimSpace(os.Getenv("TWILIO_FROM_NUMBER")),
		TwilioAPIBase:    strings.TrimSpace(os.Getenv("TWILIO_API_BASE")),
	}
}

// telnyxConfigured reports whether Telnyx has enough credentials to send.
func (c Config) telnyxConfigured() bool {
	return c.TelnyxAPIKey != "" && (c.TelnyxFromNumber != "" || c.TelnyxMessagingProfileID != "")
}

// awsSNSConfigured reports whether AWS SNS credentials and region are present.
func (c Config) awsSNSConfigured() bool {
	return c.AWSRegion != "" && c.AWSAccessKeyID != "" && c.AWSSecretAccessKey != ""
}

// twilioConfigured reports whether Twilio REST credentials are present.
func (c Config) twilioConfigured() bool {
	return c.TwilioAccountSID != "" && c.TwilioAuthToken != "" && c.TwilioFromNumber != ""
}

// ResolveProvider determines the effective Provider and whether it has live
// credentials configured.
func (c Config) ResolveProvider() (Provider, bool, error) {
	mode := Provider(strings.ToLower(strings.TrimSpace(c.Provider)))
	if mode == "" {
		mode = ProviderAuto
	}

	switch mode {
	case ProviderMock:
		return ProviderMock, false, nil
	case ProviderTelnyx:
		return ProviderTelnyx, c.telnyxConfigured(), nil
	case ProviderAWSSNS:
		return ProviderAWSSNS, c.awsSNSConfigured(), nil
	case ProviderTwilio:
		return ProviderTwilio, c.twilioConfigured(), nil
	case ProviderAuto:
		switch {
		case c.telnyxConfigured():
			return ProviderTelnyx, true, nil
		case c.awsSNSConfigured():
			return ProviderAWSSNS, true, nil
		case c.twilioConfigured():
			return ProviderTwilio, true, nil
		default:
			return ProviderMock, false, nil
		}
	default:
		return "", false, fmt.Errorf("%w: %q", ErrUnsupportedProvider, mode)
	}
}

// IsConfigured reports whether a live external SMS provider is active and
// configured using environment variables.
func IsConfigured() bool {
	_, live, err := LoadConfigFromEnv().ResolveProvider()
	return err == nil && live
}

// ActiveProvider returns the resolved active provider name (e.g. "telnyx",
// "aws_sns", "twilio", or "mock").
func ActiveProvider() Provider {
	p, _, err := LoadConfigFromEnv().ResolveProvider()
	if err != nil || p == "" {
		return ProviderMock
	}
	return p
}

// Send dispatches an SMS message using environment configuration.
func Send(ctx context.Context, to, body string) error {
	return SendWithConfig(ctx, LoadConfigFromEnv(), to, body)
}

// SendWithConfig dispatches an SMS message using the provided Config.
func SendWithConfig(ctx context.Context, cfg Config, to, body string) error {
	provider, configured, err := cfg.ResolveProvider()
	if err != nil {
		return err
	}

	switch provider {
	case ProviderMock:
		log.Printf("[sms:mock] to=%s message=%q", to, body)
		return nil
	case ProviderTelnyx:
		if !configured {
			return fmt.Errorf("%w: telnyx requires TELNYX_API_KEY and TELNYX_FROM_NUMBER (or TELNYX_MESSAGING_PROFILE_ID)", ErrNotConfigured)
		}
		return cfg.sendTelnyx(ctx, to, body)
	case ProviderAWSSNS:
		if !configured {
			return fmt.Errorf("%w: aws_sns requires AWS_REGION, AWS_ACCESS_KEY_ID, and AWS_SECRET_ACCESS_KEY", ErrNotConfigured)
		}
		return cfg.sendAWSSNS(ctx, to, body)
	case ProviderTwilio:
		if !configured {
			return fmt.Errorf("%w: twilio requires TWILIO_ACCOUNT_SID, TWILIO_AUTH_TOKEN, and TWILIO_FROM_NUMBER", ErrNotConfigured)
		}
		return cfg.sendTwilio(ctx, to, body)
	default:
		return fmt.Errorf("%w: %q", ErrUnsupportedProvider, provider)
	}
}

func (c Config) client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (c Config) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func (c Config) sendTelnyx(ctx context.Context, to, body string) error {
	endpoint := c.TelnyxEndpoint
	if endpoint == "" {
		endpoint = "https://api.telnyx.com/v2/messages"
	}

	payload := map[string]string{
		"to":   to,
		"text": body,
	}
	if c.TelnyxFromNumber != "" {
		payload["from"] = c.TelnyxFromNumber
	}
	if c.TelnyxMessagingProfileID != "" {
		payload["messaging_profile_id"] = c.TelnyxMessagingProfileID
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("sms: marshal telnyx payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("sms: build telnyx request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.TelnyxAPIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("sms: telnyx request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("sms: telnyx returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

func (c Config) sendTwilio(ctx context.Context, to, body string) error {
	base := strings.TrimRight(c.TwilioAPIBase, "/")
	if base == "" {
		base = "https://api.twilio.com"
	}
	endpoint := fmt.Sprintf("%s/2010-04-01/Accounts/%s/Messages.json", base, url.PathEscape(c.TwilioAccountSID))

	form := url.Values{}
	form.Set("To", to)
	form.Set("From", c.TwilioFromNumber)
	form.Set("Body", body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("sms: build twilio request: %w", err)
	}
	req.SetBasicAuth(c.TwilioAccountSID, c.TwilioAuthToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("sms: twilio request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("sms: twilio returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

func (c Config) sendAWSSNS(ctx context.Context, to, body string) error {
	endpoint := c.AWSSNSEndpoint
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://sns.%s.amazonaws.com/", c.AWSRegion)
	}

	form := url.Values{}
	form.Set("Action", "Publish")
	form.Set("Version", "2010-03-31")
	form.Set("PhoneNumber", to)
	form.Set("Message", body)

	// Attach transactional SMS delivery attributes when present.
	attrIdx := 1
	addAttr := func(name, val string) {
		if val == "" {
			return
		}
		prefix := fmt.Sprintf("MessageAttributes.entry.%d", attrIdx)
		form.Set(prefix+".Name", name)
		form.Set(prefix+".Value.DataType", "String")
		form.Set(prefix+".Value.StringValue", val)
		attrIdx++
	}
	smsType := c.AWSSNSSMSType
	if smsType == "" {
		smsType = "Transactional"
	}
	addAttr("AWS.SNS.SMS.SMSType", smsType)
	addAttr("AWS.SNS.SMS.SenderID", c.AWSSNSSenderID)
	addAttr("AWS.MM.SMS.OriginationNumber", c.AWSSNSOriginationNumber)

	encodedBody := []byte(form.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encodedBody))
	if err != nil {
		return fmt.Errorf("sms: build aws sns request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")

	if err := signAWSV4(req, encodedBody, c.AWSRegion, "sns", c.AWSAccessKeyID, c.AWSSecretAccessKey, c.AWSSessionToken, c.now()); err != nil {
		return fmt.Errorf("sms: sign aws sns request: %w", err)
	}

	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("sms: aws sns request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("sms: aws sns returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

// signAWSV4 signs an HTTP request with AWS Signature Version 4 using only the
// Go standard library.
func signAWSV4(req *http.Request, payload []byte, region, service, accessKey, secretKey, sessionToken string, now time.Time) error {
	if req.URL == nil {
		return errors.New("request URL is nil")
	}
	nowUTC := now.UTC()
	amzDate := nowUTC.Format("20060102T150405Z")
	dateStamp := nowUTC.Format("20060102")

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	req.Header.Set("Host", host)
	req.Header.Set("X-Amz-Date", amzDate)
	if sessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", sessionToken)
	}

	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalQuery := req.URL.RawQuery

	// Build sorted lowercase headers map covering every required header.
	headerNames := []string{"content-type", "host", "x-amz-date"}
	headerMap := map[string]string{
		"content-type": strings.TrimSpace(req.Header.Get("Content-Type")),
		"host":         strings.TrimSpace(host),
		"x-amz-date":   amzDate,
	}
	if sessionToken != "" {
		headerNames = append(headerNames, "x-amz-security-token")
		headerMap["x-amz-security-token"] = strings.TrimSpace(sessionToken)
	}
	sort.Strings(headerNames)

	var canonicalHeaders strings.Builder
	for _, name := range headerNames {
		canonicalHeaders.WriteString(name)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(headerMap[name])
		canonicalHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(headerNames, ";")
	payloadHash := sha256Hex(payload)

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey,
		credentialScope,
		signedHeaders,
		signature,
	)
	req.Header.Set("Authorization", authHeader)
	return nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}
