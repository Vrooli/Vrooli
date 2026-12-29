package bundleruntime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/api"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	resourceplan "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/resources"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/secrets"
)

// =============================================================================
// Service Status
// =============================================================================

// setStatus updates the status for a service.
func (s *Supervisor) setStatus(id string, status ServiceStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setStatusLocked(id, status)
}

// setProcessStatus binds asynchronous observations to one launch. A readiness
// probe completing after process exit must never revive that process, and an
// exit from a replaced process must not mask its successor's readiness.
func (s *Supervisor) setProcessStatus(id string, proc *serviceProcess, status ServiceStatus) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.procs[id] != proc || s.serviceStatus[id].StartupFailure != 0 {
		return false
	}
	s.setStatusLocked(id, status)
	return true
}

func (s *Supervisor) setStatusLocked(id string, status ServiceStatus) {
	now := s.clock.Now()
	if prev, ok := s.serviceStatus[id]; ok {
		if status.StartedAt.IsZero() {
			status.StartedAt = prev.StartedAt
		}
		if status.ReadyAt.IsZero() {
			status.ReadyAt = prev.ReadyAt
		}
	}
	if status.StartedAt.IsZero() {
		if proc, ok := s.procs[id]; ok && !proc.started.IsZero() {
			status.StartedAt = proc.started
		}
	}
	if status.Ready && status.ReadyAt.IsZero() {
		status.ReadyAt = now
	}
	status.UpdatedAt = now
	s.serviceStatus[id] = status
	if s.statusChanges != nil {
		select {
		case s.statusChanges <- struct{}{}:
		default:
		}
	}
}

// StatusChanges notifies control API waiters when a service status changes.
// The buffered channel coalesces bursts; clients always re-read the full status map.
func (s *Supervisor) StatusChanges() <-chan struct{} { return s.statusChanges }

// getStatus retrieves the status for a service.
func (s *Supervisor) getStatus(id string) (ServiceStatus, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st, ok := s.serviceStatus[id]
	return st, ok
}

// setProc stores a service process reference.
func (s *Supervisor) setProc(id string, proc *serviceProcess) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.procs[id] = proc
}

// getProc retrieves a service process reference.
func (s *Supervisor) getProc(id string) *serviceProcess {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.procs[id]
}

// =============================================================================
// Auth Token
// =============================================================================

