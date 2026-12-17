package assets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	browserclosure "github.com/vrooli/vrooli/packages/browser-closure"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/testutil"
)

func TestServiceUsesPlaywright(t *testing.T) {
	if !ServiceUsesPlaywright(manifest.Service{ID: "PLAYWRIGHT-driver"}) {
		t.Fatal("missed service id")
	}
	if !ServiceUsesPlaywright(manifest.Service{ID: "api", Env: map[string]string{"PLAYWRIGHT_BROWSERS_PATH": "x"}}) {
		t.Fatal("missed env")
	}
	if ServiceUsesPlaywright(manifest.Service{ID: "api", Env: map[string]string{"PORT": "1"}}) {
		t.Fatal("false positive")
	}
}

// This byte fixture exercises the transfer contract. Browser execution is
// covered by Device Control's packaged driver and desktop journeys.
func closureFixture(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	payload := filepath.Join(root, BrowserDir)
	driver := filepath.Join(root, DriverDir)
	for path, content := range map[string]string{
		filepath.Join(driver, DriverScript):               "fixture app",
		filepath.Join(payload, "playwright/package.json"): `{"name":"playwright-core","version":"1.65.0"}`,
		filepath.Join(payload, "node"):                    "fixture interpreter",
		filepath.Join(payload, "chrome/shell"):            "fixture browser",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	browserHash, err := browserclosure.ComputeRuntimeDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	driverHash, err := browserclosure.ComputeRuntimeDigest(driver)
	if err != nil {
		t.Fatal(err)
	}
	release := browserclosure.Release{
		Platform: browserclosure.HostPlatform(), Browser: "chrome/shell", DriverSHA256: driverHash,
		Identity: browserclosure.NewRuntimeIdentity("chrome", "159.0.8154.107", "playwright-core", "1.65.0", browserHash),
	}
	raw, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, browserclosure.BrowserRoot, browserclosure.Descriptor), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return root, payload, filepath.Join(payload, "chrome", "shell")
}

func testConfig(bundle string) PlaywrightConfig {
	return PlaywrightConfig{BundlePath: bundle, FS: infra.RealFileSystem{}, Ports: &testutil.MockPortAllocator{Ports: map[string]map[string]int{"api": {"api": 1234, DriverPort: 1235}}}}
}

func packagedService() manifest.Service {
	return manifest.Service{ID: "api", Env: map[string]string{"PLAYWRIGHT_BROWSERS_PATH": BrowserDir, "PLAYWRIGHT_DRIVER_DIR": DriverDir}}
}

func TestPackagedClosureBindsExactExecutableAndHash(t *testing.T) {
	root, runtimeDir, exe := closureFixture(t)
	env := map[string]string{"PLAYWRIGHT_BROWSERS_PATH": BrowserDir, "API_PORT": "1234"}
	if err := ApplyPlaywrightConventions(testConfig(root), packagedService(), env); err != nil {
		t.Fatal(err)
	}
	if env["BROWSER_EXECUTABLE_PATH"] != exe || env["PLAYWRIGHT_DRIVER_DIR"] != filepath.Join(root, DriverDir) || env["PLAYWRIGHT_NODE_PATH"] != filepath.Join(runtimeDir, "node") ||
		env["PLAYWRIGHT_DRIVER_PORT"] != "1235" || env["PLAYWRIGHT_BROWSERS_PATH"] != runtimeDir {
		t.Fatalf("incomplete package binding: %v", env)
	}
}

