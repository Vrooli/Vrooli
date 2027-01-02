package wiring

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"strings"
	"time"

	"agent-manager/internal/adapters/artifact"
	"agent-manager/internal/adapters/database"
	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/researchdesk"
	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/sandbox"
	"agent-manager/internal/adapters/webconsole"
	agentconfig "agent-manager/internal/config"
	"agent-manager/internal/domain"
	durabilitysource "agent-manager/internal/durability"
	"agent-manager/internal/eventlog"
	"agent-manager/internal/handlers"
	healthstore "agent-manager/internal/health"
	"agent-manager/internal/hookreceipt"
	"agent-manager/internal/identity"
	"agent-manager/internal/interventions"
	"agent-manager/internal/invocationreadmodel"
	investigationlearning "agent-manager/internal/learning"
	analyticsmeasures "agent-manager/internal/measures"
	"agent-manager/internal/modelpolicydrift"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/orchestration/obs"
	"agent-manager/internal/orchestration/spawn"
	"agent-manager/internal/outcomeledger"
	"agent-manager/internal/permissionpolicy"
	"agent-manager/internal/piimask"
	"agent-manager/internal/pricing"
	"agent-manager/internal/pricing/providers"
	"agent-manager/internal/promptmanager"
	"agent-manager/internal/repository"
	"agent-manager/internal/researchbudget"
	"agent-manager/internal/rolepolicy"
	"agent-manager/internal/runstate"
	"agent-manager/internal/storage"
	"agent-manager/internal/structuredresult"
	"agent-manager/internal/supervision"
	"agent-manager/internal/toolfacts"
	"agent-manager/internal/usageattribution"
	"agent-manager/internal/usageforecast"
	"agent-manager/internal/usagemodes"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/memoryclient"
	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/api-core/servicetoken"
	"github.com/vrooli/cli-core/usagemode"
)

// OrchestratorDependencies is the runtime service graph assembled by the
// composition root. It keeps main free of construction details while making
// every dependency consumed by server startup explicit.
type OrchestratorDependencies struct {
	// TranscriptParsers resolves each harness's own transcript parser from the
	// runner registry, for readers of transcript files outside the importer.
	TranscriptParsers     toolfacts.ParserResolver
	TerminalEvents        *TerminalEvents // nil unless explicitly composed
	OwnerIdentity         authn.TokenVerifier
	Orchestrator          *orchestration.Orchestrator
	StatsRepository       repository.StatsRepository
	PricingService        pricing.Service
	PricingRepository     pricing.Repository
	Reconciler            *orchestration.Reconciler
	AwaitRegistry         *orchestration.AwaitRegistry
	WorkflowNudger        *orchestration.WorkflowNudger
	TranscriptImporter    *orchestration.TranscriptIndex
	ClaudeQuotaFeed       *pricing.ClaudeStatuslineReader // statusline samples -> quota_observations
	UsageAlerts           *usageforecast.Alerter          // will_exhaust -> notification-hub
	UsageModes            *usagemodes.Service             // operator usage modes; ended early when a window rolls
	UsageModeNotifier     *usagemodes.Notifier            // mode decisions and notices; also the resolver of mode decisions
	Interventions         *interventions.Job              // operator messages -> ai-gateway decisions
	OutcomeLedger         *outcomeledger.Job              // per-run facts, work units and outcome estimates
	ModelHealthProbe      *healthstore.Probe
	ModelPolicyDrift      *modelpolicydrift.Scheduler
	RolePolicyState       *rolepolicy.State
	PermissionPolicyState *permissionpolicy.State
	PermissionPolicy      *permissionpolicy.Service
	HealthStore           *healthstore.Store
	EventRepository       eventlog.Repository
	SupervisionService    *supervision.Service
	SupervisionScheduler  *supervision.Scheduler
	WatchActionAuthorizer handlers.WatchActionAuthorizer
	InvocationReadModel   invocationreadmodel.Store
	// DecisionPublisher raises operator decisions through Vrooli Events; nil
	// when Vrooli Events is unresolved.
	DecisionPublisher operatordecision.Publisher
	WorkspaceSandbox  interface {
		IsAvailable(context.Context) (bool, string)
	}
	ProviderReadiness handlers.ProviderReadinessReader
}

// NewOrchestrator builds the production orchestration graph. No background
// workers start here; Server startup owns lifecycle ordering separately.
func NewOrchestrator(db *database.DB, hub *handlers.WebSocketHub, logger *logrus.Logger, uploads storage.Service, levers *agentconfig.Levers, fileRoots ...*filerouting.RoutedRoots) (OrchestratorDependencies, error) {
	return NewOrchestratorWithTerminalEvents(db, hub, logger, uploads, levers, nil, fileRoots...)
}

