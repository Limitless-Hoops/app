// Package auth owns Limitless Hoops' self-hosted authentication: it issues
// and verifies access tokens and manages refresh tokens. It has NO external
// dependencies (no Supabase, no network) — tokens are signed and verified
// locally with a symmetric HS256 secret.
//
// HS256 is deliberate: a single Go service both signs and verifies, so there
// is no need to distribute a public key to other verifiers (the reason one
// would reach for RS256/ES256). The secret comes from JWT_SECRET, or is
// generated once and persisted to a gitignored file for local development.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jwt"
)

const (
	accessTokenTTL  = 15 * time.Minute
	refreshTokenTTL = 30 * 24 * time.Hour
	issuer          = "limitless-hoops-api"
	secretFileName  = ".jwt_secret"
)

var (
	hmacKey   jwk.Key
	secretRaw []byte
)

// Init loads (or creates) the HS256 secret and prepares signing/verification
// keys. Call once at startup before any handler runs.
func Init() error {
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		generated, err := loadOrCreateSecret()
		if err != nil {
			return fmt.Errorf("auth: load secret: %w", err)
		}
		secret = generated
	}
	if len(secret) < 32 {
		return errors.New("auth: JWT_SECRET must be at least 32 bytes")
	}
	secretRaw = []byte(secret)

	key, err := jwk.Import(secretRaw)
	if err != nil {
		return fmt.Errorf("auth: import key: %w", err)
	}
	hmacKey = key
	if err := initTokenCipher(secret); err != nil {
		return err
	}
	return nil
}

// loadOrCreateSecret reads the persisted dev secret, generating and writing a
// fresh 32-byte one on first run so restarts keep sessions valid.
func loadOrCreateSecret() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	path := filepath.Join(dir, secretFileName)
	if data, err := os.ReadFile(path); err == nil {
		if s := string(data); len(s) >= 32 {
			return s, nil
		}
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	s := base64.RawURLEncoding.EncodeToString(buf)
	if err := os.WriteFile(path, []byte(s), 0600); err != nil {
		return "", fmt.Errorf("auth: persist generated secret: %w", err)
	}
	return s, nil
}

// Claims is the verified payload of an access token.
type Claims struct {
	UserID     string
	Email      string
	Phone      string
	AuthMethod string
	Provider   string
	SessionID  string
}

// IssueAccessToken signs a short-lived access token for the given user.
func IssueAccessToken(userID, email, authMethod string, provider ...string) (string, error) {
	prov := "manual"
	if len(provider) > 0 && provider[0] != "" {
		prov = provider[0]
	}
	return IssueAccessTokenForIdentity(userID, email, "", authMethod, prov)
}

// IssueAccessTokenForIdentity signs a short-lived access token carrying both
// optional email and optional primary phone claims for the given user.
func IssueAccessTokenForIdentity(userID, email, phone, authMethod, provider string) (string, error) {
	return IssueAccessTokenForSession(userID, email, phone, authMethod, provider, "")
}

// IssueAccessTokenForSession signs a short-lived access token bound to a
// revocable RefreshToken session ID (`sid`).
func IssueAccessTokenForSession(userID, email, phone, authMethod, provider, sessionID string) (string, error) {
	prov := provider
	if prov == "" {
		prov = "manual"
	}
	tok := jwt.New()
	now := time.Now()
	if err := tok.Set(jwt.SubjectKey, userID); err != nil {
		return "", err
	}
	if err := tok.Set(jwt.IssuedAtKey, now); err != nil {
		return "", err
	}
	if err := tok.Set(jwt.ExpirationKey, now.Add(accessTokenTTL)); err != nil {
		return "", err
	}
	if err := tok.Set(jwt.IssuerKey, issuer); err != nil {
		return "", err
	}
	if err := tok.Set("email", email); err != nil {
		return "", err
	}
	if phone != "" {
		if err := tok.Set("phone", phone); err != nil {
			return "", err
		}
	}
	if err := tok.Set("auth_method", authMethod); err != nil {
		return "", err
	}
	if err := tok.Set("provider", prov); err != nil {
		return "", err
	}
	if sessionID != "" {
		if err := tok.Set("sid", sessionID); err != nil {
			return "", err
		}
	}
	if err := tok.Set("typ", "access"); err != nil {
		return "", err
	}
	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.HS256(), hmacKey))
	if err != nil {
		return "", fmt.Errorf("auth: sign access token: %w", err)
	}
	return string(signed), nil
}

