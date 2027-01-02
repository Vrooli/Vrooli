package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/api-core/servicetoken"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/packages/credentialclient-go/hostedaccount"
	"web-console/internal/sessionstore"
)

type hostedAccountClient struct {
	sessions  sessionstore.Store
	authority string
	token     func(context.Context) (string, error)
	transport http.RoundTripper
	// machine receives account:connect approvals. Nil offers read-only only.
	machine hostedaccount.Machine
}

func (c hostedAccountClient) owner(ctx context.Context, sessionID string) (string, error) {
	return hostedaccount.LocalOwner(ctx, "web-console", sessionID, func(subject string) error {
		if c.sessions == nil || c.token == nil {
			return hostedaccount.ErrUnavailable
		}
		meta, err := c.sessions.Get(ctx, sessionID)
		if err != nil || meta.ID != sessionID || meta.Owner != subject || meta.Status != sessionstore.StatusLive || !meta.ArchivedAt.IsZero() {
			return hostedaccount.ErrOwner
		}
		return nil
	})
}

func (c hostedAccountClient) flow(source string, credentials credentialclient.Client) *hostedaccount.Flow {
	return &hostedaccount.Flow{Product: "web-console", Source: source, Authority: c.authority, Owner: c.owner, SameOrigin: isWebConsoleSameOrigin, Token: c.token, Transport: c.transport, Credentials: credentials, Machine: c.machine}
}

const hostedAccountRoute = "/api/v1/auth/hosted/account"

// registerHostedAccount mounts the hosted approval contract. An installation
// without a registered hosted-account principal still answers, with a stable
// "not registered" result, so the UI can say why connecting is unavailable.
func (s *Server) registerHostedAccount() bool {
	source := strings.TrimSpace(getEnvOrDefault("WC_HOSTED_ACCOUNT_SOURCE", ""))
	role := lpbsidentity.HostedAccount
	if _, ok := role.SourceOf(role.Principal(source)); !ok || lpbsidentity.HostedClientFromSource(source) != "web-console" || s.credentialClient == nil || s.subscriptionResolver == nil {
		s.router.HandleFunc(hostedAccountRoute, hostedAccountUnregistered).Methods(http.MethodPost)
		return false
	}
	options, ok := hostedAuthenticatorOptions(getEnvOrDefault("WC_HOSTED_ACCOUNT_AUTHENTICATOR_URL", ""))
	if !ok {
		s.router.HandleFunc(hostedAccountRoute, hostedAccountUnregistered).Methods(http.MethodPost)
		return false
	}
	tokens := role.NewTokens(source, func(ctx context.Context) (string, error) {
		return s.credentialClient.Resolve(ctx, role.CredentialIdentity(source), "credential")
	}, options...)
	flow := hostedAccountClient{sessions: s.sessionStore, authority: s.subscriptionResolver.LPBSBaseURL, token: tokens.Token, machine: subscriptionMachine{s: s}}.flow(source, s.credentialClient)
	s.router.HandleFunc(hostedAccountRoute, flow.ServeHTTP).Methods(http.MethodPost)
	return true
}

// hostedAuthenticatorOptions selects where the installation credential is
// exchanged. Empty uses the local scenario-authenticator, which suits an LPBS
// that trusts this machine's authenticator. A hosted LPBS trusts only its own
// authenticator: name that authenticator's HTTPS origin here, and store the
// installation credential it issued at the usual credential address.
func hostedAuthenticatorOptions(raw string) ([]servicetoken.Option, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, true
	}
	if !hostedaccount.IsHTTPSOrigin(raw) {
		return nil, false
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return []servicetoken.Option{servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(client, func(context.Context) (string, error) { return raw, nil }))}, true
}

func hostedAccountUnregistered(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isWebConsoleSameOrigin(r) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "reason": "installation_not_registered"})
}
