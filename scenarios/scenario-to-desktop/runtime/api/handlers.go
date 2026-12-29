// Package api provides the HTTP control API for the bundle runtime.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/fileutil"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/gpu"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/health"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	resourceplan "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/resources"
)

// BundleValidationResult contains the results of bundle validation.
type BundleValidationResult struct {
	Valid            bool              `json:"valid"`
	Errors           []BundleError     `json:"errors,omitempty"`
	Warnings         []BundleWarning   `json:"warnings,omitempty"`
	MissingBinaries  []MissingBinary   `json:"missing_binaries,omitempty"`
	MissingAssets    []MissingAsset    `json:"missing_assets,omitempty"`
	InvalidChecksums []InvalidChecksum `json:"invalid_checksums,omitempty"`
}

// BundleError represents a fatal bundle validation error.
type BundleError struct {
	Code    string `json:"code"`
	Service string `json:"service,omitempty"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// BundleWarning represents a non-fatal bundle validation warning.
type BundleWarning struct {
	Code    string `json:"code"`
	Service string `json:"service,omitempty"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// MissingBinary describes a missing service binary.
type MissingBinary struct {
	ServiceID string `json:"service_id"`
	Platform  string `json:"platform"`
	Path      string `json:"path"`
}

// MissingAsset describes a missing service asset.
type MissingAsset struct {
	ServiceID string `json:"service_id"`
	Path      string `json:"path"`
}

// InvalidChecksum describes an asset with an invalid checksum.
type InvalidChecksum struct {
	ServiceID string `json:"service_id"`
	Path      string `json:"path"`
	Expected  string `json:"expected"`
	Actual    string `json:"actual"`
}

// Runtime defines the interface that the API layer uses to interact with the supervisor.
type Runtime interface {
	// Shutdown gracefully stops all services.
	Shutdown(ctx context.Context) error
	// ServiceStatuses returns the current status of all services.
	ServiceStatuses() map[string]health.Status
	// PortMap returns allocated ports for all services.
	PortMap() map[string]map[string]int
	// TelemetryPath returns the telemetry file path.
	TelemetryPath() string
	// TelemetryUploadURL returns the telemetry upload URL.
	TelemetryUploadURL() string
	// Manifest returns the bundle manifest.
	Manifest() *manifest.Manifest
	// AppDataDir returns the application data directory.
	AppDataDir() string
	// FileSystem returns the file system abstraction.
	FileSystem() infra.FileSystem
	// SecretStore returns the secret store for secret management.
	SecretStore() SecretStore
	// StartServicesIfReady triggers service startup if secrets are ready.
	StartServicesIfReady()
	// RecordTelemetry records a telemetry event.
	RecordTelemetry(event string, details map[string]interface{}) error
	// GPUStatus returns GPU detection info.
	GPUStatus() gpu.Status
	// ValidateBundle performs pre-flight bundle validation.
	ValidateBundle() *BundleValidationResult
	// RuntimeInfo returns metadata about the running runtime instance.
	RuntimeInfo() RuntimeInfo
}

// IsolationObservationSource exposes safe, runtime-measured child resolution
// facts without exposing environment values or credentials.
type IsolationObservationSource interface {
	IsolationObservations() []IsolationObservation
}

type IsolationObservation struct {
	ServiceID           string   `json:"service_id"`
	StateRoot           string   `json:"state_root,omitempty"`
	SocketPath          string   `json:"socket_path,omitempty"`
	DatabasePath        string   `json:"database_path,omitempty"`
	AdoptedSessionCount int      `json:"adopted_session_count"`
	Source              string   `json:"source,omitempty"`
	ResolvedPaths       []string `json:"resolved_paths,omitempty"`
}

// ProviderObservationSource is optional so older/test runtimes can keep the
// core control API while the bundled supervisor exposes safe provider facts.
type ProviderObservationSource interface {
	ProviderObservations() map[string]resourceplan.ProviderObservation
}

// AuthenticationStatusSource is optional so status consumers can observe the
// selected mode and safe provider/lease state without exposing credentials.
type AuthenticationStatusSource interface {
	AuthenticationStatus() map[string]interface{}
}

// AuthenticationModeSource exposes the protected operator surface for
// selecting and rolling back a declared authentication mode. Implementations
// must return metadata only; credentials and human tokens never cross this
// interface.
type AuthenticationModeSource interface {
	AuthenticationModeOptions() []map[string]interface{}
	SelectAuthenticationMode(context.Context, string) (map[string]interface{}, error)
	RollbackAuthenticationMode(context.Context) (map[string]interface{}, error)
}

type ResourceUpgradeSource interface {
	ResourceUpgradeOffers() ([]resourceplan.UpgradeOffer, error)
	ApplyResourceUpgrade(context.Context, string) error
	RecordResourceUpgrade(outcome resourceplan.UpgradeOutcome) error
}

// SecretStore defines the interface for secret management used by the API.
type SecretStore interface {
	Get() map[string]string
	Set(secrets map[string]string)
	Merge(newSecrets map[string]string) map[string]string
	MissingRequiredFrom(secrets map[string]string) []string
	Persist(secrets map[string]string) error
	// Validate checks secrets against manifest requirements (required, format).
	// Returns nil if all validations pass, or an error with details.
	Validate(secrets map[string]string) error
	// GenerateMissing generates values for per_install_generated secrets that don't exist.
	GenerateMissing(existingSecrets map[string]string) (map[string]string, error)
}

// Server handles HTTP requests for the control API.
type Server struct {
	runtime   Runtime
	authToken string
}

// NewServer creates a new API server.
func NewServer(rt Runtime, authToken string) *Server {
	return &Server{
		runtime:   rt,
		authToken: authToken,
	}
}

// RegisterHandlers sets up the control API HTTP routes.
func (s *Server) RegisterHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/readyz", s.handleReady)
	mux.HandleFunc("/readyz/wait", s.handleReadyWait)
	mux.HandleFunc("/ports", s.handlePorts)
	mux.HandleFunc("/scenario-port", s.handleScenarioPort)
	mux.HandleFunc("/managed-connector", s.handleConnector)
	mux.HandleFunc("/apps/{action}", s.handleInstalledApp)
	mux.HandleFunc("/features", s.handleFeature)
	mux.HandleFunc("/logs/tail", s.handleLogs)
	mux.HandleFunc("/shutdown", s.handleShutdown)
	mux.HandleFunc("/secrets", s.handleSecrets)
	mux.HandleFunc("/credentials/status", s.handleCredentialStatus)
	mux.HandleFunc("/credentials/resolve", s.handleCredentialResolve)
	mux.HandleFunc("/credentials/provision", s.handleCredentialProvision)
	mux.HandleFunc("/credentials/delete", s.handleCredentialDelete)
	mux.HandleFunc("/credentials/list", s.handleCredentialList)
	mux.HandleFunc("/credentials/doctor", s.handleCredentialDoctor)
	mux.HandleFunc("/credentials/recovery/export", s.handleCredentialRecoveryExport)
	mux.HandleFunc("/credentials/recovery/restore", s.handleCredentialRecoveryRestore)
	mux.HandleFunc("/telemetry", s.handleTelemetry)
	mux.HandleFunc("/validate", s.handleValidate)
	mux.HandleFunc("/status", s.handleStatus)
	mux.HandleFunc("/authentication/modes", s.handleAuthenticationModes)
	mux.HandleFunc("/authentication/mode", s.handleAuthenticationMode)
	mux.HandleFunc("/authentication/rollback", s.handleAuthenticationRollback)
	mux.HandleFunc("/provider-observations", s.handleProviderObservations)
	mux.HandleFunc("/resource-upgrades", s.handleResourceUpgrades)
	mux.HandleFunc("/components", s.handleComponents)
}

