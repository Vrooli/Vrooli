package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

func (r *Repository) SaveMetricCycle(ctx context.Context, cycleID string, observedAt time.Time, observations []repository.MetricObservation) error {
	if cycleID == "" || observedAt.IsZero() {
		return fmt.Errorf("cycle id and observation time are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM metrics WHERE cycle_id = ? LIMIT 1", cycleID).Scan(&exists); err == nil {
		_ = tx.Rollback()
		return fmt.Errorf("metric cycle %q already exists", cycleID)
	} else if err != sql.ErrNoRows {
		_ = tx.Rollback()
		return fmt.Errorf("check metric cycle: %w", err)
	}
	for _, observation := range observations {
		data, err := json.Marshal(observation.Values)
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("marshal metrics: %w", err)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO metrics (cycle_id, collector_name, metric_data, observed_at) VALUES (?, ?, ?, ?)", cycleID, observation.CollectorName, string(data), observedAt.UTC()); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// Hot-path SQL. Every statement here runs on a timer (the CPU threshold source
// calls GetLatestMetrics every 20 s) against a table that reaches gigabytes
// between retention passes, so each one must be served by an index and must
// never touch more rows than it returns. TestMetricsHotQueriesUseIndexes pins
// the query plans.
const (
	// latestMetricForCollectorSQL is one index seek on
	// idx_metrics_collector_observed_at; the id tie-break is the index rowid.
	latestMetricForCollectorSQL = "SELECT cycle_id, observed_at, metric_data FROM metrics WHERE collector_name = ? ORDER BY observed_at DESC, id DESC LIMIT 1"
	// anyMetricExistsSQL answers "is the table empty" from the first row of
	// the primary key instead of counting every row.
	anyMetricExistsSQL = "SELECT EXISTS(SELECT 1 FROM metrics)"
	// earliestMetricSQL is the first entry of idx_metrics_observed_at. MIN
	// over a text expression loses the column affinity, so it is scanned as
	// text and parsed; a NULL result means the table is empty.
	earliestMetricSQL = "SELECT MIN(observed_at) FROM metrics"
)

// metricsWhere renders the filter's WHERE clause. observed_at is stored as a
// fixed-width UTC string, so text comparison is chronological comparison and
// both idx_metrics_observed_at and idx_metrics_collector_observed_at serve the
// range directly.
func metricsWhere(filter repository.MetricsFilter) (string, []interface{}) {
	where := " WHERE 1=1"
	args := []interface{}{}
	if filter.CollectorName != "" {
		where += " AND collector_name = ?"
		args = append(args, filter.CollectorName)
	}
	if !filter.TimeRange.StartTime.IsZero() {
		where += " AND observed_at >= ?"
		args = append(args, filter.TimeRange.StartTime.UTC())
	}
	if !filter.TimeRange.EndTime.IsZero() {
		where += " AND observed_at <= ?"
		args = append(args, filter.TimeRange.EndTime.UTC())
	}
	return where, args
}

// metricsCutoffSQL finds the observation time of the Nth newest cycle that
// matches the filter. All rows of a cycle share one observed_at (SaveMetricCycle
// writes them with a single timestamp), so grouping on observed_at walks the
// index backwards and stops after N distinct cycles. No row returned means the
// filter matches fewer than N cycles and no cutoff is needed.
func metricsCutoffSQL(where string) string {
	return "SELECT observed_at FROM metrics" + where + " GROUP BY observed_at ORDER BY observed_at DESC LIMIT 1 OFFSET ?"
}

// metricsSelectSQL reads every row of the cycles selected by the cutoff.
func metricsSelectSQL(where string) string {
	return "SELECT cycle_id, collector_name, metric_data, observed_at FROM metrics" + where + " ORDER BY observed_at ASC"
}

// chartWindow is an immutable snapshot of at most one normal chart request.
// Every read reselects winners and checks the complete set of retained row
// IDs. Samples are insert-only with AUTOINCREMENT IDs, so a partial retention
// purge, a new cycle or a reused cycle name cannot return stale values.
type chartWindow map[string]*models.MetricsResponse

func cloneChartCycle(m *models.MetricsResponse) *models.MetricsResponse {
	c := *m
	if m.GPUUsage != nil {
		v := *m.GPUUsage
		c.GPUUsage = &v
	}
	if m.SwapUsage != nil {
		v := *m.SwapUsage
		c.SwapUsage = &v
	}
	if m.KernelMemory != nil {
		v := *m.KernelMemory
		c.KernelMemory = &v
	}
	return &c
}

// sampledMetricsSQL performs one backward seek per bucket. The small set of
// winning row IDs drives the joins, so SQLite never walks the entire time
// range looking for matches. Deduplicate IDs for overlapping report buckets.
// At MaxMetricsLimit this uses 20,004 parameters (modernc SQLite allows 32,766).
func sampledMetricsSQL(filter repository.MetricsFilter, previous chartWindow) (string, []any) {
	buckets := filter.SampleBuckets
	if limit := filter.EffectiveLimit(); len(buckets) > limit {
		buckets = buckets[len(buckets)-limit:]
	}
	args := make([]any, 0, len(buckets)*2+4)
	for _, bucket := range buckets {
		args = append(args, bucket.StartTime.UTC(), bucket.EndTime.UTC())
	}
	collector := ""
	if filter.CollectorName != "" {
		collector = " AND collector_name = ?"
		args = append(args, filter.CollectorName)
	}
	where, filters := metricsWhere(filter)
	// Preserve cycle identity even when the only collector has no chart
	// fields. Avoid transferring large graph and interface JSON to Go.
	payload := "CASE WHEN collector_name = 'device_graph' THEN '{}' ELSE metric_data END"
	switch filter.TimelineView {
	case models.TimelineFleet:
		payload = "CASE WHEN collector_name IN ('cpu','memory') THEN metric_data ELSE '{}' END"
	case models.TimelineChart:
		payload = `CASE collector_name WHEN 'device_graph' THEN '{}'
           WHEN 'network' THEN json_remove(metric_data, '$.interfaces')
           ELSE metric_data END`
	}
	query := `WITH buckets(lo, hi) AS (VALUES ` + strings.Repeat("(?, ?),", len(buckets)-1) + `(?, ?)),
    chosen AS MATERIALIZED (
        SELECT DISTINCT (SELECT id FROM metrics WHERE observed_at > lo AND observed_at <= hi` + collector + `
            ORDER BY observed_at DESC, cycle_id DESC LIMIT 1) AS winner FROM buckets
    )`
	if previous != nil {
		// On a hit the left join produces a single row with NULL data.
		// Only misses visit the collector payloads, in the same snapshot.
		query += `, cycles AS MATERIALIZED (
            SELECT cycle_id AS selected_cycle, observed_at AS selected_time,
                (SELECT group_concat(m.id) FROM metrics m
                 WHERE m.cycle_id=metrics.cycle_id AND m.observed_at=metrics.observed_at) AS token
            FROM chosen CROSS JOIN metrics ON id = winner` + where + `
        )
        SELECT selected_cycle, coalesce(collector_name,''), ` + payload + `, selected_time,token
        FROM cycles LEFT JOIN metrics ON cycle_id = selected_cycle AND observed_at = selected_time`
		args = append(args, filters...)
		if len(previous) > 0 {
			query += " AND token NOT IN (" + strings.Repeat("?,", len(previous)-1) + "?)"
			for token := range previous {
				args = append(args, token)
			}
		}
		return query, args
	}
	query += `, cycles AS MATERIALIZED (
        SELECT cycle_id AS selected_cycle, observed_at AS selected_time
        FROM chosen CROSS JOIN metrics ON id = winner
    )
    SELECT cycle_id, collector_name,
            ` + payload + `, observed_at
    FROM cycles CROSS JOIN metrics ON cycle_id = selected_cycle AND observed_at = selected_time` + where
	return query, append(args, filters...)
}

func (r *Repository) GetMetrics(ctx context.Context, filter repository.MetricsFilter) ([]*models.MetricsResponse, error) {
	if r.compacting.Load() {
		return nil, repository.ErrMaintenance
	}
	if len(filter.SampleBuckets) == 0 {
		// The unsampled cutoff and select must observe the same writes.
		r.mu.RLock()
		defer r.mu.RUnlock()
	} else {
		r.maintenanceMu.RLock()
		defer r.maintenanceMu.RUnlock()
	}
	reader := r.db.Reader()
	limit := filter.EffectiveLimit()
	cache := filter.TimelineView == models.TimelineChart && len(filter.SampleBuckets) > 0 && limit <= repository.DefaultMetricsLimit && filter.CollectorName == "" && !database.IsTestMode(ctx)
	var previous, next chartWindow
	if cache {
		previous = make(chartWindow)
		if snapshot := r.chartWindow.Load(); snapshot != nil {
			previous = *snapshot
		}
		next = make(chartWindow)
	}
	var query string
	var args []any
	if len(filter.SampleBuckets) > 0 {
		query, args = sampledMetricsSQL(filter, previous)
	} else {
		where, filters := metricsWhere(filter)
		args = filters
		var cutoff sql.NullString
		cutoffArgs := append(append([]interface{}{}, args...), limit-1)
		if err := reader.QueryRowContext(ctx, metricsCutoffSQL(where), cutoffArgs...).Scan(&cutoff); err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if cutoff.Valid {
			// Bind the cutoff as a time so the driver renders it in the stored
			// text layout; the scanned string is RFC3339 and would not compare.
			cutoffAt, err := parseTime(cutoff.String)
			if err != nil {
				return nil, fmt.Errorf("parse metrics cutoff %q: %w", cutoff.String, err)
			}
			where += " AND observed_at >= ?"
			args = append(args, cutoffAt.UTC())
		}

		query = metricsSelectSQL(where)
	}

	rows, err := reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	// Hydrate as rows arrive so only one collector payload is live at a time.
	metricsMap := make(map[string]*models.MetricsResponse)
	for rows.Next() {
		var cycle, collector string
		var ts time.Time
		var data sql.RawBytes
		var token string
		dest := []any{&cycle, &collector, &data, &ts}
		if cache {
			dest = append(dest, &token)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		key := cycle
		if key == "" {
			key = ts.UTC().Format(time.RFC3339Nano)
		}
		if cache && data == nil {
			cached := previous[token]
			if cached == nil {
				return nil, fmt.Errorf("missing cached metric cycle %q", cycle)
			}
			metricsMap[key] = cloneChartCycle(cached)
			next[token] = cached
			continue
		}
		resp := metricsMap[key]
		if resp == nil {
			resp = &models.MetricsResponse{CycleID: cycle, Timestamp: ts}
			metricsMap[key] = resp
		}
		if cache {
			next[token] = resp
		}
		var values map[string]any
		if err := json.Unmarshal(data, &values); err != nil {
			return nil, err
		}
		repository.HydrateMetricObservation(resp, cycle, ts, collector, values)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if cache {
		for token, resp := range next {
			if previous[token] != resp {
				next[token] = cloneChartCycle(resp)
			}
		}
		r.chartWindow.Store(&next)
	}
	var results []*models.MetricsResponse
	for _, resp := range metricsMap {
		results = append(results, resp)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Timestamp.Equal(results[j].Timestamp) {
			return results[i].CycleID < results[j].CycleID
		}
		return results[i].Timestamp.Before(results[j].Timestamp)
	})

	// The cutoff already bounded the rows; this only guards the degenerate case
	// of two cycles sharing an observation time.
	if len(results) > limit {
		results = results[len(results)-limit:]
	}
	return results, nil
}

func (r *Repository) GetLatestMetrics(ctx context.Context) (*models.MetricsResponse, error) {
	if r.compacting.Load() {
		return nil, repository.ErrMaintenance
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	resp := &models.MetricsResponse{}
	seen := false

	for _, collector := range []string{"cpu", "memory", "network", "gpu", "disk", "disk_io", "pressure", "process"} {
		row := r.db.QueryRowContext(ctx, latestMetricForCollectorSQL, collector)
		var data string
		var cycleID string
		var observedAt time.Time
		if err := row.Scan(&cycleID, &observedAt, &data); err != nil {
			continue // No data for this collector.
		}
		var values map[string]interface{}
		if err := json.Unmarshal([]byte(data), &values); err != nil {
			continue
		}
		if !seen || observedAt.After(resp.Timestamp) {
			resp.CycleID, resp.Timestamp, seen = cycleID, observedAt, true
		}
		repository.HydrateMetricObservation(resp, cycleID, observedAt, collector, values)
	}

	// Only an empty table is "not found"; a table holding just collectors
	// outside the list above still yields an (empty) latest response. That
	// question is answered by the first primary-key row, never by a count.
	if !seen {
		var exists bool
		if err := r.db.QueryRowContext(ctx, anyMetricExistsSQL).Scan(&exists); err != nil || !exists {
			return nil, apierrors.NotFound("metrics", "latest")
		}
	}
	if resp.Timestamp.IsZero() {
		resp.Timestamp = time.Now().UTC()
	}

	return resp, nil
}

func (r *Repository) GetDetailedMetrics(ctx context.Context, _ repository.TimeRange) (*models.DetailedMetrics, error) {
	return &models.DetailedMetrics{Timestamp: time.Now()}, nil
}

func (r *Repository) GetHistoricalMetrics(ctx context.Context, metricName string, timeRange repository.TimeRange) ([]repository.MetricDataPoint, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rows, err := r.db.QueryContext(ctx,
		"SELECT metric_data, observed_at FROM metrics WHERE observed_at >= ? AND observed_at <= ? ORDER BY observed_at ASC",
		timeRange.StartTime.UTC(), timeRange.EndTime.UTC(),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []repository.MetricDataPoint
	for rows.Next() {
		var data string
		var ts time.Time
		if err := rows.Scan(&data, &ts); err != nil {
			return nil, err
		}
		var values map[string]interface{}
		if err := json.Unmarshal([]byte(data), &values); err != nil {
			continue
		}
		if val, ok := repository.HistoricalMetricValue(values, metricName); ok {
			points = append(points, repository.MetricDataPoint{
				Timestamp: ts,
				Value:     val,
			})
		}
	}
	return points, rows.Err()
}

func (r *Repository) GetHistoricalMetricFields(ctx context.Context, collectorName string, metricNames []string, timeRange repository.TimeRange, sampleBuckets []repository.TimeRange) (map[string][]repository.MetricDataPoint, error) {
	r.maintenanceMu.RLock()
	defer r.maintenanceMu.RUnlock()
	if r.compacting.Load() {
		return nil, repository.ErrMaintenance
	}
	result := make(map[string][]repository.MetricDataPoint, len(metricNames))
	for _, name := range metricNames {
		result[name] = []repository.MetricDataPoint{}
	}
	consume := func(rows *sql.Rows) error {
		defer rows.Close()
		for rows.Next() {
			var data string
			var ts time.Time
			if err := rows.Scan(&data, &ts); err != nil {
				return err
			}
			var values map[string]interface{}
			if err := json.Unmarshal([]byte(data), &values); err != nil {
				continue
			}
			for _, name := range metricNames {
				if value, ok := repository.HistoricalMetricValue(values, name); ok {
					result[name] = append(result[name], repository.MetricDataPoint{Timestamp: ts, Value: value})
				}
			}
		}
		return rows.Err()
	}
	buckets := sampleBuckets
	if len(buckets) == 0 {
		start := timeRange.StartTime
		if !start.IsZero() {
			start = start.Add(-time.Nanosecond)
		}
		buckets = []repository.TimeRange{{StartTime: start, EndTime: timeRange.EndTime}}
	}
	buckets = repository.BoundedTimeBuckets(buckets, repository.DefaultMetricsLimit)
	for offset := 0; offset < len(buckets); offset += 180 {
		end := min(offset+180, len(buckets))
		parts := make([]string, 0, end-offset)
		args := make([]interface{}, 0, 5*(end-offset))
		for _, bucket := range buckets[offset:end] {
			parts = append(parts, "SELECT metric_data, observed_at FROM (SELECT metric_data, observed_at FROM metrics WHERE collector_name = ? AND observed_at > ? AND observed_at <= ? AND observed_at >= ? AND observed_at <= ? ORDER BY observed_at DESC, cycle_id DESC LIMIT 1)")
			args = append(args, collectorName, bucket.StartTime.UTC(), bucket.EndTime.UTC(), timeRange.StartTime.UTC(), timeRange.EndTime.UTC())
		}
		query := "SELECT metric_data, observed_at FROM (" + strings.Join(parts, " UNION ALL ") + ") ORDER BY observed_at ASC"
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		if err := consume(rows); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (r *Repository) GetAggregatedMetrics(ctx context.Context, _ repository.AggregationQuery) (map[string]interface{}, error) {
	return map[string]interface{}{
		"average": 50.0,
		"max":     95.0,
		"min":     10.0,
		"count":   100,
	}, nil
}

func (r *Repository) GetEarliestMetricTime(ctx context.Context) (time.Time, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// MIN on an indexed column is one index seek; an empty table yields NULL,
	// which is the not-found case. No count is needed to tell them apart.
	var raw sql.NullString
	err := r.db.QueryRowContext(ctx, earliestMetricSQL).Scan(&raw)
	if err != nil || !raw.Valid || raw.String == "" {
		return time.Time{}, apierrors.NotFound("metrics", "earliest")
	}
	ts, err := parseTime(raw.String)
	if err != nil {
		return time.Time{}, apierrors.NotFound("metrics", "earliest")
	}
	return ts, nil
}

// ---------------------------------------------------------------------------
// InvestigationRepository
// ---------------------------------------------------------------------------
