package runs

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/failures"
	"data-backup-manager/internal/makeway"
	"data-backup-manager/internal/platformreceipts"
	"data-backup-manager/internal/preflight"
	"data-backup-manager/internal/sources"
	"data-backup-manager/internal/workgate"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
)

// Service is the application surface the runs handlers and the scheduler
// depend on. TriggerRun is the backup-run orchestration (FLOWS.md "Scheduled
// backup run"): per target × destination, capture → cap-check → snapshot →
// retention → record outcome, with partial-failure isolation and a
// backup-outcome event on close. Execution is asynchronous — TriggerRun
// enqueues onto a background worker and returns a non-terminal run immediately;
// callers poll GetRun/ListRuns for progress and terminal status.
type Service interface {
	// TriggerRun creates a run for plan planID, enqueues it for background
	// execution, and returns the freshly-created (pending) run immediately. The
	// run executes on the service's executor under a non-request context.
	TriggerRun(ctx context.Context, planID string, trigger TriggerSource) (Run, error)
	// CaptureMigrationTarget runs one target through the normal source capture,
	// destination readiness/cap gate and Kopia snapshot path, without changing
	// plan membership. The migration key is persisted in snapshot tags so a
	// replay can recover a snapshot created just before a process interruption.
	CaptureMigrationTarget(ctx context.Context, planID, targetID, destinationID, migrationKey string) (TargetOutcome, error)
	Preflight(ctx context.Context, planID string) (preflight.Result, error)
	GetRun(ctx context.Context, id string) (Run, error)
	ListRuns(ctx context.Context, planID string, limit int) ([]Run, error)
	// ListTargetStatus returns the last-success/last-run rollup. targetIDs
	// empty means "current catalog targets" when ActiveTargets is wired,
	// otherwise "all known from run history" for tests and legacy composition.
	ListTargetStatus(ctx context.Context, targetIDs []string) ([]TargetStatus, error)
	// ListTargetDestinationStatus reports successful capture time for each
	// target × destination pair, optionally filtered by target ids.
	ListTargetDestinationStatus(ctx context.Context, targetIDs []string) ([]TargetDestinationStatus, error)
	// ListShrunk lists what became much smaller from one backup to the next.
	ListShrunk(ctx context.Context) ([]Shrunk, error)
	// BrowseSnapshot lists entries within a snapshot in a destination.
	BrowseSnapshot(ctx context.Context, destinationID, snapshotID, path string) ([]engine.SnapshotEntry, error)
	// GetRunStats aggregates run performance over the recent history window,
	// optionally scoped to a plan.
	GetRunStats(ctx context.Context, planID string) (RunStats, error)
	// Reconcile closes runs left non-terminal by a crash/restart/disconnect,
	// marking them failed. Called once at startup before serving traffic so no
	// run can wedge in a non-terminal state across a restart.
	Reconcile(ctx context.Context) error
	// SweepStaleStaging removes abandoned per-run capture directories older
	// than StaleStagingAge. Called once at startup after Reconcile.
	SweepStaleStaging(ctx context.Context) (int, error)
	// Shutdown drains the background executor, bounded by ctx.
	Shutdown(ctx context.Context) error
}

// Deps bundles the seams the run service orchestrates.
type Deps struct {
	Work          *workgate.Gate
	Repo          Repository
	Plans         PlanLookup
	Targets       TargetLookup
	ActiveTargets ActiveTargetLookup
	Destinations  DestinationLookup
	Engine        engine.KopiaEngine
	// NextSchedule resolves each target's next scheduled backup time. Optional —
	// nil omits next_scheduled_at from ListTargetStatus.
	NextSchedule NextScheduleSource
	Sources      *sources.Registry
	Events       EventSink
	Clock        schedule.Clock
	Logger       *log.Logger
	// StagingRoot is the base directory capture artifacts are staged under
	// before snapshotting. Empty uses the OS temp dir. Each run gets a
	// subdirectory that is removed when the run closes.
	StagingRoot string
	// FileRoots routes scenario-owned staging files through the lifecycle's
	// test-isolation seam when present. StagingRoot remains an explicit test
	// override.
	RoutedRoots FileRootPicker
	// OpenScratch holds the required-volume pin until staging is cleaned up.
	OpenScratch func(context.Context, string, bool) (string, func(), error)
	// BaseContext is the server-lifetime context the background executor binds
	// its workers to. Nil uses context.Background(). It must outlive requests —
	// a client disconnect must not cancel an in-flight backup.
	BaseContext context.Context
	// Workers is the number of background run workers (concurrent runs). < 1
	// clamps to 1. Within-run target concurrency is a separate knob.
	Workers int
	// TargetConcurrency bounds how many target×destination units a single run
	// executes in parallel. < 1 uses defaultTargetConcurrency. Partial-failure
	// isolation and cap-block-before-write are invariant under concurrency.
	TargetConcurrency int
	// OverdueAfter is the age past which a scheduled target's last success is overdue.
	// <= 0 disables the age component (a target is then overdue only when its
	// last run failed/partial or it has never succeeded). ListTargetStatus uses
	// it to compute per-target freshness.
	OverdueAfter time.Duration
	// Executor overrides the background executor. Nil wires the production
	// AsyncExecutor. Tests inject a synchronous executor for deterministic
	// completion.
	Executor Executor
	// PreflightSourcePaths enables read-only existence checks for filesystem and
	// SQLite locators. Production enables it; unit tests with synthetic locators
	// can leave it false.
	PreflightSourcePaths bool
	// Readiness performs the shared read-only destination diagnosis during
	// preflight. It must never perform host repair or filesystem mutation.
	Readiness DestinationReadiness
	// PlatformReceipts persists native runtime outcomes for the receipt-backed
	// support matrix. Nil keeps narrow tests independent of host state.
	PlatformReceipts platformreceipts.Sink
	// Disks lets a run go before the background reads of the disks it writes to.
	// Nil lets them go on.
	Disks *makeway.Disks
	// WalletRecoveryGate fences every target×destination capture through the
	// snapshot commit while DBM has issued a wallet-recovery receipt.
	WalletRecoveryGate SnapshotMutationGate
}

// SnapshotMutationGate is implemented by DBM's wallet recovery reservation
// owner. The lock begins before capture so reservation cannot race an already
// in-flight snapshot whose source read started earlier.
type SnapshotMutationGate interface {
	BeginMutation(context.Context, string, string) (release func(), err error)
}