// AuthMiddleware returns middleware that enforces bearer token authentication.
// The /healthz endpoint is exempted to allow Electron to poll before auth.
func (s *Server) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Health endpoint is unauthenticated for Electron startup checks.
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}

		authHeader := r.Header.Get("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			http.Error(w, "missing auth", http.StatusUnauthorized)
			return
		}

		token := strings.TrimPrefix(authHeader, "Bearer ")
		if token != s.authToken {
			http.Error(w, "invalid auth", http.StatusUnauthorized)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// handleHealth returns basic runtime health status.
// This endpoint is unauthenticated to allow Electron to gate on it.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	statuses := s.runtime.ServiceStatuses()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":   "ok",
		"services": len(statuses),
		"runtime":  runtime.Version(),
	})
}

// RuntimeInfo captures metadata about the running supervisor instance.
type RuntimeInfo struct {
	InstanceID   string    `json:"instance_id,omitempty"`
	StartedAt    time.Time `json:"started_at,omitempty"`
	AppDataDir   string    `json:"app_data_dir,omitempty"`
	BundleRoot   string    `json:"bundle_root,omitempty"`
	DryRun       bool      `json:"dry_run"`
	ManifestHash string    `json:"manifest_hash,omitempty"`
}

// handleStatus returns runtime metadata for debugging and fingerprinting.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	info := s.runtime.RuntimeInfo()
	manifest := s.runtime.Manifest()
	authenticationStatus := authenticationStatus(s.runtime, manifest)
	startedAt := ""
	if !info.StartedAt.IsZero() {
		startedAt = info.StartedAt.Format(time.RFC3339)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"instance_id":   info.InstanceID,
		"started_at":    startedAt,
		"app_data_dir":  info.AppDataDir,
		"bundle_root":   info.BundleRoot,
		"dry_run":       info.DryRun,
		"manifest_hash": info.ManifestHash,
		"isolation_observations": func() interface{} {
			if source, ok := s.runtime.(IsolationObservationSource); ok {
				return source.IsolationObservations()
			}
			return []IsolationObservation{}
		}(),
		"authentication": func() interface{} {
			if manifest == nil {
				return nil
			}
			return manifest.Authentication
		}(),
		"authentication_status": authenticationStatus,
		"manifest_schema": func() string {
			if manifest == nil {
				return ""
			}
			return manifest.SchemaVersion
		}(),
		"target": func() string {
			if manifest == nil {
				return ""
			}
			return manifest.Target
		}(),
		"app_name": func() string {
			if manifest == nil {
				return ""
			}
			return manifest.App.Name
		}(),
		"app_version": func() string {
			if manifest == nil {
				return ""
			}
			return manifest.App.Version
		}(),
		"ipc_host": func() string {
			if manifest == nil {
				return ""
			}
			return manifest.IPC.Host
		}(),
		"ipc_port": func() int {
			if manifest == nil {
				return 0
			}
			return manifest.IPC.Port
		}(),
		"runtime_version": runtime.Version(),
		"build_version":   runtimeBuildVersion(),
	})
}

