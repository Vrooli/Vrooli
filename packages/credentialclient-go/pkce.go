package credentialclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrInvalidLoopbackRedirect = errors.New("redirect URI must be an HTTP loopback address")

// PKCEChallenge is one authorization-code transaction. Keep the verifier and
// state in the caller's short-lived process memory only.
type PKCEChallenge struct {
	Verifier  string
	Challenge string
	State     string
}

// NewPKCEChallenge creates an RFC 7636 S256 challenge and CSRF state.
func NewPKCEChallenge() (PKCEChallenge, error) {
	verifier, err := randomURLToken(credentialTokenBytes)
	if err != nil {
		return PKCEChallenge{}, fmt.Errorf("generate PKCE verifier: %w", err)
	}
	state, err := randomURLToken(credentialTokenBytes)
	if err != nil {
		return PKCEChallenge{}, fmt.Errorf("generate authorization state: %w", err)
	}
	digest := sha256.Sum256([]byte(verifier))
	return PKCEChallenge{Verifier: verifier, Challenge: base64.RawURLEncoding.EncodeToString(digest[:]), State: state}, nil
}

// AuthorizationURL builds an authorization-code request. Redirects are
// loopback-only so access or refresh credentials never travel through a
// custom URI scheme owned by an arbitrary application.
func (p PKCEChallenge) AuthorizationURL(authority, clientID, redirectURI string) (string, error) {
	if strings.TrimSpace(p.Verifier) == "" || strings.TrimSpace(p.Challenge) == "" || strings.TrimSpace(p.State) == "" {
		return "", errors.New("PKCE challenge is incomplete")
	}
	if err := ValidateLoopbackRedirect(redirectURI); err != nil {
		return "", err
	}
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(authority), "/") + "/api/v1/auth/authorize")
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", errors.New("authorization authority is invalid")
	}
	query := base.Query()
	query.Set("response_type", "code")
	query.Set("client_id", clientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("code_challenge", p.Challenge)
	query.Set("code_challenge_method", "S256")
	query.Set("state", p.State)
	base.RawQuery = query.Encode()
	return base.String(), nil
}

