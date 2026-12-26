package sidecar

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	browserclosure "github.com/vrooli/vrooli/packages/browser-closure"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/sidecar/supervisor"

	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
)

func TestManagedAssetSelection(t *testing.T) {
	t.Setenv("BROWSER_EXECUTABLE_PATH", "/untrusted/override")
	t.Setenv("VROOLI_VARIANT", "../outside")
	if _, err := managedBrowserPath(true); err == nil {
		t.Fatal("retained launch accepted a traversal")
	}
	t.Setenv("VROOLI_VARIANT", "absent")
	if _, err := managedBrowserPath(true); err == nil {
		t.Fatal("unprovisioned retained launch picked a host override")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return
	}
	t.Setenv("BROWSER_EXECUTABLE_PATH", "")
	t.Setenv("PLAYWRIGHT_BROWSERS_PATH", "")
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if p, err := managedBrowserPath(false); err != nil || p != "" {
		t.Fatal("non-portable source path", p, err)
	}
	root, err := assets.CacheRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, assets.Browser), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := managedBrowserPath(false); err == nil {
		t.Fatal("partial browser cache fell through to host assets")
	}
}

func TestSourceSessionBrokerSharesOnlySupervisedMediaAndRecovery(t *testing.T) {
	t.Setenv("BROWSER_EXECUTABLE_PATH", "")
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv(driver.PlaywrightDriverAdminSecretEnv, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret := r.Header.Get("X-Playwright-Admin-Secret")
		switch {
		case r.URL.Path == "/health" && secret == "":
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/observability/sessions" && secret == "test-only":
			_, _ = w.Write([]byte(`{"sessions":[]}`))
		default:
			t.Errorf("unexpected driver request or admin scope at %s", r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	ctx := t.Context()
	client, err := driver.NewClientWithURL(srv.URL)
	require.NoError(t, err)
	broker := session.NewManagerWithClient(client)
	private := broker.PrivateIndex()
	pw, err := engine.NewPlaywrightEngineWithSessionManager(broker, logrus.New())
	require.NoError(t, err)
	client.SetAdministrativeSecret("test-only")
	_, err = browserEnvironment(client, supervisor.DefaultConfig(), nil, false)
	require.NoError(t, err)
	caps, err := pw.Capabilities(ctx)
	require.NoError(t, err)
	require.False(t, caps.SupportsVideo)
	require.True(t, caps.CheckCompatibility(contracts.CapabilityRequirement{}).Satisfied())
	gap := caps.CheckCompatibility(contracts.CapabilityRequirement{NeedsVideo: true})
	require.Equal(t, []string{"video"}, gap.Missing)
	require.Contains(t, gap.Warnings, missingSourceVideo().Error())
	require.ErrorContains(t, private.CheckVideo(), "verification-browser")
	req := &driver.CreateSessionRequest{}
	req.Options.RequiredCapabilities = &driver.CapabilityRequest{Video: true}
	_, err = client.CreateSession(ctx, req)
	require.ErrorContains(t, err, "verification-browser")
	_, err = client.CreateSessionForDrill(ctx, req, "test")
	require.ErrorContains(t, err, "verification-browser")
	_, err = broker.ListObservedSessions(ctx)
	require.NoError(t, err)
	external, err := driver.NewClientWithURL(srv.URL)
	require.NoError(t, err)
	require.NoError(t, external.CheckVideo())
	_, err = external.ListObservedSessions(ctx)
	require.Error(t, err)
}

// Use the actual installer output when present. A clean checkout still
// exercises refusal of missing, relative and corrupted packages.
func TestDesktopDriverAdmission(t *testing.T) {
	dir := t.TempDir()
	p := &desktopProcess{Process: &driverCounter{}}
	for _, root := range []string{"", "relative", dir} {
		t.Setenv("PLAYWRIGHT_BROWSERS_PATH", root)
		if p.Start() == nil || p.Process.(*driverCounter).n != 0 {
			t.Fatal("accepted unverifiable browser")
		}
	}
}

type driverCounter struct {
	supervisor.Process
	n int
}

func (p *driverCounter) Start() error { p.n++; return nil }

func TestDesktopDriverRechecksRestart(t *testing.T) {
	root := os.Getenv("DEVICE_CONTROL_PACKAGE_TEST_ROOT")
	if root == "" {
		t.Skip("set DEVICE_CONTROL_PACKAGE_TEST_ROOT to the assembled browser directory")
	}
	l, err := assets.DesktopLaunch(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAYWRIGHT_BROWSERS_PATH", l.Root)
	t.Setenv("PLAYWRIGHT_DRIVER_URL", "")
	t.Setenv("BROWSER_EXECUTABLE_PATH", l.Executable)
	child := &driverCounter{}
	p := &desktopProcess{Process: child, config: supervisor.Config{DriverDir: l.Driver, DriverScript: browserclosure.Entry, NodePath: l.Interpreter}}
	client, err := driver.NewClientWithURL(driver.DefaultDriverURL)
	require.NoError(t, err)
	env, err := browserEnvironment(client, p.config, nil, true)
	require.NoError(t, err)
	require.Contains(t, env, "PLAYWRIGHT_BROWSERS_PATH="+filepath.Join(l.Driver, "dist"))
	require.Equal(t, l.Root, os.Getenv("PLAYWRIGHT_BROWSERS_PATH"))
	require.NoError(t, client.CheckVideo())
	if err := p.Start(); err != nil || p.evidence != l.Evidence() {
		t.Fatal(err)
	}
	for _, key := range []string{"PLAYWRIGHT_DRIVER_URL", "BROWSER_EXECUTABLE_PATH"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "conflicting")
			if err := p.Start(); err == nil || child.n != 1 {
				t.Fatal("relaunch accepted a host override")
			}
		})
	}
	p.evidence.DriverSHA256 = "another installation"
	if err := p.Start(); err == nil || child.n != 1 {
		t.Fatal("accepted a different release mid-session")
	}
}
