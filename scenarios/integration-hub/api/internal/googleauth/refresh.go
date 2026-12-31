package googleauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrRefreshUnavailable = errors.New("Google access refresh unavailable")

// RefreshFailure reports why Google refused a refresh without carrying any
// credential. Status is the provider HTTP status and Code is the OAuth error
// code (for example "invalid_grant" or "invalid_client"). Both are safe to log;
// neither is derived from the refresh token or client secret.
type RefreshFailure struct {
	Status int
	Code   string
}

func (e *RefreshFailure) Error() string {
	return fmt.Sprintf("%s: status %d code %q", ErrRefreshUnavailable, e.Status, e.Code)
}

func (e *RefreshFailure) Unwrap() error { return ErrRefreshUnavailable }

// oauthErrorCode extracts only the provider's OAuth error code from a bounded
// error body. Descriptions are discarded so no provider text can leak.
func oauthErrorCode(body []byte) string {
	var payload struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return ""
	}
	code := strings.TrimSpace(payload.Error)
	if len(code) > 64 {
		return ""
	}
	for _, c := range code {
		if c < 0x20 || c > 0x7e {
			return ""
		}
	}
	return code
}

// RefreshedToken is sensitive and remains within Integration Hub. Google may
// include combined project grants in a refreshed token, so it is not a
// least-privilege credential that can safely be handed to a consumer scenario.
type RefreshedToken struct {
	AccessToken string
	ExpiresAt   time.Time
}
type Refresher struct {
	Transport http.RoundTripper
	Now       func() time.Time
}

// Refresh performs one bounded request to Google's fixed token endpoint.
// Refresh credentials and client secrets must be resolved by the caller from
// the credential authority using the current expected versions.
func (r Refresher) Refresh(ctx context.Context, profile Profile, secret, refresh string) (RefreshedToken, error) {
	if !validRefreshRequest(r, profile, secret, refresh) {
		return RefreshedToken{}, ErrRefreshUnavailable
	}
	data, err := r.refreshResponse(ctx, profile, secret, refresh)
	if err != nil {
		return RefreshedToken{}, err
	}
	return decodeRefreshedToken(data, r.Now())
}

func validRefreshRequest(r Refresher, profile Profile, secret, refresh string) bool {
	return r.Transport != nil && r.Now != nil && profile.Validate() == nil && validCode(refresh) && len(refresh) <= 4096 &&
		(profile.Kind != WebClient || validCode(secret)) && (profile.Kind != DesktopClient || secret == "")
}

func (r Refresher) refreshResponse(ctx context.Context, profile Profile, secret, refresh string) ([]byte, error) {
	form := url.Values{"client_id": {profile.ClientID}, "refresh_token": {refresh}, "grant_type": {"refresh_token"}}
	if secret != "" {
		form.Set("client_secret", secret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleTokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, ErrRefreshUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	// RoundTrip does not follow redirects or expose a credential-bearing error.
	resp, err := r.Transport.RoundTrip(req)
	if err != nil || resp == nil {
		return nil, ErrRefreshUnavailable
	}
	if resp.Body == nil {
		return nil, ErrRefreshUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return nil, &RefreshFailure{Status: resp.StatusCode, Code: oauthErrorCode(body)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10+1))
	if err != nil || len(data) > 64<<10 {
		return nil, ErrRefreshUnavailable
	}
	return data, nil
}

func decodeRefreshedToken(data []byte, now time.Time) (RefreshedToken, error) {
	var out struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if json.Unmarshal(data, &out) != nil || !validCode(out.AccessToken) || !strings.EqualFold(out.TokenType, "Bearer") || out.ExpiresIn < 1 || out.ExpiresIn > 86400 {
		return RefreshedToken{}, ErrRefreshUnavailable
	}
	return RefreshedToken{AccessToken: out.AccessToken, ExpiresAt: now.Add(time.Duration(out.ExpiresIn) * time.Second)}, nil
}
