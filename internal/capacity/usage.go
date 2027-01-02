package capacity

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/sqliteutil"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// The usage record is the host's own account of how full each pool was, hour
// by hour, in the terms admission uses. People read it to see when the machine
// is busy; the deferred queue reads it to forecast the hours ahead. It is one
// row per pool per hour, so a month of history is a few thousand rows.

// UsageSample is one reading of one pool as admission counts it.
type UsageSample struct {
	// Measured excludes claims and admission proxies such as load average.
	Measured *int64
	Pool     kernel.Pool
	At       time.Time
	// Total is the pool's capacity.
	Total int64
	// Reserve is unavailable to the scheduler, including the driver's share.
	Reserve int64
	// Used is occupied capacity: what sensing shows plus what live claims hold
	// that it does not show.
	Used int64
	// Firm is the use deferred work must stay clear of: Used without what
	// deferred work itself holds and without what leases idle past their grace
	// would give back to batch work. A model server that sits idle overnight
	// does not make the night look busy.
	Firm int64
	// Held is the sum of live grants.
	Held int64
}

// UsageHour is the record of one pool over one clock hour (UTC).
type UsageHour struct {
	Pool     kernel.Pool `json:"pool"`
	Hour     time.Time   `json:"hour"`
	Samples  int64       `json:"samples"`
	Total    int64       `json:"total"`
	UsedPeak int64       `json:"used_peak"`
	UsedMean int64       `json:"used_mean"`
	FirmPeak int64       `json:"firm_peak"`
	FirmMean int64       `json:"firm_mean"`
	HeldPeak int64       `json:"held_peak"`
}

// AdmissionCount is how many requests of one owner family, tier and verdict a
// pool saw in one hour, and the amount they asked for.
type AdmissionCount struct {
	Hour      time.Time   `json:"hour"`
	Pool      kernel.Pool `json:"pool"`
	Owner     string      `json:"owner"`
	Tier      string      `json:"tier"`
	Verdict   string      `json:"verdict"`
	Count     int64       `json:"count"`
	AmountSum int64       `json:"amount_sum"`
}

// UsageRepository stores the usage record.
type UsageRepository interface {
	RecordUsage(ctx context.Context, samples []UsageSample) error
	RecordAdmission(ctx context.Context, at time.Time, req CapacityRequest, verdict Verdict) error
	ListUsage(ctx context.Context, since time.Time) ([]UsageHour, error)
	ListAdmissions(ctx context.Context, since time.Time) ([]AdmissionCount, error)
	PruneUsage(ctx context.Context, before time.Time) error
}

// SampleUsage reads every pool the snapshot shows: RAM, CPU and each GPU. A
// pool that could not be sensed is left out; unknown is never recorded as zero.
func SampleUsage(snapshot hostinventory.Snapshot, ledger []CapacityClaim, policy Policy, now time.Time) []UsageSample {
	type target struct {
		kind string
		gpu  *int
	}
	targets := []target{{kind: ResourceKindRAM}, {kind: ResourceKindCPU}}
	for _, gpu := range snapshot.GPUs {
		index := gpu.Index
		targets = append(targets, target{kind: ResourceKindVRAM, gpu: &index})
	}
	samples := make([]UsageSample, 0, len(targets))
	for _, t := range targets {
		pool, state, warning, problem := sensePool(t.kind, t.gpu, snapshot)
		if problem != "" || state.Total <= 0 {
			continue
		}
		var all, firm []kernel.Lease
		var deferredSeen int64
		for _, c := range ledger {
			if poolOf(c.ResourceKind, c.GPUIndex) != pool {
				continue
			}
			lease := leaseOf(c, policy, now)
			all = append(all, lease)
			if c.Deferred {
				// Deferred work's own use is inside the observation. Where
				// sensing attributes it (GPU memory) that part is known; where
				// it cannot (RAM, CPU) the work is taken to use its grant, so
				// its own runs do not make the hour look busy to the next one.
				if lease.Live(now) {
					if c.ResourceKind == ResourceKindVRAM {
						deferredSeen += min(lease.Seen[pool], lease.Held[pool])
					} else {
						deferredSeen += lease.Held[pool]
					}
				}
				continue
			}
			firm = append(firm, lease)
		}
		batch := kernel.Request{Tier: kernel.Batch, Rungs: []kernel.Demand{{pool: 1}}}
		yielded := kernel.Returned(kernel.Reclaimable(modelPolicy(policy), firm, now, batch), pool)
		var measured *int64
		if warning == "" {
			measured = &state.Observed
		}
		samples = append(samples, UsageSample{
			Pool: pool, At: now, Total: state.Total, Reserve: state.Reserve, Measured: measured,
			Used: kernel.Occupied(state.Observed, all, now, pool),
			Firm: max(kernel.Occupied(max(state.Observed-deferredSeen, 0), firm, now, pool)-yielded, 0),
			Held: kernel.HeldBy(all, now, pool),
		})
	}
	return samples
}

