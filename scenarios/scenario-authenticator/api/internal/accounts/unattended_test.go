package accounts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"scenario-authenticator/internal/authcrypto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/serviceprincipal"
)

// The declared agent-manager principal of the fixture, and a session without a
// password: what setup and `sync --apply` hold.
func unattendedFixture(t *testing.T) (servicePrincipalFixture, *serviceprincipal.Declaration, string) {
	t.Helper()
	f := newServicePrincipalFixture(t)
	declaration := &serviceprincipal.Declaration{Name: "agent-manager", Resource: "web-console", Audience: "scenario-authenticator:web-console", Scopes: []string{"web-console:write"}}
	f.service.declarations = func() []serviceprincipal.Declaration { return []serviceprincipal.Declaration{*declaration} }
	exchanged, err := f.service.ExchangeMachinePrincipal(context.Background(), "disposable-host", "unix:1000", "", RequestMeta{})
	require.NoError(t, err)
	return f, declaration, exchanged.AccessToken
}

func TestADeclaredPrincipalNeedsNoPasswordAndIsNeverAPerson(t *testing.T) {
	f, _, program := unattendedFixture(t)
	ctx := context.Background()
	_, err := f.service.IssueServicePrincipal(ctx, program, "agent-manager", RequestMeta{})
	require.NoError(t, err)
	access, err := f.service.ExchangeServiceCredential(ctx, f.custody.values["agent-manager/web-console"], RequestMeta{})
	require.NoError(t, err)

	// Verified the way a relying app verifies it.
	public := publicKeys(t, f.signer)
	verifier := authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{JWKSURL: public, Audience: "scenario-authenticator:web-console", Now: f.service.clock.Now})
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("Authorization", "Bearer "+access.AccessToken)
	principal, err := authn.Config{Providers: []authn.Provider{verifier}}.Authenticate(ctx, r)
	require.NoError(t, err)
	require.True(t, principal.Verified)
	assert.Equal(t, identity.ActorService, principal.Kind)
	assert.Empty(t, principal.Roles)
	assert.False(t, authn.ProvenOwner(principal, "web-console:write"))
	_, err = f.service.SetRoles(ctx, access.AccessToken, "", []string{"admin"}, RequestMeta{})
	assert.Error(t, err)
}

func TestIssuingWithoutAPasswordIsBoundByWhatTheTreeDeclares(t *testing.T) {
	cases := map[string]func(f servicePrincipalFixture, d *serviceprincipal.Declaration){
		"the switch is off":      func(f servicePrincipalFixture, _ *serviceprincipal.Declaration) { f.service.unattendedOff = true },
		"the tree was not found": func(f servicePrincipalFixture, _ *serviceprincipal.Declaration) { f.service.declarations = nil },
		"nothing declares it":    func(_ servicePrincipalFixture, d *serviceprincipal.Declaration) { d.Name = "other" },
		"the scopes differ": func(_ servicePrincipalFixture, d *serviceprincipal.Declaration) {
			d.Scopes = []string{"web-console:read"}
		},
		"the resource differs": func(_ servicePrincipalFixture, d *serviceprincipal.Declaration) { d.Resource = "elsewhere" },
		"the audience differs": func(_ servicePrincipalFixture, d *serviceprincipal.Declaration) {
			d.Audience = "scenario-authenticator:default"
		},
	}
	for _, scope := range []string{"scenario-authenticator:write", "compute-manager:write", "treasury:write", "treasury:x402-settle", "lpbs:admin-recovery.reset", "a-scope:nobody-listed"} {
		cases["it is declared with "+scope] = func(f servicePrincipalFixture, d *serviceprincipal.Declaration) {
			d.Scopes = []string{scope}
			profile := f.service.servicePrincipals["agent-manager"]
			profile.Scopes = []string{scope}
			f.service.servicePrincipals["agent-manager"] = profile
		}
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f, declaration, program := unattendedFixture(t)
			change(f, declaration)
			_, err := f.service.IssueServicePrincipal(context.Background(), program, "agent-manager", RequestMeta{})
			assert.ErrorIs(t, err, ErrAdministrationRefused)
			assert.Empty(t, f.custody.values)
			// The person, with their password, still can.
			_, err = f.service.IssueServicePrincipal(context.Background(), f.admin, "agent-manager", RequestMeta{})
			assert.NoError(t, err)
		})
	}
}

// Setup issues these three from the checked-in tree; none may start to need a
// password unnoticed.
func TestSetupsPrincipalsNeedNoPassword(t *testing.T) {
	declarations := TreeDeclarations("../../../../..")
	f := newServicePrincipalFixture(t)
	f.service.declarations = declarations
	found := 0
	for _, d := range declarations() {
		switch d.Name {
		case "compute-manager-event-publisher", "compute-manager-ask-reader", "compute-manager-money-ledger-invoice-writer":
			found++
			f.service.resourceAudiences[d.Resource] = d.Audience
			assert.Empty(t, f.service.unattendedRefusal(context.Background(), ServicePrincipalProfile{Name: d.Name, Resource: d.Resource, Scopes: d.Scopes}), d.Name)
		}
	}
	assert.Equal(t, 3, found)
}

func TestABrokenDeclarationFileHoldsBackOnlyItself(t *testing.T) {
	root := t.TempDir()
	for scenario, content := range map[string]string{
		"good": `{"principals":[{"name":"good-one","resource":"web-console","audience":"scenario-authenticator:web-console","scopes":["web-console:read"]}]}`,
		"bad":  `not json`,
	} {
		path := filepath.Join(root, "scenarios", scenario, filepath.FromSlash(serviceprincipal.DeclarationFile))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	got := TreeDeclarations(root)()
	require.Len(t, got, 1)
	assert.Equal(t, "good-one", got[0].Name)
}

func publicKeys(t *testing.T, signer *authcrypto.Signer) string {
	t.Helper()
	keys := signer.Keys()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": keys.KID(), "kty": "RSA", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(keys.Public().N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(keys.Public().E)).Bytes()),
		}}})
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestOnlyDeclaredQualificationScopeIsAuthorizedForSetup(t *testing.T) {
	f := newServicePrincipalFixture(t)
	f.service.declarations = TreeDeclarations("../../../../..")
	f.service.resourceAudiences["test-genie"] = "scenario-authenticator:test-genie"
	profile := ServicePrincipalProfile{Name: "deployment-manager-test-genie-qualification", Resource: "test-genie", Scopes: []string{"test-genie:qualification"}}
	assert.Empty(t, f.service.unattendedRefusal(context.Background(), profile))
	profile.Scopes = []string{"test-genie:write"}
	assert.Equal(t, "scope_needs_password", f.service.unattendedRefusal(context.Background(), profile))
}