// NewOrchestratorWithTerminalEvents supplies the same scoped run repositories to
// orchestration and its acknowledged outbox. The ordinary constructor stays off.
func NewOrchestratorWithTerminalEvents(db *database.DB, hub *handlers.WebSocketHub, logger *logrus.Logger, uploads storage.Service, levers *agentconfig.Levers, terminal *TerminalEventsConfig, fileRoots ...*filerouting.RoutedRoots) (OrchestratorDependencies, error) {
	if db == nil || db.Routed == nil {
		return OrchestratorDependencies{}, fmt.Errorf("database is required")
	}
	if logger == nil {
		return OrchestratorDependencies{}, fmt.Errorf("logger is required")
	}
	if levers == nil {
		defaults := agentconfig.DefaultLevers()
		levers = &defaults
	}
	if len(fileRoots) == 0 || fileRoots[0] == nil {
		return OrchestratorDependencies{}, fmt.Errorf("durable file roots are required for Agent Manager startup")
	}
	repoRoot, err := agentconfig.RepoRoot()
	if err != nil {
		return OrchestratorDependencies{}, fmt.Errorf("resolve canonical configuration root: %w", err)
	}
	bootLog := obs.Component("bootstrap")
	var runStateResolver runstate.RootResolver
	runStateResolver = runstate.RoutedRoot{Roots: fileRoots[0]}
	if validator, ok := runStateResolver.(interface{ Validate(context.Context) error }); ok {
		if err := validator.Validate(context.Background()); err != nil {
			return OrchestratorDependencies{}, fmt.Errorf("validate durable run state root: %w", err)
		}
	}
	bootLog.Info("using SQLite persistence")
	repos, terminalEvents, err := NewTerminalPersistence(db, logger, terminal)
	if err != nil {
		return OrchestratorDependencies{}, err
	}
	storeOwnerID, err := db.StoreOwnerID(context.Background())
	if err != nil {
		return OrchestratorDependencies{}, fmt.Errorf("resolve durable Agent Manager store owner identity: %w", err)
	}
	if hub != nil {
		hub.SetRunStatusReader(repos.Runs.Get)
	}
	eventStore := event.NewSQLiteStore(db, logger)

	roleState, permissionState, permissionPolicy := loadPolicyCatalogs(db, bootLog)

	pricingRepository := database.NewPricingRepository(db, logger)
	pricingService := pricing.NewServiceWithModelResolver(pricingRepository, []pricing.Provider{providers.NewOpenRouterProvider(), providers.NewOpenCodeGoProvider()}, logger, pricing.NewCLIModelResolver())
	quotaObservationStore, _ := pricingRepository.(pricing.QuotaObservationRepository)
	startPricingLifecycle(pricingService, bootLog)
	runners := NewRunners(pricingCodecAdapter{service: pricingService})
	registry := runners.Registry
	flagValidator := runner.NewRegistryFlagValidator(registry)
	sandboxURL := resolveWorkspaceSandboxURL()
	sandboxProvider := sandbox.NewWorkspaceSandboxProvider(sandboxURL)
	bindSandboxLauncher(runners, sandboxProvider)

	settingsPath, err := agentconfig.ResolveOrchestrationSettingsPath()
	if err != nil {
		return OrchestratorDependencies{}, fmt.Errorf("resolve orchestration settings: %w", err)
	}
	settingsStore, err := agentconfig.NewOrchestrationSettingsStore(settingsPath)
	if err != nil {
		bootLog.Warn("orchestration settings load failed", obs.KeyError, err.Error())
	}
	terminatorCfg := terminatorConfig(settingsStore)
	terminator := orchestration.NewTerminator(repos.Runs, registry, terminatorCfg)

	healthStore := healthstore.NewStore(db)
	runnerNames := make([]string, 0, len(domain.ValidRunnerTypes()))
	for _, runnerType := range domain.ValidRunnerTypes() {
		runnerNames = append(runnerNames, string(runnerType))
	}
	healthStore.RegisterRunners(runnerNames)

	orchConfig := orchestratorConfig(levers, settingsStore)
	dataDir, err := database.DataDir()
	if err != nil {
		return OrchestratorDependencies{}, err
	}
	identitySecret, err := identity.LoadOrCreateSecret(dataDir)
	if err != nil {
		return OrchestratorDependencies{}, fmt.Errorf("initialize identity secret: %w", err)
	}
	hookReceiptStore := hookreceipt.NewStore(db)
	receiptCleanupCtx, cancelReceiptCleanup := context.WithTimeout(context.Background(), 5*time.Second)
	_, receiptCleanupErr := hookReceiptStore.RevokeOutstanding(receiptCleanupCtx)
	cancelReceiptCleanup()
	if receiptCleanupErr != nil {
		return OrchestratorDependencies{}, fmt.Errorf("revoke stale evaluator hook credentials: %w", receiptCleanupErr)
	}
	spawnCfg := spawnConfig(levers, orchConfig)
	spawnDispatcher := spawn.New(spawnCfg)
	workspaceEnsurer := orchestration.NewCommandWorkspaceSandboxEnsurer(sandboxProvider, levers.Sandbox)

	webConsoleServiceTokens := webconsole.NewServiceTokens(webconsole.AuthorityServiceCredential)
	interactiveSessions := newInteractiveSessions(webConsoleServiceTokens)
	roleResolver := rolepolicy.NewResourceRoleResolver(nil)
	var artifactCollector *artifact.SQLiteCollector
	if len(fileRoots) > 0 && fileRoots[0] != nil {
		artifactCollector = artifact.NewSQLiteCollector(db, fileRoots[0])
	}
	extractor := structuredresult.NewGatewayExtractor(nil)
	receiptsClient, receiptReader := newReceiptsClient(bootLog)
	_, ownerIdentity, err := agentAuthentication(os.Getenv)
	if err != nil {
		return OrchestratorDependencies{}, err
	}
	runtimeOwnerIdentity := "agent-manager:" + uuid.NewString()
	actionAuthorizer := watchActionAuthorizer{orchestrator: nil, owners: ownerIdentity}
	opts := []orchestration.Option{
		orchestration.WithConfig(orchConfig), orchestration.WithEvents(eventStore), orchestration.WithQuotaObservationStore(quotaObservationStore), orchestration.WithRunners(registry), orchestration.WithSandbox(sandboxProvider),
		orchestration.WithWorkspaceSandboxEnsurer(workspaceEnsurer), orchestration.WithCheckpoints(repos.Checkpoints), orchestration.WithIdempotency(repos.Idempotency),
		orchestration.WithWorkflowRepository(repos.Workflows), orchestration.WithWorkflowExecutionRepository(repos.WorkflowExecutions), orchestration.WithBroadcaster(hub),
		orchestration.WithTerminator(terminator), orchestration.WithStorageLabel("sqlite"), orchestration.WithRolePolicyState(roleState, roleResolver),
		orchestration.WithStructuredExtractor(extractor), orchestration.WithLabelGenerator(extractor), orchestration.WithHealthStore(healthStore), orchestration.WithInvestigationSettings(repos.InvestigationSettings),
		orchestration.WithPromptClient(promptmanager.NewHTTPClient()), orchestration.WithFlagValidator(flagValidator), orchestration.WithAttachmentStorage(uploads),
		orchestration.WithOrchestrationSettings(settingsStore), orchestration.WithIdentitySecret(identitySecret), orchestration.WithHookReceiptStore(hookReceiptStore), orchestration.WithSpawnDispatcher(spawnDispatcher),
		orchestration.WithTreasurySessionKeyStore(orchestration.NewCredentialAuthorityTreasurySessionKeys()),
		orchestration.WithRunStateRootResolver(runStateResolver), orchestration.WithArtifacts(artifactCollector), orchestration.WithReceiptSummaryReader(receiptReader), orchestration.WithFindings(repos.Findings), orchestration.WithInvestigationLifecycleRepository(repos.Investigations), orchestration.WithInvestigationLearningRecorder(investigationlearning.NewClient()), orchestration.WithReceiptEvidenceStore(repos.ReceiptEvidence), orchestration.WithInvestigationLedgerStore(repos.InvestigationLedger), orchestration.WithResearchBudgetLedger(researchbudget.Ledger{DB: db}), orchestration.WithInvocationReadModel(repos.InvocationReadModel), orchestration.WithPortOwners(processPortOwners()), orchestration.WithDurabilityBoundary(repos.DurabilityBoundary),
		orchestration.WithOwnerIdentity(ownerIdentity),
		orchestration.WithAuthorizations(database.NewAuthorizationRepository(db)),
		orchestration.WithSessionBindingProofReader(orchestration.NewCLISessionBindingProofReader()),
		orchestration.WithNativeInvocationReader(webconsole.NewNativeInvocationReader(webConsoleServiceTokens)),
		orchestration.WithStandingGrants(database.NewStandingGrantRepository(db)),
		orchestration.WithPendingAuthorizations(database.NewPendingAuthorizationRepository(db)),
		orchestration.WithRuntimeOwnerIdentity(runtimeOwnerIdentity),
		orchestration.WithStoreOwnerID(storeOwnerID),
		// Weighted-token caps (DL-8) stay off unless AGENT_MANAGER_TOKEN_CAP_MODE
		// selects report or enforce.
		orchestration.WithTokenCapPolicy(orchestration.TokenCapPolicyFromEnv()),
		orchestration.WithUsageModes(),
	}
	if interactiveSessions != nil {
		opts = append(opts, orchestration.WithInteractiveSessions(interactiveSessions))
	}
	policyOpts, err := conversationPolicyOptions(levers)
	if err != nil {
		return OrchestratorDependencies{}, err
	}
	opts = append(opts, policyOpts...)
	// Pin the web-console UI base only when an operator fixed one via the
	// environment. Otherwise leave it unset so the orchestrator resolves a
	// request-correct, tunnel-aware URL per link (a localhost port here would
	// strand the review/outcome notifications on a phone).
	if uiBaseOverride := webconsole.ResolveUIBaseOverride(); uiBaseOverride != "" {
		opts = append(opts, orchestration.WithWebConsoleUIBase(uiBaseOverride))
	}
	var decisionPublisher operatordecision.Publisher
	if receiptsClient.Enabled() {
		decisionPublisher = receiptsClient
		// Run approvals (needs_review) publish *.decision_requested.v1 here so
		// notification-hub alerts the operator with an Approve/Reject ask.
		opts = append(opts, orchestration.WithApprovalEventPublisher(receiptsClient))
	}
	orch := orchestration.New(repos.Profiles, repos.Tasks, repos.Runs, opts...)
	runLedgerRepo := database.NewRunLedgerRepository(db, orch.TranscriptParserVersion)
	orch.SetRunTreeFactsReader(runLedgerRepo)
	deskReader := researchdesk.NewReviewReader()
	orch.SetManagedReviewScheduleReader(deskReader)
	orch.SetResearchHandoffVerifier(deskReader.VerifyHandoff)
	actionAuthorizer.orchestrator = orch
	orch.SetDurabilityEvidenceReader(durabilitysource.NewSwarmEvidenceClient())

	reconcilerCfg := orchestration.DefaultReconcilerConfig()
	if settingsStore != nil {
		reconcilerCfg = orchestration.ReconcilerConfigWithSettings(reconcilerCfg, settingsStore.Get())
		reconcilerCfg.OwnerIdentity = runtimeOwnerIdentity
	}
	reconcilerCfg.StoreOwnerID = storeOwnerID
	reconcilerOpts := []orchestration.ReconcilerOption{orchestration.WithReconcilerRecoveryReceipts(repos.Idempotency), orchestration.WithHostReconcilerProcessEffects(), orchestration.WithReconcilerConfig(reconcilerCfg), orchestration.WithReconcilerEvents(eventStore), orchestration.WithReconcilerEventRetention(eventStore), orchestration.WithReconcilerArtifactRetention(artifactCollector), orchestration.WithReconcilerBroadcaster(hub), orchestration.WithReconcilerSandbox(sandboxProvider), orchestration.WithReconcilerWorkflowRecovery(orch), orchestration.WithReconcilerTerminalAccounting(orch), orchestration.WithReconcilerWorkflowWaitingLiveness(orch), orchestration.WithReconcilerPendingRunRecovery(orch), orchestration.WithReconcilerRunStateRootResolver(runStateResolver)}
	if interactiveSessions != nil {
		reconcilerOpts = append(reconcilerOpts, orchestration.WithReconcilerInteractive(interactiveSessions))
	}
	reconciler := orchestration.NewReconciler(repos.Runs, registry, reconcilerOpts...)
	orch.SetReconciler(reconciler)
	awaitRegistry := orchestration.NewAwaitRegistry(orch, orchestration.NewTestGenieWaiter(nil), orchestration.NewGCTBaselineWaiter(nil), orchestration.NewLifecycleWaiter(nil), orchestration.NewChildrenWaiter(orch.StatusReader(), 0), orchestration.NewOperatorDecisionWaiter(), orchestration.NewReviewTimerWaiter(), orchestration.NewBrowserPaneControlWaiter())
	orch.SetAwaitRegistry(awaitRegistry)
	workflowNudger := orchestration.NewWorkflowNudger(orch.NudgeDrive, levers.Workflow.NudgeWorkers, levers.Workflow.NudgeDriveTimeout, func(ctx context.Context, id uuid.UUID, failure obs.PanicFailure) {
		if _, err := orch.FailWorkflowExecution(ctx, id, "nudger_panic", failure.Error()); err != nil {
			obs.Logger().Error("failed to persist recovered workflow nudger panic", "executionId", id.String(), obs.KeyError, err.Error())
		}
	})
	orch.SetWorkflowNudger(workflowNudger)

	modelResolver, probeCfg := modelHealthProbeConfig(registry, bootLog)
	eventRepo := eventlog.NewSQLiteRepository(db)
	supervisionService, supervisionScheduler, err := wireSupervision(db, repos, orch, eventRepo, awaitRegistry, quotaObservationStore)
	if err != nil {
		return OrchestratorDependencies{}, err
	}
	modelPolicyDrift := modelpolicydrift.New(repoRoot, "", modelPolicyDriftInterval(), modelPolicyReporter{client: memoryclient.New(nil, nil)})
	usageAlerts := newUsageAlerts(db, usageAttributionStore(db, orch), pricingRepository, pricingService, receiptsClient)
	usageModes := &usagemodes.Service{Tiers: usagemodes.ResourceTiers{Files: roleResolver}, Readings: usageAlerts.Readings}
	usageAlerts.OnForecasts = func(_ context.Context, forecasts []usageforecast.Forecast, now time.Time) {
		ended, err := usageModes.EndRolledWindows(forecasts, now)
		if err != nil {
			obs.Component("usage-modes").Warn("end rolled usage modes failed", obs.KeyError, err.Error())
		}
		for _, id := range ended {
			obs.Component("usage-modes").Info("usage mode ended early: its quota window reset", "mode", id)
		}
		// Learn pauses while a window is forecast to run out; Save takes priority.
		paused, resumed, err := usageModes.ApplyForecasts(forecasts, now)
		if err != nil {
			obs.Component("usage-modes").Warn("pausing learn comparisons failed", obs.KeyError, err.Error())
		}
		for _, id := range paused {
			obs.Component("usage-modes").Info("learn comparison paused: a quota window is forecast to run out", "mode", id)
		}
		for _, id := range resumed {
			obs.Component("usage-modes").Info("learn comparison resumed: no window is forecast to run out", "mode", id)
		}
	}
	usageModeNotifier := &usagemodes.Notifier{Modes: usageModes, Publisher: usageAlerts.Publisher, UsageURL: usagePageURL, Reach: usageModeReach{service: usageattribution.Service{Store: usageAttributionStore(db, orch), Tools: usageAttributionStore(db, orch), Readings: usageAlerts.Readings, Pricer: usageattribution.NewPriceBook(pricingService)}}}
	if usageAlerts.Publisher != nil {
		usageAlerts.Modes = usageModeNotifier
	}
	interventionStore, interventionClassifier := interventions.NewStore(db), interventions.NewClassifier()
	usageModeNotifier.Quality = interventions.ModeQuality{Store: interventionStore, Gate: interventions.ProvenSignalGate, Measured: interventions.SignalHoldout}
	interventionJob := &interventions.Job{
		Store: interventionStore, Events: eventStore, Classifier: interventionClassifier, Log: obs.Component("interventions"),
		Signals: &interventions.SignalJob{Store: interventionStore, Events: eventStore, Classifier: interventionClassifier, Enabled: interventions.SignalsEnabled, Log: obs.Component("operator-signals")},
	}
	bootLog.Info("orchestrator initialized", "storage", "sqlite", "sandbox", sandboxURL)
	return OrchestratorDependencies{TranscriptParsers: toolfacts.RegistryParsers(registry), TerminalEvents: terminalEvents, OwnerIdentity: ownerIdentity, Orchestrator: orch, StatsRepository: repos.Stats, PricingService: pricingService, PricingRepository: pricingRepository, Reconciler: reconciler, AwaitRegistry: awaitRegistry, WorkflowNudger: workflowNudger, TranscriptImporter: newTranscriptIndex(orch, repos.TranscriptIndex, runStateResolver, levers), ClaudeQuotaFeed: &pricing.ClaudeStatuslineReader{Path: pricing.DefaultClaudeStatuslineSamplesPath(), Store: quotaObservationStore, ResolveAttachedSession: database.AttachedSessionRunResolver(db)}, UsageAlerts: usageAlerts, UsageModes: usageModes, UsageModeNotifier: usageModeNotifier, Interventions: interventionJob, OutcomeLedger: &outcomeledger.Job{Store: runLedgerRepo}, ModelHealthProbe: NewModelHealthProbe(healthStore, nil, modelResolver, probeCfg), ModelPolicyDrift: modelPolicyDrift, DecisionPublisher: decisionPublisher, RolePolicyState: roleState, PermissionPolicyState: permissionState, PermissionPolicy: permissionPolicy, HealthStore: healthStore, EventRepository: eventRepo, SupervisionService: supervisionService, SupervisionScheduler: supervisionScheduler, WatchActionAuthorizer: actionAuthorizer, InvocationReadModel: repos.InvocationReadModel, WorkspaceSandbox: sandboxProvider, ProviderReadiness: sandboxProvider}, nil
}

