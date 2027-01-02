// Package metrics is the search-hub metrics (telemetry) domain — the validation
// backbone (Phase 7). The router records one telemetry Sample per federated
// query; Insights aggregates that telemetry into the federation-health signals
// the plan's §6 #7 gate and PRD OT-P2 targets measure.
//
// Layering mirrors the registry domain:
//
//	routing.Router → TelemetryRecorder (records a Sample, best-effort)
//	MetricsService handler → Store.Insights (aggregates), reconciled against the
//	                         registry's ACTIVE leaves for under-utilization
//
// The store persists NO corpus content and NO vectors — only per-query
// telemetry with the query text HASHED. This is the thin-router invariant made
// concrete for the one new table Phase 7 adds.
package metrics

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"search-hub/internal/telemetry"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

// CorpusValidationStats is the fleet rollup of the newest scheduled corpus
// validation for each suite. The buckets are exhaustive for reviewed
// positives; candidates are intentionally outside the quality denominator.
type CorpusValidationStats struct {
	Live              int64
	Hard              int64
	Stale             int64
	ProviderErrors    int64
	Inconclusive      int64
	OldestStaleAgeSec int64
}

func (s *sqliteStore) ZeroYieldRoutableIDCount(ctx context.Context, minimumRoutes int64) (int64, error) {
	var count int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM provider_demotion_state WHERE routed >= ? AND hits = 0`, minimumRoutes).Scan(&count)
	return count, err
}

// Sample is one federated query's telemetry, recorded by the router after the
// response is built. QueryHash is the hashed query text (never the raw text).
// ProviderResults maps each provider_id the query fanned out to → that leaf's
// telemetry. ResultCount is the total across providers.
type Sample struct {
	QueryHash       string
	RoutedTypes     []string
	ProviderResults map[string]ProviderResult
	ResultCount     int
	Degraded        bool
	Reranked        bool
	// AutoRoutedExternal / Escalated record the OT-P2-002 auto-external decisions
	// so the Insights surface can report the auto-routed-external and escalation
	// rates for validation.
	AutoRoutedExternal      bool
	Escalated               bool
	LatencyMs               int64
	RoutingMode             string
	EligibleProviderCount   int
	SelectedProviderCount   int
	SelectedLeafCount       int
	WidenedLeafCount        int
	FanoutWidthBoundReached bool
	WithheldExternalCount   int
	QueuedProviderCount     int
	ClassifierLatencyMs     int64
	ResolverLatencyMs       int64
	ResolverCacheHits       int64
	ResolverCacheMisses     int64
	FanoutLatencyMs         int64
	RerankLatencyMs         int64
	RerankCandidateCount    int
	RerankerLeg             string
	ResponseDegradeReason   string
}

// ProviderResult is one provider leg's persisted telemetry.
type ProviderResult struct {
	HitCount      int
	LatencyMs     int64
	Degraded      bool
	DegradeReason string
}

// ProviderDegradationReason is one provider's reason-count bucket over the
// Insights window.
type ProviderDegradationReason struct {
	Reason string
	Count  int64
}

// ProviderUsage is one provider's routed/hit/health totals over the Insights window.
type ProviderUsage struct {
	ProviderID         string
	TimesRouted        int64
	TotalHits          int64
	LatencyP50Ms       int64
	LatencyP95Ms       int64
	ActiveRerankerLeg  string
	DegradedCount      int64
	DegradationRate    float64
	DegradationReasons []ProviderDegradationReason
}

// Insights is the aggregated telemetry the metrics handler reconciles against
// the registry. Latency percentiles are over the window; ProviderUsage is keyed
// by provider_id (only leaves that were routed-to appear here — the handler
// adds never-routed ACTIVE leaves as under-utilized).
type Insights struct {
	TotalQueries      int64
	ZeroResultQueries int64
	DegradedQueries   int64
	RerankedQueries   int64
	// AutoRoutedExternalQueries / EscalatedQueries are the OT-P2-002 validation
	// counts: how many queries in the window folded an external provider in via
	// the web-shaped path, and how many escalated to external on an empty project
	// corpus. Both stay 0 while the opt-in flag is off.
	AutoRoutedExternalQueries   int64
	EscalatedQueries            int64
	LatencyP50Ms                int64
	LatencyP95Ms                int64
	WindowFrom                  time.Time
	WindowTo                    time.Time
	SampleCount                 int64
	MinimumSampleCount          int64
	SampleSufficient            bool
	RecentSampleCount           int64
	RecentLatencyP50Ms          int64
	RecentLatencyP95Ms          int64
	ProviderUsage               []ProviderUsage
	ResolverCacheHits           int64
	ResolverCacheMisses         int64
	ResolverCacheHitRate        float64
	RoutingBuckets              []RoutingBucket
	SubstrateDegradationReasons []ProviderDegradationReason
	SubstrateDegradedLegs       int64
}

// RoutingBucket is the fleet-scale read model. Its bucket is derived from the
// selected fan-out, so automatic routing and explicit-all can be compared at
// the same fleet size without retaining raw query text.
type RoutingBucket struct {
	ZeroResultQueries int64
	RoutingMode       string
	FanoutBucket      string
	Queries           int64
	DegradedQueries   int64
	LatencyP50Ms      int64
	LatencyP95Ms      int64
	ClassifierP95Ms   int64
	ResolverP95Ms     int64
	FanoutP95Ms       int64
	RerankP95Ms       int64
}

// Store is the telemetry persistence seam. Production wires the SQLite-backed
// implementation; handler/router tests wire a fake.
type Store interface {
	// Record persists one query's telemetry. Best-effort by contract — callers
	// (the router's hot path) log and ignore the error rather than failing the
	// query.
	Record(ctx context.Context, s Sample) error

	// Insights aggregates telemetry over the last windowDays (0 = all-time).
	Insights(ctx context.Context, windowDays int) (*Insights, error)

	// InsightsRange aggregates telemetry in the exact [from, to) range used by
	// declared measures after resolving a canonical time_window param.
	InsightsRange(ctx context.Context, from, to time.Time) (*Insights, error)
}

type sqliteStore struct {
	db    database.SQLTxExecutor
	clock schedule.Clock
}

// NewSQLiteStore constructs the production Store. db is the connection pool
// opened in main.go; clk supplies created_at timestamps so tests advance time
// deterministically.
func NewSQLiteStore(db database.SQLTxExecutor, clk schedule.Clock) Store {
	return &sqliteStore{db: db, clock: clk}
}

// StuckProviderCount reports demoted providers whose persisted probation slot
// is still held after its recovery deadline. It is intentionally a current
// state measure; the requested time is the observation boundary.
func (s *sqliteStore) StuckProviderCount(ctx context.Context, at time.Time) (int64, error) {
	var count int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM provider_demotion_state WHERE demoted = 1 AND probation = 1 AND decay_deadline <> '' AND decay_deadline <= ?`, at.UTC().Format(time.RFC3339Nano)).Scan(&count)
	return count, err
}