type DestinationReadiness interface {
	Analyze(context.Context, destinationreadiness.AnalyzeInput) (destinationreadiness.Report, error)
}

type FileRootPicker interface {
	Pick(context.Context, storage.Class) (string, error)
	RecordWrite(context.Context)
}

const (
	defaultRunListLimit      = 100
	defaultTargetConcurrency = 4
	// statsWindow caps how many recent attempts (plus the retries among them)
	// GetRunStats aggregates. Run history
	// is bounded catalog data; the cap keeps the aggregation cheap and is
	// surfaced as RunStats.Window so the figure is never silently partial.
	statsWindow = 1000
)

type service struct {
	deps     Deps
	executor Executor
	telling  telling
}

// NewService constructs the production run service and starts its background
// executor. The executor is bound to s.executeRun so enqueued jobs run the
// full capture→snapshot→persist lifecycle off the request path.
func NewService(d Deps) Service {
	s := &service{deps: d}
	exec := d.Executor
	if exec == nil {
		exec = NewAsyncExecutor(d.Workers)
	}
	s.executor = exec
	s.executor.Bind(d.BaseContext, s.executeRun)
	return s
}

// Compile-time guarantee.
var _ Service = (*service)(nil)

func (s *service) logf(format string, args ...any) {
	if s.deps.Logger != nil {
		s.deps.Logger.Printf("runs: "+format, args...)
	}
}

func (s *service) TriggerRun(ctx context.Context, planID string, trigger TriggerSource) (Run, error) {
	work, err := s.deps.Work.Admit(ctx, "backup")
	if err != nil {
		return Run{}, err
	}
	defer work.Abort()
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return Run{}, ErrInvalidRun{Field: "plan_id", Reason: "required"}
	}
	// Validate the plan exists up-front so the caller gets a synchronous 404
	// instead of a run that fails in the background.
	plan, err := s.deps.Plans.PlanForRun(ctx, planID)
	if err != nil {
		return Run{}, err
	}
	if active, err := s.deps.Repo.ListNonTerminalRuns(ctx); err != nil {
		return Run{}, fmt.Errorf("check active runs: %w", err)
	} else {
		for _, existing := range active {
			if existing.PlanID == planID {
				return Run{}, ErrRunAlreadyActive{PlanID: planID, RunID: existing.ID}
			}
		}
	}

	now := s.deps.Clock.Now().UTC()
	if trigger == TriggerRetry {
		if err := s.checkRetryAllowed(ctx, planID, now); err != nil {
			return Run{}, err
		}
		earlier, err := s.earlierAttempts(ctx, planID, "", trigger)
		if err != nil {
			return Run{}, err
		}
		if len(plan.units(earlier)) == 0 {
			return Run{}, ErrNothingToRetry{PlanID: planID}
		}
	}
	run, err := s.deps.Repo.CreateRun(ctx, Run{
		PlanID:    planID,
		Trigger:   trigger,
		Status:    RunPending,
		StartedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		return Run{}, fmt.Errorf("create run: %w", err)
	}

	work.Queue(run.ID)
	// Taken while the run still waits for a worker: between two runs that follow
	// each other nothing long may begin.
	release := s.deps.Disks.Backup(s.diskKeys(ctx, plan.DestinationIDs)...)
	s.executor.Submit(RunJob{work: work, RunID: run.ID, PlanID: planID, Trigger: trigger, release: release})
	return run, nil
}

func (s *service) CaptureMigrationTarget(ctx context.Context, planID, targetID, destinationID, migrationKey string) (TargetOutcome, error) {
	work, err := s.deps.Work.Admit(ctx, "migration_capture")
	if err != nil {
		return TargetOutcome{}, err
	}
	defer work.Done()
	ctx = work.Start(ctx)
	planID, targetID, destinationID, migrationKey = strings.TrimSpace(planID), strings.TrimSpace(targetID), strings.TrimSpace(destinationID), strings.TrimSpace(migrationKey)
	if planID == "" || targetID == "" || destinationID == "" || migrationKey == "" {
		return TargetOutcome{}, ErrInvalidRun{Field: "migration capture", Reason: "plan, target, destination, and idempotency key are required"}
	}
	plan, err := s.deps.Plans.PlanForRun(ctx, planID)
	if err != nil {
		return TargetOutcome{}, err
	}
	if !containsID(plan.TargetIDs, targetID) {
		return TargetOutcome{}, ErrInvalidRun{Field: "target_id", Reason: "target is not a member of the source plan"}
	}
	target, err := s.deps.Targets.TargetForRun(ctx, targetID)
	if err != nil {
		return TargetOutcome{}, fmt.Errorf("resolve migration target: %w", err)
	}
	defer s.deps.Disks.Backup(s.diskKeys(ctx, []string{destinationID})...)()
	// Reconcile the effect window: if Kopia committed the snapshot but DBM
	// stopped before the migration journal recorded its receipt, return that
	// exact tagged snapshot without taking another copy.
	dest, err := s.deps.Destinations.DestinationForRun(ctx, destinationID)
	if err != nil {
		return TargetOutcome{}, err
	}
	committed, found, err := s.committedMigrationSnapshot(ctx, dest, target, migrationKey)
	if err != nil {
		return TargetOutcome{}, err
	}
	if found {
		return TargetOutcome{TargetID: targetID, DestinationID: destinationID, Status: OutcomeSucceeded, SnapshotID: committed.ID, Bytes: committed.SizeBytes}, nil
	}
	// Migration capture does not apply retention: existing snapshots at the
	// operator-selected destination remain untouched until normal plan policy
	// governs them after the verified binding switch.
	base, release, err := s.stagingBase(ctx, true)
	if err != nil {
		return TargetOutcome{}, err
	}
	defer release()
	if s.deps.OpenScratch == nil {
		if err := os.MkdirAll(base, 0o700); err != nil {
			return TargetOutcome{}, fmt.Errorf("prepare migration staging root: %w", err)
		}
	}
	stage, err := os.MkdirTemp(base, "dbm-migration-")
	if err != nil {
		return TargetOutcome{}, fmt.Errorf("create migration staging root: %w", err)
	}
	defer os.RemoveAll(stage)
	out := s.runOne(ctx, "db4-"+migrationKey, Unit{TargetID: targetID, DestinationID: destinationID}, retention{}, stage, nil, preflight.Result{})
	if out.Status != OutcomeSucceeded || out.SnapshotID == "" {
		return out, fmt.Errorf("migration capture failed for target %s: %s", targetID, out.Error)
	}
	return out, nil
}

