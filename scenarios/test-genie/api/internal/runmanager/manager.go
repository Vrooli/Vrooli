package runmanager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"test-genie/internal/execution"
	"test-genie/internal/orchestrator"
	"test-genie/internal/orchestrator/browsergrant"
	"test-genie/internal/shared"
	sharedartifacts "test-genie/internal/shared/artifacts"
	sharedruns "test-genie/internal/shared/runs"
	"test-genie/internal/targetmodel"

	apilifecycle "github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/freshness-go/treedigest"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Executor is the suite engine the manager drives. It is satisfied by
// *execution.SuiteExecutionService. A nil emit runs silently; the manager
// always supplies an emit that fans events into the run's broadcaster.
type Executor interface {
	ExecuteWithEvents(ctx context.Context, input execution.SuiteExecutionInput, emit orchestrator.ExecutionEventCallback) (*orchestrator.SuiteExecutionResult, error)
}

// RunClaimReleaser releases all phase-capacity claims owned by a terminal run.
// It is optional so the manager remains usable in isolated tests and degraded
// deployments where the shared capacity ledger is unavailable.
type RunClaimReleaser interface {
	ReleaseRun(context.Context, string, string) error
}

// SuiteEnvelopeProvider supplies measured scenario/preset reservations to the
// operator admission surface without moving estimation policy into the manager.
type SuiteEnvelopeProvider func(context.Context) ([]execution.SuiteEnvelopeEstimate, error)

type SuiteCapacityBroker interface {
	Admit(context.Context, sharedcapacity.Work) (sharedcapacity.RenewableLease, sharedcapacity.Verdict, error)
}

// SuiteHostObserver is an optional read-only seam for shadow evidence.
type SuiteHostObserver interface {
	ObserveHostState(context.Context) (sharedcapacity.HostObservation, error)
}

type suiteAdmissionProbe struct {
	lease    sharedcapacity.RenewableLease
	estimate execution.SuiteEnvelopeEstimate
	known    bool
}

// Heartbeat cadence (quiet-phase keep-alive). Tunable lever, shared with the
// SSE gateway: TEST_GENIE_HEARTBEAT_SECONDS (default 30s, floor 5s).
const (
	defaultHeartbeatInterval = 30 * time.Second
	minHeartbeatInterval     = 5 * time.Second
	// queuedDispatchInterval bounds how long a queued run can remain invisible
	// when capacity changes without a local run reaching a terminal boundary.
	// Terminal completion still triggers an immediate dispatch; this loop covers
	// external capacity release and operator concurrency changes.
	queuedDispatchInterval = 1 * time.Second
)

// retireGrace is how long a terminal run lingers in the in-memory registry
// after completion so immediately-following Status/Wait/Follow calls read the
// authoritative live snapshot before falling back to the durable index. The
// run-admission guard deliberately ignores these lingering terminal runs: a
// just-finished run never blocks or coalesces a fresh start.
const retireGrace = 60 * time.Second

// abortWaitTimeout bounds how long the API holds an abort request open after
// cancellation. Callers may impose a shorter context deadline; background CLI
// callers still get a finite owner-level wait.
const abortWaitTimeout = 2 * time.Minute

// defaultMaxRunsPerScenario is the per-scenario in-progress run cap. It is 1
// because concurrent runs of the SAME scenario are not merely wasteful but
// INCORRECT: every run brings the target up via targetruntime.EnsureRunning,
// which shares one live instance (ports, DB, fixtures) with no mutual
// exclusion, and one run's Cleanup can tear the scenario down out from under
// another. Serialization — not isolation — is the invariant. The lever
// TEST_GENIE_MAX_RUNS_PER_SCENARIO exists only as a future escape hatch for
// when per-run isolation lands; >1 is documented-unsafe until then.
const defaultMaxRunsPerScenario = 1

// defaultMaxConcurrentRuns is the GLOBAL cap on simultaneously-executing runs
// across ALL scenarios. Unlike the per-scenario cap (which is a correctness
// invariant), this is a load governor: every run brings a scenario's full stack
// up and drives a suite, so N comprehensive suites at once saturate a shared
// host (the 2026-06-21 incident: three concurrent baseline suites on a box also
// running another agent stalled one executor). Requests beyond the cap are not
// rejected — they are admitted as StatusQueued and promoted FIFO as slots free.
//
// The default is intentionally conservative (2): this host routinely also runs
// background agent sessions, the autoheal loop, and a supervisor. It is the one
// shared budget for BOTH manually-started runs and the background fleet sweep,
// because the fleet scheduler launches through this same Manager.Start path.
const (
	defaultMaxConcurrentRuns       = 4
	defaultMinConcurrentRuns       = 2
	defaultMaxQueuedRuns           = 16
	defaultMaxPreviewRuns          = 2
	defaultMaxQueuedPerCaller      = 4
	defaultMaxQueuedPerReservation = 12
	defaultMaxPreviewPerCaller     = 1
	reservationTTL                 = time.Hour
)

// HeartbeatInterval resolves the configured quiet-phase heartbeat cadence.
func HeartbeatInterval() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("TEST_GENIE_HEARTBEAT_SECONDS")); raw != "" {
		if secs, err := strconv.Atoi(raw); err == nil && secs >= int(minHeartbeatInterval.Seconds()) {
			return time.Duration(secs) * time.Second
		}
	}
	return defaultHeartbeatInterval
}

// Manager owns durable run execution decoupled from any client request.
type Manager struct {
	base           context.Context
	cancelBase     context.CancelFunc
	exec           Executor
	scenariosRoot  string
	artifactRoot   func(string) (string, error)
	claimReleaser  RunClaimReleaser
	suiteEnvelopes SuiteEnvelopeProvider
	suiteCapacity  SuiteCapacityBroker
	// suiteRenewEvery overrides the suite lease's renewal cadence; zero renews at
	// the shared recommended cadence. Tests shorten it.
	suiteRenewEvery         time.Duration
	heartbeat               time.Duration
	abortWait               time.Duration
	maxRunsPerScenario      int
	maxConcurrentRuns       int
	minConcurrentRuns       int
	effectiveConcurrent     int
	adaptiveEnabled         bool
	consecutiveGrants       int
	lastConcurrencyVerdict  string
	maxQueuedRuns           int
	maxQueuedPerCaller      int
	maxQueuedPerReservation int
	maxPreviewPerCaller     int
	previewTokens           chan struct{}
	previewByCaller         map[string]int
	reservations            map[string]*reservationState

	// wg tracks live drive goroutines so Shutdown can wait for in-flight runs to
	// finalize their durable records before returning.
	wg sync.WaitGroup

	mu                  sync.Mutex
	runs                map[string]*activeRun
	lifecycleClosed     bool
	lifecycleAdmissions int

	previewRejectedTotal    uint64
	queueRejectedTotal      uint64
	scenarioRejectedTotal   uint64
	coalescedTotal          uint64
	fallbackAdmissionsTotal uint64
	phaseAdmissionsTotal    uint64
	shadowWouldAdmit        uint64
	shadowWouldDefer        uint64
	shadowErrors            uint64
}

// activeRun is the in-memory state for a run currently tracked by the manager.
type activeRun struct {
	runID        string
	scenario     string
	preset       string
	artifactRoot string
	// admissionKey is the deterministic coalescing identity for this run (see
	// admissionKey). Immutable after construction, so it is safe to read under
	// the manager lock during admission.
	admissionKey           string
	authorityKey           string
	caller                 string
	resources              []string
	reservationID          string
	reservationMemberCount int
	// requestedAt is stamped once at admission and NEVER re-stamped. startedAt
	// is re-stamped when a concurrency slot opens so elapsed/ETA measure
	// execution; the difference between the two is the queue wait, which was
	// previously erased by that re-stamp and therefore invisible to every cost
	// query.
	requestedAt time.Time
	startedAt   time.Time
	cancel      context.CancelFunc
	bc          *broadcaster
	done        chan struct{}
	// runCtx and input are retained so a run admitted in StatusQueued can be
	// driven later by the dispatcher when a global concurrency slot frees. They
	// are unused for runs that start immediately.
	runCtx             context.Context
	input              execution.SuiteExecutionInput
	shadowSwapPeak     float64
	suiteLease         sharedcapacity.RenewableLease
	suiteEstimate      execution.SuiteEnvelopeEstimate
	suiteEstimateKnown bool

	mu          sync.Mutex
	status      string
	activePhase string
	phaseIndex  int
	phaseTotal  int
	lastEventAt time.Time
	etaTotal    int
	result      *orchestrator.SuiteExecutionResult
	err         error
}

type reservationState struct {
	declaredMembers int
	terminalMembers int
	createdAt       time.Time
	lastActivityAt  time.Time
}

// LiveStatus is a point-in-time snapshot of a run, sourced from the in-memory
// registry when active or the durable index otherwise.
type LiveStatus struct {
	RunID                       string
	Scenario                    string
	Status                      string
	ActivePhase                 string
	PhaseIndex                  int
	PhaseTotal                  int
	StartedAt                   time.Time
	LastProgressAt              time.Time
	ElapsedSeconds              float64
	EstimatedTotalSeconds       int
	EstimatedRemainingSeconds   int
	QueuePosition               int
	EstimatedQueueWaitSeconds   int
	QueueWaitKnown              bool
	ETAKnown                    bool
	RecommendedNextCheckSeconds int
	Verdict                     string
	Success                     bool
	Error                       string
	// Active reports whether the snapshot came from the live registry (true) or
	// the durable index (false).
	Active bool
	// Result is the full terminal result when known (live terminal snapshot).
	Result *orchestrator.SuiteExecutionResult
	// TerminalPresentations is populated from Result.Phases on terminal live
	// snapshots, preserving the provider-computed standing for agent wait paths.
	TerminalPresentations     []*commonv1.PhasePresentation
	TerminalFindingsSummaries []*runspb.PhaseFindingsSummary
	// TerminalRecord is the canonical compact projection stored inside the
	// terminal snapshot. It is populated only when that snapshot validated.
	TerminalRecord                *sharedruns.RunRecord
	TerminalSnapshotSchemaVersion int
	DescriptorSnapshot            *sharedruns.DescriptorSnapshot
	// DegradedReasons explains why a durable terminal projection is incomplete.
	// It is empty for canonical snapshots and populated for legacy/corrupt data;
	// wire consumers must preserve it as UNKNOWN rather than zero-fill fields.
	DegradedReasons []string
}

// StartOptions configures a run start.
type StartOptions struct {
	Input execution.SuiteExecutionInput
	// Initiator carries only middleware-verified agent credentials into this
	// server-owned run. Other request values and cancellation are not retained.
	Initiator context.Context
	// Caller is a bounded transport identity used only for admission fairness
	// and aggregate telemetry; it is never persisted in run artifacts.
	Caller string
	// EstimatedTotalSeconds is the summed plan-preview estimate, used for the
	// remaining-ETA and recommended-next-check fields. Zero means unknown.
	EstimatedTotalSeconds int
}

// AdmissionSnapshot is the bounded admission state exposed to operators. The
// counters are process-lifetime totals while the occupancy fields are sampled
// at the instant this snapshot is read.
type AdmissionSnapshot struct {
	Running                 int                               `json:"running"`
	Queued                  int                               `json:"queued"`
	MaxConcurrentRuns       int                               `json:"maxConcurrentRuns"`
	EffectiveConcurrency    int                               `json:"effectiveConcurrency"`
	ConcurrencyFloor        int                               `json:"concurrencyFloor"`
	ConcurrencyCeiling      int                               `json:"concurrencyCeiling"`
	LastConcurrencyVerdict  string                            `json:"lastConcurrencyVerdict,omitempty"`
	MaxQueuedRuns           int                               `json:"maxQueuedRuns"`
	MaxQueuedRunsPerCaller  int                               `json:"maxQueuedRunsPerCaller"`
	PreviewInFlight         int                               `json:"previewInFlight"`
	MaxPreviewRuns          int                               `json:"maxPreviewRuns"`
	MaxPreviewRunsPerCaller int                               `json:"maxPreviewRunsPerCaller"`
	PreviewRejectedTotal    uint64                            `json:"previewRejectedTotal"`
	QueueRejectedTotal      uint64                            `json:"queueRejectedTotal"`
	ScenarioRejectedTotal   uint64                            `json:"scenarioRejectedTotal"`
	CoalescedTotal          uint64                            `json:"coalescedTotal"`
	FallbackAdmissionsTotal uint64                            `json:"fallbackAdmissionsTotal"`
	PhaseAdmissionsTotal    uint64                            `json:"phaseAdmissionsTotal"`
	SuiteEnvelope           []execution.SuiteEnvelopeEstimate `json:"suiteEnvelope"`
	ShadowDecisions         ShadowDecisionSummary             `json:"shadowDecisions"`
}

type ShadowDecisionSummary struct {
	WouldAdmit uint64 `json:"wouldAdmit"`
	WouldDefer uint64 `json:"wouldDefer"`
	Errors     uint64 `json:"errors"`
}

