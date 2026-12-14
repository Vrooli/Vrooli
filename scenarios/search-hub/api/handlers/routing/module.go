// Package routing is the search-hub routing domain's API surface: the generated
// RoutingService Connect-RPC handler that fans a query out across registered
// providers. It is the router core (Phase 4) sitting beside the registry
// domain.
//
// This package is the wiring edge: it composes the pure internal/routing.Router
// with the concrete cross-scenario URL resolver (api-core/discovery), the timed
// outbound HTTP client (internal/httpc), and the shared TEI-primary reranker
// chain (Phase 6 unified ranking).
// internal/routing itself stays dependency-light (interfaces only) so it is
// unit-testable without the network, a model, or the CLI.
package routing

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	internaleval "search-hub/internal/eval"
	"search-hub/internal/httpc"
	internalmetrics "search-hub/internal/metrics"
	"search-hub/internal/module"
	"search-hub/internal/subscriber"

	"github.com/vrooli/api-core/schedule"

	"github.com/gorilla/mux"
	aisearch "github.com/vrooli/ai-go/search"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"

	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing/routing_v1connect"

	"search-hub/handlers/routing/sourceledger"
	internalregistry "search-hub/internal/registry"
	internalrouting "search-hub/internal/routing"
)

// CircuitOpenQuorumThreshold is the shared federation-health policy exposed
// for main's dependency checker without leaking internal router construction.
const CircuitOpenQuorumThreshold = internalrouting.CircuitOpenQuorumThreshold

// Module returns the routing domain's contribution to the API: the generated
// RoutingService Connect handler backed by a Router that reads the same SQLite
// provider registry the registry domain writes, resolves provider base URLs at
// call-time, and fans out over a timed HTTP client.
//
// recorder is the Phase-7 telemetry write seam (the metrics domain's bridge);
// it may be nil, in which case no telemetry is recorded. It is injected rather
// than constructed here so the routing handler stays free of any metrics-store
// import (the seam-discovery / wiring-edge convention).
func Module(db *database.RoutedDB, clk schedule.Clock, logger *log.Logger, recorder internalrouting.TelemetryRecorder) module.Module {
	return ModuleWithRouter(NewRouter(db, clk, logger, recorder), logger)
}

// NewRouter builds a source-only router with bounded lexical provider
// selection. Semantic selection requires the owner-bound fleet store and
// verified per-request identity supplied through NewRouterWithFleetSemanticStore.
func NewRouter(db *database.RoutedDB, clk schedule.Clock, logger *log.Logger, recorder internalrouting.TelemetryRecorder) *internalrouting.Router {
	activeStrategy, routerFactors, strategyCatalog := loadStrategySnapshot()
	return NewRouterWithStrategySnapshot(db, clk, logger, recorder, nil, nil, activeStrategy, routerFactors, strategyCatalog)
}

// NewRouterWithFleetSemanticStore wires the production owner-bound semantic
// adapter into provider-description routing only when both the shared store
// and a trusted per-request identity resolver are present. With either absent,
// the router has no semantic index and follows its bounded lexical fallback.
func NewRouterWithFleetSemanticStore(db *database.RoutedDB, clk schedule.Clock, logger *log.Logger, recorder internalrouting.TelemetryRecorder, store aisearch.FleetSemanticStore, identity internalrouting.ProviderSemanticContextResolver) *internalrouting.Router {
	activeStrategy, routerFactors, strategyCatalog := loadStrategySnapshot()
	return NewRouterWithFleetSemanticStoreAndSnapshot(db, clk, logger, recorder, store, identity, activeStrategy, routerFactors, strategyCatalog)
}

// NewRouterWithFleetSemanticStoreAndSnapshot composes the production router
// from the process startup strategy snapshot shared by API consumers.
func NewRouterWithFleetSemanticStoreAndSnapshot(db *database.RoutedDB, clk schedule.Clock, logger *log.Logger, recorder internalrouting.TelemetryRecorder, store aisearch.FleetSemanticStore, identity internalrouting.ProviderSemanticContextResolver, activeStrategy internalrouting.RetrievalStrategy, routerFactors internalrouting.RouterFactorValues, strategyCatalog []internalrouting.RetrievalStrategy) *internalrouting.Router {
	index, trustedIdentity := fleetSemanticRoutingDependencies(store, identity)
	if index == nil || trustedIdentity == nil {
		if logger != nil {
			logger.Printf("fleet semantic provider-description index unavailable: store or verified caller context is missing")
		}
		return newRouterWithDescriptionIndex(db, clk, logger, recorder, nil, nil, activeStrategy, routerFactors, strategyCatalog)
	}
	return newRouterWithDescriptionIndex(db, clk, logger, recorder, index, trustedIdentity, activeStrategy, routerFactors, strategyCatalog)
}