// committedMigrationSnapshot finds the one snapshot an earlier try with this
// key took. A binding switches to what it returns, so a snapshot that carries
// the key but not exactly this target, destination and kind is an error: it is
// neither the wanted copy nor a reason to take another one.
func (s *service) committedMigrationSnapshot(ctx context.Context, dest DestinationForRun, target TargetForRun, migrationKey string) (engine.Snapshot, bool, error) {
	key := "dbm.migration_key:" + migrationKey
	listed, err := s.deps.Engine.SnapshotListByTags(ctx, dest.Name, []string{key})
	if err != nil {
		return engine.Snapshot{}, false, fmt.Errorf("reconcile migration snapshots: %w", err)
	}
	var found []engine.Snapshot
	for _, snap := range listed {
		if !containsID(snap.Tags, key) {
			continue
		}
		if strings.TrimSpace(snap.ID) == "" ||
			!taggedOnly(snap.Tags, "dbm.target_id:", target.ID) ||
			!taggedOnly(snap.Tags, "dbm.destination_id:", dest.ID) ||
			!taggedOnly(snap.Tags, "dbm.kind:", string(target.Kind)) {
			return engine.Snapshot{}, false, fmt.Errorf("migration key %q has a conflicting snapshot scope in %s: snapshot %q", migrationKey, dest.Name, snap.ID)
		}
		found = append(found, snap)
	}
	if len(found) > 1 {
		return engine.Snapshot{}, false, fmt.Errorf("migration key %q has multiple committed snapshots in %s", migrationKey, dest.Name)
	}
	if len(found) == 0 {
		return engine.Snapshot{}, false, nil
	}
	return found[0], true, nil
}

// taggedOnly reports whether the tags give this name the value, and no other.
func taggedOnly(tags []string, name, value string) bool {
	seen := false
	for _, tag := range tags {
		if got, ok := strings.CutPrefix(tag, name); ok {
			if got != value {
				return false
			}
			seen = true
		}
	}
	return seen
}

func containsID(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

// Preflight performs the same read-only checks a run uses, without creating a
// run, staging source data, or writing to a repository.
func (s *service) Preflight(ctx context.Context, planID string) (preflight.Result, error) {
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return preflight.Result{}, ErrInvalidRun{Field: "plan_id", Reason: "required"}
	}
	plan, err := s.deps.Plans.PlanForRun(ctx, planID)
	if err != nil {
		return preflight.Result{}, err
	}
	return s.runPreflight(ctx, plan, ""), nil
}

// preflightAllowsProgress reports whether any planned target×destination unit
// survived preflight. It is the guard that keeps a per-target failure from
// becoming a plan-wide outage.
//
// A plan-scope incident (no targets, no destinations) is never survivable: it
// describes the plan itself rather than any unit, so there is nothing to
// attempt.
func preflightAllowsProgress(units []Unit, result preflight.Result) bool {
	for _, incident := range result.Incidents {
		if incident.Scope == failures.ScopePlan {
			return false
		}
	}
	for _, u := range units {
		_, targetBlocked := result.BlockedTargets[u.TargetID]
		_, destinationBlocked := result.BlockedDestinations[u.DestinationID]
		if !targetBlocked && !destinationBlocked {
			return true
		}
	}
	return false
}

