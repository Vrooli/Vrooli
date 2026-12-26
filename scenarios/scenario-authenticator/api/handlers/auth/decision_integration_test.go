package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/owneridentity"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
	"scenario-authenticator/handlers/jwks"
)

type decisionResolver string

func (r decisionResolver) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return string(r), nil
}

// Exercise the actual Connect endpoint, signing key publication and the same
// relying-party verifier used by Notification Hub, over isolated HTTP.
func TestDecisionProofOverHTTPVerifiesOnlyForItsDecision(t *testing.T) {
	h := newHarness(t)
	registered := h.register(t, "owner@example.test", "Passw0rd")
	mux := http.NewServeMux()
	path, handler := accountsconnect.NewAccountsServiceHandler(h.h)
	mux.Handle(path, handler)
	mux.Handle(jwks.Path, jwks.NewHandler(h.signer.Keys()))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	ctx := context.Background()
	client := accountsconnect.NewAccountsServiceClient(server.Client(), server.URL)
	digest := strings.Repeat("a", 64)
	response, err := client.VerifyDecision(ctx, connect.NewRequest(&accountsv1.VerifyDecisionRequest{
		Credentials: &accountsv1.LoginRequest{Email: "owner@example.test", Password: "Passw0rd"}, DecisionDigest: digest,
	}))
	if err != nil {
		t.Fatal(err)
	}
	verify := func(audience string) (owneridentity.Identity, error) {
		return owneridentity.NewClient(owneridentity.Config{Resolver: decisionResolver(server.URL), Audience: audience}).Validate(ctx, response.Msg.GetProof())
	}
	identity, err := verify("scenario-authenticator:decision:" + digest)
	if err != nil || identity.Subject != registered.Account.Id {
		t.Fatalf("decision identity = %+v, err = %v", identity, err)
	}
	for _, audience := range []string{owneridentity.ExpectedAudience, "scenario-authenticator:decision:" + strings.Repeat("b", 64)} {
		if _, err := verify(audience); err == nil {
			t.Fatalf("proof accepted for %q", audience)
		}
	}
}
