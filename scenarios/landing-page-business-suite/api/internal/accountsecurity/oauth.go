package accountsecurity

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrProviderUnavailable is returned when a provider cannot complete a
// request: a network failure, an unexpected response, or a rejected code. It
// never carries provider-controlled text.
var ErrProviderUnavailable = errors.New("identity provider is unavailable")

const (
	oauthHTTPTimeout = 10 * time.Second
	maxOAuthBody     = 64 << 10
	jwksCacheTTL     = time.Hour
)

// HTTPDoer is the network seam. Tests replace it; production uses a bounded
// client so a slow provider cannot hold a request open.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// OAuthToken is the subset of a token response the flow uses. No refresh
// token or raw profile is retained.
type OAuthToken struct {
	AccessToken string
	IDToken     string
}

// OAuthClient performs the provider HTTP exchanges. It holds no provider
// specifics: every endpoint and client-authentication choice comes from the
// Provider record.
type OAuthClient struct {
	HTTP HTTPDoer
}

func (c *OAuthClient) doer() HTTPDoer {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: oauthHTTPTimeout}
}

// AuthorizationURL builds the provider redirect. The nonce and PKCE challenge
// travel to the provider; their verifiers stay with the server.
func (c *OAuthClient) AuthorizationURL(p Provider, clientID, redirectURI, state, nonce, codeChallenge string) (string, error) {
	parsed, err := url.Parse(p.AuthorizeURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", ErrProviderUnavailable
	}
	query := parsed.Query()
	query.Set("response_type", "code")
	query.Set("client_id", clientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("scope", strings.Join(p.Scopes, " "))
	query.Set("state", state)
	query.Set("nonce", nonce)
	query.Set("code_challenge", codeChallenge)
	query.Set("code_challenge_method", "S256")
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

// Exchange trades an authorization code for tokens. It sends the code verifier
// so a stolen code cannot be redeemed by anyone who did not start the flow.
func (c *OAuthClient) Exchange(ctx context.Context, p Provider, clientID, clientSecret, code, redirectURI, verifier string) (OAuthToken, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", verifier)
	if !p.TokenAuthBasic {
		form.Set("client_id", clientID)
		form.Set("client_secret", clientSecret)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return OAuthToken{}, ErrProviderUnavailable
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	if p.TokenAuthBasic {
		request.SetBasicAuth(clientID, clientSecret)
	}
	body, err := c.read(request)
	if err != nil {
		return OAuthToken{}, err
	}
	// Providers answer with JSON (Google, X) or form-encoded data (GitHub).
	values, err := decodeTokenBody(body)
	if err != nil {
		return OAuthToken{}, ErrProviderUnavailable
	}
	if values.Get("error") != "" {
		return OAuthToken{}, ErrProviderUnavailable
	}
	access := strings.TrimSpace(values.Get("access_token"))
	if access == "" {
		return OAuthToken{}, ErrProviderUnavailable
	}
	return OAuthToken{AccessToken: access, IDToken: strings.TrimSpace(values.Get("id_token"))}, nil
}

// UserInfoSubject reads the stable subject from an authenticated profile call
// for providers that do not issue a signed ID token. The bearer token was
// obtained by redeeming our own authorization code over TLS, so a successful
// response is a trustworthy assertion of the subject.
func (c *OAuthClient) UserInfoSubject(ctx context.Context, p Provider, accessToken string) (string, error) {
	if p.UserInfoURL == "" || len(p.UserInfoSubject) == 0 || strings.TrimSpace(accessToken) == "" {
		return "", ErrProviderUnavailable
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.UserInfoURL, nil)
	if err != nil {
		return "", ErrProviderUnavailable
	}
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.Header.Set("Accept", "application/json")
	body, err := c.read(request)
	if err != nil {
		return "", err
	}
	var document map[string]any
	if err := json.Unmarshal(body, &document); err != nil {
		return "", ErrProviderUnavailable
	}
	value, ok := jsonPath(document, p.UserInfoSubject)
	if !ok {
		return "", ErrProviderUnavailable
	}
	subject := scalarSubject(value)
	if !validSubject(subject) {
		return "", ErrProviderUnavailable
	}
	return subject, nil
}

func (c *OAuthClient) read(request *http.Request) ([]byte, error) {
	response, err := c.doer().Do(request)
	if err != nil {
		return nil, ErrProviderUnavailable
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxOAuthBody))
	if err != nil {
		return nil, ErrProviderUnavailable
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, ErrProviderUnavailable
	}
	return body, nil
}

// decodeTokenBody accepts a JSON or form-encoded token response.
func decodeTokenBody(body []byte) (url.Values, error) {
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "{") {
		var document map[string]any
		if err := json.Unmarshal([]byte(trimmed), &document); err != nil {
			return nil, err
		}
		values := url.Values{}
		for key, value := range document {
			if text, ok := value.(string); ok {
				values.Set(key, text)
			}
		}
		return values, nil
	}
	return url.ParseQuery(trimmed)
}

func jsonPath(document map[string]any, path []string) (any, bool) {
	var current any = document
	for _, segment := range path {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[segment]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

// scalarSubject converts a JSON scalar to its stable string form. Numbers are
// rendered without an exponent or decimal so an id is compared exactly.
func scalarSubject(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

// validSubject mirrors the charset accepted for a verified subject. A provider
// subject must be printable ASCII of bounded length.
func validSubject(subject string) bool {
	if len(subject) == 0 || len(subject) > 255 {
		return false
	}
	for _, b := range []byte(subject) {
		if b < 0x21 || b > 0x7e {
			return false
		}
	}
	return true
}

// jwksCache resolves and caches provider signing keys. A cached key set is
// reused for a bounded window; a provider that rotates keys is refreshed once
// the window elapses.
type jwksCache struct {
	mu      sync.Mutex
	http    HTTPDoer
	now     func() time.Time
	entries map[string]jwksEntry
}

type jwksEntry struct {
	keys    map[string]*rsa.PublicKey
	expires time.Time
}

func newJWKSCache(doer HTTPDoer, now func() time.Time) *jwksCache {
	if now == nil {
		now = time.Now
	}
	return &jwksCache{http: doer, now: now, entries: map[string]jwksEntry{}}
}

func (c *jwksCache) keys(ctx context.Context, p Provider) (map[string]*rsa.PublicKey, error) {
	if p.JWKSURL == "" {
		return nil, ErrProviderUnavailable
	}
	c.mu.Lock()
	entry, ok := c.entries[p.JWKSURL]
	c.mu.Unlock()
	if ok && c.now().Before(entry.expires) {
		return entry.keys, nil
	}
	client := OAuthClient{HTTP: c.http}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.JWKSURL, nil)
	if err != nil {
		return nil, ErrProviderUnavailable
	}
	request.Header.Set("Accept", "application/json")
	body, err := client.read(request)
	if err != nil {
		return nil, err
	}
	keys, err := parseJWKS(body)
	if err != nil || len(keys) == 0 {
		return nil, ErrProviderUnavailable
	}
	c.mu.Lock()
	c.entries[p.JWKSURL] = jwksEntry{keys: keys, expires: c.now().Add(jwksCacheTTL)}
	c.mu.Unlock()
	return keys, nil
}

type jwkDocument struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// parseJWKS accepts only RSA signing keys of at least 2048 bits. Anything else
// is ignored rather than trusted.
func parseJWKS(body []byte) (map[string]*rsa.PublicKey, error) {
	var document jwkDocument
	if err := json.Unmarshal(body, &document); err != nil {
		return nil, err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, key := range document.Keys {
		if key.Kty != "RSA" || key.Kid == "" || (key.Alg != "" && key.Alg != "RS256") || (key.Use != "" && key.Use != "sig") {
			continue
		}
		modulus, err := base64.RawURLEncoding.DecodeString(key.N)
		if err != nil {
			continue
		}
		exponentBytes, err := base64.RawURLEncoding.DecodeString(key.E)
		if err != nil || len(exponentBytes) == 0 || len(exponentBytes) > 4 {
			continue
		}
		exponent := 0
		for _, b := range exponentBytes {
			exponent = exponent<<8 | int(b)
		}
		n := new(big.Int).SetBytes(modulus)
		if n.BitLen() < 2048 || exponent < 3 {
			continue
		}
		keys[key.Kid] = &rsa.PublicKey{N: n, E: exponent}
	}
	return keys, nil
}

// verifiedSubjectFromUserInfo builds a usable subject from an authenticated
// profile response. It is deliberately unexported and only reachable from the
// provider flow, so a subject can still only come from a provider exchange.
func verifiedSubjectFromUserInfo(issuer, audience, subject, nonce string, expires time.Time) (VerifiedSubject, error) {
	if len(nonce) < 16 || !validSubject(subject) {
		return VerifiedSubject{}, ErrSubjectUnavailable
	}
	return VerifiedSubject{issuer: issuer, subject: subject, audience: audience, nonceHash: sha256.Sum256([]byte(nonce)), expires: expires}, nil
}
