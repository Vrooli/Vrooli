package main

import (
	"context"
	"net/http"

	"github.com/vrooli/api-core/lpbsidentity"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/packages/credentialclient-go/hostedaccount"
	"web-console/internal/sessionstore"
)

type hostedAccountClient struct {
	sessions  sessionstore.Store
	authority string
	token     func(context.Context) (string, error)
	transport http.RoundTripper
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
	return &hostedaccount.Flow{Product: "web-console", Source: source, Authority: c.authority, Owner: c.owner, SameOrigin: isWebConsoleSameOrigin, Token: c.token, Transport: c.transport, Credentials: credentials}
}
func (s *Server) registerHostedAccount() bool {
	source := getEnvOrDefault("WC_HOSTED_ACCOUNT_SOURCE", "")
	role := lpbsidentity.HostedAccount
	if _, ok := role.SourceOf(role.Principal(source)); !ok || lpbsidentity.HostedClientFromSource(source) != "web-console" || s.credentialClient == nil || s.subscriptionResolver == nil {
		return false
	}
	tokens := role.NewTokens(source, func(ctx context.Context) (string, error) {
		return s.credentialClient.Resolve(ctx, role.CredentialIdentity(source), "credential")
	})
	flow := hostedAccountClient{sessions: s.sessionStore, authority: s.subscriptionResolver.LPBSBaseURL, token: tokens.Token}.flow(source, s.credentialClient)
	s.router.HandleFunc("/api/v1/auth/hosted/account", flow.ServeHTTP).Methods(http.MethodPost)
	return true
}