// IncubatingProviderStats returns the current experimental population and the
// age, in seconds, of its oldest declaration. Lifecycle is read from the
// persisted provider descriptor so this remains scenario-agnostic.
func (s *sqliteStore) IncubatingProviderStats(ctx context.Context, at time.Time) (int64, int64, error) {
	var count int64
	var oldest sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), MIN(json_extract(descriptor, '$.declared_at')) FROM providers WHERE json_extract(descriptor, '$.lifecycle') = 'LIFECYCLE_EXPERIMENTAL'`).Scan(&count, &oldest); err != nil {
		return 0, 0, err
	}
	if !oldest.Valid || oldest.String == "" {
		return count, 0, nil
	}
	declared, err := time.Parse(time.RFC3339Nano, oldest.String)
	if err != nil {
		return count, 0, err
	}
	age := int64(at.UTC().Sub(declared.UTC()).Seconds())
	if age < 0 {
		age = 0
	}
	return count, age, nil
}

// CorpusValidationStats returns the newest validation rollup per suite. JSON
// extraction keeps the telemetry package independent of the eval domain's
// storage types while preserving the durable result contract.
func (s *sqliteStore) CorpusValidationStats(ctx context.Context, at time.Time) (CorpusValidationStats, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT v.created_at,
	       COALESCE(CAST(json_extract(v.result, '$.rollup.live') AS INTEGER), 0),
	       COALESCE(CAST(json_extract(v.result, '$.rollup.hard') AS INTEGER), 0),
	       COALESCE(CAST(json_extract(v.result, '$.rollup.stale') AS INTEGER), 0),
	       COALESCE(CAST(json_extract(v.result, '$.rollup.provider_errors') AS INTEGER), 0),
	       COALESCE(CAST(json_extract(v.result, '$.rollup.inconclusive') AS INTEGER), 0)
FROM eval_corpus_validations v
WHERE v.id = (
  SELECT latest.id FROM eval_corpus_validations latest
  WHERE latest.suite_id = v.suite_id
  ORDER BY latest.created_at DESC, latest.id DESC LIMIT 1
)`)
	if err != nil {
		return CorpusValidationStats{}, fmt.Errorf("query corpus validation stats: %w", err)
	}
	defer rows.Close()
	var stats CorpusValidationStats
	for rows.Next() {
		var createdAt string
		var live, hard, stale, providerErrors, inconclusive int64
		if err := rows.Scan(&createdAt, &live, &hard, &stale, &providerErrors, &inconclusive); err != nil {
			return CorpusValidationStats{}, fmt.Errorf("scan corpus validation stats: %w", err)
		}
		stats.Live += live
		stats.Hard += hard
		stats.Stale += stale
		stats.ProviderErrors += providerErrors
		stats.Inconclusive += inconclusive
		if stale > 0 {
			when, parseErr := time.Parse(time.RFC3339Nano, createdAt)
			if parseErr != nil {
				return CorpusValidationStats{}, fmt.Errorf("parse corpus validation age: %w", parseErr)
			}
			age := int64(at.UTC().Sub(when.UTC()).Seconds())
			if age > stats.OldestStaleAgeSec {
				stats.OldestStaleAgeSec = age
			}
		}
	}
	if err := rows.Err(); err != nil {
		return CorpusValidationStats{}, fmt.Errorf("iterate corpus validation stats: %w", err)
	}
	return stats, nil
}

