// Package readerauth binds Test Genie's qualification reads to the service
// principals declared for setup. Only the credential authority sees the key.
package readerauth

import (
	"context"
	"net/http"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

type reader struct{ principal, resource, audience, scope string }

var (
	Source   = reader{"test-genie-s2c-source-reader", "scenario-to-cloud", "scenario-authenticator:default", "scenario-to-cloud:read"}
	Artifact = reader{"test-genie-s2d-artifact-reader", "scenario-to-desktop", "scenario-authenticator:scenario-to-desktop", "scenario-to-desktop:read"}
)

// Authorization returns a per-client token source. Resolve the credential only
// during exchange, and let servicetoken cache a valid, identity-checked token.
func (r reader) Authorization() func(context.Context) (string, error) {
	tokens := servicetoken.New(servicetoken.Config{
		Name:   "test-genie " + r.resource + " reader",
		Expect: servicetoken.ExpectIdentity(r.principal, r.audience, r.scope),
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/" + r.principal + "/" + r.resource)
			if err != nil {
				return "", err
			}
			return authority.Require(identity, "credential")
		},
	}, servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(http.DefaultClient, func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
	})))
	return tokens.Authorization
}
