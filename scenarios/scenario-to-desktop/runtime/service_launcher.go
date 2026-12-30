package bundleruntime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/assets"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/deps"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/diagnostics"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	resourceplan "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/resources"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/strutil"
)

// =============================================================================
// Asset Management (uses cached verifier)
// =============================================================================

// ensureAssets verifies all required assets for a service exist and are valid.
func (s *Supervisor) ensureAssets(svc manifest.Service) error {
	if svc.ComponentID != "" {
		return assets.NewVerifier(s.serviceBundleRoot(svc), s.fs, s.telemetry).EnsureAssets(svc)
	}
	return s.assetVerifier.EnsureAssets(svc)
}

// =============================================================================
// Playwright Conventions (delegates to assets package)
// =============================================================================

// applyPlaywrightConventions sets up environment variables for Playwright-based services.
func (s *Supervisor) applyPlaywrightConventions(svc manifest.Service, env map[string]string) error {
	cfg := assets.PlaywrightConfig{
		BundlePath: s.opts.BundlePath,
		FS:         s.fs,
		Ports:      s.portAllocator,
	}
	return assets.ApplyPlaywrightConventions(cfg, svc, env)
}

// =============================================================================
// GPU Requirement (uses cached applier)
// =============================================================================

// applyGPURequirement enforces GPU requirements for a service.
func (s *Supervisor) applyGPURequirement(env map[string]string, svc manifest.Service) error {
	return s.gpuApplier.Apply(env, svc)
}

// exitCode extracts the exit code from an error, if available.
func exitCode(err error) *int {
	if err == nil {
		code := 0
		return &code
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code := ee.ExitCode()
		return &code
	}
	return nil
}

// serviceProcess tracks a running service process.
type serviceProcess struct {
	proc     Process
	logPath  string
	logFile  File // log file handle for closing
	service  manifest.Service
	started  time.Time
	cancel   context.CancelFunc
	stopping bool
}

// launchServices starts all services in dependency order.
func (s *Supervisor) launchServices(ctx context.Context) error {
	s.componentMu.Lock()
	defer s.componentMu.Unlock()
	if err := s.activatePendingUpdates(ctx); err != nil {
		return err
	}
	services := s.effectiveServices()
	order, err := deps.TopoSort(services)
	if err != nil {
		return fmt.Errorf("dependency sort: %w", err)
	}
	// The optimized Electron profile opts into concurrent launch of independent
	// services. WaitForDependencies still gates each service on its declared
	// dependency health, so only independent branches overlap. Keep the default
	// serial path stable for sidecar and existing bundles.
	if strings.EqualFold(os.Getenv("VROOLI_DESKTOP_PARALLEL_START"), "true") {
		return s.launchServicesParallel(ctx, order)
	}

	for _, id := range order {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		svc := deps.FindService(services, id)
		if svc == nil {
			continue
		}
		s.launchOneService(ctx, *svc)
	}
	return nil
}

func (s *Supervisor) launchServicesParallel(ctx context.Context, order []string) error {
	var wg sync.WaitGroup
	services := s.effectiveServices()
	for _, id := range order {
		svc := deps.FindService(services, id)
		if svc == nil {
			continue
		}
		wg.Add(1)
		go func(svc manifest.Service) {
			defer wg.Done()
			select {
			case <-ctx.Done():
				return
			default:
			}
			s.launchOneService(ctx, svc)
		}(*svc)
	}
	wg.Wait()
	return ctx.Err()
}

