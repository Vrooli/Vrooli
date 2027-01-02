// Package handlers provides HTTP request handlers for the sandbox API.
//
// This package is organized by domain area:
//   - handlers.go: Core types, interfaces, and response helpers
//   - admin.go: Health, driver info, and stats endpoints
//   - sandbox.go: Sandbox CRUD operations
//   - diff.go: Diff generation, approval, and rejection
//   - process.go: Process execution and management
//   - gc.go: Garbage collection operations
//   - audit.go: Audit log retrieval
//   - metrics.go: Prometheus metrics export
//   - rebase.go: Conflict detection and rebase workflow
package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	commonconnect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	"workspace-sandbox/internal/config"
	"workspace-sandbox/internal/driver"
	"workspace-sandbox/internal/fsmount"
	"workspace-sandbox/internal/metrics"
	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/runtime"
	"workspace-sandbox/internal/sandbox"
	"workspace-sandbox/internal/types"

	"github.com/vrooli/api-core/schedule"
)

// StatsGetter is an interface for retrieving sandbox statistics.
type StatsGetter interface {
	GetStats(ctx context.Context) (*types.SandboxStats, error)
}

// Handlers contains dependencies for HTTP handlers.
// Dependencies are expressed as interfaces to enable testing with mocks.
type Handlers struct {
	// ProviderIncarnationID is generated once per API process. It lets callers
	// distinguish a provider restart from a transient request failure without
	// inferring identity from logs, ports, or timestamps.
	ProviderIncarnationID     string
	Service                   sandbox.ServiceAPI    // Service interface for testability
	CompanionServices         CompanionServiceAPI   // Optional isolated-service lifecycle provider
	CompanionStore            companionSandboxStore // Durable sandbox metadata and audit seam
	DisposableScenarioManager *DisposableScenarioManager
	DriverSlot                *driver.Slot // Atomic holder for the active driver (hot-swap via SwitchDriver)
	DB                        Pinger
	Config                    config.Config         // Unified configuration for accessing levers
	Behavior                  config.BehaviorConfig // Operator-tunable behavior knobs (loaded from .vrooli/config.json)
	StatsGetter               StatsGetter           // For retrieving sandbox statistics
	ProcessTracker            *process.Tracker      // For tracking sandbox processes (OT-P0-008)
	ProcessLogger             *process.Logger       // For capturing process logs (Phase 2)
	GCService                 GCService             // For garbage collection operations (OT-P1-003)
	ProfileStore              config.ProfileStore   // For isolation profile storage (admin write paths)
	InUserNamespace           bool                  // Whether API is running in a user namespace
	Reconcilers               *sandbox.Runner       // Periodic reconciler dispatcher (Phase 2 Round 3)
	RetentionStore            config.RetentionStore // Diff-archive retention config (Phase 4)
	Clock                     schedule.Clock        // Wall-clock seam (Round 4 Phase 2). Required.
	Mounter                   fsmount.Mounter       // Mount/unmount seam (Round 4 Phase 7). Required.
	Starter                   process.Starter       // Process exec seam (Round 4 Phase 7). Required.
	lifecycle                 *providerLifecycle
	// LifecycleControlSocket is a server-owned private Unix socket path. It is
	// mounted at one fixed in-sandbox path for tracked processes only.
	LifecycleControlSocket string

	// profileSnapshot holds the immutable {ID → profile} snapshot used
	// by every Resolve in the request path. Loaded once at startup
	// (via SetProfileSnapshot) and rebuilt on admin Save/Delete (via
	// RefreshProfileSnapshot). Read paths are atomic.Pointer.Load —
	// no lock needed in the hot path.
	//
	// Round 4 Phase 9: introduced so file-system mutations to the
	// profiles JSON cannot drift the running resolver, and so the
	// snapshot semantics are testable in isolation from the Store.
	profileSnapshot atomic.Pointer[map[string]config.IsolationProfile]
}

