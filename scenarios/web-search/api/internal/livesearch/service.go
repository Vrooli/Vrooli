package livesearch

import (
	"context"
	"log"
	"strings"
)

// DefaultLimit is the result count used when a request omits a positive limit.
const DefaultLimit = 10

// degradedBudgetReason is the degraded_reason surfaced when the governor
// declines a live call.
const degradedBudgetReason = "live search budget exhausted; try again shortly"

// Service orchestrates the L0/L1 live-search read path over its injected seams:
//
//	governor.Allow() -> cache.Get() -> client.Search() -> normalize ->
//	cache.Put() -> (optional) synthesizer.Synthesize()
//
// Raw results are always returned (when available); synthesis is additive and
// off unless requested. A synthesis failure never blocks the raw results.
type Service struct {
	client      Provider
	cache       *Cache
	governor    *Governor
	synthesizer Synthesizer
	logger      *log.Logger
	metrics     *Metrics
}

// Deps wires the service's seams. Client is a required Provider; Cache, Governor, and
// Synthesizer are optional (a nil Cache/Governor disables that shield, a nil
// Synthesizer makes synthesis a no-op).
type Deps struct {
	Client      Provider
	Cache       *Cache
	Governor    *Governor
	Synthesizer Synthesizer
	Logger      *log.Logger
	Metrics     *Metrics
}

// NewService constructs the live-search service.
func NewService(d Deps) *Service {
	logger := d.Logger
	if logger == nil {
		logger = log.Default()
	}
	return &Service{
		client:      d.Client,
		cache:       d.Cache,
		governor:    d.Governor,
		synthesizer: d.Synthesizer,
		logger:      logger,
		metrics:     d.Metrics,
	}
}

// SearchInput is the service-level request.
type SearchInput struct {
	Query      string
	Limit      int
	Synthesize bool
	Fresh      bool
}

// SearchBound spends the same live budget without reading or writing a shared
// cache. The request-specific credential route is never stored on the service.
func (s *Service) SearchBound(ctx context.Context, in SearchInput, provider Provider) (SearchOutcome, error) {
	local := *s
	local.client = provider
	local.cache = nil
	return local.Search(ctx, in)
}

// Search runs the L0 live web search and optional L1 synthesis.
func (s *Service) Search(ctx context.Context, in SearchInput) (SearchOutcome, error) {
	query := strings.TrimSpace(in.Query)
	limit := in.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}

	// Cache hit serves without spending budget or touching upstream providers. The
	// engine-degradation snapshot stored with the entry rides along.
	if s.cache != nil && !in.Fresh {
		if cached, engineIssues, ok := s.cache.Get(query, limit); ok {
			s.metrics.RecordNow(MetricCacheHit)
			out := SearchOutcome{Results: cached, Cached: true, DegradedEngines: engineIssues, Degraded: len(engineIssues) > 0}
			if out.Degraded {
				out.DegradedReason = "some live search sources were unavailable"
			}
			return s.withSynthesis(ctx, query, cached, out, in.Synthesize), nil
		}
		s.metrics.RecordNow(MetricCacheMiss)
	}

	// Budget governor: on exhaustion, degrade gracefully without calling any
	// upstream provider. Synthesis is skipped (no results to ground it).
	providerCalls := 1
	if budgeted, ok := s.client.(ProviderBudget); ok {
		providerCalls = budgeted.ProviderCallsPerSearch()
	}
	if s.governor != nil && !s.governor.AllowN(providerCalls) {
		s.metrics.RecordNow(MetricGovernorRefusal)
		return SearchOutcome{
			Results:        nil,
			Degraded:       true,
			DegradedReason: degradedBudgetReason, BudgetDeclined: true,
		}, nil
	}

	s.metrics.RecordNow(MetricUpstreamCall)
	page, err := s.client.Search(ctx, query, limit)
	if err != nil {
		return SearchOutcome{}, err
	}
	results := normalizeAll(page.Results)
	if s.cache != nil {
		s.cache.Put(query, limit, results, page.UnresponsiveEngines)
	}

	out := SearchOutcome{Results: results, DegradedEngines: page.UnresponsiveEngines}
	if len(page.UnresponsiveEngines) > 0 {
		out.Degraded = true
		out.DegradedReason = "some live search sources were unavailable"
	}
	return s.withSynthesis(ctx, query, results, out, in.Synthesize), nil
}

// withSynthesis attaches the optional L1 synthesis to an outcome. Synthesis is
// additive: a failure is logged and the raw results are returned unchanged.
func (s *Service) withSynthesis(ctx context.Context, query string, results []Result, out SearchOutcome, synthesize bool) SearchOutcome {
	if !synthesize || s.synthesizer == nil || len(results) == 0 {
		return out
	}
	syn, err := s.synthesizer.Synthesize(ctx, query, results)
	if err != nil {
		s.logger.Printf("livesearch: synthesis failed (returning raw results): %v", err)
		return out
	}
	out.Synthesis = syn
	return out
}
