package sessions

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	sessionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/sessions"
	sessionsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/sessions/sessions_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

type sessionServiceStub struct {
	listRequest       *sessionsv1.ListSessionsRequest
	revokeRequest     *sessionsv1.RevokeSessionRequest
	authorizedRequest *sessionsv1.RevokeAuthorizedSessionRequest
	revokeAllRequest  *sessionsv1.RevokeAllSessionsRequest
	listResponse      *sessionsv1.ListSessionsResponse
	revokeError       error
	allResponse       *sessionsv1.RevokeAllSessionsResponse
}

func (s *sessionServiceStub) ListSessions(_ context.Context, req *connect.Request[sessionsv1.ListSessionsRequest]) (*connect.Response[sessionsv1.ListSessionsResponse], error) {
	s.listRequest = req.Msg
	return connect.NewResponse(s.listResponse), nil
}

func (s *sessionServiceStub) RevokeSession(_ context.Context, req *connect.Request[sessionsv1.RevokeSessionRequest]) (*connect.Response[sessionsv1.RevokeSessionResponse], error) {
	s.revokeRequest = req.Msg
	return connect.NewResponse(&sessionsv1.RevokeSessionResponse{}), nil
}

func (s *sessionServiceStub) RevokeAuthorizedSession(_ context.Context, req *connect.Request[sessionsv1.RevokeAuthorizedSessionRequest]) (*connect.Response[sessionsv1.RevokeSessionResponse], error) {
	s.authorizedRequest = req.Msg
	if s.revokeError != nil {
		return nil, s.revokeError
	}
	return connect.NewResponse(&sessionsv1.RevokeSessionResponse{}), nil
}

func (s *sessionServiceStub) RevokeAllSessions(_ context.Context, req *connect.Request[sessionsv1.RevokeAllSessionsRequest]) (*connect.Response[sessionsv1.RevokeAllSessionsResponse], error) {
	s.revokeAllRequest = req.Msg
	return connect.NewResponse(s.allResponse), nil
}

func sessionCommands(t *testing.T, service *sessionServiceStub) (map[string]cliapp.Command, *cliapp.ScenarioApp) {
	t.Helper()
	basePath, serviceHandler := sessionsconnect.NewSessionsServiceHandler(service)
	mux := http.NewServeMux()
	mux.Handle(basePath, serviceHandler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	t.Setenv("VROOLI_SESSION_TEST_CONFIG", t.TempDir())
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name:             "scenario-authenticator",
		DefaultAPIBase:   server.URL,
		ConfigDirEnvVars: []string{"VROOLI_SESSION_TEST_CONFIG"},
	})
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(core, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	commands := make(map[string]cliapp.Command, len(group.Subcommands))
	for _, command := range group.Subcommands {
		commands[command.Name] = command
	}
	return commands, core
}

func TestListUsesTheOwnerTokenAndRendersSessionDetails(t *testing.T) {
	created := time.Date(2026, 11, 21, 17, 42, 0, 0, time.UTC)
	service := &sessionServiceStub{listResponse: &sessionsv1.ListSessionsResponse{Sessions: []*sessionsv1.Session{{
		Id: "session-7", IpAddress: "192.0.2.11", UserAgent: "desktop-client", CreatedAt: timestamppb.New(created),
	}}}}
	commands, core := sessionCommands(t, service)
	out, err := cliapptest.RunCommand(t, commands["list"], core, "--access-token", "owner-token")
	if err != nil {
		t.Fatalf("list: %v\n%s", err, out)
	}
	if service.listRequest == nil || service.listRequest.AccessToken != "owner-token" {
		t.Fatalf("ListSessions request = %+v, want owner token", service.listRequest)
	}
	for _, want := range []string{"Found 1 active session(s).", "session-7", "192.0.2.11", "desktop-client", created.Format(time.RFC3339)} {
		if !strings.Contains(out, want) {
			t.Errorf("list output lacks %q:\n%s", want, out)
		}
	}
}

func TestRevokeUsesTheRequestedSessionAndReportsIdempotentResult(t *testing.T) {
	service := &sessionServiceStub{}
	commands, core := sessionCommands(t, service)
	out, err := cliapptest.RunCommand(t, commands["revoke"], core, "session-8")
	if err != nil {
		t.Fatalf("revoke: %v\n%s", err, out)
	}
	if service.revokeRequest == nil || service.revokeRequest.SessionId != "session-8" {
		t.Fatalf("RevokeSession request = %+v, want session-8", service.revokeRequest)
	}
	if !strings.Contains(out, "Revoked session session-8 (idempotent).") {
		t.Fatalf("revoke output = %q", out)
	}
}

func TestAuthorizedRevokeCarriesBothCredentialAndSession(t *testing.T) {
	service := &sessionServiceStub{}
	commands, core := sessionCommands(t, service)
	out, err := cliapptest.RunCommand(t, commands["revoke-authorized"], core, "--access-token", "admin-token", "session-9")
	if err != nil {
		t.Fatalf("revoke-authorized: %v\n%s", err, out)
	}
	if got := service.authorizedRequest; got == nil || got.AccessToken != "admin-token" || got.SessionId != "session-9" {
		t.Fatalf("RevokeAuthorizedSession request = %+v, want admin token and session-9", got)
	}
	if !strings.Contains(out, "Revoked session session-9 (authorized, idempotent).") {
		t.Fatalf("revoke-authorized output = %q", out)
	}
}

func TestAuthorizedRevokePreservesPermissionDenial(t *testing.T) {
	service := &sessionServiceStub{revokeError: connect.NewError(connect.CodePermissionDenied, errors.New("session belongs to another owner"))}
	commands, core := sessionCommands(t, service)
	out, err := cliapptest.RunCommand(t, commands["revoke-authorized"], core, "--access-token", "owner-token", "foreign-session")
	if err == nil || !strings.Contains(err.Error(), `revoke authorized session "foreign-session"`) || !strings.Contains(err.Error(), "permission_denied") {
		t.Fatalf("error = %v, want operation and permission status; output=%q", err, out)
	}
	if got := service.authorizedRequest; got == nil || got.AccessToken != "owner-token" || got.SessionId != "foreign-session" {
		t.Fatalf("denied request = %+v, want owner token and foreign session", got)
	}
}

func TestRevokeAllReportsTheServerCountForTheOwner(t *testing.T) {
	service := &sessionServiceStub{allResponse: &sessionsv1.RevokeAllSessionsResponse{RevokedCount: 3}}
	commands, core := sessionCommands(t, service)
	out, err := cliapptest.RunCommand(t, commands["revoke-all"], core, "--access-token", "owner-token")
	if err != nil {
		t.Fatalf("revoke-all: %v\n%s", err, out)
	}
	if service.revokeAllRequest == nil || service.revokeAllRequest.AccessToken != "owner-token" {
		t.Fatalf("RevokeAllSessions request = %+v, want owner token", service.revokeAllRequest)
	}
	if !strings.Contains(out, "Revoked 3 session(s).") {
		t.Fatalf("revoke-all output = %q", out)
	}
}
