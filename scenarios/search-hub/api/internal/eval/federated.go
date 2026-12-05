package eval

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	internalrouting "search-hub/internal/routing"

	"github.com/vrooli/api-core/schedule"

	aisearch "github.com/vrooli/ai-go/search"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/shared"
)

// QueryClient is the consumer-owned seam for the public federated query path.
// The eval domain observes the routing contract and never imports Router.
type QueryClient interface {
	Query(context.Context, *routingv1.QueryRequest) (*routingv1.QueryResponse, error)
}

// RoutabilityReader supplies the router's automatic-eligibility view to the
// federated evaluator. A provider that is deliberately withheld by freshness,
// lifecycle, or evidence policy is not a selector miss: the evaluator must
// record that case as unavailable so quality metrics describe only the leaves
// the automatic router was allowed to reach.
type RoutabilityReader interface {
	Status(context.Context) (*routingv1.StatusResponse, error)
}

// SubstrateSnapshotter is an optional extension implemented by the production
// routing client. It captures the live serving substrate once per federated
// run, while QueryResponse contributes the selector leg for the actual cases.
// Keeping this optional preserves the small QueryClient seam used by unit
// tests and by offline callers.
type SubstrateSnapshotter interface {
	Snapshot(context.Context) *evalv1.ConfigSnapshot
}

const defaultFederatedMargin = 0.01

const (
	// Federated grading is an unattended evidence run, not the interactive
	// query path. Give automatic classification, provider fan-out, and the
	// provider's own bounded search enough time to finish so infrastructure
	// latency is recorded as unavailable only after the router's 25s query
	// budget, rather than being mistaken for routing quality.
	defaultFederatedCaseTimeout = 30 * time.Second
	federatedEvalConcurrency    = 8
)

// FederatedRunner evaluates the same registered corpus through QueryService,
// recording routing, ranking, margin, and honest degradation evidence.
type FederatedRunner struct {
	resolver    ProviderResolver
	query       QueryClient
	clock       schedule.Clock
	newID       func() string
	routability RoutabilityReader
	evidence    IdentityEvidenceReaders
}

type federatedCaseObservation struct {
	result         *evalv1.CaseResult
	latency        int64
	degraded       bool
	degradedReason string
	selectorLeg    string
	rerankerLeg    string
	searchErr      error
	hits           []*routingv1.SearchHit
}

func NewFederatedRunner(resolver ProviderResolver, query QueryClient, clk schedule.Clock, newID func() string) *FederatedRunner {
	return NewFederatedRunnerWithRoutability(resolver, query, clk, newID, nil)
}

// NewFederatedRunnerWithRoutability preserves the small constructor used by
// offline callers while wiring the production runner to the same eligibility
// status surface that governs automatic routing.
func NewFederatedRunnerWithRoutability(resolver ProviderResolver, query QueryClient, clk schedule.Clock, newID func() string, routability RoutabilityReader, evidence ...IdentityEvidenceReaders) *FederatedRunner {
	if newID == nil {
		newID = func() string { return "federated-run" }
	}
	var readers IdentityEvidenceReaders
	if len(evidence) > 0 {
		readers = evidence[0]
	}
	return &FederatedRunner{resolver: resolver, query: query, clock: clk, newID: newID, routability: routability, evidence: readers}
}

func (r *FederatedRunner) comparisonIdentity(ctx context.Context, suite *evalv1.EvalSuite, snapshot *evalv1.ConfigSnapshot, denominator *evalv1.FixedDenominatorSnapshot, persisted bool) *evalv1.EvaluationIdentity {
	caller := CallerIdentity{}
	if hasSearchHubWorkloadCase(suite) && r.evidence.Caller != nil {
		if resolved, err := r.evidence.Caller.ResolveCallerIdentity(ctx, suite); err == nil {
			caller = resolved
		}
	}
	var validation *CorpusValidationRecord
	if r.evidence.Validation != nil {
		validation, _ = r.evidence.Validation.LatestCorpusValidation(ctx, suite.GetSuiteId())
	}
	identity := BuildComparisonIdentity(suite, snapshot, caller, validation, r.clock.Now())
	if persisted {
		identity = BindFixedDenominatorIdentity(identity, denominator)
	}
	return identity
}

