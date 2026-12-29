package routing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"search-hub/internal/providers"
	internalregistry "search-hub/internal/registry"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	indexObservationTTL     = 5 * time.Second
	statusProbeDefault      = 2 * time.Second
	statusProbeFloor        = 250 * time.Millisecond
	statusProbeCeiling      = 2 * time.Second
	statusProbeLatencyScale = 2
)

var statusProbeSequence atomic.Uint64

// ErrInvalidProviderStatusRequest reports a caller that did not select one
// concrete provider for the scoped readiness probe.
type ErrInvalidProviderStatusRequest struct{}

func (ErrInvalidProviderStatusRequest) Error() string { return "provider_id is required" }

// ErrProviderStatusNotFound means the exact provider is not currently active
// and therefore cannot be the target of a readiness probe.
type ErrProviderStatusNotFound struct{ ProviderID string }

func (e ErrProviderStatusNotFound) Error() string {
	return fmt.Sprintf("active provider %q not found", e.ProviderID)
}

// Status reports federation health (Phase 7): per-provider reachability plus
// whether the classifier and reranker models are available. It lists the ACTIVE
// leaves (capability_gap stubs carry no endpoint and are excluded), resolves
// each leaf's scenario URL to gauge reachability, and probes the optional
// Classifier/Reranker Available seams.
//
// It never fails on an individual provider — an unresolvable leaf is reported
// as unreachable+degraded rather than erroring the whole call. It returns an
// error if the registry read fails or the caller cancels.
func (r *Router) Status(ctx context.Context) (*routingv1.StatusResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.providerBreakers.restore(ctx)
	active, err := r.deps.Lister.List(ctx, internalregistry.ListFilter{
		State: int32(registryv1.ProviderState_PROVIDER_STATE_ACTIVE),
	})
	if err != nil {
		return nil, fmt.Errorf("list providers: %w", err)
	}

	// Provider status probes are independent, but the worker pool is bounded by
	// the same concurrency factor as query fan-out. This keeps a fleet-sized
	// status read from creating an unbounded goroutine/probe burst.
	quality := r.providerQuality(ctx, active)
	caller := callerPartition(ctx)
	health := make([]*routingv1.ProviderHealth, len(active))
	workerCount := r.deps.Concurrency
	if workerCount <= 0 {
		workerCount = r.factors.Concurrency
	}
	if workerCount > len(active) {
		workerCount = len(active)
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for worker := 0; worker < workerCount; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				health[i] = r.providerHealth(ctx, active[i], quality, caller)
			}
		}()
	}
dispatch:
	for i := range active {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resp := &routingv1.StatusResponse{Providers: health}
	resp.ActiveStrategy = r.strategy.Name
	resp.Strategies = strategyInfos(r.strategies)
	registered := make(map[string]struct{}, len(active))
	for _, provider := range active {
		registered[provider.GetProviderId()] = struct{}{}
	}
	r.statusMu.Lock()
	for id := range r.indexObservations {
		if _, ok := registered[id]; !ok {
			delete(r.indexObservations, id)
		}
	}
	r.statusMu.Unlock()
	for providerID, stats := range r.providerBreakers.states() {
		if _, ok := registered[providerID]; ok {
			continue
		}
		resp.AuditProviders = append(resp.AuditProviders, &routingv1.ProviderHealth{
			ProviderId: providerID, Reachable: false, Degraded: true,
			AutomaticEligible: false, AutomaticExclusionReason: "unregistered accounting key; retained for audit",
			Reachability: "no registered provider descriptor", CircuitState: "unregistered",
			RecoveryState: "unregistered", TimesRouted: stats.routed, TotalHits: stats.hits,
			Stuck: proto.Bool(false), Lifecycle: "unregistered",
		})
	}
	for i, p := range active {
		if p.GetLifecycle() != registryv1.Lifecycle_LIFECYCLE_EXPERIMENTAL || health[i] == nil {
			continue
		}
		item := &registryv1.IncubatingProvider{
			ProviderId:  p.GetProviderId(),
			DeclaredAt:  p.GetDeclaredAt(),
			TimesRouted: health[i].GetTimesRouted(),
			TotalHits:   health[i].GetTotalHits(),
		}
		if r.deps.EvalQuality != nil {
			if evidence, ok := quality[p.GetProviderId()]; ok {
				item.SuitePresent = evidence.SuitePresent
				item.NextAction = incubatingNextAction(evidence)
			}
		}
		if item.GetNextAction() == "" {
			item.NextAction = "establish a reviewed suite and passing evidence"
		}
		resp.Incubating = append(resp.Incubating, item)
	}
	// The proto field is retained for wire compatibility with older clients;
	// the interactive LLM classifier was retired in favor of the lexical
	// strategy, so it is always false.
	resp.ClassifierAvailable = false
	resp.RerankerAvailable = r.deps.Reranker != nil && r.deps.Reranker.Available(ctx)
	resp.RerankerLeg = activeRerankerLeg(ctx, r.deps.Reranker)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Compute the quorum from the states actually reported in this response.
	resp.CircuitOpenQuorum = CircuitOpenQuorumThreshold
	if len(health) > 0 {
		open := 0
		for _, h := range health {
			if h.GetCircuitState() == "open" {
				open++
			}
		}
		resp.CircuitOpenShare = float64(open) / float64(len(health))
		resp.FederationDegraded = resp.CircuitOpenShare >= CircuitOpenQuorumThreshold
	}
	return resp, nil
}

