package capacity

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// UsageRequest selects what `vrooli capacity usage` reports.
type UsageRequest struct {
	// Days limits the history read. Zero reads everything retained.
	Days int
	// Pool limits the report to pools whose name starts with it ("vram", "ram", "cpu").
	Pool string
}

// UsageOutput is the host's account of how full it has been and what that
// means for the hours ahead. Every figure is a projection of the usage record
// the broker writes; nothing here is sensed or computed a second time.
type UsageOutput struct {
	ObservedAt string `json:"observed_at"`
	Since      string `json:"since"`
	QuietHours string `json:"quiet_hours"`
	// Zone and UTCOffsetSeconds are the host's local time at ObservedAt. The
	// week grid and the quiet hours are in host local time, so a reader in
	// another zone needs them to mark the current hour.
	Zone             string           `json:"zone"`
	UTCOffsetSeconds int              `json:"utc_offset_seconds"`
	Pools            []PoolUsage      `json:"pools"`
	Admissions       []AdmissionUsage `json:"admissions"`
}

// PoolUsage is one pool's record.
type PoolUsage struct {
	Pool string `json:"pool"`
	// ResourceKind is vram, ram or cpu; GPUIndex names the device for vram.
	ResourceKind string `json:"resource_kind"`
	GPUIndex     *int   `json:"gpu_index,omitempty"`
	Total        int64  `json:"total"`
	// Now is the pool as admission counts it at this moment. It is absent when
	// the host could not be sensed.
	Now *PoolNow `json:"now,omitempty"`
	// Hours is how many clock hours the record holds for this pool.
	Hours int `json:"hours"`
	// LastHour is the most recent recorded hour.
	LastHour *HourUsage `json:"last_hour,omitempty"`
	// RecentHours omits unsampled slots in the current and previous 23 UTC hours.
	RecentHours []HourUsage `json:"recent_hours,omitempty"`
	// Week is the highest firm use seen in each local hour of the week, as a
	// percentage of the pool: Week[weekday][hour], Sunday first. -1 marks an
	// hour with no history.
	Week [7][24]int `json:"week"`
	// Ahead is the forecast for each of the next 24 hours, starting with the
	// current hour. Known is false where the record has no history.
	Ahead []ForecastHour `json:"ahead"`
	// PeakUsedPct and MeanUsedPct summarise occupied capacity over the history.
	PeakUsedPct int `json:"peak_used_pct"`
	MeanUsedPct int `json:"mean_used_pct"`
}

// PoolNow is one pool at this moment, in admission's terms.
type PoolNow struct {
	Measured *int64 `json:"measured,omitempty"`
	// Used is occupied capacity: what sensing shows plus what live claims hold
	// that it does not show.
	Used int64 `json:"used"`
	// Firm is Used without what gives way to deferred work.
	Firm int64 `json:"firm"`
	// Held is the sum of live grants.
	Held    int64 `json:"held"`
	Free    int64 `json:"free"`
	Reserve int64 `json:"reserve"`
}

// HourUsage is one recorded hour.
type HourUsage struct {
	Total    int64  `json:"total"`
	Hour     string `json:"hour"`
	Samples  int64  `json:"samples"`
	UsedPeak int64  `json:"used_peak"`
	UsedMean int64  `json:"used_mean"`
	FirmPeak int64  `json:"firm_peak"`
	HeldPeak int64  `json:"held_peak"`
}

// ForecastHour is the expected firm use of one upcoming hour.
type ForecastHour struct {
	Hour  string `json:"hour"`
	Known bool   `json:"known"`
	Firm  int64  `json:"firm"`
	// Room is the pool's total less the forecast: what deferred work can count
	// on in that hour.
	Room int64 `json:"room"`
}

// AdmissionUsage is how one owner family's requests were answered.
type AdmissionUsage struct {
	Owner   string `json:"owner"`
	Pool    string `json:"pool"`
	Tier    string `json:"tier"`
	Granted int64  `json:"granted"`
	Queued  int64  `json:"queued"`
	Denied  int64  `json:"denied"`
	// DeniedBy splits the denials by reason: pressured (the host was stalling
	// on memory), insufficient (it did not fit), unsensed, unsized.
	DeniedBy map[string]int64 `json:"denied_by,omitempty"`
	// AmountSum is everything the family asked of the pool, in the pool's unit.
	AmountSum int64 `json:"amount_sum"`
}

