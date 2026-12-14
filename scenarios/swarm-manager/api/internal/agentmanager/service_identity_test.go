package agentmanager

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/servicetoken"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

type fixtureServiceTokens struct {
	token string
	err   error
}

func (s fixtureServiceTokens) Token(context.Context) (string, error) { return s.token, s.err }

type serviceGoalHandler struct {
	apiconnect.UnimplementedAgentManagerServiceHandler
	taskAuthorization string
	runAuthorization  string
	taskIdentity      string
	runIdentity       string
	taskOperations    string
	runOperations     string
}

func (h *serviceGoalHandler) CreateTask(_ context.Context, r *connect.Request[apipb.CreateTaskRequest]) (*connect.Response[apipb.CreateTaskResponse], error) {
	h.taskAuthorization = r.Header().Get("Authorization")
	h.taskIdentity = r.Header().Get("X-Agent-Identity-Token")
	h.taskOperations = r.Header().Get("X-Agent-Operation-Token")
	return connect.NewResponse(&apipb.CreateTaskResponse{Task: &domainpb.Task{Id: "task-fixture"}}), nil
}

func (h *serviceGoalHandler) CreateRun(_ context.Context, r *connect.Request[apipb.CreateRunRequest]) (*connect.Response[apipb.CreateRunResponse], error) {
	h.runAuthorization = r.Header().Get("Authorization")
	h.runIdentity = r.Header().Get("X-Agent-Identity-Token")
	h.runOperations = r.Header().Get("X-Agent-Operation-Token")
	return connect.NewResponse(&apipb.CreateRunResponse{Run: &domainpb.Run{Id: "run-fixture"}}), nil
}

func TestCreateGoalRunUsesInjectedServiceIdentityWithoutSecrets(t *testing.T) {
	h := &serviceGoalHandler{}
	path, handler := apiconnect.NewAgentManagerServiceHandler(h)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()

	tokens := fixtureServiceTokens{token: "fixture-access-token"}
	service := &AgentService{
		client:        NewHTTPClientWithResolver(func(context.Context) (string, error) { return server.URL, nil }, server.Client()),
		serviceTokens: tokens,
		profileKey:    "swarm-manager/goal-work",
		profileIDs:    map[string]string{"swarm-manager/goal-work": "profile-fixture"},
		enabled:       true,
	}
	ctx, err := service.PrepareServiceCreateRunCaller(context.Background())
	if err != nil {
		t.Fatalf("prepare service caller: %v", err)
	}
	created, err := service.CreateGoalRun(ctx, GoalRunRequest{ProfileKey: "swarm-manager/goal-work", Prompt: "bounded fixture", Until: "finish after fixture", IdempotencyKey: "goal-fixture"})
	if err != nil {
		t.Fatalf("create goal run: %v", err)
	}
	if created.RunID != "run-fixture" || created.TaskID != "task-fixture" {
		t.Fatalf("created = %+v", created)
	}
	want := "Bearer fixture-access-token"
	if h.taskAuthorization != want || h.runAuthorization != want {
		t.Fatalf("service bearer headers task=%q run=%q; want %q", h.taskAuthorization, h.runAuthorization, want)
	}
	if h.taskIdentity != "" || h.runIdentity != "" || h.taskOperations != "" || h.runOperations != "" {
		t.Fatalf("service path leaked/added caller credentials: task identity=%q op=%q; run identity=%q op=%q", h.taskIdentity, h.taskOperations, h.runIdentity, h.runOperations)
	}
}

func TestPrepareServiceCreateRunCallerFailsClosedWhenCredentialIsNotIssued(t *testing.T) {
	service := &AgentService{serviceTokens: fixtureServiceTokens{err: errors.New("not issued")}}
	if _, err := service.PrepareServiceCreateRunCaller(context.Background()); !errors.Is(err, errServiceIdentityUnavailable) {
		t.Fatalf("missing service credential error = %v", err)
	}
}

func TestDefaultSwarmServiceIdentityScopeAndCredentialPath(t *testing.T) {
	if swarmServiceCredentialIdentity != "scenario-authenticator/service-principal/swarm-manager/agent-manager" || swarmServiceCredentialField != "credential" {
		t.Fatalf("unexpected service credential path: %s/%s", swarmServiceCredentialIdentity, swarmServiceCredentialField)
	}
	if serviceTokenRefreshMargin <= 0 || servicetoken.DefaultRefreshMargin <= 0 {
		t.Fatal("service token must refresh before expiry")
	}
}

func TestSwarmServiceTokenRequiresExactAgentManagerIdentity(t *testing.T) {
	now := time.Date(2026, 12, 12, 23, 0, 0, 0, time.UTC)
	valid := servicetoken.Exchanged{
		AccessToken: "fixture-access-token",
		ExpiresAt:   now.Add(time.Hour),
		Subject:     swarmServicePrincipal,
		Audience:    swarmServiceAudience,
		Scopes:      []string{swarmServiceScope},
	}
	for _, tc := range []struct {
		name    string
		modify  func(*servicetoken.Exchanged)
		wantErr bool
	}{
		{name: "exact identity accepted"},
		{name: "wrong subject", modify: func(e *servicetoken.Exchanged) { e.Subject = "other-service" }, wantErr: true},
		{name: "wrong audience", modify: func(e *servicetoken.Exchanged) { e.Audience = "scenario-authenticator:other" }, wantErr: true},
		{name: "extra scope", modify: func(e *servicetoken.Exchanged) { e.Scopes = append(e.Scopes, "agent-manager:admin") }, wantErr: true},
		{name: "missing scope", modify: func(e *servicetoken.Exchanged) { e.Scopes = nil }, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := valid
			result.Scopes = append([]string(nil), valid.Scopes...)
			if tc.modify != nil {
				tc.modify(&result)
			}
			tokens := newServiceTokens(
				func(context.Context) (string, error) { return "fixture-credential", nil },
				servicetoken.WithClock(func() time.Time { return now }),
				servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) { return result, nil }),
			)
			_, err := tokens.Token(context.Background())
			if tc.wantErr {
				if !errors.Is(err, servicetoken.ErrIdentityMismatch) {
					t.Fatalf("Token error = %v, want identity mismatch", err)
				}
			} else if err != nil {
				t.Fatalf("Token: %v", err)
			}
		})
	}
}
