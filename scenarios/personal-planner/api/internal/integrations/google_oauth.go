package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	GoogleReadOnlyScope = "https://www.googleapis.com/auth/calendar.readonly"
	googleOAuthURL      = "https://oauth2.googleapis.com/token"
)

// GoogleAccessToken exchanges a credential already provisioned by the owner
// for an access token. Require the provider to attest the exact read scope
// before sending that token to any Calendar API endpoint.
func GoogleAccessToken(ctx context.Context, client HTTPDoer, clientID, clientSecret, refreshToken string) (string, error) {
	return exchangeGoogleGrant(ctx, client, googleOAuthURL, clientID, clientSecret, refreshToken)
}

func exchangeGoogleGrant(ctx context.Context, client HTTPDoer, endpoint, clientID, clientSecret, refreshToken string) (string, error) {
	if clientID == "" || refreshToken == "" {
		return "", ErrProviderReauth
	}
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {refreshToken}}
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("Google token request could not be constructed")
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return "", errors.New("Google authorization endpoint is unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return "", ErrProviderReauth
	}
	var grant struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		Scope       string `json:"scope"`
		Error       string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64*1024)).Decode(&grant); err != nil {
		return "", fmt.Errorf("Google authorization returned an unusable response (HTTP %d)", response.StatusCode)
	}
	if response.StatusCode != http.StatusOK {
		switch grant.Error {
		case "invalid_grant", "invalid_client", "invalid_scope", "unauthorized_client":
			return "", ErrProviderReauth
		}
		return "", fmt.Errorf("Google authorization is unavailable (HTTP %d)", response.StatusCode)
	}
	if grant.AccessToken == "" || !strings.EqualFold(grant.TokenType, "Bearer") || strings.TrimSpace(grant.Scope) != GoogleReadOnlyScope {
		return "", ErrProviderReauth
	}
	return grant.AccessToken, nil
}