func authenticationStatus(rt Runtime, m *manifest.Manifest) map[string]interface{} {
	if source, ok := rt.(AuthenticationStatusSource); ok {
		return source.AuthenticationStatus()
	}
	if m == nil || m.Authentication == nil {
		return nil
	}
	profile := m.Authentication
	return map[string]interface{}{
		"mode":                   profile.Mode,
		"provider":               profile.Provider,
		"resource":               profile.Resource,
		"audience":               profile.Audience,
		"human_sign_in":          profile.HumanSignIn,
		"offline":                profile.Offline,
		"lease_path":             profile.LeasePath,
		"recovery_url":           profile.RecoveryURL,
		"state":                  "declared",
		"requires_authenticator": profile.RequiresAuthenticator,
	}
}

func (s *Server) authenticationModes() (AuthenticationModeSource, bool) {
	source, ok := s.runtime.(AuthenticationModeSource)
	return source, ok
}

func (s *Server) handleAuthenticationModes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	source, ok := s.authenticationModes()
	if !ok {
		http.Error(w, "authentication mode management unavailable", http.StatusNotImplemented)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"modes": source.AuthenticationModeOptions()})
}

func (s *Server) handleAuthenticationMode(w http.ResponseWriter, r *http.Request) {
	source, ok := s.authenticationModes()
	if !ok {
		http.Error(w, "authentication mode management unavailable", http.StatusNotImplemented)
		return
	}
	switch r.Method {
	case http.MethodGet:
		if status, ok := s.runtime.(AuthenticationStatusSource); ok {
			writeJSON(w, http.StatusOK, status.AuthenticationStatus())
			return
		}
		http.Error(w, "authentication status unavailable", http.StatusNotImplemented)
	case http.MethodPost:
		var request struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || strings.TrimSpace(request.Mode) == "" {
			http.Error(w, "authentication mode is required", http.StatusBadRequest)
			return
		}
		result, err := source.SelectAuthenticationMode(r.Context(), strings.TrimSpace(request.Mode))
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, result)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleAuthenticationRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	source, ok := s.authenticationModes()
	if !ok {
		http.Error(w, "authentication mode management unavailable", http.StatusNotImplemented)
		return
	}
	result, err := source.RollbackAuthenticationMode(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleProviderObservations(w http.ResponseWriter, r *http.Request) {
	source, ok := s.runtime.(ProviderObservationSource)
	if !ok {
		http.Error(w, "provider observations unavailable", http.StatusNotImplemented)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"observations": source.ProviderObservations()})
}

func (s *Server) handleResourceUpgrades(w http.ResponseWriter, r *http.Request) {
	source, ok := s.runtime.(ResourceUpgradeSource)
	if !ok {
		http.Error(w, "resource upgrades unavailable", http.StatusNotImplemented)
		return
	}
	if r.Method == http.MethodGet {
		offers, err := source.ResourceUpgradeOffers()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"offers": offers})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var outcome resourceplan.UpgradeOutcome
	if err := json.NewDecoder(r.Body).Decode(&outcome); err != nil {
		http.Error(w, "invalid upgrade outcome", http.StatusBadRequest)
		return
	}
	if outcome.Decision == "accepted" {
		if err := source.ApplyResourceUpgrade(r.Context(), outcome.Resource); err != nil {
			outcome.Decision = "failed"
			outcome.Reason = err.Error()
			_ = source.RecordResourceUpgrade(outcome)
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	}
	if err := source.RecordResourceUpgrade(outcome); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

func runtimeBuildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info == nil {
		return ""
	}
	if info.Main.Version == "(devel)" {
		return ""
	}
	return info.Main.Version
}

// handleReady returns readiness status for all services.
func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.readinessSnapshot(r.URL.Query().Get("critical_only") == "true"))
}

