// Package handlers provides HTTP request handlers for the autoheal API
// [REQ:CLI-TICK-001] [REQ:CLI-TICK-002] [REQ:CLI-STATUS-001] [REQ:CLI-STATUS-002]
// [REQ:FAIL-SAFE-001] [REQ:FAIL-OBSERVE-001] [REQ:WATCH-DETECT-001]
package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/authn"
	vroolicli "github.com/vrooli/vrooli-cli-go"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks/vrooli"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/hostmaintenance"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/incidents"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/persistence"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/platform"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/reconcile"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/remediation"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/systemevents"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/watchdog"

	apierrors "github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/errors"
)

const (
	statusFreshnessThreshold = 3 * time.Minute
	healthDependencyTimeout  = 150 * time.Millisecond
	// healthDependencyConfirm is the second, longer probe a timed-out first
	// probe escalates to before the database is called unreachable.
	//
	// 150ms is a latency budget, not a liveness test, and conflating the two is
	// what turned a working retention cycle into an outage: every probe during
	// the cycle expired against a busy connection pool, /health reported the
	// database disconnected, and the supervisor restarted an API whose database
	// was fine. A probe that has to distinguish "slow" from "gone" must be
	// willing to wait longer than the fast path before it accuses anything.
	healthDependencyConfirm = 5 * time.Second
)

// StoreInterface defines the database operations needed by handlers
type StoreInterface interface {
	Ping(ctx context.Context) error
	SaveResult(ctx context.Context, result checks.Result) error
	GetRecentResults(ctx context.Context, checkID string, limit int) ([]checks.Result, error)
	GetTimelineEvents(ctx context.Context, limit int) ([]persistence.TimelineEvent, error)
	GetUptimeStats(ctx context.Context, windowHours int) (*persistence.UptimeStats, error)
	GetUptimeHistory(ctx context.Context, windowHours, bucketCount int) (*persistence.UptimeHistory, error)
	GetCheckTrends(ctx context.Context, windowHours int) (*persistence.CheckTrendsResponse, error)
	GetTransitions(ctx context.Context, windowHours, limit int) (*persistence.TransitionsResponse, error)
	UpsertSystemEvents(ctx context.Context, events []systemevents.Event) (int, int, error)
	UpsertSystemEventSource(ctx context.Context, source systemevents.SourceStatus) error
	ListSystemEvents(ctx context.Context, filters systemevents.Filters) (*systemevents.Response, error)
	GetSystemEventSources(ctx context.Context) ([]systemevents.SourceStatus, error)
	SaveHostInventorySnapshot(ctx context.Context, inv hostinventory.HostInventory) (*hostinventory.SnapshotRecord, []hostinventory.Change, error)
	GetLatestHostInventorySnapshot(ctx context.Context) (*hostinventory.SnapshotRecord, error)
	GetRecentHostInventoryChanges(ctx context.Context, limit int) ([]hostinventory.Change, error)
	UpsertIncident(ctx context.Context, input incidents.UpsertInput) (*incidents.Incident, error)
	ListIncidents(ctx context.Context, filters incidents.ListFilters) (*incidents.ListResponse, error)
	GetIncident(ctx context.Context, id string) (*incidents.Incident, error)
	ListIncidentObservations(ctx context.Context, incidentID string, limit int) ([]incidents.Observation, error)
	UpdateIncidentStatus(ctx context.Context, incidentID string, status incidents.Status, note string) (*incidents.Incident, error)
	ListPendingOpeningPublications(ctx context.Context, limit int) ([]incidents.OpeningPublication, error)
	AcknowledgeOpeningPublication(ctx context.Context, incidentID string, generation int) error
	EnsureRemediationDecisionPublication(ctx context.Context, incidentID string, observedAt time.Time) (*incidents.RemediationDecisionPublication, error)
	ListPendingRemediationDecisionPublications(ctx context.Context, limit int) ([]incidents.RemediationDecisionPublication, error)
	AcknowledgeRemediationDecisionPublication(ctx context.Context, eventID string) error
	ListPendingRemediationDecisionWithdrawals(ctx context.Context, limit int) ([]incidents.RemediationDecisionWithdrawal, error)
	AcknowledgeRemediationDecisionWithdrawal(ctx context.Context, eventIDs []string, at time.Time) error
	RecordIncidentRemediationArtifact(ctx context.Context, incidentID string, artifact incidents.RemediationArtifact) (*incidents.Incident, error)
	RecordIncidentRemediationOutcome(ctx context.Context, incidentID string, outcome incidents.Outcome) (*incidents.Incident, error)
	// Action log operations [REQ:HEAL-ACTION-001]
	SaveActionLog(ctx context.Context, checkID, actionID string, success, timedOut bool, message, output, errMsg string, durationMs int64) error
	GetActionLogs(ctx context.Context, limit int) (*persistence.ActionLogsResponse, error)
	GetActionLogsForCheck(ctx context.Context, checkID string, limit int) (*persistence.ActionLogsResponse, error)
}