func (r *FederatedRunner) fixedDenominator(ctx context.Context, suite *evalv1.EvalSuite) (*evalv1.FixedDenominatorSnapshot, aisearch.FixedDenominator, bool, error) {
	return resolveFixedDenominator(ctx, suite, r.evidence.Denominators, r.clock.Now())
}

func (r *FederatedRunner) Run(ctx context.Context, suite *evalv1.EvalSuite, tag string, limit int32) (*evalv1.EvalRun, error) {
	return r.RunWithStrategy(ctx, suite, tag, limit, "")
}

// RunWithStrategy evaluates the federated suite through one registered
// retrieval strategy. Empty strategyName preserves the active-strategy path;
// non-empty names are carried on every query so the router and stored run tag
// describe the same experiment arm.
func (r *FederatedRunner) RunWithStrategy(ctx context.Context, suite *evalv1.EvalSuite, tag string, limit int32, strategyName string) (*evalv1.EvalRun, error) {
	return r.runWithStrategy(ctx, suite, tag, limit, strategyName, nil)
}

// RunWithStrategyAndExclusions evaluates an arm against an eligibility
// snapshot captured by the strategy-comparison coordinator. Reusing one
// snapshot across arms prevents query-triggered demotions from changing the
// denominator mid-comparison and making otherwise paired evidence
// incomparable.
func (r *FederatedRunner) RunWithStrategyAndExclusions(ctx context.Context, suite *evalv1.EvalSuite, tag string, limit int32, strategyName string, exclusions map[string]string) (*evalv1.EvalRun, error) {
	if exclusions == nil {
		exclusions = map[string]string{}
	}
	return r.runWithStrategy(ctx, suite, tag, limit, strategyName, exclusions)
}

