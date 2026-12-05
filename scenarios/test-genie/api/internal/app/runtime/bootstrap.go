package runtime

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"test-genie/agentmanager"
	appelig "test-genie/internal/app/eligibility"
	apprun "test-genie/internal/app/runs"
	appvalidation "test-genie/internal/app/validation"
	"test-genie/internal/dbexec"
	"test-genie/internal/eligibility"
	"test-genie/internal/execution"
	"test-genie/internal/frozenreplay"
	"test-genie/internal/orchestrator"
	"test-genie/internal/orchestrator/phases"
	"test-genie/internal/playbooksclaims"
	"test-genie/internal/remediation"
	"test-genie/internal/requirements"
	"test-genie/internal/runmanager"
	"test-genie/internal/scenarios"
	"test-genie/internal/selfhealthsnapshots"
	sharedartifacts "test-genie/internal/shared/artifacts"
	sharedruns "test-genie/internal/shared/runs"
	"test-genie/internal/validationbroker"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/demand"
	"github.com/vrooli/maturity-go/assessment"
	"github.com/vrooli/vrooli/packages/artifactpaths"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"

	// Register modernc.org/sqlite as the pure-Go "sqlite" driver.
	_ "modernc.org/sqlite"
)

// Bootstrapped holds the concrete dependencies needed by the HTTP server.
type Bootstrapped struct {
	DB *database.RoutedDB
	// HealthDB is a dedicated, read-only lifecycle probe connection. It is
	// intentionally separate from the single runtime SQLite pool so background
	// analytics cannot make lifecycle health queue behind ordinary work.
	HealthDB            dbexec.HealthProbe
	ExecutionRepo       *execution.SuiteExecutionRepository
	ExecutionHistory    execution.ExecutionHistory
	ExecutionService    *execution.SuiteExecutionService
	ExecutionPlanner    execution.ExecutionPlanner
	RunManager          *runmanager.Manager
	ScenarioService     *scenarios.ScenarioDirectoryService
	PhaseCatalog        phaseCatalogProvider
	AgentService        *agentmanager.AgentService
	RemediationService  *remediation.Service
	RemediationLauncher remediation.Launcher
	RequirementsSyncer  *RequirementsSyncerAdapter
	PlaybooksClaims     *playbooksclaims.Service
	EligibilityService  *appelig.Service
	RunsService         *apprun.Service
	ValidationService   *appvalidation.Service
	ReceiptService      *validationbroker.Service
	FrozenReplayService *frozenreplay.Service
	// StartBackground is invoked by the HTTP transport only after its listener is
	// accepting requests. Expensive advisory work must never begin while the
	// lifecycle health endpoint is still competing for the one SQLite connection.
	StartBackground func(context.Context)
	SweepStatus     *selfhealthsnapshots.StatusStore
}

// RequirementsSyncerAdapter adapts the requirements.Service to a simple Sync interface.
type RequirementsSyncerAdapter struct {
	svc *requirements.Service
}

// Sync performs requirements synchronization for a scenario directory. The
// structured sync report is discarded here; callers of this adapter only need
// success/failure.
func (a *RequirementsSyncerAdapter) Sync(ctx context.Context, scenarioDir string) error {
	_, err := a.svc.Sync(ctx, requirements.SyncInput{
		ScenarioDir: scenarioDir,
	})
	return err
}

type phaseCatalogProvider interface {
	DescribePhases() []phases.Descriptor
	GlobalPhaseToggles() (orchestrator.PhaseToggleConfig, error)
	SaveGlobalPhaseToggles(orchestrator.PhaseToggleConfig) (orchestrator.PhaseToggleConfig, error)
}