// launchOneService applies the same eligibility, dependency and failure policy
// whether independent services are launched serially or concurrently.
func (s *Supervisor) launchOneService(ctx context.Context, svc manifest.Service) {
	if s.getProc(svc.ID) != nil {
		return
	}
	if skip, reason := s.shouldSkipAuthenticationService(svc); skip {
		s.setStatus(svc.ID, ServiceStatus{Skipped: true, Message: reason})
		return
	}
	if skip, reason := shouldSkipService(svc); skip {
		message := "skipped: on-demand service"
		if reason != "" {
			message = fmt.Sprintf("skipped: %s", reason)
		}
		s.setStatus(svc.ID, ServiceStatus{Skipped: true, Message: message})
		return
	}
	if err := s.healthChecker.WaitForDependencies(ctx, &svc); err != nil {
		failure := s.newFailure(svc.ID, diagnostics.StageDependency, "wait_dependencies", err, nil)
		s.setStatus(svc.ID, ServiceStatus{
			Message:        failure.Description(),
			StartupFailure: preflight.StartupExitCode(err),
			Failure:        &failure,
		})
		s.recordFailure(failure)
		fields := failureEvidenceFields(failure)
		fields["service_id"] = svc.ID
		_ = s.recordTelemetry("service_blocked", fields)
		return
	}
	if err := s.startService(ctx, svc); err != nil {
		stage, operation := launchStage(err)
		failure := s.newFailure(svc.ID, stage, operation, err, nil)
		s.setStatus(svc.ID, ServiceStatus{
			Message:        failure.Description(),
			StartupFailure: preflight.StartupExitCode(err),
			Failure:        &failure,
		})
		s.recordFailure(failure)
		fields := failureEvidenceFields(failure)
		fields["service_id"] = svc.ID
		_ = s.recordTelemetry("service_start_failed", fields)
	}
}

// shouldSkipAuthenticationService keeps an optional local authenticator
// dormant unless the selected mode explicitly requires it. A bundle may carry
// the provider so an operator can opt into local_multi_user later, but that
// provider must not become a hidden dependency of personal_local, remote_vrooli,
// or shared_provider. Mode transitions are persisted by the protected runtime
// API and take effect on the next managed restart.
func (s *Supervisor) shouldSkipAuthenticationService(svc manifest.Service) (bool, string) {
	if s == nil || s.authModes == nil || s.opts.Manifest == nil || s.opts.Manifest.Authentication == nil {
		return false, ""
	}
	profile := s.authModes.currentProfile()
	if profile == nil || profile.RequiresAuthenticator {
		return false, ""
	}

	providerIDs := make(map[string]struct{})
	if id := strings.TrimSpace(s.opts.Manifest.Authentication.ProviderServiceID); id != "" {
		providerIDs[id] = struct{}{}
	}
	for _, alternate := range s.opts.Manifest.Authentication.ModeProfiles {
		if id := strings.TrimSpace(alternate.ProviderServiceID); id != "" {
			providerIDs[id] = struct{}{}
		}
	}
	if _, ok := providerIDs[strings.TrimSpace(svc.ID)]; !ok {
		return false, ""
	}
	return true, fmt.Sprintf("skipped: authenticator is disabled in %s mode", profile.Mode)
}

func shouldSkipService(svc manifest.Service) (bool, string) {
	if svc.ComponentSlice != "" {
		return true, "optional feature starts on demand"
	}
	if len(svc.Metadata) == 0 {
		return false, ""
	}
	runMode, ok := svc.Metadata["run_mode"].(string)
	if !ok || !strings.EqualFold(runMode, "on_demand") {
		return false, ""
	}
	if reason, ok := svc.Metadata["skip_reason"].(string); ok && strings.TrimSpace(reason) != "" {
		return true, reason
	}
	return true, ""
}