func (r *FederatedRunner) runWithStrategy(ctx context.Context, suite *evalv1.EvalSuite, tag string, limit int32, strategyName string, exclusions map[string]string) (*evalv1.EvalRun, error) {
	if suite == nil {
		return nil, fmt.Errorf("nil suite")
	}
	denominatorSnapshot, denominator, persistedDenominator, err := r.fixedDenominator(ctx, suite)
	if err != nil {
		return nil, err
	}
	evaluationSuite := suite
	if denominatorSnapshot != nil {
		evaluationSuite, err = SuiteWithFixedDenominator(suite, denominatorSnapshot)
		if err != nil {
			return nil, fmt.Errorf("prepare fixed denominator suite: %w", err)
		}
	}
	if suite.GetSuiteId() != RouterSuiteID {
		if _, err := r.resolver.Get(ctx, suite.GetProviderId()); err != nil {
			return nil, fmt.Errorf("resolve provider %q: %w", suite.GetProviderId(), err)
		}
	}
	if limit <= 0 {
		limit = effectiveLimit(evaluationSuite, limit)
	}
	if suite.GetSuiteId() == RouterSuiteID {
		// The composed router suite measures provider selection only; its
		// routing-only marker bypasses the hit reranker and authorizes a
		// strategy override.
		ctx = internalrouting.WithRoutingEvaluation(ctx)
	}
	// A provider-owned suite is evaluated through the ordinary ranked path:
	// automatic provider selection plus cross-provider reranking. Narrowing it
	// to the provider (background marker) or bypassing the reranker would
	// report a provider-sorted group concatenation as "retrieval recall",
	// which is not the unified list an agent actually receives.
	cases := evaluationSuite.GetCases()
	results := make([]*evalv1.CaseResult, len(cases))
	latencies := make([]int64, len(cases))
	observations := make([]federatedCaseObservation, len(cases))
	var unavailable []*evalv1.UnavailableCase
	var fixedDenominatorGrade *aisearch.SuiteReport
	run := &evalv1.EvalRun{
		RunId:   r.newID(),
		SuiteId: evaluationSuite.GetSuiteId(),
		Tag:     tag,
		Tier:    "federated",
		Config:  defaultFederatedConfig(),
	}
	if snapshotter, ok := r.query.(SubstrateSnapshotter); ok {
		if snapshot := snapshotter.Snapshot(ctx); snapshot != nil {
			run.Config = snapshot
		}
	}
	if run.Config.GetSelectorLeg() == "" {
		run.Config.SelectorLeg = "unknown"
	}
	if run.Config.GetRerankerLeg() == "" {
		run.Config.RerankerLeg = "unknown"
	}
	if run.Config.GetEmbedModel() == "" {
		run.Config.EmbedModel = "unknown"
	}
	automaticExclusions := exclusions
	if automaticExclusions == nil {
		automaticExclusions = r.automaticExclusions(ctx, evaluationSuite)
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	workerCount := federatedEvalConcurrency
	if len(cases) < workerCount {
		workerCount = len(cases)
	}
	for worker := 0; worker < workerCount; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				if isExcludedEvaluationCase(cases[index]) {
					reason := "candidate excluded from fixed acceptance denominator"
					if cases[index] != nil && slices.Contains(cases[index].GetTags(), "generated") {
						reason = "generated case excluded until owner review"
					}
					observations[index] = federatedCaseObservation{result: &evalv1.CaseResult{
						CaseId: cases[index].GetCaseId(), Outcome: "n/a",
						OutcomeReason: reason,
					}}
					continue
				}
				observations[index] = r.runFederatedCase(ctx, evaluationSuite, cases[index], limit, strategyName, automaticExclusions)
			}
		}()
	}
	for index := range cases {
		jobs <- index
	}
	close(jobs)
	wg.Wait()
	for index, observation := range observations {
		results[index] = observation.result
		latencies[index] = observation.latency
		if observation.selectorLeg != "" && run.Config.GetSelectorLeg() == "unknown" {
			run.Config.SelectorLeg = observation.selectorLeg
		}
		if observation.rerankerLeg != "" && run.Config.GetRerankerLeg() == "unknown" {
			run.Config.RerankerLeg = observation.rerankerLeg
			run.Config.RerankEnabled = observation.rerankerLeg != "none"
		}
		if observation.degraded {
			run.Degraded = true
			if run.DegradedReason == "" {
				run.DegradedReason = observation.degradedReason
			}
		}
	}
	if denominatorSnapshot != nil {
		preloaded := newPreloadedSuiteSearcher()
		for index, observation := range observations {
			preloaded.Add(cases[index], observation.hits, observation.searchErr)
		}
		searchSuite := aisearch.TestSuite{SuiteID: denominator.SuiteID, Cases: denominator.Cases}
		policy := aisearch.DefaultScoringPolicy
		policy.GateK, policy.DeepK = int(limit), int(limit)
		grade, gradeErr := aisearch.GradeSuiteOnFixedDenominator(ctx, preloaded, searchSuite, denominator, policy)
		if gradeErr != nil {
			return nil, fmt.Errorf("grade fixed denominator: %w", gradeErr)
		}
		fixedDenominatorGrade = &grade
		applyFixedDenominatorGradeFederated(results, grade)
	}
	for _, result := range results {
		if result == nil {
			continue
		}
		if result.GetOutcome() == "unavailable" {
			unavailable = append(unavailable, &evalv1.UnavailableCase{CaseId: result.GetCaseId(), Reason: result.GetOutcomeReason()})
		}
		if result.GetOutcome() == "error" || result.GetOutcome() == "unavailable" {
			run.Degraded = true
			if run.DegradedReason == "" {
				run.DegradedReason = result.GetOutcomeReason()
			}
		}
	}
	// A provider-owned federated run now exercises the ordinary ranked path, so
	// the selector leg is whatever the live response reported (already copied
	// from the per-case observations above). Do not fabricate a
	// "background_provider" label that would describe a route this run did not take.
	run.ComparisonIdentity = r.comparisonIdentity(ctx, suite, run.Config, denominatorSnapshot, persistedDenominator)
	run.Results = results
	run.Aggregate = aggregate(evaluationSuite, results, latencies)
	applyFixedDenominatorMetrics(run.Aggregate, fixedDenominatorGrade)
	run.UnavailableCases = unavailable
	run.Aggregate.UnavailableCases = int32(len(unavailable))
	run.Aggregate.RoutingPrecision, run.Aggregate.RetrievalRecall = federatedRates(evaluationSuite, results)
	if run.Aggregate.GradedCases > 0 {
		run.Aggregate.PassRate = float64(run.Aggregate.Met) / float64(run.Aggregate.GradedCases)
	}
	if len(unavailable) > 0 && run.Aggregate.GradedCases == 0 {
		run.UnavailableReason = unavailable[0].GetReason()
	}
	return run, nil
}

