package metrics

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"math"
	"slices"

	"github.com/vrooli/api-core/database"
	"search-hub/internal/telemetry"
)

// Keep totals, routing modes and provider rows on the same SQLite snapshot.
// The registry is reconciled separately by the handler after this read ends.
type insightReader struct{ db database.SQLExecutor }

func (s *sqliteStore) insights(ctx context.Context, filter telemetryFilter) (*Insights, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin insights snapshot: %w", err)
	}
	defer tx.Rollback()
	reader := insightReader{db: tx}
	out, err := reader.queryUsage(ctx, filter)
	if err != nil {
		return nil, err
	}
	out.ProviderUsage, err = reader.providerUsage(ctx, filter)
	if err != nil {
		return nil, err
	}
	out.SubstrateDegradationReasons, out.SubstrateDegradedLegs, err = reader.substrateDegradation(ctx, filter)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Numeric order is part of the report. Lexical sorting would put
// 13-24 ahead of 2-6.
var fanoutRanges = []struct {
	limit int
	label string
}{
	{0, "0"}, {1, "1"}, {6, "2-6"}, {12, "7-12"}, {24, "13-24"}, {math.MaxInt, "25+"},
}

func fanoutBucket(n int) string {
	if n >= 0 {
		for _, r := range fanoutRanges {
			if n <= r.limit {
				return r.label
			}
		}
	}
	return "unknown"
}

func fanoutOrder(label string) int {
	for i, r := range fanoutRanges {
		if r.label == label {
			return i
		}
	}
	return len(fanoutRanges)
}

type routingGroup struct {
	mode, fanout string
}

type routingSamples struct {
	latency, classifier, resolver, fanout, rerank []int64
	degraded, zero                                int64
}

func (r *insightReader) queryUsage(ctx context.Context, filter telemetryFilter) (*Insights, error) {
	out := &Insights{WindowFrom: filter.windowFrom, WindowTo: filter.windowTo, MinimumSampleCount: MinimumStableSamples}
	// The timestamp index supplies the recent window, including stable ID
	// ordering on ties. Read only bounded labels and numeric observations.
	rows, err := r.db.QueryContext(ctx, `SELECT routing_mode,selected_provider_count,
 degraded,zero_result,reranked,auto_routed_external,escalated,
 CASE WHEN resolver_cache_scope_version=2 THEN resolver_cache_hits ELSE 0 END,
 CASE WHEN resolver_cache_scope_version=2 THEN resolver_cache_misses ELSE 0 END,
 latency_ms,classifier_latency_ms,resolver_latency_ms,fanout_latency_ms,rerank_latency_ms
 FROM query_telemetry t`+filter.where+" ORDER BY "+queryTime+" DESC,t.id DESC", filter.args...)
	if err != nil {
		return nil, fmt.Errorf("query telemetry window: %w", err)
	}
	defer rows.Close()
	groups := map[routingGroup]*routingSamples{}
	var mode string
	var selected int
	var degraded, zero, reranked, external, escalated, hits, misses, latency, classifier, resolver, fanout, rerank int64
	var all []int64
	for rows.Next() {
		if err := rows.Scan(&mode, &selected, &degraded, &zero, &reranked, &external, &escalated, &hits, &misses, &latency, &classifier, &resolver, &fanout, &rerank); err != nil {
			return nil, fmt.Errorf("scan telemetry window: %w", err)
		}
		out.DegradedQueries += degraded
		out.ZeroResultQueries += zero
		out.RerankedQueries += reranked
		out.AutoRoutedExternalQueries += external
		out.EscalatedQueries += escalated
		out.ResolverCacheHits += hits
		out.ResolverCacheMisses += misses
		all = append(all, latency)
		key := routingGroup{telemetry.RoutingMode(mode), fanoutBucket(selected)}
		group := groups[key]
		if group == nil {
			group = &routingSamples{}
			groups[key] = group
		}
		group.degraded += degraded
		group.zero += zero
		group.latency = append(group.latency, latency)
		group.classifier = append(group.classifier, classifier)
		group.resolver = append(group.resolver, resolver)
		group.fanout = append(group.fanout, fanout)
		group.rerank = append(group.rerank, rerank)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate telemetry window: %w", err)
	}
	if lookups := out.ResolverCacheHits + out.ResolverCacheMisses; lookups > 0 {
		out.ResolverCacheHitRate = float64(out.ResolverCacheHits) / float64(lookups)
	}
	out.TotalQueries = int64(len(all))
	out.SampleCount = out.TotalQueries
	out.SampleSufficient = out.SampleCount >= MinimumStableSamples
	out.RecentSampleCount = min(out.SampleCount, RecentLatencySampleLimit)
	// Compute the recent subset first, before sorting the entire window.
	out.RecentLatencyP50Ms, out.RecentLatencyP95Ms = latencyPercentiles(all[:out.RecentSampleCount])
	out.LatencyP50Ms, out.LatencyP95Ms = latencyPercentiles(all)
	for key, g := range groups {
		bucket := RoutingBucket{RoutingMode: key.mode, FanoutBucket: key.fanout, Queries: int64(len(g.latency)), DegradedQueries: g.degraded, ZeroResultQueries: g.zero}
		bucket.LatencyP50Ms, bucket.LatencyP95Ms = latencyPercentiles(g.latency)
		_, bucket.ClassifierP95Ms = latencyPercentiles(g.classifier)
		_, bucket.ResolverP95Ms = latencyPercentiles(g.resolver)
		_, bucket.FanoutP95Ms = latencyPercentiles(g.fanout)
		_, bucket.RerankP95Ms = latencyPercentiles(g.rerank)
		out.RoutingBuckets = append(out.RoutingBuckets, bucket)
	}
	slices.SortFunc(out.RoutingBuckets, func(a, b RoutingBucket) int {
		if c := cmp.Compare(a.RoutingMode, b.RoutingMode); c != 0 {
			return c
		}
		return cmp.Compare(fanoutOrder(a.FanoutBucket), fanoutOrder(b.FanoutBucket))
	})
	return out, nil
}

// latencyPercentiles sorts disposable samples in place. For nearest rank,
// ceil(.95*n) equals n-floor(n/20), including exact multiples of 20.
func latencyPercentiles(values []int64) (int64, int64) {
	n := len(values)
	if int64(n) < MinimumStableSamples {
		return 0, 0
	}
	slices.Sort(values)
	return values[(n-1)/2], values[n-n/20-1]
}
