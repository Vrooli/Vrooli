package capacity

import (
	"context"
	"fmt"
	"time"

	engine "github.com/vrooli/vrooli/internal/capacity"
)

// JobDemand is incremental batch capacity. It cannot identify an existing
// owner, discount an existing claim or authorize a reclaim.
type JobDemand struct {
	DurationMinutes                    int32
	CPUMillis, MemoryMiB, GPUMemoryMiB int32
	GPUIndex                           *int32
}

type JobFit struct {
	Windows         []engine.JobWindow
	ForecastWarning string
	ObservedAt      time.Time
	Fits            bool
	Decisions       []PoolDecision
}

type PoolDecision struct {
	ResourceKind string
	Verdict      engine.Verdict
}

// CheckJobFit asks about distinct pools against one observation and ledger
// read. Unlike an admission it performs no sweep, reclaim or reservation.
func (s Service) CheckJobFit(ctx context.Context, demand JobDemand) (JobFit, error) {
	if demand.DurationMinutes < 0 || demand.DurationMinutes > 1440 {
		return JobFit{}, fmt.Errorf("%w: duration must be between 0 and 1440 minutes", engine.ErrInvalidClaim)
	}
	if demand.CPUMillis <= 0 || demand.MemoryMiB <= 0 {
		return JobFit{}, fmt.Errorf("%w: CPU millicores and memory MiB must both be positive", engine.ErrInvalidClaim)
	}
	if demand.GPUMemoryMiB < 0 || (demand.GPUIndex != nil) != (demand.GPUMemoryMiB > 0) || (demand.GPUIndex != nil && *demand.GPUIndex < 0) {
		return JobFit{}, fmt.Errorf("%w: specify a nonnegative GPU index and positive GPU memory together, or omit both", engine.ErrInvalidClaim)
	}
	store, err := s.openStore(ctx)
	if err != nil {
		return JobFit{}, err
	}
	defer store.Close()
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return JobFit{}, err
	}
	snapshot, err := s.source().Snapshot(ctx)
	if err != nil {
		return JobFit{}, fmt.Errorf("capacity sensing unavailable: %w", err)
	}
	now := s.now()
	ledger, err := store.ListClaims(ctx, engine.ClaimFilter{Statuses: engine.ActiveClaimStatuses()})
	if err != nil {
		return JobFit{}, err
	}
	result := JobFit{ObservedAt: now, Fits: true}
	var requests []engine.CapacityRequest
	check := func(kind string, amount int64, gpu *int) {
		request := engine.CapacityRequest{OwnerKind: engine.OwnerKindOp, OwnerID: "job-preview", ResourceKind: kind, GPUIndex: gpu, PreferredBytes: amount, FloorBytes: amount, Priority: engine.ParsePriorityTier("batch"), NoReclaim: true}
		requests = append(requests, request)
		verdict := engine.DecideUnderPressure(request, snapshot, ledger, policy, now, engine.PressureReader(s.MemoryPressure, s.Source == nil))
		result.Decisions = append(result.Decisions, PoolDecision{ResourceKind: kind, Verdict: verdict})
		result.Fits = result.Fits && verdict.Kind == engine.VerdictGrant && len(verdict.Warnings) == 0 && verdict.GrantedBytes == amount
	}
	check(engine.ResourceKindCPU, int64(demand.CPUMillis), nil)
	check(engine.ResourceKindRAM, int64(demand.MemoryMiB)<<20, nil)
	if demand.GPUIndex != nil {
		index := int(*demand.GPUIndex)
		check(engine.ResourceKindVRAM, int64(demand.GPUMemoryMiB)<<20, &index)
	}
	if demand.DurationMinutes > 0 {
		usage, ok := store.(engine.UsageRepository)
		if !ok {
			result.ForecastWarning = "This host has no usage record."
		} else if hours, err := usage.ListUsage(ctx, now.Add(-policy.UsageRetention)); err != nil {
			result.ForecastWarning = "Could not read usage history. Try again."
		} else {
			result.Windows = engine.JobWindows(snapshot, requests, hours, now, time.Duration(demand.DurationMinutes)*time.Minute)
		}
	}
	return result, nil
}