// startService launches a single service and sets up monitoring.
func (s *Supervisor) startService(ctx context.Context, svc manifest.Service) error {
	if s.opts.DryRun {
		s.setStatus(svc.ID, ServiceStatus{Ready: true, Message: "dry-run"})
		return nil
	}

	if strings.EqualFold(svc.Type, "ui-bundle") {
		return s.startUIBundleService(ctx, svc)
	}

	bin, ok := s.opts.Manifest.ResolveBinary(svc)
	if !ok {
		return atLaunchStage(diagnostics.StagePrepare, "resolve_binary", fmt.Errorf("resolve binary for service %s", svc.ID))
	}

	envMap, err := s.prepareServiceEnv(ctx, svc, bin)
	if err != nil {
		return atLaunchStage(diagnostics.StagePrepare, "prepare_service", err)
	}
	s.recordIsolationObservation(svc.ID, envMap)

	cmdPath := manifest.ResolvePath(s.serviceBundleRoot(svc), bin.Path)
	cmdCtx, cancel := context.WithCancel(ctx)
	args, err := s.serviceRenderer(svc).RenderArgs(bin.Args)
	if err != nil {
		cancel()
		return atLaunchStage(diagnostics.StagePrepare, "render_arguments", fmt.Errorf("render arguments for service %s: %w", svc.ID, err))
	}

	workDir := s.serviceBundleRoot(svc)
	if bin.CWD != "" {
		workDir = manifest.ResolvePath(s.serviceBundleRoot(svc), bin.CWD)
	}

	logWriter, logPath, err := s.logWriter(svc)
	if err != nil {
		cancel()
		return atLaunchStage(diagnostics.StagePrepare, "open_log", err)
	}
	defer func() {
		if err != nil && logWriter != nil {
			_ = logWriter.Close()
		}
	}()

	proc, err := s.procRunner.Start(cmdCtx, cmdPath, args, strutil.EnvMapToList(envMap), workDir, logWriter, logWriter)
	if err != nil {
		cancel()
		return atLaunchStage(diagnostics.StageProcessStart, "start_process", fmt.Errorf("start %s: %w", svc.ID, err))
	}

	svcProc := &serviceProcess{
		proc:    proc,
		logPath: logPath,
		logFile: logWriter,
		service: svc,
		started: s.clock.Now(),
		cancel:  cancel,
	}
	s.setProc(svc.ID, svcProc)
	s.setStatus(svc.ID, ServiceStatus{Ready: false, Message: "starting"})
	_ = s.recordTelemetry("service_start", map[string]interface{}{"service_id": svc.ID})

	s.monitorReadiness(cmdCtx, svc, nil)
	s.monitorExit(svcProc, proc)

	return nil
}

// prepareServiceEnv handles all pre-launch preparation: dirs, env, secrets, assets, migrations.
func (s *Supervisor) prepareServiceEnv(ctx context.Context, svc manifest.Service, bin manifest.Binary) (map[string]string, error) {
	if err := s.prepareServiceDirs(svc); err != nil {
		return nil, err
	}

	envMap, err := s.renderEnvMap(svc, bin)
	if err != nil {
		return nil, err
	}
	ownerScenario, err := s.serviceOwnerScenario(svc.ID)
	if err != nil {
		return nil, err
	}
	if ownerScenario != "" {
		// A bundle may carry API binaries for peer scenarios. Those binaries
		// need their own lifecycle and storage identity, not the root app's.
		envMap["VROOLI_SCENARIO"] = ownerScenario
	}
	// Bind bundled local-auth consumers to the exact token path declared by the
	// manifest. The runtime owns this value so a service cannot accidentally
	// authenticate against a different file or fall back to its OS user.
	envMap["VROOLI_AUTH_LOCAL_TOKEN_FILE"] = manifest.ResolvePath(s.appData, s.opts.Manifest.IPC.AuthTokenRel)
	envMap["VROOLI_RUNTIME_URL"] = fmt.Sprintf("http://127.0.0.1:%d", s.opts.Manifest.IPC.Port)
	if s.resourceServer != nil {
		for key, value := range s.resourceServer.Environment() {
			if existing, exists := envMap[key]; exists && existing != value {
				return nil, fmt.Errorf("shared managed resource environment conflicts with service %s variable %s", svc.ID, key)
			}
			envMap[key] = value
		}
	}

	if err := s.applySecrets(envMap, svc); err != nil {
		return nil, err
	}
	if err := s.applyPlaywrightConventions(svc, envMap); err != nil {
		return nil, err
	}
	if err := s.applyGPURequirement(envMap, svc); err != nil {
		return nil, err
	}

	if err := s.ensureAssets(svc); err != nil {
		return nil, err
	}

	if err := s.runMigrations(ctx, svc, bin, envMap); err != nil {
		return nil, err
	}

	s.bindDeviceControl(ownerScenario, envMap)
	s.bindWorkspaceLinks(svc, envMap)
	return envMap, nil
}

// serviceOwnerScenario resolves a bundled service to the scenario identity that
// owns its lifecycle and storage. Peer services use the scenario prefix in the
// service ID and must be declared by the bundle.
func (s *Supervisor) serviceOwnerScenario(serviceID string) (string, error) {
	if s.opts.Manifest == nil {
		return "", fmt.Errorf("manifest is required to resolve service owner for %s", serviceID)
	}
	m := s.opts.Manifest
	root := strings.TrimSpace(m.App.Scenario)
	if !strings.Contains(serviceID, "--") {
		return root, nil
	}
	owner := ""
	for _, peer := range append(append([]manifest.Peer(nil), m.Peers...), m.ProgramBindingPeers...) {
		scenario := strings.TrimSpace(peer.Scenario)
		if scenario == "" || !strings.HasPrefix(serviceID, scenario+"--") {
			continue
		}
		if len(scenario) > len(owner) {
			owner = scenario
		}
	}
	if owner == "" {
		return "", fmt.Errorf("service %s has no declared scenario owner", serviceID)
	}
	return owner, nil
}

