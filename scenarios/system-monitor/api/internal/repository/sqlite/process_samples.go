package sqlite

// DOC: docs/internal/SEAMS.md#process-sample-repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

// SaveProcessSamples writes one cycle's rows in a single transaction.
func (r *Repository) SaveProcessSamples(ctx context.Context, samples []repository.ProcessSample) error {
	if len(samples) == 0 {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin process-sample tx: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO process_samples (ts, pid, ppid, comm, cmdline, cwd, owner, cpu_pct, cpu_seconds, cpu_seconds_status, cpu_seconds_reason, rss_kb, threads, gpu_vram_mb, swap_kb, swap_status, major_faults_per_second, metrics_status, metrics_reason)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("prepare process-sample insert: %w", err)
	}
	defer stmt.Close()

	for _, s := range samples {
		if _, err := stmt.ExecContext(ctx,
			s.Timestamp.UTC(), s.PID, s.PPID, s.Comm, s.Cmdline, s.Cwd, s.Owner, s.CPUPct, s.CPUSeconds, s.CPUSecondsStatus, s.CPUSecondsReason, s.RSSKB, s.Threads, s.GPUVRAMMB, s.SwapKB, s.SwapStatus, s.MajorFaultsPerSecond, s.MetricsStatus, s.MetricsReason,
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("insert process sample: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit process-sample tx: %w", err)
	}
	return nil
}

// QueryProcessSamples returns raw owner-scoped observations in timestamp order.
// The projection deliberately omits command lines and working directories.
func (r *Repository) QueryProcessSamples(ctx context.Context, q repository.ProcessSampleQuery) ([]repository.ProcessSample, error) {
	if q.Start.IsZero() || q.End.IsZero() || !q.End.After(q.Start) || q.Owner == "" || q.Limit <= 0 {
		return nil, fmt.Errorf("process sample query requires a positive interval, owner and limit")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	rows, err := r.db.QueryContext(ctx, `
		SELECT ts, pid, comm, owner, cpu_pct, cpu_seconds, cpu_seconds_status,
		       cpu_seconds_reason, rss_kb, swap_kb, swap_status, major_faults_per_second,
		       metrics_status, metrics_reason, threads, gpu_vram_mb
		FROM process_samples
		WHERE ts >= ? AND ts < ? AND owner = ?
		ORDER BY ts ASC, comm ASC, pid ASC
		LIMIT ?`, q.Start.UTC(), q.End.UTC(), q.Owner, q.Limit)
	if err != nil {
		return nil, fmt.Errorf("query raw process samples: %w", err)
	}
	defer rows.Close()

	samples := make([]repository.ProcessSample, 0, q.Limit)
	for rows.Next() {
		var sample repository.ProcessSample
		if err := rows.Scan(
			&sample.Timestamp, &sample.PID, &sample.Comm, &sample.Owner,
			&sample.CPUPct, &sample.CPUSeconds, &sample.CPUSecondsStatus,
			&sample.CPUSecondsReason, &sample.RSSKB, &sample.SwapKB, &sample.SwapStatus,
			&sample.MajorFaultsPerSecond, &sample.MetricsStatus,
			&sample.MetricsReason, &sample.Threads, &sample.GPUVRAMMB,
		); err != nil {
			return nil, fmt.Errorf("scan raw process sample: %w", err)
		}
		samples = append(samples, sample)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read raw process samples: %w", err)
	}
	return samples, nil
}

// QueryProcessTimeline ranks consumers over [Start, End). It reads raw rows and
// rollup rows in two separate (non-nested) queries, merges them per owner+comm,
// then sorts by CPU and applies the Top cap. Both queries are issued under the
// read lock and fully drained before the next runs — the single-connection
// SQLite pool deadlocks on a query nested inside an open rows loop.
func (r *Repository) QueryProcessTimeline(ctx context.Context, q repository.ProcessTimelineQuery) ([]repository.ProcessTimelineEntry, error) {
	rows, err := r.QueryProcessTimelineRanks(ctx, q, []string{q.Rank})
	return rows[q.Rank], err
}

func (r *Repository) QueryProcessTimelineRanks(ctx context.Context, q repository.ProcessTimelineQuery, ranks []string) (map[string][]repository.ProcessTimelineEntry, error) {
	r.maintenanceMu.RLock()
	defer r.maintenanceMu.RUnlock()
	if r.compacting.Load() {
		return nil, repository.ErrMaintenance
	}

	acc := repository.NewProcessTimelineAccumulator()
	reader := r.db.Reader()
	if err := r.addRawProcessTimelineRows(ctx, q, acc, reader); err != nil {
		return nil, err
	}
	if err := r.addRollupProcessTimelineRows(ctx, q, acc, reader); err != nil {
		return nil, err
	}
	out := make(map[string][]repository.ProcessTimelineEntry, len(ranks))
	for _, rank := range ranks {
		out[rank] = acc.Entries(q.Top, rank)
	}
	return out, nil
}

type timelineQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (r *Repository) addRawProcessTimelineRows(ctx context.Context, q repository.ProcessTimelineQuery, acc *repository.ProcessTimelineAccumulator, queryer timelineQueryer) error {
	rawQuery := `SELECT owner, comm, pid, cpu_pct, cpu_seconds, rss_kb, swap_kb, swap_status, gpu_vram_mb, ts FROM process_samples WHERE ts >= ? AND ts < ?`
	rawArgs := []interface{}{q.Start.UTC(), q.End.UTC()}
	if q.Owner != "" {
		rawQuery += " AND owner = ?"
		rawArgs = append(rawArgs, q.Owner)
	}
	rawRows, err := queryer.QueryContext(ctx, rawQuery, rawArgs...)
	if err != nil {
		return fmt.Errorf("query raw process samples: %w", err)
	}
	defer rawRows.Close()

	for rawRows.Next() {
		var (
			owner, comm, swapStatus string
			pid                     int
			cpu, cpuSeconds         float64
			rss, swap               int64
			gpuVRAM                 float64
			ts                      time.Time
		)
		if err := rawRows.Scan(&owner, &comm, &pid, &cpu, &cpuSeconds, &rss, &swap, &swapStatus, &gpuVRAM, &ts); err != nil {
			return err
		}
		acc.AddRaw(owner, comm, pid, cpu, cpuSeconds, rss, swap, swapStatus == "measured", gpuVRAM, ts)
	}
	return rawRows.Err()
}

func (r *Repository) addRollupProcessTimelineRows(ctx context.Context, q repository.ProcessTimelineQuery, acc *repository.ProcessTimelineAccumulator, queryer timelineQueryer) error {
	rollupStart, rollupEnd := repository.CompleteProcessRollupRange(q)
	if !rollupEnd.After(rollupStart) {
		return nil
	}
	rollQuery := `SELECT owner, comm, avg_cpu_pct, max_cpu_pct, cpu_seconds, avg_rss_kb, avg_swap_kb, sample_count, swap_measured_samples, swap_unknown_samples, max_gpu_vram_mb, minute
		FROM process_sample_rollups WHERE minute >= ? AND minute < ?`
	rollArgs := []interface{}{rollupStart, rollupEnd}
	if q.Owner != "" {
		rollQuery += " AND owner = ?"
		rollArgs = append(rollArgs, q.Owner)
	}
	rollRows, err := queryer.QueryContext(ctx, rollQuery, rollArgs...)
	if err != nil {
		return fmt.Errorf("query process rollups: %w", err)
	}
	defer rollRows.Close()

	for rollRows.Next() {
		var (
			owner, comm                      string
			avgCPU, maxCPU, cpuSeconds       float64
			avgRSS, avgSwap                  int64
			count, swapMeasured, swapUnknown int64
			minute                           time.Time
		)
		var maxGPUVRAM float64
		if err := rollRows.Scan(&owner, &comm, &avgCPU, &maxCPU, &cpuSeconds, &avgRSS, &avgSwap, &count, &swapMeasured, &swapUnknown, &maxGPUVRAM, &minute); err != nil {
			return err
		}
		acc.AddRollup(owner, comm, avgCPU, maxCPU, cpuSeconds, avgRSS, avgSwap, count, swapMeasured, swapUnknown, maxGPUVRAM, minute)
	}
	return rollRows.Err()
}

// PruneProcessSamplesBefore deletes raw rows older than cutoff.
func (r *Repository) PruneProcessSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	res, err := r.db.ExecContext(ctx, "DELETE FROM process_samples WHERE ts < ?", cutoff.UTC())
	if err != nil {
		return 0, fmt.Errorf("prune process samples: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PruneProcessRollupsBefore deletes rollup rows older than cutoff.
func (r *Repository) PruneProcessRollupsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	res, err := r.db.ExecContext(ctx, "DELETE FROM process_sample_rollups WHERE minute < ?", cutoff.UTC())
	if err != nil {
		return 0, fmt.Errorf("prune process rollups: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

const processSampleRollupWindow = time.Hour

// RollupProcessSamples downsamples raw rows in [from, to) into per-owner/minute
// rollups and deletes the rows it consumed. It works in hour-aligned windows
// so memory and write-lock time stay bounded even when retention has a large
// backlog. Each window commits independently; a later failure leaves its raw
// rows intact and earlier committed windows safe to retry.
func (r *Repository) RollupProcessSamples(ctx context.Context, from, to time.Time) (repository.RollupResult, error) {
	result := repository.RollupResult{From: from, To: to}
	to = to.UTC()
	if from.IsZero() {
		var first sql.NullString
		r.mu.RLock()
		err := r.db.QueryRowContext(ctx, "SELECT MIN(ts) FROM process_samples WHERE ts < ?", to).Scan(&first)
		r.mu.RUnlock()
		if err != nil {
			return result, fmt.Errorf("find first process sample for rollup: %w", err)
		}
		if !first.Valid {
			return result, nil
		}
		firstTime, err := parseTime(first.String)
		if err != nil {
			return result, fmt.Errorf("parse first process sample timestamp: %w", err)
		}
		from = firstTime
	}
	from = from.UTC()
	if !to.After(from) {
		return result, nil
	}

	for batchStart := from; batchStart.Before(to); {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		batchEnd := batchStart.Truncate(processSampleRollupWindow).Add(processSampleRollupWindow)
		if batchEnd.After(to) {
			batchEnd = to
		}
		batch, err := r.rollupProcessSampleWindow(ctx, batchStart, batchEnd)
		if err != nil {
			return result, err
		}
		result.RawRowsConsumed += batch.RawRowsConsumed
		result.RollupRows += batch.RollupRows
		batchStart = batchEnd
	}
	return result, nil
}

func (r *Repository) rollupProcessSampleWindow(ctx context.Context, from, to time.Time) (repository.RollupResult, error) {
	result := repository.RollupResult{}
	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return result, fmt.Errorf("begin rollup tx: %w", err)
	}

	type bucket struct {
		minute       time.Time
		owner        string
		comm         string
		cpuSum       float64
		cpuMax       float64
		rssSum       int64
		rssMax       int64
		swapSum      int64
		swapMax      int64
		swapMeasured int64
		swapUnknown  int64
		gpuMax       float64
		faultSum     float64
		faultMax     float64
		cpuSeconds   float64
		count        int64
	}
	buckets := map[string]*bucket{}

	// Read raw rows fully into memory first (drain the cursor before any write).
	rows, err := tx.QueryContext(ctx,
		"SELECT ts, owner, comm, cpu_pct, cpu_seconds, rss_kb, swap_kb, swap_status, gpu_vram_mb, major_faults_per_second FROM process_samples WHERE ts >= ? AND ts < ?",
		from, to)
	if err != nil {
		_ = tx.Rollback()
		return result, fmt.Errorf("read raw for rollup: %w", err)
	}
	for rows.Next() {
		var (
			ts                      time.Time
			owner, comm, swapStatus string
			cpu, cpuSeconds         float64
			rss, swap               int64
			gpuVRAM, faults         float64
		)
		if err := rows.Scan(&ts, &owner, &comm, &cpu, &cpuSeconds, &rss, &swap, &swapStatus, &gpuVRAM, &faults); err != nil {
			_ = rows.Close()
			_ = tx.Rollback()
			return result, err
		}
		minute := ts.UTC().Truncate(time.Minute)
		k := minute.Format(time.RFC3339) + "\x00" + owner + "\x00" + comm
		b := buckets[k]
		if b == nil {
			b = &bucket{minute: minute, owner: owner, comm: comm}
			buckets[k] = b
		}
		b.cpuSum += cpu
		b.cpuSeconds += cpuSeconds
		if cpu > b.cpuMax {
			b.cpuMax = cpu
		}
		b.rssSum += rss
		if swapStatus == "measured" {
			b.swapSum += swap
			b.swapMeasured++
		} else {
			b.swapUnknown++
		}
		if gpuVRAM > b.gpuMax {
			b.gpuMax = gpuVRAM
		}
		if rss > b.rssMax {
			b.rssMax = rss
		}
		if swap > b.swapMax {
			b.swapMax = swap
		}
		b.faultSum += faults
		if faults > b.faultMax {
			b.faultMax = faults
		}
		b.count++
		result.RawRowsConsumed++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		_ = tx.Rollback()
		return result, err
	}
	if err := rows.Close(); err != nil {
		_ = tx.Rollback()
		return result, err
	}

	if result.RawRowsConsumed == 0 {
		_ = tx.Rollback()
		return result, nil
	}
	// Upsert each bucket, merging into any existing rollup for that minute so a
	// re-run (overlapping windows) stays correct rather than double-counting.
	upsert := `INSERT INTO process_sample_rollups (minute, owner, comm, avg_cpu_pct, max_cpu_pct, cpu_seconds, avg_rss_kb, max_rss_kb, avg_major_faults_per_second, max_major_faults_per_second, avg_swap_kb, max_swap_kb, swap_measured_samples, swap_unknown_samples, max_gpu_vram_mb, sample_count)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(minute, owner, comm) DO UPDATE SET
			avg_cpu_pct = (avg_cpu_pct * sample_count + excluded.avg_cpu_pct * excluded.sample_count) / (sample_count + excluded.sample_count),
			max_cpu_pct = MAX(max_cpu_pct, excluded.max_cpu_pct),
			cpu_seconds = cpu_seconds + excluded.cpu_seconds,
			avg_rss_kb = (avg_rss_kb * sample_count + excluded.avg_rss_kb * excluded.sample_count) / (sample_count + excluded.sample_count),
			max_rss_kb = MAX(max_rss_kb, excluded.max_rss_kb),
			avg_major_faults_per_second = (avg_major_faults_per_second * sample_count + excluded.avg_major_faults_per_second * excluded.sample_count) / (sample_count + excluded.sample_count),
			max_major_faults_per_second = MAX(max_major_faults_per_second, excluded.max_major_faults_per_second),
			avg_swap_kb = CASE WHEN swap_measured_samples + excluded.swap_measured_samples > 0 THEN (avg_swap_kb * swap_measured_samples + excluded.avg_swap_kb * excluded.swap_measured_samples) / (swap_measured_samples + excluded.swap_measured_samples) ELSE 0 END,
			max_swap_kb = MAX(max_swap_kb, excluded.max_swap_kb),
			swap_measured_samples = swap_measured_samples + excluded.swap_measured_samples,
			swap_unknown_samples = swap_unknown_samples + excluded.swap_unknown_samples,
			max_gpu_vram_mb = MAX(max_gpu_vram_mb, excluded.max_gpu_vram_mb),
			sample_count = sample_count + excluded.sample_count`
	for _, b := range buckets {
		avgCPU := b.cpuSum / float64(b.count)
		avgRSS := b.rssSum / b.count
		avgSwap := int64(0)
		if b.swapMeasured > 0 {
			avgSwap = b.swapSum / b.swapMeasured
		}
		avgFaults := b.faultSum / float64(b.count)
		if _, err := tx.ExecContext(ctx, upsert,
			b.minute, b.owner, b.comm, avgCPU, b.cpuMax, b.cpuSeconds, avgRSS, b.rssMax, avgFaults, b.faultMax, avgSwap, b.swapMax, b.swapMeasured, b.swapUnknown, b.gpuMax, b.count,
		); err != nil {
			_ = tx.Rollback()
			return result, fmt.Errorf("upsert rollup: %w", err)
		}
		result.RollupRows++
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM process_samples WHERE ts >= ? AND ts < ?", from, to); err != nil {
		_ = tx.Rollback()
		return result, fmt.Errorf("delete rolled-up raw: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return result, fmt.Errorf("commit rollup tx: %w", err)
	}
	return result, nil
}