type readinessChangeSource interface{ StatusChanges() <-chan struct{} }

// handleReadyWait holds one authenticated control request until the service
// status publisher signals a change, avoiding repeated readiness polling.
func (s *Server) handleReadyWait(w http.ResponseWriter, r *http.Request) {
	source, ok := s.runtime.(readinessChangeSource)
	if !ok || source.StatusChanges() == nil {
		http.Error(w, "readiness event stream unavailable", http.StatusNotImplemented)
		return
	}
	timeout := 30 * time.Second
	if raw := strings.TrimSpace(r.URL.Query().Get("timeout_ms")); raw != "" {
		ms, err := strconv.Atoi(raw)
		if err != nil || ms < 1 || ms > 120000 {
			http.Error(w, "timeout_ms must be between 1 and 120000", http.StatusBadRequest)
			return
		}
		timeout = time.Duration(ms) * time.Millisecond
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	criticalOnly := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("critical_only")), "true")
	for {
		snapshot := s.readinessSnapshot(criticalOnly)
		if snapshot["ready"] == true || snapshot["startup_failure"] != nil {
			writeJSON(w, http.StatusOK, snapshot)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-timer.C:
			writeJSON(w, http.StatusOK, s.readinessSnapshot(criticalOnly))
			return
		case <-source.StatusChanges():
		}
	}
}