// NewRouterWithStrategySnapshot builds a bounded lexical router from an
// already validated process startup snapshot.
func NewRouterWithStrategySnapshot(db *database.RoutedDB, clk schedule.Clock, logger *log.Logger, recorder internalrouting.TelemetryRecorder, descriptionIndex internalrouting.ProviderDescriptionIndex, identity internalrouting.ProviderSemanticContextResolver, activeStrategy internalrouting.RetrievalStrategy, routerFactors internalrouting.RouterFactorValues, strategyCatalog []internalrouting.RetrievalStrategy) *internalrouting.Router {
	return newRouterWithDescriptionIndex(db, clk, logger, recorder, descriptionIndex, identity, activeStrategy, routerFactors, strategyCatalog)
}

func loadStrategySnapshot() (internalrouting.RetrievalStrategy, internalrouting.RouterFactorValues, []internalrouting.RetrievalStrategy) {
	activeStrategy, routerFactors, strategyCatalog, err := internalrouting.LoadStrategySnapshot()
	if err != nil {
		panic(err)
	}
	return activeStrategy, routerFactors, strategyCatalog
}

func fleetSemanticRoutingDependencies(store aisearch.FleetSemanticStore, identity internalrouting.ProviderSemanticContextResolver) (internalrouting.ProviderDescriptionIndex, internalrouting.ProviderSemanticContextResolver) {
	if store == nil || identity == nil {
		return nil, nil
	}
	index, err := newFleetSemanticDescriptionIndex(store)
	if err != nil {
		return nil, nil
	}
	return index, identity
}

func newRouterWithDescriptionIndex(db *database.RoutedDB, clk schedule.Clock, logger *log.Logger, recorder internalrouting.TelemetryRecorder, descriptionIndex internalrouting.ProviderDescriptionIndex, identity internalrouting.ProviderSemanticContextResolver, activeStrategy internalrouting.RetrievalStrategy, routerFactors internalrouting.RouterFactorValues, strategyCatalog []internalrouting.RetrievalStrategy) *internalrouting.Router {
	store := internalregistry.NewSQLiteStore(db, clk)
	router := internalrouting.NewRouter(internalrouting.Deps{
		Lister:                    store,
		ProviderExtensions:        []internalrouting.ProviderExtension{sourceledger.New(newScenarioResolver())},
		Resolver:                  newScenarioResolver(),
		Doer:                      httpc.NewDefault(),
		Reranker:                  internalrouting.NewDefaultRerankerChain(),
		Recorder:                  recorder,
		EvalQuality:               newEvalQualityReader(db, clk),
		DescriptionIndex:          descriptionIndex,
		DescriptionIdentity:       identity,
		DemotionStore:             internalmetrics.NewSQLiteDemotionStore(db, clk),
		Logger:                    logger,
		Strategy:                  &activeStrategy,
		StrategyCatalog:           strategyCatalog,
		RouterFactors:             &routerFactors,
		RerankTimeout:             durationEnv(logger, "SEARCH_HUB_RERANK_TIMEOUT", 10*time.Second, 100*time.Millisecond, 20*time.Second),
		CrossEncoderRerankTimeout: durationEnv(logger, "SEARCH_HUB_CROSS_ENCODER_RERANK_TIMEOUT", 2*time.Second, 100*time.Millisecond, 20*time.Second),
		LLMRerankTimeout:          durationEnv(logger, "SEARCH_HUB_LLM_RERANK_TIMEOUT", 8*time.Second, time.Second, 20*time.Second),
		RerankBreaker: internalrouting.RerankBreakerConfig{
			FailureThreshold: intEnv(logger, "SEARCH_HUB_RERANK_BREAKER_FAILURES", 3, 1, 20),
			Cooldown:         durationEnv(logger, "SEARCH_HUB_RERANK_BREAKER_COOLDOWN", 60*time.Second, time.Second, 10*time.Minute),
		},
		ProviderBreaker: internalrouting.RerankBreakerConfig{
			FailureThreshold:       intEnv(logger, "SEARCH_HUB_PROVIDER_BREAKER_FAILURES", 3, 1, 20),
			Cooldown:               durationEnv(logger, "SEARCH_HUB_PROVIDER_BREAKER_COOLDOWN", 30*time.Second, time.Second, 10*time.Minute),
			ZeroYieldMinimumRoutes: routerFactors.ZeroYieldMinimumRoutes,
			DemotionWindow:         routerFactors.DemotionWindow,
		},
		AutoRouteExternal: autoRouteExternalEnabled(),
	})
	return router
}

