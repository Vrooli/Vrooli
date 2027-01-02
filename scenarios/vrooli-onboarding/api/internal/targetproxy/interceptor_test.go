package targetproxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodereach"
	credentialsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials"
	credentialsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials/credentialsv1connect"
	gitsourceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource/gitsourcev1connect"
	hostv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host"
	hostconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host/hostv1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	managedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
	operatorinputsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs"
	operatorinputsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs/operatorinputsv1connect"
	setupconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup/setupv1connect"
	supportv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support"
	supportconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support/supportv1connect"
	hosthandler "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/host"
	hostdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

type fakeReacher struct {
	request nodereach.ScenarioRequest
	result  []byte
	err     error
}

func (f *fakeReacher) CallScenario(_ context.Context, request nodereach.ScenarioRequest) ([]byte, error) {
	f.request = request
	return f.result, f.err
}

type stubService struct{}

func (stubService) ListOperatorInputs(context.Context, *connect.Request[operatorinputsv1.ListOperatorInputsRequest]) (*connect.Response[operatorinputsv1.ListOperatorInputsResponse], error) {
	return connect.NewResponse(&operatorinputsv1.ListOperatorInputsResponse{Version: 7}), nil
}

func (stubService) ResolveOperatorInputs(context.Context, *connect.Request[operatorinputsv1.ResolveOperatorInputsRequest]) (*connect.Response[operatorinputsv1.ResolveOperatorInputsResponse], error) {
	return connect.NewResponse(&operatorinputsv1.ResolveOperatorInputsResponse{}), nil
}

func TestInterceptorForwardsTheGeneratedProcedureWithoutAPIPath(t *testing.T) {
	remoteResponse, err := proto.Marshal(&operatorinputsv1.ListOperatorInputsResponse{Version: 9, Computer: &libraryv1.Computer{Id: "minimouse", Target: "local"}})
	if err != nil {
		t.Fatal(err)
	}
	reacher := &fakeReacher{result: remoteResponse}
	_, handler := operatorinputsconnect.NewOperatorInputsServiceHandler(stubService{}, connect.WithInterceptors(Interceptor(reacher, nil)))
	server := httptest.NewServer(testutil.AsPerson(handler))
	defer server.Close()
	client := operatorinputsconnect.NewOperatorInputsServiceClient(http.DefaultClient, server.URL)
	if _, err := client.ListOperatorInputs(context.Background(), connect.NewRequest(&operatorinputsv1.ListOperatorInputsRequest{Target: "minimouse"})); err != nil {
		t.Fatal(err)
	}
	if reacher.request.Procedure != operatorinputsconnect.OperatorInputsServiceListOperatorInputsProcedure {
		t.Fatalf("forwarded procedure = %q", reacher.request.Procedure)
	}
	if strings.Contains(reacher.request.Procedure, "/api/") {
		t.Fatalf("forwarded procedure contains REST prefix: %q", reacher.request.Procedure)
	}
}

func TestInterceptorLeavesLocalPathForHandler(t *testing.T) {
	reacher := &fakeReacher{}
	_, handler := operatorinputsconnect.NewOperatorInputsServiceHandler(stubService{}, connect.WithInterceptors(Interceptor(reacher, nil)))
	server := httptest.NewServer(testutil.AsPerson(handler))
	defer server.Close()
	client := operatorinputsconnect.NewOperatorInputsServiceClient(http.DefaultClient, server.URL)
	response, err := client.ListOperatorInputs(context.Background(), connect.NewRequest(&operatorinputsv1.ListOperatorInputsRequest{Target: "local"}))
	if err != nil {
		t.Fatal(err)
	}
	if response.Msg.GetVersion() != 7 || reacher.request.Procedure != "" {
		t.Fatalf("local response=%v forwarded=%q", response.Msg, reacher.request.Procedure)
	}
}