// usagePageURL links a will-exhaust notification to the Agent Manager Usage
// page. Out-of-band links may reach a phone, so the tunnel-aware notice base
// is preferred; an unresolved base omits the link.
func usagePageURL(ctx context.Context) string {
	base, err := discovery.ResolveExternalURLForNotice(ctx, "agent-manager")
	if err != nil || strings.TrimSpace(base) == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/usage"
}

func modelPolicyDriftInterval() time.Duration {
	value := strings.TrimSpace(os.Getenv("AGENT_MANAGER_MODEL_POLICY_DRIFT_INTERVAL"))
	if value == "" {
		return 24 * time.Hour
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 || parsed > 14*24*time.Hour {
		return 24 * time.Hour
	}
	return parsed
}

func startPricingLifecycle(service pricing.Service, log *slog.Logger) {
	if service == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := service.RefreshPricing(ctx); err != nil {
			log.Warn("pricing warm refresh failed", obs.KeyError, err.Error())
		}
	}()
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			if err := service.RefreshPricing(ctx); err != nil {
				log.Warn("scheduled pricing refresh failed", obs.KeyError, err.Error())
			}
			cancel()
		}
	}()
}

func resolveWorkspaceSandboxURL() string {
	configured, _ := os.LookupEnv("WORKSPACE_SANDBOX_URL")
	if configured = strings.TrimSpace(configured); configured != "" {
		return configured
	}
	if resolved, err := discovery.ResolveScenarioURLDefault(context.Background(), "workspace-sandbox"); err == nil && resolved != "" {
		return resolved
	}
	port, _ := os.LookupEnv("WORKSPACE_SANDBOX_API_PORT")
	if strings.TrimSpace(port) == "" {
		// An unavailable sandbox is represented explicitly. Sandboxed launches
		// then fail with the provider's actionable connectivity error instead of
		// being silently routed to an arbitrary legacy port.
		return ""
	}
	return fmt.Sprintf("http://localhost:%s", port)
}

