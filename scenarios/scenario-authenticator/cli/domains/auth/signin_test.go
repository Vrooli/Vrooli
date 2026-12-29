package auth

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
)

// A change is made with a session the person signed in, never with the local
// exchange, which the fixture would hand to anyone asking.
func TestAChangeIsMadeWithAPasswordSessionOrAGivenToken(t *testing.T) {
	fixture := loginFixture{logins: make(chan *accountsv1.LoginRequest, 4)}
	_, handler := accountsconnect.NewAccountsServiceHandler(fixture)
	api := httptest.NewServer(handler)
	t.Cleanup(api.Close)

	var prompt bytes.Buffer
	secrets := []string{"fixture-password", "654321"}
	h := &handlers{
		client: accountsconnect.NewAccountsServiceClient(api.Client(), api.URL),
		password: passwordSource{
			isTerminal: func() bool { return true },
			readSecret: func() ([]byte, error) {
				secret := []byte(secrets[0])
				secrets = secrets[1:]
				return secret, nil
			},
			stdin:  strings.NewReader("reviewer@example.test\n"),
			prompt: &prompt,
		},
	}
	change := func(args ...string) (string, error) {
		ctx, err := cliapp.NewTestRunContextFromArgs(cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "sign-in", Bool: true}, {Name: "access-token"}}}, args, nil, nil, nil)
		require.NoError(t, err)
		return h.changeToken(ctx)
	}

	for _, args := range [][]string{nil, {"--sign-in", "--access-token", "given"}} {
		_, err := change(args...)
		require.Error(t, err)
	}
	token, err := change("--access-token", "given")
	require.NoError(t, err)
	require.Equal(t, "given", token)
	token, err = change("--sign-in")
	require.NoError(t, err)
	require.Equal(t, "fixture-account-token", token)
	require.Equal(t, "Email: Password: \nAuthenticator code: \n", prompt.String())
	require.Equal(t, "reviewer@example.test", (<-fixture.logins).GetEmail())

	h.password.isTerminal = func() bool { return false }
	_, err = change("--sign-in")
	require.Error(t, err, "a program without a terminal was asked for a password")
}