// openIncidentStore counts the open incident backlog in the store.
type openIncidentStore interface {
	SummarizeOpenIncidents(ctx context.Context, now time.Time) (incidents.OpenSummary, error)
}

// actionOutcomeStore counts action history over a whole window in the store.
type actionOutcomeStore interface {
	CountActionOutcomes(ctx context.Context, since time.Time) ([]persistence.ActionOutcomeCount, error)
}

type operationalHistoryPruner interface {
	PruneOperationalHistory(ctx context.Context, before time.Time, batchSize int) (persistence.RetentionResult, error)
}

type operationalRetentionReporter interface {
	OperationalRetentionStatus(ctx context.Context) (persistence.RetentionStatus, error)
}

type supervisedAvailabilityStore interface {
	ObserveSupervisedAvailability(ctx context.Context, result checks.Result) error
	GetOutageSummary(ctx context.Context, memberID string, from, to time.Time) (*persistence.OutageSummary, error)
}

// controlPlaneClient is the narrow command surface handlers need for
// setup-owned host operations. Keeping process execution behind the shared
// typed client prevents HTTP handlers from becoming an os/exec boundary and
// makes the exact control-plane argv testable.
type controlPlaneClient interface {
	OutputCombined(ctx context.Context, args ...string) ([]byte, error)
}

// Handlers wraps the dependencies needed by HTTP handlers
type Handlers struct {
	registry               *checks.Registry
	store                  StoreInterface
	platform               *platform.Capabilities
	watchdogDetector       *watchdog.Detector
	controlPlane           controlPlaneClient
	hostCollector          hostinventory.IntegrityCollector
	incidentService        *incidents.Service
	hostMaintenance        *hostmaintenance.Service
	remediationService     *remediation.Service
	remediationAskVerifier remediation.AskVerifier
	systemEventService     *systemevents.Service
	historyRetentionHours  func() int
	lastRetentionAt        time.Time
	lastRetentionResult    persistence.RetentionResult
	lastRetentionErr       string
	reconcileProvider      reconcile.Provider
	installedProvider      reconcile.InstalledProvider
	startedAt              time.Time
	starter                string
	codingAgentInitKnown   bool
	codingAgentInitError   string
	// skipLog keeps the action history to one row per auto-heal skip state
	// change rather than one per tick.
	skipLog *skipLogGate

	// tickLock prevents concurrent tick executions
	tickLock    sync.Mutex
	tickRunning bool
	tickStarted time.Time
	tickEnded   time.Time
}

// SetCodingAgentRecoveryInitialization records the startup capability verdict.
// Configure before serving requests. A failed escalation ledger must remain
// visible without making mechanical recovery's API unready.
func (h *Handlers) SetCodingAgentRecoveryInitialization(err error) {
	h.codingAgentInitKnown = true
	h.codingAgentInitError = ""
	if err != nil {
		h.codingAgentInitError = err.Error()
	}
}

func (h *Handlers) getTickState() (bool, *time.Time) {
	h.tickLock.Lock()
	defer h.tickLock.Unlock()

	if !h.tickRunning {
		return false, nil
	}

	if h.tickStarted.IsZero() {
		return true, nil
	}

	started := h.tickStarted.UTC()
	return true, &started
}

func (h *Handlers) getLastCompletedTick() *time.Time {
	h.tickLock.Lock()
	defer h.tickLock.Unlock()

	if h.tickEnded.IsZero() {
		return nil
	}

	completed := h.tickEnded.UTC()
	return &completed
}

