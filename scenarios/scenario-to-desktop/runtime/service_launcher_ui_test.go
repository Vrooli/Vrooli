package bundleruntime

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/assets"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/gpu"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/testutil"
)

// =============================================================================
// startUIBundleService Readiness Tests
// =============================================================================

func TestStartUIBundleService_ReadinessSuccess(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle")
	appData := filepath.Join(tmp, "appdata")

	if err := os.MkdirAll(filepath.Join(bundlePath, "ui", "dist"), 0o755); err != nil {
		t.Fatalf("failed to create ui dist dir: %v", err)
	}
	indexPath := filepath.Join(bundlePath, "ui", "dist", "index.html")
	if err := os.WriteFile(indexPath, []byte("<html></html>"), 0o644); err != nil {
		t.Fatalf("failed to write ui index: %v", err)
	}

	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		Services: []manifest.Service{
			{
				ID:   "ui",
				Type: "ui-bundle",
				Assets: []manifest.Asset{
					{Path: filepath.ToSlash(filepath.Join("ui", "dist", "index.html"))},
				},
				LogDir: filepath.ToSlash(filepath.Join("logs", "ui.log")),
				Ports: &manifest.ServicePorts{
					Requested: []manifest.PortRequest{
						{Name: "ui", Range: manifest.PortRange{Min: 24100, Max: 24200}},
					},
				},
				Health: manifest.HealthCheck{
					Type:     "http",
					Path:     "/health",
					PortName: "ui",
				},
				Readiness: manifest.ReadinessCheck{
					Type:     "health_success",
					PortName: "ui",
				},
			},
		},
	}

	s := newTestSupervisor(t, testSupervisorConfig{
		manifest:   m,
		bundlePath: bundlePath,
		appData:    appData,
	})

	realFS := RealFileSystem{}
	s.fs = realFS
	s.assetVerifier = assets.NewVerifier(bundlePath, realFS, s.telemetry)

	if ports, ok := s.portAllocator.(*testutil.MockPortAllocator); ok {
		ports.SetPort("ui", "ui", 0)
	}

	if err := s.startUIBundleService(context.Background(), m.Services[0]); err != nil {
		t.Fatalf("startUIBundleService failed: %v", err)
	}
	s.wg.Wait()
	defer s.stopServices(context.Background())

	status := s.ServiceStatuses()["ui"]
	if !status.Ready {
		t.Errorf("ui service ready = false, want true")
	}
	if status.Message != "ready" {
		t.Errorf("ui service message = %q, want %q", status.Message, "ready")
	}
}

func TestStartUIBundleService_ReadinessFailure(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle")
	appData := filepath.Join(tmp, "appdata")

	if err := os.MkdirAll(filepath.Join(bundlePath, "ui", "dist"), 0o755); err != nil {
		t.Fatalf("failed to create ui dist dir: %v", err)
	}
	indexPath := filepath.Join(bundlePath, "ui", "dist", "index.html")
	if err := os.WriteFile(indexPath, []byte("<html></html>"), 0o644); err != nil {
		t.Fatalf("failed to write ui index: %v", err)
	}

	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		Services: []manifest.Service{
			{
				ID:   "ui",
				Type: "ui-bundle",
				Assets: []manifest.Asset{
					{Path: filepath.ToSlash(filepath.Join("ui", "dist", "index.html"))},
				},
				LogDir: filepath.ToSlash(filepath.Join("logs", "ui.log")),
				Ports: &manifest.ServicePorts{
					Requested: []manifest.PortRequest{
						{Name: "ui", Range: manifest.PortRange{Min: 24100, Max: 24200}},
					},
				},
				Health: manifest.HealthCheck{
					Type:     "http",
					Path:     "/health",
					PortName: "ui",
				},
				Readiness: manifest.ReadinessCheck{
					Type:     "health_success",
					PortName: "ui",
				},
			},
		},
	}

	s := newTestSupervisor(t, testSupervisorConfig{
		manifest:   m,
		bundlePath: bundlePath,
		appData:    appData,
	})

	realFS := RealFileSystem{}
	s.fs = realFS
	s.assetVerifier = assets.NewVerifier(bundlePath, realFS, s.telemetry)

	if ports, ok := s.portAllocator.(*testutil.MockPortAllocator); ok {
		ports.SetPort("ui", "ui", 0)
	}
	if hc, ok := s.healthChecker.(*testutil.MockHealthChecker); ok {
		hc.SetWaitReadinessErr(errors.New("health check failed"))
	}

	if err := s.startUIBundleService(context.Background(), m.Services[0]); err != nil {
		t.Fatalf("startUIBundleService failed: %v", err)
	}
	s.wg.Wait()
	defer s.stopServices(context.Background())

	status := s.ServiceStatuses()["ui"]
	if status.Ready {
		t.Errorf("ui service ready = true, want false")
	}
	if !strings.Contains(status.Message, "health check failed") {
		t.Errorf("ui service message = %q, want readiness error", status.Message)
	}
}