// executeRun is the background worker body: it drives one created run through
// its persisted lifecycle (capturing → snapshotting → terminal), writing each
// target outcome as it lands so progress is durable before the run closes. It
// runs under the executor's base context, so a client disconnect cannot cancel
// it. It never returns an error — failures are persisted onto the run/outcomes.
func (s *service) executeRun(ctx context.Context, job RunJob) {
	defer job.work.Done()
	defer job.release()
	defer s.telling.over(job.RunID)
	ctx = job.work.Start(ctx)
	plan, err := s.deps.Plans.PlanForRun(ctx, job.PlanID)
	if err != nil {
		s.finishRun(ctx, job, RunFailed, fmt.Sprintf("resolve plan: %v", err), failures.Unknown, failures.CategoryExecution, "inspect the plan catalog and retry", 0, 0, 0)
		return
	}
	earlier, err := s.earlierAttempts(ctx, job.PlanID, job.RunID, job.Trigger)
	if err != nil {
		s.finishRun(ctx, job, RunFailed, err.Error(), failures.Unknown, failures.CategoryExecution, "repair catalog storage and retry the backup", 0, 0, 0)
		return
	}
	units := plan.units(earlier)
	plan = plan.narrowed(units)
	preflightResult := s.runPreflight(ctx, plan, job.RunID)
	if len(preflightResult.Incidents) > 0 {
		first := preflightResult.Incidents[0]
		var evidenceErrs []string
		if updater, ok := s.deps.Repo.(FailureUpdater); ok {
			if err := updater.UpdateRunFailure(ctx, job.RunID, first.Code, first.Category, first.NextAction); err != nil {
				s.logf("run %s persist preflight failure: %v", job.RunID, err)
				evidenceErrs = append(evidenceErrs, fmt.Sprintf("run failure: %v", err))
			}
		}
		if updater, ok := s.deps.Repo.(IncidentUpdater); ok {
			if err := updater.SavePreflightIncidents(ctx, job.RunID, preflightResult.Incidents); err != nil {
				s.logf("run %s persist preflight incidents: %v", job.RunID, err)
				evidenceErrs = append(evidenceErrs, fmt.Sprintf("preflight incidents: %v", err))
			}
		}
		// Abort the whole run only when nothing could succeed anyway — a
		// plan-scope incident, or every planned unit blocked by its target or
		// its destination. A target-scope incident belongs to that target
		// alone: aborting the plan for it would let one stale registration
		// silently stop every other backup, which is a far worse outcome than
		// the single failure that triggered it. When work remains, fall through
		// to the normal fan-out, where runOne blocks exactly the affected units
		// and the rest are backed up as usual.
		if !preflightAllowsProgress(units, preflightResult) {
			for _, u := range units {
				cause, targetBlocked := preflightResult.BlockedTargets[u.TargetID]
				if !targetBlocked {
					cause = preflightResult.BlockedDestinations[u.DestinationID]
				}
				if cause.Code == "" {
					// Backstop for a plan-scope incident, which has no
					// per-unit attribution to report.
					cause = first
				}
				o := TargetOutcome{
					TargetID: u.TargetID, DestinationID: u.DestinationID, Status: OutcomeBlocked,
					Error:       cause.Message + "; " + cause.NextAction,
					FailureCode: cause.Code, FailureCategory: cause.Category,
					StartedAt: preflightResult.CheckedAt, FinishedAt: s.deps.Clock.Now().UTC(),
				}
				if err := s.deps.Repo.SaveOutcome(ctx, job.RunID, o); err != nil {
					s.logf("run %s save preflight outcome %s/%s: %v", job.RunID, u.TargetID, u.DestinationID, err)
					evidenceErrs = append(evidenceErrs, fmt.Sprintf("outcome %s/%s: %v", u.TargetID, u.DestinationID, err))
				}
			}
			errMsg := preflightResult.Summary()
			if len(evidenceErrs) > 0 {
				errMsg += "; evidence_persistence_failed: " + strings.Join(evidenceErrs, " | ")
			}
			s.finishRun(ctx, job, RunFailed, errMsg, first.Code, first.Category, first.NextAction, 0, 0, len(units))
			return
		}
		if len(evidenceErrs) > 0 {
			s.logf("run %s preflight evidence persistence failed: %s", job.RunID, strings.Join(evidenceErrs, " | "))
		}
	}

	if err := s.deps.Repo.UpdateRunStatus(ctx, job.RunID, EventStartCapture); err != nil {
		s.logf("run %s -> capturing: %v", job.RunID, err)
		s.finishRun(ctx, job, RunFailed, fmt.Sprintf("could not persist capturing transition: %v", err), failures.Unknown, failures.CategoryExecution, "repair catalog storage and retry the backup", 0, 0, 0)
		return
	}

	stageBase, cleanup, err := s.stagingDir(ctx, job.RunID)
	if err != nil {
		s.finishRun(ctx, job, RunFailed, err.Error(), failures.Unknown, failures.CategoryExecution, "inspect staging storage and retry", 0, 0, 0)
		return
	}

	// The run transitions to snapshotting once the first target begins its
	// snapshot — guarded so the persisted transition happens exactly once even
	// under concurrent target fan-out.
	var (
		once          sync.Once
		lifecycleMu   sync.Mutex
		lifecycleErrs []string
	)
	onSnapshotStart := func() {
		once.Do(func() {
			if err := s.deps.Repo.UpdateRunStatus(ctx, job.RunID, EventStartSnapshot); err != nil {
				s.logf("run %s -> snapshotting: %v", job.RunID, err)
				lifecycleMu.Lock()
				lifecycleErrs = append(lifecycleErrs, fmt.Sprintf("snapshotting transition: %v", err))
				lifecycleMu.Unlock()
			}
		})
	}

	// Fan out target×destination units with bounded concurrency. Each runOne is
	// independent; outcomes persist as each completes (SaveOutcome). The tally
	// and the run-level snapshotting transition are guarded so partial-failure
	// isolation and cap-block-before-write hold unchanged under concurrency.
	var (
		mu                                   sync.Mutex
		succeeded, failed, blocked, warnings int
		evidenceErrs                         []string
		wg                                   sync.WaitGroup
	)
	sem := make(chan struct{}, s.targetConcurrencyFor(ctx, plan.DestinationIDs))
	for _, u := range units {
		wg.Add(1)
		sem <- struct{}{}
		go func(u Unit) {
			defer wg.Done()
			defer func() { <-sem }()
			o := s.runOne(ctx, job.RunID, u, plan.retention(u, earlier), stageBase, onSnapshotStart, preflightResult)
			if err := s.deps.Repo.SaveOutcome(ctx, job.RunID, o); err != nil {
				s.logf("run %s save outcome %s/%s: %v", job.RunID, u.TargetID, u.DestinationID, err)
				mu.Lock()
				evidenceErrs = append(evidenceErrs, fmt.Sprintf("outcome %s/%s: %v", u.TargetID, u.DestinationID, err))
				mu.Unlock()
			}
			mu.Lock()
			switch o.Status {
			case OutcomeSucceeded:
				succeeded++
			case OutcomeFailed:
				failed++
			case OutcomeBlocked:
				blocked++
			}
			if o.Warning != "" {
				warnings++
			}
			mu.Unlock()
		}(u)
	}
	wg.Wait()
	cleanupErr := cleanup()

	lifecycleMu.Lock()
	evidenceErrs = append(evidenceErrs, lifecycleErrs...)
	lifecycleMu.Unlock()

	status := RunCompleted // empty plan: vacuously complete
	if succeeded+failed+blocked > 0 {
		status = classifyTerminal(succeeded, failed, blocked)
	}
	if warnings > 0 && status == RunCompleted {
		status = RunPartialFailed
	}
	errMsg := preflightResult.Summary()
	if errMsg == "preflight ready" {
		errMsg = ""
	}
	if warnings > 0 {
		if errMsg != "" {
			errMsg += "; "
		}
		errMsg += fmt.Sprintf("retention_failed: %d outcome(s) left a source above keep_latest; see outcome warnings", warnings)
	}
	if len(evidenceErrs) > 0 {
		if errMsg != "" {
			errMsg += "; "
		}
		errMsg += "evidence_persistence_failed: " + strings.Join(evidenceErrs, " | ")
		if status == RunCompleted {
			status = RunPartialFailed
		}
	}
	if cleanupErr != nil {
		if errMsg != "" {
			errMsg += "; "
		}
		errMsg += "cleanup_failed: staging cleanup could not be completed"
		failed++
		if status == RunCompleted {
			status = RunPartialFailed
		}
	}
	code, category, next := failures.Code(""), failures.Category(""), ""
	if len(preflightResult.Incidents) > 0 {
		code, category, next = preflightResult.Incidents[0].Code, preflightResult.Incidents[0].Category, preflightResult.Incidents[0].NextAction
	}
	s.finishRun(ctx, job, status, errMsg, code, category, next, succeeded, failed, blocked)
}

// diskKeys names the disks these destinations lie on.
func (s *service) diskKeys(ctx context.Context, destinationIDs []string) []string {
	keys := make([]string, 0, len(destinationIDs))
	for _, id := range destinationIDs {
		if destination, err := s.deps.Destinations.DestinationForRun(ctx, id); err == nil {
			keys = append(keys, destinationreadiness.DiskKey(destination.DeviceIdentity, destination.ID))
		}
	}
	return keys
}