// conversationPolicyOptions wires the conversation import policy, and the PII
// masker beside it, when the levers enable any rule.
func conversationPolicyOptions(levers *agentconfig.Levers) ([]orchestration.Option, error) {
	var opts []orchestration.Option
	if levers != nil {
		importPolicy, policyErr := levers.ConversationPolicy.Policy()
		if policyErr != nil {
			return nil, fmt.Errorf("compile conversation import policy: %w", policyErr)
		}
		if importPolicy.Enabled() {
			opts = append(opts, orchestration.WithConversationPolicy(importPolicy))
			// Wire the PII masker alongside the policy so a `redact` rule can
			// actually scrub PII (via the ai-gateway DETECT_PII route) before a
			// matched run is indexed. The detector is resolved at call time and
			// invoked only for a redact-matched import, so an operator with only
			// exclude/index rules pays nothing. Fail-closed is owned by the masker.
			opts = append(opts, orchestration.WithPIIMasker(piimask.New(piimask.NewGatewayDetector())))
		}
	}
	return opts, nil
}

// modelHealthProbeConfig resolves a runner's model prober from the registry and
// reads the probe interval override from the environment.
func modelHealthProbeConfig(registry *runner.DefaultRegistry, bootLog *slog.Logger) (func(string) healthstore.ModelProber, healthstore.ProbeConfig) {
	modelResolver := func(runnerType string) healthstore.ModelProber {
		if registry == nil {
			return nil
		}
		prober, err := registry.Get(domain.RunnerType(runnerType))
		if err != nil {
			return nil
		}
		return prober
	}
	probeCfg := healthstore.DefaultProbeConfig()
	raw, _ := os.LookupEnv("AGENT_MANAGER_MODEL_HEALTH_INTERVAL")
	if raw = strings.TrimSpace(raw); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil {
			probeCfg.Interval = parsed
		} else {
			bootLog.Warn("invalid AGENT_MANAGER_MODEL_HEALTH_INTERVAL", "raw", raw, obs.KeyError, err.Error())
		}
	}
	return modelResolver, probeCfg
}