// monitorReadiness watches for service readiness in a background goroutine.
// extraFields are appended to telemetry events.
func (s *Supervisor) monitorReadiness(ctx context.Context, svc manifest.Service, extraFields map[string]interface{}) {
	svcID := svc.ID
	checker := s.serviceHealthChecker(svc)
	process := s.getProc(svcID)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if err := checker.WaitForReadiness(ctx, svcID); err != nil {
			failure := s.newFailure(svcID, diagnostics.StageReadinessCheck, "readiness", err, nil)
			if !s.setProcessStatus(svcID, process, ServiceStatus{Ready: false, Message: failure.Description(), Failure: &failure}) {
				return
			}
			if failure.Reason != diagnostics.ReasonCanceled {
				s.recordFailure(failure)
			}
			fields := failureEvidenceFields(failure)
			fields["service_id"] = svcID
			for k, v := range extraFields {
				fields[k] = v
			}
			_ = s.recordTelemetry("service_not_ready", fields)
			return
		}
		if !s.setProcessStatus(svcID, process, ServiceStatus{Ready: true, Message: "ready"}) {
			return
		}
		fields := map[string]interface{}{"service_id": svcID}
		for k, v := range extraFields {
			fields[k] = v
		}
		_ = s.recordTelemetry("service_ready", fields)
	}()
}

// monitorExit watches for unexpected process exits in a background goroutine.
func (s *Supervisor) monitorExit(svcProc *serviceProcess, proc Process) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		err := proc.Wait()
		code := exitCode(err)
		failureCode := 1
		if svcProc.service.Type == "api-binary" && code != nil {
			switch *code {
			case preflight.StartupStorageFull, preflight.StartupAccessDenied:
				failureCode = *code
			}
		}
		if svcProc.stopping {
			s.setProcessStatus(svcProc.service.ID, svcProc, ServiceStatus{Message: "stopped", ExitCode: code, StartupFailure: failureCode})
		} else {
			failure := s.newFailure(svcProc.service.ID, diagnostics.StageProcessExit, "wait_process", err, code)
			if s.setProcessStatus(svcProc.service.ID, svcProc, ServiceStatus{
				Message:        failure.Description(),
				ExitCode:       code,
				StartupFailure: failureCode,
				Failure:        &failure,
			}) {
				s.recordFailure(failure)
				fields := failureEvidenceFields(failure)
				fields["service_id"] = svcProc.service.ID
				_ = s.recordTelemetry("service_exit", fields)
			}
		}
		if svcProc.logFile != nil {
			_ = svcProc.logFile.Close()
		}
	}()
}

// startUIBundleService serves UI assets from the bundle using an embedded static server.
func (s *Supervisor) startUIBundleService(ctx context.Context, svc manifest.Service) error {
	if err := s.prepareServiceDirs(svc); err != nil {
		return err
	}
	s.recordIsolationObservation(svc.ID, map[string]string{"APP_DATA_DIR": s.appData, "VROOLI_STORAGE_ROOT": filepath.Join(s.appData, "storage")})

	port, err := s.resolveUIPort(svc)
	if err != nil {
		return err
	}

	serveRoot, err := s.resolveUIDistRoot(svc)
	if err != nil {
		return err
	}

	if err := s.ensureAssets(svc); err != nil {
		return err
	}

	logWriter, logPath, err := s.logWriter(svc)
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("listen on %d: %w", port, err)
	}

	handler := s.buildUIHandler(svc, serveRoot)
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	serverCtx, cancel := context.WithCancel(ctx)

	svcProc := &serviceProcess{
		proc:    nil, // managed in-process
		logPath: logPath,
		logFile: logWriter,
		service: svc,
		started: s.clock.Now(),
		cancel:  cancel,
	}
	s.setProc(svc.ID, svcProc)

	go func() {
		_ = server.Serve(ln)
	}()
	go func() {
		<-serverCtx.Done()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.WithoutCancel(serverCtx), 3*time.Second)
		defer shutdownCancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	s.setStatus(svc.ID, ServiceStatus{Ready: false, Message: "starting"})
	_ = s.recordTelemetry("service_start", map[string]interface{}{
		"service_id": svc.ID,
		"port":       port,
		"type":       "ui-bundle",
	})

	extraFields := map[string]interface{}{"port": port, "type": "ui-bundle"}
	s.monitorReadiness(serverCtx, svc, extraFields)

	return nil
}