// SetProfileSnapshot installs the initial profile snapshot atomically.
// Called once at startup from main.go after LoadProfiles. Panics if
// snapshot is nil — startup is expected to fail loud rather than wire
// in a nil pointer that crashes a request later.
func (h *Handlers) SetProfileSnapshot(snapshot map[string]config.IsolationProfile) {
	if snapshot == nil {
		panic("Handlers.SetProfileSnapshot: snapshot is nil")
	}
	h.profileSnapshot.Store(&snapshot)
}

// ConfigureLifecycle installs the provider-owned maintenance fence.
func (h *Handlers) ConfigureLifecycle(ctx context.Context, store lifecycleFenceStore, provider, scenario, instance string) error {
	lifecycle, err := newProviderLifecycle(ctx, h.ProcessTracker, store, provider, scenario, instance)
	if err != nil {
		return err
	}
	h.lifecycle = lifecycle
	return nil
}

func (h *Handlers) LifecycleService() commonconnect.LifecycleMaintenanceServiceHandler {
	return h.lifecycle
}

// providerAdmission wraps API requests in the provider lifecycle fence.
// Process launches and interactive sessions also acquire a lease at their
// owner boundary; this shared lease covers all other operations and keeps
// restart drain from racing mutations or long-lived responses.
func (h *Handlers) providerAdmission(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		release, err := h.lifecycle.beginProcess(r.Context())
		if err != nil {
			h.JSONError(w, err.Error(), http.StatusConflict)
			return
		}
		defer release()
		next.ServeHTTP(w, r)
	})
}

// ProfileSnapshot returns the current snapshot or an empty map when
// none has been installed yet. Callers should treat the returned map
// as read-only.
func (h *Handlers) ProfileSnapshot() map[string]config.IsolationProfile {
	if p := h.profileSnapshot.Load(); p != nil {
		return *p
	}
	return map[string]config.IsolationProfile{}
}

// RefreshProfileSnapshot rebuilds the snapshot from the current
// ProfileStore. Called by admin Save/Delete handlers so the public API
// stays consistent for the life of the process. Returns the underlying
// store error wrapped for context — admin endpoints surface it as a
// 500 rather than silently leaving the snapshot stale.
func (h *Handlers) RefreshProfileSnapshot() error {
	if h.ProfileStore == nil {
		return fmt.Errorf("RefreshProfileSnapshot: ProfileStore is nil")
	}
	snapshot, err := runtime.LoadProfiles(h.ProfileStore)
	if err != nil {
		return fmt.Errorf("RefreshProfileSnapshot: %w", err)
	}
	h.profileSnapshot.Store(&snapshot)
	return nil
}

// Driver returns the active driver from the slot. Atomic load — safe for
// in-flight ops to capture once at the top of an operation, matching the
// prior Manager.Current() semantics.
func (h *Handlers) Driver() driver.Driver {
	return h.DriverSlot.Current()
}

// Version is the API version string.
// This is set at build time or defaults to "dev".
var Version = "1.0.0"

// Pinger is an interface for checking database connectivity.
type Pinger interface {
	PingContext(ctx context.Context) error
}

type disposableScenarioStore interface {
	Ensure(context.Context, types.DisposableScenarioInstance) (*types.DisposableScenarioInstance, error)
	Get(context.Context, uuid.UUID, string) (*types.DisposableScenarioInstance, error)
	List(context.Context, uuid.UUID) ([]types.DisposableScenarioInstance, error)
	SetStatus(context.Context, uuid.UUID, string, string) error
	SetRestartStatus(context.Context, types.DisposableScenarioInstance, string) (bool, error)
	SetConfirmedChildStopped(context.Context, types.DisposableScenarioInstance) (bool, error)
	RecordChild(context.Context, uuid.UUID, string, types.DisposableScenarioChild) error
	ListRestartCandidates(context.Context) ([]types.DisposableScenarioInstance, error)
}

// --- Response Types ---

// ErrorResponse represents a standard error response with optional guidance.
type ErrorResponse struct {
	Error     string                 `json:"error"`
	Code      int                    `json:"code"`
	Success   bool                   `json:"success"`
	Hint      string                 `json:"hint,omitempty"`      // Actionable guidance for resolving the error
	Retryable bool                   `json:"retryable,omitempty"` // Whether the operation might succeed on retry
	Details   map[string]interface{} `json:"details,omitempty"`   // Structured error details for programmatic handling
}