// New creates a new Handlers instance
func New(registry *checks.Registry, store *persistence.Store, plat *platform.Capabilities) *Handlers {
	hostCollector := hostinventory.NewCachedIntegrityCollector(hostinventory.NewIntegrityCollector(hostinventory.IntegrityCollectorOptions{}), 30*time.Second)
	remediationService, _ := remediation.NewService()
	incidentService := incidents.NewService(store)
	registry.SetHealIncidentReporter(incidentService)
	return &Handlers{
		registry:           registry,
		store:              store,
		platform:           plat,
		watchdogDetector:   watchdog.NewDetector(plat),
		controlPlane:       vroolicli.New(),
		hostCollector:      hostCollector,
		incidentService:    incidentService,
		hostMaintenance:    newHostMaintenanceService(store),
		remediationService: remediationService,
		reconcileProvider:  reconcile.NewCoreSetProvider(),
		installedProvider:  reconcile.NewFilesystemInstalledProvider(),
		startedAt:          time.Now().UTC(),
		starter:            "unknown",
		skipLog:            newSkipLogGate(),
	}
}

// newHostMaintenanceService wires the scenario store into the kernel-slab
// decision service when it implements the feature's store (the real SQLite
// store does; a narrow test double need not).
func newHostMaintenanceService(store any) *hostmaintenance.Service {
	if maintenanceStore, ok := store.(hostmaintenance.Store); ok {
		return hostmaintenance.NewService(maintenanceStore)
	}
	return nil
}

// HostMaintenanceService exposes the decision service so main can give it a
// publisher and attach it to the registered observation check.
func (h *Handlers) HostMaintenanceService() *hostmaintenance.Service {
	if h == nil {
		return nil
	}
	return h.hostMaintenance
}

func (h *Handlers) SetIncidentEventPublisher(publisher incidents.EventPublisher) {
	if h != nil && h.incidentService != nil {
		h.incidentService.SetEventPublisher(publisher)
	}
}

// SetRemediationAskVerifier wires the notification-hub read path. Keeping it
// behind an interface makes the execution gate testable without weakening the
// production rule that approval must come from the durable ask store.
func (h *Handlers) SetRemediationAskVerifier(verifier remediation.AskVerifier) {
	if h != nil {
		h.remediationAskVerifier = verifier
	}
}

// NewWithInterface creates a new Handlers instance with an interface-based store (for testing)
func NewWithInterface(registry *checks.Registry, store StoreInterface, plat *platform.Capabilities) *Handlers {
	hostCollector := hostinventory.NewCachedIntegrityCollector(hostinventory.NewIntegrityCollector(hostinventory.IntegrityCollectorOptions{}), 30*time.Second)
	remediationService, _ := remediation.NewService()
	incidentService := incidents.NewService(store)
	registry.SetHealIncidentReporter(incidentService)
	return &Handlers{
		registry:           registry,
		store:              store,
		platform:           plat,
		watchdogDetector:   watchdog.NewDetector(plat),
		controlPlane:       vroolicli.New(),
		hostCollector:      hostCollector,
		incidentService:    incidentService,
		hostMaintenance:    newHostMaintenanceService(store),
		remediationService: remediationService,
		reconcileProvider:  reconcile.NewCoreSetProvider(),
		installedProvider:  reconcile.NewFilesystemInstalledProvider(),
		startedAt:          time.Now().UTC(),
		starter:            "unknown",
		skipLog:            newSkipLogGate(),
	}
}

func (h *Handlers) SetReconcileProvider(provider reconcile.Provider) {
	if provider != nil {
		h.reconcileProvider = provider
	}
}

// SetInstalledProvider overrides the installed-target set used to tell a ghost
// check from a check that is merely out of supervision scope.
func (h *Handlers) SetInstalledProvider(provider reconcile.InstalledProvider) {
	if provider != nil {
		h.installedProvider = provider
	}
}

func (h *Handlers) SetSystemEventService(service *systemevents.Service) {
	h.systemEventService = service
}

// SetHistoryRetentionHoursProvider wires the live user configuration into the
// tick-owned retention pass. Keeping it as a narrow function avoids coupling
// HTTP handlers to the configuration manager implementation.
func (h *Handlers) SetHistoryRetentionHoursProvider(provider func() int) {
	h.historyRetentionHours = provider
}