// wireSupervision assembles the cohort supervision service, its policy store,
// scheduler and effort service, and registers its await waiter.
func wireSupervision(db *database.DB, repos *database.Repositories, orch *orchestration.Orchestrator, eventRepo *eventlog.SQLiteRepository, awaitRegistry *orchestration.AwaitRegistry, quotaObservationStore pricing.QuotaObservationRepository) (*supervision.Service, *supervision.Scheduler, error) {
	supervisionRepo := supervision.NewRepository(db)
	supervisionPolicies := supervision.NewPolicyStore(db, supervision.NewSourceLedgerOutcomeSink())
	if _, err := supervisionPolicies.EnsureInitialActive(context.Background(), supervision.DefaultSupervisionPolicy(), "agent-manager-bootstrap"); err != nil {
		return nil, nil, fmt.Errorf("initialize supervision policy: %w", err)
	}
	supervisionService := supervision.NewService(supervisionRepo, eventRepo)
	supervisionService.SetPolicyStore(supervisionPolicies)
	orch.SetFamilySupervision(supervisionService)
	supervisionActions := supervision.NewActionService(supervisionRepo, supervisionRunController{orchestrator: orch})
	supervisionService.SetActionService(supervisionActions)
	programEvaluator := supervision.NewProgramRuntimeEvaluator(supervisionPolicies)
	supervisionService.SetPolicyArtifactResolver(programEvaluator.CurrentArtifactDigest)
	supervisionPolicies.SetReplayEvaluator(programEvaluator)
	supervisionEvaluator := supervision.PolicyControlledEvaluator{Store: supervisionPolicies, Delegate: programEvaluator}
	subjectResolver := supervision.NewRunSubjectResolver(repos.Runs, usageAttributionStore(db, orch))
	supervisionService.SetSubjectResolver(subjectResolver)
	supervisionProcessor := supervision.NewProcessor(supervisionService, subjectResolver, supervisionEvaluator)
	supervisionScheduler := supervision.NewScheduler(supervisionRepo, supervisionProcessor, func(err error) {
		obs.Component("cohort-supervision").Warn("watch processing failed", obs.KeyError, err.Error())
	})
	supervisionScheduler.SetPolicyStore(supervisionPolicies)
	effortConfig, err := effortDiscoveryConfig()
	if err != nil {
		return nil, nil, fmt.Errorf("resolve effort configuration: %w", err)
	}
	supervisionService.Efforts = supervision.NewEffortService(supervisionRepo, supervisionRunController{orchestrator: orch}, effortConfig)
	supervisionService.Efforts.SetRunRegistry(repos.Runs)
	effortSignalCursors, ok := repos.Runs.(supervision.EffortSignalCursorStore)
	if !ok {
		return nil, nil, fmt.Errorf("run repository does not support retained effort signal cursors")
	}
	supervisionService.Efforts.SetEffortSignalCursorStore(effortSignalCursors)
	supervisionService.Efforts.SetQuotaObservationStore(quotaObservationStore)
	supervisionService.Efforts.SetSpendReader(orch)
	orch.SetGoalHomeParkSource(supervisionService.Efforts)
	orch.SetDeliveryEfforts(supervisionService.Efforts)
	// Decision publication must recover when Events appears after startup.
	// A disabled eventbus.Client is an intentional no-op for optional telemetry,
	// but it must not be mistaken for a delivered operator decision.
	supervisionService.Efforts.SetDecisionPublisher(newDecisionPublisher())
	supervisionScheduler.SetEffortService(supervisionService.Efforts)
	supervisionService.SetSchedulerKick(supervisionScheduler.Kick)
	awaitRegistry.RegisterWaiter(orchestration.NewSupervisionWaiter(supervisionService))
	return supervisionService, supervisionScheduler, nil
}

