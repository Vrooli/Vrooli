package googleauth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"golang.org/x/oauth2"
)

var ErrCodeExchange = errors.New("Google authorization code exchange failed")

// ExchangeResult contains secrets; it must stay in memory until they are
// validated and deposited in Credential Authority. Do not log or serialize it
// to client responses. A missing refresh token can occur during renewal and
// must not silently erase a prior valid refresh credential.
type ExchangeResult struct {
	AccessToken, RefreshToken, IDToken string
	Expiry                             time.Time
	GrantedScopes                      []string
}

type CodeExchanger struct{ Transport http.RoundTripper }

// Exchange makes one authorization-code request to Google's fixed endpoint.
// A verified ID token and nonce check are still required before using the
// returned identity or binding any account. The caller must claim the attempt
// once and resolve the exact current profile and verifier before invoking it.
func (e CodeExchanger) Exchange(ctx context.Context, profile Profile, secret, verifier, code string) (ExchangeResult, error) {
	if e.Transport == nil || profile.Validate() != nil || !validToken(verifier, 43, 128) || !validCode(code) || (profile.Kind == WebClient && strings.TrimSpace(secret) == "") || (profile.Kind == DesktopClient && secret != "") {
		return ExchangeResult{}, ErrCodeExchange
	}
	client := &http.Client{Transport: e.Transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, client)
	cfg := oauth2.Config{ClientID: profile.ClientID, ClientSecret: secret, RedirectURL: profile.RedirectURI, Endpoint: oauth2.Endpoint{TokenURL: googleTokenEndpoint, AuthStyle: oauth2.AuthStyleInParams}}
	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil || token == nil || strings.TrimSpace(token.AccessToken) == "" || !strings.EqualFold(token.TokenType, "Bearer") || token.Expiry.IsZero() || !token.Expiry.After(time.Now()) {
		return ExchangeResult{}, ErrCodeExchange
	}
	idToken, ok := token.Extra("id_token").(string)
	if !ok || strings.TrimSpace(idToken) == "" {
		return ExchangeResult{}, ErrCodeExchange
	}
	scopeText, ok := token.Extra("scope").(string)
	if !ok {
		return ExchangeResult{}, ErrCodeExchange
	}
	scopes := strings.Fields(scopeText)
	hasOpenID, hasRead := false, false
	for _, scope := range scopes {
		if scope == "openid" {
			hasOpenID = true
		}
		if scope == gmailReadScope {
			hasRead = true
		}
	}
	if !hasOpenID || !hasRead {
		return ExchangeResult{}, ErrCodeExchange
	}
	return ExchangeResult{AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, IDToken: idToken, Expiry: token.Expiry, GrantedScopes: scopes}, nil
}

func validCode(code string) bool {
	if len(code) == 0 || len(code) > 4096 || strings.TrimSpace(code) != code {
		return false
	}
	for _, r := range code {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
