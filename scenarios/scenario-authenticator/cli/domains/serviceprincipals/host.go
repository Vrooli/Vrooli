package serviceprincipals

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	"connectrpc.com/connect"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"

	"github.com/vrooli/api-core/serviceprincipal"
	"scenario-authenticator/cli/internal/operatortoken"
	"scenario-authenticator/cli/internal/principalsync"
)

// authorityStore answers "is this credential issued" from the credential
// authority's metadata, never reading the credential.
type authorityStore struct{}

func (authorityStore) Issued(name, resource string) (bool, error) {
	authority, err := credentialauthority.Default()
	if err != nil {
		return false, err
	}
	identity, err := credentialauthority.ParseIdentity(serviceprincipal.CredentialIdentity(name, resource))
	if err != nil {
		return false, err
	}
	status := authority.Status(identity, serviceprincipal.CredentialField)
	if string(status.ProviderState) != "available" {
		return false, fmt.Errorf("credential authority %s: %s", status.ProviderState, status.ProviderDetail)
	}
	return status.Configured, nil
}

// rpcIssuer issues through scenario-authenticator's IssueServicePrincipal. The
// administrator token is obtained once, on the first issue, so a dry run never
// exchanges anything.
type rpcIssuer struct {
	client      accountsconnect.AccountsServiceClient
	accessToken string

	once  sync.Once
	token string
	err   error
}

func (i *rpcIssuer) Issue(ctx context.Context, name string) (principalsync.Issued, error) {
	i.once.Do(func() { i.token, i.err = operatortoken.Resolve(ctx, i.accessToken) })
	if i.err != nil {
		return principalsync.Issued{}, i.err
	}
	response, err := i.client.IssueServicePrincipal(ctx, connect.NewRequest(&accountsv1.IssueServicePrincipalRequest{AccessToken: i.token, Name: name}))
	if err != nil {
		var connectErr *connect.Error
		if errors.As(err, &connectErr) {
			return principalsync.Issued{}, errors.New(connectErr.Message())
		}
		return principalsync.Issued{}, err
	}
	return principalsync.Issued{
		Audience: response.Msg.GetAudience(), Scopes: response.Msg.GetScopes(), CredentialIdentity: response.Msg.GetCredentialIdentity(),
	}, nil
}

// vrooliLifecycle restarts scenario-authenticator through the control plane and
// waits for it, the supported way to restart a scenario.
type vrooliLifecycle struct{ stderr *os.File }

func (l vrooliLifecycle) Restart(ctx context.Context) error {
	for _, args := range [][]string{
		{"scenario", "restart", "scenario-authenticator"},
		{"scenario", "wait", "scenario-authenticator", "--json"},
	} {
		command := exec.CommandContext(ctx, "vrooli", args...)
		command.Stdout, command.Stderr = l.stderr, l.stderr
		if err := command.Run(); err != nil {
			return fmt.Errorf("vrooli %s: %w", strings.Join(args, " "), err)
		}
	}
	return nil
}