func TestBuildUIHandlerServesHealthAssetsAndNavigationRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<main>desktop</main>"), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "asset.js"), []byte("console.log('desktop')"), 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}
	s := &Supervisor{portAllocator: testutil.NewMockPortAllocator()}
	handler := s.buildUIHandler(manifest.Service{Health: manifest.HealthCheck{Path: "/ready"}}, root)

	for _, test := range []struct {
		path string
		want int
		body string
	}{
		{path: "/ready", want: http.StatusOK, body: `{"status":"healthy"}`},
		{path: "/asset.js", want: http.StatusOK, body: "console.log('desktop')"},
		{path: "/", want: http.StatusOK, body: "<main>desktop</main>"},
		{path: "/nested/client-route", want: http.StatusBadGateway, body: "bundled API service is unavailable"},
	} {
		t.Run(test.path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, test.path, nil))
			if recorder.Code != test.want || !strings.Contains(recorder.Body.String(), test.body) {
				t.Fatalf("response = (%d, %q), want (%d, containing %q)", recorder.Code, recorder.Body.String(), test.want, test.body)
			}
		})
	}
}

func TestBuildUIHandlerRoutesNonAssetsToAPIAndHTMLNavigationToSPA(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<main>desktop</main>"), 0o644); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") == "websocket" {
			w.Header().Set("Upgrade", "websocket")
		}
		w.Header().Set("X-Routed", "api")
		_, _ = w.Write([]byte(r.Method + " " + r.URL.Path))
	}))
	defer api.Close()
	ports := testutil.NewMockPortAllocator()
	ports.SetPort("api", "http", api.Listener.Addr().(*net.TCPAddr).Port)
	s := &Supervisor{portAllocator: ports, opts: Options{Manifest: uiAPIManifest("api", "http")}}
	handler := s.buildUIHandler(manifest.Service{Health: manifest.HealthCheck{Path: "/ready"}}, root)

	for _, tt := range []struct{ name, path, accept, upgrade, want string }{
		{"connect", "/vrooli.web_console.v1.ai.AIService/Generate", "application/json", "", "GET /vrooli.web_console.v1.ai.AIService/Generate"},
		{"rest", "/api/v1/items", "application/json", "", "GET /api/v1/items"},
		{"websocket", "/socket", "", "websocket", "GET /socket"},
		{"navigation", "/nested/client-route", "text/html", "", "<main>desktop</main>"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set("Accept", tt.accept)
			if tt.upgrade != "" {
				req.Header.Set("Connection", "Upgrade")
				req.Header.Set("Upgrade", tt.upgrade)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, req)
			if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), tt.want) {
				t.Fatalf("response=(%d,%q), want %q", recorder.Code, recorder.Body.String(), tt.want)
			}
			if tt.name == "navigation" && recorder.Header().Get("X-Routed") != "" {
				t.Fatal("navigation reached API")
			}
		})
	}
}

func TestResolveAPIPortAcceptsHTTPAPIAndHTTPS(t *testing.T) {
	for _, name := range []string{"http", "api", "https"} {
		t.Run(name, func(t *testing.T) {
			ports := testutil.NewMockPortAllocator()
			ports.SetPort("backend", name, 21010)
			if got := (&Supervisor{portAllocator: ports, opts: Options{Manifest: uiAPIManifest("backend", name)}}).resolveAPIPort(); got != 21010 {
				t.Fatalf("resolveAPIPort() = %d, want 21010", got)
			}
		})
	}
}