// BuildDependencies wires the runtime config into the persistence + orchestrator services.
func BuildDependencies(cfg *Config) (*Bootstrapped, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config is required")
	}
	// database.Open returns a *RoutedDB: at startup (no test mode) every query
	// goes to the primary pool, but the handle can route per-request to a test
	// pool installed via RoutingService — the in-place routed e2e path test-genie
	// uses to test scenarios (and itself) without a restart.
	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		DSN:          cfg.DatabaseDSN,
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}
	if err := ensureDatabaseSchema(db); err != nil {
		return nil, fmt.Errorf("failed to apply database schema: %w", err)
	}
	healthDB, err := openHealthDatabase(cfg.DatabaseDSN)
	if err != nil {
		return nil, fmt.Errorf("failed to open dedicated health database: %w", err)
	}

	runner, err := orchestrator.NewSuiteOrchestrator(cfg.ScenariosRoot)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize orchestrator: %w", err)
	}
	runner.SetDemandLeaseClient(demand.Client{})

	executionRepo := execution.NewSuiteExecutionRepository(db)
	runner.SetPhaseCostEstimator(executionRepo)
	capacityBroker, capacityErr := sharedcapacity.NewBroker(context.Background(), "")
	if capacityErr != nil {
		log.Printf("[test-genie] phase capacity broker unavailable; scheduler will serialize: %v", capacityErr)
	} else {
		runner.SetCapacityBroker(capacityBroker)
	}
	executionHistory := execution.NewExecutionHistoryService(executionRepo)
	executionPlanner := execution.NewExecutionPlanService(runner, executionRepo)
	runner.SetAdaptivePlanResolver(executionPlanner)
	scenarioRepo := scenarios.NewScenarioDirectoryRepository(db)
	scenarioLister := scenarios.NewVrooliScenarioLister()
	scenarioService := scenarios.NewScenarioDirectoryService(scenarioRepo, scenarioLister, cfg.ScenariosRoot)

	executionSvc := execution.NewSuiteExecutionService(runner, executionRepo)
	var readinessReporter *execution.DeploymentManagerReadinessReporter
	configuredReporter, reporterErr := execution.NewConfiguredDeploymentManagerReadinessReporter(context.Background())
	if reporterErr != nil {
		log.Printf("[test-genie] deployment-manager readiness reporter unavailable: %v", reporterErr)
	} else if configuredReporter != nil {
		readinessReporter = configuredReporter
		executionSvc.SetReadinessReporter(readinessReporter)
	}
	executionSvc.SetRetentionCollector(func(ctx context.Context, scenario string) {
		artifactRoot, resolveErr := artifactpaths.ScenarioRoot(scenario)
		if resolveErr != nil {
			log.Printf("run retention path resolution failed for %s: %v", scenario, resolveErr)
			return
		}
		report, err := sharedruns.NewRetentionService(artifactRoot, sharedruns.DefaultRetentionPolicy()).WithDetailStore(executionRepo).Collect(ctx)
		if err != nil {
			log.Printf("run retention failed for %s: %v", scenario, err)
		} else if len(report.Deleted) > 0 {
			log.Printf("run retention reclaimed %d run(s) for %s; triggered_bounds=%s", len(report.Deleted), scenario, strings.Join(report.TriggeredBounds, ","))
		}
	})

	// The run manager owns durable run execution decoupled from any client
	// request: it is the single engine every door (blocking REST, SSE gateway,
	// Connect run surface) funnels through, so a run survives client cancellation.
	runManager := runmanager.New(executionSvc, cfg.ScenariosRoot).WithArtifactRootResolver(artifactpaths.ScenarioRoot).WithRunClaimReleaser(capacityBroker).WithSuiteEnvelopeProvider(executionRepo.SuiteEnvelopeEstimates).SetCapacityBroker(capacityBroker).EnableAdaptiveConcurrency()
	if swept, err := runManager.Sweep(); err != nil {
		log.Printf("[test-genie] run-index startup sweep failed: %v", err)
	} else if swept > 0 {
		log.Printf("[test-genie] startup sweep: marked %d orphaned in-progress run(s) aborted", swept)
	}

	claimsRepo := playbooksclaims.NewSqliteRepository(db)
	if err := playbooksclaims.Migrate(context.Background(), db); err != nil {
		return nil, fmt.Errorf("migrate playbooks claims storage: %w", err)
	}
	claimsService := playbooksclaims.NewService(playbooksclaims.Config{Repo: claimsRepo})
	runner.SetClaims(claimsService)

	// Construct the routed-test-db eligibility checker once at process startup
	// for the Connect EligibilityService handler.
	routingEligibility := eligibility.NewCheckerWithRepoRoot(repoRootFromScenariosRoot(cfg.ScenariosRoot))
	eligibilityService := appelig.NewService(routingEligibility, cfg.ScenariosRoot)

	// RunsService exposes the append-only run index AND the durable run
	// lifecycle (start/follow/wait/abort/status) over Connect-RPC, delegating
	// execution to the run manager.
	runsService := apprun.NewService(cfg.ScenariosRoot, runManager, executionPlanner, executionRepo)
	if readinessReporter != nil {
		readinessReporter.SetReleaseComparator(releaseComparator{service: runsService})
	}
	runsService.SetCostSource(executionRepo)
	runsService.SetStoredMetricsProbe(func(ctx context.Context, phase string) bool {
		present, err := executionRepo.HasPersistedMetrics(ctx, phase)
		return err == nil && present
	})
	runsService.SetRetentionStore(executionRepo)

	// Provider-conformance ScenarioValidationService: Test Genie's own
	// descriptor-backed phase. The maturity spec comes from Test Genie's own
	// .vrooli/test-genie.json; a load failure disables the handler with a log
	// line rather than blocking startup.
	repoRoot := repoRootFromScenariosRoot(cfg.ScenariosRoot)
	conformanceSpec, specErr := assessment.LoadSpecFromScenario(filepath.Join(cfg.ScenariosRoot, "test-genie"))
	if specErr != nil {
		log.Printf("[test-genie] provider-conformance maturity spec unavailable: %v", specErr)
	}
	validationService := appvalidation.NewService(log.Default(), repoRoot, conformanceSpec)
	identityResolver := validationbroker.NewContentIdentityResolver(repoRoot, 32<<20).
		WithControlPlaneInputs().
		WithExecutionPlanner(executionPlanner).
		WithWorkspaceSandboxSeals(validationbroker.LiveWorkspaceSandboxSealOwner{}).
		WithFrozenEvaluatorBundles(validationbroker.LiveFrozenEvaluatorBundleOwner{})
	runProducer := validationbroker.NewRunProducer(runManager, identityResolver).
		WithGCTEvidence(validationbroker.NewLiveGCTEvidenceClient()).
		WithExecutionPlanner(executionPlanner).
		WithFrozenReplayTestRunner(validationbroker.LiveFrozenReplayTestRunner{}).
		WithRepositoryTestRunner(validationbroker.LiveRepositoryTestRunner{})
	receiptRepo := validationbroker.NewRepository(db)
	receiptService := validationbroker.NewService(receiptRepo, runProducer)
	receiptService.SetProducer(runProducer)
	receiptService.SetIdentityResolver(identityResolver)
	receiptService.SetEvidenceDeclarationResolver(validationbroker.DescriptorEvidenceResolver{RepoRoot: repoRoot})
	receiptService.SetRetainedEvidenceAdmission(runArtifactEvidenceAdmission{runs: runsService})
	frozenReplayService, err := frozenreplay.NewService(context.Background(), db, validationbroker.FrozenReplayEvidenceVerifier{Receipts: receiptRepo, Runs: runManager})
	if err != nil {
		return nil, fmt.Errorf("initialize frozen replay receipt owner: %w", err)
	}
	if recovered, err := receiptService.Recover(context.Background()); err != nil {
		return nil, fmt.Errorf("recover validation receipts: %w", err)
	} else if recovered > 0 {
		log.Printf("[test-genie] validation receipt startup recovery: reattached %d producer(s)", recovered)
	}

	// Persisted self-health trend store. Its advisory sweeper is deliberately
	// constructed here but started by the serving transport after it owns a
	// listening socket; dependency construction must remain foreground-only.
	// The read path (GetSelfHealth trend delta/series) composes the repo; the
	// sweeper is the sole writer, digest-deduped + env-disableable.
	selfHealthSnapshots := selfhealthsnapshots.NewSqliteRepository(db)
	sweepStatus := &selfhealthsnapshots.StatusStore{}
	runsService.SetSnapshotReader(selfHealthSnapshots)
	selfHealthJob := func(ctx context.Context) {
		runSelfHealthSweeper(ctx, selfHealthSnapshots, newSelfHealthRollupBuilder(executionRepo, repoRootFromScenariosRoot(cfg.ScenariosRoot)), sweepStatus, poolSweepObserver(db.Primary(), sweepStatus))
	}

	// GetFleetHealth aggregates stored runs across the fleet (Stage 3 fleet
	// backbone, read side). The roster lists on-disk scenario directories so the
	// ledger can surface never-tested-in-window coverage gaps honestly.
	runsService.SetFleetSource(executionRepo, fleetRosterFromScenariosRoot(cfg.ScenariosRoot))

	// Priority-weighted background fleet scheduler (Stage 3 fleet backbone).
	// DEFAULT-OFF: it cycles real full suites across the fleet only when
	// explicitly enabled via TEST_GENIE_FLEET_SCHEDULER_ENABLED, bounded by
	// concurrency + per-cycle + wall-clock budgets, and respects the run
	// manager's one-in-progress-per-scenario invariant.
	fleetSchedulerJob := func(ctx context.Context) { runFleetScheduler(ctx, runManager) }

	// Create agent-manager service
	agentEnabled := os.Getenv("AGENT_MANAGER_ENABLED") != "false"
	profileKey := os.Getenv("AGENT_MANAGER_PROFILE_KEY")
	if profileKey == "" {
		profileKey = "test-genie/generation"
	}

	agentService := agentmanager.NewAgentService(agentmanager.Config{
		ProfileKey: profileKey,
		Timeout:    30 * time.Second,
		Enabled:    agentEnabled,
	})

	// Agent initialization is advisory and must share the serving lifetime with
	// every other background job; it cannot compete with listener startup.
	var agentInitializationJob func(context.Context)
	if agentEnabled {
		agentInitializationJob = func(parent context.Context) {
			ctx, cancel := context.WithTimeout(parent, 30*time.Second)
			defer cancel()
			if err := agentService.Initialize(ctx); err != nil {
				log.Printf("[agent-manager] Warning: failed to initialize profile: %v", err)
			}
		}
	}
	background := NewBackgroundCoordinator(selfHealthJob, fleetSchedulerJob, agentInitializationJob)

	remediationService := remediation.NewService(remediation.NewSQLiteRepository(db), nil)
	if err := remediation.Migrate(context.Background(), db); err != nil {
		return nil, fmt.Errorf("migrate remediation storage: %w", err)
	}
	remediationLauncher := remediation.NewAgentManagerAdapter(agentService)

	// Create requirements syncer
	reqSyncer := &RequirementsSyncerAdapter{
		svc: requirements.NewService(),
	}

	return &Bootstrapped{
		DB:                  db,
		HealthDB:            healthDB,
		ExecutionRepo:       executionRepo,
		ExecutionHistory:    executionHistory,
		ExecutionService:    executionSvc,
		ExecutionPlanner:    executionPlanner,
		RunManager:          runManager,
		ScenarioService:     scenarioService,
		PhaseCatalog:        runner,
		AgentService:        agentService,
		RemediationService:  remediationService,
		RemediationLauncher: remediationLauncher,
		RequirementsSyncer:  reqSyncer,
		PlaybooksClaims:     claimsService,
		EligibilityService:  eligibilityService,
		RunsService:         runsService,
		ValidationService:   validationService,
		ReceiptService:      receiptService,
		FrozenReplayService: frozenReplayService,
		StartBackground:     background.Start,
		SweepStatus:         sweepStatus,
	}, nil
}

