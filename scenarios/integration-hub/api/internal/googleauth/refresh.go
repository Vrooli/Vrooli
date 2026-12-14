package googleauth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrRefreshUnavailable = errors.New("Google access refresh unavailable")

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
		return RefreshedToken{}, ErrRefreshUnavailable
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
		return nil, ErrRefreshUnavailable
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