// New constructs a Manager driving exec, resolving scenario indexes under
// scenariosRoot. Runs execute under a server-lifetime context independent of
// any request.
func New(exec Executor, scenariosRoot string) *Manager {
	base, cancel := context.WithCancel(context.Background())
	ceiling := shared.EnvIntMin("TEST_GENIE_MAX_CONCURRENT_RUNS", defaultMaxConcurrentRuns, 1)
	floor := shared.EnvIntMin("TEST_GENIE_MIN_CONCURRENT_RUNS", defaultMinConcurrentRuns, 1)
	if floor > ceiling {
		log.Printf("TEST_GENIE_MIN_CONCURRENT_RUNS=%d exceeds ceiling=%d; using ceiling for both", floor, ceiling)
		floor = ceiling
	}
	m := &Manager{
		base:                    base,
		cancelBase:              cancel,
		exec:                    exec,
		scenariosRoot:           strings.TrimSpace(scenariosRoot),
		heartbeat:               HeartbeatInterval(),
		abortWait:               abortWaitTimeout,
		maxRunsPerScenario:      shared.EnvIntMin("TEST_GENIE_MAX_RUNS_PER_SCENARIO", defaultMaxRunsPerScenario, 1),
		maxConcurrentRuns:       ceiling,
		minConcurrentRuns:       floor,
		effectiveConcurrent:     ceiling,
		maxQueuedRuns:           shared.EnvIntMin("TEST_GENIE_MAX_QUEUED_RUNS", defaultMaxQueuedRuns, 1),
		maxQueuedPerCaller:      shared.EnvIntMin("TEST_GENIE_MAX_QUEUED_RUNS_PER_CALLER", defaultMaxQueuedPerCaller, 1),
		maxQueuedPerReservation: shared.EnvIntMin("TEST_GENIE_MAX_QUEUED_RUNS_PER_RESERVATION", defaultMaxQueuedPerReservation, 1),
		maxPreviewPerCaller:     shared.EnvIntMin("TEST_GENIE_MAX_PREVIEW_RUNS_PER_CALLER", defaultMaxPreviewPerCaller, 1),
		previewTokens:           make(chan struct{}, shared.EnvIntMin("TEST_GENIE_MAX_PREVIEW_RUNS", defaultMaxPreviewRuns, 1)),
		previewByCaller:         make(map[string]int),
		reservations:            make(map[string]*reservationState),
		runs:                    make(map[string]*activeRun),
	}
	m.wg.Add(1)
	go m.dispatchLoop()
	return m
}

// dispatchLoop periodically rechecks queued runs because not every capacity
// release has a local terminal event. In particular, shared host capacity and
// operator concurrency can change while all locally tracked runs remain live.
func (m *Manager) dispatchLoop() {
	defer m.wg.Done()
	ticker := time.NewTicker(queuedDispatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-m.base.Done():
			return
		case <-ticker.C:
			m.dispatch()
		}
	}
}

// WithArtifactRootResolver makes lifecycle bookkeeping use the same physical
// root as the executor's artifact workspace. Production wires the shared
// artifactpaths authority; tests may retain an isolated source-shaped root.
func (m *Manager) WithArtifactRootResolver(resolve func(string) (string, error)) *Manager {
	if m != nil && resolve != nil {
		m.artifactRoot = resolve
	}
	return m
}

// WithRunClaimReleaser wires the shared capacity ledger's run cleanup into the
// terminal lifecycle. Claims are released before a run is retired or a queued
// successor is promoted.
func (m *Manager) WithRunClaimReleaser(releaser RunClaimReleaser) *Manager {
	if m != nil {
		m.claimReleaser = releaser
	}
	return m
}

// WithSuiteEnvelopeProvider wires measured suite envelopes into admission
// status. Provider failures are omitted from the bounded status response.
func (m *Manager) WithSuiteEnvelopeProvider(provider SuiteEnvelopeProvider) *Manager {
	if m != nil {
		m.suiteEnvelopes = provider
	}
	return m
}

// SetCapacityBroker enables suite-level shadow admission. The verdict is
// released immediately and does not alter the integer admission rule.
func (m *Manager) SetCapacityBroker(broker SuiteCapacityBroker) *Manager {
	if m != nil {
		m.suiteCapacity = broker
	}
	return m
}

// EnableAdaptiveConcurrency activates the floor/ceiling controller after its
// shadow-evidence gate has been accepted. It is intentionally opt-in so the
// Phase 12 probe cannot change scheduling behavior.
func (m *Manager) EnableAdaptiveConcurrency() *Manager {
	if m != nil {
		m.mu.Lock()
		m.adaptiveEnabled = true
		// Start from the safety floor when the evidence gate enables the
		// controller. The controller can earn capacity through three clean
		// grants; it must never inherit an unearned configured ceiling.
		m.effectiveConcurrent = m.minConcurrentRuns
		m.consecutiveGrants = 0
		m.lastConcurrencyVerdict = "enabled at floor"
		m.mu.Unlock()
	}
	return m
}

type SaturatedError struct {
	Limit             string
	Occupancy         int
	ConfiguredLimit   int
	FIFOPosition      int
	RetryAfterSeconds int
}

func (e *SaturatedError) Error() string {
	return fmt.Sprintf("test-genie admission is saturated (%s); retry after an active run advances or completes", e.Limit)
}

// TryAcquirePreview is a non-blocking gate before plan preview. It prevents a
// burst from creating unbounded preview work or waiting goroutines.
func (m *Manager) TryAcquirePreview() (func(), error) {
	return m.TryAcquirePreviewFor("")
}

// TryAcquirePreviewFor applies both the global and caller-specific preview
// bounds. Empty caller identity intentionally uses the shared "anonymous"
// bucket, which fails closed instead of granting unlimited work to callers
// whose transport cannot supply attribution.
func (m *Manager) TryAcquirePreviewFor(caller string) (func(), error) {
	caller = normalizedCaller(caller)
	m.mu.Lock()
	if m.lifecycleClosed {
		m.mu.Unlock()
		return nil, ErrLifecycleAdmissionClosed
	}
	if m.previewByCaller[caller] >= m.maxPreviewPerCaller {
		occupancy := m.previewByCaller[caller]
		limit := m.maxPreviewPerCaller
		m.mu.Unlock()
		atomic.AddUint64(&m.previewRejectedTotal, 1)
		return nil, &SaturatedError{Limit: "caller preview capacity", Occupancy: occupancy, ConfiguredLimit: limit, RetryAfterSeconds: 30}
	}
	select {
	case m.previewTokens <- struct{}{}:
		m.previewByCaller[caller]++
		m.mu.Unlock()
		var once sync.Once
		return func() {
			once.Do(func() {
				m.mu.Lock()
				<-m.previewTokens
				m.previewByCaller[caller]--
				if m.previewByCaller[caller] == 0 {
					delete(m.previewByCaller, caller)
				}
				m.mu.Unlock()
			})
		}, nil
	default:
		occupancy := len(m.previewTokens)
		limit := cap(m.previewTokens)
		m.mu.Unlock()
		atomic.AddUint64(&m.previewRejectedTotal, 1)
		return nil, &SaturatedError{Limit: "preview capacity", Occupancy: occupancy, ConfiguredLimit: limit, RetryAfterSeconds: 30}
	}
}

func normalizedCaller(caller string) string {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		return "anonymous"
	}
	if len(caller) > 128 {
		return caller[:128]
	}
	return caller
}

// AdmissionStatus reports both the configured bounds and their live usage.
// It intentionally contains no request payload or caller data, so it is safe
// to return from an operator-facing endpoint.
func (m *Manager) AdmissionStatus() AdmissionSnapshot {
	m.mu.Lock()
	snapshot := AdmissionSnapshot{
		Running:                 m.runningCountLocked(),
		Queued:                  m.queuedCountLocked(),
		MaxConcurrentRuns:       m.maxConcurrentRuns,
		MaxQueuedRuns:           m.maxQueuedRuns,
		MaxQueuedRunsPerCaller:  m.maxQueuedPerCaller,
		PreviewInFlight:         len(m.previewTokens),
		MaxPreviewRuns:          cap(m.previewTokens),
		MaxPreviewRunsPerCaller: m.maxPreviewPerCaller,
		EffectiveConcurrency:    m.effectiveConcurrent,
		ConcurrencyFloor:        m.minConcurrentRuns,
		ConcurrencyCeiling:      m.maxConcurrentRuns,
		LastConcurrencyVerdict:  m.lastConcurrencyVerdict,
	}
	m.mu.Unlock()
	snapshot.PreviewRejectedTotal = atomic.LoadUint64(&m.previewRejectedTotal)
	snapshot.QueueRejectedTotal = atomic.LoadUint64(&m.queueRejectedTotal)
	snapshot.ScenarioRejectedTotal = atomic.LoadUint64(&m.scenarioRejectedTotal)
	snapshot.CoalescedTotal = atomic.LoadUint64(&m.coalescedTotal)
	snapshot.FallbackAdmissionsTotal = atomic.LoadUint64(&m.fallbackAdmissionsTotal)
	snapshot.PhaseAdmissionsTotal = atomic.LoadUint64(&m.phaseAdmissionsTotal)
	snapshot.ShadowDecisions = ShadowDecisionSummary{
		WouldAdmit: atomic.LoadUint64(&m.shadowWouldAdmit),
		WouldDefer: atomic.LoadUint64(&m.shadowWouldDefer),
		Errors:     atomic.LoadUint64(&m.shadowErrors),
	}
	if snapshot.SuiteEnvelope == nil {
		snapshot.SuiteEnvelope = []execution.SuiteEnvelopeEstimate{}
	}
	if m.suiteEnvelopes != nil {
		if envelopes, err := m.suiteEnvelopes(context.Background()); err == nil {
			snapshot.SuiteEnvelope = envelopes
		}
	}
	if snapshot.SuiteEnvelope == nil {
		snapshot.SuiteEnvelope = []execution.SuiteEnvelopeEstimate{}
	}
	return snapshot
}

// ErrLifecycleAdmissionClosed proves this call did not enter suite preparation.
var ErrLifecycleAdmissionClosed = errors.New("suite admission is closed for lifecycle maintenance")

const lifecycleInventoryLimit = 1024
const lifecycleInventoryTimeout = time.Second