// resolveUIPort determines which port name to use for a UI bundle service.
func (s *Supervisor) resolveUIPort(svc manifest.Service) (int, error) {
	portName := "ui"
	switch {
	case svc.Health.PortName != "":
		portName = svc.Health.PortName
	case svc.Readiness.PortName != "":
		portName = svc.Readiness.PortName
	case svc.Ports != nil && len(svc.Ports.Requested) > 0:
		portName = svc.Ports.Requested[0].Name
	}
	port, err := s.portAllocator.Resolve(svc.ID, portName)
	if err != nil {
		return 0, fmt.Errorf("allocate port for %s: %w", svc.ID, err)
	}
	return port, nil
}

var (
	documentHead = regexp.MustCompile(`(?i)<head(?:[[:space:]][^>]*)?>`)
	documentBase = regexp.MustCompile(`(?i)<base[[:space:]][^>]*\bhref[[:space:]]*=`)
)

// Bundles are mounted at the origin root. A history navigation such as
// /metrics/memory otherwise resolves Vite's ./assets relative to /metrics/.
// Preserve explicit application bases and serve the installed files unchanged.
func desktopEntry(document []byte) []byte {
	head := documentHead.FindIndex(document)
	if head == nil || documentBase.Match(document) {
		return document
	}
	const base = `<base href="/">`
	result := make([]byte, 0, len(document)+len(base))
	result = append(result, document[:head[1]]...)
	result = append(result, base...)
	return append(result, document[head[1]:]...)
}

// buildUIHandler creates the HTTP handler for a UI bundle service with health, API proxy, and SPA fallback.
func (s *Supervisor) buildUIHandler(svc manifest.Service, serveRoot string) http.Handler {
	healthPath := svc.Health.Path
	if healthPath == "" {
		healthPath = "/health"
	}

	return desktopUIHandler(serveRoot, healthPath, s.buildAPIProxy(svc), s.privateRenderer(svc))
}

