package credentialclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const (
	SubscriptionIdentity = "vrooli/lpbs-account"
	SubscriptionField    = "refresh-token"
)

var (
	ErrCredentialAuthorityUnavailable = errors.New("credential authority unavailable")
	ErrCredentialAbsent               = errors.New("subscription credential is not configured")
	ErrSubscriptionUnavailable        = errors.New("subscription authority unavailable")
	ErrSubscriptionUnauthorized       = errors.New("subscription session is unauthorized")
)

type ConsumerAccess struct {
	AccessToken string
	ExpiresAt   time.Time
}

type ConsumerSessionResolver struct {
	Credentials Client
	LPBSBaseURL string
	HTTPClient  *http.Client
	Now         func() time.Time

	mu             sync.Mutex
	refreshMu      sync.Mutex
	sessionVersion uint64 // writes hold refreshMu and mu, reads hold either
	access         ConsumerAccess
	accessBaseURL  string
	identityToken  string
	identityBase   string
	identity       string
}

// Resolve refreshes a shared device session when needed. The refresh token is
// durable only in the credential authority; the access token remains in this
// process memory and is discarded by Clear.
func (r *ConsumerSessionResolver) Resolve(ctx context.Context) (ConsumerAccess, error) {
	if r == nil {
		return ConsumerAccess{}, ErrCredentialAuthorityUnavailable
	}
	return r.resolve(ctx, r.LPBSBaseURL)
}

// ResolveAt resolves the shared session against an explicitly selected LPBS
// base URL. Deployments that can switch between a hosted authority and a local
// LPBS instance use this to keep refresh and entitlement requests on the same
// issuer; the credential authority remains unchanged.
func (r *ConsumerSessionResolver) ResolveAt(ctx context.Context, lpbsBaseURL string) (ConsumerAccess, error) {
	if r == nil {
		return ConsumerAccess{}, ErrCredentialAuthorityUnavailable
	}
	return r.resolve(ctx, lpbsBaseURL)
}

// ResolveIdentityAt uses the LPBS authenticated account response. The result
// is cached only for the exact short-lived token and issuer, so callers do not
// repeat /auth/me for every request in a session.
func (r *ConsumerSessionResolver) ResolveIdentityAt(ctx context.Context, lpbsBaseURL, accessToken string) (string, error) {
	if r == nil {
		return ResolveConsumerIdentity(ctx, lpbsBaseURL, accessToken, nil)
	}
	base := strings.TrimRight(strings.TrimSpace(lpbsBaseURL), "/")
	token := strings.TrimSpace(accessToken)
	r.mu.Lock()
	if r.identity != "" && r.identityBase == base && r.identityToken == token {
		identity := r.identity
		r.mu.Unlock()
		return identity, nil
	}
	version := r.sessionVersion
	r.mu.Unlock()
	identity, err := ResolveConsumerIdentity(ctx, base, token, r.HTTPClient)
	if err != nil {
		return "", err
	}
	r.mu.Lock()
	if version != r.sessionVersion {
		r.mu.Unlock()
		return "", ErrSubscriptionUnauthorized
	}
	r.identityBase, r.identityToken, r.identity = base, token, identity
	r.mu.Unlock()
	return identity, nil
}