func (s *Server) readinessSnapshot(criticalOnly bool) map[string]interface{} {
	statuses := s.runtime.ServiceStatuses()
	allReady, hasReadyCandidate := true, false
	startupFailure := 0
	criticalServices := map[string]bool{}
	if manifestValue := s.runtime.Manifest(); manifestValue != nil {
		for _, svc := range manifestValue.Services {
			criticalServices[svc.ID] = svc.Critical == nil || *svc.Critical
		}
	}
	for id, st := range statuses {
		if criticalOnly {
			// Noncritical manifest services may start after the optimized window
			// appears. Unknown statuses (including resources) remain blocking.
			if critical, known := criticalServices[id]; known && !critical {
				continue
			}
		}
		if st.Skipped {
			continue
		}
		hasReadyCandidate = true
		if !st.Ready {
			allReady = false
			startupFailure = max(startupFailure, st.StartupFailure)
		}
	}
	if !hasReadyCandidate {
		allReady = false
	}
	gpuStatus := s.runtime.GPUStatus()
	requirements := map[string]string{}
	for _, svc := range s.runtime.Manifest().Services {
		if req := svc.GPURequirement(); req != "" {
			requirements[svc.ID] = req
		}
	}
	snapshot := map[string]interface{}{"ready": allReady, "details": statuses, "gpu": map[string]interface{}{
		"available": gpuStatus.Available, "method": gpuStatus.Method, "reason": gpuStatus.Reason, "requirements": requirements,
	}}
	if startupFailure != 0 {
		snapshot["startup_failure"] = startupFailure
	}
	return snapshot
}

// handlePorts returns the current port allocation map.
func (s *Server) handlePorts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"services": s.runtime.PortMap(),
	})
}

// handleLogs returns the last N lines from a service's log file.
func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	serviceID := r.URL.Query().Get("serviceId")
	linesParam := r.URL.Query().Get("lines")

	lines := 200
	if linesParam != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(linesParam)); err == nil && v > 0 {
			lines = v
		}
	}

	// Bundled managed resources have no manifest launcher entry. Their logs are
	// still available through the normal authenticated runtime surface using the
	// explicit resource:<name> identifier.
	if resource, ok := strings.CutPrefix(serviceID, "resource:"); ok {
		provider, ok := s.runtime.(interface{ ResourceLogPath(string) (string, bool) })
		if !ok {
			http.Error(w, "managed resource logs are unavailable", http.StatusBadRequest)
			return
		}
		logPath, ok := provider.ResourceLogPath(resource)
		if !ok {
			http.Error(w, "unknown managed resource", http.StatusBadRequest)
			return
		}
		s.writeLogTail(w, s.runtime.FileSystem(), logPath, lines)
		return
	}

	// Find the manifest service.
	m := s.runtime.Manifest()
	var service *manifest.Service
	for i := range m.Services {
		if m.Services[i].ID == serviceID {
			service = &m.Services[i]
			break
		}
	}

	if service == nil {
		http.Error(w, "unknown service", http.StatusBadRequest)
		return
	}

	logPath := ""
	if service.LogDir != "" {
		logPath = manifest.ResolvePath(s.runtime.AppDataDir(), service.LogDir)
	} else {
		// The bundled supervisor creates this conventional path for every
		// declared service, even when the manifest omits log_dir.
		logPath = filepath.Join(s.runtime.AppDataDir(), "resources", service.ID, "logs", "service.log")
	}
	fs := s.runtime.FileSystem()

	info, err := fs.Stat(logPath)
	if err != nil {
		http.Error(w, fmt.Sprintf("log path unavailable: %v", err), http.StatusBadRequest)
		return
	}
	if info.IsDir() {
		http.Error(w, "log_dir points to a directory; expected file path", http.StatusBadRequest)
		return
	}

	s.writeLogTail(w, fs, logPath, lines)
}