// Compile-time guarantee.
var _ Store = (*sqliteStore)(nil)

const telemetryTimeFormat = time.RFC3339Nano

// MinimumStableSamples is the minimum evidence set for reporting latency
// percentiles as stable measurements.
const MinimumStableSamples int64 = 10

const RecentLatencySampleLimit int64 = 10

// Migrate applies guarded SQLite migrations that must run before EnsureSchemas'
// drift check compares declared columns against an existing table.
func Migrate(ctx context.Context, db database.SQLExecutor) error {
	for _, col := range []struct {
		name string
		ddl  string
	}{
		{name: "routing_mode", ddl: "ALTER TABLE query_telemetry ADD COLUMN routing_mode TEXT NOT NULL DEFAULT ''"},
		{name: "eligible_provider_count", ddl: "ALTER TABLE query_telemetry ADD COLUMN eligible_provider_count INTEGER NOT NULL DEFAULT 0"},
		{name: "selected_provider_count", ddl: "ALTER TABLE query_telemetry ADD COLUMN selected_provider_count INTEGER NOT NULL DEFAULT 0"},
		{name: "selected_leaf_count", ddl: "ALTER TABLE query_telemetry ADD COLUMN selected_leaf_count INTEGER NOT NULL DEFAULT 0"},
		{name: "widened_leaf_count", ddl: "ALTER TABLE query_telemetry ADD COLUMN widened_leaf_count INTEGER NOT NULL DEFAULT 0"},
		{name: "fanout_width_bound_reached", ddl: "ALTER TABLE query_telemetry ADD COLUMN fanout_width_bound_reached INTEGER NOT NULL DEFAULT 0"},
		{name: "withheld_external_count", ddl: "ALTER TABLE query_telemetry ADD COLUMN withheld_external_count INTEGER NOT NULL DEFAULT 0"},
		{name: "queued_provider_count", ddl: "ALTER TABLE query_telemetry ADD COLUMN queued_provider_count INTEGER NOT NULL DEFAULT 0"},
		{name: "classifier_latency_ms", ddl: "ALTER TABLE query_telemetry ADD COLUMN classifier_latency_ms INTEGER NOT NULL DEFAULT 0"},
		{name: "resolver_latency_ms", ddl: "ALTER TABLE query_telemetry ADD COLUMN resolver_latency_ms INTEGER NOT NULL DEFAULT 0"},
		{name: "resolver_cache_hits", ddl: "ALTER TABLE query_telemetry ADD COLUMN resolver_cache_hits INTEGER NOT NULL DEFAULT 0"},
		{name: "resolver_cache_misses", ddl: "ALTER TABLE query_telemetry ADD COLUMN resolver_cache_misses INTEGER NOT NULL DEFAULT 0"},
		{name: "resolver_cache_scope_version", ddl: "ALTER TABLE query_telemetry ADD COLUMN resolver_cache_scope_version INTEGER NOT NULL DEFAULT 0"},
		{name: "fanout_latency_ms", ddl: "ALTER TABLE query_telemetry ADD COLUMN fanout_latency_ms INTEGER NOT NULL DEFAULT 0"},
		{name: "rerank_latency_ms", ddl: "ALTER TABLE query_telemetry ADD COLUMN rerank_latency_ms INTEGER NOT NULL DEFAULT 0"},
		{name: "rerank_candidate_count", ddl: "ALTER TABLE query_telemetry ADD COLUMN rerank_candidate_count INTEGER NOT NULL DEFAULT 0"},
		{name: "response_degrade_reason", ddl: "ALTER TABLE query_telemetry ADD COLUMN response_degrade_reason TEXT NOT NULL DEFAULT ''"},
		{name: "latency_ms", ddl: "ALTER TABLE query_telemetry_provider ADD COLUMN latency_ms INTEGER NOT NULL DEFAULT 0"},
		{name: "degraded", ddl: "ALTER TABLE query_telemetry_provider ADD COLUMN degraded INTEGER NOT NULL DEFAULT 0"},
		{name: "degrade_reason", ddl: "ALTER TABLE query_telemetry_provider ADD COLUMN degrade_reason TEXT NOT NULL DEFAULT ''"},
		{name: "reranker_leg", ddl: "ALTER TABLE query_telemetry_provider ADD COLUMN reranker_leg TEXT NOT NULL DEFAULT ''"},
	} {
		table := "query_telemetry_provider"
		if strings.Contains(col.ddl, "ALTER TABLE query_telemetry ADD") {
			table = "query_telemetry"
		}
		exists, err := columnExists(ctx, db, table, col.name)
		if err != nil {
			return fmt.Errorf("inspect %s.%s: %w", table, col.name, err)
		}
		if exists {
			continue
		}
		if _, err := db.ExecContext(ctx, col.ddl); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "no such table") {
				continue
			}
			if strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
				continue
			}
			return fmt.Errorf("migrate %s.%s: %w", table, col.name, err)
		}
	}
	return nil
}