// newUsageAlerts builds the will-exhaust alerter over the quota readings, the
// activity source and the quota levers it recommends, ranked from the same
// store and inputs as the Usage page (its tool calls feed R-skill).
func newUsageAlerts(db *database.DB, store *database.UsageAttributionRepository, pricingRepository pricing.Repository, pricingService pricing.Service, receiptsClient eventbus.Client) *usageforecast.Alerter {
	usageAlerts := &usageforecast.Alerter{Store: usageforecast.NewSQLiteAlertStore(db), UsageURL: usagePageURL, OnError: func(err error) {
		obs.Component("usage-alerts").Warn("usage alert evaluation failed", obs.KeyError, err.Error())
	}}
	usageAlerts.Readings, _ = pricingRepository.(pricing.QuotaReadingSource)
	usageAlerts.Activity = database.NewUsageActivityRepository(db)
	usageAlerts.Location = usageforecast.DigestLocation()
	if usageAlerts.Readings != nil {
		usageAlerts.Actions = usageattribution.AlertActions{Service: usageattribution.Service{Store: store, Tools: store, Readings: usageAlerts.Readings, Pricer: usageattribution.NewPriceBook(pricingService)}}
	}
	if receiptsClient.Enabled() {
		usageAlerts.Publisher = receiptsClient
	}
	return usageAlerts
}

