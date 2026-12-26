package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/vrooli/api-core/authn"
)

// localOwnerExchangeEligible reports whether a local personal-mode browser
// request may act as the machine's bound owner for a downstream scenario.
// Hosted requests carry Cloudflare Access; agent traffic, forwarded hosts and
// cross-origin requests are never promoted to local owner authority.
func localOwnerExchangeEligible(r *http.Request) bool {
	if r == nil || strings.TrimSpace(os.Getenv("VROOLI_AUTH_MODE")) != "personal_local" {
		return false
	}
	if delegatedHubRequest(r) {
		return false
	}
	if strings.TrimSpace(r.Header.Get("Cf-Access-Jwt-Assertion")) != "" {
		return false
	}
	if !localOperatorTransport(r) || !isWebConsoleSameOrigin(r) {
		return false
	}
	authority := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if authority == "" {
		authority = strings.TrimSpace(r.Host)
	}
	if authority == "" {
		return false
	}
	host := hostWithoutPort(authority)
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func hostWithoutPort(authority string) string {
	if host, _, err := net.SplitHostPort(authority); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(authority, "[]")
}

var exchangeLocalMachinePrincipalForResource = authn.ExchangeLocalMachinePrincipalForResource

// localOwnerToken exchanges this machine's bound scenario-authenticator
// account for one request-scoped token scoped to the target resource. The
// token stays server-side and is never returned to the browser.
func localOwnerToken(ctx context.Context, resource string) (string, error) {
	login, err := exchangeLocalMachinePrincipalForResource(ctx, resource)
	if err != nil || login == nil || login.Tokens == nil {
		return "", errors.New("local owner session unavailable")
	}
	token := strings.TrimSpace(login.Tokens.GetAccessToken())
	if token == "" {
		return "", errors.New("local owner session unavailable")
	}
	return token, nil
}

// applyOwnerHeaders forwards an existing verified owner proof (Cloudflare
// Access) or mints a local personal-mode owner token for the target scenario.
func (s *Server) applyOwnerHeaders(ctx context.Context, source *http.Request, resource string, dst http.Header) error {
	if source == nil {
		return nil
	}
	if cf := strings.TrimSpace(source.Header.Get("Cf-Access-Jwt-Assertion")); cf != "" {
		dst.Set("Cf-Access-Jwt-Assertion", cf)
		if authorization := strings.TrimSpace(source.Header.Get("Authorization")); authorization != "" {
			dst.Set("Authorization", authorization)
		}
		return nil
	}
	if localOwnerExchangeEligible(source) {
		token, err := localOwnerToken(ctx, resource)
		if err != nil {
			return err
		}
		dst.Set("Authorization", "Bearer "+token)
		return nil
	}
	if authorization := strings.TrimSpace(source.Header.Get("Authorization")); authorization != "" {
		dst.Set("Authorization", authorization)
	}
	return nil
}

func (s *Server) hubOwnerPresent(r *http.Request) bool {
	return hubIdentityPresent(r) || localOwnerExchangeEligible(r)
}
