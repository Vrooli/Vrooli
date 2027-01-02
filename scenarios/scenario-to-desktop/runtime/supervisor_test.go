package bundleruntime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/peerrecord"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/api"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/health"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	resourceplan "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/resources"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/secrets"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/telemetry"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/testutil"
)

func TestApplyPlaywrightConventionsDoesNotReuseAPIListener(t *testing.T) {
	ports := testutil.NewMockPortAllocator()
	ports.SetPort("api", "http", 48000)
	s := &Supervisor{opts: Options{BundlePath: t.TempDir()}, fs: RealFileSystem{}, envReader: RealEnvReader{}, telemetry: telemetry.NopRecorder{}, portAllocator: ports}
	svc := manifest.Service{ID: "api", Env: map[string]string{"PLAYWRIGHT_DRIVER_DIR": "resources/playwright-driver"}}
	env := map[string]string{"API_PORT": "48000"}
	if err := s.applyPlaywrightConventions(svc, env); err == nil {
		t.Fatal("missing packaged browser allowed")
	}
	if env["PLAYWRIGHT_DRIVER_PORT"] != "" || env["PLAYWRIGHT_DRIVER_URL"] != "" {
		t.Fatal("bound an unverified driver to the API listener")
	}
}

func TestHandleSecretsGetReturnsStatus(t *testing.T) {
	manifestData := &manifest.Manifest{
		App: manifest.App{Name: "demo", Version: "1.0.0"},
		IPC: manifest.IPC{Host: "127.0.0.1", Port: 48000, AuthTokenRel: "runtime/token"},
		Services: []manifest.Service{
			{ID: "api", Health: manifest.HealthCheck{Type: "tcp"}, Readiness: manifest.ReadinessCheck{Type: "tcp"}},
		},
		Secrets: []manifest.Secret{
			{ID: "API_KEY", Class: "user_prompt", Description: "API key", Required: ptrBool(true), Prompt: map[string]string{"label": "API key"}},
			{ID: "OPTIONAL_HINT", Class: "per_install_generated", Required: ptrBool(false)},
		},
	}
	sm := secrets.NewManager(manifestData)
	sm.Set(map[string]string{"OPTIONAL_HINT": "seed"})

	rt := &mockSupervisorRuntime{
		manifest:    manifestData,
		secretStore: sm,
		statuses:    map[string]health.Status{"api": {Ready: false}},
	}
	server := api.NewServer(rt, "test-token")

	req := httptest.NewRequest(http.MethodGet, "/secrets", nil)
	rr := httptest.NewRecorder()

	mux := http.NewServeMux()
	server.RegisterHandlers(mux)
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp struct {
		Secrets []struct {
			ID       string `json:"id"`
			HasValue bool   `json:"has_value"`
			Required bool   `json:"required"`
		} `json:"secrets"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Secrets) != 2 {
		t.Fatalf("expected 2 secrets, got %d", len(resp.Secrets))
	}
	foundMissing := false
	for _, sec := range resp.Secrets {
		if sec.ID == "API_KEY" && (!sec.HasValue && sec.Required) {
			foundMissing = true
		}
		if sec.ID == "OPTIONAL_HINT" && !sec.HasValue {
			t.Fatalf("expected OPTIONAL_HINT to be marked present")
		}
	}
	if !foundMissing {
		t.Fatalf("expected to flag missing required API_KEY")
	}
}

// =============================================================================
// NewSupervisor Tests
// =============================================================================

func TestNewSupervisor_RequiresManifest(t *testing.T) {
	_, err := NewSupervisor(Options{})
	if err == nil {
		t.Fatal("NewSupervisor() expected error for nil manifest")
	}
	if !strings.Contains(err.Error(), "manifest is required") {
		t.Errorf("NewSupervisor() error = %q, want 'manifest is required'", err)
	}
}

func TestNewSupervisor_SetsDefaultImplementations(t *testing.T) {
	tmp := t.TempDir()
	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		IPC: manifest.IPC{Host: "127.0.0.1", Port: 48000, AuthTokenRel: "runtime/token"},
	}

	s, err := NewSupervisor(Options{
		Manifest:   m,
		BundlePath: tmp,
		AppDataDir: tmp,
	})
	if err != nil {
		t.Fatalf("NewSupervisor() error = %v", err)
	}

	// Verify defaults are set
	if s.clock == nil {
		t.Error("NewSupervisor() clock should not be nil")
	}
	if s.fs == nil {
		t.Error("NewSupervisor() fs should not be nil")
	}
	if s.dialer == nil {
		t.Error("NewSupervisor() dialer should not be nil")
	}
	if s.procRunner == nil {
		t.Error("NewSupervisor() procRunner should not be nil")
	}
	if s.cmdRunner == nil {
		t.Error("NewSupervisor() cmdRunner should not be nil")
	}
	if s.gpuDetector == nil {
		t.Error("NewSupervisor() gpuDetector should not be nil")
	}
	if s.envReader == nil {
		t.Error("NewSupervisor() envReader should not be nil")
	}
	if s.portAllocator == nil {
		t.Error("NewSupervisor() portAllocator should not be nil")
	}
	if s.secretStore == nil {
		t.Error("NewSupervisor() secretStore should not be nil")
	}
	if s.healthChecker == nil {
		t.Error("NewSupervisor() healthChecker should not be nil")
	}
}

func TestNewSupervisor_UsesInjectedDependencies(t *testing.T) {
	tmp := t.TempDir()
	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		IPC: manifest.IPC{Host: "127.0.0.1", Port: 48000, AuthTokenRel: "runtime/token"},
	}

	mockClock := testutil.NewMockClock(time.Now())
	mockFS := testutil.NewMockFileSystem()
	mockDialer := testutil.NewMockDialer()
	mockProcRunner := testutil.NewMockProcessRunner()
	mockCmdRunner := testutil.NewMockCommandRunner()
	mockSecretStore := testutil.NewMockSecretStore(m)
	mockHealthChecker := testutil.NewMockHealthChecker()
	mockPortAllocator := testutil.NewMockPortAllocator()
	mockEnvReader := testutil.NewMockEnvReader()

	s, err := NewSupervisor(Options{
		Manifest:      m,
		BundlePath:    tmp,
		AppDataDir:    tmp,
		Clock:         mockClock,
		FileSystem:    mockFS,
		NetworkDialer: mockDialer,
		ProcessRunner: mockProcRunner,
		CommandRunner: mockCmdRunner,
		SecretStore:   mockSecretStore,
		HealthChecker: mockHealthChecker,
		PortAllocator: mockPortAllocator,
		EnvReader:     mockEnvReader,
	})
	if err != nil {
		t.Fatalf("NewSupervisor() error = %v", err)
	}

	// Verify injected dependencies are used
	if s.clock != mockClock {
		t.Error("NewSupervisor() should use injected clock")
	}
	if s.fs != mockFS {
		t.Error("NewSupervisor() should use injected fs")
	}
	if s.dialer != mockDialer {
		t.Error("NewSupervisor() should use injected dialer")
	}
	if s.procRunner != mockProcRunner {
		t.Error("NewSupervisor() should use injected procRunner")
	}
	if s.cmdRunner != mockCmdRunner {
		t.Error("NewSupervisor() should use injected cmdRunner")
	}
	if s.secretStore != mockSecretStore {
		t.Error("NewSupervisor() should use injected secretStore")
	}
	if s.healthChecker != mockHealthChecker {
		t.Error("NewSupervisor() should use injected healthChecker")
	}
	if s.portAllocator != mockPortAllocator {
		t.Error("NewSupervisor() should use injected portAllocator")
	}
	// envReader is compared by checking a value it returns
	mockEnvReader.SetEnv("TEST_VAR", "test_value")
	if s.envReader.Getenv("TEST_VAR") != "test_value" {
		t.Error("NewSupervisor() should use injected envReader")
	}
}

// =============================================================================
// Start Tests
// =============================================================================

type startTestRig struct {
	supervisor *Supervisor
	fs         *testutil.MockFileSystem
	secrets    *testutil.MockSecretStore
	appData    string
}

func newStartTestRig(t *testing.T, m *manifest.Manifest, configure func(*Options, *testutil.MockFileSystem, *testutil.MockSecretStore)) *startTestRig {
	t.Helper()
	bundlePath := t.TempDir()
	appData := filepath.Join(bundlePath, "appdata")
	fs := testutil.NewMockFileSystem()
	secrets := testutil.NewMockSecretStore(m)
	options := Options{
		Manifest: m, BundlePath: bundlePath, AppDataDir: appData,
		Clock: testutil.NewMockClock(time.Now()), FileSystem: fs, SecretStore: secrets,
		PortAllocator: testutil.NewMockPortAllocator(), HealthChecker: testutil.NewMockHealthChecker(),
	}
	if configure != nil {
		configure(&options, fs, secrets)
	}
	s, err := NewSupervisor(options)
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	return &startTestRig{supervisor: s, fs: fs, secrets: secrets, appData: appData}
}

func TestStart_BootstrapOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		manifest  *manifest.Manifest
		configure func(*Options, *testutil.MockFileSystem, *testutil.MockSecretStore)
		check     func(*testing.T, *startTestRig, error)
	}{
		{
			name:     "creates_app_data_dir",
			manifest: &manifest.Manifest{App: manifest.App{Name: "test-app", Version: "1.0.0"}, IPC: manifest.IPC{Host: "127.0.0.1", AuthTokenRel: "runtime/token"}, Telemetry: manifest.Telemetry{File: "telemetry.jsonl"}},
			check: func(t *testing.T, rig *startTestRig, _ error) {
				if !rig.fs.Dirs[rig.appData] {
					t.Fatalf("Start() did not create app data directory %s", rig.appData)
				}
			},
		},
		{
			name:     "fails_on_secret_load_error",
			manifest: &manifest.Manifest{App: manifest.App{Name: "test-app", Version: "1.0.0"}, IPC: manifest.IPC{Host: "127.0.0.1", AuthTokenRel: "runtime/token"}, Telemetry: manifest.Telemetry{File: "telemetry.jsonl"}},
			configure: func(_ *Options, _ *testutil.MockFileSystem, secrets *testutil.MockSecretStore) {
				secrets.SetLoadErr(errors.New("load failed"))
			},
			check: func(t *testing.T, _ *startTestRig, err error) {
				if err == nil || !strings.Contains(err.Error(), "load secrets") {
					t.Fatalf("Start() error = %v, want load-secrets failure", err)
				}
			},
		},
		{
			name:     "initializes_service_status",
			manifest: &manifest.Manifest{App: manifest.App{Name: "test-app", Version: "1.0.0"}, IPC: manifest.IPC{Host: "127.0.0.1", AuthTokenRel: "runtime/token"}, Telemetry: manifest.Telemetry{File: "telemetry.jsonl"}, Services: []manifest.Service{{ID: "api"}, {ID: "worker"}}},
			check: func(t *testing.T, rig *startTestRig, _ error) {
				statuses := rig.supervisor.ServiceStatuses()
				if len(statuses) != 2 {
					t.Fatalf("service statuses = %d, want 2", len(statuses))
				}
				for _, id := range []string{"api", "worker"} {
					if _, ok := statuses[id]; !ok {
						t.Errorf("missing status for %q", id)
					}
				}
			},
		},
		{
			name:     "waits_for_missing_secrets",
			manifest: &manifest.Manifest{App: manifest.App{Name: "test-app", Version: "1.0.0"}, IPC: manifest.IPC{Host: "127.0.0.1", AuthTokenRel: "runtime/token"}, Telemetry: manifest.Telemetry{File: "telemetry.jsonl"}, Services: []manifest.Service{{ID: "api"}}},
			configure: func(_ *Options, _ *testutil.MockFileSystem, secrets *testutil.MockSecretStore) {
				secrets.SetMissingRequired([]string{"API_KEY"})
			},
			check: func(t *testing.T, rig *startTestRig, _ error) {
				if rig.supervisor.servicesStarted {
					t.Fatal("services started while required secrets were missing")
				}
				status := rig.supervisor.ServiceStatuses()["api"]
				if !strings.Contains(status.Message, "waiting for secrets") {
					t.Fatalf("status = %q, want waiting for secrets", status.Message)
				}
			},
		},
		{
			name:     "persists_auth_token_and_ipc_port",
			manifest: &manifest.Manifest{App: manifest.App{Name: "test-app", Version: "1.0.0"}, IPC: manifest.IPC{Host: "127.0.0.1", AuthTokenRel: "runtime/auth-token"}, Telemetry: manifest.Telemetry{File: "telemetry.jsonl"}},
			check: func(t *testing.T, rig *startTestRig, err error) {
				if err != nil {
					t.Fatalf("Start() error = %v", err)
				}
				t.Cleanup(func() { _ = rig.supervisor.Shutdown(context.Background()) })
				for _, path := range []string{"runtime/auth-token", "runtime/ipc_port"} {
					if data := strings.TrimSpace(string(rig.fs.Files[filepath.Join(rig.appData, path)])); data == "" {
						t.Fatalf("Start() did not persist %s", path)
					}
				}
				port, parseErr := strconv.Atoi(strings.TrimSpace(string(rig.fs.Files[filepath.Join(rig.appData, "runtime/ipc_port")])))
				if parseErr != nil || port != rig.supervisor.opts.Manifest.IPC.Port {
					t.Fatalf("ipc_port = %d err=%v, want %d", port, parseErr, rig.supervisor.opts.Manifest.IPC.Port)
				}
			},
		},
		{
			name:     "fails_when_ipc_port_cannot_be_published",
			manifest: &manifest.Manifest{App: manifest.App{Name: "test-app", Version: "1.0.0"}, IPC: manifest.IPC{Host: "127.0.0.1", AuthTokenRel: "runtime/auth-token"}, Telemetry: manifest.Telemetry{File: "telemetry.jsonl"}},
			configure: func(options *Options, fs *testutil.MockFileSystem, _ *testutil.MockSecretStore) {
				options.FileSystem = &ipcPortPublishFailureFS{MockFileSystem: fs, failSuffix: filepath.Join("runtime", "ipc_port")}
			},
			check: func(t *testing.T, rig *startTestRig, err error) {
				if err == nil || !strings.Contains(err.Error(), "publish IPC port") {
					t.Fatalf("Start() error = %v, want IPC publication failure", err)
				}
				if rig.supervisor.started {
					t.Fatal("Start() marked the runtime started without a published caller endpoint")
				}
			},
		},
		{
			name:     "fails_on_migration_state_error",
			manifest: &manifest.Manifest{App: manifest.App{Name: "test-app", Version: "1.0.0"}, IPC: manifest.IPC{Host: "127.0.0.1", AuthTokenRel: "runtime/auth-token"}, Telemetry: manifest.Telemetry{File: "telemetry.jsonl"}},
			configure: func(options *Options, fs *testutil.MockFileSystem, _ *testutil.MockSecretStore) {
				fs.Files[filepath.Join(options.AppDataDir, "migrations.json")] = []byte("{invalid-json")
			},
			check: func(t *testing.T, _ *startTestRig, err error) {
				if err == nil || !strings.Contains(err.Error(), "load migrations") {
					t.Fatalf("Start() error = %v, want migration-state failure", err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newStartTestRig(t, tc.manifest, tc.configure)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			err := rig.supervisor.Start(ctx)
			tc.check(t, rig, err)
		})
	}
}

func TestStart_RollsBackPartialBundledStartup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("helper-process signal contract is exercised on Unix hosts")
	}
	bundle, appData, peerHome := t.TempDir(), t.TempDir(), t.TempDir()
	firstDir := filepath.Join(bundle, "resources", "first")
	if err := os.MkdirAll(firstDir, 0o700); err != nil {
		t.Fatal(err)
	}
	artifact := []byte("#!/bin/sh\necho $$ > \"$VROOLI_RESOURCE_DATA_DIR/pid\"\nexec sleep 3600\n")
	artifactPath := filepath.Join(firstDir, "server")
	if err := os.WriteFile(artifactPath, artifact, 0o700); err != nil {
		t.Fatal(err)
	}
	secondDir := filepath.Join(bundle, "resources", "second")
	if err := os.MkdirAll(secondDir, 0o700); err != nil {
		t.Fatal(err)
	}
	secondArtifact := []byte("#!/bin/sh\nexit 0\n")
	secondDigest := sha256.Sum256(secondArtifact)
	if err := os.WriteFile(filepath.Join(secondDir, "server"), secondArtifact, 0o700); err != nil {
		t.Fatal(err)
	}
	bootstrap := []byte("#!/bin/sh\nsleep 0.5\nexit 1\n")
	if err := os.WriteFile(filepath.Join(secondDir, "bootstrap.sh"), bootstrap, 0o700); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(artifact)
	digestText := hex.EncodeToString(digest[:])
	policy := resourcedeployment.ProviderPolicy{
		TargetDefaults: map[resourcedeployment.ProviderTarget]resourcedeployment.ProviderMode{
			resourcedeployment.ProviderTargetControlPlane:  resourcedeployment.ProviderManagedShared,
			resourcedeployment.ProviderTargetDesktopBundle: resourcedeployment.ProviderManagedPrivate,
		},
		AllowedModes:               []resourcedeployment.ProviderMode{resourcedeployment.ProviderManagedPrivate, resourcedeployment.ProviderManagedShared},
		SharedReuseRequiresConsent: true, ExternalManagement: "forbidden",
	}
	plan := &resourceplan.Plan{Resources: []resourceplan.Item{
		{Resource: "first", OS: runtime.GOOS, Architecture: runtime.GOARCH, Mode: "bundled-service", Service: &resourceplan.Service{
			ProviderPolicy: policy, Artifact: "server", Version: "1", SHA256: digestText,
			Arguments: []string{},
			Files:     []resourceplan.Artifact{{Name: "server", SHA256: digestText}},
		}},
		{Resource: "second", OS: runtime.GOOS, Architecture: runtime.GOARCH, Mode: "bundled-service", Service: &resourceplan.Service{
			ProviderPolicy: policy, Artifact: "server", Version: "1", SHA256: hex.EncodeToString(secondDigest[:]),
			Bootstrap: &resourcedeployment.ServiceBootstrap{Marker: "initialized", Executable: "bootstrap.sh"},
			Files:     []resourceplan.Artifact{{Name: "server", SHA256: hex.EncodeToString(secondDigest[:])}},
		}},
	}}
	manifestData := &manifest.Manifest{
		App:       manifest.App{Name: "test-app", Scenario: "scenario-to-desktop-dr5-rollback", Version: "1.0.0"},
		IPC:       manifest.IPC{Host: "127.0.0.1", AuthTokenRel: "runtime/token"},
		Telemetry: manifest.Telemetry{File: "telemetry.jsonl"},
	}
	s, err := NewSupervisor(Options{Manifest: manifestData, BundlePath: bundle, AppDataDir: appData, PeerHomeDir: peerHome})
	if err != nil {
		t.Fatal(err)
	}
	s.resourcePlan = plan
	defer func() {
		if pidBytes, readErr := os.ReadFile(filepath.Join(appData, "resources", "first", "data", "pid")); readErr == nil {
			if pid, parseErr := strconv.Atoi(strings.TrimSpace(string(pidBytes))); parseErr == nil {
				_ = platform.SignalPID(pid, true)
			}
		}
	}()
	startErr := s.Start(context.Background())
	if startErr == nil || !strings.Contains(startErr.Error(), "bundled managed resources") {
		t.Fatalf("Start() = %v, want late resource failure", startErr)
	}
	failedPort := manifestData.IPC.Port
	if s.IsStarted() {
		t.Fatal("failed Start left runtime marked started")
	}
	conn, dialErr := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(failedPort)), 100*time.Millisecond)
	if dialErr == nil {
		_ = conn.Close()
		t.Fatalf("failed Start left control listener reachable on port %d", failedPort)
	}
	if _, err := os.Stat(filepath.Join(appData, "runtime", "ipc_port")); !os.IsNotExist(err) {
		t.Fatalf("ipc_port after rollback: %v", err)
	}
	if _, err := peerrecord.Read(peerHome, manifestData.App.Scenario); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("peer record after rollback = %v, want absent", err)
	}
	pidBytes, err := os.ReadFile(filepath.Join(appData, "resources", "first", "data", "pid"))
	if err != nil {
		t.Fatalf("first resource did not start before seeded second failure (Start error %v): %v", startErr, err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if err != nil {
		t.Fatal(err)
	}
	if err := platform.SignalPIDWithSignal(pid, syscall.Signal(0)); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("partial resource pid %d survived rollback (kill probe: %v)", pid, err)
	}
	if err := s.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown after failed Start: %v", err)
	}
	if err := s.Shutdown(context.Background()); err != nil {
		t.Fatalf("repeated Shutdown after failed Start: %v", err)
	}
}

// ipcPortPublishFailureFS fails exactly the ipc_port write so the supervisor's
// publish path can be exercised without disturbing any other file operation.
type ipcPortPublishFailureFS struct {
	*testutil.MockFileSystem
	failSuffix string
}

func (f *ipcPortPublishFailureFS) WriteFile(path string, data []byte, perm os.FileMode) error {
	if strings.HasSuffix(path, f.failSuffix) {
		return errors.New("disk full")
	}
	return f.MockFileSystem.WriteFile(path, data, perm)
}

func TestPublishPeerRecordUsesAllocatedPorts(t *testing.T) {
	home := t.TempDir()
	allocator := testutil.NewMockPortAllocator()
	allocator.SetPort("api", "api", 23117)
	allocator.SetPort("landing-page-business-suite--api", "api", 23119)
	m := &manifest.Manifest{
		App:      manifest.App{Scenario: "device-control", Version: "1.2.3"},
		IPC:      manifest.IPC{Port: 23118, AuthTokenRel: "runtime/auth-token"},
		Services: []manifest.Service{{ID: "api"}, {ID: "landing-page-business-suite--api"}},
	}
	s := &Supervisor{
		opts:          Options{Manifest: m},
		appData:       t.TempDir(),
		peerHome:      home,
		portAllocator: allocator,
		startedAt:     time.Now(),
	}
	if err := s.publishPeerRecord(); err != nil {
		t.Fatalf("publishPeerRecord() error = %v", err)
	}
	record, err := peerrecord.Read(home, "device-control")
	if err != nil {
		t.Fatal(err)
	}
	if record.Tier != 2 || record.Version != "1.2.3" || record.Ports["api"] != 23117 || record.Ports["ipc"] != 23118 || len(record.Ports) != 2 || len(record.Provides) != 1 || record.Provides[0] != "api" {
		t.Fatalf("published peer record = %#v", record)
	}
}

func TestPublishPeerRecordSkipsExistingLiveOwner(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestPeerRecordLiveOwnerHelper$")
	cmd.Env = append(os.Environ(), "VROOLI_PEERRECORD_LIVE_OWNER_HELPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start peer owner helper: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	home := t.TempDir()
	if err := peerrecord.Write(home, peerrecord.Record{
		Scenario: "web-console",
		Instance: "live",
		OwnerPID: cmd.Process.Pid,
		Ports:    map[string]int{"api": 18196},
	}); err != nil {
		t.Fatalf("write live peer owner: %v", err)
	}

	s := &Supervisor{
		opts:    Options{Manifest: &manifest.Manifest{App: manifest.App{Scenario: "web-console"}}},
		appData: t.TempDir(), peerHome: home, portAllocator: testutil.NewMockPortAllocator(), startedAt: time.Now(),
	}
	if err := s.publishPeerRecord(); err != nil {
		t.Fatalf("publishPeerRecord() error = %v, want existing owner to be preserved without blocking startup", err)
	}
	if s.peerPublished {
		t.Fatal("peerPublished = true, want false when another live process owns the record")
	}
	got, err := peerrecord.Read(home, "web-console")
	if err != nil {
		t.Fatalf("read preserved peer record: %v", err)
	}
	if got.OwnerPID != cmd.Process.Pid || got.Ports["api"] != 18196 {
		t.Fatalf("peer record was changed: %#v", got)
	}
}

func TestPeerRecordLiveOwnerHelper(t *testing.T) {
	if os.Getenv("VROOLI_PEERRECORD_LIVE_OWNER_HELPER") != "1" {
		return
	}
	time.Sleep(time.Hour)
}

func TestTwoBundlesAllocateDistinctIPCPorts(t *testing.T) {
	newManifest := func(name string) *manifest.Manifest {
		return &manifest.Manifest{
			App:       manifest.App{Name: name, Version: "1.0.0"},
			IPC:       manifest.IPC{Host: "127.0.0.1", Port: 0, AuthTokenRel: "runtime/auth-token"},
			Telemetry: manifest.Telemetry{File: "telemetry/events.jsonl"},
			Ports:     &manifest.PortRules{DefaultRange: &manifest.PortRange{Min: 47000, Max: 48000}},
		}
	}
	newSupervisor := func(name string) *Supervisor {
		s, err := NewSupervisor(Options{
			Manifest:      newManifest(name),
			BundlePath:    t.TempDir(),
			AppDataDir:    t.TempDir(),
			DryRun:        true,
			SecretStore:   testutil.NewMockSecretStore(nil),
			HealthChecker: testutil.NewMockHealthChecker(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := newSupervisor("first-bundle")
	second := newSupervisor("second-bundle")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := first.Start(ctx); err != nil {
		t.Fatalf("start first bundle: %v", err)
	}
	t.Cleanup(func() { _ = first.Shutdown(context.Background()) })
	if err := second.Start(ctx); err != nil {
		t.Fatalf("start second bundle: %v", err)
	}
	t.Cleanup(func() { _ = second.Shutdown(context.Background()) })
	if first.opts.Manifest.IPC.Port == 0 || second.opts.Manifest.IPC.Port == 0 || first.opts.Manifest.IPC.Port == second.opts.Manifest.IPC.Port {
		t.Fatalf("allocated IPC ports collide: first=%d second=%d", first.opts.Manifest.IPC.Port, second.opts.Manifest.IPC.Port)
	}
	if _, err := os.Stat(filepath.Join(first.appData, "runtime", "ipc_port")); err != nil {
		t.Fatalf("first bundle did not publish its allocated IPC port: %v", err)
	}
	if _, err := os.Stat(filepath.Join(second.appData, "runtime", "ipc_port")); err != nil {
		t.Fatalf("second bundle did not publish its allocated IPC port: %v", err)
	}
}

func TestPublishPeerRecordDeclaresOnlyRootOwnerFeatures(t *testing.T) {
	home := t.TempDir()
	allocator := testutil.NewMockPortAllocator()
	allocator.SetPort("api", "api", 23117)
	allocator.SetPort("component-api", "component", 23119)
	allocator.SetPort("unlisted", "unknown", 23120)
	m := &manifest.Manifest{
		App:      manifest.App{Scenario: "audio-tools", Version: "9.9.9"},
		Features: map[string]manifest.FeatureExport{"audio.processing": {OwnerVersion: "0.0.1", Service: "api", Port: "api"}},
		Services: []manifest.Service{
			{ID: "api", Health: manifest.HealthCheck{Type: "http"}, Readiness: manifest.ReadinessCheck{Type: "port"}, Ports: &manifest.ServicePorts{Requested: []manifest.PortRequest{{Name: "api"}}}},
			{ID: "component-api", ComponentSlice: "usage", Health: manifest.HealthCheck{Type: "http"}, Readiness: manifest.ReadinessCheck{Type: "port"}, Ports: &manifest.ServicePorts{Requested: []manifest.PortRequest{{Name: "component"}}}},
		},
	}
	s := &Supervisor{opts: Options{Manifest: m}, appData: t.TempDir(), peerHome: home, portAllocator: allocator, startedAt: time.Now()}
	if err := s.publishPeerRecord(); err != nil {
		t.Fatal(err)
	}
	record, err := peerrecord.Read(home, "audio-tools")
	if err != nil {
		t.Fatal(err)
	}
	if len(record.Features) != 1 || record.Features["audio.processing"].OwnerVersion != "0.0.1" || record.Features["audio.processing"].Port != "api" {
		t.Fatalf("wrong owner feature: %#v", record.Features)
	}
	if record.Ports["component"] != 0 || record.Ports["unknown"] != 0 {
		t.Fatalf("non-root ports leaked: %#v", record.Ports)
	}
	m.Features["usage.live"] = manifest.FeatureExport{OwnerVersion: "0.0.1", Service: "component-api", Port: "component"}
	if err := s.publishPeerRecord(); err == nil {
		t.Fatal("component feature published as a full peer")
	}
}

func TestSM11FullFeatureRejectsChangedProbeIdentity(t *testing.T) {
	for _, change := range []string{"owner_version", "feature_withdrawn", "instance_replaced", "route_moved", "record_removed"} {
		t.Run(change, func(t *testing.T) {
			home := t.TempDir()
			record := peerrecord.Record{Scenario: "audio-tools", Version: "1.2.0", OwnerPID: os.Getpid(), StartedAt: time.Now(), Ports: map[string]int{}, Features: map[string]peerrecord.Feature{"audio.processing": {OwnerVersion: "1.2.0", Port: "api"}}}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/health" {
					http.NotFound(w, r)
					return
				}
				switch change {
				case "owner_version":
					record.Features["audio.processing"] = peerrecord.Feature{OwnerVersion: "2.0.0", Port: "api"}
				case "feature_withdrawn":
					delete(record.Features, "audio.processing")
				case "instance_replaced":
					record.StartedAt = record.StartedAt.Add(time.Second)
				case "route_moved":
					record.Ports["api"]++
				case "record_removed":
					if err := peerrecord.Remove(home, "audio-tools", os.Getpid()); err != nil {
						t.Error(err)
					}
					w.WriteHeader(http.StatusOK)
					return
				}
				if err := peerrecord.Write(home, record); err != nil {
					t.Error(err)
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()
			port, err := strconv.Atoi(strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
			if err != nil {
				t.Fatal(err)
			}
			record.Ports["api"] = port
			if err := peerrecord.Write(home, record); err != nil {
				t.Fatal(err)
			}
			s := &Supervisor{opts: Options{Manifest: &manifest.Manifest{App: manifest.App{Scenario: "web-console"}, Peers: []manifest.Peer{{Scenario: "audio-tools", VersionRange: ">=1 <2"}}}}, peerHome: home}
			selected, err := s.resolveFullFeature(context.Background(), nil, "audio-tools", "audio.processing", ">=1 <2")
			if err == nil || selected.Source != "" {
				t.Fatalf("changed provider returned after probe: selected=%+v error=%v", selected, err)
			}
		})
	}
}

// These states describe observations at a call boundary. Registry publication
// precedes readiness; only the feature resolver's successful probe permits
// stand-down. Bare discovery deliberately does not promise health.
func TestSM11SupervisorTopologyEventMatrix(t *testing.T) {
	states := []string{"closed", "unready", "full", "out_of_range"}
	events := []string{"lookup_again", "publish_ready", "publish_incompatible", "lose_health", "close"}
	next := [][]int{{0, 2, 3, 0, 0}, {1, 2, 3, 1, 0}, {2, 2, 3, 1, 0}, {3, 2, 3, 3, 0}}
	for _, local := range []bool{false, true} {
		for from := range states {
			for event := range events {
				t.Run(fmt.Sprintf("embedded_%t/%s/%s", local, states[from], events[event]), func(t *testing.T) {
					s, publish, healthCode := newSM11SelectionFixture(t, local)
					current := from
					applyState := func(state int) {
						t.Helper()
						healthCode.Store(200)
						switch state {
						case 0:
							publish("")
						case 1:
							healthCode.Store(503)
							publish("1.2.0")
						case 2:
							publish("1.2.0")
						case 3:
							publish("2.0.0")
						}
					}
					assert := func(state int) {
						t.Helper()
						selected, err := s.ResolveFeature(context.Background(), "audio-tools", "audio.processing", ">=1 <2")
						want := ""
						if state == 2 {
							want = "full_app"
						} else if local {
							want = "embedded"
						}
						if selected.Source != want || (want != "" && err != nil) || (want == "" && err == nil) {
							t.Fatalf("state%s selected=%+v error=%v want%s", states[state], selected, err, want)
						}
						if state == 2 && local {
							status, _ := s.getStatus("audio-tools--api")
							if !status.Skipped || s.getProc("audio-tools--api") != nil {
								t.Fatal("full selection did not stand down embedded owner")
							}
						}
					}
					applyState(current)
					assert(current)
					switch event {
					case 0:
					case 1:
						publish("1.2.0")
						healthCode.Store(200)
					case 2:
						publish("2.0.0")
					case 3:
						healthCode.Store(503)
					case 4:
						publish("")
					}
					current = next[from][event]
					assert(current)
				})
			}
		}
	}
}

func TestSM11SupervisorPublicationFallbackReplay(t *testing.T) {
	s, publish, healthCode := newSM11SelectionFixture(t, true)
	assert := func(label, want string) {
		t.Helper()
		selected, err := s.ResolveFeature(context.Background(), "audio-tools", "audio.processing", ">=1 <2")
		if err != nil || selected.Source != want {
			t.Fatalf("%s selected=%+v error=%v want%s", label, selected, err, want)
		}
		t.Logf("%s -> %s", label, selected.Source)
	}
	assert("embedded available", "embedded")
	healthCode.Store(503)
	publish("1.2.0")
	assert("published before ready", "embedded")
	healthCode.Store(200)
	assert("full ready and local stand-down", "full_app")
	assert("repeat lookup is stable", "full_app")
	healthCode.Store(503)
	assert("health lost, local fallback", "embedded")
	healthCode.Store(200)
	assert("full recovers", "full_app")
	publish("")
	assert("full closed, local fallback", "embedded")
	checker := s.healthChecker.(*testutil.MockHealthChecker)
	checker.SetWaitReadinessErr(errors.New("embedded not ready"))
	if selected, err := s.ResolveFeature(context.Background(), "audio-tools", "audio.processing", ">=1 <2"); err == nil || selected.Source != "" {
		t.Fatalf("unready fallback selected: %+v %v", selected, err)
	}
	checker.SetWaitReadinessErr(nil)
	assert("local readiness recovers", "embedded")
}

func newSM11SelectionFixture(t *testing.T, embedded bool) (*Supervisor, func(string), *atomic.Int32) {
	t.Helper()
	home := t.TempDir()
	healthCode := &atomic.Int32{}
	healthCode.Store(200)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(int(healthCode.Load()))
	}))
	t.Cleanup(endpoint.Close)
	port, err := strconv.Atoi(strings.TrimPrefix(endpoint.URL, "http://127.0.0.1:"))
	if err != nil {
		t.Fatal(err)
	}
	ports := testutil.NewMockPortAllocator()
	ports.SetPort("audio-tools--api", "api", 24569)
	m := &manifest.Manifest{App: manifest.App{Scenario: "web-console"}, Peers: []manifest.Peer{{Scenario: "audio-tools", VersionRange: ">=1 <2"}}}
	if embedded {
		m.Services = []manifest.Service{{ID: "audio-tools--api", Type: "api-binary"}}
		m.Peers[0].BundlePolicy = "embed"
		m.Peers[0].Features = map[string]manifest.FeatureExport{"audio.processing": {OwnerVersion: "1.2.0", Service: "audio-tools--api", Port: "api"}}
	}
	s, err := NewSupervisor(Options{Manifest: m, BundlePath: t.TempDir(), AppDataDir: t.TempDir(), PeerHomeDir: home, DryRun: true, PortAllocator: ports, SecretStore: testutil.NewMockSecretStore(nil), HealthChecker: testutil.NewMockHealthChecker()})
	if err != nil {
		t.Fatal(err)
	}
	s.runtimeCtx = context.Background()
	if embedded {
		s.setProc("audio-tools--api", &serviceProcess{started: time.Now()})
		s.setStatus("audio-tools--api", ServiceStatus{Ready: true})
	}
	publisherPorts := testutil.NewMockPortAllocator()
	publisherPorts.SetPort("api", "api", port)
	publisher := &Supervisor{opts: Options{Manifest: &manifest.Manifest{App: manifest.App{Scenario: "audio-tools", Version: "1.2.0"}, Services: []manifest.Service{{ID: "api", Health: manifest.HealthCheck{Type: "http"}, Readiness: manifest.ReadinessCheck{Type: "port"}, Ports: &manifest.ServicePorts{Requested: []manifest.PortRequest{{Name: "api"}}}}}, Features: map[string]manifest.FeatureExport{"audio.processing": {OwnerVersion: "1.2.0", Service: "api", Port: "api"}}}}, appData: t.TempDir(), peerHome: home, portAllocator: publisherPorts, startedAt: time.Now()}
	publish := func(version string) {
		t.Helper()
		if version == "" {
			if err := peerrecord.Remove(home, "audio-tools", os.Getpid()); err != nil {
				t.Fatal(err)
			}
			return
		}
		publisher.opts.Manifest.App.Version = version
		feature := publisher.opts.Manifest.Features["audio.processing"]
		feature.OwnerVersion = version
		publisher.opts.Manifest.Features["audio.processing"] = feature
		if err := publisher.publishPeerRecord(); err != nil {
			t.Fatal(err)
		}
	}
	return s, publish, healthCode
}

func TestSM11EmbeddedFeatureUsesProgramBindingRange(t *testing.T) {
	for _, tc := range []struct {
		name, ordinary, binding string
		want                    bool
	}{{"binding_restricts", ">=1 <2", ">=2 <3", false}, {"binding_overrides", ">=2 <3", ">=1 <2", true}} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := newSM11SelectionFixture(t, true)
			s.opts.Manifest.Peers[0].VersionRange = tc.ordinary
			s.opts.Manifest.ProgramBindingPeers = []manifest.Peer{{Scenario: "audio-tools", VersionRange: tc.binding}}
			selected, err := s.ResolveFeature(context.Background(), "audio-tools", "audio.processing", "")
			if tc.want && (err != nil || selected.Source != "embedded") {
				t.Fatalf("eligible binding not used: %+v %v", selected, err)
			}
			if !tc.want && (err == nil || selected.Source != "") {
				t.Fatalf("ineligible binding bypassed: %+v %v", selected, err)
			}
		})
	}
}

func TestReadinessCannotReviveExitedService(t *testing.T) {
	first, second := &serviceProcess{}, &serviceProcess{}
	s := Supervisor{serviceStatus: map[string]ServiceStatus{}, procs: map[string]*serviceProcess{"api": first}, clock: RealClock{}}
	s.setStatus("api", ServiceStatus{Message: "starting"})
	if !s.setProcessStatus("api", first, ServiceStatus{StartupFailure: 85}) {
		t.Fatal("exit not observed")
	}
	if s.setProcessStatus("api", first, ServiceStatus{Ready: true}) {
		t.Fatal("late readiness revived failed launch")
	}
	if st, _ := s.getStatus("api"); st.StartupFailure != 85 || st.Ready {
		t.Fatal("failure lost")
	}
	s.setProc("api", second)
	s.setStatus("api", ServiceStatus{Message: "starting"})
	if s.setProcessStatus("api", first, ServiceStatus{StartupFailure: 1}) {
		t.Fatal("stale exit applied to replacement")
	}
	if !s.setProcessStatus("api", second, ServiceStatus{Ready: true}) {
		t.Fatal("replacement could not become ready")
	}
}