func TestResolveUIPortHonorsHealthReadinessAndRequestedPortPriority(t *testing.T) {
	ports := testutil.NewMockPortAllocator()
	ports.SetPort("health", "health", 21001)
	ports.SetPort("readiness", "ready", 21002)
	ports.SetPort("requested", "ui", 21003)
	s := &Supervisor{portAllocator: ports}
	for _, test := range []struct {
		name string
		svc  manifest.Service
		want int
	}{
		{name: "health", svc: manifest.Service{ID: "health", Health: manifest.HealthCheck{PortName: "health"}}, want: 21001},
		{name: "readiness", svc: manifest.Service{ID: "readiness", Readiness: manifest.ReadinessCheck{PortName: "ready"}}, want: 21002},
		{name: "requested", svc: manifest.Service{ID: "requested", Ports: &manifest.ServicePorts{Requested: []manifest.PortRequest{{Name: "ui"}}}}, want: 21003},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := s.resolveUIPort(test.svc)
			if err != nil || got != test.want {
				t.Fatalf("resolveUIPort() = (%d, %v), want (%d, nil)", got, err, test.want)
			}
		})
	}
	if _, err := s.resolveUIPort(manifest.Service{ID: "missing"}); err == nil {
		t.Fatal("missing default UI port unexpectedly resolved")
	}
}

func uiAPIManifest(id, name string) *manifest.Manifest {
	return &manifest.Manifest{Services: []manifest.Service{{ID: id, Type: "api-binary", Ports: &manifest.ServicePorts{Requested: []manifest.PortRequest{{Name: name}}}}}}
}

func TestResolveAPIPortPrefersAPINamedService(t *testing.T) {
	ports := testutil.NewMockPortAllocator()
	ports.SetPort("worker", "api", 21010)
	ports.SetPort("desktop-api", "api", 21011)
	s := &Supervisor{portAllocator: ports, opts: Options{Manifest: uiAPIManifest("desktop-api", "api")}}
	if got := s.resolveAPIPort(); got != 21011 {
		t.Fatalf("declared API port=%d", got)
	}
	if s.buildAPIProxy() == nil {
		t.Fatal("missing API proxy")
	}
	if got := (&Supervisor{portAllocator: ports}).resolveAPIPort(); got != 0 {
		t.Fatalf("undeclared API port=%d", got)
	}
}

func TestAggregateUIBindsOwnAPIInsteadOfEmbeddedPeer(t *testing.T) {
	ports := testutil.NewMockPortAllocator()
	ports.SetPort("api", "api", 21011)
	ports.SetPort("audio-tools--api", "api", 21012)
	m := uiAPIManifest("api", "api")
	m.Services = append(m.Services, uiAPIManifest("audio-tools--api", "api").Services...)
	s := &Supervisor{portAllocator: ports, opts: Options{Manifest: m}}
	if got := s.resolveAPIPort(manifest.Service{ID: "ui"}); got != 21011 {
		t.Fatalf("root UI routed to %d", got)
	}
	if got := s.resolveAPIPort(manifest.Service{ID: "audio-tools--ui"}); got != 21012 {
		t.Fatalf("peer UI routed to %d", got)
	}
	m.Services = append(m.Services, uiAPIManifest("other", "api").Services...)
	ports.SetPort("other", "api", 21013)
	if got := s.resolveAPIPort(); got != 0 {
		t.Fatalf("ambiguous root API selected %d", got)
	}
}

func TestStartService_WithEnvironment(t *testing.T) {
	tmp := t.TempDir()
	binKey := platformBinaryKey()

	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		Services: []manifest.Service{
			{
				ID: "api",
				Binaries: map[string]manifest.Binary{
					binKey: {
						Path: "bin/api",
						Env: map[string]string{
							"LOG_LEVEL": "debug",
						},
					},
				},
				Env: map[string]string{
					"APP_NAME": "test",
				},
			},
		},
	}

	s := newTestSupervisor(t, testSupervisorConfig{
		manifest:   m,
		bundlePath: tmp,
		appData:    tmp,
	})

	svc := m.Services[0]

	ctx := context.Background()
	err := s.startService(ctx, svc)
	if err != nil {
		t.Fatalf("startService() error = %v", err)
	}

	// Process should have been started with env
	pr := s.procRunner.(*testutil.MockProcessRunner)
	startedCmds := pr.StartedCmds()
	if len(startedCmds) == 0 {
		t.Error("startService() should start process with environment")
	}
}