// StartRecoveryProbes starts the low-rate, unattended zero-yield recovery
// loop. It is kept at the wiring edge so internal/routing remains usable in
// deterministic tests without starting a goroutine.
func StartRecoveryProbes(router *internalrouting.Router, logger *log.Logger) {
	if router == nil {
		return
	}
	interval := durationEnv(logger, "SEARCH_HUB_ZERO_YIELD_PROBE_INTERVAL", internalrouting.DefaultRecoveryProbeInterval, time.Second, time.Hour)
	go router.RunRecoveryProbes(context.Background(), interval, internalrouting.DefaultRecoveryProbeQuery)
}

// ModuleWithRouter mounts an already-wired router. Keeping construction
// separate lets main.go share the exact breaker state with health checks.
func ModuleWithRouter(router *internalrouting.Router, logger *log.Logger) module.Module {
	return ModuleWithSubscriber(router, nil, logger)
}

// ModuleWithSubscriber attaches the explicit hosted-intelligence leg at the request edge.
func ModuleWithSubscriber(router *internalrouting.Router, provider *subscriber.Provider, logger *log.Logger) module.Module {
	connectPath, connectHandler := routingconnect.NewRoutingServiceHandler(NewConnectHandler(Deps{
		Router:     router,
		Subscriber: provider,
		Logger:     logger,
	}))
	return module.Module{
		Name: "routing",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
		},
		Endpoints: Endpoints,
	}
}

const evalQualityFreshnessWindow = 30 * 24 * time.Hour

type evalQualityReader struct {
	store internaleval.Store
	now   func() time.Time
}

func newEvalQualityReader(db *database.RoutedDB, clk schedule.Clock) internalrouting.EvalQualityReader {
	return &evalQualityReader{store: internaleval.NewSQLiteStore(db, clk), now: clk.Now}
}

func (r *evalQualityReader) LatestProviderEval(ctx context.Context, providerID string) (internalrouting.EvalQualityEvidence, error) {
	suites, err := r.store.ListSuites(ctx, internaleval.ListSuitesFilter{ProviderID: strings.TrimSpace(providerID)})
	if err != nil {
		return internalrouting.EvalQualityEvidence{}, err
	}
	if len(suites) == 0 || suites[0] == nil {
		return internalrouting.EvalQualityEvidence{EvidenceAvailable: true}, nil
	}
	evidence := internalrouting.EvalQualityEvidence{EvidenceAvailable: true, SuitePresent: true}
	var runs []*evalv1.EvalRun
	var newest *evalv1.EvalRun
	var validatedPositives, validatedStale int32
	// Automatic eligibility is a provider-quality gate, so use provider-direct
	// evidence across every suite owned by the provider. The newest stored run
	// is often a federated run and may be
	// unavailable because routing or a sibling provider was degraded; allowing
	// that run to erase a fresh direct pass would make the gate fail closed for
	// the wrong owner. A provider may also own a deterministic acceptance suite
	// and an operator-local live overlay; suite-id ordering must not decide which
	// evidence controls routing. Keep a bounded history per suite so a single
	// newer unavailable run cannot hide a recent passing direct run.
	validator, hasValidator := r.store.(internaleval.CorpusValidationReader)
	for _, suite := range suites {
		if suite == nil {
			continue
		}
		for _, testCase := range suite.GetCases() {
			if testCase != nil && !strings.EqualFold(strings.TrimSpace(testCase.GetStatus()), "candidate") && len(testCase.GetExpectIds()) > 0 {
				evidence.LiveReviewedPositive = true
				break
			}
		}
		suiteRuns, listErr := r.store.ListRuns(ctx, internaleval.ListRunsFilter{SuiteID: suite.GetSuiteId(), Tier: "provider_direct", Limit: 20})
		if listErr != nil {
			return internalrouting.EvalQualityEvidence{}, listErr
		}
		for _, run := range suiteRuns {
			if run != nil && (newest == nil || evalRunCreatedAt(run).After(evalRunCreatedAt(newest))) {
				newest = run
			}
		}
		var validation *internaleval.CorpusValidationRecord
		if hasValidator {
			var validationErr error
			validation, validationErr = validator.LatestCorpusValidation(ctx, suite.GetSuiteId())
			if validationErr == nil && validation != nil && validation.Result != nil && validation.Result.GetRollup() != nil {
				rollup := validation.Result.GetRollup()
				validatedPositives += rollup.GetPositives()
				validatedStale += rollup.GetStale()
			}
		}
		for _, run := range suiteRuns {
			if internaleval.AutomaticRoutingEvidence(suite, run, validation, r.now()) {
				runs = append(runs, run)
			}
		}
	}
	evidence.CorpusAllStale = validatedPositives > 0 && validatedStale == validatedPositives
	evidence.RecentPassingRun = hasRecentPassingDirectRun(runs, r.now()) && !evidence.CorpusAllStale
	if newest == nil {
		return evidence, nil
	}
	created := evalRunCreatedAt(newest)
	age := r.now().UTC().Sub(created)
	aggregate := newest.GetAggregate()
	evidence.RunID = newest.GetRunId()
	evidence.Fresh = !created.IsZero() && age >= 0 && age <= evalQualityFreshnessWindow
	evidence.Degraded = newest.GetDegraded()
	if aggregate != nil {
		evidence.MeanStrongTop1 = aggregate.GetMeanStrongTop1()
		evidence.MaxGibberishScore = aggregate.GetMaxGibberishScore()
		evidence.GibberishLeak = internalrouting.QualityJunkLeak(evidence.MaxGibberishScore, evidence.MeanStrongTop1)
	}
	return evidence, nil
}