// loadOrCreateToken loads an existing auth token or creates a new one.
func (s *Supervisor) loadOrCreateToken(path string) (string, error) {
	// A catalog-enabled supervisor can start personal applications. Its
	// bearer must be protected by native account permissions on Windows
	// as well as Unix. Existing, shared credentials must never be reused.
	write := s.fs.WriteFile
	if s.appCatalog != nil {
		access := config.PrivatePathPolicy{}
		if err := config.EnsurePrivateDirectory(filepath.Dir(path), access); err != nil {
			return "", err
		}
		info, err := os.Lstat(path)
		if err == nil {
			if !info.Mode().IsRegular() {
				return "", errors.New("invalid control token file")
			}
			if err := config.VerifyPrivatePath(path, info, access); err != nil {
				return "", err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		write = func(name string, data []byte, mode os.FileMode) error {
			return config.WritePrivateFileDurable(name, data, mode, access)
		}
	} else if err := s.fs.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}

	if data, err := s.fs.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) > 0 {
		return strings.TrimSpace(string(data)), nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	if err := write(path, []byte(token), 0o600); err != nil {
		return "", err
	}
	return token, nil
}

// =============================================================================
// Public Accessors
// =============================================================================

// AppDataDir returns the resolved app data directory.
func (s *Supervisor) AppDataDir() string {
	return s.appData
}

// ResourceUpgradeOffers evaluates deferred hardware candidates without
// changing the staged fallback. An upgrade is only acted on after the client
// records an explicit outcome through the control API.
func (s *Supervisor) ResourceUpgradeOffers() ([]resourceplan.UpgradeOffer, error) {
	outcomes, err := resourceplan.LoadUpgradeOutcomes(s.appData)
	if err != nil {
		return nil, err
	}
	facts := s.resourceUpgradeFacts()
	return resourceplan.ResolveDeferredOffers(s.resourcePlan, facts, outcomes), nil
}

func (s *Supervisor) resourceUpgradeFacts() binaryfetch.Facts {
	facts := binaryfetch.Facts{}
	status := s.GPUStatus()
	if status.Available {
		for key, value := range status.Facts {
			facts[key] = value
		}
	}
	if status.Available {
		backend := strings.ToLower(status.Method)
		switch {
		case strings.Contains(backend, "nvidia"):
			facts["accel.backends"] = "cuda"
		case strings.Contains(backend, "system_profiler"), strings.Contains(backend, "darwin"):
			facts["accel.backends"] = "metal"
		default:
			facts["accel.backends"] = backend
		}
		facts["accel.backend"] = facts["accel.backends"]
	}
	if !status.Available {
		facts["accel.backends"] = "cpu"
		facts["accel.backend"] = "cpu"
	}
	facts["os"], facts["arch"] = runtime.GOOS, runtime.GOARCH
	return facts
}

func (s *Supervisor) ApplyResourceUpgrade(ctx context.Context, resource string) error {
	return resourceplan.ApplyDeferredUpgrade(ctx, s.opts.BundlePath, s.resourcePlan, resource, s.resourceUpgradeFacts())
}

func (s *Supervisor) RecordResourceUpgrade(outcome resourceplan.UpgradeOutcome) error {
	return resourceplan.RecordUpgradeOutcome(s.appData, outcome)
}

// TelemetryPath returns the telemetry file path.
func (s *Supervisor) TelemetryPath() string {
	return s.telemetryPath
}

// TelemetryUploadURL returns the telemetry upload URL.
func (s *Supervisor) TelemetryUploadURL() string {
	return s.opts.Manifest.Telemetry.UploadTo
}

// Manifest returns the bundle manifest.
func (s *Supervisor) Manifest() *manifest.Manifest {
	s.componentMu.Lock()
	defer s.componentMu.Unlock()
	snapshot := *s.opts.Manifest
	snapshot.Services = s.effectiveServices()
	return &snapshot
}

// AuthenticationStatus returns non-secret mode and provider state for the
// authenticated runtime status endpoint. The supervisor bearer token is not
// included and is never represented as a human identity.
func (s *Supervisor) AuthenticationStatus() map[string]interface{} {
	if s.authModes == nil {
		return nil
	}
	return s.authModes.status()
}

// AuthenticationModeOptions returns safe mode metadata for the protected
// operator settings surface.
func (s *Supervisor) AuthenticationModeOptions() []map[string]interface{} {
	if s.authModes == nil {
		return nil
	}
	return s.authModes.options()
}

// SelectAuthenticationMode records an explicit, protected mode transition.
// It does not copy or mutate provider credentials.
func (s *Supervisor) SelectAuthenticationMode(ctx context.Context, mode string) (map[string]interface{}, error) {
	if s.authModes == nil {
		return nil, errors.New("authentication mode management is unavailable")
	}
	status, err := s.authModes.selectMode(ctx, mode)
	if err == nil {
		_ = s.recordTelemetry("authentication_mode_changed", map[string]interface{}{"mode": status["mode"]})
	}
	return status, err
}

// RollbackAuthenticationMode restores the prior declared mode after checking
// its provider prerequisites. Data and credentials are not deleted by this
// operation.
func (s *Supervisor) RollbackAuthenticationMode(ctx context.Context) (map[string]interface{}, error) {
	if s.authModes == nil {
		return nil, errors.New("authentication mode management is unavailable")
	}
	status, err := s.authModes.rollback(ctx)
	if err == nil {
		_ = s.recordTelemetry("authentication_mode_rolled_back", map[string]interface{}{"mode": status["mode"]})
	}
	return status, err
}

// FileSystem returns the file system abstraction.
func (s *Supervisor) FileSystem() infra.FileSystem {
	return s.fs
}

// SecretStore returns the secret store for API interactions.
func (s *Supervisor) SecretStore() api.SecretStore {
	return s.secretStore
}

// StartServicesIfReady triggers service startup if secrets are ready.
func (s *Supervisor) StartServicesIfReady() {
	if !s.servicesStarted {
		s.startServicesAsync()
	}
}

// RecordTelemetry records a telemetry event (public interface for api package).
func (s *Supervisor) RecordTelemetry(event string, details map[string]interface{}) error {
	return s.recordTelemetry(event, details)
}

// AuthToken returns the current auth token for the control API.
func (s *Supervisor) AuthToken() string {
	return s.authToken
}

// IsStarted returns whether the supervisor has been started.
func (s *Supervisor) IsStarted() bool {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.started
}

// Done closes after Shutdown returns, so command hosts cannot exit while
// service, resource and control API cleanup is still in progress.
func (s *Supervisor) Done() <-chan struct{} {
	return s.shutdownDone
}

// AllServicesReady returns true if all services are ready.
func (s *Supervisor) AllServicesReady() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	hasReadyCandidate := false
	for _, st := range s.serviceStatus {
		if st.Skipped {
			continue
		}
		hasReadyCandidate = true
		if !st.Ready {
			return false
		}
	}
	return hasReadyCandidate
}