// Usage reports the usage record.
func (s Service) Usage(ctx context.Context, req UsageRequest) (UsageOutput, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return UsageOutput{}, err
	}
	defer store.Close()
	usage, ok := store.(engine.UsageRepository)
	if !ok {
		return UsageOutput{}, fmt.Errorf("capacity store does not keep a usage record")
	}
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return UsageOutput{}, err
	}
	now := s.now()
	since := now.Add(-policy.UsageRetention)
	if req.Days > 0 {
		since = now.Add(-time.Duration(req.Days) * 24 * time.Hour)
	}
	hours, err := usage.ListUsage(ctx, since)
	if err != nil {
		return UsageOutput{}, err
	}
	counts, err := usage.ListAdmissions(ctx, since)
	if err != nil {
		return UsageOutput{}, err
	}
	zone, offset := now.Local().Zone()
	out := UsageOutput{
		ObservedAt: now.Format(time.RFC3339), Since: since.Format(time.RFC3339), QuietHours: policy.QuietHours,
		Zone: zone, UTCOffsetSeconds: offset,
		Pools: poolUsage(hours, req.Pool, now), Admissions: admissionUsage(counts, req.Pool),
	}
	// The present reading uses the same sampler the record is written with. A
	// host that cannot be sensed leaves it out; the history still stands.
	if snapshot, err := s.source().Snapshot(ctx); err == nil {
		if ledger, err := store.ListClaims(ctx, engine.ClaimFilter{Statuses: engine.ActiveClaimStatuses()}); err == nil {
			at := s.now()
			if req.Pool == "" || req.Pool == engine.ResourceKindVRAM {
				ledger = engine.ProjectGPUUsage(ctx, ledger, snapshot, s.attributor(), at)
			}
			out.Pools = withPresent(out.Pools, engine.SampleUsage(snapshot, ledger, policy, at), req.Pool)
		}
	}
	return out, nil
}

func poolMatches(pool kernel.Pool, prefix string) bool {
	return prefix == "" || len(pool) >= len(prefix) && string(pool[:len(prefix)]) == prefix
}

func percent(part, total int64) int {
	if total <= 0 {
		return 0
	}
	return int(min(part*100/total, 100))
}

func poolUsage(hours []engine.UsageHour, prefix string, now time.Time) []PoolUsage {
	byPool := map[kernel.Pool][]engine.UsageHour{}
	for _, hour := range hours {
		if poolMatches(hour.Pool, prefix) {
			byPool[hour.Pool] = append(byPool[hour.Pool], hour)
		}
	}
	pools := make([]kernel.Pool, 0, len(byPool))
	for pool := range byPool {
		pools = append(pools, pool)
	}
	sort.Slice(pools, func(i, j int) bool { return pools[i] < pools[j] })
	profiles := engine.Profiles(hours)
	out := make([]PoolUsage, 0, len(pools))
	for _, pool := range pools {
		recorded := byPool[pool]
		last := recorded[len(recorded)-1]
		kind, gpuIndex := engine.PoolIdentity(pool)
		project := func(h engine.UsageHour) HourUsage {
			return HourUsage{Hour: h.Hour.UTC().Format(time.RFC3339), Total: h.Total, Samples: h.Samples, UsedPeak: h.UsedPeak, UsedMean: h.UsedMean, FirmPeak: h.FirmPeak, HeldPeak: h.HeldPeak}
		}
		latest := project(last)
		usage := PoolUsage{Pool: string(pool), ResourceKind: kind, GPUIndex: gpuIndex, Total: last.Total, Hours: len(recorded), LastHour: &latest}
		end := now.UTC().Truncate(time.Hour)
		start := end.Add(-23 * time.Hour)
		for day := range usage.Week {
			for hour := range usage.Week[day] {
				usage.Week[day][hour] = -1
			}
		}
		var meanSum float64
		var knownHours int
		for _, hour := range recorded {
			if hour.Samples > 0 && !hour.Hour.Before(start) && !hour.Hour.After(end) {
				usage.RecentHours = append(usage.RecentHours, project(hour))
			}
			if hour.Total <= 0 || hour.Samples <= 0 {
				continue
			}
			local := hour.Hour.Local()
			cell := &usage.Week[int(local.Weekday())][local.Hour()]
			*cell = max(*cell, percent(hour.Firm(), hour.Total))
			usage.PeakUsedPct = max(usage.PeakUsedPct, percent(hour.UsedPeak, hour.Total))
			// Weight each hour equally, keeping fractional percentages until the final conversion.
			meanSum += 100 * float64(min(hour.UsedMean, hour.Total)) / float64(hour.Total)
			knownHours++
		}
		if knownHours > 0 {
			usage.MeanUsedPct = int(meanSum / float64(knownHours))
		}
		profile := profiles[pool]
		for i := 0; i < 24; i++ {
			at := now.Truncate(time.Hour).Add(time.Duration(i) * time.Hour)
			firm, known := profile.Expect([]int{kernel.Slot(at)})
			ahead := ForecastHour{Hour: at.Format(time.RFC3339), Known: known}
			if known {
				ahead.Firm, ahead.Room = firm, max(last.Total-firm, 0)
			}
			usage.Ahead = append(usage.Ahead, ahead)
		}
		out = append(out, usage)
	}
	return out
}

