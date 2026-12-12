package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const encPrefix = "v1:"

var tokenAEAD cipher.AEAD

// initTokenCipher initializes the AES-256-GCM cipher used to encrypt third-party
// OAuth access/refresh tokens at rest. In production, OAUTH_TOKEN_KEY must be set
// explicitly; in development, it derives a domain-separated 32-byte key from the
// JWT secret when OAUTH_TOKEN_KEY is unset.
func initTokenCipher(jwtSecret string) error {
	rawKey := strings.TrimSpace(os.Getenv("OAUTH_TOKEN_KEY"))
	var keyBytes []byte

	if rawKey == "" {
		appEnv := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
		if appEnv == "production" || appEnv == "prod" {
			return errors.New("auth: OAUTH_TOKEN_KEY is required in production")
		}
		sum := sha256.Sum256([]byte("limitless-hoops:oauth-token-key:" + jwtSecret))
		keyBytes = sum[:]
	} else {
		decoded, err := decodeKeyMaterial(rawKey)
		if err != nil {
			return fmt.Errorf("auth: invalid OAUTH_TOKEN_KEY: %w", err)
		}
		keyBytes = decoded
	}

	block, err := aes.NewCipher(keyBytes)
	if err != nil {
		return fmt.Errorf("auth: init AES cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return fmt.Errorf("auth: init GCM: %w", err)
	}
	tokenAEAD = aead
	return nil
}

func decodeKeyMaterial(raw string) ([]byte, error) {
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if len(raw) >= 32 {
		sum := sha256.Sum256([]byte(raw))
		return sum[:], nil
	}
	return nil, errors.New("must be 32 raw bytes, 64 hex chars, 32-byte base64, or >=32-byte passphrase")
}

// EncryptToken encrypts a third-party OAuth token using AES-256-GCM.
func EncryptToken(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if tokenAEAD == nil {
		return "", errors.New("auth: token cipher not initialized")
	}
	nonce := make([]byte, tokenAEAD.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("auth: nonce: %w", err)
	}
	sealed := tokenAEAD.Seal(nonce, nonce, []byte(plaintext), nil)
	return encPrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// DecryptToken decrypts an AES-256-GCM encrypted third-party OAuth token.
func DecryptToken(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	if tokenAEAD == nil {
		return "", errors.New("auth: token cipher not initialized")
	}
	if !strings.HasPrefix(encoded, encPrefix) {
		return "", errors.New("auth: unrecognized encrypted token format")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(encoded, encPrefix))
	if err != nil {
		return "", fmt.Errorf("auth: decode token: %w", err)
	}
	ns := tokenAEAD.NonceSize()
	if len(raw) < ns {
		return "", errors.New("auth: ciphertext too short")
	}
	nonce, ciphertext := raw[:ns], raw[ns:]
	plain, err := tokenAEAD.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("auth: decrypt token: %w", err)
	}
	return string(plain), nil
}