// ValidateLoopbackRedirect is shared by the native client, sign-in authority
// and scoped desktop link issuer. Never let URL normalization change the target.
func ValidateLoopbackRedirect(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.Path == "" || strings.ContainsAny(raw, "?#") || strings.Contains(parsed.Path, `\`) {
		return ErrInvalidLoopbackRedirect
	}
	host := parsed.Hostname()
	port, err := strconv.ParseUint(parsed.Port(), 10, 16)
	if err != nil || port == 0 || (host != "127.0.0.1" && host != "::1") || parsed.Host != net.JoinHostPort(host, strconv.FormatUint(port, 10)) {
		return ErrInvalidLoopbackRedirect
	}
	return nil
}

// ValidS256Challenge accepts only the canonical, unpadded SHA-256 encoding.
func ValidS256Challenge(challenge string) bool {
	if len(challenge) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return false
	}
	digest, err := base64.RawURLEncoding.Strict().DecodeString(challenge)
	return err == nil && len(digest) == sha256.Size
}

func MatchesS256(verifier, challenge string) bool {
	digest := sha256.Sum256([]byte(verifier))
	derived := base64.RawURLEncoding.EncodeToString(digest[:])
	return verifier != "" && subtle.ConstantTimeCompare([]byte(derived), []byte(challenge)) == 1
}

// ExchangeAuthorizationCode exchanges a one-time code for the same short-
// lived access and durable-refresh shape used by ConsumerSessionResolver.
func ExchangeAuthorizationCode(ctx context.Context, httpClient *http.Client, authority, clientID, redirectURI, code string, challenge PKCEChallenge) (ConsumerAccess, error) {
	access, _, err := RedeemAuthorizationCode(ctx, httpClient, authority, clientID, redirectURI, code, challenge)
	return access, err
}

// BeginAuthorizationCode starts a loopback authorization transaction without
// persisting the verifier or state.
func (r *ConsumerSessionResolver) BeginAuthorizationCode(authority, clientID, redirectURI string) (PKCEChallenge, string, error) {
	challenge, err := NewPKCEChallenge()
	if err != nil {
		return PKCEChallenge{}, "", err
	}
	authorizationURL, err := challenge.AuthorizationURL(authority, clientID, redirectURI)
	if err != nil {
		return PKCEChallenge{}, "", err
	}
	return challenge, authorizationURL, nil
}

// CompleteAuthorizationCode exchanges the callback code, persists only the
// rotated refresh credential in the credential authority, and keeps the access
// token in this process's session cache.
func (r *ConsumerSessionResolver) CompleteAuthorizationCode(ctx context.Context, authority, clientID, redirectURI, code string, challenge PKCEChallenge) (ConsumerAccess, error) {
	if r == nil || r.Credentials == nil {
		return ConsumerAccess{}, ErrCredentialAuthorityUnavailable
	}
	// Do not hold up disconnect while the identity authority responds.
	r.refreshMu.Lock()
	version := r.sessionVersion
	r.refreshMu.Unlock()
	access, refreshToken, err := RedeemAuthorizationCode(ctx, r.HTTPClient, authority, clientID, redirectURI, code, challenge)
	if err != nil {
		return ConsumerAccess{}, err
	}
	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()
	if version != r.sessionVersion {
		return ConsumerAccess{}, ErrSubscriptionUnauthorized
	}
	if _, err := r.Credentials.Provision(ctx, ProvisionRequest{Identity: SubscriptionIdentity, Field: SubscriptionField, Value: refreshToken}); err != nil {
		return ConsumerAccess{}, fmt.Errorf("%w: persist authorization refresh token: %v", ErrCredentialAuthorityUnavailable, err)
	}
	r.invalidateSessionLocked()
	r.mu.Lock()
	r.access = access
	r.accessBaseURL = strings.TrimRight(strings.TrimSpace(authority), "/")
	r.mu.Unlock()
	return access, nil
}

// RedeemAuthorizationCode also returns the refresh token, for a caller that
// decides itself whether to keep it. Store it only in credential authority.
func RedeemAuthorizationCode(ctx context.Context, httpClient *http.Client, authority, clientID, redirectURI, code string, challenge PKCEChallenge) (ConsumerAccess, string, error) {
	if err := ValidateLoopbackRedirect(redirectURI); err != nil {
		return ConsumerAccess{}, "", err
	}
	if strings.TrimSpace(code) == "" || strings.TrimSpace(challenge.Verifier) == "" {
		return ConsumerAccess{}, "", errors.New("authorization code exchange is incomplete")
	}
	payload, _ := json.Marshal(map[string]string{
		"grant_type":    "authorization_code",
		"client_id":     clientID,
		"code":          code,
		"redirect_uri":  redirectURI,
		"code_verifier": challenge.Verifier,
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(authority, "/")+"/api/v1/auth/token", bytes.NewReader(payload))
	if err != nil {
		return ConsumerAccess{}, "", err
	}
	request.Header.Set("Content-Type", "application/json")
	if httpClient == nil {
		httpClient = &http.Client{Timeout: credentialHTTPTimeout} //nolint:mnd // bounded credential transport timeout
	}
	response, err := httpClient.Do(request)
	if err != nil {
		return ConsumerAccess{}, "", fmt.Errorf("authorization code exchange: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return ConsumerAccess{}, "", ErrSubscriptionUnauthorized
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return ConsumerAccess{}, "", fmt.Errorf("authorization code exchange status %d", response.StatusCode)
	}
	var result struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresAt    string `json:"expires_at"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return ConsumerAccess{}, "", fmt.Errorf("decode authorization code response: %w", err)
	}
	expiresAt, err := time.Parse(time.RFC3339, result.ExpiresAt)
	if err != nil || result.AccessToken == "" || result.RefreshToken == "" || !expiresAt.After(time.Now().UTC()) {
		return ConsumerAccess{}, "", ErrSubscriptionUnavailable
	}
	return ConsumerAccess{AccessToken: result.AccessToken, ExpiresAt: expiresAt.UTC()}, result.RefreshToken, nil
}

func randomURLToken(size int) (string, error) {
	if size <= 0 {
		return "", errors.New("token size must be positive")
	}
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