// ParseAccessToken verifies an access token's signature, expiry, and type,
// returning its claims. It rejects refresh tokens and anything tampered with.
func ParseAccessToken(tokenString string) (*Claims, error) {
	token, err := jwt.Parse([]byte(tokenString), jwt.WithKey(jwa.HS256(), hmacKey))
	if err != nil {
		return nil, fmt.Errorf("auth: parse token: %w", err)
	}
	var typ string
	if err := token.Get("typ", &typ); err != nil || typ != "access" {
		return nil, errors.New("auth: not an access token")
	}
	sub, _ := token.Subject()
	if sub == "" {
		return nil, errors.New("auth: token missing subject")
	}
	var email, phone, authMethod, prov, sid string
	_ = token.Get("email", &email)
	_ = token.Get("phone", &phone)
	_ = token.Get("auth_method", &authMethod)
	_ = token.Get("provider", &prov)
	_ = token.Get("sid", &sid)
	if prov == "" {
		prov = "manual"
	}
	return &Claims{UserID: sub, Email: email, Phone: phone, AuthMethod: authMethod, Provider: prov, SessionID: sid}, nil
}

// GenerateRefreshToken returns a fresh opaque refresh token and its stored
// hash. Only the hash is persisted.
func GenerateRefreshToken() (rawToken string, tokenHash string) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failing is catastrophic; fall back deterministically
		// would be unsafe, so panic loudly rather than emit a weak token.
		panic(fmt.Sprintf("auth: refresh token entropy failure: %v", err))
	}
	rawToken = base64.RawURLEncoding.EncodeToString(buf)
	return rawToken, HashToken(rawToken)
}

// HashToken is the SHA-256 (hex) used to store refresh tokens at rest.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// recoveryAlphabet omits visually ambiguous characters (0/O, 1/I/L).
const recoveryAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// NormalizeRecoveryCode uppercases a user-entered recovery code and strips
// hyphens and whitespace so XXXX-XXXX and xxxxxxxx hash identically.
func NormalizeRecoveryCode(raw string) string {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	var b strings.Builder
	for i := 0; i < len(cleaned); i++ {
		ch := cleaned[i]
		if ch == '-' || ch == ' ' || ch == '\t' {
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

// GenerateRecoveryCodes returns count formatted single-use recovery codes
// (XXXX-XXXX) along with their SHA-256 hashes (of the normalized code).
func GenerateRecoveryCodes(count int) (plain []string, hashes []string) {
	if count <= 0 {
		return nil, nil
	}
	plain = make([]string, 0, count)
	hashes = make([]string, 0, count)
	buf := make([]byte, 8)
	n := byte(len(recoveryAlphabet))
	for i := 0; i < count; i++ {
		if _, err := rand.Read(buf); err != nil {
			panic(fmt.Sprintf("auth: recovery code entropy failure: %v", err))
		}
		var raw [8]byte
		for j := 0; j < 8; j++ {
			raw[j] = recoveryAlphabet[int(buf[j])%int(n)]
		}
		formatted := string(raw[:4]) + "-" + string(raw[4:])
		plain = append(plain, formatted)
		hashes = append(hashes, HashToken(NormalizeRecoveryCode(formatted)))
	}
	return plain, hashes
}

// RefreshTokenTTL exposes the refresh lifetime for callers that persist it.
func RefreshTokenTTL() time.Duration { return refreshTokenTTL }

// AccessTokenTTL exposes the access lifetime (informational).
func AccessTokenTTL() time.Duration { return accessTokenTTL }