func columnExists(ctx context.Context, db database.SQLExecutor, table, column string) (bool, error) {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid        int
			name       string
			typ        string
			notNull    int
			defaultVal sql.NullString
			pk         int
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultVal, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return false, nil
}

func (s *sqliteStore) Record(ctx context.Context, sample Sample) error {
	now := s.clock.Now().UTC().Format(telemetryTimeFormat)
	zero := 0
	if sample.ResultCount == 0 {
		zero = 1
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin telemetry observation: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
INSERT INTO query_telemetry (query_hash, routed_types, result_count, zero_result, degraded, reranked, auto_routed_external, escalated, latency_ms, routing_mode, eligible_provider_count, selected_provider_count, selected_leaf_count, widened_leaf_count, fanout_width_bound_reached, withheld_external_count, queued_provider_count, classifier_latency_ms, resolver_latency_ms, resolver_cache_hits, resolver_cache_misses, resolver_cache_scope_version, fanout_latency_ms, rerank_latency_ms, rerank_candidate_count, response_degrade_reason, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 2, ?, ?, ?, ?, ?)`,
		sample.QueryHash, strings.Join(sample.RoutedTypes, ","), sample.ResultCount, zero,
		boolToInt(sample.Degraded), boolToInt(sample.Reranked),
		boolToInt(sample.AutoRoutedExternal), boolToInt(sample.Escalated), sample.LatencyMs,
		telemetry.RoutingMode(sample.RoutingMode), sample.EligibleProviderCount, sample.SelectedProviderCount,
		sample.SelectedLeafCount, sample.WidenedLeafCount, boolToInt(sample.FanoutWidthBoundReached),
		sample.WithheldExternalCount, sample.QueuedProviderCount, sample.ClassifierLatencyMs,
		sample.ResolverLatencyMs, sample.ResolverCacheHits, sample.ResolverCacheMisses,
		sample.FanoutLatencyMs, sample.RerankLatencyMs,
		sample.RerankCandidateCount, sample.ResponseDegradeReason, now)
	if err != nil {
		return fmt.Errorf("insert query_telemetry: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("query_telemetry last insert id: %w", err)
	}

	for pid, provider := range sample.ProviderResults {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO query_telemetry_provider (query_id, provider_id, hit_count, latency_ms, degraded, degrade_reason, reranker_leg)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, pid, provider.HitCount, provider.LatencyMs, boolToInt(provider.Degraded), provider.DegradeReason, sample.RerankerLeg); err != nil {
			return fmt.Errorf("insert query_telemetry_provider %q: %w", pid, err)
		}
	}
	return tx.Commit()
}

func (s *sqliteStore) Insights(ctx context.Context, windowDays int) (*Insights, error) {
	filter := s.daysFilter(windowDays)
	return s.insights(ctx, filter)
}

func (s *sqliteStore) InsightsRange(ctx context.Context, from, to time.Time) (*Insights, error) {
	return s.insights(ctx, s.rangeFilter(from, to))
}

// All telemetry writers use UTC RFC3339Nano. Strip the final Z on both
// sides of comparisons to match idx_query_telemetry_time.
const queryTime = "rtrim(t.created_at,'Z')"

type telemetryFilter struct {
	where                string
	args                 []any
	windowFrom, windowTo time.Time
}

func telemetryBound(at time.Time) string {
	return strings.TrimSuffix(at.UTC().Format(telemetryTimeFormat), "Z")
}

func (s *sqliteStore) daysFilter(windowDays int) telemetryFilter {
	now := s.clock.Now().UTC()
	if windowDays <= 0 {
		return telemetryFilter{windowTo: now}
	}
	from := now.AddDate(0, 0, -windowDays)
	return telemetryFilter{where: " WHERE " + queryTime + " >= ?", args: []any{telemetryBound(from)}, windowFrom: from, windowTo: now}
}

func (s *sqliteStore) rangeFilter(from, to time.Time) telemetryFilter {
	return telemetryFilter{where: " WHERE " + queryTime + " >= ? AND " + queryTime + " < ?", args: []any{telemetryBound(from), telemetryBound(to)}, windowFrom: from.UTC(), windowTo: to.UTC()}
}

const providerRows = " FROM query_telemetry_provider p JOIN query_telemetry t ON t.id=p.query_id"

// Keep local admission and caller interruptions out of owner outage counts.
// Match each query reason once even when selection and ranking both emit it.
const querySubstrateValues = `('reranker_down'), ('reranker_budget_exhausted'), ('reranker_circuit_open'),
 ('reranker_capacity_exhausted'), ('routing_index_capacity_exhausted'), ('routing_index_budget_exhausted')`

const sharedSubstrateReasonSQL = `p.degrade_reason IN (VALUES ` + querySubstrateValues + `,
 ('provider_queue_deadline_exhausted'), ('query_cancelled'), ('query_deadline_exhausted'), ('federation_budget_exhausted'))`

func (s *insightReader) substrateDegradation(ctx context.Context, filter telemetryFilter) ([]ProviderDegradationReason, int64, error) {
	q := `
WITH reasons(reason) AS (VALUES ` + querySubstrateValues + `)
SELECT reason, SUM(count) AS count
FROM (
 SELECT p.degrade_reason AS reason, COUNT(*) AS count` + providerRows + `
 AND p.degraded = 1 AND ` + sharedSubstrateReasonSQL + filter.where + `
 GROUP BY p.degrade_reason
 UNION ALL
 SELECT reasons.reason, COUNT(*)
 FROM (SELECT response_degrade_reason FROM query_telemetry t` + filter.where + `) t CROSS JOIN reasons
 WHERE instr(',' || t.response_degrade_reason || ',', ',' || reasons.reason || ',') > 0
 GROUP BY reasons.reason
) substrate_events
GROUP BY reason
HAVING SUM(count) > 0
ORDER BY count DESC, reason ASC`
	args := append(filter.args, filter.args...)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("aggregate substrate degradation: %w", err)
	}
	defer rows.Close()
	reasons := make([]ProviderDegradationReason, 0)
	var total int64
	for rows.Next() {
		var reason ProviderDegradationReason
		if err := rows.Scan(&reason.Reason, &reason.Count); err != nil {
			return nil, 0, fmt.Errorf("scan substrate degradation: %w", err)
		}
		total += reason.Count
		reasons = append(reasons, reason)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate substrate degradation: %w", err)
	}
	return reasons, total, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func rate(numerator, denominator int64) float64 {
	if denominator == 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}