// targetConcurrencyFor keeps parallelism, except where the destination takes an
// exclusive host volume lease for the whole snapshot. That lease is held until
// the snapshot finishes, so parallel units to the same volume do not overlap:
// they queue behind the holder and every waiter past the lease readiness bound
// fails as destination_inaccessible. Running those units one at a time is the
// only shape that both keeps the lease's safety property and lets a long
// snapshot finish. A local filesystem destination without a strong device
// identity keeps the configured parallelism.
func (s *service) targetConcurrencyFor(ctx context.Context, destinationIDs []string) int {
	concurrency := s.targetConcurrency()
	if concurrency <= 1 || s.deps.Destinations == nil {
		return concurrency
	}
	for _, id := range destinationIDs {
		destination, err := s.deps.Destinations.DestinationForRun(ctx, id)
		if err != nil {
			continue
		}
		if requiresVolumeLease(destination) {
			s.logf("serializing targets for destination %s: it holds an exclusive host volume lease", destination.Name)
			return 1
		}
	}
	return concurrency
}

// requiresVolumeLease mirrors destinations.service.withVolumeOperationLease:
// a filesystem destination with a strong device identity and a bundle-relative
// path serializes every write through the host owner's lease.
func requiresVolumeLease(d DestinationForRun) bool {
	return d.BackendKind == "filesystem" && d.DeviceIdentity != nil && d.DeviceIdentity.StrongIdentity()
}

// targetConcurrency bounds in-run target×destination parallelism (>= 1).
func (s *service) targetConcurrency() int {
	if s.deps.TargetConcurrency < 1 {
		return defaultTargetConcurrency
	}
	return s.deps.TargetConcurrency
}

// finishRun persists the terminal state and emits the backup-outcome event.
func (s *service) finishRun(ctx context.Context, job RunJob, status RunStatus, errMsg string, code failures.Code, category failures.Category, nextAction string, succeeded, failed, blocked int) {
	event, err := terminalEvent(status)
	if err != nil {
		s.logf("run %s finish (%s): %v", job.RunID, status, err)
		return
	}
	if err := s.deps.Repo.FinishRun(ctx, job.RunID, event, errMsg, s.deps.Clock.Now().UTC()); err != nil {
		s.logf("run %s finish (%s): %v", job.RunID, status, err)
	} else {
		s.recordPlatformReceipts(ctx, job.RunID)
	}
	if updater, ok := s.deps.Repo.(FailureUpdater); ok && code != "" {
		if err := updater.UpdateRunFailure(ctx, job.RunID, code, category, nextAction); err != nil {
			s.logf("run %s finish failure evidence: %v", job.RunID, err)
		}
	}
	if s.deps.Events != nil {
		s.deps.Events.BackupOutcome(ctx, RunOutcomeEvent{
			RunID: job.RunID, PlanID: job.PlanID, Status: status,
			Succeeded: succeeded, Failed: failed, Blocked: blocked,
		})
	}
}

func (s *service) recordPlatformReceipts(ctx context.Context, runID string) {
	if s.deps.PlatformReceipts == nil {
		return
	}
	run, err := s.deps.Repo.GetRun(ctx, runID)
	if err != nil {
		s.logf("run %s platform receipt read: %v", runID, err)
		return
	}
	for _, outcome := range run.Outcomes {
		if outcome.Status != OutcomeSucceeded && outcome.Status != OutcomeFailed {
			continue
		}
		state, proof := "passed", outcome.SnapshotID
		if outcome.Status == OutcomeFailed {
			state, proof = "failed", outcome.Error
		}
		if err := s.deps.PlatformReceipts.Record(ctx, platformreceipts.Input{
			Capability: "backup", Outcome: state, Operation: run.ID,
			TargetID: outcome.TargetID, DestinationID: outcome.DestinationID,
			Proof: proof, ObservedAt: outcome.FinishedAt,
		}); err != nil {
			s.logf("run %s platform receipt %s/%s: %v", runID, outcome.TargetID, outcome.DestinationID, err)
		}
	}
}

func terminalEvent(status RunStatus) (RunEvent, error) {
	switch status {
	case RunCompleted:
		return EventComplete, nil
	case RunPartialFailed:
		return EventPartialFail, nil
	case RunFailed:
		return EventFail, nil
	default:
		return "", fmt.Errorf("%q is not a terminal run status", status)
	}
}

// Reconcile closes any run left in a non-terminal state by a crash/restart or a
// client disconnect that killed an in-flight backup. v1 policy is fail-not-
// resume: each orphan is marked failed with a reconciliation reason, or
// partial_failed when durable successful outcomes already exist. Resume is a
// deliberate future option (see docs/internal/PROBLEMS.md).
func (s *service) Reconcile(ctx context.Context) error {
	orphans, err := s.deps.Repo.ListNonTerminalRuns(ctx)
	if err != nil {
		return fmt.Errorf("reconcile: list non-terminal runs: %w", err)
	}
	const reason = "reconciled: process restarted while run was in-flight"
	for _, r := range orphans {
		// ListNonTerminalRuns is a compact query and does not load outcomes.
		// FinishRun validates terminal status against those durable outcomes,
		// so read the full run before selecting failed vs partial_failed.
		detail, err := s.deps.Repo.GetRun(ctx, r.ID)
		if err != nil {
			s.logf("reconcile run %s: load outcomes: %v", r.ID, err)
			continue
		}
		event := EventFail
		for _, outcome := range detail.Outcomes {
			if outcome.Status == OutcomeSucceeded {
				event = EventPartialFail
				break
			}
		}
		if err := s.deps.Repo.FinishRun(ctx, r.ID, event, reason, s.deps.Clock.Now().UTC()); err != nil {
			s.logf("reconcile run %s: %v", r.ID, err)
			continue
		}
		if updater, ok := s.deps.Repo.(FailureUpdater); ok {
			if err := updater.UpdateRunFailure(ctx, r.ID, failures.ProcessInterrupted, failures.CategoryExecution, "inspect the interrupted run and retry after the service is healthy"); err != nil {
				s.logf("reconcile run %s failure evidence: %v", r.ID, err)
			}
		}
	}
	if len(orphans) > 0 {
		s.logf("reconciled %d orphaned non-terminal run(s) to failed", len(orphans))
	}
	return nil
}

// StaleStagingAge is the age after which an abandoned per-run staging directory
// is removed at startup. A run that old can no longer be live; every in-process
// run is reconciled to terminal before this sweep runs.
const StaleStagingAge = 24 * time.Hour

