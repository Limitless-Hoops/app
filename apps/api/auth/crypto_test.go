package auth

import (
	"os"
	"strings"
	"testing"
)

func TestEncryptDecryptTokenRoundtrip(t *testing.T) {
	os.Setenv("JWT_SECRET", "test-jwt-secret-that-is-over-32-bytes-long!")
	os.Setenv("OAUTH_TOKEN_KEY", "")
	if err := Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	plain := "ya29.a0AfH6SMBx_example_oauth_access_token"
	enc, err := EncryptToken(plain)
	if err != nil {
		t.Fatalf("EncryptToken failed: %v", err)
	}
	if !strings.HasPrefix(enc, encPrefix) || enc == plain {
		t.Fatalf("expected encrypted v1 token, got %q", enc)
	}

	dec, err := DecryptToken(enc)
	if err != nil {
		t.Fatalf("DecryptToken failed: %v", err)
	}
	if dec != plain {
		t.Fatalf("expected %q, got %q", plain, dec)
	}

	// Tampered ciphertext must fail authentication.
	tampered := enc[:len(enc)-2] + "aa"
	if tampered == enc {
		tampered = enc[:len(enc)-2] + "bb"
	}
	if _, err := DecryptToken(tampered); err == nil {
		t.Fatal("expected error decrypting tampered ciphertext")
	}

	// Empty token roundtrip.
	emptyEnc, err := EncryptToken("")
	if err != nil || emptyEnc != "" {
		t.Fatalf("expected empty encrypted string, got %q err=%v", emptyEnc, err)
	}
	emptyDec, err := DecryptToken("")
	if err != nil || emptyDec != "" {
		t.Fatalf("expected empty decrypted string, got %q err=%v", emptyDec, err)
	}
}

func TestIssueAndParseAccessTokenWithProvider(t *testing.T) {
	os.Setenv("JWT_SECRET", "test-jwt-secret-that-is-over-32-bytes-long!")
	if err := Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	tok, err := IssueAccessToken("user-123", "parent@example.com", "microsoft", "microsoft")
	if err != nil {
		t.Fatalf("IssueAccessToken failed: %v", err)
	}
	claims, err := ParseAccessToken(tok)
	if err != nil {
		t.Fatalf("ParseAccessToken failed: %v", err)
	}
	if claims.UserID != "user-123" || claims.Email != "parent@example.com" || claims.AuthMethod != "microsoft" || claims.Provider != "microsoft" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}