func evalRunCreatedAt(run *evalv1.EvalRun) time.Time {
	if run == nil {
		return time.Time{}
	}
	created, _ := time.Parse(time.RFC3339Nano, run.GetCreatedAt())
	return created
}

// hasRecentPassingDirectRun answers the evidence-gate question over the
// bounded provider-direct history. A newer unavailable or degraded run must
// not erase a still-fresh passing run: the gate measures whether the provider
// has recent direct quality evidence, not whether the latest federated attempt
// happened to reach every provider.
func hasRecentPassingDirectRun(runs []*evalv1.EvalRun, now time.Time) bool {
	for _, run := range runs {
		if run == nil || run.GetTier() != "provider_direct" || run.GetDegraded() {
			continue
		}
		created, err := time.Parse(time.RFC3339Nano, run.GetCreatedAt())
		if err != nil {
			continue
		}
		age := now.UTC().Sub(created)
		if age < 0 || age > evalQualityFreshnessWindow {
			continue
		}
		aggregate := run.GetAggregate()
		if aggregate == nil || aggregate.GetGradedCases() <= 0 || aggregate.GetPassRate() < 0.5 {
			continue
		}
		return true
	}
	return false
}

// autoRouteExternalEnabled reads the OT-P2-002 opt-in flag from the environment.
// DEFAULT FALSE: strategy-driven external auto-routing + fallback escalation
// only fire when an operator explicitly sets SEARCH_HUB_AUTO_ROUTE_EXTERNAL to a
// truthy value (1/true/yes/on). Keeps the thin-router default behavior — a plain
// federated query never reaches a rate-limited external corpus on its own.
func autoRouteExternalEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("SEARCH_HUB_AUTO_ROUTE_EXTERNAL"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func durationEnv(logger *log.Logger, key string, fallback, min, max time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		logConfigFallback(logger, key, raw, fallback, "invalid duration")
		return fallback
	}
	if v < min || v > max {
		logConfigFallback(logger, key, raw, fallback, "outside supported range")
		return fallback
	}
	return v
}

func intEnv(logger *log.Logger, key string, fallback, min, max int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		logConfigFallback(logger, key, raw, fallback, "invalid integer")
		return fallback
	}
	if v < min || v > max {
		logConfigFallback(logger, key, raw, fallback, "outside supported range")
		return fallback
	}
	return v
}

func logConfigFallback(logger *log.Logger, key, raw string, fallback any, reason string) {
	if logger == nil {
		logger = log.Default()
	}
	logger.Printf("routing config: ignoring %s=%q (%s); using default %v", key, raw, reason, fallback)
}

// scenarioResolver adapts api-core/discovery's Resolver to the router's
// URLResolver seam. The discovery resolver uses a short-lived address cache
// (with failure invalidation), so repeated leaves from one scenario do not
// fork one CLI process per provider while a re-ported provider still converges
// quickly. This is backend resolution, never a client-computed URL.
type scenarioResolver struct {
	r *discovery.Resolver
}

func newScenarioResolver() *scenarioResolver {
	return &scenarioResolver{r: discovery.NewResolver(discovery.ResolverConfig{})}
}

func (s *scenarioResolver) ResolveScenarioURL(ctx context.Context, scenarioID string) (string, error) {
	return s.r.ResolveScenarioURLDefault(ctx, scenarioID)
}