func (r *FederatedRunner) automaticExclusions(ctx context.Context, suite *evalv1.EvalSuite) map[string]string {
	if r.routability == nil || suite.GetSuiteId() != RouterSuiteID {
		return nil
	}
	status, err := r.routability.Status(ctx)
	if err != nil || status == nil {
		// A missing status snapshot must not invent eligibility. Preserve the
		// historical grading path and let the run's query evidence stand on its
		// own; the substrate snapshot still records the serving leg.
		return nil
	}
	exclusions := make(map[string]string)
	for _, provider := range status.GetProviders() {
		if provider == nil || provider.GetProviderId() == "" || provider.GetAutomaticEligible() {
			continue
		}
		reason := strings.TrimSpace(provider.GetAutomaticExclusionReason())
		if reason == "" {
			reason = "automatic eligibility policy withheld the provider"
		}
		exclusions[provider.GetProviderId()] = reason
	}
	return exclusions
}

func (r *FederatedRunner) runFederatedCase(ctx context.Context, suite *evalv1.EvalSuite, c *evalv1.EvalCase, limit int32, strategyName string, automaticExclusions map[string]string) federatedCaseObservation {
	start := r.clock.Now()
	caseCtx := ctx
	timeout := caseTimeout(ctx)
	if timeout <= 0 {
		timeout = defaultFederatedCaseTimeout
	}
	caseCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	runQuery := r.query.Query
	routingResponse, err := runQuery(caseCtx, &routingv1.QueryRequest{Query: c.GetQuery(), Scope: c.GetScope(), Limit: limit, StrategyName: strategyName})
	latency := r.clock.Now().Sub(start).Milliseconds()
	expectedProvider := c.GetExpectedProviderId()
	if expectedProvider == "" {
		expectedProvider = suite.GetProviderId()
	}
	cr := &evalv1.CaseResult{CaseId: c.GetCaseId(), ExpectedProviderId: expectedProvider, AttemptCount: 1, LatencyMs: int32(latency)}
	if routingResponse != nil {
		cr.RoutingTrace = routingResponse.GetRoutingTrace()
	}
	if reason, withheld := automaticExclusions[expectedProvider]; withheld {
		cr.Outcome = "unavailable"
		cr.OutcomeReason = fmt.Sprintf("expected provider %q withheld from automatic routing: %s", expectedProvider, reason)
		return federatedCaseObservation{result: cr, latency: latency, searchErr: err}
	}
	if err != nil {
		cr.Outcome = "error"
		cr.OutcomeReason = err.Error()
		cr.RoutingTrace = &sharedv1.RoutingTrace{
			StrategyName:      strategyName,
			IndexStatus:       "unavailable",
			UnavailableReason: "query_error: " + err.Error(),
		}
		if unavailableError(err) || ctx.Err() != nil || caseCtx.Err() != nil {
			cr.Outcome = "unavailable"
		}
		return federatedCaseObservation{result: cr, latency: latency}
	}
	cr.ProviderRouted = slices.Contains(routingResponse.GetCorporaSearched(), expectedProvider)
	top := routingResponse.GetRanked()
	if len(top) == 0 {
		top = flattenGroups(routingResponse.GetGroups())
	}
	// Keep the exact returned ranked hits for shared fixed-denominator grading.
	// The grader consumes the same retrieval response the evaluator observed.
	cr.Top = toScoredHits(top)
	rankProvider := ""
	if cr.ProviderRouted {
		rankProvider = c.GetExpectedProviderId()
	}
	cr.ExpectedRank = expectedRankForHits(c, top, rankProvider)
	if len(top) > 0 {
		cr.ObservedTopScore = top[0].GetScore()
		cr.Margin = margin(top)
	}
	floor := c.GetExpectMinMargin()
	if floor <= 0 {
		floor = defaultFederatedMargin
		cr.OutcomeReason = fmt.Sprintf("default margin floor %.2f", floor)
	}
	observation := federatedCaseObservation{
		result:      cr,
		latency:     latency,
		hits:        append([]*routingv1.SearchHit(nil), top...),
		selectorLeg: strings.TrimSpace(routingResponse.GetSelectorLeg()),
		rerankerLeg: strings.TrimSpace(routingResponse.GetRerankerLeg()),
		degraded:    routingResponse.GetDegraded(),
	}
	if observation.degraded {
		if explanation := routingResponse.GetRoutingExplanation(); len(explanation) > 0 {
			observation.degradedReason = explanation[0]
		} else {
			observation.degradedReason = routingResponse.GetRoutingDegradeReason()
		}
	}
	switch {
	case isFederatedNegativeCase(c):
		// Negative cases declare that no specific result is expected. They are
		// therefore a routing-safety constraint, not a positive retrieval
		// target: an unrelated provider answer must not turn an otherwise
		// gradeable federated run into a false positive miss. The provider-direct
		// tier already owns the score-ceiling check; federated recall excludes
		// these cases from its positive denominator below.
		cr.Outcome = "met"
		cr.OutcomeReason = "negative case: no expected result was declared"
	case len(top) == 0:
		cr.Outcome = "no_result"
		cr.OutcomeReason = fmt.Sprintf("expected provider %q returned no results", expectedProvider)
	case !cr.ProviderRouted && cr.ExpectedRank > 0:
		cr.Outcome = "answered_by_sibling"
		cr.OutcomeReason = fmt.Sprintf("expected result answered by a sibling; provider %q was absent from corpora_searched", expectedProvider)
	case !cr.ProviderRouted:
		cr.Outcome = "misrouted"
		cr.OutcomeReason = fmt.Sprintf("non-owner provider answered while expected provider %q was absent from corpora_searched", expectedProvider)
	case cr.ExpectedRank == 0:
		cr.Outcome = "below_expectation"
	case c.GetExpectWithinTopK() > 0 && cr.ExpectedRank > c.GetExpectWithinTopK():
		cr.Outcome = "below_expectation"
	case cr.Margin < floor:
		cr.Outcome = "thin_margin"
	default:
		cr.Outcome = "met"
	}
	return observation
}

