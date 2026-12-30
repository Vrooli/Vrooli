package access_test

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/cli-core/cliutil"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"

	healthH "nutrition-planner/handlers/health"
	workspaceH "nutrition-planner/handlers/workspace"
	"nutrition-planner/internal/access"
	"nutrition-planner/internal/server"
	"nutrition-planner/internal/workspace"
)

type pinger struct{}

func (pinger) PingContext(context.Context) error { return nil }

type memoryWorkspaces struct {
	mu    sync.Mutex
	items []workspace.Workspace
	next  int
}

func (m *memoryWorkspaces) Create(_ context.Context, w workspace.Workspace) (workspace.Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	if w.ID == "" {
		w.ID = fmt.Sprintf("ws-%d", m.next)
	}
	if w.Revision == 0 {
		w.Revision = 1
	}
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC).Add(time.Duration(m.next) * time.Second)
	if w.CreatedAt.IsZero() {
		w.CreatedAt = now
	}
	if w.UpdatedAt.IsZero() {
		w.UpdatedAt = w.CreatedAt
	}
	m.items = append(m.items, w)
	return w, nil
}

func (m *memoryWorkspaces) List(_ context.Context, owner string) ([]workspace.Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]workspace.Workspace, 0, len(m.items))
	for i := len(m.items) - 1; i >= 0; i-- {
		if m.items[i].OwnerSubject == owner {
			out = append(out, m.items[i])
		}
	}
	return out, nil
}

func (m *memoryWorkspaces) Get(_ context.Context, id, owner string) (workspace.Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, w := range m.items {
		if w.ID != id {
			continue
		}
		if w.OwnerSubject != owner {
			return workspace.Workspace{}, workspace.ErrForbidden{ID: id}
		}
		return w, nil
	}
	return workspace.Workspace{}, workspace.ErrNotFound{ID: id}
}

type headerProvider struct {
	source    identity.AuthSource
	header    string
	principal identity.Principal
}

func (p headerProvider) Source() identity.AuthSource { return p.source }

func (p headerProvider) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	if p.header == "" || len(r.Header.Values(p.header)) == 0 {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, p.source)
	}
	return p.principal, nil
}

type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	for key, value := range t.headers {
		clone.Header.Set(key, value)
	}
	return t.base.RoundTrip(clone)
}

type stack struct {
	server *httptest.Server
	repo   *memoryWorkspaces
}

func newStack(t *testing.T, cfg authn.Config, verifier provenance.Verifier) *stack {
	t.Helper()
	repo := &memoryWorkspaces{}
	logger := log.New(io.Discard, "", 0)
	app := server.New(server.Deps{Clock: schedule.System(), Logger: logger},
		healthH.Module(pinger{}, "nutrition-planner-api", "1.0.0"),
		workspaceH.ModuleWithService(workspace.NewService(repo), nil, logger),
	)
	var handler http.Handler = access.Boundary(app.Handler())
	handler = authn.Middleware(cfg)(handler)
	if verifier != nil {
		handler = provenance.Middleware(verifier)(handler)
	}
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	return &stack{server: httpServer, repo: repo}
}

func (s *stack) client(headers map[string]string) workspaceconnect.WorkspaceServiceClient {
	base := s.server.Client().Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client := &http.Client{Transport: headerTransport{base: base, headers: headers}, Timeout: 5 * time.Second}
	return workspaceconnect.NewWorkspaceServiceClient(client, s.server.URL)
}

func remoteHeaders(extra ...string) map[string]string {
	headers := map[string]string{
		"X-Forwarded-For":   "203.0.113.10",
		"X-Forwarded-Host":  "nooch.example.com",
		"X-Forwarded-Proto": "https",
	}
	for i := 0; i+1 < len(extra); i += 2 {
		headers[extra[i]] = extra[i+1]
	}
	return headers
}

func createWorkspace(t *testing.T, client workspaceconnect.WorkspaceServiceClient, name string) workspacev1.Workspace {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	created, err := client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{Name: name}))
	require.NoError(t, err)
	return *created.Msg.Workspace
}

func listWorkspaces(t *testing.T, client workspaceconnect.WorkspaceServiceClient) []*workspacev1.Workspace {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	listed, err := client.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
	require.NoError(t, err)
	return listed.Msg.Workspaces
}