// Installed applications and the original bundle share one static asset,
// SPA navigation and API dispatch policy.
func desktopUIHandler(serveRoot, healthPath string, apiProxy *httputil.ReverseProxy, privateRenderer http.Handler) http.Handler {
	fileServer := http.FileServer(http.Dir(serveRoot))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if privateRenderer != nil {
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
			if deviceControlAPI(r.URL.Path) {
				privateRenderer.ServeHTTP(w, r)
				return
			}
			r.Header.Del(rendererProofHeader)
		}
		if r.URL.Path == healthPath {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
			return
		}

		path := filepath.Join(serveRoot, filepath.Clean("/"+strings.TrimPrefix(r.URL.Path, "/")))
		if info, err := os.Stat(path); err == nil && !info.IsDir() && path != filepath.Join(serveRoot, "index.html") {
			fileServer.ServeHTTP(w, r)
			return
		}

		// The root document is a navigation even when a health/readiness client
		// omits Accept. Other non-asset paths require an explicit HTML accept
		// header; protocol and API requests must continue to reach the API.
		isNavigation := r.URL.Path == "/" || r.URL.Path == "/index.html" ||
			strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html")
		if isNavigation {
			indexPath := filepath.Join(serveRoot, "index.html")
			if document, err := os.ReadFile(indexPath); err == nil {
				// Upgrades and rollbacks reuse the same origin. An older
				// document can point at chunks missing from this bundle.
				// File modification time cannot order installed versions.
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(desktopEntry(document)))
				return
			}
		}
		if apiProxy != nil && privateRenderer == nil {
			apiProxy.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"bundled API service is unavailable"}`))
		return
	})
}

// buildAPIProxy creates a reverse proxy to the API service, or nil if no API port is found.
func (s *Supervisor) buildAPIProxy(ui ...manifest.Service) *httputil.ReverseProxy {
	apiPort := s.resolveAPIPort(ui...)
	if apiPort <= 0 {
		return nil
	}
	target, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", apiPort))
	proxy := httputil.NewSingleHostReverseProxy(target)
	if len(ui) == 1 && ui[0].ID == "ui" && s.opts.Manifest.App.Scenario == "web-console" {
		// Web Console binds operator requests to its allocated UI authority.
		// Replace any client-supplied authority only on the local renderer hop.
		direct := proxy.Director
		proxy.Director = func(r *http.Request) {
			direct(r)
			r.Header.Del("X-Forwarded-Host")
			if peer, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && net.ParseIP(peer).IsLoopback() {
				r.Header.Set("X-Forwarded-Host", r.Host)
			}
		}
	}
	return proxy
}

// resolveAPIPort binds each UI to its own declared API. Embedded peer APIs
// must not capture the root UI's requests through naming or map iteration order.
func (s *Supervisor) resolveAPIPort(ui ...manifest.Service) int {
	if s.opts.Manifest == nil {
		return 0
	}
	prefix := ""
	if len(ui) > 0 {
		if scenario, _, ok := strings.Cut(ui[0].ID, "--"); ok {
			prefix = scenario + "--"
		}
	}
	allocations := s.portAllocator.Map()
	selected := 0
	for _, service := range s.opts.Manifest.Services {
		if service.Type != "api-binary" || service.Ports == nil {
			continue
		}
		if prefix == "" && strings.Contains(service.ID, "--") {
			continue
		}
		if prefix != "" && !strings.HasPrefix(service.ID, prefix) {
			continue
		}
		for _, port := range service.Ports.Requested {
			if value := allocations[service.ID][port.Name]; value > 0 {
				if selected != 0 {
					return 0
				} // An ambiguous declaration cannot choose an API.
				selected = value
				break
			}
		}
	}
	return selected
}

// resolveUIDistRoot determines the directory to serve static files from for a ui-bundle service.
// It uses the following priority:
//  1. Explicit dist_root field in the service config
//  2. Automatic detection by finding index.html in the assets list
//  3. Error if neither works
//
// This approach ensures the serve root is always correct regardless of how assets are organized
// (e.g., assets in a subdirectory like "ui/dist/assets/").
func (s *Supervisor) resolveUIDistRoot(svc manifest.Service) (string, error) {
	// Priority 1: Explicit dist_root takes precedence
	if svc.DistRoot != "" {
		return manifest.ResolvePath(s.serviceBundleRoot(svc), svc.DistRoot), nil
	}

	// Priority 2: Find index.html in assets - its parent directory is the dist root
	for _, asset := range svc.Assets {
		if filepath.Base(asset.Path) == "index.html" {
			distRoot := filepath.Dir(asset.Path)
			return manifest.ResolvePath(s.serviceBundleRoot(svc), distRoot), nil
		}
	}

	// Priority 3: Error with clear guidance
	return "", fmt.Errorf(
		"ui-bundle %s: cannot determine dist root. "+
			"Either add 'dist_root' to the service config, or ensure index.html is in the assets list. "+
			"Assets found: %d",
		svc.ID, len(svc.Assets),
	)
}

// stopServices stops all services in reverse dependency order.
func (s *Supervisor) stopServices(ctx context.Context) {
	s.componentMu.Lock()
	defer s.componentMu.Unlock()
	order, err := deps.TopoSort(s.effectiveServices())
	if err != nil {
		return
	}

	// Stop in reverse dependency order.
	for i := len(order) - 1; i >= 0; i-- {
		id := order[i]
		proc := s.getProc(id)
		if proc == nil {
			continue
		}

		proc.stopping = true
		if proc.proc != nil {
			s.gracefulStop(ctx, proc)
		}
		if proc.cancel != nil {
			proc.cancel()
		}
	}
}

// gracefulStop attempts graceful shutdown, then forceful kill.
func (s *Supervisor) gracefulStop(ctx context.Context, proc *serviceProcess) {
	_ = infra.StopProcess(proc.proc)

	waitCh := make(chan error, 1)
	go func() { waitCh <- proc.proc.Wait() }()

	select {
	case <-ctx.Done():
		_ = proc.proc.Kill()
	case <-waitCh:
		// Process exited normally.
	case <-s.clock.After(3 * time.Second):
		_ = proc.proc.Kill()
	}
}

// prepareServiceDirs creates required directories for a service.
func (s *Supervisor) prepareServiceDirs(svc manifest.Service) error {
	for _, dir := range svc.DataDirs {
		path := manifest.ResolvePath(s.serviceDataRoot(svc), dir)
		if err := s.fs.MkdirAll(path, 0o755); err != nil {
			return fmt.Errorf("create data dir for %s: %w", svc.ID, err)
		}
	}
	logPath := serviceLogPath(s.appData, svc)
	if err := s.fs.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return fmt.Errorf("prepare log dir: %w", err)
	}
	// Touch the log file to ensure it exists. Every declared service gets a
	// conventional log even when log_dir is omitted from the manifest.
	f, err := s.fs.OpenFile(logPath, fileCreateAppend, 0o644)
	if err != nil {
		return fmt.Errorf("prepare log file: %w", err)
	}
	_ = f.Close()
	return nil
}

// fileCreateAppend is the flag combination for os.O_CREATE|os.O_WRONLY|os.O_APPEND
var fileCreateAppend = os.O_CREATE | os.O_WRONLY | os.O_APPEND

// logWriter creates a log file writer for a service.
func (s *Supervisor) logWriter(svc manifest.Service) (File, string, error) {
	logPath := serviceLogPath(s.appData, svc)
	if err := s.fs.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, "", fmt.Errorf("prepare log dir: %w", err)
	}
	f, err := s.fs.OpenFile(logPath, fileCreateAppend, 0o644)
	if err != nil {
		return nil, "", fmt.Errorf("open log file: %w", err)
	}
	return f, logPath, nil
}

func serviceLogPath(appData string, svc manifest.Service) string {
	if svc.LogDir != "" {
		return manifest.ResolvePath(appData, svc.LogDir)
	}
	return filepath.Join(appData, "resources", svc.ID, "logs", "service.log")
}

// LogWriter implements migrations.LogProvider.
func (s *Supervisor) LogWriter(svc manifest.Service) (File, string, error) {
	return s.logWriter(svc)
}

// startServicesAsync initiates service startup in a goroutine.
// Only starts services if not already started and required secrets are available.
func (s *Supervisor) startServicesAsync() {
	s.mu.Lock()
	if s.servicesStarted {
		s.mu.Unlock()
		return
	}
	s.servicesStarted = true
	ctx := s.runtimeCtx
	s.mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		// Every service that needed a secret materialized on disk has been
		// launched by the time this returns, success or failure, so the files
		// have no purpose left. They are removed on the failure path too: a
		// half-started bundle is exactly when a stray credential would sit
		// around unnoticed.
		defer func() {
			if err := s.discardMaterializedSecrets(); err != nil {
				_ = s.recordTelemetry("secret_cleanup_failed", map[string]interface{}{"error": err.Error()})
			}
		}()
		if err := s.launchServices(ctx); err != nil {
			_ = s.recordTelemetry("runtime_error", map[string]interface{}{"error": err.Error()})
		}
	}()
}

// startBundledResources launches only the app-private server artifacts that
// were selected and verified by the immutable resource deployment plan. These
// processes are intentionally separate from manifest services: they have no
// user-facing launcher entry and cannot be replaced by host discovery.
func (s *Supervisor) startBundledResources(ctx context.Context) error {
	if s.resourcePlan == nil || s.opts.DryRun {
		return nil
	}
	supervisor := resourceplan.NewServiceSupervisor(s.opts.BundlePath, s.appData, s.opts.SharedResourceResolver)
	// Retain ownership before Start: a later plan item may fail after an earlier
	// private service has already been launched.
	s.resourceServer = supervisor
	if err := supervisor.Start(ctx, s.resourcePlan); err != nil {
		return fmt.Errorf("start bundled managed resources: %w", err)
	}
	for resource, status := range supervisor.Statuses() {
		_ = s.recordTelemetry("managed_resource_start", map[string]interface{}{
			"resource": resource,
			"pid":      status.PID,
			"log_path": status.LogPath,
		})
	}
	return nil
}