// PoolIdentity reads a recorded pool name back as the ledger's terms: its
// resource kind and, for GPU memory, the device index. It is the inverse of
// the naming the usage record is written with.
func PoolIdentity(pool kernel.Pool) (resourceKind string, gpuIndex *int) {
	if device, ok := pool.GPU(); ok {
		if index, err := strconv.Atoi(strings.TrimPrefix(device, "index-")); err == nil {
			return ResourceKindVRAM, &index
		}
		return ResourceKindVRAM, nil
	}
	if pool == kernel.CPU {
		return ResourceKindCPU, nil
	}
	return ResourceKindRAM, nil
}

// ownerFamily is the part of an owner id that names who is asking, without the
// run, job or nonce that makes each claim unique.
func ownerFamily(ownerID string) string {
	family, _, _ := strings.Cut(strings.TrimSpace(ownerID), ":")
	if family == "" {
		return "unknown"
	}
	return family
}

func usageHour(t time.Time) time.Time { return t.UTC().Truncate(time.Hour) }

// RecordUsage folds samples into their pool's row for the hour.
func (s *SQLiteStore) RecordUsage(ctx context.Context, samples []UsageSample) error {
	if len(samples) == 0 {
		return nil
	}
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		for _, sample := range samples {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO capacity_usage (pool, hour_start, samples, total, used_peak, used_sum, firm_peak, firm_sum, held_peak)
VALUES (?, ?, 1, ?, ?, ?, ?, ?, ?)
ON CONFLICT (pool, hour_start) DO UPDATE SET
  samples = samples + 1,
  total = excluded.total,
  used_peak = MAX(used_peak, excluded.used_peak),
  used_sum = used_sum + excluded.used_sum,
  firm_peak = MAX(firm_peak, excluded.firm_peak),
  firm_sum = firm_sum + excluded.firm_sum,
  held_peak = MAX(held_peak, excluded.held_peak)`,
				string(sample.Pool), formatTime(usageHour(sample.At)), sample.Total, sample.Used, sample.Used, sample.Firm, sample.Firm, sample.Held); err != nil {
				return fmt.Errorf("record capacity usage for %s: %w", sample.Pool, err)
			}
		}
		return nil
	})
}

// RecordAdmission counts one admission answer against its pool and hour.
func (s *SQLiteStore) RecordAdmission(ctx context.Context, at time.Time, req CapacityRequest, verdict Verdict) error {
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO capacity_admissions (hour_start, pool, owner, tier, verdict, count, amount_sum)
VALUES (?, ?, ?, ?, ?, 1, ?)
ON CONFLICT (hour_start, pool, owner, tier, verdict) DO UPDATE SET
  count = count + 1, amount_sum = amount_sum + excluded.amount_sum`,
			formatTime(usageHour(at)), string(poolOf(req.ResourceKind, req.GPUIndex)), ownerFamily(req.OwnerID),
			tierOf(req.Priority).String(), admissionAnswer(verdict), req.PreferredBytes)
		if err != nil {
			return fmt.Errorf("record capacity admission: %w", err)
		}
		return nil
	})
}

// admissionAnswer is a verdict as the usage record counts it: its kind, and
// for a denial the reason in the model's terms, for example "deny:pressured".
func admissionAnswer(verdict Verdict) string {
	if verdict.Kind == VerdictDeny && verdict.Refusal != "" {
		return verdict.Kind + ":" + verdict.Refusal
	}
	return verdict.Kind
}

// ListUsage returns the hours at or after since, oldest first.
func (s *SQLiteStore) ListUsage(ctx context.Context, since time.Time) ([]UsageHour, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT pool, hour_start, samples, total, used_peak, used_sum, firm_peak, firm_sum, held_peak
FROM capacity_usage WHERE hour_start >= ? ORDER BY hour_start, pool`, formatTime(usageHour(since)))
	if err != nil {
		return nil, fmt.Errorf("list capacity usage: %w", err)
	}
	defer rows.Close()
	var hours []UsageHour
	for rows.Next() {
		var hour UsageHour
		var pool, start string
		var usedSum, firmSum int64
		if err := rows.Scan(&pool, &start, &hour.Samples, &hour.Total, &hour.UsedPeak, &usedSum, &hour.FirmPeak, &firmSum, &hour.HeldPeak); err != nil {
			return nil, fmt.Errorf("scan capacity usage: %w", err)
		}
		if hour.Hour, err = sqliteutil.ParseRequiredTime(start); err != nil {
			return nil, fmt.Errorf("parse capacity usage hour %q: %w", start, err)
		}
		hour.Pool = kernel.Pool(pool)
		if hour.Samples > 0 {
			hour.UsedMean, hour.FirmMean = usedSum/hour.Samples, firmSum/hour.Samples
		}
		hours = append(hours, hour)
	}
	return hours, rows.Err()
}

// ListAdmissions returns admission counts at or after since, oldest first.
func (s *SQLiteStore) ListAdmissions(ctx context.Context, since time.Time) ([]AdmissionCount, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT hour_start, pool, owner, tier, verdict, count, amount_sum
FROM capacity_admissions WHERE hour_start >= ? ORDER BY hour_start, pool, owner, tier, verdict`, formatTime(usageHour(since)))
	if err != nil {
		return nil, fmt.Errorf("list capacity admissions: %w", err)
	}
	defer rows.Close()
	var counts []AdmissionCount
	for rows.Next() {
		var count AdmissionCount
		var pool, start string
		if err := rows.Scan(&start, &pool, &count.Owner, &count.Tier, &count.Verdict, &count.Count, &count.AmountSum); err != nil {
			return nil, fmt.Errorf("scan capacity admissions: %w", err)
		}
		if count.Hour, err = sqliteutil.ParseRequiredTime(start); err != nil {
			return nil, fmt.Errorf("parse capacity admission hour %q: %w", start, err)
		}
		count.Pool = kernel.Pool(pool)
		counts = append(counts, count)
	}
	return counts, rows.Err()
}