// loadPolicyCatalogs activates the role and permission policy catalogs. A
// catalog that is not ready is logged, not fatal: the states report it.
func loadPolicyCatalogs(db *database.DB, bootLog *slog.Logger) (*rolepolicy.State, *permissionpolicy.State, *permissionpolicy.Service) {
	rolePolicyPath := rolepolicy.ResolvePath()
	roleState, err := rolepolicy.NewState(rolePolicyPath, rolepolicy.Requirement{Required: true, Reason: "portable role selection must resolve through resource-owned coding-agent policies"})
	if err != nil {
		bootLog.Error("required role policy catalog is not ready", "path", rolePolicyPath, obs.KeyError, err.Error())
	} else {
		bootLog.Info("role policy catalog activated", "path", rolePolicyPath, "digest", roleState.Status().ActiveDigest)
	}
	permissionPolicyPath := permissionpolicy.ResolvePath()
	permissionState, err := permissionpolicy.NewState(permissionPolicyPath, permissionpolicy.Requirement{Required: true, Reason: "global coding-agent permission intent must be validated before reconciliation"})
	if err != nil {
		bootLog.Error("required permission policy catalog is not ready", "path", permissionPolicyPath, obs.KeyError, err.Error())
	} else {
		bootLog.Info("permission policy catalog activated", "path", permissionPolicyPath, "digest", permissionState.Status().ActiveDigest)
	}
	permissionPolicy := permissionpolicy.NewService(permissionState, permissionpolicy.NewResourcePermissionProjector(nil), permissionpolicy.NewSQLiteAuditStore(db))
	return roleState, permissionState, permissionPolicy
}

func terminatorConfig(settingsStore *agentconfig.OrchestrationSettingsStore) orchestration.TerminatorConfig {
	terminatorCfg := orchestration.DefaultTerminatorConfig()
	if settingsStore != nil {
		settings := settingsStore.Get()
		terminatorCfg = orchestration.TerminatorConfig{GracePeriod: time.Duration(settings.ProcessTermination.GracePeriodSeconds) * time.Second, MaxRetries: settings.ProcessTermination.TerminationMaxRetries, BaseBackoff: 500 * time.Millisecond, MaxBackoff: 5 * time.Second, VerifyTimeout: 2 * time.Second, KillProcessGroup: settings.ProcessTermination.KillProcessGroup}
	}
	return terminatorCfg
}

// orchestratorConfig layers the lever defaults and the operator's saved
// orchestration settings over the orchestration defaults.
func orchestratorConfig(levers *agentconfig.Levers, settingsStore *agentconfig.OrchestrationSettingsStore) orchestration.OrchestratorConfig {
	orchConfig := orchestration.DefaultConfig()
	if base := agentconfig.Load(); base != nil {
		orchConfig.DefaultProjectRoot = strings.TrimSpace(base.Sandbox.ProjectRoot)
	}
	if levers != nil {
		orchConfig.DefaultTimeout = levers.Execution.DefaultTimeout
		orchConfig.MaxConcurrentRuns = levers.Concurrency.MaxConcurrentRuns
		orchConfig.RequireSandboxByDefault = levers.Safety.RequireSandboxByDefault
	}
	if settingsStore != nil {
		settings := settingsStore.Get()
		orchConfig.DefaultTimeout = time.Duration(settings.RunExecution.RunTimeoutMinutes) * time.Minute
		orchConfig.MaxConcurrentRuns = settings.RunExecution.MaxConcurrentRuns
		orchConfig.RequireSandboxByDefault = settings.SafetyIsolation.RequireSandbox
	}
	return orchConfig
}

