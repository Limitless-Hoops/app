package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jwt"
)

var (
	httpClient = &http.Client{Timeout: 12 * time.Second}
	jwksMu     sync.Mutex
	jwksCache  = map[string]cachedJWKS{}
)

type cachedJWKS struct {
	set       jwk.Set
	fetchedAt time.Time
}

// RandomURLToken returns a cryptographically random URL-safe string.
func RandomURLToken(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// PKCEChallenge computes the S256 code challenge for a PKCE code verifier.
func PKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func postFormJSON(ctx context.Context, endpoint string, form url.Values, basicUser, basicPass string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if basicUser != "" {
		req.SetBasicAuth(basicUser, basicPass)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("oauth token request failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.Unmarshal(body, out)
}

func getJSONWithBearer(ctx context.Context, endpoint, accessToken string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("oauth profile request failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.Unmarshal(body, out)
}

func verifyOIDCToken(ctx context.Context, rawToken, jwksURL, expectedAudience string, acceptedIssuers ...string) (jwt.Token, error) {
	if rawToken == "" {
		return nil, errors.New("missing id_token")
	}
	set, err := fetchCachedJWKS(ctx, jwksURL, false)
	if err != nil {
		return nil, err
	}
	opts := []jwt.ParseOption{
		jwt.WithKeySet(set),
		jwt.WithValidate(true),
	}
	if expectedAudience != "" {
		opts = append(opts, jwt.WithAudience(expectedAudience))
	}
	tok, err := jwt.Parse([]byte(rawToken), opts...)
	if err != nil {
		// Retry once with a fresh JWKS fetch in case keys rotated.
		if refreshed, rErr := fetchCachedJWKS(ctx, jwksURL, true); rErr == nil {
			opts[0] = jwt.WithKeySet(refreshed)
			tok, err = jwt.Parse([]byte(rawToken), opts...)
		}
		if err != nil {
			return nil, fmt.Errorf("verify id_token: %w", err)
		}
	}

	if len(acceptedIssuers) > 0 {
		iss, _ := tok.Issuer()
		matched := false
		for _, want := range acceptedIssuers {
			if iss == want {
				matched = true
				break
			}
		}
		if !matched {
			return nil, fmt.Errorf("unexpected id_token issuer %q", iss)
		}
	}
	return tok, nil
}

func fetchCachedJWKS(ctx context.Context, jwksURL string, force bool) (jwk.Set, error) {
	jwksMu.Lock()
	entry, ok := jwksCache[jwksURL]
	jwksMu.Unlock()
	if !force && ok && time.Since(entry.fetchedAt) < 15*time.Minute {
		return entry.set, nil
	}

	set, err := jwk.Fetch(ctx, jwksURL, jwk.WithHTTPClient(httpClient))
	if err != nil {
		return nil, fmt.Errorf("fetch JWKS (%s): %w", jwksURL, err)
	}
	jwksMu.Lock()
	jwksCache[jwksURL] = cachedJWKS{set: set, fetchedAt: time.Now()}
	jwksMu.Unlock()
	return set, nil
}

func expiresInPtr(sec int64) *time.Time {
	if sec <= 0 {
		return nil
	}
	t := time.Now().Add(time.Duration(sec) * time.Second)
	return &t
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; !exists {
			seen[trimmed] = struct{}{}
			out = append(out, trimmed)
		}
	}
	return out
}

func splitDisplayName(full string) (string, string) {
	parts := strings.Fields(strings.TrimSpace(full))
	if len(parts) == 0 {
		return "", ""
	}
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], strings.Join(parts[1:], " ")
}

type standardTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
	ExpiresIn    int64  `json:"expires_in"`
}