// SweepStaleStaging removes per-run capture directories left behind by an
// interrupted process. Staging can hold a full copy of a source, so an
// abandoned directory is both wasted space and unnecessary retained data.
// Only directories older than StaleStagingAge are touched.
func (s *service) SweepStaleStaging(ctx context.Context) (int, error) {
	base, release, err := s.stagingBase(ctx, false)
	if err != nil || base == "" {
		return 0, err
	}
	defer release()
	entries, err := os.ReadDir(base)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("sweep staging: %w", err)
	}
	cutoff := s.deps.Clock.Now().UTC().Add(-StaleStagingAge)
	removed := 0
	for _, entry := range entries {
		run := strings.HasPrefix(entry.Name(), "dbm-run-")
		migration := s.deps.OpenScratch != nil && strings.HasPrefix(entry.Name(), "dbm-migration-")
		if !entry.IsDir() || (!run && !migration) {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(base, entry.Name())); err != nil {
			s.logf("sweep stale staging %s: %v", entry.Name(), err)
			continue
		}
		removed++
	}
	if removed > 0 {
		s.logf("removed %d abandoned staging director(ies) older than %s", removed, StaleStagingAge)
	}
	return removed, nil
}

// Shutdown drains the background executor, bounded by ctx.
func (s *service) Shutdown(ctx context.Context) error {
	return s.executor.Shutdown(ctx)
}

// runOne executes a single target × destination and returns its outcome. A
// failure here never aborts the run — the caller aggregates. onSnapshotStart is
// invoked once the capture succeeds and the snapshot is about to begin, so the
// run can record its capturing→snapshotting transition.
func (s *service) runOne(ctx context.Context, runID string, unit Unit, keep retention, stageBase string, onSnapshotStart func(), pf preflight.Result) TargetOutcome {
	targetID, destID := unit.TargetID, unit.DestinationID
	out := TargetOutcome{TargetID: targetID, DestinationID: destID, StartedAt: s.deps.Clock.Now().UTC()}
	finish := func(status OutcomeStatus, errMsg string) TargetOutcome {
		out.Status = status
		out.Error = errMsg
		out.FinishedAt = s.deps.Clock.Now().UTC()
		return out
	}
	if cause, ok := pf.BlockedDestinations[destID]; ok {
		out.FailureCode, out.FailureCategory = cause.Code, cause.Category
		return finish(OutcomeBlocked, cause.Message+"; "+cause.NextAction)
	}
	if cause, ok := pf.BlockedTargets[targetID]; ok {
		out.FailureCode, out.FailureCategory = cause.Code, cause.Category
		return finish(OutcomeBlocked, cause.Message+"; "+cause.NextAction)
	}

	target, err := s.deps.Targets.TargetForRun(ctx, targetID)
	if err != nil {
		cause := failures.Classify(err)
		out.FailureCode, out.FailureCategory = cause.Code, cause.Category
		return finish(OutcomeFailed, cause.Message)
	}
	dest, err := s.deps.Destinations.DestinationForRun(ctx, destID)
	if err != nil {
		cause := failures.Classify(err)
		out.FailureCode, out.FailureCategory = cause.Code, cause.Category
		return finish(OutcomeFailed, cause.Message)
	}
	capturer, err := s.deps.Sources.Capturer(target.Kind)
	if err != nil {
		cause := failures.Classify(err)
		out.FailureCode, out.FailureCategory = cause.Code, cause.Category
		return finish(OutcomeFailed, cause.Message)
	}
	if s.deps.WalletRecoveryGate != nil {
		release, err := s.deps.WalletRecoveryGate.BeginMutation(ctx, targetID, destID)
		if err != nil {
			out.FailureCode, out.FailureCategory = failures.DestinationInaccessible, failures.CategoryDestination
			return finish(OutcomeBlocked, "wallet recovery reservation blocks snapshot creation")
		}
		defer release()
	}

	stageDir := filepath.Join(stageBase, sanitize(targetID)+"_"+sanitize(destID))
	var mkErr error
	if s.deps.OpenScratch != nil {
		mkErr = os.Mkdir(stageDir, 0o700)
	} else {
		mkErr = os.MkdirAll(stageDir, 0o755)
	}
	if mkErr != nil {
		out.FailureCode, out.FailureCategory = failures.Unknown, failures.CategoryExecution
		return finish(OutcomeFailed, "staging directory could not be created")
	}

	artifact, err := capturer.Capture(ctx, sources.CaptureSpec{Locator: target.Locator, StageDir: stageDir, LeavesOut: target.LeavesOut})
	if err != nil {
		cause := failures.ClassifyCapture(err)
		out.FailureCode, out.FailureCategory = cause.Code, cause.Category
		return finish(OutcomeFailed, cause.Message)
	}
	out.Bytes = artifact.Bytes
	size, err := s.checkSize(ctx, unit, artifact.Bytes)
	if err != nil {
		out.FailureCode, out.FailureCategory = failures.PersistenceFailed, failures.CategoryExecution
		return finish(OutcomeFailed, "the size of the earlier backups could not be read, so nothing was written that could replace them")
	}
	if size.empty {
		cause := emptyCause(size.last)
		out.FailureCode, out.FailureCategory = cause.Code, cause.Category
		return finish(OutcomeBlocked, cause.Message+"; "+cause.NextAction)
	}
	database := target.Kind == sources.KindSQLite || target.Kind == sources.KindPostgres || target.Kind == sources.KindPostgresUsers
	if database && size.small {
		keep = keep.atLeastDays(databaseDays)
	}
	if size.shrunk != nil {
		if err := s.deps.Repo.SaveShrunk(ctx, *size.shrunk); err != nil {
			out.FailureCode, out.FailureCategory = failures.PersistenceFailed, failures.CategoryExecution
			return finish(OutcomeFailed, "it became much smaller, and that could not be written down, so nothing was written that could replace the earlier backups")
		}
		keep = keep.keepingAll()
	}

	// Storage-limit block: check BEFORE writing. Never evicts.
	blocked, reason, err := s.deps.Destinations.WouldBlock(ctx, destID, artifact.Bytes)
	if err != nil {
		out.FailureCode, out.FailureCategory = failures.DestinationCapacity, failures.CategoryCapacity
		return finish(OutcomeFailed, "destination capacity could not be checked")
	}
	if blocked {
		out.FailureCode, out.FailureCategory = failures.DestinationCapacity, failures.CategoryCapacity
		return finish(OutcomeBlocked, "storage cap reached: "+reason)
	}
	s.note(ctx, runID, reason)

	var snap engine.Snapshot
	enteredWrite := false
	var destinationGateErr error
	err = s.deps.Destinations.WithResolvedDestinationForWrite(ctx, destID, func(current DestinationForRun) error {
		enteredWrite = true
		if current.ID != dest.ID || current.Name != dest.Name || current.BackendKind != dest.BackendKind {
			destinationGateErr = errors.New("destination identity or backend changed after capture")
			return destinationGateErr
		}
		if onSnapshotStart != nil {
			onSnapshotStart()
			s.telling.says(runID, fmt.Sprintf("Writing to the backup store %q.%s", current.Name, openingTakes(dest.LastOpening)))
		}
		var createErr error
		meta := snapshotMetadata(runID, destID, target)
		meta.Compress = database
		if keep.wider {
			meta.Keep = keep.RetentionPolicy
		}
		snap, createErr = s.deps.Engine.SnapshotCreate(ctx, current.Name, artifact.Path, meta)
		return createErr
	})
	if err != nil {
		if destinationGateErr != nil {
			out.FailureCode, out.FailureCategory = failures.DestinationInaccessible, failures.CategoryDestination
			return finish(OutcomeFailed, "destination identity or backend changed between capture and snapshot creation")
		}
		if !enteredWrite {
			// The write gate failed before the callback ran: identity, mount,
			// filesystem verdict, bounded write probe, or the host volume lease.
			// Surface the real cause instead of blaming a readiness change that
			// may not have happened.
			cause := failures.Classify(err)
			if cause.Code == failures.Unknown {
				cause.Code, cause.Category = failures.DestinationInaccessible, failures.CategoryDestination
				cause.Message = "destination write gate failed before snapshot creation: " + failures.BoundedDetail(err)
			}
			out.FailureCode, out.FailureCategory = cause.Code, cause.Category
			return finish(OutcomeFailed, cause.Message)
		}
		cause := failures.Classify(err)
		out.FailureCode, out.FailureCategory = cause.Code, cause.Category
		return finish(OutcomeFailed, cause.Message)
	}
	out.SnapshotID = snap.ID
	if size.recovered {
		if err := s.deps.Repo.ForgetShrunk(ctx, unit); err != nil {
			s.logf("run %s: %v", runID, err) // The next run tries again.
		}
	}

	// Retention never undoes a good snapshot, but a source left above its bound
	// is a loud outcome warning (and a partial_failed run), never silent.
	if keep.RetentionPolicy != (engine.RetentionPolicy{}) {
		out.Warning = s.enforceRetention(ctx, runID, dest, snap.Source, keep.RetentionPolicy)
	}
	return finish(OutcomeSucceeded, "")
}