// Hintable is an interface for errors that provide resolution hints.
type Hintable interface {
	Hint() string
}

// Detailable is an interface for errors that provide structured details.
type Detailable interface {
	Details() map[string]interface{}
}

// SuccessResponse wraps successful responses with metadata.
type SuccessResponse struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data,omitempty"`
}

// --- Response Helpers ---
// These helpers reduce repetition and ensure consistent response formats.

// JSONError writes a JSON error response with the given message and status code.
func (h *Handlers) JSONError(w http.ResponseWriter, message string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(ErrorResponse{
		Error:   message,
		Code:    code,
		Success: false,
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// JSONSuccess writes a JSON success response with the given data.
func (h *Handlers) JSONSuccess(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// JSONCreated writes a JSON response for newly created resources.
func (h *Handlers) JSONCreated(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HandleDomainError writes an appropriate error response based on error type.
// It checks for domain errors first (which know their HTTP status),
// then falls back to internal server error for unknown errors.
// Returns true if an error was handled, false if err was nil.
func (h *Handlers) HandleDomainError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}

	// Check if error implements DomainError interface
	if domainErr, ok := err.(types.DomainError); ok {
		h.JSONDomainError(w, domainErr)
		return true
	}

	// Fallback to internal server error for unknown errors
	h.JSONError(w, err.Error(), http.StatusInternalServerError)
	return true
}

// JSONDomainError writes a JSON error response for domain errors with hints.
func (h *Handlers) JSONDomainError(w http.ResponseWriter, err types.DomainError) {
	response := ErrorResponse{
		Error:     err.Error(),
		Code:      err.HTTPStatus(),
		Success:   false,
		Retryable: err.IsRetryable(),
	}

	// Include hint if the error provides one
	if hintable, ok := err.(Hintable); ok {
		response.Hint = hintable.Hint()
	}

	// Include structured details if the error provides them
	if detailable, ok := err.(Detailable); ok {
		response.Details = detailable.Details()
	}

	// Surface a stable string code in Details when the error provides
	// one (e.g., HomeOverlayRequiredError → "HOME_OVERLAY_REQUIRED").
	// Agent-manager keys off this to map the HTTP body into a typed
	// ErrorEventData on the run timeline.
	if codable, ok := err.(interface{ Code() string }); ok {
		if response.Details == nil {
			response.Details = map[string]interface{}{}
		}
		response.Details["code"] = codable.Code()
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(err.HTTPStatus())
	if encErr := json.NewEncoder(w).Encode(response); encErr != nil {
		http.Error(w, encErr.Error(), http.StatusInternalServerError)
	}
}

// --- Route Registration ---
// RegisterRoutes registers all API routes on the provided router.
// This centralizes route knowledge with the handlers and makes the API surface explicit.

// RegisterRoutes registers all routes for the workspace-sandbox API.
// Organized by domain for clarity:
//   - Health: Service health checks
//   - Sandbox: CRUD operations for sandboxes
//   - Workflow: Diff, approve, reject, conflict, rebase
//   - Process: Process execution and management
//   - Admin: Driver info, stats, GC, audit
//   - Metrics: Prometheus metrics
func (h *Handlers) RegisterRoutes(router *mux.Router, metricsCollector *metrics.Collector) {
	// --- API Info Endpoints ---
	// Exposed at root and /api for discoverability
	router.HandleFunc("/", h.APIInfo).Methods("GET")
	router.HandleFunc("/api", h.APIInfo).Methods("GET")

	// NOTE: Health endpoints (/health and /api/v1/health) are now registered in main.go
	// using api-core/health for standardized response format.

	// API v1 subrouter
	api := router.PathPrefix("/api/v1").Subrouter()
	// The lifecycle Connect service is mounted separately in main.go so it
	// remains available for Status and Resume while this provider is fenced.
	// Every ordinary API request participates in lifecycle drain, including
	// mutations that do not launch a tracked process.
	if h.lifecycle != nil {
		api.Use(h.providerAdmission)
	}

	// --- Sandbox CRUD ---
	// /sandboxes/history must be registered BEFORE /sandboxes/{id} so
	// gorilla/mux matches the literal path before the UUID variable.
	api.HandleFunc("/sandboxes", h.CreateSandbox).Methods("POST")
	api.HandleFunc("/task-scopes", h.CreateTaskScope).Methods("POST")
	api.HandleFunc("/sandboxes", h.ListSandboxes).Methods("GET")
	api.HandleFunc("/sandboxes/history", h.ListHistory).Methods("GET")
	api.HandleFunc("/sandboxes/{id}", h.GetSandbox).Methods("GET")
	api.HandleFunc("/sandboxes/{id}", h.DeleteSandbox).Methods("DELETE")
	api.HandleFunc("/sandboxes/{id}/stop", h.StopSandbox).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/start", h.StartSandbox).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/resume", h.ResumeSandbox).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/disposable-scenarios/{scenario}/start", h.StartDisposableScenario).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/disposable-scenarios/{scenario}/stop", h.StopDisposableScenario).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/companion-services", h.PutCompanionServices).Methods("PUT")
	api.HandleFunc("/sandboxes/{id}/companion-services", h.GetCompanionServices).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/companion-services/{name}/start", h.StartCompanionService).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/companion-services/{name}/stop", h.StopCompanionService).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/companion-services/{name}/route-hits", h.GetCompanionRouteHits).Methods("GET")

	// --- Workflow: Diff and Approval ---
	// Closed-sandbox archives are served through GetDiff (status-driven
	// resolution); GetDiffFile streams individual archived blobs.
	api.HandleFunc("/sandboxes/{id}/diff", h.GetDiff).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/diff/file", h.GetDiffFile).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/approve", h.Approve).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/undo", h.Undo).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/undo", h.CheckUndo).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/apply-at-run-end", h.ApplyAtRunEnd).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/turn-checkpoint", h.TurnCheckpoint).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/reject", h.Reject).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/reject-reviewed", h.RejectReviewed).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/discard", h.Discard).Methods("POST")

	// --- Workflow: Conflict Detection and Rebase (OT-P2-003) ---
	api.HandleFunc("/sandboxes/{id}/conflicts", h.CheckConflicts).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/rebase", h.Rebase).Methods("POST")

	// --- Workspace and File Operations ---
	api.HandleFunc("/sandboxes/{id}/workspace", h.GetWorkspace).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/files", h.ListFiles).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/files/content", h.ReadFile).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/files/content", h.WriteFile).Methods("PUT")
	api.HandleFunc("/sandboxes/{id}/files/content", h.DeleteFile).Methods("DELETE")
	api.HandleFunc("/sandboxes/{id}/files/mkdir", h.Mkdir).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/files/download", h.DownloadFile).Methods("GET")

	// --- Process Isolation and Execution (OT-P0-003) ---
	api.HandleFunc("/sandboxes/{id}/exec", h.Exec).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/processes", h.StartProcess).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/processes", h.ListProcesses).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/processes/{pid}", h.KillProcess).Methods("DELETE")
	api.HandleFunc("/sandboxes/{id}/processes/kill-all", h.KillAllProcesses).Methods("POST")
	api.HandleFunc("/sandboxes/{id}/processes/{pid}/stdin", h.PostProcessStdin).Methods("POST")

	// --- Process Logs (Phase 2; stream-aware as of phase 3 ws-sb work) ---
	// Required query parameter for both: stream=stdout|stderr
	api.HandleFunc("/sandboxes/{id}/processes/{pid}/logs", h.GetProcessLogs).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/processes/{pid}/logs/stream", h.StreamProcessLogs).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/logs", h.ListProcessLogs).Methods("GET")

	// --- Interactive Sessions (Phase 6) ---
	api.HandleFunc("/sandboxes/{id}/exec-interactive", h.ExecInteractive).Methods("GET")

	// --- Admin: Driver and System Info ---
	api.HandleFunc("/driver/info", h.DriverInfo).Methods("GET")
	api.HandleFunc("/driver/options", h.DriverOptions).Methods("GET")
	api.HandleFunc("/driver/select", h.SelectDriver).Methods("POST")
	api.HandleFunc("/driver/preference", h.GetDriverPreference).Methods("GET")
	api.HandleFunc("/driver/containment", h.ContainmentInfo).Methods("GET")
	api.HandleFunc("/validate-path", h.ValidatePath).Methods("GET")
	api.HandleFunc("/host/vrooli/scenario", h.HostVrooliScenario).Methods("POST")
	api.HandleFunc("/host/vrooli/cli-refresh", h.HostVrooliCLIRefresh).Methods("POST")

	// --- Admin: Stats ---
	api.HandleFunc("/stats", h.Stats).Methods("GET")
	api.HandleFunc("/stats/processes", h.ProcessStats).Methods("GET")

	// --- Config: Execution and Isolation Profiles ---
	api.HandleFunc("/config/execution", h.GetExecutionConfig).Methods("GET")
	api.HandleFunc("/config/execution", h.UpdateExecutionConfig).Methods("PUT")
	api.HandleFunc("/config/profiles", h.ListProfiles).Methods("GET")
	api.HandleFunc("/config/profiles/{id}", h.GetProfile).Methods("GET")
	api.HandleFunc("/config/profiles/{id}", h.SaveProfile).Methods("PUT")
	api.HandleFunc("/config/profiles/{id}", h.DeleteProfile).Methods("DELETE")

	// --- Config: Diff-archive retention (Phase 4) ---
	api.HandleFunc("/config/retention", h.GetRetention).Methods("GET")
	api.HandleFunc("/config/retention", h.UpdateRetention).Methods("PUT")

	// --- Admin: Garbage Collection (OT-P1-003) ---
	api.HandleFunc("/gc", h.GC).Methods("POST")
	api.HandleFunc("/gc/preview", h.GCPreview).Methods("POST")

	// --- Admin: Audit Logs (OT-P1-004) ---
	api.HandleFunc("/audit", h.GetAuditLog).Methods("GET")
	api.HandleFunc("/sandboxes/{id}/audit", h.GetSandboxAuditLog).Methods("GET")

	// --- Admin: Reconcilers (Round 3 Phase 2) ---
	// On-demand trigger of one of the registered reconcilers
	// (lifecycle, heal, orphan, daemon-reaper, manual-review-expiry).
	api.HandleFunc("/admin/reconcilers", h.ListReconcilers).Methods("GET")
	api.HandleFunc("/admin/reconcilers/{name}", h.RunReconciler).Methods("POST")

	// --- Provenance Tracking ---
	api.HandleFunc("/pending", h.GetPendingChanges).Methods("GET")
	api.HandleFunc("/provenance", h.GetFileProvenance).Methods("GET")
	api.HandleFunc("/commit-preview", h.GetCommitPreview).Methods("GET")
	api.HandleFunc("/commit-preview", h.PostCommitPreview).Methods("POST")
	api.HandleFunc("/commit-pending", h.CommitPending).Methods("POST")
	api.HandleFunc("/mark-committed", h.MarkCommitted).Methods("POST")
	api.HandleFunc("/provenance/by-run", h.GetProvenanceByRun).Methods("GET")

	// --- Metrics (OT-P1-008) ---
	// Supports Prometheus format (default) and JSON (?format=json)
	metricsHandler := func(w http.ResponseWriter, r *http.Request) {
		h.Metrics(w, r, metricsCollector)
	}
	api.HandleFunc("/metrics", metricsHandler).Methods("GET")
	router.HandleFunc("/metrics", metricsHandler).Methods("GET") // Also at root for Prometheus
}

// Handler returns the route set used by focused handler tests. Production
// startup wraps the same RegisterRoutes call with health, Connect, and
// middleware setup in main.Server; exposing this narrow provider keeps the
// live test harness on the real route handlers without duplicating routes.
func (h *Handlers) Handler() http.Handler {
	router := mux.NewRouter()
	h.RegisterRoutes(router, metrics.Default())
	return router
}