// ProviderStatus performs a live readiness probe for one selected provider.
// It intentionally skips the federation-wide cache and all unselected leaves.
func (r *Router) ProviderStatus(ctx context.Context, providerID string) (*routingv1.ProviderStatusResponse, error) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return nil, ErrInvalidProviderStatusRequest{}
	}
	active, err := r.deps.Lister.List(ctx, internalregistry.ListFilter{
		ProviderID: providerID,
		State:      int32(registryv1.ProviderState_PROVIDER_STATE_ACTIVE),
	})
	if err != nil {
		return nil, fmt.Errorf("list selected provider: %w", err)
	}
	if len(active) != 1 || active[0].GetProviderId() != providerID {
		return nil, ErrProviderStatusNotFound{ProviderID: providerID}
	}
	health := r.providerHealth(ctx, active[0], r.providerQuality(ctx, active), "")
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &routingv1.ProviderStatusResponse{
		ProviderId: providerID,
		Health:     health,
		ObservedAt: timestamppb.New(r.deps.Now().UTC()),
	}, nil
}

func strategyInfos(catalog map[string]compiledStrategy) []*routingv1.RetrievalStrategyInfo {
	items := make([]RetrievalStrategy, 0, len(catalog))
	for _, strategy := range catalog {
		if strategy.policyErr == nil {
			items = append(items, strategy.RetrievalStrategy)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	result := make([]*routingv1.RetrievalStrategyInfo, 0, len(items))
	for _, strategy := range items {
		info := &routingv1.RetrievalStrategyInfo{Name: strategy.Name, Description: strategy.Description}
		for _, stage := range strategy.Stages {
			params, _ := json.Marshal(stage.Params)
			info.Stages = append(info.Stages, &routingv1.RetrievalStageInfo{Kind: string(stage.Kind), ParamsJson: string(params)})
		}
		result = append(result, info)
	}
	return result
}

func activeRerankerLeg(ctx context.Context, reranker Reranker) string {
	if reranker == nil {
		return "none"
	}
	if named, ok := reranker.(interface{ ActiveName(context.Context) string }); ok {
		if leg := strings.TrimSpace(named.ActiveName(ctx)); leg != "" {
			return leg
		}
	}
	return "none"
}

// providerHealth resolves one leaf's reachability and, only on this status
// path, probes the provider-declared status endpoint for index age. The probe
// is deliberately absent from Query, so status inspection cannot add query
// latency or turn Search Hub into the owner of provider corpus state.
func (r *Router) providerHealth(ctx context.Context, p *registryv1.ProviderDescriptor, quality map[string]EvalQualityEvidence, fleetCaller string) *routingv1.ProviderHealth {
	h := &routingv1.ProviderHealth{ProviderId: p.GetProviderId(), AutomaticEligible: true, Stuck: proto.Bool(false), Lifecycle: lifecycleName(p.GetLifecycle()), DeclaredAt: p.GetDeclaredAt()}
	budget := effectiveFreshnessBudget(p)
	h.FreshnessBudget = budget.String()
	if tuning := p.GetTuning(); tuning != nil {
		h.EmbeddingModel = tuning.GetEmbedModel()
	}
	h.RecoveryState = "healthy"
	h.CircuitState = "closed"
	if reason := strings.TrimSpace(p.GetJunkLeakOptOutReason()); reason != "" {
		h.QualityGateOptedOut = true
		h.QualityGateOptOutReason = reason
	}
	if lifecycle := p.GetLifecycle(); lifecycle != registryv1.Lifecycle_LIFECYCLE_UNSPECIFIED && lifecycle != registryv1.Lifecycle_LIFECYCLE_PRODUCTION {
		h.AutomaticEligible = false
		h.AutomaticExclusionReason = fmt.Sprintf("lifecycle=%s; explicit selector required", lifecycleName(lifecycle))
	}
	if r.deps.EvalQuality != nil {
		if evidence, ok := quality[p.GetProviderId()]; !ok {
			h.AutomaticEligible = false
			h.AutomaticExclusionReason = "quality evidence unavailable"
		} else if reason := automaticEvidenceExclusion(evidence); reason != "" {
			h.AutomaticEligible = false
			h.AutomaticExclusionReason = "evidence: " + reason
		} else if evidence.leaksJunk() && !h.QualityGateOptedOut {
			h.AutomaticEligible = false
			h.QualityWithheld = true
			h.QualityEvidenceRunId = evidence.RunID
			h.QualityWithheldReason = fmt.Sprintf("withheld (junk leak): gibberish=%.3f exceeds strongest real=%.3f by at least %.3f", evidence.MaxGibberishScore, evidence.MeanStrongTop1, QualityJunkLeakMargin)
			h.AutomaticExclusionReason = h.QualityWithheldReason + "; run=" + evidence.RunID
		}
	}
	r.providerBreakers.clearExpiredProbation(p.GetProviderId(), r.deps.Now())
	h.Demoted, h.TimesRouted, h.TotalHits = r.providerBreakers.demotion(p.GetProviderId())
	stats := r.providerBreakers.state(p.GetProviderId())
	var stuck bool
	h.RecoveryState, stuck = providerRecoveryState(stats, h.Demoted, r.deps.Now())
	h.Stuck = proto.Bool(stuck)
	if h.Demoted {
		h.AutomaticEligible = false
		deadline := r.providerBreakers.demotionDeadline(p.GetProviderId())
		if h.AutomaticExclusionReason == "" && stats != nil && !deadline.IsZero() && !r.deps.Now().Before(deadline) && !stats.probation {
			h.AutomaticEligible = true
			h.AutomaticExclusionReason = "graded-empty demotion decay elapsed; next automatic route is a recovery probe"
		}
		emptyStreak := int64(0)
		if stats != nil {
			emptyStreak = stats.emptyStreak
		}
		h.DemotionReason = fmt.Sprintf("demoted from automatic routing after %d successful empty responses (demotion-window routed=%d, demotion-window hits=%d); decay deadline=%s", emptyStreak, h.TimesRouted, h.TotalHits, deadline.Format(time.RFC3339))
		if stats != nil && stats.trigger != "" {
			h.DemotionReason += "; trigger=" + stats.trigger
		}
		if h.AutomaticExclusionReason == "" {
			h.AutomaticExclusionReason = h.DemotionReason
		}
	}
	if open, note := r.providerBreakers.status(p.GetProviderId(), r.deps.Now()); open {
		h.Degraded = true
		if strings.Contains(note, "recovery probe is due") {
			h.Reachable = true
			h.CircuitState = "probe_due"
			h.Reachability = "circuit_cooldown_elapsed_probe_due"
		} else {
			h.Reachable = false
			h.CircuitState = "open"
			h.Reachability = "circuit_open"
		}
		h.IndexAge = "unreported: provider circuit unavailable"
		return h
	}

	hj := p.GetEndpoint().GetHttpJson()
	if hj == nil {
		h.Reachable = false
		h.Degraded = true
		h.Reachability = "no http endpoint registered"
		h.IndexAge = "unreported: no search endpoint registered"
		return h
	}

	base, err := r.deps.Resolver.ResolveScenarioURL(ctx, hj.GetScenarioId())
	if err != nil {
		h.Reachable = false
		h.Degraded = true
		h.Reachability = fmt.Sprintf("scenario %q unreachable: %s", hj.GetScenarioId(), oneLine(err.Error()))
		h.IndexAge = "unreported: provider unreachable"
		return h
	}

	h.Reachable = true
	h.Reachability = "endpoint resolved"
	snapshot := r.probeIndexStatus(ctx, p, base, fleetCaller)
	h.IndexAge, h.PointCount = snapshot.age, snapshot.documents
	h.ActiveGeneration, h.SourceFiles = snapshot.generation, snapshot.sourceFiles
	h.SemanticCards, h.GraphFacts = snapshot.semanticCards, snapshot.graphFacts
	h.IndexState = snapshot.state
	h.DegradedStages = append([]string(nil), snapshot.degraded...)
	h.Drifted = snapshot.drifted
	// A declared status endpoint that cannot report trustworthy freshness is
	// itself a degraded readiness signal. Keep endpoint reachability separate:
	// the Search route may resolve even when its status probe fails.
	if strings.HasPrefix(snapshot.age, "unreported:") {
		h.Degraded = true
		h.DegradedStages = append(h.DegradedStages, "provider_status_unavailable")
	}
	state := strings.ToLower(snapshot.state)
	ready := state == "ready" || state == "healthy" || strings.HasSuffix(state, "_state_ready")
	if (state != "" && !ready) || len(snapshot.degraded) > 0 {
		h.Degraded = true
	}
	stale := IsStaleIndexState(state)
	if strings.Contains(state, "unavailable") || stale {
		h.AutomaticEligible = false
		h.AutomaticExclusionReason = "provider index state: " + snapshot.state
	}
	lastIndexedAt := snapshot.timestamp
	if !lastIndexedAt.IsZero() {
		h.LastIndexedAt = timestamppb.New(lastIndexedAt)
		age := max(time.Duration(0), r.deps.Now().Sub(lastIndexedAt))
		h.IndexAge = age.Round(time.Second).String()
		if age > budget {
			stale = true
			h.AutomaticEligible = false
			h.AutomaticExclusionReason = fmt.Sprintf("stale index: age=%s exceeds freshness budget=%s", age.Round(time.Second), budget)
		}
	}
	if stale {
		h.Degraded = true
		h.DegradedStages = append(h.DegradedStages, "provider_index_stale")
	}
	return h
}

// IsStaleIndexState recognizes plain and enum-prefixed owner status values.
func IsStaleIndexState(state string) bool {
	return strings.Contains(strings.ToLower(state), "stale")
}

func effectiveFreshnessBudget(p *registryv1.ProviderDescriptor) time.Duration {
	if p != nil && p.GetFreshnessBudget() != nil {
		if budget := p.GetFreshnessBudget().AsDuration(); budget > 0 {
			return budget
		}
	}
	return internalregistry.DefaultFreshnessBudget
}

func incubatingNextAction(evidence EvalQualityEvidence) string {
	if !evidence.SuitePresent {
		return "register a reviewed provider suite"
	}
	if !evidence.LiveReviewedPositive {
		return "add a live reviewed positive case"
	}
	if evidence.CorpusAllStale {
		return "re-anchor stale reviewed positives"
	}
	if !evidence.RecentPassingRun {
		return "run a recent passing evaluation"
	}
	return "declare production lifecycle"
}

func lifecycleName(value registryv1.Lifecycle) string {
	switch value {
	case registryv1.Lifecycle_LIFECYCLE_PRODUCTION:
		return "production"
	case registryv1.Lifecycle_LIFECYCLE_FIXTURE:
		return "fixture"
	case registryv1.Lifecycle_LIFECYCLE_EXPERIMENTAL:
		return "experimental"
	default:
		return "unspecified"
	}
}

func providerRecoveryState(stats *providerYieldStats, demoted bool, now time.Time) (string, bool) {
	if !demoted || stats == nil {
		return "healthy", false
	}
	if stats.probation {
		if !stats.decayDeadline.IsZero() && !now.Before(stats.decayDeadline) {
			return "stuck", true
		}
		return "probing", false
	}
	if !stats.decayDeadline.IsZero() && !now.Before(stats.decayDeadline) {
		return "probe_due", false
	}
	return "demoted", false
}

type providerIndexSnapshot struct {
	age           string
	documents     int64
	timestamp     time.Time
	generation    string
	sourceFiles   int64
	semanticCards int64
	graphFacts    int64
	state         string
	degraded      []string
	drifted       bool
}

// A fleet read can reuse only a successful index measurement. Eligibility,
// registration, reachability, age and circuit state are live decisions.
// A selected-provider read passes an empty fleetCaller and always probes.
type indexObservation struct {
	binding  indexBinding
	at       time.Time
	snapshot providerIndexSnapshot
}

type indexBinding struct {
	caller, base, field string
	endpoint            [32]byte
}

func (r *Router) probeIndexStatus(ctx context.Context, p *registryv1.ProviderDescriptor, base, fleetCaller string) providerIndexSnapshot {
	result := providerIndexSnapshot{}
	hj := p.GetStatusEndpoint().GetHttpJson()
	if hj == nil {
		result.age = "not_applicable: provider has no status_endpoint"
		return result
	}
	if r.deps.Doer == nil {
		result.age = "unreported: status probe transport unavailable"
		return result
	}
	if hj.GetScenarioId() != p.GetEndpoint().GetHttpJson().GetScenarioId() {
		resolved, err := r.deps.Resolver.ResolveScenarioURL(ctx, hj.GetScenarioId())
		if err != nil {
			return providerIndexSnapshot{age: fmt.Sprintf("unreported: status endpoint unreachable: %s", oneLine(err.Error()))}
		}
		base = resolved
	}
	fresh := fleetCaller == ""
	if fresh {
		fleetCaller = callerPartition(ctx)
	}
	raw, err := (proto.MarshalOptions{Deterministic: true}).Marshal(hj)
	if err != nil {
		return providerIndexSnapshot{age: "unreported: invalid status endpoint"}
	}
	id := p.GetProviderId()
	binding := indexBinding{caller: fleetCaller, base: base, field: p.GetIndexTimestampField(), endpoint: sha256.Sum256(raw)}
	now := r.deps.Now()
	r.statusMu.Lock()
	previous, ok := r.indexObservations[id]
	r.statusMu.Unlock()
	if elapsed := now.Sub(previous.at); !fresh && ok && previous.binding == binding && elapsed >= 0 && elapsed < indexObservationTTL {
		return previous.snapshot
	}
	result = r.readIndexStatus(ctx, p, base)
	if ctx.Err() != nil {
		return result
	}
	r.statusMu.Lock()
	defer r.statusMu.Unlock()
	if !r.indexObservations[id].at.After(now) {
		if result.timestamp.IsZero() {
			delete(r.indexObservations, id)
		} else {
			r.indexObservations[id] = indexObservation{binding: binding, at: now, snapshot: result}
		}
	}
	return result
}

func (r *Router) readIndexStatus(ctx context.Context, p *registryv1.ProviderDescriptor, base string) providerIndexSnapshot {
	var result providerIndexSnapshot
	hj := p.GetStatusEndpoint().GetHttpJson()
	body := strings.TrimSpace(hj.GetBodyTemplate())
	if body == "" {
		body = "{}"
	}
	providerID := p.GetProviderId()
	timeout := r.statusProbeTimeout(providerID)
	probeID := fmt.Sprintf("sh2-status-%016x", statusProbeSequence.Add(1))
	started := time.Now()
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	effectiveTimeout := timeout
	if callerDeadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(callerDeadline); remaining < effectiveTimeout {
			effectiveTimeout = max(remaining, 0)
		}
	}
	terminalClass := "missing_timestamp"
	usableTimestamp := false
	defer func() {
		elapsed := time.Since(started)
		r.observeStatusProbe(providerID, elapsed)
		r.deps.Logger.Printf("search_hub_status_probe provider_id=%q probe_id=%q effective_timeout_ms=%d elapsed_ms=%d terminal_class=%q usable_timestamp=%t",
			providerID, probeID, effectiveTimeout.Milliseconds(), elapsed.Milliseconds(), terminalClass, usableTimestamp)
	}()
	url := strings.TrimRight(base, "/") + hj.GetPath()
	req, err := http.NewRequestWithContext(probeCtx, providers.HTTPMethod(hj.GetMethod()), url, bytes.NewReader([]byte(body)))
	if err != nil {
		terminalClass = "request_invalid"
		result.age = fmt.Sprintf("unreported: status request invalid: %s", oneLine(err.Error()))
		return result
	}
	providers.ApplyHeaders(req, hj.GetHeaders())
	resp, err := r.deps.Doer.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
			terminalClass = "deadline"
		} else {
			terminalClass = "transport"
		}
		result.age = fmt.Sprintf("unreported: status probe failed: %s", oneLine(err.Error()))
		return result
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		terminalClass = "http"
		result.age = fmt.Sprintf("unreported: status probe returned HTTP %d", resp.StatusCode)
		return result
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
			terminalClass = "deadline"
		} else {
			terminalClass = "transport"
		}
		result.age = fmt.Sprintf("unreported: status response unreadable: %s", oneLine(err.Error()))
		return result
	}
	status := providers.DecodeIndexStatus(raw, p.GetIndexTimestampField())
	if status.Fields == nil {
		terminalClass = "decode"
	}
	readProviderIndexFields(status.Fields, &result)
	if result.documents == 0 {
		result.documents = status.PointCount
	}
	if status.Timestamp.IsZero() {
		result.age = "unreported: status response has no usable declared index timestamp"
	} else if status.Timestamp.After(r.deps.Now()) {
		terminalClass = "invalid_timestamp"
		result.age = "unreported: provider index timestamp is in the future"
	} else {
		terminalClass = "success"
		usableTimestamp = true
		result.timestamp = status.Timestamp
	}
	return result
}