// maxRetentionDetail bounds the engine error carried into a persisted warning.
const maxRetentionDetail = 400

// enforceRetention bounds the snapshot's recorded source to keepLatest and
// returns "" only when the source provably holds at most keepLatest snapshots.
// It acts on the source kopia recorded, not the captured path: the override
// source makes those differ, and a policy on the path governs nothing.
func (s *service) enforceRetention(ctx context.Context, runID string, destination DestinationForRun, source string, policy engine.RetentionPolicy) string {
	if strings.TrimSpace(source) == "" {
		return "retention_failed: kopia did not report the snapshot source, so retention was not applied"
	}
	var remaining int
	var destinationErr error
	enteredRetention := false
	// Retention deletes from the same repository the snapshot just went to, so
	// it goes through the same write gate. Because the gate is one pure verdict
	// with no caller-supplied policy, a destination that accepted the snapshot
	// cannot then refuse to prune it.
	err := s.deps.Destinations.WithResolvedDestinationForWrite(ctx, destination.ID, func(current DestinationForRun) error {
		if current.ID != destination.ID || current.Name != destination.Name || current.BackendKind != destination.BackendKind {
			destinationErr = errors.New("destination identity or backend changed before retention")
			return destinationErr
		}
		enteredRetention = true
		var applyErr error
		remaining, applyErr = s.deps.Engine.ApplyRetention(ctx, current.Name, source, policy)
		return applyErr
	})
	if err != nil {
		s.logf("run %s retention repo=%s source=%s: %v", runID, destination.Name, source, err)
		if destinationErr != nil || !enteredRetention {
			return "retention_failed: destination readiness or identity changed before retention; existing snapshots were kept"
		}
		detail := err.Error()
		if len(detail) > maxRetentionDetail {
			detail = detail[:maxRetentionDetail] + "..."
		}
		return fmt.Sprintf("retention_failed: GFS policy could not be applied to %s: %s", source, detail)
	}
	maxRetained := policy.KeepLatest + policy.KeepHourly + policy.KeepDaily + policy.KeepWeekly + policy.KeepMonthly + policy.KeepAnnual
	if remaining > maxRetained {
		return fmt.Sprintf("retention_failed: %s still holds %d snapshots after expiry; configured tiers allow at most %d", source, remaining, maxRetained)
	}
	return ""
}

func (s *service) GetRun(ctx context.Context, id string) (Run, error) {
	run, err := s.deps.Repo.GetRun(ctx, id)
	return s.telling.on(run), err
}

func (s *service) ListRuns(ctx context.Context, planID string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = defaultRunListLimit
	}
	list, err := s.deps.Repo.ListRuns(ctx, strings.TrimSpace(planID), limit)
	for i := range list {
		list[i] = s.telling.on(list[i])
	}
	return list, err
}