// pruneOperationalHistory is the scenario's own pre-framework retention pass.
//
// It is NO LONGER CALLED FROM THE TICK, and that is deliberate. Until
// 2026-08-01 this ran on the tick path at the same time as the framework
// retention engine declared in .vrooli/service.json — two independent cleanup
// systems, on the same tables, through the same one-connection pool, each
// unaware of the other. The framework engine is the one with byte ceilings,
// batching, a wall-clock allowance, and findings; this one has an hour timer and
// an age cutoff, and its only remaining effect was to add write contention to
// the path the ceilings were already covering.
//
// It is kept, unwired, because it is still reachable from the operator retention
// command and remains the right tool there: an explicit, immediate, age-only
// prune with no schedule attached. Anything that wires it back into the tick is
// reintroducing the second system.
func (h *Handlers) pruneOperationalHistory(ctx context.Context) {
	if h.historyRetentionHours == nil || !h.lastRetentionAt.IsZero() && time.Since(h.lastRetentionAt) < time.Hour {
		return
	}
	pruner, ok := h.store.(operationalHistoryPruner)
	if !ok {
		return
	}
	hours := h.historyRetentionHours()
	if hours < 1 {
		return
	}
	result, err := pruner.PruneOperationalHistory(ctx, time.Now().Add(-time.Duration(hours)*time.Hour), 1000)
	if err != nil {
		h.lastRetentionErr = err.Error()
		apierrors.LogError("retention", "prune_operational_history", err)
		return
	}
	h.lastRetentionAt = time.Now()
	h.lastRetentionResult = result
	h.lastRetentionErr = ""
	if result.HealthResults+result.ActionLogs+result.SystemEvents > 0 {
		apierrors.LogInfo("retention", "pruned operational history", "health_results", result.HealthResults, "action_logs", result.ActionLogs, "system_events", result.SystemEvents)
	}
}

// Health returns basic service health for lifecycle checks.
//
// The dependencies map uses the structured DependencyStatus shape expected by
// the lifecycle registry's schema validator (api-core/health.Response). Emitting
// plain string values causes the registry to flag the scenario unhealthy with
// "cannot unmarshal string into Go struct field Response.dependencies".
func (h *Handlers) Health(w http.ResponseWriter, r *http.Request) {
	status := "healthy"
	busy, pingErr := h.pingStoreForHealth()
	dbDependency := map[string]interface{}{
		"connected": pingErr == nil,
		"database":  "sqlite",
	}
	dependencies := map[string]interface{}{"database": dbDependency}
	if h.codingAgentInitKnown {
		escalation := map[string]interface{}{"available_at_startup": h.codingAgentInitError == "", "required_for_readiness": false}
		if h.codingAgentInitError != "" {
			escalation["error"] = h.codingAgentInitError
		}
		dependencies["coding_agent_recovery"] = escalation
	}
	switch {
	case pingErr != nil:
		status = "unhealthy"
		dbDependency["error"] = pingErr.Error()
	case busy:
		// Connected, answering, and slow. Readiness stays true: the service can
		// serve, and the one thing that must not happen is a supervisor reading
		// contention as death and restarting into the same contention.
		dbDependency["busy"] = true
	}

	response := map[string]interface{}{
		"status":  status,
		"service": vrooli.HealthService,
		// How this API saw whoever asked. The check for page servers that hide
		// their caller reads it back through each of them.
		"caller":  callerOf(r),
		"version": "1.0.0",
		// The lifecycle registry uses this identity to reject a stale API
		// process after authored source changes. Autoheal is itself part of
		// the recovery plane, so its health endpoint must carry the same
		// contract as every other managed scenario.
		"build_identity": strings.TrimSpace(os.Getenv("VROOLI_BUILD_IDENTITY")),
		// The lifecycle also proves WHICH start it is talking to. Without these
		// fields every start or restart of autoheal fails with "start operation
		// mismatch: served \"\"", the recovery plane can never be refreshed, and
		// its binary silently falls behind the shared runtime registry schema.
		"runtime_release_id":           strings.TrimSpace(os.Getenv("VROOLI_RUNTIME_RELEASE_ID")),
		"runtime_release_operation_id": strings.TrimSpace(os.Getenv("VROOLI_RUNTIME_RELEASE_OPERATION_ID")),
		"start_operation_id":           strings.TrimSpace(os.Getenv("VROOLI_START_OPERATION_ID")),
		"readiness":                    status == "healthy",
		"timestamp":                    time.Now().UTC().Format(time.RFC3339),
		"dependencies":                 dependencies,
		"summary": func() map[string]int {
			summary := h.registry.GetSummary()
			return map[string]int{"total": summary.TotalCount, "ok": summary.OkCount, "warning": summary.WarnCount, "critical": summary.CritCount, "notApplicable": summary.NotApplicableCount}
		}(),
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		apierrors.LogError("health", "encode_response", err)
	}
}