func readProviderIndexFields(payload map[string]any, result *providerIndexSnapshot) {
	result.generation = firstStatusString(payload, "activeGeneration", "active_generation")
	result.state = firstStatusString(payload, "state", "indexState", "index_state")
	result.documents = firstStatusInt(payload, "searchDocuments", "search_documents", "indexedCount", "indexed_count")
	if coverage, ok := firstStatusMap(payload, "coverage"); ok {
		if result.documents == 0 {
			result.documents = firstStatusInt(coverage, "catalogDocuments", "catalog_documents", "lexicalDocuments", "lexical_documents")
		}
	}
	result.sourceFiles = firstStatusInt(payload, "sourceFiles", "source_files")
	result.semanticCards = firstStatusInt(payload, "semanticCards", "semantic_cards")
	result.graphFacts = firstStatusInt(payload, "graphFacts", "graph_facts")
	for _, key := range []string{"degradedStages", "degraded_stages"} {
		if values, ok := payload[key].([]any); ok {
			for _, value := range values {
				if stage, ok := value.(string); ok && strings.TrimSpace(stage) != "" {
					result.degraded = append(result.degraded, stage)
					if strings.Contains(strings.ToLower(stage), "drift") {
						result.drifted = true
					}
				}
			}
		}
	}
	for _, key := range []string{"degradedDependencies", "degraded_dependencies"} {
		appendStatusStrings(payload[key], result)
	}
	for _, key := range []string{"degradations"} {
		if values, ok := payload[key].([]any); ok {
			for _, value := range values {
				entry, ok := value.(map[string]any)
				if !ok {
					continue
				}
				reason := firstStatusString(entry, "reason")
				detail := firstStatusString(entry, "detail")
				stage := strings.TrimSpace(strings.Join(nonEmpty([]string{reason, detail}), ": "))
				if stage != "" {
					result.degraded = append(result.degraded, stage)
				}
			}
		}
	}
	state := strings.ToLower(result.state)
	if strings.Contains(state, "mismatch") || strings.Contains(state, "drift") {
		result.drifted = true
	}
	if value, ok := payload["drifted"].(bool); ok {
		result.drifted = value
	}
}