// ServiceStatuses returns a copy of all service statuses.
func (s *Supervisor) ServiceStatuses() map[string]ServiceStatus {
	s.mu.RLock()
	out := make(map[string]ServiceStatus)
	for id, st := range s.serviceStatus {
		out[id] = st
	}
	resourceServer := s.resourceServer
	s.mu.RUnlock()
	if resourceServer != nil {
		for resource, status := range resourceServer.Statuses() {
			out["resource:"+resource] = ServiceStatus{Ready: status.Running, Skipped: status.Observation.Readiness == "deferred", Message: status.Message}
		}
	}
	return out
}

// ProviderObservations exposes only credential-free resource selection facts
// for journey evidence. Endpoints, leases, tokens, and service environments
// remain behind their owning runtime boundaries.
func (s *Supervisor) ProviderObservations() map[string]resourceplan.ProviderObservation {
	s.mu.RLock()
	resourceServer := s.resourceServer
	s.mu.RUnlock()
	if resourceServer == nil {
		return map[string]resourceplan.ProviderObservation{}
	}
	observations := make(map[string]resourceplan.ProviderObservation)
	for resource, status := range resourceServer.Statuses() {
		observations[resource] = status.Observation
	}
	return observations
}

// ResourceLogPath returns a managed resource log only when the resource was
// selected by this bundle's verified deployment plan. It deliberately does not
// accept an arbitrary filesystem path from the control API.
func (s *Supervisor) ResourceLogPath(resource string) (string, bool) {
	s.mu.RLock()
	resourceServer := s.resourceServer
	s.mu.RUnlock()
	if resourceServer == nil {
		return "", false
	}
	status, ok := resourceServer.Statuses()[resource]
	return status.LogPath, ok && status.LogPath != ""
}

// recordTelemetry writes a telemetry event if the recorder is initialized.
func (s *Supervisor) recordTelemetry(event string, details map[string]interface{}) error {
	if s.telemetry == nil {
		return nil
	}
	return s.telemetry.Record(event, details)
}

// =============================================================================
// Secret Management
// =============================================================================

// applySecrets injects secrets into the environment for a service.
//
// The injector is held on the supervisor rather than built per call. A
// file-target secret is materialized on ephemeral storage, and the injector is
// what remembers where — a fresh injector per service would drop that record
// immediately, leaving the files with nothing able to remove them.
func (s *Supervisor) applySecrets(env map[string]string, svc manifest.Service) error {
	s.secretInjectorOnce.Do(func() {
		s.secretInjector = secrets.NewInjector(s.secretStore, s.fs, s.appData)
	})
	return s.secretInjector.Apply(env, svc)
}

// discardMaterializedSecrets removes any file a secret was materialized into.
// Callers invoke it once the services that needed those files have started: a
// credential still on disk past that point is exposure with no purpose left.
func (s *Supervisor) discardMaterializedSecrets() error {
	if s.secretInjector == nil {
		return nil
	}
	return s.secretInjector.RemoveMaterializedSecrets()
}

