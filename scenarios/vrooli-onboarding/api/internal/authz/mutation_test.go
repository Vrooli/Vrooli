package authz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers/computersv1connect"
	credentialconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials/credentialsv1connect"
	houseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house/housev1connect"
	keysconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys/keysv1connect"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
)

func TestRequireMutationDeniesAnonymousAndUnderprivilegedCallers(t *testing.T) {
	if err := RequireMutation(context.Background()); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous code = %v, error = %v", connect.CodeOf(err), err)
	}
	underprivileged := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator-1", Verified: true,
		Source: identity.SourceScenarioAuthenticator, Scopes: []string{"vrooli-onboarding:read"},
	})
	if err := RequireMutation(underprivileged); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("underprivileged code = %v, error = %v", connect.CodeOf(err), err)
	}
}

func TestRequireMutationCarriesConfiguredRecoveryDetails(t *testing.T) {
	ctx := identity.WithStatus(context.Background(), identity.Status{
		Source:          identity.SourceCloudflareAccess,
		RecoveryURL:     "https://team.example.test/cdn-cgi/access/login",
		ProviderSources: []identity.AuthSource{identity.SourceCloudflareAccess},
	})
	err := RequireMutation(ctx)
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("code = %v, error = %v", connect.CodeOf(err), err)
	}
	connectErr, ok := err.(*connect.Error)
	if !ok {
		t.Fatalf("error type = %T, want *connect.Error", err)
	}
	if got := connectErr.Meta().Get("Vrooli-Auth-Recovery-Url"); got != "https://team.example.test/cdn-cgi/access/login" {
		t.Fatalf("recovery URL = %q", got)
	}
	if got := connectErr.Meta().Get("Vrooli-Auth-Source"); got != "cloudflare_access" {
		t.Fatalf("auth source = %q", got)
	}
	if got := connectErr.Meta().Get("Vrooli-Auth-Providers"); got != "cloudflare_access" {
		t.Fatalf("auth providers = %q", got)
	}
}

func TestRequireMutationDeniesAgentsAndAcceptsScopedHuman(t *testing.T) {
	agent := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorAgent, Subject: "run-1", Verified: true,
		Source: identity.SourceAgentProvenance, Scopes: []string{MutationCapability},
	})
	if err := RequireMutation(agent); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("agent code = %v, error = %v", connect.CodeOf(err), err)
	}
	human := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator-1", Verified: true,
		Source: identity.SourceScenarioAuthenticator, Scopes: []string{MutationCapability},
	})
	if err := RequireMutation(human); err != nil {
		t.Fatalf("scoped human rejected: %v", err)
	}
}

// At this computer the platform vouches for whoever asks. That is enough for a
// person, and never for a caller that says it is an agent.
func TestAnAgentNeverSaysYes(t *testing.T) {
	person := func(source identity.AuthSource, scopes ...string) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator-1", Verified: true, Source: source, Scopes: scopes})
	}
	agent := func(ctx context.Context, status string) context.Context {
		claim := provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: status, RunID: "run-1"}
		if status != provenance.VerificationVerified {
			claim.Actor = provenance.ActorOperator
		}
		return provenance.NewContext(ctx, claim)
	}
	local, elsewhere := person(identity.SourcePersonalLocal, MutationCapability), person(identity.SourceScenarioAuthenticator, MutationCapability)
	for name, test := range map[string]struct {
		caller  context.Context
		allowed bool
	}{
		"a person at this computer":        {local, true},
		"a person from another computer":   {elsewhere, true},
		"a person who may only look":       {person(identity.SourceScenarioAuthenticator, "vrooli-onboarding:read"), false},
		"an agent at this computer":        {agent(local, provenance.VerificationVerified), false},
		"an agent with a person's sign-in": {agent(elsewhere, provenance.VerificationVerified), false},
		"an agent when the sign-in is off": {agent(person(identity.SourceUIFailOpen, "*"), provenance.VerificationVerified), false},
		"an agent nobody can check now":    {agent(local, provenance.VerificationUnavailable), false},
		"an agent alone":                   {agent(context.Background(), provenance.VerificationVerified), false},
	} {
		err := RequireMutation(test.caller)
		if (err == nil) != test.allowed {
			t.Errorf("%s: %v", name, err)
		}
		if strings.HasPrefix(name, "an agent") && !errors.Is(err, ErrNeedsPerson) {
			t.Errorf("%s is not told that a person has to say yes: %v", name, err)
		}
	}
}