func firstStatusMap(payload map[string]any, keys ...string) (map[string]any, bool) {
	for _, key := range keys {
		if value, ok := payload[key].(map[string]any); ok {
			return value, true
		}
	}
	return nil, false
}

func appendStatusStrings(value any, result *providerIndexSnapshot) {
	values, ok := value.([]any)
	if !ok {
		return
	}
	for _, value := range values {
		if stage, ok := value.(string); ok && strings.TrimSpace(stage) != "" {
			result.degraded = append(result.degraded, stage)
		}
	}
}

func firstStatusString(payload map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := payload[key].(string); ok {
			return value
		}
	}
	return ""
}

func firstStatusInt(payload map[string]any, keys ...string) int64 {
	for _, key := range keys {
		if value, ok := payload[key].(float64); ok {
			return int64(value)
		}
		if value, ok := payload[key].(string); ok {
			if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
				return parsed
			}
		}
	}
	return 0
}

func (r *Router) statusProbeTimeout(providerID string) time.Duration {
	r.statusMu.Lock()
	latency := r.probeLatencies[providerID]
	r.statusMu.Unlock()
	if latency <= 0 {
		return statusProbeDefault
	}
	timeout := time.Duration(statusProbeLatencyScale) * latency
	if timeout < statusProbeFloor {
		return statusProbeFloor
	}
	if timeout > statusProbeCeiling {
		return statusProbeCeiling
	}
	return timeout
}

func (r *Router) observeStatusProbe(providerID string, latency time.Duration) {
	if latency <= 0 {
		return
	}
	r.statusMu.Lock()
	defer r.statusMu.Unlock()
	if previous := r.probeLatencies[providerID]; previous > 0 {
		r.probeLatencies[providerID] = (previous + latency) / 2
	} else {
		r.probeLatencies[providerID] = latency
	}
}