// UpdateSecrets merges new secrets and persists them.
// Triggers service startup if all required secrets are now available.
func (s *Supervisor) UpdateSecrets(newSecrets map[string]string) error {
	merged := s.secretStore.Merge(newSecrets)

	missing := s.secretStore.MissingRequiredFrom(merged)
	if len(missing) > 0 {
		_ = s.recordTelemetry("secrets_missing", map[string]interface{}{"missing": missing})
		return fmt.Errorf("missing required secrets: %s", strings.Join(missing, ", "))
	}

	if err := s.secretStore.Persist(merged); err != nil {
		return err
	}

	s.secretStore.Set(merged)

	_ = s.recordTelemetry("secrets_updated", map[string]interface{}{"count": len(merged)})

	// Trigger service startup if not already started.
	if !s.servicesStarted {
		s.startServicesAsync()
	}
	return nil
}

// =============================================================================
// Template Expansion (delegates to env package)
// =============================================================================

// renderEnvMap builds the environment variable map for a service.
func (s *Supervisor) renderEnvMap(svc manifest.Service, bin manifest.Binary) (map[string]string, error) {
	return s.serviceRenderer(svc).RenderEnvMap(svc, bin)
}

// renderArgs expands template variables in command arguments.
func (s *Supervisor) renderArgs(args []string) ([]string, error) {
	return s.envRenderer.RenderArgs(args)
}

// renderValue expands template variables in a string.
func (s *Supervisor) renderValue(input string) (string, error) {
	return s.envRenderer.RenderValue(input)
}

// GPUStatus returns the current GPU detection status.
func (s *Supervisor) GPUStatus() GPUStatus {
	return s.gpuStatus
}

// PortMap returns allocated ports for all services.
func (s *Supervisor) PortMap() map[string]map[string]int {
	return s.portAllocator.Map()
}

func (s *Supervisor) recordIsolationObservation(serviceID string, env map[string]string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	observation := api.IsolationObservation{ServiceID: serviceID, StateRoot: env["APP_DATA_DIR"], DatabasePath: env["VROOLI_STORAGE_ROOT"], Source: "bundled_runtime"}
	if observation.StateRoot != "" {
		observation.SocketPath = filepath.Join(observation.StateRoot, "runtime", "control.sock")
		observation.ResolvedPaths = []string{observation.StateRoot, observation.SocketPath, observation.DatabasePath}
		sessionRoot := filepath.Join(observation.StateRoot, "web-console-sessions")
		if entries, err := os.ReadDir(sessionRoot); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					observation.AdoptedSessionCount++
				}
				observation.ResolvedPaths = append(observation.ResolvedPaths, filepath.Join(sessionRoot, entry.Name()))
			}
		}
	}
	for i := range s.isolation {
		if s.isolation[i].ServiceID == serviceID {
			s.isolation[i] = observation
			return
		}
	}
	s.isolation = append(s.isolation, observation)
}

func (s *Supervisor) IsolationObservations() []api.IsolationObservation {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return append([]api.IsolationObservation(nil), s.isolation...)
}

// RuntimeInfo returns metadata about the running supervisor instance.
func (s *Supervisor) RuntimeInfo() api.RuntimeInfo {
	s.stateMu.RLock()
	startedAt := s.startedAt
	s.stateMu.RUnlock()
	return api.RuntimeInfo{
		InstanceID:   s.instanceID,
		StartedAt:    startedAt,
		AppDataDir:   s.appData,
		BundleRoot:   s.opts.BundlePath,
		DryRun:       s.opts.DryRun,
		ManifestHash: s.manifestHash,
	}
}

// =============================================================================
// Utility Functions
// =============================================================================

func newInstanceID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	return hex.EncodeToString(buf)
}

func hashManifest(m *manifest.Manifest) string {
	if m == nil {
		return ""
	}
	data, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// PeerHomeDir returns the registry selected by this runtime, including isolated preflight homes.
func (s *Supervisor) PeerHomeDir() (string, error) { return s.resolvePeerHome() }

// ConnectorPort delegates to the private resource supervisor. The runtime
// owns the child lifetime, independently of the short-lived IPC request.
func (s *Supervisor) ConnectorPort(start bool) (int, error) {
	s.mu.RLock()
	owner := s.resourceServer
	s.mu.RUnlock()
	if owner == nil {
		return 0, errors.New("no bundled resource supervisor")
	}
	return owner.ConnectorPort(start)
}