// Every change, and every look at a key, is behind the same rule.
func TestWhatTakesAPerson(t *testing.T) {
	for _, procedure := range []string{
		libraryconnect.LibraryServiceApplyChangeProcedure, houseconnect.HouseServiceSetWorldProcedure, keysconnect.KeysServiceCheckKeyProcedure,
		credentialconnect.CredentialsServiceRevealCredentialProcedure, credentialconnect.CredentialsServiceProvisionCredentialProcedure,
	} {
		if effect, known := ClassifyProcedure(procedure); !known || (effect != OperationEffectMutation && effect != OperationEffectReveal) {
			t.Errorf("%s takes no person", procedure)
		}
	}
	for _, procedure := range []string{libraryconnect.LibraryServicePlanChangeProcedure, libraryconnect.LibraryServiceListAppsProcedure, keysconnect.KeysServiceListKeysProcedure} {
		if effect, _ := ClassifyProcedure(procedure); effect != OperationEffectRead {
			t.Errorf("an agent may not use %s", procedure)
		}
	}
}

// Whoever may only look can follow a rented computer on its way out. Its name is
// the yes that sends it there, and that takes a person.
func TestFollowingARentedComputerIsLooking(t *testing.T) {
	_, handler := computersconnect.NewComputersServiceHandler(computersconnect.UnimplementedComputersServiceHandler{}, connect.WithInterceptors(MutationInterceptor()))
	server := httptest.NewServer(handler)
	defer server.Close()
	client := computersconnect.NewComputersServiceClient(http.DefaultClient, server.URL)
	for name, want := range map[string]connect.Code{"": connect.CodeUnimplemented, "Big one": connect.CodeUnauthenticated, " ": connect.CodeUnauthenticated} {
		_, err := client.GiveBack(t.Context(), connect.NewRequest(&computersv1.GiveBackRequest{Target: "node-1", ConfirmName: name}))
		if connect.CodeOf(err) != want {
			t.Errorf("the name %q: %v, not %v", name, err, want)
		}
	}
	// The same field on another call stays a change with and without a name.
	if _, err := client.ForgetComputer(t.Context(), connect.NewRequest(&computersv1.ForgetComputerRequest{Target: "node-1"})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("forgetting a computer: %v", err)
	}
}

func TestIsMutationProcedureCoversDeclaredWriteBoundary(t *testing.T) {
	for _, procedure := range []string{
		"/vrooli.vrooli_onboarding.v1.apply.ApplyService/ReviewApply",
		"/vrooli.vrooli_onboarding.v1.apply.ApplyService/StartApply",
		"/vrooli.vrooli_onboarding.v1.apply.ApplyService/CancelApply",
		"/vrooli.vrooli_onboarding.v1.credentials.CredentialsService/ProvisionCredential",
		"/vrooli.vrooli_onboarding.v1.host.HostService/PatchHostSafeguardConfig",
		"/vrooli.vrooli_onboarding.v1.host.HostService/SetNotificationRecipient",
		"/vrooli.vrooli_onboarding.v1.operatorinputs.OperatorInputsService/ResolveOperatorInputs",
		"/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/PatchOperatorState",
		"/vrooli.vrooli_onboarding.v1.selection.SelectionService/CreateHandoff",
	} {
		if !IsMutationProcedure(procedure) {
			t.Errorf("mutation procedure not protected: %s", procedure)
		}
	}
	if IsMutationProcedure("/vrooli.vrooli_onboarding.v1.apply.ApplyService/GetApplyPlan") {
		t.Fatal("read procedure was classified as a mutation")
	}
}

func TestRevealProcedureUsesRevealEffect(t *testing.T) {
	procedure := "/vrooli.vrooli_onboarding.v1.credentials.CredentialsService/RevealCredential"
	effect, classified := ClassifyProcedure(procedure)
	if !classified {
		t.Fatalf("reveal procedure has no authorization classification")
	}
	if effect != OperationEffectReveal {
		t.Fatalf("reveal effect = %v, want OperationEffectReveal", effect)
	}
	if IsMutationProcedure(procedure) {
		t.Fatal("reveal must not be classified as a plain mutation")
	}
}