func callerOf(r *http.Request) string {
	if authn.FromThisComputer(r) {
		return vrooli.CallerThisComputer
	}
	return vrooli.CallerElsewhere
}

// pingStoreForHealth probes the database and reports whether it is reachable and
// whether it is merely busy.
//
// The two are different facts and the caller must not collapse them. A busy
// database is a healthy database under load — maintenance holding the write
// lock, a slow query ahead in the queue — and reporting it as a failed
// dependency invites whatever is watching to restart a process that has nothing
// wrong with it. That is not hypothetical: it is what happened on 2026-08-01,
// and the restart aborted the retention cycle that would have ended the load.
//
// So a timed-out fast probe escalates rather than concludes. Only a probe that
// fails outright, or that cannot complete even with seconds to work in, is
// reported as unreachable.
func (h *Handlers) pingStoreForHealth() (busy bool, err error) {
	if err := h.pingStoreWithin(healthDependencyTimeout); err == nil {
		return false, nil
	} else if !errors.Is(err, context.DeadlineExceeded) {
		// A real error from the driver is an answer, and a fast one. Only a
		// timeout is ambiguous enough to be worth a second probe.
		return false, err
	}

	if err := h.pingStoreWithin(healthDependencyConfirm); err != nil {
		return false, err
	}
	return true, nil
}

// pingStoreWithin runs one probe under its own deadline.
//
// The probe runs on its own goroutine because a driver that is blocked on a lock
// may not observe context cancellation promptly, and the health handler must
// return within its budget regardless of what the driver does.
func (h *Handlers) pingStoreWithin(timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- h.store.Ping(ctx)
	}()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Platform returns detected platform capabilities
func (h *Handlers) Platform(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(h.platform); err != nil {
		apierrors.LogError("platform", "encode_response", err)
	}
}