// withPresent attaches each pool's present reading, adding a pool the record
// has not seen yet.
func withPresent(pools []PoolUsage, samples []engine.UsageSample, prefix string) []PoolUsage {
	for _, sample := range samples {
		if !poolMatches(sample.Pool, prefix) {
			continue
		}
		present := &PoolNow{Measured: sample.Measured, Used: sample.Used, Firm: sample.Firm, Held: sample.Held, Reserve: sample.Reserve, Free: max(sample.Total-sample.Reserve-sample.Used, 0)}
		found := false
		for i := range pools {
			if pools[i].Pool == string(sample.Pool) {
				pools[i].Now, pools[i].Total, found = present, sample.Total, true
			}
		}
		if !found {
			kind, gpuIndex := engine.PoolIdentity(sample.Pool)
			fresh := PoolUsage{Pool: string(sample.Pool), ResourceKind: kind, GPUIndex: gpuIndex, Total: sample.Total, Now: present}
			for day := range fresh.Week {
				for hour := range fresh.Week[day] {
					fresh.Week[day][hour] = -1
				}
			}
			pools = append(pools, fresh)
		}
	}
	sort.Slice(pools, func(i, j int) bool { return pools[i].Pool < pools[j].Pool })
	return pools
}

func admissionUsage(counts []engine.AdmissionCount, prefix string) []AdmissionUsage {
	type key struct{ owner, pool, tier string }
	byKey := map[key]*AdmissionUsage{}
	for _, count := range counts {
		if !poolMatches(count.Pool, prefix) {
			continue
		}
		k := key{count.Owner, string(count.Pool), count.Tier}
		row, ok := byKey[k]
		if !ok {
			row = &AdmissionUsage{Owner: count.Owner, Pool: string(count.Pool), Tier: count.Tier}
			byKey[k] = row
		}
		kind, refusal, _ := strings.Cut(count.Verdict, ":")
		switch kind {
		case engine.VerdictGrant, engine.VerdictDegrade:
			row.Granted += count.Count
		case engine.VerdictQueue:
			row.Queued += count.Count
		default:
			row.Denied += count.Count
			if refusal != "" {
				if row.DeniedBy == nil {
					row.DeniedBy = map[string]int64{}
				}
				row.DeniedBy[refusal] += count.Count
			}
		}
		row.AmountSum += count.AmountSum
	}
	out := make([]AdmissionUsage, 0, len(byKey))
	for _, row := range byKey {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ta, tb := a.Granted+a.Queued+a.Denied, b.Granted+b.Queued+b.Denied; ta != tb {
			return ta > tb
		}
		if a.Owner != b.Owner {
			return a.Owner < b.Owner
		}
		if a.Pool != b.Pool {
			return a.Pool < b.Pool
		}
		return a.Tier < b.Tier
	})
	return out
}