func (r *ConsumerSessionResolver) resolve(ctx context.Context, lpbsBaseURL string) (ConsumerAccess, error) {
	if r == nil || r.Credentials == nil {
		return ConsumerAccess{}, ErrCredentialAuthorityUnavailable
	}
	base := strings.TrimRight(strings.TrimSpace(lpbsBaseURL), "/")
	if base == "" {
		return ConsumerAccess{}, fmt.Errorf("%w: LPBS base URL is empty", ErrSubscriptionUnavailable)
	}
	if err := ValidateSubscriptionAuthority(base); err != nil {
		return ConsumerAccess{}, fmt.Errorf("%w: %v", ErrSubscriptionUnavailable, err)
	}

	// Refresh-token rotation is single-use. Serialize the complete refresh
	// transaction so concurrent requests cannot race the same credential and
	// accidentally invalidate one another's newly-issued token.
	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()

	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	r.mu.Lock()
	if r.access.AccessToken != "" && r.accessBaseURL == base && now().Before(r.access.ExpiresAt.Add(-30*time.Second)) {
		access := r.access
		r.mu.Unlock()
		return access, nil
	}
	// A token is issuer-bound. Never reuse a warm token after the caller
	// switches between a hosted and local LPBS authority.
	if r.accessBaseURL != base {
		r.access = ConsumerAccess{}
		r.accessBaseURL = ""
	}
	r.mu.Unlock()

	status, err := r.Credentials.Status(ctx, SubscriptionIdentity, SubscriptionField)
	if err != nil {
		return ConsumerAccess{}, fmt.Errorf("%w: status: %v", ErrCredentialAuthorityUnavailable, err)
	}
	if status.ProviderState == "absent" || status.ProviderState == "unavailable" {
		return ConsumerAccess{}, fmt.Errorf("%w: provider state %s", ErrCredentialAuthorityUnavailable, status.ProviderState)
	}
	if !status.Configured {
		return ConsumerAccess{}, ErrCredentialAbsent
	}
	refreshToken, err := r.Credentials.Resolve(ctx, SubscriptionIdentity, SubscriptionField)
	if err != nil {
		if errors.Is(err, credentialauthority.ErrUnconfigured) {
			return ConsumerAccess{}, ErrCredentialAbsent
		}
		return ConsumerAccess{}, fmt.Errorf("%w: resolve: %v", ErrCredentialAuthorityUnavailable, err)
	}
	if strings.TrimSpace(refreshToken) == "" {
		return ConsumerAccess{}, ErrCredentialAbsent
	}

	payload, _ := json.Marshal(map[string]string{"refresh_token": refreshToken})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/auth/refresh", bytes.NewReader(payload))
	if err != nil {
		return ConsumerAccess{}, fmt.Errorf("%w: create refresh request: %v", ErrSubscriptionUnavailable, err)
	}
	request.Header.Set("Content-Type", "application/json")
	client := r.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: credentialHTTPTimeout} //nolint:mnd // bounded credential transport timeout
	}
	// A 307/308 redirect would replay the refresh token at another origin.
	transport := *client
	transport.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := transport.Do(request)
	if err != nil {
		return ConsumerAccess{}, fmt.Errorf("%w: refresh request: %v", ErrSubscriptionUnavailable, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return ConsumerAccess{}, ErrSubscriptionUnauthorized
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return ConsumerAccess{}, fmt.Errorf("%w: status %d", ErrSubscriptionUnavailable, response.StatusCode)
	}
	var result struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresAt    string `json:"expires_at"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return ConsumerAccess{}, fmt.Errorf("%w: decode refresh response: %v", ErrSubscriptionUnavailable, err)
	}
	expiresAt, err := time.Parse(time.RFC3339, result.ExpiresAt)
	if err != nil || !expiresAt.After(now().UTC()) || strings.TrimSpace(result.AccessToken) == "" || strings.TrimSpace(result.RefreshToken) == "" {
		return ConsumerAccess{}, fmt.Errorf("%w: refresh response is incomplete", ErrSubscriptionUnavailable)
	}
	if _, err := r.Credentials.Provision(ctx, ProvisionRequest{Identity: SubscriptionIdentity, Field: SubscriptionField, Value: result.RefreshToken}); err != nil {
		return ConsumerAccess{}, fmt.Errorf("%w: persist rotated refresh token: %v", ErrCredentialAuthorityUnavailable, err)
	}
	access := ConsumerAccess{AccessToken: result.AccessToken, ExpiresAt: expiresAt.UTC()}
	r.mu.Lock()
	r.access = access
	r.accessBaseURL = base
	r.mu.Unlock()
	return access, nil
}

func (r *ConsumerSessionResolver) Clear() {
	if r == nil {
		return
	}
	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()
	r.invalidateSessionLocked()
}

// ChangeCredential serializes an external device credential write or removal
// with refresh rotation. The callback must not call back into the resolver.
func (r *ConsumerSessionResolver) ChangeCredential(change func() error) error {
	if r == nil {
		return change()
	}
	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()
	if err := change(); err != nil {
		return err
	}
	r.invalidateSessionLocked()
	return nil
}

func (r *ConsumerSessionResolver) invalidateSessionLocked() {
	r.mu.Lock()
	r.sessionVersion++
	r.access = ConsumerAccess{}
	r.accessBaseURL = ""
	r.identityBase, r.identityToken, r.identity = "", "", ""
	r.mu.Unlock()
}