type releaseComparator struct {
	service *apprun.Service
}

func (c releaseComparator) CompareRelease(ctx context.Context, target, predecessor, current string) (execution.ReleaseComparison, error) {
	if c.service == nil {
		return execution.ReleaseComparison{}, fmt.Errorf("runs service is not configured")
	}
	response, err := c.service.CompareRuns(ctx, connect.NewRequest(&runspb.CompareRunsRequest{Target: target, RunIdA: predecessor, RunIdB: current}))
	if err != nil {
		return execution.ReleaseComparison{}, err
	}
	return execution.ReleaseComparison{
		Verdict:       response.Msg.GetVerdict(),
		Behavior:      response.Msg.GetBehavior(),
		Coverage:      response.Msg.GetCoverage(),
		Compatibility: response.Msg.GetCompatibility(),
		Provenance:    response.Msg.GetProvenance(),
	}, nil
}

func openHealthDatabase(dsn string) (dbexec.HealthProbe, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return db, nil
}

type runArtifactEvidenceAdmission struct{ runs *apprun.Service }

func (a runArtifactEvidenceAdmission) Verify(ctx context.Context, set *scenariovalidationv1.RetainedEvidenceSet) error {
	if a.runs == nil || set == nil {
		return fmt.Errorf("run artifact service is unavailable")
	}
	listed, err := a.runs.ListRunArtifacts(ctx, connect.NewRequest(&runspb.ListRunArtifactsRequest{Target: set.GetTarget(), RunId: set.GetRunId()}))
	if err != nil {
		if invalidRetainedArtifactStatus(err) {
			return &validationbroker.InvalidRetainedEvidenceError{Cause: err}
		}
		return err
	}
	if listed.Msg.GetLegacyDiscovered() {
		return &validationbroker.InvalidRetainedEvidenceError{Cause: errors.New("legacy-discovered run artifacts cannot be admitted as retained evidence")}
	}
	if listed.Msg.GetDigest() != set.GetCatalogDigest() {
		return &validationbroker.InvalidRetainedEvidenceError{Cause: errors.New("retained evidence catalog digest changed")}
	}
	byID := make(map[string]*runspb.ArtifactRef, len(listed.Msg.GetArtifacts()))
	for _, artifact := range listed.Msg.GetArtifacts() {
		byID[artifact.GetId()] = artifact
	}
	for _, ref := range set.GetArtifacts() {
		artifact := byID[ref.GetArtifactId()]
		if artifact == nil || artifact.GetProvenance() != runspb.ArtifactProvenance_ARTIFACT_PROVENANCE_CATALOG || artifact.GetKind() != ref.GetKind() || artifact.GetSizeBytes() != ref.GetSizeBytes() {
			return &validationbroker.InvalidRetainedEvidenceError{Cause: fmt.Errorf("retained artifact %q is missing or differs from its catalog entry", ref.GetArtifactId())}
		}
		if ref.GetProducer() != set.GetTarget() {
			return &validationbroker.InvalidRetainedEvidenceError{Cause: errors.New("retained artifact producer does not match its target")}
		}
		_, path, resolveErr := a.runs.ResolveArtifactByID(set.GetTarget(), set.GetRunId(), ref.GetArtifactId())
		if resolveErr != nil {
			if errors.Is(resolveErr, sharedartifacts.ErrArtifactNotFound) || errors.Is(resolveErr, sharedartifacts.ErrUnsafeArtifact) || errors.Is(resolveErr, sharedartifacts.ErrInvalidArtifactCatalog) || errors.Is(resolveErr, sharedartifacts.ErrUnsupportedArtifactCatalogVersion) || errors.Is(resolveErr, sharedruns.ErrRunNotFound) || errors.Is(resolveErr, os.ErrNotExist) {
				return &validationbroker.InvalidRetainedEvidenceError{Cause: resolveErr}
			}
			return resolveErr
		}
		file, openErr := os.Open(path)
		if openErr != nil {
			if errors.Is(openErr, os.ErrNotExist) {
				return &validationbroker.InvalidRetainedEvidenceError{Cause: openErr}
			}
			return openErr
		}
		data, readErr := io.ReadAll(io.LimitReader(file, (16<<20)+1))
		closeErr := file.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		if len(data) > 16<<20 {
			return &validationbroker.InvalidRetainedEvidenceError{Cause: errors.New("retained artifact exceeds the admission read bound")}
		}
		digest := sha256.Sum256(data)
		if hex.EncodeToString(digest[:]) != ref.GetChecksum() {
			return &validationbroker.InvalidRetainedEvidenceError{Cause: fmt.Errorf("retained artifact %q checksum differs from its catalog bytes", ref.GetArtifactId())}
		}
	}
	return nil
}