func TestInterceptorForwardsExplicitAuthorizationForRemoteTarget(t *testing.T) {
	remoteResponse, err := proto.Marshal(&operatorinputsv1.ListOperatorInputsResponse{Version: 11, Computer: &libraryv1.Computer{Id: "node-1", Target: "local"}})
	if err != nil {
		t.Fatal(err)
	}
	reacher := &fakeReacher{result: remoteResponse}
	_, handler := operatorinputsconnect.NewOperatorInputsServiceHandler(stubService{}, connect.WithInterceptors(Interceptor(reacher, nil)))
	server := httptest.NewServer(testutil.AsPerson(handler))
	defer server.Close()
	client := operatorinputsconnect.NewOperatorInputsServiceClient(http.DefaultClient, server.URL)
	request := connect.NewRequest(&operatorinputsv1.ListOperatorInputsRequest{Target: "node-1"})
	request.Header().Set("Authorization", "Bearer originating-principal")
	if _, err := client.ListOperatorInputs(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(reacher.request.Authorization); got != "Bearer originating-principal" {
		t.Fatalf("forwarded authorization = %q", got)
	}
}

// The first computer runs the others: a person at it needs no second sign-in for
// that. Bridge signs for them, so nobody whom this computer does not know gets there.
func TestWhoGoesOnToAnotherComputer(t *testing.T) {
	for name, test := range map[string]struct {
		who  authn.Config
		sent bool
	}{
		"a person at this computer": {knows(identity.SourcePersonalLocal, "vrooli-onboarding:read"), true},
		"the owner from elsewhere":  {knows(identity.SourceCloudflareAccess, "*"), true},
		"a guest without rights":    {knows(identity.SourceCloudflareAccess), false},
		"nobody":                    {authn.Config{}, false},
	} {
		reacher := &fakeReacher{result: mustMarshalOperatorInputResponse(t, 12)}
		_, handler := operatorinputsconnect.NewOperatorInputsServiceHandler(stubService{}, connect.WithInterceptors(Interceptor(reacher, nil)))
		server := httptest.NewServer(authn.Middleware(test.who)(handler))
		_, err := operatorinputsconnect.NewOperatorInputsServiceClient(http.DefaultClient, server.URL).ListOperatorInputs(t.Context(), connect.NewRequest(&operatorinputsv1.ListOperatorInputsRequest{Target: "node-1"}))
		server.Close()
		if sent := reacher.request.Procedure != ""; sent != test.sent || (err == nil) != test.sent {
			t.Errorf("%s: sent %v, %v", name, sent, err)
		}
		if !test.sent && connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("%s is refused with %v", name, err)
		}
	}
}

// A rule of another computer is changed from here like one at home. That computer
// decides whether it takes it, and nothing changes here.
func TestARuleOfAnotherComputerIsChangedThere(t *testing.T) {
	service := hostdomain.Service{
		PatchSafeguardConfigFn: func(context.Context, string, string, string, any) error {
			return errors.New("changed at the wrong computer")
		},
		SetNotificationRecipient: func(context.Context, string, string) error {
			return errors.New("changed at the wrong computer")
		},
	}
	reacher := &fakeReacher{}
	_, handler := hostconnect.NewHostServiceHandler(hosthandler.NewConnectHandler(service), connect.WithInterceptors(Interceptor(reacher, nil)))
	server := httptest.NewServer(testutil.AsPerson(handler))
	defer server.Close()
	client := hostconnect.NewHostServiceClient(http.DefaultClient, server.URL)

	rule := &hostv1.PatchHostSafeguardConfigRequest{Target: "node-1", SafeguardName: "firewall", ConfigKey: "mode", Value: structpb.NewStringValue("enabled")}
	if _, err := client.PatchHostSafeguardConfig(t.Context(), connect.NewRequest(rule)); err != nil {
		t.Fatal(err)
	}
	rule.Target = "local"
	var sent hostv1.PatchHostSafeguardConfigRequest
	if err := proto.Unmarshal(reacher.request.Body, &sent); err != nil || reacher.request.Procedure != hostconnect.HostServicePatchHostSafeguardConfigProcedure || !proto.Equal(&sent, rule) {
		t.Errorf("sent %q with %v, %v", reacher.request.Procedure, &sent, err)
	}
	if _, err := client.SetNotificationRecipient(t.Context(), connect.NewRequest(&hostv1.SetNotificationRecipientRequest{Target: "node-1", Subject: "me"})); err != nil || reacher.request.Procedure != hostconnect.HostServiceSetNotificationRecipientProcedure {
		t.Errorf("sent %q, %v", reacher.request.Procedure, err)
	}
}