// LifecycleInventory is a bounded, side-effect-free view of actual manager
// work. It does not reconcile historical records or consult external stores.
// Terminal status is insufficient: finalization remains work until done closes.
func (m *Manager) LifecycleInventory(ctx context.Context) (apilifecycle.Inventory, error) {
	unknown := apilifecycle.Inventory{Complete: false, Remaining: -1}
	if m == nil {
		return unknown, errors.New("suite manager inventory is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, lifecycleInventoryTimeout)
	defer cancel()
	if err := lockLifecycleInventory(ctx, &m.mu); err != nil {
		return unknown, err
	}
	defer m.mu.Unlock()
	if m.base == nil || m.base.Err() != nil || m.runs == nil || m.previewTokens == nil || m.lifecycleAdmissions < 0 || m.lifecycleAdmissions > lifecycleInventoryLimit {
		return unknown, errors.New("suite manager inventory is not initialized or exceeds its bound")
	}
	result := apilifecycle.Inventory{Complete: true}
	preview := len(m.previewTokens)
	if preview > lifecycleInventoryLimit {
		return unknown, errors.New("suite preview inventory exceeds its bounded report")
	}
	accounted := 0
	for _, n := range m.previewByCaller {
		if n < 0 {
			return unknown, errors.New("suite preview inventory is inconsistent")
		}
		accounted += n
	}
	if accounted != preview {
		return unknown, errors.New("suite preview inventory is incomplete")
	}
	if m.lifecycleAdmissions > 0 {
		result.Remaining += int32(m.lifecycleAdmissions)
		result.Work = append(result.Work, &commonv1.LifecycleWorkItem{Id: "suite-admissions", Kind: "suite-admission", Status: strconv.Itoa(m.lifecycleAdmissions), PhysicalExecutorPresent: true})
	}
	if preview > 0 {
		result.Remaining += int32(preview)
		result.Work = append(result.Work, &commonv1.LifecycleWorkItem{Id: "planning-previews", Kind: "suite-preview", Status: strconv.Itoa(preview), PhysicalExecutorPresent: true})
	}
	for _, ar := range m.runs {
		if ctx.Err() != nil {
			return unknown, ctx.Err()
		}
		if ar == nil {
			return unknown, errors.New("suite run inventory has a missing owner")
		}
		if err := lockLifecycleInventory(ctx, &ar.mu); err != nil {
			return unknown, err
		}
		status, done, scenario, runID := ar.status, ar.done, ar.scenario, ar.runID
		finished := false
		select {
		case <-done:
			finished = true
		default:
		}
		ar.mu.Unlock()
		if done == nil || scenario == "" || runID == "" {
			return unknown, errors.New("suite run inventory has incomplete identity or completion proof")
		}
		if isTerminal(status) && finished {
			continue
		}
		if finished || (status != sharedruns.StatusQueued && status != sharedruns.StatusInProgress && !isTerminal(status)) {
			return unknown, errors.New("suite run inventory has inconsistent execution state")
		}
		if len(result.Work) >= lifecycleInventoryLimit {
			return unknown, errors.New("suite run inventory exceeds its bounded report")
		}
		if isTerminal(status) {
			status = "finalizing"
		}
		result.Remaining++
		result.Work = append(result.Work, &commonv1.LifecycleWorkItem{Id: scenario + "/" + runID, Kind: "suite-run", Status: status, PhysicalExecutorPresent: status != sharedruns.StatusQueued})
	}
	sort.Slice(result.Work, func(i, j int) bool { return result.Work[i].Id < result.Work[j].Id })
	if err := ctx.Err(); err != nil {
		return unknown, err
	}
	return result, nil
}

// Lifecycle quiescence closes only new admission; it never cancels admitted
// preparation, queued jobs, running executors or their durable finalization.
func (m *Manager) QuiesceLifecycle(ctx context.Context) error {
	return m.setLifecycleAdmission(ctx, true)
}
func (m *Manager) ResumeLifecycle(ctx context.Context) error {
	return m.setLifecycleAdmission(ctx, false)
}
func (m *Manager) setLifecycleAdmission(ctx context.Context, closed bool) error {
	if m == nil {
		return errors.New("suite manager is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, lifecycleInventoryTimeout)
	defer cancel()
	if err := lockLifecycleInventory(ctx, &m.mu); err != nil {
		return err
	}
	defer m.mu.Unlock()
	if m.base == nil || m.base.Err() != nil {
		return errors.New("suite manager has no live admission owner")
	}
	m.lifecycleClosed = closed
	return nil
}

func lockLifecycleInventory(ctx context.Context, mu *sync.Mutex) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if mu.TryLock() {
		if err := ctx.Err(); err != nil {
			mu.Unlock()
			return err
		}
		return nil
	}
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if mu.TryLock() {
				if err := ctx.Err(); err != nil {
					mu.Unlock()
					return err
				}
				return nil
			}
		}
	}
}

// CoalescedRunID performs the cheap identity portion of admission before a
// caller spends a preview token. It preserves identical-request coalescing
// under preview saturation; divergent requests still go through the bounded
// preview path and later full admission.
func (m *Manager) CoalescedRunID(ctx context.Context, req orchestrator.SuiteExecutionRequest) string {
	scenario := strings.TrimSpace(req.ScenarioName)
	key := admissionKey(req)
	authority := authorityKey(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, run := range m.runs {
		if run.scenario == scenario && !isTerminal(run.currentStatus()) && run.admissionKey == key && run.authorityKey == authority {
			atomic.AddUint64(&m.coalescedTotal, 1)
			return run.runID
		}
	}
	return ""
}

// Credentials are never persisted. The digest partitions in-memory coalescing
// by the exact verified credential pair, including an optional operation proof.
func authorityKey(ctx context.Context) string {
	token := provenance.ForwardedIdentityToken(ctx)
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(token + "\x00" + provenance.ForwardedOperationToken(ctx)))
	return hex.EncodeToString(sum[:])
}

// evaluateSuiteAdmission performs the suite-level capacity probe. While the
// adaptive controller is disabled it is a pure shadow and releases its lease;
// once enabled, a granted lease is returned for the run lifecycle.
func (m *Manager) evaluateSuiteAdmission(ctx context.Context, req orchestrator.SuiteExecutionRequest, runID string) suiteAdmissionProbe {
	if m.suiteCapacity == nil || m.suiteEnvelopes == nil {
		return suiteAdmissionProbe{}
	}
	m.mu.Lock()
	running, queued := m.runningCountLocked(), m.queuedCountLocked()
	m.mu.Unlock()
	host := sharedcapacity.HostObservation{}
	if observer, ok := m.suiteCapacity.(SuiteHostObserver); ok {
		if observed, observeErr := observer.ObserveHostState(ctx); observeErr == nil {
			host = observed
		} else {
			log.Printf("suite shadow host observation unavailable for %s: %v", runID, observeErr)
		}
	}
	estimates, err := m.suiteEnvelopes(ctx)
	if err != nil {
		atomic.AddUint64(&m.shadowErrors, 1)
		m.applyShadowVerdict("error")
		m.recordShadowDecision(runID, req, "error", "envelope provider: "+err.Error(), execution.SuiteEnvelopeEstimate{}, running, queued, host)
		return suiteAdmissionProbe{}
	}
	var estimate execution.SuiteEnvelopeEstimate
	for _, candidate := range estimates {
		if candidate.Scenario == strings.TrimSpace(req.ScenarioName) && candidate.Preset == strings.TrimSpace(req.Preset) {
			estimate = candidate
			break
		}
	}
	if !estimate.Reliable {
		m.applyShadowVerdict("unknown")
		m.recordShadowDecision(runID, req, "unknown", "no reliable scenario/preset envelope", estimate, running, queued, host)
		return suiteAdmissionProbe{estimate: estimate}
	}
	owner := sharedcapacity.OwnerIDFor("test-genie", strings.TrimSpace(runID), "suite")
	lease, verdict, err := m.suiteCapacity.Admit(ctx, sharedcapacity.Work{OwnerID: owner, Demand: sharedcapacity.Demand{RAMBytes: estimate.RAMBytes, CPUMilli: estimate.CPUMilli}})
	if err != nil {
		atomic.AddUint64(&m.shadowErrors, 1)
		m.applyShadowVerdict("error")
		m.recordShadowDecision(runID, req, "error", err.Error(), estimate, running, queued, host)
		return suiteAdmissionProbe{estimate: estimate, known: true}
	}
	if strings.Contains(strings.ToLower(verdict.Kind), "grant") || strings.Contains(strings.ToLower(verdict.Kind), "degrad") {
		atomic.AddUint64(&m.shadowWouldAdmit, 1)
		m.applyShadowVerdict("admit")
		m.recordShadowDecision(runID, req, "admit", verdict.Reason, estimate, running, queued, host)
	} else {
		atomic.AddUint64(&m.shadowWouldDefer, 1)
		m.applyShadowVerdict("defer")
		m.recordShadowDecision(runID, req, "defer", verdict.Reason, estimate, running, queued, host)
	}
	m.mu.Lock()
	adaptive := m.adaptiveEnabled
	m.mu.Unlock()
	if !adaptive && lease != nil {
		// Phase 12 shadowing never holds a real claim.
		_ = lease.Release(ctx)
		lease = nil
	}
	return suiteAdmissionProbe{lease: lease, estimate: estimate, known: true}
}

func (m *Manager) applyShadowVerdict(verdict string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.adaptiveEnabled {
		return
	}
	switch verdict {
	case "admit":
		m.consecutiveGrants++
		if m.consecutiveGrants >= 3 && m.effectiveConcurrent < m.maxConcurrentRuns {
			m.effectiveConcurrent++
			m.consecutiveGrants = 0
		}
		m.lastConcurrencyVerdict = verdict
	case "defer":
		m.consecutiveGrants = 0
		m.effectiveConcurrent = m.minConcurrentRuns
		m.lastConcurrencyVerdict = verdict
	case "unknown", "error":
		m.lastConcurrencyVerdict = verdict
	}
}

type shadowDecision struct {
	Kind                string    `json:"kind"`
	RunID               string    `json:"runId"`
	Scenario            string    `json:"scenario"`
	Preset              string    `json:"preset,omitempty"`
	Decision            string    `json:"decision"`
	Reason              string    `json:"reason,omitempty"`
	RAMBytes            int64     `json:"ramBytes,omitempty"`
	CPUMilli            int64     `json:"cpuMilli,omitempty"`
	Reliable            bool      `json:"reliable"`
	Running             int       `json:"running"`
	Queued              int       `json:"queued"`
	AvailableRAMBytes   uint64    `json:"availableRamBytes"`
	Load1               float64   `json:"load1"`
	SwapUsedPercent     float64   `json:"swapUsedPercent"`
	TerminalStatus      string    `json:"terminalStatus,omitempty"`
	TerminalVerdict     string    `json:"terminalVerdict,omitempty"`
	WallClockSeconds    float64   `json:"wallClockSeconds"`
	WarningCount        int       `json:"warningCount"`
	PeakSwapUsedPercent float64   `json:"peakSwapUsedPercent"`
	RecordedAt          time.Time `json:"recordedAt"`
}

func (m *Manager) recordShadowDecision(runID string, req orchestrator.SuiteExecutionRequest, decision, reason string, estimate execution.SuiteEnvelopeEstimate, running, queued int, host sharedcapacity.HostObservation) {
	m.appendShadowRecord(shadowDecision{
		Kind: "decision", RunID: runID, Scenario: req.ScenarioName, Preset: req.Preset,
		Decision: decision, Reason: reason, RAMBytes: estimate.RAMBytes, CPUMilli: estimate.CPUMilli,
		Reliable: estimate.Reliable, Running: running, Queued: queued,
		AvailableRAMBytes: host.AvailableRAMBytes, Load1: host.Load1, SwapUsedPercent: host.SwapUsedPercent,
		RecordedAt: time.Now().UTC(),
	})
}

func (m *Manager) appendShadowRecord(record shadowDecision) {
	root, err := m.resolveArtifactRoot("test-genie")
	if err != nil {
		return
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return
	}
	data, err := json.Marshal(record)
	if err != nil {
		return
	}
	file, err := os.OpenFile(filepath.Join(root, "shadow-admission.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(data, '\n'))
}

func runKey(scenario, runID string) string { return scenario + "\x00" + runID }

// admissionKey is the deterministic execution identity of a run request: two
// requests with the same key execute the same phases against the same admitted
// inputs, so a second one can ride the first instead of stacking a duplicate
// suite. Baseline names and collection reservations are deliberately NOT part
// of it. They describe evidence destinations and admission fairness, not work
// performed by the producer. FailFast/diagnostics are excluded for the same
// reason.
func admissionKey(req orchestrator.SuiteExecutionRequest) string {
	phases := append([]string(nil), req.Phases...)
	sort.Strings(phases)
	skip := append([]string(nil), req.Skip...)
	sort.Strings(skip)
	parts := []string{
		"scenario=" + strings.TrimSpace(req.ScenarioName),
		"preset=" + strings.TrimSpace(req.Preset),
		"capture=" + strings.TrimSpace(req.CaptureProfile),
		"phases=" + strings.Join(phases, ","),
		"skip=" + strings.Join(skip, ","),
		"scenarioPath=" + strings.TrimSpace(req.ScenarioPath),
		"logicalRepoRoot=" + strings.TrimSpace(req.LogicalRepoRoot),
		"logicalScenarioRelPath=" + strings.TrimSpace(req.LogicalScenarioRelPath),
		"tree=" + strings.TrimSpace(req.AdmissionTreeDigest),
		"phaseSet=" + strings.TrimSpace(req.AdmissionPhaseSetDigest),
		"descriptor=" + strings.TrimSpace(req.AdmissionDescriptorDigest),
		"config=" + strings.TrimSpace(req.AdmissionConfigurationDigest),
		"evidenceProducer=" + strings.TrimSpace(req.EvidenceProductionIntentDigest),
		fmt.Sprintf("gateQuality=%t", req.RequireGateQuality),
	}
	if identity := req.ReleaseIdentity; identity != nil {
		targets := append([]string(nil), identity.Targets...)
		sort.Strings(targets)
		parts = append(parts,
			"releaseProfile="+strings.TrimSpace(identity.ProfileID),
			"releaseCommit="+strings.TrimSpace(identity.CandidateCommit),
			"releaseArtifact="+strings.TrimSpace(identity.ArtifactDigest),
			"releaseTargets="+strings.Join(targets, ","),
			"releaseChannel="+strings.TrimSpace(identity.Channel),
			fmt.Sprintf("releasePolicy=%d", identity.PolicyVersion),
			"releaseCandidate="+strings.TrimSpace(identity.CandidateID),
			"releaseDestination="+strings.TrimSpace(identity.DestinationRevisionID),
			fmt.Sprintf("releaseEpoch=%d", identity.AuthorizationEpoch),
			"releasePredecessor="+strings.TrimSpace(identity.PredecessorRunID),
		)
	}
	return strings.Join(parts, "\x1f")
}

// StartResult reports the outcome of an admitted run.
type StartResult struct {
	// RunID is the run to observe — the freshly-started run, or the in-flight
	// run a coalesced request attached to.
	RunID string
	// Coalesced is true when the request matched an already-in-flight run of the
	// same scenario+key and rode it instead of starting a second suite.
	Coalesced bool
}

// BusyError is returned when a DIVERGENT run (different key) is requested for a
// scenario that already has the maximum in-progress runs. It carries the
// in-flight run so callers can render wait/abort guidance without parsing
// strings. StartRun maps it to connect.CodeFailedPrecondition.
type BusyError struct {
	Scenario string
	RunID    string
	Preset   string
}

func (e *BusyError) Error() string {
	preset := e.Preset
	if preset == "" {
		preset = "(default)"
	}
	return fmt.Sprintf("scenario %s already has an in-progress run %s (preset %s); wait for it or abort it before starting a different run", e.Scenario, e.RunID, preset)
}

// currentStatus reads the run's status under its own lock. Safe to call while
// holding the manager lock (lock order is always m.mu → ar.mu).
func (ar *activeRun) currentStatus() string {
	ar.mu.Lock()
	defer ar.mu.Unlock()
	return ar.status
}

func (m *Manager) lookup(scenario, runID string) *activeRun {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runs[runKey(scenario, runID)]
}

// Start admits a run under the one-run-per-scenario invariant, registers it, and
// drives it in a server-lifetime goroutine, returning a StartResult
// synchronously. The run survives cancellation of the request that initiated it.
//
// Admission (atomic under m.mu — scan + decide + insert, so two concurrent
// Starts cannot both miss):
//   - an identical in-flight request (same admissionKey) COALESCES onto the
//     existing run (StartResult.Coalesced=true); no second suite is driven.
//   - a divergent request, when the scenario is already at its in-progress cap,
//     is REJECTED with *BusyError carrying the in-flight run id + preset.
//   - otherwise a fresh run is minted, registered, and driven.
//
// Terminal runs lingering within retireGrace are ignored: a just-finished run
// never blocks or coalesces a fresh start.
// AdmissionRefusedError proves this Start call did not launch an executor. It
// does not prove that an earlier call with the same ID never launched one.
type AdmissionRefusedError struct{ Cause error }

func (e *AdmissionRefusedError) Error() string { return e.Cause.Error() }
func (e *AdmissionRefusedError) Unwrap() error { return e.Cause }

func (m *Manager) Start(opts StartOptions) (result StartResult, err error) {
	defer func() {
		if err != nil {
			err = &AdmissionRefusedError{Cause: err}
		}
	}()
	scenario := strings.TrimSpace(opts.Input.Request.ScenarioName)
	if scenario == "" {
		return StartResult{}, fmt.Errorf("scenarioName is required")
	}
	// Cover preparation before the run enters m.runs, including callers that
	// are not HTTP requests. A ticket admitted before lifecycle closure may
	// finish naturally; no new ticket is granted after closure.
	m.mu.Lock()
	if m.lifecycleClosed {
		m.mu.Unlock()
		return StartResult{}, ErrLifecycleAdmissionClosed
	}
	m.lifecycleAdmissions++
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.lifecycleAdmissions--
		m.mu.Unlock()
	}()
	artifactRoot, err := m.pinArtifactRoot(scenario)
	if err != nil {
		return StartResult{}, fmt.Errorf("resolve artifact root for admission %s: %w", scenario, err)
	}
	opts.Input.ArtifactRoot = artifactRoot
	runID := strings.TrimSpace(opts.Input.Request.RunID)
	explicitRunID := runID != ""
	if runID == "" {
		runID = sharedruns.NewRunID()
	}
	opts.Input.Request.RunID = runID
	evidenceProducer := opts.Input.EvidenceProducer != nil
	if evidenceProducer {
		if err := m.prepareEvidenceProducerInput(&opts.Input, scenario); err != nil {
			return StartResult{}, err
		}
	}
	intentDigest := suiteIntentDigest(opts.Input.Request)
	preset := strings.TrimSpace(opts.Input.Request.Preset)
	key := admissionKey(opts.Input.Request)
	caller := normalizedCaller(opts.Caller)

	now := time.Now().UTC()
	ar := &activeRun{
		runID:                  runID,
		scenario:               scenario,
		artifactRoot:           artifactRoot,
		preset:                 preset,
		admissionKey:           key,
		authorityKey:           authorityKey(opts.Initiator),
		caller:                 caller,
		resources:              exclusiveResources(opts.Input.Request.AdmissionResources),
		reservationID:          strings.TrimSpace(opts.Input.Request.CollectionReservationID),
		reservationMemberCount: opts.Input.Request.CollectionReservationMemberCount,
		requestedAt:            now,
		startedAt:              now,
		bc:                     newBroadcaster(),
		done:                   make(chan struct{}),
		status:                 sharedruns.StatusInProgress,
		lastEventAt:            now,
		etaTotal:               opts.EstimatedTotalSeconds,
	}
	verifiedRunCtx := provenance.CarryVerifiedIdentity(m.base, opts.Initiator)
	verifiedRunCtx = browsergrant.CarryVerifiedReceipt(verifiedRunCtx, opts.Initiator)
	runCtx, cancel := context.WithCancel(verifiedRunCtx)
	ar.cancel = cancel
	ar.runCtx = runCtx
	ar.input = opts.Input
	// Stamp the request time on BOTH admission paths. A run that starts
	// immediately reports a queue wait of zero, which is true; a run that waits
	// has this value re-attached by the dispatcher when its slot opens.
	ar.input.Request.RequestedAt = now
	if !evidenceProducer {
		probe := m.evaluateSuiteAdmission(runCtx, ar.input.Request, runID)
		ar.suiteLease, ar.suiteEstimate, ar.suiteEstimateKnown = probe.lease, probe.estimate, probe.known
		m.observeShadowSwap(ar, runCtx)
	}

	m.mu.Lock()
	if explicitRunID {
		if existing := m.runs[runKey(scenario, runID)]; existing != nil && !isTerminal(existing.currentStatus()) && existing.authorityKey != ar.authorityKey {
			m.mu.Unlock()
			cancel()
			m.releaseSuiteLease(ar.suiteLease)
			return StartResult{}, fmt.Errorf("explicit run %s has different initiating authority", runID)
		}
		prior, findErr := sharedruns.NewIndex(artifactRoot).Find(runID)
		if findErr == nil {
			if prior.AdmissionIntentDigest == "" || prior.AdmissionIntentDigest != intentDigest {
				m.mu.Unlock()
				cancel()
				m.releaseSuiteLease(ar.suiteLease)
				return StartResult{}, fmt.Errorf("explicit run %s has unknown or conflicting admission intent", runID)
			}
			m.mu.Unlock()
			cancel()
			m.releaseSuiteLease(ar.suiteLease)
			return StartResult{RunID: runID, Coalesced: true}, nil
		}
		if !errors.Is(findErr, sharedruns.ErrRunNotFound) {
			m.mu.Unlock()
			cancel()
			m.releaseSuiteLease(ar.suiteLease)
			return StartResult{}, fmt.Errorf("read explicit run admission %s: %w", runID, findErr)
		}
	}
	// Enumerate in-progress runs of this scenario (ignoring terminal lingerers).
	// Queued runs count as in-flight: a scenario may hold at most one pending OR
	// running run, so the per-scenario serialization invariant holds end to end.
	var inFlight []*activeRun
	for _, other := range m.runs {
		if other.scenario != scenario {
			continue
		}
		if isTerminal(other.currentStatus()) {
			continue
		}
		inFlight = append(inFlight, other)
	}
	// Coalesce onto an identical in-flight request.
	for _, other := range inFlight {
		if other.admissionKey == key && other.authorityKey == ar.authorityKey && (!explicitRunID || other.runID == runID) {
			m.mu.Unlock()
			cancel()
			atomic.AddUint64(&m.coalescedTotal, 1)
			return StartResult{RunID: other.runID, Coalesced: true}, nil
		}
	}
	// Reject a divergent request once the scenario is at its in-progress cap.
	if len(inFlight) >= m.maxRunsPerScenario {
		busy := oldestRun(inFlight)
		m.mu.Unlock()
		cancel()
		atomic.AddUint64(&m.scenarioRejectedTotal, 1)
		return StartResult{}, &BusyError{Scenario: scenario, RunID: busy.runID, Preset: busy.preset}
	}
	// Defensive: an explicitly pre-minted run id must be unique.
	if _, exists := m.runs[runKey(scenario, runID)]; exists {
		m.mu.Unlock()
		cancel()
		return StartResult{}, fmt.Errorf("run %s is already active", runID)
	}
	m.expireReservationsLocked(now)
	// Global concurrency gate: if the host is already running the maximum number
	// of suites (across ALL scenarios, including the background fleet sweep),
	// admit this one as queued rather than rejecting it. The dispatcher promotes
	// it FIFO when a slot frees. Otherwise it starts immediately.
	queued := m.runningCountLocked() >= m.concurrencyLimitLocked() || m.resourceConflictLocked(ar, nil)
	if queued && m.queuedCountLocked() >= m.maxQueuedRuns {
		occupancy := m.queuedCountLocked()
		limit := m.maxQueuedRuns
		m.mu.Unlock()
		cancel()
		atomic.AddUint64(&m.queueRejectedTotal, 1)
		return StartResult{}, &SaturatedError{Limit: "queued run capacity", Occupancy: occupancy, ConfiguredLimit: limit, FIFOPosition: occupancy + 1, RetryAfterSeconds: 30}
	}
	if queued {
		reservation := strings.TrimSpace(ar.reservationID)
		if reservation != "" {
			occupancy := m.queuedCountForReservationLocked(reservation)
			if occupancy >= m.maxQueuedPerReservation {
				m.mu.Unlock()
				cancel()
				atomic.AddUint64(&m.queueRejectedTotal, 1)
				return StartResult{}, &SaturatedError{Limit: "reservation queued run capacity", Occupancy: occupancy, ConfiguredLimit: m.maxQueuedPerReservation, FIFOPosition: occupancy + 1, RetryAfterSeconds: 30}
			}
		} else if occupancy := m.queuedCountForCallerLocked(caller); occupancy >= m.maxQueuedPerCaller {
			m.mu.Unlock()
			cancel()
			atomic.AddUint64(&m.queueRejectedTotal, 1)
			return StartResult{}, &SaturatedError{Limit: "caller queued run capacity", Occupancy: occupancy, ConfiguredLimit: m.maxQueuedPerCaller, FIFOPosition: occupancy + 1, RetryAfterSeconds: 30}
		}
	}
	var retentionLeaseOwner string
	if ar.input.Request.RetainForEvidence {
		retentionLeaseOwner = "test-genie:evidence:" + runID
		reason := strings.TrimSpace(ar.input.Request.RetentionReason)
		if reason == "" {
			reason = "server-owned calibration/evidence run"
		}
		if _, err := sharedruns.NewPinLeaseStore(artifactRoot).Grant(
			runID, retentionLeaseOwner, reason, sharedruns.DefaultPinLeaseTTL, now,
		); err != nil {
			lease := ar.suiteLease
			ar.suiteLease = nil
			m.mu.Unlock()
			cancel()
			m.releaseSuiteLease(lease)
			return StartResult{}, fmt.Errorf("grant evidence retention lease for %s: %w", runID, err)
		}
	}
	if ar.reservationID != "" {
		reservation := m.reservations[ar.reservationID]
		if reservation == nil {
			reservation = &reservationState{declaredMembers: ar.reservationMemberCount, createdAt: now, lastActivityAt: now}
			m.reservations[ar.reservationID] = reservation
		} else {
			reservation.lastActivityAt = now
			if ar.reservationMemberCount > 0 && reservation.declaredMembers == 0 {
				reservation.declaredMembers = ar.reservationMemberCount
			}
		}
	}
	if queued {
		ar.setStatus(sharedruns.StatusQueued)
	}
	m.runs[runKey(scenario, runID)] = ar

	// Persist admission before publishing the handle or starting the executor.
	// Immediate runs need the same boundary as queued runs: planning can fail
	// before the orchestrator writes its richer in-progress record, and a caller
	// must never receive a run id that is absent from the canonical index.
	status := sharedruns.StatusInProgress
	if queued {
		status = sharedruns.StatusQueued
	}
	record := sharedruns.RunRecord{
		RunID:                    runID,
		Scenario:                 scenario,
		AdmissionIntentDigest:    intentDigest,
		StartedAt:                now,
		Status:                   status,
		Preset:                   preset,
		CaptureProfile:           strings.TrimSpace(ar.input.Request.CaptureProfile),
		PlannedPhases:            append([]string(nil), ar.input.Request.ResolvedPhases...),
		PhaseSetDigest:           strings.TrimSpace(ar.input.Request.AdmissionPhaseSetDigest),
		DescriptorSnapshotDigest: strings.TrimSpace(ar.input.Request.AdmissionDescriptorDigest),
		TreeDigest:               strings.TrimSpace(ar.input.Request.AdmissionTreeDigest),
	}
	index := sharedruns.NewIndex(artifactRoot)
	var persistErr error
	if explicitRunID {
		prior, created, err := index.AdmitExplicit(record)
		if err != nil {
			persistErr = err
		} else if !created {
			if prior.AdmissionIntentDigest != intentDigest {
				persistErr = fmt.Errorf("explicit run %s has unknown or conflicting admission intent", runID)
			} else {
				delete(m.runs, runKey(scenario, runID))
				lease := ar.suiteLease
				ar.suiteLease = nil
				m.mu.Unlock()
				cancel()
				m.releaseSuiteLease(lease)
				return StartResult{RunID: runID, Coalesced: true}, nil
			}
		}
	} else {
		persistErr = index.Append(record)
	}
	if persistErr != nil {
		if retentionLeaseOwner != "" {
			_ = sharedruns.NewPinLeaseStore(artifactRoot).Revoke(runID, retentionLeaseOwner)
		}
		delete(m.runs, runKey(scenario, runID))
		lease := ar.suiteLease
		ar.suiteLease = nil
		m.mu.Unlock()
		cancel()
		m.releaseSuiteLease(lease)
		return StartResult{}, fmt.Errorf("persist admitted run %s/%s: %w", scenario, runID, persistErr)
	}
	m.mu.Unlock()

	if queued {
		m.releaseSuiteLease(ar.suiteLease)
		ar.suiteLease = nil
		ar.bc.publish(Event{Kind: EventRunQueued, RunID: runID, Scenario: scenario, Preset: preset})
		return StartResult{RunID: runID}, nil
	}

	// run_started boundary so a follower subscribing immediately learns the id.
	ar.bc.publish(Event{Kind: EventRunStarted, RunID: runID, Scenario: scenario, Preset: preset})

	m.wg.Add(1)
	go m.drive(runCtx, ar, opts.Input)
	return StartResult{RunID: runID}, nil
}

func (m *Manager) prepareEvidenceProducerInput(input *execution.SuiteExecutionInput, scenario string) error {
	if input == nil || input.EvidenceProducer == nil {
		return errors.New("pinned evidence producer input is required")
	}
	if input.EvidenceProducer.DescriptorDigest == "" || input.EvidenceProducer.SourceIdentity == "" {
		return fmt.Errorf("pinned evidence producer identity is incomplete")
	}
	pinBytes, _ := json.Marshal(input.EvidenceProducer)
	pinDigest := sha256.Sum256(pinBytes)
	input.Request.EvidenceProductionIntentDigest = fmt.Sprintf("sha256:%x", pinDigest)
	if strings.TrimSpace(input.ArtifactRoot) == "" {
		root, err := m.resolveArtifactRoot(scenario)
		if err != nil {
			return fmt.Errorf("resolve evidence producer artifact root: %w", err)
		}
		input.ArtifactRoot = root
	}
	return nil
}

// AbortEvidenceProducer uses the same pinned command and run identity as
// Start. When the run has not reached the manager yet, the shared run index
// records an admission-bound abort fence so a late Start coalesces without
// executing effects.
func (m *Manager) AbortEvidenceProducer(ctx context.Context, opts StartOptions) (LiveStatus, error) {
	scenario := strings.TrimSpace(opts.Input.Request.ScenarioName)
	runID := strings.TrimSpace(opts.Input.Request.RunID)
	if scenario == "" || runID == "" {
		return LiveStatus{}, errors.New("evidence producer abort requires scenario and explicit run id")
	}
	if opts.Input.EvidenceProducer == nil {
		return LiveStatus{}, errors.New("evidence producer abort requires pinned input")
	}
	key := runKey(scenario, runID)
	artifactRoot := ""
	m.mu.Lock()
	if active := m.runs[key]; active != nil && strings.TrimSpace(active.artifactRoot) != "" {
		artifactRoot = active.artifactRoot
	}
	m.mu.Unlock()
	if strings.TrimSpace(artifactRoot) == "" {
		var err error
		artifactRoot, err = m.pinArtifactRoot(scenario)
		if err != nil {
			return LiveStatus{}, fmt.Errorf("resolve artifact root for evidence producer abort: %w", err)
		}
	}
	opts.Input.ArtifactRoot = artifactRoot
	if err := m.prepareEvidenceProducerInput(&opts.Input, scenario); err != nil {
		return LiveStatus{}, err
	}
	digest := suiteIntentDigest(opts.Input.Request)
	m.mu.Lock()
	if active := m.runs[key]; active != nil {
		if suiteIntentDigest(active.input.Request) != digest {
			m.mu.Unlock()
			return LiveStatus{}, fmt.Errorf("evidence producer run %s admission identity conflicts with abort", runID)
		}
		m.mu.Unlock()
		return m.Abort(ctx, scenario, runID)
	}
	now := time.Now().UTC()
	fenced, err := sharedruns.NewIndex(artifactRoot).FenceExplicitAbort(sharedruns.RunRecord{
		RunID: runID, Scenario: scenario, AdmissionIntentDigest: digest,
		StartedAt: now, CompletedAt: now, Status: sharedruns.StatusAborted,
		Preset:                   strings.TrimSpace(opts.Input.Request.Preset),
		CaptureProfile:           strings.TrimSpace(opts.Input.Request.CaptureProfile),
		PlannedPhases:            append([]string(nil), opts.Input.Request.ResolvedPhases...),
		PhaseSetDigest:           strings.TrimSpace(opts.Input.Request.AdmissionPhaseSetDigest),
		DescriptorSnapshotDigest: strings.TrimSpace(opts.Input.Request.AdmissionDescriptorDigest),
		TreeDigest:               strings.TrimSpace(opts.Input.Request.AdmissionTreeDigest),
	})
	m.mu.Unlock()
	if err != nil {
		return LiveStatus{}, fmt.Errorf("persist evidence producer abort fence: %w", err)
	}
	return LiveStatus{RunID: runID, Scenario: scenario, Status: fenced.Status}, nil
}

func suiteIntentDigest(req orchestrator.SuiteExecutionRequest) string {
	req.RunID = ""
	req.RequestedAt = time.Time{}
	req.AdmissionQueued = false
	data, _ := json.Marshal(req)
	digest := sha256.Sum256(data)
	return fmt.Sprintf("sha256:%x", digest)
}

func (m *Manager) releaseSuiteLease(lease sharedcapacity.RenewableLease) {
	if lease == nil {
		return
	}
	if err := lease.Release(context.Background()); err != nil {
		log.Printf("suite capacity lease cleanup failed: %v", err)
	}
}

// runningCountLocked returns the number of runs currently executing (status
// in_progress). Queued and terminal-lingering runs are excluded. Caller holds
// m.mu.
func (m *Manager) runningCountLocked() int {
	n := 0
	for _, ar := range m.runs {
		if ar.currentStatus() == sharedruns.StatusInProgress {
			n++
		}
	}
	return n
}

func (m *Manager) concurrencyLimitLocked() int {
	limit := m.effectiveConcurrent
	if limit <= 0 {
		limit = m.maxConcurrentRuns
	}
	// Tests and legacy embedders may adjust the operator ceiling after New;
	// never let a stale effective value exceed that hard safety bound.
	if m.maxConcurrentRuns > 0 && limit > m.maxConcurrentRuns {
		limit = m.maxConcurrentRuns
	}
	return limit
}

func (m *Manager) queuedCountLocked() int {
	n := 0
	for _, ar := range m.runs {
		if ar.currentStatus() == sharedruns.StatusQueued {
			n++
		}
	}
	return n
}

func (m *Manager) queuedCountForCallerLocked(caller string) int {
	n := 0
	for _, ar := range m.runs {
		if ar.caller == caller && ar.currentStatus() == sharedruns.StatusQueued {
			n++
		}
	}
	return n
}

func (m *Manager) queuedCountForReservationLocked(reservation string) int {
	n := 0
	for _, ar := range m.runs {
		if ar.reservationID == reservation && ar.currentStatus() == sharedruns.StatusQueued {
			n++
		}
	}
	return n
}

func (m *Manager) expireReservationsLocked(now time.Time) {
	for id, reservation := range m.reservations {
		if now.Sub(reservation.lastActivityAt) >= reservationTTL {
			delete(m.reservations, id)
		}
	}
}

// finishReservationLocked accounts for one terminal member. A declared
// collection reservation is removed as soon as all declared members finish;
// otherwise it remains available for deferred members and is bounded by TTL.
func (m *Manager) finishReservationLocked(ar *activeRun, now time.Time) {
	if ar == nil || ar.reservationID == "" {
		return
	}
	reservation := m.reservations[ar.reservationID]
	if reservation == nil {
		return
	}
	reservation.terminalMembers++
	reservation.lastActivityAt = now
	if reservation.declaredMembers > 0 && reservation.terminalMembers >= reservation.declaredMembers {
		delete(m.reservations, ar.reservationID)
	}
}

// setStatus updates the run status under the run lock.
func (ar *activeRun) setStatus(status string) {
	ar.mu.Lock()
	ar.status = status
	ar.mu.Unlock()
}

// dispatch promotes queued runs to in_progress while global slots are free,
// oldest-first (FIFO). A queued run's scenario never has a concurrent running
// run (the per-scenario cap is enforced at admission), so promotion cannot
// violate the per-scenario invariant. Drives are started outside the lock to
// preserve the m.mu -> ar.mu lock order. Called whenever a slot may have freed
// (a run reached a terminal state).
func (m *Manager) dispatch() {
	m.mu.Lock()
	var toStart []*activeRun
	for m.runningCountLocked()+len(toStart) < m.concurrencyLimitLocked() {
		next := m.oldestQueuedLocked(toStart)
		if next == nil {
			break
		}
		next.mu.Lock()
		next.status = sharedruns.StatusInProgress
		// The admission preview may be much older than the slot that just
		// opened. Tell the orchestrator that this request waited so it can
		// rebase once against the current plan instead of executing a stale
		// adaptive selection or failing before durable phase evidence exists.
		next.input.Request.AdmissionQueued = true
		// Re-stamp so elapsed/ETA measure execution, not the time spent queued.
		// requestedAt is deliberately left alone: it is the only record of how
		// long this run waited, and re-stamping it here is what used to make
		// queue latency unmeasurable.
		next.startedAt = time.Now().UTC()
		next.lastEventAt = next.startedAt
		next.input.Request.RequestedAt = next.requestedAt
		next.mu.Unlock()
		toStart = append(toStart, next)
	}
	m.mu.Unlock()

	for _, ar := range toStart {
		m.acquireQueuedSuiteLease(ar)
		ar.bc.publish(Event{Kind: EventRunStarted, RunID: ar.runID, Scenario: ar.scenario, Preset: ar.preset})
		m.wg.Add(1)
		ar.mu.Lock()
		input := ar.input
		ar.mu.Unlock()
		go m.drive(ar.runCtx, ar, input)
	}
}

func (m *Manager) acquireQueuedSuiteLease(ar *activeRun) {
	m.mu.Lock()
	adaptive := m.adaptiveEnabled
	broker := m.suiteCapacity
	m.mu.Unlock()
	if !adaptive || broker == nil {
		return
	}
	ar.mu.Lock()
	estimate, known := ar.suiteEstimate, ar.suiteEstimateKnown
	ar.mu.Unlock()
	if !known || !estimate.Reliable {
		return
	}
	lease, verdict, err := broker.Admit(ar.runCtx, sharedcapacity.Work{OwnerID: sharedcapacity.OwnerIDFor("test-genie", ar.runID, "suite"), Demand: sharedcapacity.Demand{RAMBytes: estimate.RAMBytes, CPUMilli: estimate.CPUMilli}})
	if err != nil {
		log.Printf("queued suite capacity reacquisition failed for %s: %v", ar.runID, err)
		return
	}
	if lease == nil || !(strings.Contains(strings.ToLower(verdict.Kind), "grant") || strings.Contains(strings.ToLower(verdict.Kind), "degrad")) {
		return
	}
	ar.mu.Lock()
	ar.suiteLease = lease
	ar.mu.Unlock()
}

// oldestQueuedLocked returns the earliest-started run still in StatusQueued that
// is not already selected for promotion this pass, or nil. Caller holds m.mu.
func (m *Manager) oldestQueuedLocked(exclude []*activeRun) *activeRun {
	var oldest *activeRun
	for _, ar := range m.runs {
		if ar.currentStatus() != sharedruns.StatusQueued {
			continue
		}
		if containsRun(exclude, ar) {
			continue
		}
		if m.resourceConflictLocked(ar, exclude) {
			continue
		}
		if oldest == nil || ar.startedAt.Before(oldest.startedAt) {
			oldest = ar
		}
	}
	return oldest
}

// Admission resources are opaque scheduler identities. The orchestrator does
// not know which scenario or provider owns one; a declared identity simply
// prevents overlapping runs from sharing it.
func exclusiveResources(resources []string) []string {
	seen := make(map[string]struct{}, len(resources))
	out := make([]string, 0, len(resources))
	for _, resource := range resources {
		resource = strings.TrimSpace(resource)
		if resource == "" {
			continue
		}
		if _, exists := seen[resource]; exists {
			continue
		}
		seen[resource] = struct{}{}
		out = append(out, resource)
	}
	return out
}

func (m *Manager) resourceConflictLocked(candidate *activeRun, additional []*activeRun) bool {
	if candidate == nil || len(candidate.resources) == 0 {
		return false
	}
	for _, other := range m.runs {
		if other == candidate || other.currentStatus() != sharedruns.StatusInProgress {
			continue
		}
		if resourcesOverlap(candidate.resources, other.resources) {
			return true
		}
	}
	for _, other := range additional {
		if other != nil && resourcesOverlap(candidate.resources, other.resources) {
			return true
		}
	}
	return false
}

func resourcesOverlap(left, right []string) bool {
	for _, a := range left {
		for _, b := range right {
			if strings.EqualFold(a, b) {
				return true
			}
		}
	}
	return false
}

func containsRun(runs []*activeRun, target *activeRun) bool {
	for _, ar := range runs {
		if ar == target {
			return true
		}
	}
	return false
}

// oldestRun returns the earliest-started run in a non-empty slice (the one a
// busy-rejection points the caller at to wait on or abort).
func oldestRun(runs []*activeRun) *activeRun {
	oldest := runs[0]
	for _, ar := range runs[1:] {
		if ar.startedAt.Before(oldest.startedAt) {
			oldest = ar
		}
	}
	return oldest
}

// drive runs the suite to completion, fanning events to followers, then writes
// the terminal boundary and retires the run from the registry.
func (m *Manager) drive(ctx context.Context, ar *activeRun, input execution.SuiteExecutionInput) {
	defer m.wg.Done()
	defer close(ar.done)

	stopHB := make(chan struct{})
	go m.heartbeatLoop(ar, stopHB)

	// The suite lease is renewed for exactly as long as the suite executes. A
	// lease that cannot be renewed cancels the suite and fails the run with the
	// reason; it is never a user abort.
	execCtx, suiteScope := m.maintainSuiteLease(ctx, ar)
	result, err := m.exec.ExecuteWithEvents(execCtx, input, func(ev orchestrator.ExecutionEvent) {
		m.onOrchestratorEvent(ar, ev)
	})
	close(stopHB)
	if suiteScope != nil {
		suiteScope.StopRenew()
		if lost := suiteScope.Lost(); lost != nil {
			err = errors.Join(err, fmt.Errorf("suite capacity lease lost: %w", lost))
		}
	}
	if result != nil {
		// Executor output is borrowed immutable data. Failure/abort settlement
		// must not mutate a result reused by another concurrent execution.
		owned := *result
		owned.Warnings = append([]string(nil), result.Warnings...)
		result = &owned
	}
	if err != nil {
		result = m.terminalFailureResult(result, ar, err)
	}

	aborted := ctx.Err() != nil
	// ExecuteWithEvents may return rich observations, findings, and diagnostic
	// payloads. The manager only needs a terminal summary during retireGrace;
	// canonical detail has already been persisted by the orchestrator. Never
	// retain the full executor result in the live registry.
	compactResult := orchestrator.CompactTerminalSnapshot(result)
	if result != nil {
		atomic.AddUint64(&m.fallbackAdmissionsTotal, uint64(result.SchedulerEstimatedAdmissions))
		atomic.AddUint64(&m.phaseAdmissionsTotal, uint64(result.SchedulerPhaseAdmissions))
	}

	ar.mu.Lock()
	ar.result = compactResult
	ar.err = err
	switch {
	case aborted:
		ar.status = sharedruns.StatusAborted
	case err != nil:
		ar.status = sharedruns.StatusFailed
	case result != nil && !result.Success:
		ar.status = sharedruns.StatusFailed
	default:
		ar.status = sharedruns.StatusPassed
	}
	status := ar.status
	elapsed := time.Since(ar.startedAt).Seconds()
	ar.mu.Unlock()
	if m.suiteCapacity != nil && m.suiteEnvelopes != nil {
		terminalVerdict := ""
		if result != nil {
			terminalVerdict = result.Verdict
		}
		if terminalVerdict == "" {
			terminalVerdict = string(status)
		}
		m.appendShadowRecord(shadowDecision{
			Kind: "outcome", RunID: ar.runID, Scenario: ar.scenario, Preset: ar.preset,
			TerminalStatus: status, WallClockSeconds: elapsed,
			TerminalVerdict: terminalVerdict,
			WarningCount:    warningCount(result), PeakSwapUsedPercent: ar.shadowSwapPeak,
			RecordedAt: time.Now().UTC(),
		})
	}
	if suiteScope != nil {
		if releaseErr := suiteScope.Release(context.Background()); releaseErr != nil {
			log.Printf("suite capacity lease cleanup failed: %v", releaseErr)
		}
	}

	if aborted {
		// The orchestrator's finalize wrote passed/failed from partial results;
		// override the durable record to aborted (the explicit terminal state).
		m.markIndexAborted(ar.scenario, ar.runID, result)
	} else {
		// Reconcile the durable record to the terminal outcome. Normally the
		// orchestrator's finalize already wrote passed/failed; but when
		// ExecuteWithEvents returns early (e.g. the target scenario never came up,
		// "timeout waiting for runtime URLs"), finalize is skipped and the record
		// is left at in_progress. Without this it would linger as an orphan after
		// the in-memory run retires — the orphan factory behind the 2026-06-21
		// stalled-baseline incident.
		m.reconcileDurableTerminal(ar.scenario, ar.runID, status, result)
	}
	m.mu.Lock()
	m.finishReservationLocked(ar, time.Now().UTC())
	m.mu.Unlock()

	term := Event{
		Kind:           EventRunCompleted,
		ElapsedSeconds: round1(elapsed),
		RunID:          ar.runID,
		Scenario:       ar.scenario,
		Status:         status,
	}
	switch {
	case result != nil:
		term.Success = result.Success && !aborted
		term.Verdict = result.Verdict
		term.ArtifactDir = result.ArtifactDir
	default:
		term.Success = false
	}
	if aborted {
		term.Success = false
		if term.Verdict == "" {
			term.Verdict = "ABORTED"
		}
	}
	if err != nil {
		term.Error = err.Error()
		term.Success = false
	}
	ar.bc.publish(term)
	ar.bc.close()
	if m.claimReleaser != nil {
		if releaseErr := m.claimReleaser.ReleaseRun(context.Background(), ar.scenario, ar.runID); releaseErr != nil {
			log.Printf("run capacity claim cleanup failed for %s/%s: %v", ar.scenario, ar.runID, releaseErr)
		}
	}

	m.retire(ar)
	// This run released its concurrency slot; promote any waiters.
	m.dispatch()
}

// maintainSuiteLease starts renewing the suite lease the run was admitted with
// and returns the context the suite executes under. A run with no lease (the
// adaptive controller is off, or no reliable envelope exists) executes under
// ctx and has no scope.
func (m *Manager) maintainSuiteLease(ctx context.Context, ar *activeRun) (context.Context, *sharedcapacity.Scope) {
	ar.mu.Lock()
	lease := ar.suiteLease
	ar.suiteLease = nil
	ar.mu.Unlock()
	if lease == nil {
		return ctx, nil
	}
	var scope *sharedcapacity.Scope
	if m.suiteRenewEvery > 0 {
		scope = sharedcapacity.MaintainWithInterval(ctx, lease, m.suiteRenewEvery)
	} else {
		scope = sharedcapacity.Maintain(ctx, lease)
	}
	return scope.Context(), scope
}

func warningCount(result *orchestrator.SuiteExecutionResult) int {
	if result == nil {
		return 0
	}
	return len(result.Warnings)
}

// terminalFailureResult preserves the executor error in the canonical result
// when preflight exits before the orchestrator can finalize phase evidence.
// Without this boundary, WaitRun reports only a zero-phase FAIL after the run
// retires, which is not actionable for lifecycle and host-requirement failures.
func (m *Manager) terminalFailureResult(result *orchestrator.SuiteExecutionResult, ar *activeRun, err error) *orchestrator.SuiteExecutionResult {
	if result == nil {
		result = &orchestrator.SuiteExecutionResult{
			RunID:        ar.runID,
			ScenarioName: ar.scenario,
			StartedAt:    ar.startedAt,
		}
	}
	if result.RunID == "" {
		result.RunID = ar.runID
	}
	if result.ScenarioName == "" {
		result.ScenarioName = ar.scenario
	}
	if result.StartedAt.IsZero() {
		result.StartedAt = ar.startedAt
	}
	if result.CompletedAt.IsZero() {
		result.CompletedAt = time.Now().UTC()
	}
	result.Success = false
	result.Verdict = "FAIL"
	result.FailureReason = err.Error()
	m.attachStablePreflightSourceEvidence(result, ar)
	return result
}

// attachStablePreflightSourceEvidence preserves the source identity captured
// before a target-runtime failure. A failed start is still valid baseline
// evidence when the scenario tree is unchanged: it records a pre-existing
// failure without pretending that any phase ran. The old early-return path
// discarded this identity, causing Git Control Tower to retry a stable
// lifecycle failure as if the source had changed.
func (m *Manager) attachStablePreflightSourceEvidence(result *orchestrator.SuiteExecutionResult, ar *activeRun) {
	if result == nil || ar == nil || result.SourceStable {
		return
	}
	scenarioDir := ar.artifactRoot
	if strings.TrimSpace(scenarioDir) == "" {
		var err error
		scenarioDir, err = m.resolveArtifactRoot(ar.scenario)
		if err != nil {
			return
		}
	}
	if custom := strings.TrimSpace(ar.input.Request.ScenarioPath); custom != "" {
		scenarioDir = custom
	}
	record, err := sharedruns.NewIndex(scenarioDir).Find(ar.runID)
	if err != nil || strings.TrimSpace(record.TreeDigest) == "" {
		return
	}
	current, err := treedigest.Compute(scenarioDir)
	if err != nil || current != record.TreeDigest {
		return
	}
	result.SourceFingerprint = record.TreeDigest
	result.SourceScope = "scenario:" + strings.TrimSpace(ar.scenario)
	result.SourceStable = true
	result.ConfigurationFingerprint = orchestrator.ExecutionConfigurationFingerprint(ar.input.Request, record.DescriptorSnapshotDigest)
	result.DescriptorSnapshotDigest = record.DescriptorSnapshotDigest
	result.PhaseSetDigest = record.PhaseSetDigest
	result.PlannedPhases = append([]string(nil), record.PlannedPhases...)
}

// onOrchestratorEvent translates a low-level orchestrator event into the
// canonical vocabulary, updates live state, and publishes to followers.
func (m *Manager) onOrchestratorEvent(ar *activeRun, ev orchestrator.ExecutionEvent) {
	ar.mu.Lock()
	if ev.Phase != "" {
		ar.activePhase = ev.Phase
	}
	if ev.Type == orchestrator.EventPhaseStart {
		ar.phaseIndex = ev.PhaseIndex
		ar.phaseTotal = ev.PhaseTotal
	}
	ar.lastEventAt = time.Now()
	elapsed := round1(time.Since(ar.startedAt).Seconds())
	ar.mu.Unlock()

	switch ev.Type {
	case orchestrator.EventPhaseStart:
		ar.bc.publish(Event{Kind: EventPhaseStarted, ElapsedSeconds: elapsed, Phase: ev.Phase, PhaseIndex: ev.PhaseIndex, PhaseTotal: ev.PhaseTotal})
	case orchestrator.EventPhaseEnd:
		kind := EventPhaseCompleted
		if ev.Status != "passed" && ev.Status != "skipped" {
			kind = EventPhaseFailed
		}
		ar.bc.publish(Event{Kind: kind, ElapsedSeconds: elapsed, Phase: ev.Phase, Status: ev.Status, DurationSeconds: ev.DurationSeconds, Error: ev.Error, PhasePresentation: ev.PhasePresentation, FindingsSummary: ev.FindingsSummary})
	case orchestrator.EventObservation, orchestrator.EventProgress:
		if strings.TrimSpace(ev.Message) == "" {
			return
		}
		ar.bc.publish(Event{Kind: EventPhaseProgress, ElapsedSeconds: elapsed, Phase: ev.Phase, Message: ev.Message})
	case orchestrator.EventComplete:
		// The terminal boundary is synthesized in drive() once ExecuteWithEvents
		// returns, so the full result (incl. abort override) is reflected.
	}
}

// heartbeatLoop emits a phase-aware keep-alive when the active phase has gone
// quiet for longer than the heartbeat interval.
func (m *Manager) heartbeatLoop(ar *activeRun, stop <-chan struct{}) {
	if m.heartbeat <= 0 {
		return
	}
	ticker := time.NewTicker(m.heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			m.observeShadowSwap(ar, ar.runCtx)
			ar.mu.Lock()
			phase := ar.activePhase
			quiet := time.Since(ar.lastEventAt)
			elapsed := round1(time.Since(ar.startedAt).Seconds())
			ar.mu.Unlock()
			if quiet < m.heartbeat {
				continue
			}
			ar.bc.publish(Event{Kind: EventPhaseHeartbeat, ElapsedSeconds: elapsed, Phase: phase, QuietSeconds: round1(quiet.Seconds())})
		}
	}
}

func (m *Manager) observeShadowSwap(ar *activeRun, ctx context.Context) {
	observer, ok := m.suiteCapacity.(SuiteHostObserver)
	if !ok {
		return
	}
	host, err := observer.ObserveHostState(ctx)
	if err != nil {
		return
	}
	ar.mu.Lock()
	if host.SwapUsedPercent > ar.shadowSwapPeak {
		ar.shadowSwapPeak = host.SwapUsedPercent
	}
	ar.mu.Unlock()
}

// retire drops the run from the registry after a grace window so late callers
// still observe the live terminal snapshot before falling back to the index.
func (m *Manager) retire(ar *activeRun) {
	time.AfterFunc(retireGrace, func() {
		m.mu.Lock()
		delete(m.runs, runKey(ar.scenario, ar.runID))
		m.mu.Unlock()
	})
}

// Follow returns the replayed history plus a live channel of subsequent events.
// Cancelling ctx (client disconnect / detach) stops delivery WITHOUT aborting
// the run. For a run that is no longer active, a terminal snapshot is
// synthesized from the durable index.
func (m *Manager) Follow(ctx context.Context, scenario, runID string) (replay []Event, ch <-chan Event, err error) {
	return m.FollowAfter(ctx, scenario, runID, 0)
}

// FollowAfter resumes strictly after a monotonic event sequence. The bounded
// broadcaster returns ErrStaleCursor when the requested point has been evicted;
// callers then recover durable detail instead of growing live memory.
func (m *Manager) FollowAfter(ctx context.Context, scenario, runID string, after uint64) (replay []Event, ch <-chan Event, err error) {
	ar := m.lookup(scenario, runID)
	if ar == nil {
		if after > 0 {
			return nil, nil, ErrStaleCursor
		}
		return m.terminalReplay(scenario, runID)
	}

	hist, live, cancel, err := ar.bc.subscribeAfter(after)
	if err != nil {
		return nil, nil, err
	}
	out := make(chan Event, defaultSubscriberBuffer)
	go func() {
		defer close(out)
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-live:
				if !ok {
					return
				}
				select {
				case out <- ev:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return hist, out, nil
}

// terminalReplay synthesizes a closed event stream for a run that is no longer
// tracked in memory, from its durable index record.
func (m *Manager) terminalReplay(scenario, runID string) ([]Event, <-chan Event, error) {
	dir, err := m.resolveArtifactRoot(scenario)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve run artifact root: %w", err)
	}
	rec, err := sharedruns.NewIndex(dir).Find(runID)
	if err != nil {
		return nil, nil, err
	}
	closed := make(chan Event)
	close(closed)
	elapsed := 0.0
	if !rec.CompletedAt.IsZero() {
		elapsed = round1(rec.CompletedAt.Sub(rec.StartedAt).Seconds())
	}
	replay := []Event{
		{Kind: EventRunStarted, RunID: rec.RunID, Scenario: rec.Scenario},
		{
			Kind:           EventRunCompleted,
			ElapsedSeconds: elapsed,
			RunID:          rec.RunID,
			Scenario:       rec.Scenario,
			Status:         rec.Status,
			Success:        rec.Status == sharedruns.StatusPassed,
		},
	}
	return replay, closed, nil
}

// Wait blocks until the run reaches a terminal state or ctx is done. On ctx
// timeout/cancel it returns the current (possibly non-terminal) snapshot plus
// ctx.Err(); the run keeps executing.
func (m *Manager) Wait(ctx context.Context, scenario, runID string) (LiveStatus, error) {
	ar := m.lookup(scenario, runID)
	if ar == nil {
		ls, err := m.statusFromIndex(scenario, runID)
		if err == nil && !isTerminal(ls.Status) {
			// A non-terminal durable record with no live owner cannot make
			// progress: this manager owns every active run in-memory. Resolve it
			// immediately using the same crash-recovery transition as Abort and
			// startup Sweep. Returning it as a successful Wait response would
			// violate the wait contract and strand parent operations indefinitely.
			if recoverErr := m.downgradeOrphanIndex(scenario, runID); recoverErr != nil {
				return LiveStatus{}, fmt.Errorf("recover orphan run %s/%s: %w", scenario, runID, recoverErr)
			}
			return m.statusFromIndex(scenario, runID)
		}
		return ls, err
	}
	select {
	case <-ar.done:
		// Terminal reads always come back through the persisted snapshot, even
		// during the retirement grace window. This makes the immediate and
		// post-restart projections identical and catches incomplete finalization.
		return m.terminalStatusFromIndexOrLive(ar), nil
	case <-ctx.Done():
		return m.snapshot(ar), ctx.Err()
	}
}

// Status returns the current snapshot, preferring the live registry and falling
// back to the durable index.
func (m *Manager) Status(scenario, runID string) (LiveStatus, error) {
	if ar := m.lookup(scenario, runID); ar != nil {
		if isTerminal(ar.currentStatus()) {
			return m.terminalStatusFromIndexOrLive(ar), nil
		}
		return m.snapshot(ar), nil
	}
	status, err := m.statusFromIndex(scenario, runID)
	if err == nil && !isTerminal(status.Status) {
		// A durable non-terminal record without a live manager-owned executor is
		// an orphan. Status is a recovery boundary too: returning "running" here
		// would make callers poll a state that cannot ever progress.
		if recoverErr := m.downgradeOrphanIndex(scenario, runID); recoverErr != nil {
			return LiveStatus{}, fmt.Errorf("recover orphan run %s/%s: %w", scenario, runID, recoverErr)
		}
		return m.statusFromIndex(scenario, runID)
	}
	return status, err
}

// Abort cancels an active run and waits until it reaches a terminal state or
// the caller context ends, bounded by the manager's abort wait limit. On either
// deadline it returns the current snapshot together with the context error, so
// a nonterminal run cannot look like a successful abort. Aborting a run that
// is already terminal is a no-op that returns its snapshot.
func (m *Manager) Abort(ctx context.Context, scenario, runID string) (LiveStatus, error) {
	// Decide under m.mu so the queued->aborted transition cannot interleave with
	// dispatch promoting the same run (which would race to start a drive and
	// double-close ar.done).
	m.mu.Lock()
	ar := m.runs[runKey(scenario, runID)]
	if ar == nil {
		m.mu.Unlock()
		// No live executor. If the durable record is still non-terminal it is an
		// orphan left by a prior crash/restart whose registry goroutine is gone —
		// downgrade it to aborted here rather than reading back a stale
		// in_progress forever (the startup Sweep only runs at boot). Without this,
		// an orphaned run is unabortable until the next server restart.
		if recoverErr := m.downgradeOrphanIndex(scenario, runID); recoverErr != nil {
			return LiveStatus{}, fmt.Errorf("recover orphan run %s/%s: %w", scenario, runID, recoverErr)
		}
		return m.statusFromIndex(scenario, runID)
	}
	if ar.currentStatus() == sharedruns.StatusQueued {
		// A queued run has no drive goroutine to honor context cancellation, so
		// retire it directly. The status flip happens under m.mu (so dispatch
		// won't also promote it); the durable write, broadcast, and done-close
		// happen after the unlock. No concurrency slot was held.
		ar.setStatus(sharedruns.StatusAborted)
		m.mu.Unlock()
		ar.cancel()
		m.markIndexAborted(ar.scenario, ar.runID, nil)
		m.mu.Lock()
		m.finishReservationLocked(ar, time.Now().UTC())
		m.mu.Unlock()
		ar.bc.publish(Event{Kind: EventRunCompleted, RunID: ar.runID, Scenario: ar.scenario, Status: sharedruns.StatusAborted, Verdict: "ABORTED"})
		ar.bc.close()
		close(ar.done)
		m.retire(ar)
		return m.terminalStatusFromIndexOrLive(ar), nil
	}
	m.mu.Unlock()
	ar.cancel()
	wait := m.abortWait
	if wait <= 0 {
		wait = abortWaitTimeout
	}
	waitCtx, cancelWait := context.WithTimeout(ctx, wait)
	defer cancelWait()
	select {
	case <-ar.done:
	case <-waitCtx.Done():
		select {
		case <-ar.done:
			return m.terminalStatusFromIndexOrLive(ar), nil
		default:
		}
		return m.snapshot(ar), waitCtx.Err()
	}
	return m.terminalStatusFromIndexOrLive(ar), nil
}

// terminalStatusFromIndexOrLive prefers the canonical persisted snapshot but
// preserves a terminal live result when persistence itself is unavailable.
// The fallback is explicitly degraded; it exists for storage failures and
// narrow executor seams, never as a success-shaped substitute for durability.
func (m *Manager) terminalStatusFromIndexOrLive(ar *activeRun) LiveStatus {
	status, err := m.statusFromIndex(ar.scenario, ar.runID)
	if err == nil {
		return status
	}
	status = m.snapshot(ar)
	status.DegradedReasons = append(status.DegradedReasons, "canonical terminal persistence unavailable: "+err.Error())
	return status
}

// downgradeOrphanIndex marks a non-terminal durable record (in_progress or
// queued) with no live registry counterpart as aborted. It is the same
// transition the startup Sweep applies, exposed so Abort can recover an orphan
// without waiting for a restart. No-op if the record is missing or already
// terminal.
func (m *Manager) downgradeOrphanIndex(scenario, runID string) error {
	dir, resolveErr := m.resolveArtifactRoot(scenario)
	if resolveErr != nil {
		return fmt.Errorf("resolve artifact root: %w", resolveErr)
	}
	err := markNonterminalRunAborted(sharedruns.NewIndex(dir), runID)
	if errors.Is(err, sharedruns.ErrRunNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return nil
}

func markNonterminalRunAborted(index *sharedruns.Index, runID string) error {
	return index.Update(runID, func(record *sharedruns.RunRecord) error {
		if isTerminal(record.Status) {
			return nil
		}
		record.Status = sharedruns.StatusAborted
		if record.CompletedAt.IsZero() {
			record.CompletedAt = time.Now().UTC()
		}
		return nil
	})
}

// Sweep marks every non-terminal index entry (in_progress or queued) that has no
// live registry counterpart as aborted. Run at startup it downgrades runs
// orphaned by a prior crash/restart — including runs that were still queued
// behind the concurrency cap when the process died. It is idempotent and safe to
// call repeatedly. Returns the number swept.
func (m *Manager) Sweep() (int, error) {
	if m.scenariosRoot == "" {
		return 0, nil
	}
	entries, err := os.ReadDir(m.scenariosRoot)
	if err != nil {
		if !os.IsNotExist(err) {
			return 0, err
		}
		entries = nil
	}
	swept := 0
	var sweepErrors []error
	sweepOwner := func(owner, dir string) {
		idx := sharedruns.NewIndex(dir)
		records, listErr := idx.List()
		if listErr != nil {
			log.Printf("[runmanager] sweep: list %s: %v", owner, listErr)
			sweepErrors = append(sweepErrors, fmt.Errorf("list runs for %s: %w", owner, listErr))
			return
		}
		for _, rec := range records {
			if isTerminal(rec.Status) {
				continue
			}
			activeOwner := strings.TrimSpace(rec.Scenario)
			if activeOwner == "" {
				activeOwner = owner
			}
			if m.lookup(activeOwner, rec.RunID) != nil {
				continue // genuinely active in this process, including typed-target aliases
			}
			runID := rec.RunID
			if updateErr := markNonterminalRunAborted(idx, runID); updateErr != nil {
				log.Printf("[runmanager] sweep: mark aborted %s/%s: %v", owner, runID, updateErr)
				sweepErrors = append(sweepErrors, fmt.Errorf("mark orphan %s/%s aborted: %w", owner, runID, updateErr))
				continue
			}
			swept++
		}
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		scenario := entry.Name()
		dir, resolveErr := m.resolveArtifactRoot(scenario)
		if resolveErr != nil {
			sweepErrors = append(sweepErrors, fmt.Errorf("resolve artifact root for %s: %w", scenario, resolveErr))
			continue
		}
		sweepOwner(scenario, dir)
	}

	// The scenario directory walk above preserves the legacy source-root and
	// resolver behavior. Enumerate the same contract-backed target inventory as
	// target resolution for every non-runtime target, whose run index lives under
	// targetmodel's separate runtime-state owner.
	repoRoot := filepath.Dir(m.scenariosRoot)
	targets, targetErr := targetmodel.Enumerate(repoRoot)
	if targetErr != nil {
		log.Printf("[runmanager] sweep: enumerate repository targets: %v", targetErr)
		sweepErrors = append(sweepErrors, fmt.Errorf("enumerate targets for startup sweep: %w", targetErr))
	} else {
		for _, target := range targets {
			if target.HasRuntime() {
				continue // already walked through the scenario resolver above
			}
			dir, rootErr := targetmodel.ArtifactRoot(repoRoot, target)
			if rootErr != nil {
				owner := fmt.Sprintf("%s:%s", targetKindName(target.Kind), target.ID)
				log.Printf("[runmanager] sweep: resolve artifact root for %s: %v", owner, rootErr)
				sweepErrors = append(sweepErrors, fmt.Errorf("resolve artifact root for %s: %w", owner, rootErr))
				continue
			}
			owner := fmt.Sprintf("%s:%s", targetKindName(target.Kind), target.ID)
			sweepOwner(owner, dir)
		}
	}
	return swept, errors.Join(sweepErrors...)
}

func targetKindName(kind commonv1.ValidationTargetKind) string {
	switch kind {
	case commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_RESOURCE:
		return "resource"
	case commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_TOOL:
		return "tool"
	case commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_SAFEGUARD:
		return "safeguard"
	case commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_TEAM:
		return "team"
	case commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_PACKAGE:
		return "package"
	case commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_CONTROL_PLANE:
		return "control-plane"
	case commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_DOCS:
		return "docs"
	case commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_PROJECT:
		return "project"
	default:
		return "unknown"
	}
}

// Shutdown cancels every active run and the manager base context, then waits for
// all drive goroutines to finalize their durable records before returning, so a
// caller (or test) can rely on no further index writes after Shutdown returns.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	m.lifecycleClosed = true
	runs := make([]*activeRun, 0, len(m.runs))
	for _, ar := range m.runs {
		runs = append(runs, ar)
	}
	m.mu.Unlock()
	for _, ar := range runs {
		ar.cancel()
	}
	m.cancelBase()
	m.wg.Wait()
}

func (m *Manager) markIndexAborted(scenario, runID string, result *orchestrator.SuiteExecutionResult) {
	dir, rootErr := m.scenarioDirForRun(scenario, runID)
	if rootErr != nil {
		log.Printf("[runmanager] resolve abort artifact root %s/%s: %v", scenario, runID, rootErr)
		return
	}
	idx := sharedruns.NewIndex(dir)
	rec, err := idx.Find(runID)
	if err != nil {
		if err != sharedruns.ErrRunNotFound {
			log.Printf("[runmanager] find aborted %s/%s: %v", scenario, runID, err)
		}
		return
	}
	completedAt := time.Now().UTC()
	if result == nil {
		result = &orchestrator.SuiteExecutionResult{
			RunID:         runID,
			ScenarioName:  scenario,
			StartedAt:     rec.StartedAt,
			CompletedAt:   completedAt,
			Success:       false,
			Verdict:       "ABORTED",
			PlannedPhases: append([]string(nil), rec.PlannedPhases...),
		}
	} else {
		result.Success = false
		result.Verdict = "ABORTED"
		if result.CompletedAt.IsZero() {
			result.CompletedAt = completedAt
		}
	}
	if err := ensureArtifactCatalog(dir, runID, result.CompletedAt); err != nil {
		result.Warnings = append(result.Warnings, "artifact catalog unavailable: "+err.Error())
	}
	err = idx.Finalize(runID, orchestrator.CompactTerminalSnapshot(result), func(r *sharedruns.RunRecord) error {
		r.Status = sharedruns.StatusAborted
		if r.CompletedAt.IsZero() {
			r.CompletedAt = result.CompletedAt
		}
		if len(r.Phases) == 0 {
			r.Phases = compactPhaseRecords(result.Phases)
		}
		return nil
	})
	if err != nil {
		log.Printf("[runmanager] mark aborted %s/%s: %v", scenario, runID, err)
	}
}

// reconcileDurableTerminal sets the durable record to a terminal status when it
// is still non-terminal — the safety net for runs whose executor returned before
// the orchestrator finalized the record (e.g. the target scenario failed to
// start). It republishes through Finalize even when the orchestrator already
// wrote the compact terminal record, ensuring the canonical snapshot and index
// agree. It is a no-op if the record is missing or status is not terminal.
func (m *Manager) reconcileDurableTerminal(scenario, runID, status string, result *orchestrator.SuiteExecutionResult) {
	if !isTerminal(status) {
		return
	}
	dir, rootErr := m.scenarioDirForRun(scenario, runID)
	if rootErr != nil {
		log.Printf("[runmanager] resolve terminal artifact root %s/%s: %v", scenario, runID, rootErr)
		return
	}
	idx := sharedruns.NewIndex(dir)
	rec, findErr := idx.Find(runID)
	if findErr != nil {
		if findErr != sharedruns.ErrRunNotFound {
			log.Printf("[runmanager] find terminal %s/%s: %v", scenario, runID, findErr)
		}
		return
	}
	if result == nil {
		verdict := "FAIL"
		if status == sharedruns.StatusPassed {
			verdict = "PASS"
		}
		result = &orchestrator.SuiteExecutionResult{
			RunID:         runID,
			ScenarioName:  scenario,
			StartedAt:     rec.StartedAt,
			CompletedAt:   time.Now().UTC(),
			Success:       status == sharedruns.StatusPassed,
			Verdict:       verdict,
			PlannedPhases: append([]string(nil), rec.PlannedPhases...),
		}
	} else {
		if result.RunID == "" {
			result.RunID = runID
		}
		if result.ScenarioName == "" {
			result.ScenarioName = scenario
		}
		if result.StartedAt.IsZero() {
			result.StartedAt = rec.StartedAt
		}
		if result.CompletedAt.IsZero() {
			result.CompletedAt = time.Now().UTC()
		}
		if status == sharedruns.StatusFailed {
			result.Success = false
			// A failed terminal lifecycle must never claim success. Preserve an
			// explicit non-passing suite verdict (especially NOT_EVALUATED), which
			// carries more information than the coarser record status.
			if result.Verdict == "" || result.Verdict == orchestrator.SuiteVerdictPass || result.Verdict == orchestrator.SuiteVerdictPartial {
				result.Verdict = orchestrator.SuiteVerdictFail
			}
		}
	}
	if err := ensureArtifactCatalog(dir, runID, result.CompletedAt); err != nil {
		result.Warnings = append(result.Warnings, "artifact catalog unavailable: "+err.Error())
	}
	err := idx.Finalize(runID, orchestrator.CompactTerminalSnapshot(result), func(r *sharedruns.RunRecord) error {
		r.Status = status
		if r.CompletedAt.IsZero() {
			r.CompletedAt = result.CompletedAt
			if r.CompletedAt.IsZero() {
				r.CompletedAt = time.Now().UTC()
			}
		}
		if len(r.Phases) == 0 {
			r.Phases = compactPhaseRecords(result.Phases)
		}
		if len(r.PlannedPhases) == 0 {
			r.PlannedPhases = append([]string(nil), result.PlannedPhases...)
		}
		return nil
	})
	if err != nil && err != sharedruns.ErrRunNotFound {
		// Do not fall back to a terminal index-only update: a missing snapshot
		// is incomplete evidence and must not look successfully finalized.
		log.Printf("[runmanager] reconcile terminal snapshot %s/%s: %v", scenario, runID, err)
	}
}

func ensureArtifactCatalog(scenarioDir, runID string, generatedAt time.Time) error {
	if _, err := sharedartifacts.ReadArtifactCatalog(scenarioDir, runID); err == nil {
		return nil
	} else if !errors.Is(err, sharedartifacts.ErrArtifactCatalogNotFound) {
		return err
	}
	var declarations []sharedartifacts.ArtifactPhaseDeclaration
	if snapshot, err := sharedruns.ReadDescriptorSnapshot(scenarioDir, runID); err == nil {
		declarations = make([]sharedartifacts.ArtifactPhaseDeclaration, 0, len(snapshot.Phases))
		for _, descriptor := range snapshot.Phases {
			declarations = append(declarations, sharedartifacts.ArtifactPhaseDeclaration{
				Phase: descriptor.Phase, EvidenceKinds: append([]string(nil), descriptor.EvidenceKinds...),
			})
		}
	}
	_, err := sharedartifacts.RefreshArtifactCatalog(scenarioDir, runID, declarations, generatedAt)
	return err
}

func compactPhaseRecords(results []orchestrator.PhaseExecutionResult) []sharedruns.PhaseRecord {
	records := make([]sharedruns.PhaseRecord, 0, len(results))
	for _, phase := range results {
		records = append(records, sharedruns.PhaseRecord{
			Name: phase.Name, Status: phase.Status, DurationSeconds: phase.DurationSeconds, Comparable: true,
		})
	}
	return records
}

// scenarioDirForRun keeps lifecycle reads and writes on the root selected at
// admission while the run is active. Retired-run reads use the same strict
// canonical owner resolution and surface resolver failures.
func (m *Manager) scenarioDirForRun(scenario, runID string) (string, error) {
	if m != nil {
		m.mu.Lock()
		ar := m.runs[runKey(scenario, runID)]
		m.mu.Unlock()
		if ar != nil && strings.TrimSpace(ar.artifactRoot) != "" {
			return ar.artifactRoot, nil
		}
	}
	return m.resolveArtifactRoot(scenario)
}

// resolveArtifactRoot selects the canonical evidence owner. Typed runtime
// targets use their canonical ID through the injected scenario resolver;
// standalone targets use targetmodel's owner path. Bare scenario slugs retain
// the configured resolver and the manager's source-shaped legacy default.
// Configured resolver or target-resolution errors never fall back to source.
func (m *Manager) resolveArtifactRoot(scenario string) (string, error) {
	if m == nil {
		return "", errors.New("run manager is not configured")
	}
	value := strings.TrimSpace(scenario)
	if value == "" {
		return "", errors.New("scenario or target is required")
	}
	var root string
	if strings.Contains(value, ":") {
		repoRoot := filepath.Dir(m.scenariosRoot)
		target, err := targetmodel.Resolve(repoRoot, value)
		if err != nil {
			return "", fmt.Errorf("resolve target %q: %w", value, err)
		}
		if target.HasRuntime() && m.artifactRoot != nil {
			root, err = m.artifactRoot(target.ID)
		} else {
			root, err = targetmodel.ArtifactRoot(repoRoot, target)
		}
		if err != nil {
			return "", fmt.Errorf("resolve canonical artifact owner for %v:%s: %w", target.Kind, target.ID, err)
		}
	} else if m.artifactRoot != nil {
		var err error
		root, err = m.artifactRoot(value)
		if err != nil {
			return "", fmt.Errorf("resolve artifact owner for %s: %w", value, err)
		}
	} else {
		root = filepath.Join(m.scenariosRoot, value)
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return "", errors.New("artifact root resolver returned an empty path")
	}
	return root, nil
}

// pinArtifactRoot resolves an owner's durable root once before run admission.
func (m *Manager) pinArtifactRoot(scenario string) (string, error) {
	return m.resolveArtifactRoot(scenario)
}

// RetainedEvidenceSet publishes owner-computed byte checksums for files in the
// persisted evidence-producer output catalog. It intentionally refuses legacy
// discovery and never accepts caller-supplied artifact metadata.
func (m *Manager) RetainedEvidenceSet(scenario, runID, receiptID, producer, candidateIdentity string) (*scenariovalidationv1.RetainedEvidenceSet, error) {
	if m == nil || strings.TrimSpace(receiptID) == "" || strings.TrimSpace(producer) == "" || strings.TrimSpace(candidateIdentity) == "" {
		return nil, errors.New("retained evidence identity is incomplete")
	}
	dir, err := m.scenarioDirForRun(scenario, runID)
	if err != nil {
		return nil, fmt.Errorf("resolve retained evidence owner: %w", err)
	}
	catalog, err := sharedartifacts.ReadArtifactCatalog(dir, runID)
	if err != nil {
		return nil, fmt.Errorf("read persisted producer catalog: %w", err)
	}
	if catalog.LegacyDiscovered || catalog.RunID != runID || strings.TrimSpace(catalog.Digest) == "" {
		return nil, errors.New("producer catalog is not authoritative")
	}
	set := &scenariovalidationv1.RetainedEvidenceSet{
		ProducerReceiptId: receiptID, Producer: producer, Target: scenario,
		RunId: runID, CandidateIdentity: candidateIdentity, CatalogDigest: catalog.Digest,
	}
	var total int64
	for _, artifact := range catalog.Artifacts {
		if artifact.Provenance != sharedartifacts.ArtifactProvenanceCatalog || artifact.StorageRoot != "run" || !strings.HasPrefix(filepath.ToSlash(artifact.StoragePath), "evidence-producer/output/") {
			continue
		}
		if len(set.Artifacts) >= 32 {
			return nil, errors.New("producer output exceeds retained evidence artifact limit")
		}
		ref, path, resolveErr := sharedartifacts.ResolveCatalogArtifact(dir, runID, artifact.ID, nil)
		if resolveErr != nil {
			return nil, fmt.Errorf("resolve producer output %s: %w", artifact.ID, resolveErr)
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, fmt.Errorf("read producer output %s: %w", artifact.ID, readErr)
		}
		total += int64(len(data))
		if total > 16<<20 {
			return nil, errors.New("producer output exceeds retained evidence byte limit")
		}
		createdAt, parseErr := time.Parse(time.RFC3339Nano, ref.CreatedAt)
		if parseErr != nil {
			return nil, fmt.Errorf("producer artifact %s has invalid creation time", artifact.ID)
		}
		digest := sha256.Sum256(data)
		set.Artifacts = append(set.Artifacts, &commonv1.EvidenceRef{
			Producer: scenario, ArtifactId: ref.ID, Kind: ref.Kind,
			Checksum: hex.EncodeToString(digest[:]), SizeBytes: int64(len(data)),
			CreatedAt: timestamppb.New(createdAt),
		})
	}
	if len(set.Artifacts) == 0 {
		return nil, errors.New("producer catalog contains no retained output artifacts")
	}
	sort.Slice(set.Artifacts, func(i, j int) bool { return set.Artifacts[i].GetArtifactId() < set.Artifacts[j].GetArtifactId() })
	return set, nil
}

func (m *Manager) snapshot(ar *activeRun) LiveStatus {
	m.mu.Lock()
	queuePosition, queueWait, queueKnown := m.queueWaitEstimateLocked(ar)
	m.mu.Unlock()
	ar.mu.Lock()
	defer ar.mu.Unlock()

	terminal := isTerminal(ar.status)
	elapsed := time.Since(ar.startedAt).Seconds()
	if terminal && ar.result != nil && !ar.result.CompletedAt.IsZero() {
		elapsed = ar.result.CompletedAt.Sub(ar.startedAt).Seconds()
	}
	etaKnown := ar.etaTotal > 0
	remaining := 0
	if etaKnown && !terminal {
		remaining = ar.etaTotal - int(elapsed)
		if remaining < 0 {
			remaining = 0
		}
	}
	ls := LiveStatus{
		RunID:                       ar.runID,
		Scenario:                    ar.scenario,
		Status:                      ar.status,
		ActivePhase:                 ar.activePhase,
		PhaseIndex:                  ar.phaseIndex,
		PhaseTotal:                  ar.phaseTotal,
		StartedAt:                   ar.startedAt,
		LastProgressAt:              ar.lastEventAt,
		ElapsedSeconds:              round1(elapsed),
		EstimatedTotalSeconds:       ar.etaTotal,
		EstimatedRemainingSeconds:   remaining,
		QueuePosition:               queuePosition,
		EstimatedQueueWaitSeconds:   queueWait,
		QueueWaitKnown:              queueKnown,
		ETAKnown:                    etaKnown,
		RecommendedNextCheckSeconds: recommendedNextCheck(ar.status, remaining, etaKnown),
		Active:                      true,
		Result:                      ar.result,
	}
	if ar.result != nil {
		ls.Verdict = ar.result.Verdict
		ls.Success = ar.result.Success && !terminalAborted(ar.status)
		if terminal {
			ls.TerminalPresentations, ls.TerminalFindingsSummaries = terminalMaturity(ar.result)
		}
	}
	if ar.err != nil {
		ls.Error = ar.err.Error()
	}
	return ls
}

func (m *Manager) queueWaitEstimateLocked(target *activeRun) (int, int, bool) {
	if target.currentStatus() != sharedruns.StatusQueued {
		return 0, 0, false
	}
	position := 1
	wait := 0
	known := false
	for _, other := range m.runs {
		if other.currentStatus() == sharedruns.StatusQueued && other.startedAt.Before(target.startedAt) {
			position++
		}
		if other.currentStatus() != sharedruns.StatusInProgress || other.etaTotal <= 0 {
			continue
		}
		known = true
		remaining := other.etaTotal - int(time.Since(other.startedAt).Seconds())
		if remaining > wait {
			wait = remaining
		}
	}
	if !known {
		return position, 0, false
	}
	return position, wait, true
}

func terminalMaturity(result *orchestrator.SuiteExecutionResult) ([]*commonv1.PhasePresentation, []*runspb.PhaseFindingsSummary) {
	if result == nil {
		return nil, nil
	}
	standings := make([]*commonv1.PhasePresentation, 0, len(result.Phases))
	summaries := make([]*runspb.PhaseFindingsSummary, 0, len(result.Phases))
	for _, phase := range result.Phases {
		if phase.PhasePresentation != nil {
			standings = append(standings, phase.PhasePresentation)
		}
		if phase.FindingsSummary != nil {
			summaries = append(summaries, phase.FindingsSummary)
		}
	}
	return standings, summaries
}

func (m *Manager) statusFromIndex(scenario, runID string) (LiveStatus, error) {
	dir, err := m.scenarioDirForRun(scenario, runID)
	if err != nil {
		return LiveStatus{}, fmt.Errorf("resolve run artifact owner: %w", err)
	}
	idx := sharedruns.NewIndex(dir)
	rec, err := idx.Find(runID)
	if err != nil {
		return LiveStatus{}, err
	}
	elapsed := 0.0
	if !rec.CompletedAt.IsZero() {
		elapsed = rec.CompletedAt.Sub(rec.StartedAt).Seconds()
	}
	ls := LiveStatus{
		RunID:                       rec.RunID,
		Scenario:                    rec.Scenario,
		Status:                      rec.Status,
		StartedAt:                   rec.StartedAt,
		LastProgressAt:              rec.CompletedAt,
		ElapsedSeconds:              round1(elapsed),
		Success:                     rec.Status == sharedruns.StatusPassed,
		RecommendedNextCheckSeconds: recommendedNextCheck(rec.Status, 0, false),
		Active:                      false,
	}
	descriptorSnapshot, descriptorErr := sharedruns.ReadDescriptorSnapshot(dir, runID)
	if descriptorErr == nil {
		ls.DescriptorSnapshot = &descriptorSnapshot
		if rec.DescriptorSnapshotSchemaVersion != 0 && rec.DescriptorSnapshotSchemaVersion != descriptorSnapshot.SchemaVersion {
			ls.DegradedReasons = append(ls.DegradedReasons, "descriptor snapshot schema does not match the run index")
		}
		if rec.DescriptorSnapshotDigest != "" && rec.DescriptorSnapshotDigest != descriptorSnapshot.Digest {
			ls.DegradedReasons = append(ls.DegradedReasons, "descriptor snapshot digest does not match the run index")
		}
	}
	if !isTerminal(rec.Status) {
		return ls, nil
	}
	if descriptorErr != nil {
		if errors.Is(descriptorErr, sharedruns.ErrDescriptorSnapshotNotFound) {
			ls.DegradedReasons = append(ls.DegradedReasons, "legacy run predates descriptor snapshots")
		} else {
			ls.DegradedReasons = append(ls.DegradedReasons, "descriptor snapshot unavailable: "+descriptorErr.Error())
		}
	}
	snapshot, snapshotErr := idx.ReadTerminalSnapshot(runID)
	if snapshotErr != nil {
		reason := "terminal snapshot unavailable: " + snapshotErr.Error()
		if errors.Is(snapshotErr, sharedruns.ErrSnapshotNotFound) {
			reason = "legacy run predates canonical terminal snapshots"
		}
		ls.DegradedReasons = append(ls.DegradedReasons, reason)
		return ls, nil
	}
	var result orchestrator.SuiteExecutionResult
	if err := json.Unmarshal(snapshot.Result, &result); err != nil {
		ls.DegradedReasons = append(ls.DegradedReasons, "terminal snapshot result is corrupt: "+err.Error())
		return ls, nil
	}
	ls.Result = &result
	terminalRecord := snapshot.Run
	ls.TerminalRecord = &terminalRecord
	ls.TerminalSnapshotSchemaVersion = snapshot.SchemaVersion
	ls.Verdict = result.Verdict
	ls.Success = result.Success && rec.Status == sharedruns.StatusPassed
	ls.Error = result.FailureReason
	ls.TerminalPresentations, ls.TerminalFindingsSummaries = terminalMaturity(&result)
	return ls, nil
}

// recommendedNextCheck returns the backoff (seconds) a poller should wait before
// re-checking: 0 when terminal, 30 when the ETA is unknown, otherwise the
// remaining estimate clamped to [5, 60].
func recommendedNextCheck(status string, remaining int, etaKnown bool) int {
	if isTerminal(status) {
		return 0
	}
	if !etaKnown {
		return 30
	}
	switch {
	case remaining < 5:
		return 5
	case remaining > 60:
		return 60
	default:
		return remaining
	}
}

func isTerminal(status string) bool {
	switch status {
	case sharedruns.StatusPassed, sharedruns.StatusFailed, sharedruns.StatusAborted:
		return true
	default:
		return false
	}
}

func terminalAborted(status string) bool { return status == sharedruns.StatusAborted }

func round1(v float64) float64 {
	if v < 0 {
		v = 0
	}
	return float64(int64(v*10+0.5)) / 10
}