func spawnConfig(levers *agentconfig.Levers, orchConfig orchestration.OrchestratorConfig) spawn.Config {
	spawnCfg := spawn.Config{MaxStartingConcurrency: 1, QueueCapacity: orchConfig.MaxConcurrentRuns * 2}
	if levers != nil {
		spawnCfg.MaxStartingConcurrency = levers.Spawn.MaxStartingConcurrency
		spawnCfg.MinSpacing = levers.Spawn.MinSpacing
		if levers.Spawn.QueueCapacity > 0 {
			spawnCfg.QueueCapacity = levers.Spawn.QueueCapacity
		}
	}
	if spawnCfg.QueueCapacity < spawnCfg.MaxStartingConcurrency {
		spawnCfg.QueueCapacity = spawnCfg.MaxStartingConcurrency
	}
	return spawnCfg
}

// newInteractiveSessions wires the Web Console session controller, or returns
// nil (interactive runs disabled) when its API base is unresolved.
func newInteractiveSessions(serviceTokens *servicetoken.Tokens) webconsole.SessionController {
	var interactiveSessions webconsole.SessionController
	if baseURL := webconsole.ResolveBaseURL(); baseURL != "" {
		// Present Agent Manager's operator-issued service principal so Web
		// Console can pin a verified stable-create owner.
		interactiveSessions = webconsole.NewClient(baseURL, webconsole.NewServicePrincipalHTTPClient(serviceTokens))
		log.Printf("interactive-runner: web-console session controller wired (base=%s)", baseURL)
	} else {
		log.Printf("interactive-runner: web-console API base unresolved; interactive runs disabled")
	}
	return interactiveSessions
}

// bindSandboxLauncher lets each sandbox-capable runner launch inside the
// workspace sandbox provider.
func bindSandboxLauncher(runners Runners, sandboxProvider runner.SandboxLauncherFactory) {
	if runners.Claude != nil {
		runners.Claude.SetSandboxLauncherFactory(sandboxProvider)
	}
	if runners.Codex != nil {
		runners.Codex.SetSandboxLauncherFactory(sandboxProvider)
	}
	if runners.OpenCode != nil {
		runners.OpenCode.SetSandboxLauncherFactory(sandboxProvider)
	}
	if runners.Antigravity != nil {
		runners.Antigravity.SetSandboxLauncherFactory(sandboxProvider)
	}
}

// newReceiptsClient resolves the Vrooli Events client and the receipt summary
// reader built over it and the declared receipt-capture targets.
func newReceiptsClient(bootLog *slog.Logger) (eventbus.Client, orchestration.ReceiptSummaryReader) {
	receiptsBaseURL, _ := os.LookupEnv("VROOLI_EVENTS_API_BASE")
	if receiptsBaseURL == "" {
		receiptsBaseURL, _ = discovery.ResolveScenarioURLDefault(context.Background(), "vrooli-events")
	}
	receiptsClient := eventbus.Client{BaseURL: receiptsBaseURL}
	receiptTargets, receiptTargetsErr := receiptCaptureTargets()
	if receiptTargetsErr != nil {
		bootLog.Warn("receipt capture declaration unavailable", obs.KeyError, receiptTargetsErr.Error())
	}
	receiptReader := newReceiptSummaryReader(receiptsClient, receiptTargets, productionReceiptRuntimeReader, receiptTargetsErr)
	return receiptsClient, receiptReader
}

// usageModeReach measures how much of a mode's burn since it started came from
// work the mode cannot change (the unattributed share of the attribution).
type usageModeReach struct{ service usageattribution.Service }

func (r usageModeReach) Unreached(ctx context.Context, mode usagemode.Mode, now time.Time) (float64, float64, error) {
	attribution, err := r.service.Current(ctx, "", mode.StartedAt, now)
	if err != nil {
		return 0, 0, err
	}
	covered := map[string]bool{}
	for runner := range mode.Runners {
		covered[usageattribution.ProviderFor(usagemode.NormalizeRunner(runner))] = true
	}
	var observed, unattributed float64
	for _, result := range attribution.Results {
		if covered[result.Window.Provider] {
			observed += result.Observed
			unattributed += result.Unattributed
		}
	}
	if observed <= 0 {
		return 0, 0, nil
	}
	return unattributed / observed, observed, nil
}

// usageModeRunRebaser adapts the orchestrator's explicit rebase to the
// measures handler, which does not import orchestration.
type usageModeRunRebaser struct{ orch *orchestration.Orchestrator }

func (r usageModeRunRebaser) RebaseRuns(ctx context.Context, modeID string, runIDs []string, dryRun bool) ([]analyticsmeasures.RebaseResult, error) {
	ids := make([]uuid.UUID, 0, len(runIDs))
	for _, raw := range runIDs {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return nil, domain.NewValidationError("runIds", fmt.Sprintf("%q is not a run id", raw))
		}
		ids = append(ids, id)
	}
	results, err := r.orch.RebaseRunsToUsageMode(ctx, modeID, ids, dryRun)
	if err != nil {
		return nil, err
	}
	out := make([]analyticsmeasures.RebaseResult, 0, len(results))
	for _, result := range results {
		out = append(out, analyticsmeasures.RebaseResult{RunID: result.RunID.String(), Status: result.Status, Reason: result.Reason, FromModel: result.FromModel, ToModel: result.ToModel, EstimatedRereadTokens: result.EstimatedRereadTokens})
	}
	return out, nil
}