func (s *Server) writeLogTail(w http.ResponseWriter, fs infra.FileSystem, logPath string, lines int) {
	content, err := fileutil.TailFile(fs, logPath, lines)
	if err != nil {
		http.Error(w, fmt.Sprintf("tail logs: %v", err), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write(content)
}

// handleShutdown initiates graceful shutdown.
func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	go func() {
		time.Sleep(100 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.runtime.Shutdown(ctx)
	}()
	writeJSON(w, http.StatusOK, map[string]string{"status": "stopping"})
}

// handleSecrets handles GET and POST for secret management.
func (s *Server) handleSecrets(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.handleSecretsGet(w)
	case http.MethodPost:
		s.handleSecretsPost(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// secretView is the response format for GET /secrets.
type secretView struct {
	ID          string            `json:"id"`
	Class       string            `json:"class"`
	Required    bool              `json:"required"`
	HasValue    bool              `json:"has_value"`
	Description string            `json:"description,omitempty"`
	Format      string            `json:"format,omitempty"`
	Prompt      map[string]string `json:"prompt,omitempty"`
}

// handleSecretsGet returns the list of secrets and their current state.
func (s *Server) handleSecretsGet(w http.ResponseWriter) {
	var secrets []secretView
	current := s.runtime.SecretStore().Get()
	m := s.runtime.Manifest()

	for _, sec := range m.Secrets {
		required := true
		if sec.Required != nil {
			required = *sec.Required
		}
		val := strings.TrimSpace(current[sec.ID])
		secrets = append(secrets, secretView{
			ID:          sec.ID,
			Class:       sec.Class,
			Required:    required,
			HasValue:    val != "",
			Description: sec.Description,
			Format:      sec.Format,
			Prompt:      sec.Prompt,
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"secrets": secrets,
	})
}

// handleSecretsPost receives and stores new secret values.
func (s *Server) handleSecretsPost(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	var payload struct {
		Secrets map[string]string `json:"secrets"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if payload.Secrets == nil {
		payload.Secrets = map[string]string{}
	}

	store := s.runtime.SecretStore()

	// Merge with existing secrets.
	merged := store.Merge(payload.Secrets)

	// Auto-generate per_install_generated secrets that are missing.
	generated, err := store.GenerateMissing(merged)
	if err != nil {
		_ = s.runtime.RecordTelemetry("secrets_generation_failed", map[string]interface{}{"error": err.Error()})
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"error": fmt.Sprintf("failed to generate secrets: %v", err),
		})
		return
	}
	if len(generated) > 0 {
		for k, v := range generated {
			merged[k] = v
		}
		_ = s.runtime.RecordTelemetry("secrets_generated", map[string]interface{}{
			"count": len(generated),
			"ids":   keys(generated),
		})
	}

	// Validate all secrets (required + format).
	if validationErr := store.Validate(merged); validationErr != nil {
		_ = s.runtime.RecordTelemetry("secrets_validation_failed", map[string]interface{}{"errors": validationErr.Error()})
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{
			"error":             "secret validation failed",
			"validation_errors": validationErr.Error(),
		})
		return
	}

	// Persist secrets.
	if err := store.Persist(merged); err != nil {
		http.Error(w, "persist secrets", http.StatusInternalServerError)
		return
	}

	store.Set(merged)

	_ = s.runtime.RecordTelemetry("secrets_updated", map[string]interface{}{"count": len(merged)})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})

	// Start services if this was the first time secrets were provided.
	s.runtime.StartServicesIfReady()
}

// keys returns the keys of a map as a slice.
func keys(m map[string]string) []string {
	result := make([]string, 0, len(m))
	for k := range m {
		result = append(result, k)
	}
	return result
}

// handleTelemetry returns telemetry file path and upload URL.
func (s *Server) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"path":       s.runtime.TelemetryPath(),
		"upload_url": s.runtime.TelemetryUploadURL(),
	})
}

// handleValidate performs pre-flight bundle validation and returns results.
// This endpoint verifies all binaries and assets exist before service startup.
func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	result := s.runtime.ValidateBundle()

	// Record validation telemetry.
	details := map[string]interface{}{
		"valid":             result.Valid,
		"error_count":       len(result.Errors),
		"warning_count":     len(result.Warnings),
		"missing_binaries":  len(result.MissingBinaries),
		"missing_assets":    len(result.MissingAssets),
		"invalid_checksums": len(result.InvalidChecksums),
	}
	_ = s.runtime.RecordTelemetry("bundle_validation", details)

	status := http.StatusOK
	if !result.Valid {
		status = http.StatusUnprocessableEntity
	}

	writeJSON(w, status, result)
}

// writeJSON sends a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