func TestStartService_GPURequiredMissing(t *testing.T) {
	tmp := t.TempDir()
	binKey := platformBinaryKey()
	rec := &recordingTelemetry{}

	status := gpu.Status{Available: false, Method: "mock", Reason: "no gpu detected"}
	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		Services: []manifest.Service{
			{
				ID: "gpu-api",
				Binaries: map[string]manifest.Binary{
					binKey: {Path: "bin/api"},
				},
				GPU: &manifest.GPURequirements{Requirement: "required"},
			},
		},
	}

	s := newTestSupervisor(t, testSupervisorConfig{
		manifest:   m,
		bundlePath: tmp,
		appData:    tmp,
		telemetry:  rec,
		gpuStatus:  status,
	})
	s.gpuApplier = gpu.NewApplier(status, rec)

	err := s.startService(context.Background(), m.Services[0])
	if err == nil {
		t.Fatal("startService() expected error when GPU is required but unavailable")
	}
	if !strings.Contains(err.Error(), "gpu required") {
		t.Fatalf("startService() error = %v, want gpu required error", err)
	}
	if !rec.Has("gpu_required_missing") {
		t.Errorf("gpu_required_missing telemetry not recorded")
	}
	pr := s.procRunner.(*testutil.MockProcessRunner)
	if len(pr.StartedCmds()) != 0 {
		t.Errorf("startService() should not launch process when GPU is missing, got %d starts", len(pr.StartedCmds()))
	}
}

func TestStartService_GPUOptionalFallback(t *testing.T) {
	tmp := t.TempDir()
	binKey := platformBinaryKey()
	rec := &recordingTelemetry{}

	status := gpu.Status{Available: false, Method: "mock", Reason: "no gpu detected"}
	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		Services: []manifest.Service{
			{
				ID: "gpu-worker",
				Binaries: map[string]manifest.Binary{
					binKey: {Path: "bin/worker"},
				},
				GPU: &manifest.GPURequirements{Requirement: "optional_with_cpu_fallback"},
			},
		},
	}

	s := newTestSupervisor(t, testSupervisorConfig{
		manifest:   m,
		bundlePath: tmp,
		appData:    tmp,
		telemetry:  rec,
		gpuStatus:  status,
	})
	s.gpuApplier = gpu.NewApplier(status, rec)

	if err := s.startService(context.Background(), m.Services[0]); err != nil {
		t.Fatalf("startService() unexpected error with optional GPU fallback: %v", err)
	}

	pr := s.procRunner.(*testutil.MockProcessRunner)
	envCalls := pr.StartedEnvs()
	if len(envCalls) == 0 {
		t.Fatal("startService() should start process and record env")
	}
	envMap := envSliceToMap(envCalls[0])
	if envMap["BUNDLE_GPU_MODE"] != "cpu" {
		t.Errorf("BUNDLE_GPU_MODE = %q, want %q", envMap["BUNDLE_GPU_MODE"], "cpu")
	}
	if envMap["BUNDLE_GPU_AVAILABLE"] != "false" {
		t.Errorf("BUNDLE_GPU_AVAILABLE = %q, want %q", envMap["BUNDLE_GPU_AVAILABLE"], "false")
	}
	if !rec.Has("gpu_fallback_cpu") {
		t.Errorf("gpu_fallback_cpu telemetry not recorded")
	}
}

func TestStartService_GPUOptionalWarn(t *testing.T) {
	tmp := t.TempDir()
	binKey := platformBinaryKey()
	rec := &recordingTelemetry{}

	status := gpu.Status{Available: false, Method: "mock", Reason: "no gpu detected"}
	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		Services: []manifest.Service{
			{
				ID: "gpu-ui",
				Binaries: map[string]manifest.Binary{
					binKey: {Path: "bin/ui"},
				},
				GPU: &manifest.GPURequirements{Requirement: "optional_but_warn"},
			},
		},
	}

	s := newTestSupervisor(t, testSupervisorConfig{
		manifest:   m,
		bundlePath: tmp,
		appData:    tmp,
		telemetry:  rec,
		gpuStatus:  status,
	})
	s.gpuApplier = gpu.NewApplier(status, rec)

	if err := s.startService(context.Background(), m.Services[0]); err != nil {
		t.Fatalf("startService() unexpected error with optional warn GPU: %v", err)
	}

	pr := s.procRunner.(*testutil.MockProcessRunner)
	envCalls := pr.StartedEnvs()
	if len(envCalls) == 0 {
		t.Fatal("startService() should start process and record env for optional warn")
	}
	envMap := envSliceToMap(envCalls[0])
	if envMap["BUNDLE_GPU_MODE"] != "cpu" {
		t.Errorf("BUNDLE_GPU_MODE = %q, want %q", envMap["BUNDLE_GPU_MODE"], "cpu")
	}
	if envMap["BUNDLE_GPU_AVAILABLE"] != "false" {
		t.Errorf("BUNDLE_GPU_AVAILABLE = %q, want %q", envMap["BUNDLE_GPU_AVAILABLE"], "false")
	}
	if !rec.Has("gpu_optional_unavailable") {
		t.Errorf("gpu_optional_unavailable telemetry not recorded")
	}
}