// Status returns the current health summary
func (h *Handlers) Status(w http.ResponseWriter, r *http.Request) {
	summary := h.registry.GetSummary()
	tickRunning, tickStartedAt := h.getTickState()
	lastCompletedTickAt := h.getLastCompletedTick()
	statusFresh, statusAgeSeconds, staleReason := evaluateStatusFreshness(lastCompletedTickAt, time.Now())

	response := map[string]interface{}{
		"status":                          summary.Status,
		"platform":                        h.platform,
		"tickRunning":                     tickRunning,
		"tickStartedAt":                   tickStartedAt,
		"lastCompletedTickAt":             lastCompletedTickAt,
		"statusFresh":                     statusFresh,
		"statusAgeSeconds":                statusAgeSeconds,
		"statusFreshnessThresholdSeconds": int(statusFreshnessThreshold.Seconds()),
		"statusStaleReason":               staleReason,
		"summary": map[string]interface{}{
			"total":         summary.TotalCount,
			"ok":            summary.OkCount,
			"warning":       summary.WarnCount,
			"critical":      summary.CritCount,
			"notApplicable": summary.NotApplicableCount,
			"suspended":     summary.SuspendedCount,
			"healHeld":      summary.HealHeldCount,
		},
		"checks":          summary.Checks,
		"healTrackers":    h.registry.GetAllHealTrackers(),
		"suspendedChecks": h.registry.GetSuspendedHealTrackers(),
		"timestamp":       summary.Timestamp,
	}
	if h.systemEventService != nil {
		response["systemEvents"] = map[string]interface{}{
			"journalctlExecsAvoided": h.systemEventService.ExecsAvoided(),
		}
	}
	// One reading of the incident backlog for the steward: how many are open,
	// how many critical, and how old they are. A failure to read it is said,
	// never shown as zero.
	if backlog, ok := h.store.(openIncidentStore); ok {
		if open, err := backlog.SummarizeOpenIncidents(r.Context(), time.Now().UTC()); err == nil {
			response["openIncidents"] = open
		} else {
			response["openIncidents"] = map[string]interface{}{"error": err.Error()}
		}
	}
	// A skipped heal is an operational outcome, not an absence of data. Keep
	// the reason in the same durable action history as executed heals and expose
	// the recent entries on status so operators can distinguish policy,
	// cooldown, and unavailable-action decisions.
	if logs, err := h.store.GetActionLogs(r.Context(), 100); err == nil {
		skips := make([]persistence.ActionLog, 0)
		issues := make(map[string]persistence.ActionLog)
		latestOutcomeSeen := make(map[string]bool)
		for _, log := range logs.Logs {
			// Action history is newest-first. The latest outcome, whether
			// successful or not, is authoritative for the current card and live
			// skip list. Do not resurrect an older failure after a later recovery
			// succeeded or a later skip explained why no action was needed.
			if latestOutcomeSeen[log.CheckID] {
				continue
			}
			latestOutcomeSeen[log.CheckID] = true
			if log.ActionID == persistence.SkipActionID {
				skips = append(skips, log)
			}
			if !log.Success {
				issues[log.CheckID] = log
			}
		}
		response["autoHealSkips"] = skips
		response["autoHealIssues"] = issues
	} else {
		response["autoHealSkips"] = []persistence.ActionLog{}
		response["autoHealIssues"] = map[string]persistence.ActionLog{}
	}
	if reporter, ok := h.store.(operationalRetentionReporter); ok {
		ctx, cancel := context.WithTimeout(r.Context(), healthDependencyTimeout)
		retention, err := reporter.OperationalRetentionStatus(ctx)
		cancel()
		if err != nil {
			response["retention"] = map[string]interface{}{"degraded": true, "error": err.Error()}
		} else {
			response["retention"] = map[string]interface{}{
				"database":          retention,
				"lastPrunedAt":      h.lastRetentionAt,
				"lastPrune":         h.lastRetentionResult,
				"degraded":          h.lastRetentionErr != "",
				"degradationReason": h.lastRetentionErr,
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		apierrors.LogError("status", "encode_response", err)
	}
}

// recordAutoHealResult writes one heal outcome to the action history. A heal
// still running (Started) has nothing to record yet.
func (h *Handlers) recordAutoHealResult(ctx context.Context, ahr checks.AutoHealResult) {
	if ahr.Started {
		return
	}
	if ahr.Attempted {
		if err := h.store.SaveActionLog(
			ctx,
			ahr.ActionResult.CheckID,
			ahr.ActionResult.ActionID,
			ahr.ActionResult.Success,
			ahr.ActionResult.TimedOut,
			"[auto-heal] "+ahr.ActionResult.Message,
			ahr.ActionResult.Output,
			ahr.ActionResult.Error,
			ahr.ActionResult.Duration.Milliseconds(),
		); err != nil {
			apierrors.LogError("heal", "save_autoheal_log:"+ahr.CheckID, err)
		}
		// An attempt ends the skip state, so the next skip is a fresh
		// state change worth recording.
		h.skipLog.Clear(ahr.CheckID)
		return
	}
	// One row per state change, not one per tick. The first skip and every skip
	// that says something new are recorded; the repeats that say nothing new
	// are not.
	if h.skipLog.ShouldLog(ahr.CheckID, ahr.Reason) {
		if err := h.store.SaveActionLog(
			ctx,
			ahr.CheckID,
			persistence.SkipActionID,
			false,
			false,
			"[auto-heal skipped] "+ahr.Reason,
			ahr.SkipClass,
			ahr.Reason,
			0,
		); err != nil {
			apierrors.LogError("heal", "save_autoheal_skip:"+ahr.CheckID, err)
		}
	}
}

// finishHeal records a background heal when it ends and re-checks its target:
// the action may have fixed the problem, and the result the tick saved is from
// before the fix. It re-checks even when the heal reports failure, because the
// action may have started something that was not ready when verification ended.
func (h *Handlers) finishHeal(ahr checks.AutoHealResult) {
	ctx, cancel := context.WithTimeout(context.Background(), healFinishTimeout)
	defer cancel()
	ctx = incidents.DeferPublicationDrain(ctx)
	if h.incidentService != nil {
		defer h.incidentService.DrainPendingPublications(ctx)
	}
	h.recordAutoHealResult(ctx, ahr)
	if !ahr.Attempted {
		return
	}
	for _, result := range h.registry.RunChecksForIDs(ctx, []string{ahr.CheckID}) {
		if err := h.store.SaveResult(ctx, result); err != nil {
			apierrors.LogError("heal", "save_recheck_result:"+result.CheckID, err)
		}
		if h.incidentService != nil {
			if _, err := h.incidentService.UpsertAllFromCheckResult(ctx, result); err != nil {
				apierrors.LogError("heal", "upsert_recheck_incident:"+result.CheckID, err)
			}
		}
	}
}

// healFinishTimeout bounds recording and re-checking one finished heal.
const healFinishTimeout = 2 * time.Minute

// WaitForHeals blocks until every background heal has finished.
func (h *Handlers) WaitForHeals() { h.registry.WaitForHeals() }

// Tick runs a single health check cycle
// Uses a lock to prevent concurrent executions - if a tick is already running,
// returns immediately with a 409 Conflict status.
func (h *Handlers) Tick(w http.ResponseWriter, r *http.Request) {
	const maxTickRuntime = 6 * time.Minute
	compactResponse := r.URL.Query().Get("compact") == "true"

	// Try to acquire the tick lock
	h.tickLock.Lock()
	if h.tickRunning {
		// Safety valve: if a tick appears stuck far beyond normal runtime,
		// reset the lock to restore service availability.
		if !h.tickStarted.IsZero() && time.Since(h.tickStarted) > maxTickRuntime {
			apierrors.LogInfo("tick", "resetting stale tick lock", "age", time.Since(h.tickStarted).String())
			h.tickRunning = false
			h.tickStarted = time.Time{}
		}
	}
	if h.tickRunning {
		h.tickLock.Unlock()
		apierrors.LogAndRespond(w, apierrors.NewConflictError("tick",
			"A health check cycle is already running. Please wait for it to complete."))
		return
	}
	h.tickRunning = true
	h.tickStarted = time.Now()
	h.tickLock.Unlock()

	// Ensure we release the lock when done
	defer func() {
		h.tickLock.Lock()
		h.tickRunning = false
		h.tickStarted = time.Time{}
		h.tickEnded = time.Now()
		h.tickLock.Unlock()
	}()

	// Parse force parameter
	forceAll := r.URL.Query().Get("force") == "true"

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	ctx = incidents.DeferPublicationDrain(ctx)
	if h.incidentService != nil {
		defer h.incidentService.DrainPendingPublications(ctx)
	}

	results := h.registry.RunAll(ctx, forceAll)

	inventoryChanges := h.collectAndPersistHostInventory(ctx)

	// Store results in database - log failures but don't block the response
	// [REQ:FAIL-SAFE-001] Tick completes even if persistence fails
	var persistenceErrors int
	for _, result := range results {
		if err := h.store.SaveResult(ctx, result); err != nil {
			persistenceErrors++
			apierrors.LogError("tick", "save_result:"+result.CheckID, err)
		}
		if outageStore, ok := h.store.(supervisedAvailabilityStore); ok {
			if err := outageStore.ObserveSupervisedAvailability(ctx, result); err != nil {
				persistenceErrors++
				apierrors.LogError("tick", "observe_outage:"+result.CheckID, err)
			}
		}
	}
	if h.incidentService != nil {
		if _, err := h.incidentService.UpsertFromCheckResults(ctx, results); err != nil {
			apierrors.LogError("tick", "upsert_incidents", err)
		}
		if resolved, err := h.incidentService.ResolveStale(ctx); err != nil {
			apierrors.LogError("tick", "resolve_stale_incidents", err)
		} else if resolved > 0 {
			apierrors.LogInfo("tick", "resolved stale incidents", resolved)
		}
	}
	h.upsertIncidentsFromInventoryChanges(ctx, inventoryChanges)
	h.refreshSystemEvents(ctx)

	// Plan auto-heal for critical checks with auto-heal enabled and start the
	// heals in the background: a restart takes 45-77 s and must not hold the
	// next observation of the core. Each heal records itself when it finishes.
	// [REQ:CONFIG-CHECK-001] [REQ:HEAL-ACTION-001]
	autoHealResults := h.registry.StartAutoHeal(ctx, results, h.finishHeal)
	for _, ahr := range autoHealResults {
		h.recordAutoHealResult(ctx, ahr)
	}

	// Get updated summary
	summary := h.registry.GetSummary()

	response := map[string]interface{}{
		"success": true,
		"status":  summary.Status,
		"summary": map[string]interface{}{
			"total":         summary.TotalCount,
			"ok":            summary.OkCount,
			"warning":       summary.WarnCount,
			"critical":      summary.CritCount,
			"notApplicable": summary.NotApplicableCount,
			"suspended":     summary.SuspendedCount,
			"healHeld":      summary.HealHeldCount,
		},
		"timestamp": time.Now().UTC(),
	}
	if len(inventoryChanges) > 0 {
		response["hostInventoryChanges"] = inventoryChanges
	}
	if !compactResponse {
		response["results"] = results
		response["autoHeal"] = autoHealResults
	}

	// Include warning about persistence issues without failing the request
	if persistenceErrors > 0 {
		response["warnings"] = []string{
			"Some results could not be persisted to database",
		}
		apierrors.LogInfo("tick", "completed with persistence errors", persistenceErrors)
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		apierrors.LogError("tick", "encode_response", err)
	}
}

// refreshSystemEvents runs system-event ingestion on the tick path, but gated
// behind the service's own (coarser) interval so the expensive journalctl
// kernel-grep does not run on every 60s tick. The explicit refresh endpoint
// still forces an immediate ingest.
func (h *Handlers) refreshSystemEvents(ctx context.Context) {
	if h.systemEventService == nil {
		return
	}
	if _, _, err := h.systemEventService.IngestIfDue(ctx); err != nil {
		apierrors.LogError("system-events", "ingest", err)
	}
}

func (h *Handlers) collectAndPersistHostInventory(ctx context.Context) []hostinventory.Change {
	if h.hostCollector == nil || h.store == nil {
		return nil
	}
	inv, err := h.hostCollector.Collect(ctx)
	if err != nil {
		apierrors.LogError("tick", "collect_host_inventory", err)
		return nil
	}
	_, changes, err := h.store.SaveHostInventorySnapshot(ctx, inv)
	if err != nil {
		apierrors.LogError("tick", "save_host_inventory", err)
		return nil
	}
	return changes
}

func (h *Handlers) upsertIncidentsFromInventoryChanges(ctx context.Context, changes []hostinventory.Change) {
	if len(changes) == 0 || h.store == nil {
		return
	}
	for _, change := range changes {
		if change.Severity != "warning" && change.Severity != "critical" {
			continue
		}
		severity := incidents.SeverityWarning
		if change.Severity == "critical" {
			severity = incidents.SeverityCritical
		}
		_, err := h.store.UpsertIncident(ctx, incidents.UpsertInput{
			Fingerprint:   incidents.Fingerprint(string(incidents.TypeHostIntegrity), "host-inventory-change", change.ChangeType, change.ToSnapshotID),
			Type:          incidents.TypeHostIntegrity,
			Severity:      severity,
			Title:         "Host inventory changed",
			Summary:       change.Summary,
			ObservedAt:    change.CreatedAt,
			SourceCheckID: "host-capability-drift",
			Evidence: map[string]any{
				"changeType":     change.ChangeType,
				"fromSnapshotId": change.FromSnapshotID,
				"toSnapshotId":   change.ToSnapshotID,
				"details":        change.Details,
			},
			Recommendations: []string{
				"Compare the previous and current host inventory snapshots before assuming workload-level causes.",
				"Review kernel, module, runtime, and device binding changes around the incident time.",
			},
		})
		if err != nil {
			apierrors.LogError("tick", "upsert_inventory_change_incident", err)
		}
	}
}

func evaluateStatusFreshness(lastCompletedTickAt *time.Time, now time.Time) (bool, int64, string) {
	if lastCompletedTickAt == nil || lastCompletedTickAt.IsZero() {
		return false, 0, "no completed tick recorded"
	}

	age := now.Sub(*lastCompletedTickAt)
	if age < 0 {
		age = 0
	}
	ageSeconds := int64(age / time.Second)

	if age > statusFreshnessThreshold {
		return false, ageSeconds, fmt.Sprintf("last completed tick is older than %s", statusFreshnessThreshold)
	}

	return true, ageSeconds, ""
}

// ListChecks returns all registered checks
