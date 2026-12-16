package auth

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
)

type loginFixture struct {
	accountsconnect.UnimplementedAccountsServiceHandler
	logins chan *accountsv1.LoginRequest
}

func (f loginFixture) Login(_ context.Context, request *connect.Request[accountsv1.LoginRequest]) (*connect.Response[accountsv1.LoginResponse], error) {
	f.logins <- request.Msg
	if request.Msg.GetMfaChallenge() == "" {
		return connect.NewResponse(&accountsv1.LoginResponse{MfaRequired: true, MfaChallenge: "fixture-challenge"}), nil
	}
	return connect.NewResponse(&accountsv1.LoginResponse{
		Account: &accountsv1.Account{Id: "reviewer", Email: "reviewer@example.test"},
		Tokens:  &accountsv1.TokenPair{Audience: "scenario-authenticator:source-ledger", AccessToken: "fixture-account-token"},
	}), nil
}

func (f loginFixture) ExchangeMachinePrincipal(context.Context, *connect.Request[accountsv1.ExchangeMachinePrincipalRequest]) (*connect.Response[accountsv1.LoginResponse], error) {
	return connect.NewResponse(&accountsv1.LoginResponse{
		Account: &accountsv1.Account{Id: "local-owner"},
		Tokens:  &accountsv1.TokenPair{Audience: "scenario-authenticator:default", AccessToken: "fixture-machine-token"},
	}), nil
}

func TestExplicitLoginResourceUsesMaskedAccountSignIn(t *testing.T) {
	fixture := loginFixture{logins: make(chan *accountsv1.LoginRequest, 2)}
	_, handler := accountsconnect.NewAccountsServiceHandler(fixture)
	// AF_UNIX paths must fit in sockaddr_un even under a long Go temp root.
	dir, err := os.MkdirTemp("/tmp", "auth-login-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(dir)) })
	socket := filepath.Join(dir, "auth.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	t.Setenv("VROOLI_AUTH_SOCKET", socket)
	localServer := &http.Server{Handler: handler, ReadHeaderTimeout: time.Second}
	t.Cleanup(func() { require.NoError(t, localServer.Close()) })
	go func() { _ = localServer.Serve(listener) }()

	api := httptest.NewServer(handler)
	t.Cleanup(api.Close)
	var output, prompt bytes.Buffer
	secrets := []string{"fixture-password", "654321"}
	h := &handlers{
		client: accountsconnect.NewAccountsServiceClient(api.Client(), api.URL),
		password: passwordSource{
			isTerminal: func() bool { return true },
			readSecret: func() ([]byte, error) {
				require.NotEmpty(t, secrets)
				secret := []byte(secrets[0])
				secrets = secrets[1:]
				return secret, nil
			},
			prompt: &prompt,
		},
	}
	run := func(resource string) error {
		output.Reset()
		prompt.Reset()
		return h.login(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
			Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{
				{Name: "resource"}, {Name: "email"}, {Name: "realm"}, {Name: "password-stdin", Bool: true},
			}},
			Flags: map[string]string{"email": "reviewer@example.test", "resource": resource},
			JSON:  true, Stdout: &output, Stderr: io.Discard,
		}))
	}

	require.NoError(t, run(""))
	require.Contains(t, output.String(), "fixture-machine-token")
	require.Empty(t, prompt.String())
	require.NoError(t, run("source-ledger"))
	require.Contains(t, output.String(), "fixture-account-token")
	require.Equal(t, "Password: \nAuthenticator code: \n", prompt.String())
	require.NotContains(t, output.String(), "fixture-password")
	require.NotContains(t, output.String(), "654321")
	require.Len(t, fixture.logins, 2)
	initial, completed := <-fixture.logins, <-fixture.logins
	require.Equal(t, "source-ledger", initial.GetResource())
	require.Equal(t, "source-ledger", completed.GetResource())
	require.Equal(t, initial.GetPassword(), completed.GetPassword())
	require.Empty(t, initial.GetMfaChallenge())
	require.Equal(t, "fixture-challenge", completed.GetMfaChallenge())
	require.Equal(t, "654321", completed.GetTotpCode())
}