// PruneUsage drops hours older than before from both tables.
func (s *SQLiteStore) PruneUsage(ctx context.Context, before time.Time) error {
	cutoff := formatTime(usageHour(before))
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		for _, table := range []string{"capacity_usage", "capacity_admissions"} {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE hour_start < ?`, cutoff); err != nil {
				return fmt.Errorf("prune %s: %w", table, err)
			}
		}
		return nil
	})
}

// Firm is the hour's firm use as the model samples it: the peak for a held
// pool, the mean for a compressible one, where a burst to full is normal.
func (h UsageHour) Firm() int64 {
	if h.Pool.Compressible() {
		return h.FirmMean
	}
	return h.FirmPeak
}

// Profiles reads the usage record as the model's forecast: for each pool, the
// highest firm use seen in each hour of the week.
func Profiles(hours []UsageHour) map[kernel.Pool]kernel.Profile {
	profiles := map[kernel.Pool]kernel.Profile{}
	for _, hour := range hours {
		profile, ok := profiles[hour.Pool]
		if !ok {
			profile = kernel.Profile{}
			profiles[hour.Pool] = profile
		}
		profile.Add(kernel.Sample{Time: hour.Hour, Used: hour.Firm()})
	}
	return profiles
}

// Forecast is the expected firm use of each pool over a run starting now. A
// pool with any hour of the run missing from history is left out: missing
// history is never read as quiet.
func Forecast(hours []UsageHour, now time.Time, run time.Duration) map[kernel.Pool]int64 {
	slots := kernel.SlotsOf(now, run)
	expected := map[kernel.Pool]int64{}
	for pool, profile := range Profiles(hours) {
		if use, ok := profile.Expect(slots); ok {
			expected[pool] = use
		}
	}
	return expected
}

// QuietHours is a daily local-time window used when the usage record has no
// history for the hours ahead. It may cross midnight.
type QuietHours struct {
	Start, End time.Duration // offsets from local midnight
}

// ParseQuietHours reads "HH:MM-HH:MM".
func ParseQuietHours(raw string) (QuietHours, error) {
	startText, endText, ok := strings.Cut(strings.TrimSpace(raw), "-")
	if !ok {
		return QuietHours{}, fmt.Errorf("quiet hours %q are not HH:MM-HH:MM", raw)
	}
	start, err := time.Parse("15:04", strings.TrimSpace(startText))
	if err != nil {
		return QuietHours{}, fmt.Errorf("quiet hours start %q is not HH:MM", startText)
	}
	end, err := time.Parse("15:04", strings.TrimSpace(endText))
	if err != nil {
		return QuietHours{}, fmt.Errorf("quiet hours end %q is not HH:MM", endText)
	}
	offset := func(t time.Time) time.Duration {
		return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute
	}
	if offset(start) == offset(end) {
		return QuietHours{}, fmt.Errorf("quiet hours %q are empty", raw)
	}
	return QuietHours{Start: offset(start), End: offset(end)}, nil
}

func (q QuietHours) String() string {
	clock := func(d time.Duration) string { return fmt.Sprintf("%02d:%02d", int(d.Hours()), int(d.Minutes())%60) }
	return clock(q.Start) + "-" + clock(q.End)
}

// Open reports whether the local time of t falls inside the window.
func (q QuietHours) Open(t time.Time) bool {
	local := t.Local()
	at := time.Duration(local.Hour())*time.Hour + time.Duration(local.Minute())*time.Minute
	if q.Start < q.End {
		return at >= q.Start && at < q.End
	}
	return at >= q.Start || at < q.End
}