func TestAuthConfigKeepsPackagedLocalAndAddsRemoteOwner(t *testing.T) {
	tokenFile := filepath.Join(t.TempDir(), "session-token")
	packaged, err := access.AuthConfig(func(key string) string {
		switch key {
		case "VROOLI_AUTH_MODE":
			return "personal_local"
		case "VROOLI_AUTH_LOCAL_TOKEN_FILE":
			return tokenFile
		default:
			return ""
		}
	})
	require.NoError(t, err)
	require.Len(t, packaged.Providers, 1, "packaged local mode must not add remote providers")
	require.Equal(t, identity.SourcePersonalLocal, packaged.Providers[0].Source())

	remote, err := access.AuthConfig(func(string) string { return "" })
	require.NoError(t, err)
	sources := make(map[identity.AuthSource]bool, len(remote.Providers))
	for _, provider := range remote.Providers {
		if provider != nil {
			sources[provider.Source()] = true
		}
	}
	require.True(t, sources[identity.SourceScenarioAuthenticator], "owner sign-in provider must be available")
	require.True(t, sources[identity.SourceCloudflareAccess], "managed Cloudflare provider must be available")
}

func TestLocalUseAndHealthStayAvailable(t *testing.T) {
	s := newStack(t, authn.Config{}, nil)

	// Direct local anonymous use keeps the single kitchen.
	local := s.client(nil)
	created := createWorkspace(t, local, "Local kitchen")
	require.Equal(t, workspace.LocalOwnerSubject, created.OwnerSubject)
	require.Len(t, listWorkspaces(t, local), 1)

	// The local UI proxy also connects over loopback and names a local caller.
	proxied := s.client(map[string]string{
		"X-Forwarded-For":  "127.0.0.1",
		"X-Forwarded-Host": "localhost:20002",
	})
	require.Len(t, listWorkspaces(t, proxied), 1)

	// Health remains a public probe even for a forwarded remote caller.
	remoteClient := &http.Client{Transport: headerTransport{base: s.server.Client().Transport, headers: remoteHeaders()}, Timeout: 5 * time.Second}
	for _, path := range []string{"/health", "/api/v1/health"} {
		resp, err := remoteClient.Get(s.server.URL + path)
		require.NoError(t, err)
		_ = resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode, path)
	}
}

func TestLocalAgentAPIContinues(t *testing.T) {
	verifier := provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		if token != "synthetic-agent" && token != "limited-agent" {
			return &cliutil.VerifyResult{Valid: false}, nil
		}
		scope := access.WriteCapability
		if token == "limited-agent" {
			scope = "nutrition-planner:read"
		}
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{
			RunID: "run-local", Subject: "owner", Scopes: []string{scope},
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
		}}, nil
	})
	s := newStack(t, authn.Config{}, verifier)
	for _, token := range []string{"limited-agent", "invalid-agent"} {
		limited := s.client(map[string]string{cliutil.HeaderAgentIdentityToken: token})
		_, err := limited.CreateWorkspace(t.Context(), connect.NewRequest(&workspacev1.CreateWorkspaceRequest{Name: "Not allowed"}))
		require.Error(t, err)
		require.Empty(t, s.repo.items)
	}
	client := s.client(map[string]string{cliutil.HeaderAgentIdentityToken: "synthetic-agent"})
	created := createWorkspace(t, client, "Agent local kitchen")
	require.Equal(t, workspace.LocalOwnerSubject, created.OwnerSubject)
	require.Len(t, listWorkspaces(t, client), 1)
}