// A browser that signs in comes back to the computer it is on.
func TestSigningInStaysAtItsOwnComputer(t *testing.T) {
	reacher := &fakeReacher{}
	_, handler := supportconnect.NewAccountServiceHandler(supportconnect.UnimplementedAccountServiceHandler{}, connect.WithInterceptors(Interceptor(reacher, nil)))
	server := httptest.NewServer(testutil.AsPerson(handler))
	defer server.Close()
	_, err := supportconnect.NewAccountServiceClient(http.DefaultClient, server.URL).StartSignIn(t.Context(), connect.NewRequest(&supportv1.StartSignInRequest{Target: "node-1"}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "at that computer itself") || reacher.request.Procedure != "" {
		t.Errorf("sent %q, %v", reacher.request.Procedure, err)
	}
}

// The value of a key is shown at its own computer only. A page about another one says
// where, and never that the computer is silent.
func TestAKeyOfAnotherComputerIsShownThere(t *testing.T) {
	reacher := &fakeReacher{}
	_, handler := credentialsconnect.NewCredentialsServiceHandler(credentialsconnect.UnimplementedCredentialsServiceHandler{}, connect.WithInterceptors(Interceptor(reacher, nil)))
	server := httptest.NewServer(testutil.AsPerson(handler))
	defer server.Close()
	_, err := credentialsconnect.NewCredentialsServiceClient(http.DefaultClient, server.URL).RevealCredential(t.Context(), connect.NewRequest(&credentialsv1.RevealCredentialRequest{Target: "node-1", LogicalId: "vrooli/demo", ConfirmReveal: true}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "open Cepheus on that computer to see this key") || reacher.request.Procedure != "" {
		t.Errorf("sent %q, %v", reacher.request.Procedure, err)
	}
}

// Procedures whose handlers act only on this account and installation refuse a
// remote target before forwarding can rewrite the target to local.
func TestLocalOnlyOperationsStayAtTheirComputer(t *testing.T) {
	for procedure, want := range map[string]string{
		managedconnect.ManagedServiceGetManagedRuntimeProcedure:          "managed connection is for that computer itself",
		managedconnect.ManagedServiceReviewManagedRuntimeProcedure:       "managed connection is for that computer itself",
		managedconnect.ManagedServiceConfirmManagedRuntimeProcedure:      "managed connection is for that computer itself",
		managedconnect.ManagedServiceReviewManagedRollbackProcedure:      "managed connection is for that computer itself",
		managedconnect.ManagedServiceConfirmManagedRollbackProcedure:     "managed connection is for that computer itself",
		managedconnect.ManagedServiceGetCompanionChoiceProcedure:         "managed connection is for that computer itself",
		managedconnect.ManagedServiceReviewCompanionChoiceProcedure:      "managed connection is for that computer itself",
		managedconnect.ManagedServiceConfirmCompanionChoiceProcedure:     "managed connection is for that computer itself",
		managedconnect.FullSetupServiceGetFullSetupProcedure:             "signed full local setup is for that computer itself",
		managedconnect.FullSetupServiceReviewFullSetupProcedure:          "signed full local setup is for that computer itself",
		managedconnect.FullSetupServiceConfirmFullSetupProcedure:         "signed full local setup is for that computer itself",
		managedconnect.FullSetupServiceVerifyFullSetupProcedure:          "signed full local setup is for that computer itself",
		managedconnect.FullSetupServiceReviewFullSetupUpgradeProcedure:   "signed full local setup is for that computer itself",
		managedconnect.FullSetupServiceConfirmFullSetupUpgradeProcedure:  "signed full local setup is for that computer itself",
		managedconnect.FullSetupServiceReviewFullSetupRollbackProcedure:  "signed full local setup is for that computer itself",
		managedconnect.FullSetupServiceConfirmFullSetupRollbackProcedure: "signed full local setup is for that computer itself",
		gitsourceconnect.GitSourceServiceInspectGitSourceProcedure:       "source builds run only at that computer itself",
		gitsourceconnect.GitSourceServiceExecuteGitSourceProcedure:       "source builds run only at that computer itself",
		gitsourceconnect.GitSourceServiceBindGitSourceProcedure:          "source builds run only at that computer itself",
		gitsourceconnect.GitSourceServicePlanGitSourceProcedure:          "source builds run only at that computer itself",
		setupconnect.SetupServiceExecuteLeavingProcedure:                 "remove Vrooli at that computer itself",
		setupconnect.SetupServiceVerifyLeavingProcedure:                  "remove Vrooli at that computer itself",
		hostconnect.HostServicePlanAccountToolProcedure:                  "optional account tools can be changed only at that computer itself",
		hostconnect.HostServiceApplyAccountToolProcedure:                 "optional account tools can be changed only at that computer itself",
	} {
		err := onlyAtThatComputer(procedure)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", procedure, err, want)
		}
	}
}

// someone is a person whom one sign-in knows, with these rights.
type someone struct {
	source identity.AuthSource
	scopes []string
}

func (s someone) Source() identity.AuthSource { return s.source }

func (s someone) VerifyRequest(context.Context, *http.Request) (identity.Principal, error) {
	return identity.Principal{Kind: identity.ActorHuman, Subject: "person", Verified: true, Source: s.source, Scopes: s.scopes}, nil
}

func knows(source identity.AuthSource, scopes ...string) authn.Config {
	return authn.Config{Providers: []authn.Provider{someone{source, scopes}}}
}

func mustMarshalOperatorInputResponse(t *testing.T, version int) []byte {
	t.Helper()
	body, err := proto.Marshal(&operatorinputsv1.ListOperatorInputsResponse{Version: int32(version), Computer: &libraryv1.Computer{Id: "node-1", Target: "local"}})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestSilenceIsExplainedInPlainWords(t *testing.T) {
	for _, one := range []struct {
		err  error
		code connect.Code
		says string
	}{
		{context.DeadlineExceeded, connect.CodeDeadlineExceeded, "in time"},
		{&nodereach.Error{Kind: nodereach.ErrMissingScope, Node: "node-1", Scope: "vrooli-onboarding:write"}, connect.CodePermissionDenied, "does not allow"},
		{&nodereach.Error{Kind: nodereach.ErrNodeUnavailable, Node: "node-1", Err: errors.New("offline")}, connect.CodeUnavailable, "does not answer"},
		{&nodereach.Error{Kind: nodereach.ErrTransport, Node: "node-1", Err: errors.New(`502: {"code":"failed_precondition","message":"target_incompatible"}`)}, connect.CodeFailedPrecondition, "too old"},
		{&nodereach.Error{Kind: nodereach.ErrTransport, Node: "node-1", Final: true, Detail: "another change is still being made", Err: errors.New("target_incompatible")}, connect.CodeFailedPrecondition, "another change is still being made"},
	} {
		err := mapError(one.err)
		if connect.CodeOf(err) != one.code || !strings.Contains(err.Error(), one.says) {
			t.Errorf("%v became %v", one.err, err)
		}
		if strings.Contains(err.Error(), "node") || strings.Contains(err.Error(), "vrooli-onboarding") {
			t.Errorf("not in plain words: %v", err)
		}
	}
}