func defaultFederatedConfig() *evalv1.ConfigSnapshot {
	return &evalv1.ConfigSnapshot{SelectorLeg: "unknown", RerankerLeg: "unknown", EmbedModel: "unknown"}
}

// isFederatedNegativeCase narrows the provider-direct negative-case contract
// to cases that genuinely have no positive target. A gibberish tag alone must
// not suppress grading when a suite also declares an expected identifier.
func isFederatedNegativeCase(c *evalv1.EvalCase) bool {
	return isNegativeCase(c) && len(c.GetExpectIds()) == 0
}

// federatedRates splits the end-to-end federated verdict without changing the
// historical pass_rate. Routing precision is the fraction of gradeable cases
// where the suite owner appeared in the routed provider set. Retrieval recall
// is the fraction of those owner-routed gradeable cases whose expected id was
// within the case's expect_within_top_k (or present when no K was declared).
// A nil result means the denominator was empty: proto presence preserves the
// distinction between not measured and a measured zero.
func federatedRates(suite *evalv1.EvalSuite, results []*evalv1.CaseResult) (*float64, *float64) {
	withinTopK := make(map[string]int32, len(suite.GetCases()))
	negative := make(map[string]bool, len(suite.GetCases()))
	for _, c := range suite.GetCases() {
		withinTopK[c.GetCaseId()] = c.GetExpectWithinTopK()
		negative[c.GetCaseId()] = isFederatedNegativeCase(c)
	}
	var gradeable, routed, positiveRouted, recalled int
	for _, result := range results {
		if !federatedGradeable(result.GetOutcome()) {
			continue
		}
		gradeable++
		if !result.GetProviderRouted() {
			continue
		}
		routed++
		if negative[result.GetCaseId()] {
			continue
		}
		positiveRouted++
		k := withinTopK[result.GetCaseId()]
		if result.GetExpectedRank() > 0 && (k <= 0 || result.GetExpectedRank() <= k) {
			recalled++
		}
	}
	var routingPrecision, retrievalRecall *float64
	if gradeable > 0 {
		value := float64(routed) / float64(gradeable)
		routingPrecision = &value
	}
	if positiveRouted > 0 {
		value := float64(recalled) / float64(positiveRouted)
		retrievalRecall = &value
	}
	return routingPrecision, retrievalRecall
}