func (s *service) ListTargetStatus(ctx context.Context, targetIDs []string) ([]TargetStatus, error) {
	if len(targetIDs) == 0 && s.deps.ActiveTargets != nil {
		activeIDs, err := s.deps.ActiveTargets.ActiveTargetIDs(ctx)
		if err != nil {
			return nil, err
		}
		if len(activeIDs) == 0 {
			return []TargetStatus{}, nil
		}
		targetIDs = activeIDs
	}
	statuses, err := s.deps.Repo.TargetStatuses(ctx, targetIDs)
	if err != nil {
		return nil, err
	}
	now := s.deps.Clock.Now().UTC()
	// Next scheduled fire per target (best-effort: a failure here must not break
	// the freshness rollup, which is load-bearing for /health and the UI).
	var nextByTarget map[string]time.Time
	scheduleKnown := false
	if s.deps.NextSchedule != nil {
		if m, err := s.deps.NextSchedule.NextScheduledByTarget(ctx); err != nil {
			s.logf("next-scheduled lookup: %v", err)
		} else {
			nextByTarget = m
			scheduleKnown = true
		}
	}
	for i := range statuses {
		_, scheduled := nextByTarget[statuses[i].TargetID]
		statuses[i].Overdue = isOverdue(statuses[i], now, s.deps.OverdueAfter, scheduled, scheduleKnown)
		if !statuses[i].LastSuccessAt.IsZero() {
			if age := now.Sub(statuses[i].LastSuccessAt); age > 0 {
				statuses[i].LastSuccessAgeSeconds = int64(age.Seconds())
			}
		}
		if next, ok := nextByTarget[statuses[i].TargetID]; ok {
			statuses[i].NextScheduledAt = next.UTC()
		}
	}
	return statuses, nil
}

func (s *service) ListTargetDestinationStatus(ctx context.Context, targetIDs []string) ([]TargetDestinationStatus, error) {
	return s.deps.Repo.TargetDestinationStatuses(ctx, targetIDs)
}

// isOverdue is the single freshness rule shared by every surface (CLI, /health,
// UI): a target is overdue when its last run failed or partial-failed, it has
// never succeeded, or a scheduled target's last success is older than the
// overdue threshold. Manual-only targets do not accrue age-based overdue state.
// If schedule lookup fails, retain the age check so an outage does not mask
// stale protection. A non-positive threshold disables only the age component.
//
// A source that is not there is no failed backup: an app may never write an
// optional file. Such a target is overdue only by the age of the good backup it
// once had, because then something has disappeared.
func isOverdue(s TargetStatus, now time.Time, after time.Duration, scheduled, scheduleKnown bool) bool {
	if s.SourceMissing() {
		if s.LastSuccessAt.IsZero() {
			return false
		}
	} else if s.LastRunStatus == RunFailed || s.LastRunStatus == RunPartialFailed || s.LastSuccessAt.IsZero() {
		return true
	}
	return after > 0 && (!scheduleKnown || scheduled) && now.Sub(s.LastSuccessAt) > after
}

func (s *service) GetRunStats(ctx context.Context, planID string) (RunStats, error) {
	planID = strings.TrimSpace(planID)
	var (
		runs []Run
		err  error
	)
	if reader, ok := s.deps.Repo.(StatsWindowReader); ok {
		runs, err = reader.StatsWindow(ctx, planID, statsWindow)
	} else {
		runs, err = s.deps.Repo.ListRuns(ctx, planID, statsWindow)
	}
	if err != nil {
		return RunStats{}, err
	}
	return computeRunStats(runs), nil
}

func (s *service) BrowseSnapshot(ctx context.Context, destinationID, snapshotID, path string) ([]engine.SnapshotEntry, error) {
	var entries []engine.SnapshotEntry
	err := s.deps.Destinations.WithResolvedDestination(ctx, destinationID, func(dest DestinationForRun) error {
		if dest.ID != destinationID {
			return errors.New("destination identity changed")
		}
		var browseErr error
		entries, browseErr = s.deps.Engine.BrowseSnapshot(ctx, dest.Name, snapshotID, path)
		return browseErr
	})
	return entries, err
}

// stagingBase resolves the parent directory for per-run staging. It is shared
// by staging creation and the startup sweep so both always agree.
func (s *service) stagingBase(ctx context.Context, create bool) (string, func(), error) {
	if s.deps.OpenScratch != nil {
		return s.deps.OpenScratch(ctx, "staging", create)
	}
	if s.deps.StagingRoot != "" {
		return s.deps.StagingRoot, func() {}, nil
	}
	if s.deps.RoutedRoots != nil {
		dataRoot, err := s.deps.RoutedRoots.Pick(ctx, storage.ClassData)
		if err != nil {
			return "", nil, fmt.Errorf("staging root: %w", err)
		}
		return filepath.Join(dataRoot, "staging"), func() {}, nil
	}
	return os.TempDir(), func() {}, nil
}

// stagingDir creates a per-run staging directory and returns a cleanup func.
func (s *service) stagingDir(ctx context.Context, runID string) (string, func() error, error) {
	base, release, err := s.stagingBase(ctx, true)
	if err != nil {
		return "", func() error { return nil }, err
	}
	dir := filepath.Join(base, "dbm-run-"+sanitize(runID))
	if s.deps.OpenScratch != nil {
		err = os.Mkdir(dir, 0o700)
	} else {
		err = os.MkdirAll(dir, 0o755)
	}
	if err != nil {
		release()
		return "", func() error { return nil }, fmt.Errorf("staging dir: %w", err)
	}
	if s.deps.OpenScratch == nil && s.deps.RoutedRoots != nil && s.deps.StagingRoot == "" {
		s.deps.RoutedRoots.RecordWrite(ctx)
	}
	return dir, func() error {
		defer release()
		return os.RemoveAll(dir)
	}, nil
}

// snapshotMetadata builds the self-identifying kopia metadata stamped on each
// snapshot so a standalone `kopia snapshot list --json` can attribute it to a
// DBM owner/name/kind/run/destination without DBM running. It deliberately
// omits the target locator (potentially sensitive) and never carries a secret.
func snapshotMetadata(runID, destID string, target TargetForRun) engine.SnapshotMetadata {
	owner := strings.TrimSpace(target.Owner)
	name := strings.TrimSpace(target.Name)
	ref := name
	if owner != "" {
		ref = owner + "/" + name
	}
	tags := []string{
		"dbm:true",
		"dbm.target_id:" + target.ID,
		"dbm.kind:" + string(target.Kind),
		"dbm.run_id:" + runID,
		"dbm.destination_id:" + destID,
	}
	if owner != "" {
		tags = append(tags, "dbm.owner:"+owner)
	}
	if name != "" {
		tags = append(tags, "dbm.name:"+name)
	}
	if strings.HasPrefix(runID, "db4-") {
		tags = append(tags, "dbm.migration_key:"+strings.TrimPrefix(runID, "db4-"))
	}
	return engine.SnapshotMetadata{
		Description:    fmt.Sprintf("Data Backup Manager target %s run %s", ref, runID),
		OverrideSource: "dbm://" + ref,
		Tags:           tags,
	}
}

// sanitize keeps path fragments filesystem-safe.
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, s)
}