func TestRemoteKitchenBoundary(t *testing.T) {
	cloudflare := func() authn.Config {
		return authn.Config{Providers: []authn.Provider{headerProvider{
			source: identity.SourceCloudflareAccess,
			header: "Cf-Access-Jwt-Assertion",
			principal: identity.Principal{
				Kind: identity.ActorHuman, Subject: "cf-sub", Verified: true, Source: identity.SourceCloudflareAccess,
			},
		}}}
	}
	nativeOwner := func(withPassword bool) authn.Config {
		methods := []string{}
		if withPassword {
			methods = []string{"pwd"}
		}
		return authn.Config{Providers: []authn.Provider{headerProvider{
			source: identity.SourceScenarioAuthenticator,
			header: "Authorization",
			principal: identity.Principal{
				Kind: identity.ActorHuman, Subject: "native-owner", Verified: true,
				Source: identity.SourceScenarioAuthenticator, Roles: []string{"owner"}, AuthenticationMethods: methods,
			},
		}}}
	}
	personalLocal := authn.Config{Providers: []authn.Provider{headerProvider{
		source: identity.SourcePersonalLocal,
		header: "X-Vrooli-Local-Session",
		principal: identity.Principal{
			Kind: identity.ActorHuman, Subject: "local-session", Verified: true, Source: identity.SourcePersonalLocal,
		},
	}}}
	service := authn.Config{Providers: []authn.Provider{headerProvider{
		source: identity.SourceScenarioAuthenticator,
		header: "Authorization",
		principal: identity.Principal{
			Kind: identity.ActorService, Subject: "bridge-service", Verified: true,
			Source: identity.SourceScenarioAuthenticator, Scopes: []string{access.WriteCapability},
		},
	}}}

	denied := []struct {
		name    string
		cfg     authn.Config
		headers map[string]string
		code    connect.Code
	}{
		{"anonymous", authn.Config{}, remoteHeaders(), connect.CodeUnauthenticated},
		{"local session proof", personalLocal, remoteHeaders("X-Vrooli-Local-Session", "synthetic-local"), connect.CodeUnauthenticated},
		{"cloudflare read-only watch scope", func() authn.Config {
			cfg := cloudflare()
			cfg.OwnerBindings = []authn.OwnerBinding{{Source: identity.SourceCloudflareAccess, Subject: "cf-sub", CanonicalSubject: "owner", Scopes: []string{"nutrition-planner:read"}}}
			return cfg
		}(), remoteHeaders("Cf-Access-Jwt-Assertion", "synthetic-cf"), connect.CodePermissionDenied},
		{"cloudflare unbound", cloudflare(), remoteHeaders("Cf-Access-Jwt-Assertion", "synthetic-cf"), connect.CodePermissionDenied},
		{"native owner without typed password", nativeOwner(false), remoteHeaders("Authorization", "Bearer synthetic-owner"), connect.CodePermissionDenied},
		{"service principal", service, remoteHeaders("Authorization", "Bearer synthetic-service"), connect.CodeUnauthenticated},
	}
	for _, tc := range denied {
		t.Run(tc.name, func(t *testing.T) {
			s := newStack(t, tc.cfg, nil)
			_, err := s.client(tc.headers).ListWorkspaces(context.Background(), connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
			require.Error(t, err)
			require.Equal(t, tc.code, connect.CodeOf(err))
			require.Empty(t, s.repo.items, "denied call must not mutate the kitchen")
		})
	}

	t.Run("remote verified agent denied", func(t *testing.T) {
		verifier := provenance.VerifierFunc(func(string) (*cliutil.VerifyResult, error) {
			return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{
				RunID: "run-remote", Subject: "owner", Scopes: []string{access.WriteCapability},
				ExpiresAt: time.Now().Add(time.Hour).Unix(),
			}}, nil
		})
		s := newStack(t, authn.Config{}, verifier)
		headers := remoteHeaders(cliutil.HeaderAgentIdentityToken, "synthetic-agent")
		_, err := s.client(headers).ListWorkspaces(context.Background(), connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
		require.Error(t, err)
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	})

	allowed := []struct {
		name    string
		cfg     authn.Config
		headers map[string]string
	}{
		{"cloudflare owner with write scope", func() authn.Config {
			cfg := cloudflare()
			cfg.OwnerBindings = []authn.OwnerBinding{{Source: identity.SourceCloudflareAccess, Subject: "cf-sub", CanonicalSubject: "owner", Scopes: []string{access.WriteCapability}}}
			return cfg
		}(), remoteHeaders("Cf-Access-Jwt-Assertion", "synthetic-cf")},
		{"native owner with typed password", nativeOwner(true), remoteHeaders("Authorization", "Bearer synthetic-owner")},
	}
	for _, tc := range allowed {
		t.Run(tc.name, func(t *testing.T) {
			s := newStack(t, tc.cfg, nil)
			client := s.client(tc.headers)
			created := createWorkspace(t, client, "Owner kitchen")
			require.Equal(t, workspace.LocalOwnerSubject, created.OwnerSubject, "remote owner uses the one kitchen")
			listed := listWorkspaces(t, client)
			require.Len(t, listed, 1)
			require.Equal(t, created.Id, listed[0].Id)
		})
	}
}

func TestConnectStreamingWatcherGetsTypedDenial(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/vrooli.live_change.v1.ChangeFeedService/WatchChanges", strings.NewReader("\x00\x00\x00\x00\x00"))
	req.RemoteAddr = "127.0.0.1:4000"
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Content-Type", "application/connect+json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("X-Forwarded-For", "203.0.113.10")
	req.Header.Set("X-Forwarded-Host", "nooch.example.com")
	rec := httptest.NewRecorder()
	// Recreate the outer stack with the boundary directly for a raw streaming request.
	app := server.New(server.Deps{Clock: schedule.System(), Logger: log.New(io.Discard, "", 0)},
		healthH.Module(pinger{}, "nutrition-planner-api", "1.0.0"),
		workspaceH.ModuleWithService(workspace.NewService(&memoryWorkspaces{}), nil, log.New(io.Discard, "", 0)),
	)
	access.Boundary(app.Handler()).ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"code":"unauthenticated"`)
}