func TestManagedDriverRequiresDedicatedPortAndBundledNode(t *testing.T) {
	root, _, _ := closureFixture(t)
	for name, bad := range map[string]string{
		"API_PORT": "1235", "PLAYWRIGHT_DRIVER_PORT": "6000", "PLAYWRIGHT_DRIVER_URL": "http://127.0.0.1:4567",
		"PLAYWRIGHT_DRIVER_SCRIPT": "other.js", "PLAYWRIGHT_DRIVER_DIR": "elsewhere",
		"BROWSER_EXECUTABLE_PATH": "/host/browser", "PLAYWRIGHT_NODE_PATH": "/host/node",
	} {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{"PLAYWRIGHT_BROWSERS_PATH": BrowserDir, name: bad}
			if ApplyPlaywrightConventions(testConfig(root), packagedService(), env) == nil || len(env) != 2 {
				t.Fatalf("conflict failed open: %v", env)
			}
		})
	}
}

func TestMB6OfflineClosureDurableFixture(t *testing.T) {
	root, _, _ := closureFixture(t)
	svc := packagedService()
	host := browserclosure.HostPlatform()
	if err := ValidateBrowserPayload(root, svc, []string{host}); err != nil {
		t.Fatal(err)
	}
	if ValidateBrowserPayload(root, svc, []string{host, "elsewhere"}) == nil {
		t.Fatal("mixed platforms accepted")
	}
	launch, err := browserclosure.VerifyRelease(filepath.Join(root, browserclosure.BrowserRoot), nil)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]bool{"verified_complete_release": true, "foreign_platform_rejected": true}
	for name, path := range map[string]string{
		"chrome": BrowserDir + "/chrome/shell", "interpreter": BrowserDir + "/node", "core": BrowserDir + "/playwright/package.json",
		"server": DriverDir + "/" + DriverScript, "release": browserclosure.BrowserRoot + "/" + browserclosure.Descriptor,
	} {
		base, _, _ := closureFixture(t)
		file := filepath.Join(base, path)
		if err := os.WriteFile(file, []byte("unexpected"), 0600); err != nil {
			t.Fatal(err)
		}
		env := map[string]string{"PLAYWRIGHT_BROWSERS_PATH": BrowserDir}
		if ApplyPlaywrightConventions(testConfig(base), svc, env) == nil || len(env) != 1 || ValidateBrowserPayload(base, svc, []string{host}) == nil {
			t.Fatal("tampered " + name + " was accepted")
		}
		checks["tampered_"+name+"_rejected_before_binding"] = true
	}
	if output := os.Getenv("MB6_BROWSER_CLOSURE_EVIDENCE_PATH"); output != "" {
		record := map[string]any{"schema_version": 2, "fixture": "s2d-mb6-offline-closure", "installed_runtime_identity": launch.Identity, "checks": checks, "process_launched": false}
		data, err := json.MarshalIndent(record, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(output), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(output, append(data, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNoAmbientElectronFallback(t *testing.T) {
	bundle := t.TempDir()
	electron := filepath.Join(bundle, "electron-chrome")
	_ = os.WriteFile(electron, []byte("not launched"), 0755)
	t.Setenv("ELECTRON_CHROMIUM_PATH", electron)
	env := map[string]string{"BROWSER_EXECUTABLE_PATH": "missing/chrome"}
	if err := ApplyPlaywrightConventions(testConfig(bundle), manifest.Service{ID: "playwright-driver"}, env); err == nil {
		t.Fatal("accepted absent explicit executable using Electron fallback")
	}
	if env["BROWSER_EXECUTABLE_PATH"] == electron {
		t.Fatal("used Electron fallback")
	}
}

func TestPlaywrightServiceRequiresAnExplicitBrowserPath(t *testing.T) {
	env := map[string]string{}
	err := ApplyPlaywrightConventions(testConfig(t.TempDir()), manifest.Service{ID: "playwright-driver"}, env)
	if err == nil || !strings.Contains(err.Error(), "requires PLAYWRIGHT_BROWSERS_PATH or an explicit BROWSER_EXECUTABLE_PATH") {
		t.Fatalf("missing packaged/explicit browser path error = %v", err)
	}
	if env["BROWSER_EXECUTABLE_PATH"] != "" {
		t.Fatalf("missing browser path was populated unexpectedly: %#v", env)
	}
}

func TestExplicitBrowserExecutableMustBeRegularAndRunnable(t *testing.T) {
	bundle := t.TempDir()
	regular := filepath.Join(bundle, "chrome")
	if err := os.WriteFile(regular, []byte("fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(bundle, "directory")
	if err := os.Mkdir(directory, 0755); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"non-executable file": "chrome", "directory": "directory"} {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{"BROWSER_EXECUTABLE_PATH": path}
			if err := ApplyPlaywrightConventions(testConfig(bundle), manifest.Service{ID: "playwright-driver"}, env); err == nil {
				t.Fatalf("accepted %s as a browser executable", name)
			}
			if env["BROWSER_EXECUTABLE_PATH"] != path {
				t.Fatalf("rejected path was mutated: %#v", env)
			}
		})
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(regular, 0755); err != nil {
			t.Fatal(err)
		}
		env := map[string]string{"BROWSER_EXECUTABLE_PATH": "chrome"}
		if err := ApplyPlaywrightConventions(testConfig(bundle), manifest.Service{ID: "playwright-driver"}, env); err != nil {
			t.Fatalf("rejected runnable explicit executable: %v", err)
		}
		if env["BROWSER_EXECUTABLE_PATH"] != regular {
			t.Fatalf("resolved executable=%q want %q", env["BROWSER_EXECUTABLE_PATH"], regular)
		}
	}
}

func TestDeviceControlBundleUsesManagedDriver(t *testing.T) {
	path := os.Getenv("DEVICE_CONTROL_TEST_BUNDLE")
	if path == "" {
		t.Skip("set DEVICE_CONTROL_TEST_BUNDLE to the staged application bundle.json")
	}
	m, err := manifest.LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Validate("linux", "amd64"); err != nil {
		t.Fatal(err)
	}
	if m.App.Scenario != "device-control" || m.Authentication == nil || m.Authentication.Mode != "personal_local" {
		t.Fatal("missing local application identity")
	}
	root, _, _ := closureFixture(t)
	var api manifest.Service
	for _, s := range m.Services {
		if s.ID == "playwright-driver" {
			t.Fatal("driver has two process owners")
		}
		if s.ID == "api" {
			api = s
		}
	}
	if api.Env["PLAYWRIGHT_DRIVER_DIR"] != DriverDir || api.Env["PLAYWRIGHT_BROWSERS_PATH"] != BrowserDir || api.Env["PLAYWRIGHT_DRIVER_PORT"] != "${api."+DriverPort+"}" || len(api.AssetDirs) != 1 || api.AssetDirs[0] != browserclosure.BrowserRoot {
		t.Fatalf("incomplete desktop payload: %v", api.Env)
	}
	var allocated bool
	for _, p := range api.Ports.Requested {
		if p.Name == DriverPort && p.EnvVar == "PLAYWRIGHT_DRIVER_PORT" {
			allocated = true
		}
	}
	if !allocated {
		t.Fatal("driver listener is not allocated")
	}
	cfg := testConfig(root)
	cfg.Ports = &testutil.MockPortAllocator{Ports: map[string]map[string]int{"api": {"api": 23100, DriverPort: 24400}}}
	env := map[string]string{"API_PORT": "23100", "PLAYWRIGHT_BROWSERS_PATH": BrowserDir, "PLAYWRIGHT_DRIVER_PORT": "24400"}
	if err := ApplyPlaywrightConventions(cfg, api, env); err != nil {
		t.Fatal(err)
	}
	if env["PLAYWRIGHT_DRIVER_DIR"] != filepath.Join(root, DriverDir) || env["PLAYWRIGHT_DRIVER_SCRIPT"] != DriverScript || env["PLAYWRIGHT_DRIVER_PORT"] != "24400" || env["PLAYWRIGHT_NODE_PATH"] == "" {
		t.Fatalf("driver not bound: %v", env)
	}
}
