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
	if !validExchangeRequest(e.Transport, profile, secret, verifier, code) {
		return ExchangeResult{}, ErrCodeExchange
	}
	client := &http.Client{Transport: e.Transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, client)
	cfg := oauth2.Config{ClientID: profile.ClientID, ClientSecret: secret, RedirectURL: profile.RedirectURI, Endpoint: oauth2.Endpoint{TokenURL: googleTokenEndpoint, AuthStyle: oauth2.AuthStyleInParams}}
	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if !validExchangedToken(token, err) {
		return ExchangeResult{}, ErrCodeExchange
	}
	idToken, scopeText, ok := exchangedIdentityAndScopes(token)
	if !ok {
		return ExchangeResult{}, ErrCodeExchange
	}
	scopes := strings.Fields(scopeText)
	if !hasRequiredGoogleScopes(scopes) {
		return ExchangeResult{}, ErrCodeExchange
	}
	return ExchangeResult{AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, IDToken: idToken, Expiry: token.Expiry, GrantedScopes: scopes}, nil
}

func validExchangeRequest(transport http.RoundTripper, profile Profile, secret, verifier, code string) bool {
	return transport != nil && profile.Validate() == nil && validToken(verifier, 43, 128) && validCode(code) &&
		(profile.Kind != WebClient || strings.TrimSpace(secret) != "") &&
		(profile.Kind != DesktopClient || secret == "")
}

func validExchangedToken(token *oauth2.Token, err error) bool {
	return err == nil && token != nil && strings.TrimSpace(token.AccessToken) != "" &&
		strings.EqualFold(token.TokenType, "Bearer") && !token.Expiry.IsZero() && token.Expiry.After(time.Now())
}

func exchangedIdentityAndScopes(token *oauth2.Token) (string, string, bool) {
	idToken, idOK := token.Extra("id_token").(string)
	scopeText, scopeOK := token.Extra("scope").(string)
	return idToken, scopeText, idOK && scopeOK && strings.TrimSpace(idToken) != ""
}

func hasRequiredGoogleScopes(scopes []string) bool {
	openid, read := false, false
	for _, scope := range scopes {
		openid = openid || scope == "openid"
		read = read || scope == gmailReadScope
	}
	return openid && read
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
