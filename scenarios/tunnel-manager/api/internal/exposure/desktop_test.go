package exposure_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"
	"tunnel-manager/internal/exposure"
	"tunnel-manager/internal/manifest"
	"tunnel-manager/internal/scenarioroot"
)

// Exercise the same authenticated runtime IPC as an installed bundle. No
// repository, host command, provider key or external route is needed.
func desktopFixture(t *testing.T) (*atomic.Int32, *fakeManifest, *fakeRepo, *fakeIngress) {
	t.Helper()
	ui := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(ui.Close)
	port := ui.Listener.Addr().(*net.TCPAddr).Port
	var assigned atomic.Int32
	assigned.Store(int32(port))
	runtime := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/scenario-port" || q.Get("scenario") != "web-console" || q.Get("port_name") != "UI_PORT" || r.Header.Get("Authorization") != "Bearer test-token" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"port":%d}`, assigned.Load())
	}))
	t.Cleanup(runtime.Close)
	root := t.TempDir()
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("BUNDLE_ROOT", root)
	t.Setenv("APP_DATA_DIR", root)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("PATH", root)
	require.NoError(t, os.Mkdir(filepath.Join(root, "runtime"), 0700))
	for name, content := range map[string]string{
		"bundle.json":        `{"app":{"scenario":"web-console"},"services":[{"id":"missing--ui","type":"ui-bundle"},{"id":"ui","type":"ui-bundle"}],"ipc":{"auth_token_path":"runtime/auth-token"}}`,
		"runtime/auth-token": "test-token",
		"runtime/ipc_port":   fmt.Sprint(runtime.Listener.Addr().(*net.TCPAddr).Port),
	} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(content), 0600))
	}
	return &assigned, newFakeManifest(manifest.Route{ID: "phone", Scenario: "web-console", Subdomain: "web-console", Domain: "example.invalid", LocalPort: port, Tier: manifest.TierLeased, Source: manifest.SourceScenario}), newFakeRepo(), &fakeIngress{}
}

func TestDesktopGrantRequiresReviewedRunningTarget(t *testing.T) {
	port, routes, repo, ing := desktopFixture(t)
	service := exposure.NewDesktopService(repo, routes, ing, scheduletest.New(time.Now()))
	ctx := t.Context()
	input := exposure.ExposeInput{Scenario: "web-console", RequestedBy: "owner"}
	reviewed := port.Load()
	port.Store(0)
	_, _, _, _, err := service.Expose(ctx, input)
	require.Error(t, err)
	port.Store(reviewed + 1)
	_, _, _, _, err = service.Expose(ctx, input)
	require.Error(t, err)
	require.Empty(t, repo.leases)
	require.Zero(t, ing.calls)
	require.Equal(t, int(reviewed), routes.routes["phone"].LocalPort)
	port.Store(reviewed)
	lease, _, actual, assigned, err := service.Expose(ctx, input)
	require.NoError(t, err)
	require.Equal(t, int(reviewed), actual)
	require.False(t, assigned)
	require.True(t, routes.routes["phone"].Enabled)
	require.Equal(t, lease.ID, routes.routes["phone"].LeaseID)
	count, err := service.Reconcile(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	// Lose the port after a manager restart, even though the old socket
	// still accepts connections. The runtime assignment wins.
	restarted := exposure.NewDesktopService(repo, routes, ing, scheduletest.New(time.Now()))
	port.Store(reviewed + 1)
	count, err = restarted.Reconcile(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.False(t, routes.routes["phone"].Enabled)
	require.Equal(t, exposure.LeaseRevoked, repo.leases[lease.ID].Status)
	require.Equal(t, 2, ing.calls)
}

type movingPort struct {
	*fakeIngress
	port *atomic.Int32
}

func (m movingPort) ApplyGrant(ctx context.Context, host, scenario string, on bool) error {
	if on {
		m.port.Store(0)
	}
	return m.fakeIngress.ApplyGrant(ctx, host, scenario, on)
}

func TestDesktopPortLossDuringPublicationRetracts(t *testing.T) {
	port, routes, repo, ing := desktopFixture(t)
	service := exposure.NewDesktopService(repo, routes, movingPort{ing, port}, scheduletest.New(time.Now()))
	_, url, _, _, err := service.Expose(t.Context(), exposure.ExposeInput{Scenario: "web-console"})
	require.Error(t, err)
	require.Empty(t, url)
	require.False(t, routes.routes["phone"].Enabled)
	require.Equal(t, 2, ing.calls)
}

func TestDesktopExtensionRejectsStoppedHost(t *testing.T) {
	port, routes, repo, ing := desktopFixture(t)
	service := exposure.NewDesktopService(repo, routes, ing, scheduletest.New(time.Now()))
	lease, _, _, _, err := service.Expose(t.Context(), exposure.ExposeInput{Scenario: "web-console"})
	require.NoError(t, err)
	port.Store(0)
	_, err = service.ExtendLease(t.Context(), lease.ID, exposure.Duration{UntilStopped: true})
	require.Error(t, err)
	require.False(t, routes.routes["phone"].Enabled)
	require.Equal(t, exposure.LeaseRevoked, repo.leases[lease.ID].Status)
}

func TestDesktopCatalogUsesRuntimeDespiteRepositoryOverride(t *testing.T) {
	port, _, _, _ := desktopFixture(t)
	t.Setenv("VROOLI_SCENARIOS_ROOT", t.TempDir())
	resolver := scenarioroot.New()
	_, err := resolver.ScenariosRoot()
	require.Error(t, err)
	apps, err := resolver.Apps(t.Context())
	require.NoError(t, err)
	require.Equal(t, []scenarioroot.App{{Scenario: "web-console", Name: "web-console", LocalPort: port.Load()}}, apps)
	port.Store(0)
	require.False(t, resolver.IsScenario(t.Context(), "web-console"))
}
