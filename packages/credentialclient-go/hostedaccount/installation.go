package hostedaccount

import (
	"context"
	"net/http"
	"net/url"

	"github.com/vrooli/api-core/lpbsidentity"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentials "github.com/vrooli/vrooli/packages/credentialclient-go"
)

// Installation binds a single local workspace to an HTTPS product origin.
// The caller must run the handler behind its own authentication middleware.
type Installation struct {
	Product, Workspace, Source, Origin, Issuer string
}

func (i Installation) Owner(ctx context.Context, workspace string) (string, error) {
	return LocalOwner(ctx, i.Product, workspace, func(string) error {
		if workspace != i.Workspace {
			return ErrOwner
		}
		return nil
	})
}

func IsHTTPSOrigin(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && raw == "https://"+u.Host
}

// Open avoids opening the local vault for an unconfigured installation.
// A supplied client allows reuse of an already-open authority.
func (i Installation) Open(client credentials.Client) (*Flow, error) {
	role := lpbsidentity.HostedAccount
	if i.Product == "" || lpbsidentity.HostedClientFromSource(i.Source) != i.Product || i.Workspace == "" || !IsHTTPSOrigin(i.Origin) || !IsHTTPSOrigin(i.Issuer) {
		return nil, ErrUnavailable
	}
	if _, ok := role.SourceOf(role.Principal(i.Source)); !ok {
		return nil, ErrUnavailable
	}
	if client == nil {
		vault, err := authority.Default()
		if err != nil {
			return nil, err
		}
		client, err = credentials.NewClient(credentials.ClientOptions{Authority: vault})
		if err != nil {
			return nil, err
		}
	}
	tokens := role.NewTokens(i.Source, func(ctx context.Context) (string, error) {
		return client.Resolve(ctx, role.CredentialIdentity(i.Source), "credential")
	})
	return &Flow{Product: i.Product, Source: i.Source, Authority: i.Issuer, Credentials: client, Token: tokens.Token, Owner: i.Owner,
		SameOrigin: func(r *http.Request) bool {
			return len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == i.Origin
		},
	}, nil
}