func (a runArtifactEvidenceAdmission) Pin(ctx context.Context, receiptID string, set *scenariovalidationv1.RetainedEvidenceSet) error {
	if err := a.Verify(ctx, set); err != nil {
		return err
	}
	_, err := a.runs.PinRun(ctx, connect.NewRequest(&runspb.PinRunRequest{Target: set.GetTarget(), RunId: set.GetRunId(), PinnedBy: "validation:" + receiptID, Reason: "retained evidence consumer " + receiptID}))
	if invalidRetainedArtifactStatus(err) {
		return &validationbroker.InvalidRetainedEvidenceError{Cause: err}
	}
	return err
}

func invalidRetainedArtifactStatus(err error) bool {
	if err == nil {
		return false
	}
	code := connect.CodeOf(err)
	return code == connect.CodeInvalidArgument || code == connect.CodeNotFound || code == connect.CodeFailedPrecondition
}

func (a runArtifactEvidenceAdmission) Release(ctx context.Context, receiptID string, set *scenariovalidationv1.RetainedEvidenceSet) error {
	if a.runs == nil || set == nil {
		return fmt.Errorf("run artifact service is unavailable")
	}
	_, err := a.runs.UnpinRun(ctx, connect.NewRequest(&runspb.UnpinRunRequest{Target: set.GetTarget(), RunId: set.GetRunId(), PinnedBy: "validation:" + receiptID}))
	return err
}