func TestStartService_WithWorkingDirectory(t *testing.T) {
	tmp := t.TempDir()
	binKey := platformBinaryKey()

	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		Services: []manifest.Service{
			{
				ID: "api",
				Binaries: map[string]manifest.Binary{
					binKey: {
						Path: "bin/api",
						CWD:  "services/api",
					},
				},
			},
		},
	}

	s := newTestSupervisor(t, testSupervisorConfig{
		manifest:   m,
		bundlePath: tmp,
		appData:    tmp,
	})

	svc := m.Services[0]

	ctx := context.Background()
	err := s.startService(ctx, svc)
	if err != nil {
		t.Fatalf("startService() error = %v", err)
	}
}

func TestStartService_ProcessStartFails(t *testing.T) {
	tmp := t.TempDir()
	binKey := platformBinaryKey()

	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		Services: []manifest.Service{
			{
				ID: "api",
				Binaries: map[string]manifest.Binary{
					binKey: {Path: "bin/api"},
				},
			},
		},
	}

	s := newTestSupervisor(t, testSupervisorConfig{
		manifest:      m,
		bundlePath:    tmp,
		appData:       tmp,
		procShouldErr: true,
	})

	svc := m.Services[0]

	ctx := context.Background()
	err := s.startService(ctx, svc)
	if err == nil {
		t.Fatal("startService() expected error when process start fails")
	}
}

func TestBuildUIHandlerRollbackServesInstalledEntry(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("installed"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &Supervisor{portAllocator: testutil.NewMockPortAllocator()}
	handler := s.buildUIHandler(manifest.Service{}, root)
	for _, path := range []string{"/", "/metrics/cpu"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept", "text/html")
		req.Header.Set("If-Modified-Since", "Sat, 01 Jan 2050 00:00:00 GMT")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != 200 || rec.Body.String() != "installed" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %d %v %s", path, rec.Code, rec.Header(), rec.Body.String())
		}
	}
}

func TestBuildUIHandlerHistoryBase(t *testing.T) {
	root := t.TempDir()
	s := &Supervisor{portAllocator: testutil.NewMockPortAllocator()}
	for _, tc := range []struct{ head, want string }{
		{`<head>`, `<head><base href="/">`},
		{`<HEAD lang="en">`, `<HEAD lang="en"><base href="/">`},
		{`<head><base href="/owner/">`, `<head><base href="/owner/">`},
	} {
		const script = `<script type="module" src="./assets/index.js"></script></head>`
		if err := os.WriteFile(filepath.Join(root, "index.html"), []byte(tc.head+script), 0600); err != nil {
			t.Fatal(err)
		}
		handler := s.buildUIHandler(manifest.Service{}, root)
		for _, path := range []string{"/metrics/memory", "/instances/id", "/index.html", "/"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Accept", "text/html")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != 200 || rec.Body.String() != tc.want+script || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestWebConsoleProxyPreservesOnlyLocalRendererAuthority(t *testing.T) {
	ports := testutil.NewMockPortAllocator()
	ports.SetPort("api", "api", 21011)
	m := uiAPIManifest("api", "api")
	m.App.Scenario = "web-console"
	s := &Supervisor{portAllocator: ports, opts: Options{Manifest: m}}
	proxy := s.buildAPIProxy(manifest.Service{ID: "ui"})
	for peer, want := range map[string]string{
		"127.0.0.1:45000": "127.0.0.1:21122",
		"[::1]:45001":     "127.0.0.1:21122",
		"192.0.2.4:45002": "",
	} {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:21122/api/v1/private-browser/device-control", nil)
		r.RemoteAddr = peer
		r.Header.Set("X-Forwarded-Host", "spoofed.invalid")
		proxy.Director(r)
		if got := r.Header.Get("X-Forwarded-Host"); got != want {
			t.Fatalf("%s forwarded authority %q, want %q", peer, got, want)
		}
	}
}
