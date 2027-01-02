package server

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"context"
	"net/http"
	"testing"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	applyconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/apply/applyv1connect"
	credentialconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials/credentialsv1connect"
	hostconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host/hostv1connect"
	operatorinputsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs/operatorinputsv1connect"
	operatorstateconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorstate/operatorstatev1connect"
	selectionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/selection/selectionv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/modules"
)

func TestRemoteMutationCannotUseLoopbackPersonalLocalShortcut(t *testing.T) {
	server := New(fakecomputer.Auth())
	request := newJSONRequest(http.MethodPost, "/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/PatchOperatorState", `{"target":"local"}`)
	request.RemoteAddr = "198.51.100.20:44000"
	response := recordRequest(server.Handler(), request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous remote mutation = %d: %s", response.Code, response.Body.String())
	}
}

// everyChange is every call that changes something, or shows a key.
func everyChange(t *testing.T) []string {
	t.Helper()
	var procedures []string
	for _, entry := range modules.AllProtoFiles() {
		services := entry.File.Services()
		for index := range services.Len() {
			service := services.Get(index)
			for method := range service.Methods().Len() {
				procedure := "/" + string(service.FullName()) + "/" + string(service.Methods().Get(method).Name())
				if effect, _ := authz.ClassifyProcedure(procedure); effect == authz.OperationEffectMutation || effect == authz.OperationEffectReveal {
					procedures = append(procedures, procedure)
				}
			}
		}
	}
	if len(procedures) == 0 {
		t.Fatal("no call changes anything")
	}
	return procedures
}

func TestEveryDeclaredMutationRouteRejectsAnonymousRemoteRequests(t *testing.T) {
	server := New(fakecomputer.Auth())
	procedures := everyChange(t)
	for _, procedure := range procedures {
		t.Run(procedure, func(t *testing.T) {
			request := newJSONRequest(http.MethodPost, procedure, `{}`)
			request.RemoteAddr = "198.51.100.20:44000"
			request.Header.Set("Origin", "https://attacker.example")
			request.Header.Set("X-Forwarded-For", "127.0.0.1")
			request.Header.Set("X-Real-IP", "127.0.0.1")
			request.Header.Set("X-Forwarded-Host", "localhost")
			request.Header.Set("Authorization", "Bearer forged-local-token")
			response := recordRequest(server.Handler(), request)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("anonymous remote mutation = %d: %s", response.Code, response.Body.String())
			}
		})
	}
}

// TestEveryDeclaredMutationRouteRejectsProviderAuthorityFailures keeps the
// production mutation boundary fail-closed when authentication has identified
// a token as invalid (for example, a wrong audience) or expired. The provider
// owns claim verification; this matrix proves no onboarding handler treats a
// failed provider result as a usable principal or reaches a side effect.
func TestEveryDeclaredMutationRouteRejectsProviderAuthorityFailures(t *testing.T) {
	procedures := everyChange(t)
	for _, tc := range []struct {
		name  string
		class identity.FailureClass
	}{
		{name: "wrong audience", class: identity.FailureInvalid},
		{name: "expired authority", class: identity.FailureExpired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := New(fakecomputer.Auth())
			server.auth = authn.Config{Providers: []authn.Provider{authorityFailureProvider{class: tc.class}}}
			for _, procedure := range procedures {
				t.Run(procedure, func(t *testing.T) {
					request := newJSONRequest(http.MethodPost, procedure, `{}`)
					// Use a home address so this reaches the mutation check even
					// when the API refuses unknown websites before routing.
					request.Host = "192.168.77.5"
					request.RemoteAddr = "192.168.77.8:44000"
					request.Header.Set("Origin", "https://192.168.77.5")
					request.Header.Set("Authorization", "Bearer structurally-valid-but-rejected")
					response := recordRequest(server.Handler(), request)
					if response.Code != http.StatusUnauthorized {
						t.Fatalf("provider failure reached mutation boundary with status %d: %s", response.Code, response.Body.String())
					}
				})
			}
		})
	}
}

func TestEveryDeclaredMutationRouteAcceptsAuthenticatedLocalAdmission(t *testing.T) {
	procedures := []string{
		applyconnect.ApplyServiceStartApplyProcedure,
		applyconnect.ApplyServiceReviewApplyProcedure,
		applyconnect.ApplyServiceCancelApplyProcedure,
		credentialconnect.CredentialsServiceProvisionCredentialProcedure,
		hostconnect.HostServicePatchHostSafeguardConfigProcedure,
		hostconnect.HostServiceSetNotificationRecipientProcedure,
		operatorinputsconnect.OperatorInputsServiceResolveOperatorInputsProcedure,
		operatorstateconnect.OperatorStateServicePatchOperatorStateProcedure,
		selectionconnect.SelectionServiceCreateHandoffProcedure,
	}
	for _, procedure := range procedures {
		t.Run(procedure, func(t *testing.T) {
			request := newJSONRequest(http.MethodPost, procedure, `{}`)
			request.RemoteAddr = "127.0.0.1:44000"
			request.Header.Set("Authorization", "LocalSession test-personal-local-session")
			response := recordRequest(New(fakecomputer.Auth()).Handler(), request)
			if response.Code == http.StatusUnauthorized || response.Code == http.StatusForbidden {
				t.Fatalf("authenticated local mutation was rejected at admission with status %d: %s", response.Code, response.Body.String())
			}
		})
	}
}

type authorityFailureProvider struct {
	class identity.FailureClass
}

func (p authorityFailureProvider) Source() identity.AuthSource {
	return identity.SourceScenarioAuthenticator
}

func (p authorityFailureProvider) VerifyRequest(context.Context, *http.Request) (identity.Principal, error) {
	return identity.Principal{}, identity.NewFailure(p.class, p.Source())
}