func federatedGradeable(outcome string) bool {
	switch outcome {
	case "met", "below_expectation", "above_expectation", "unexpected_hit", "answered_by_sibling", "misrouted", "no_result", "thin_margin":
		return true
	default:
		return false
	}
}

func applyFixedDenominatorGradeFederated(results []*evalv1.CaseResult, grade aisearch.SuiteReport) {
	byID := make(map[string]*evalv1.CaseResult, len(results))
	for _, result := range results {
		if result != nil {
			byID[result.GetCaseId()] = result
		}
	}
	for _, report := range grade.PerCase {
		result := byID[report.CaseID]
		if result == nil || result.GetOutcome() == "error" || result.GetOutcome() == "unavailable" || result.GetOutcome() == "misrouted" || result.GetOutcome() == "answered_by_sibling" {
			continue
		}
		result.ExpectedRank = int32(report.ExpectedRank)
		result.ObservedTopScore = report.ObservedTopScore
		if report.Outcome == aisearch.CaseOutcomeHit {
			if result.GetOutcome() == "met" {
				continue
			}
			// Preserve routing and margin failures: a shared retrieval hit cannot
			// make a thin margin or route miss pass.
			if result.GetOutcome() == "no_result" || result.GetOutcome() == "below_expectation" {
				result.Outcome = "met"
				result.OutcomeReason = "fixed-denominator expected document retrieved"
			}
			continue
		}
		// A frozen positive target absent from the actual ranked response is a
		// miss even if the live suite previously removed or relabelled it.
		if result.GetOutcome() == "met" || result.GetOutcome() == "no_result" {
			result.Outcome = "below_expectation"
		}
		result.OutcomeReason = "fixed-denominator expected document missing"
	}
}

func expectedRankForHits(c *evalv1.EvalCase, hits []*routingv1.SearchHit, providerID string) int32 {
	for i, hit := range hits {
		if (providerID == "" || hit.GetProviderId() == providerID) && matchingExpectedIdentity(c, hit) != "" {
			return int32(i + 1)
		}
	}
	return 0
}

func matchingExpectedIdentity(c *evalv1.EvalCase, hit *routingv1.SearchHit) string {
	if c == nil || hit == nil {
		return ""
	}
	field := strings.TrimSpace(c.GetExpectedIdentityField())
	for _, want := range c.GetExpectIds() {
		if field == "" {
			if hit.GetId() == want {
				return want
			}
		} else if metadata := hit.GetMetadata(); metadata != nil && metadataIdentityEquals(metadata.AsMap(), field, want) {
			return want
		}
	}
	return ""
}

func metadataIdentityEquals(metadata map[string]any, field, want string) bool {
	field = strings.TrimSpace(field)
	if field == "" || want == "" {
		return false
	}
	var value any = metadata
	for _, part := range strings.Split(field, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return false
		}
		value, ok = object[part]
		if !ok {
			return false
		}
	}
	actual, ok := value.(string)
	return ok && actual == want
}

func margin(hits []*routingv1.SearchHit) float64 {
	if len(hits) < 2 || hits[0].GetScore() <= 0 {
		return 0
	}
	return (hits[0].GetScore() - hits[1].GetScore()) / hits[0].GetScore()
}

func flattenGroups(groups []*routingv1.ProviderResultGroup) []*routingv1.SearchHit {
	var out []*routingv1.SearchHit
	for _, group := range groups {
		if group != nil {
			out = append(out, group.GetHits()...)
		}
	}
	return out
}
