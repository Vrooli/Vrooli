package convert

import (
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services"
)

// optionalInt32 maps an optional Go int pointer to a proto optional int32.
func optionalInt32(v *int) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

// CapacityClaimToProto converts an app claim view to the API message.
func CapacityClaimToProto(c capacityapp.ClaimView) *capacitypb.CapacityClaim {
	out := &capacitypb.CapacityClaim{
		ClaimId:        c.ClaimID,
		OwnerKind:      c.OwnerKind,
		OwnerId:        c.OwnerID,
		InstanceId:     c.InstanceID,
		ResourceKind:   c.ResourceKind,
		GpuIndex:       optionalInt32(c.GPUIndex),
		AmountBytes:    c.AmountBytes,
		PreferredBytes: c.PreferredBytes,
		FloorBytes:     c.FloorBytes,
		Priority:       int32(c.Priority),
		PriorityTier:   c.PriorityTier,
		Protected:      c.Protected,
		Status:         c.Status,
		ActivityState:  c.ActivityState,
		Generation:     c.Generation,
		CreatedAt:      c.CreatedAt,
		UpdatedAt:      c.UpdatedAt,
	}
	if c.LastActiveAt != nil {
		out.LastActiveAt = *c.LastActiveAt
	}
	out.ObservedBytes = c.ObservedBytes
	out.ObservedPeakBytes = c.ObservedPeakBytes
	out.YieldWhenIdle = c.YieldWhenIdle
	out.IdleReclaimState = c.IdleReclaimState
	out.Rung = c.Rung
	out.Basis = c.Basis
	out.DeclaredBytes = c.DeclaredBytes
	out.SizedBytes = c.SizedBytes
	out.SizingNote = c.SizingNote
	out.BasisPartial = c.BasisPartial
	return out
}

// CapacityClaimsToProto converts a claim slice to API messages.
func CapacityClaimsToProto(claims []capacityapp.ClaimView) []*capacitypb.CapacityClaim {
	out := make([]*capacitypb.CapacityClaim, 0, len(claims))
	for _, c := range claims {
		out = append(out, CapacityClaimToProto(c))
	}
	return out
}

// CapacityFindingToProto converts an engine reconciliation finding to the API message.
func CapacityFindingToProto(f engine.Finding) *capacitypb.CapacityFinding {
	pids := make([]int32, len(f.PIDs))
	for i, pid := range f.PIDs {
		pids[i] = int32(pid)
	}
	return &capacitypb.CapacityFinding{
		Class:         f.Class,
		OwnerId:       f.OwnerID,
		OwnerKind:     f.OwnerKind,
		ResourceKind:  f.ResourceKind,
		GpuIndex:      optionalInt32(f.GPUIndex),
		Pid:           int32(f.PID),
		Pids:          pids,
		ProcessName:   f.ProcessName,
		ObservedBytes: f.ObservedBytes,
		ClaimedBytes:  f.ClaimedBytes,
		ClaimId:       f.ClaimID,
		Severity:      f.Severity,
		Message:       f.Message,
	}
}

// CapacityFindingsToProto converts a finding slice to API messages.
func CapacityFindingsToProto(findings []engine.Finding) []*capacitypb.CapacityFinding {
	out := make([]*capacitypb.CapacityFinding, 0, len(findings))
	for _, f := range findings {
		out = append(out, CapacityFindingToProto(f))
	}
	return out
}

// GpuContentionToProto converts a per-GPU contention row to the API message.
func GpuContentionToProto(g services.GpuContention) *capacitypb.GpuCapacity {
	return &capacitypb.GpuCapacity{
		Index:                    int32(g.Index),
		Name:                     g.Name,
		TotalBytes:               g.TotalBytes,
		UsedBytes:                g.UsedBytes,
		FreeBytes:                g.FreeBytes,
		ClaimedBytes:             g.ClaimedBytes,
		MemoryUtilizationPercent: g.MemoryUtilizationPercent,
	}
}

// GpuContentionsToProto converts a contention slice to API messages.
func GpuContentionsToProto(gpus []services.GpuContention) []*capacitypb.GpuCapacity {
	out := make([]*capacitypb.GpuCapacity, 0, len(gpus))
	for _, g := range gpus {
		out = append(out, GpuContentionToProto(g))
	}
	return out
}

// PolicyLeversToProto converts policy entries to API messages.
func PolicyLeversToProto(entries []capacityapp.PolicyEntry) []*capacitypb.PolicyLever {
	out := make([]*capacitypb.PolicyLever, 0, len(entries))
	for _, e := range entries {
		out = append(out, &capacitypb.PolicyLever{Key: e.Key, Value: e.Value})
	}
	return out
}

// CapacityUsageToProto converts the engine's usage record to the API message.
// It copies figures only; nothing is summed or derived here.
func CapacityUsageToProto(u capacityapp.UsageOutput, includeRecent bool) *capacitypb.GetCapacityUsageResponse {
	out := &capacitypb.GetCapacityUsageResponse{
		Success:    true,
		ObservedAt: u.ObservedAt,
		Since:      u.Since,
		QuietHours: u.QuietHours,
		Zone:       u.Zone,
		// Real offsets lie within ±18 h, so the narrowing cannot overflow.
		UtcOffsetSeconds: int32(u.UTCOffsetSeconds),
		Pools:            make([]*capacitypb.PoolUsage, 0, len(u.Pools)),
		Admissions:       make([]*capacitypb.AdmissionUsage, 0, len(u.Admissions)),
	}
	for _, pool := range u.Pools {
		out.Pools = append(out.Pools, poolUsageToProto(pool, includeRecent))
	}
	for _, a := range u.Admissions {
		out.Admissions = append(out.Admissions, &capacitypb.AdmissionUsage{
			Owner: a.Owner, Pool: a.Pool, Tier: a.Tier,
			Granted: a.Granted, Queued: a.Queued, Denied: a.Denied,
			DeniedBy: a.DeniedBy, AmountSum: a.AmountSum,
		})
	}
	return out
}

func poolUsageToProto(p capacityapp.PoolUsage, includeRecent bool) *capacitypb.PoolUsage {
	out := &capacitypb.PoolUsage{
		Pool:         p.Pool,
		ResourceKind: p.ResourceKind,
		GpuIndex:     optionalInt32(p.GPUIndex),
		Total:        p.Total,
		Hours:        int32(p.Hours),
		Week:         make([]*capacitypb.WeekDay, 0, len(p.Week)),
		Ahead:        make([]*capacitypb.ForecastHour, 0, len(p.Ahead)),
		PeakUsedPct:  int32(p.PeakUsedPct),
		MeanUsedPct:  int32(p.MeanUsedPct),
	}
	if p.Now != nil {
		out.Now = &capacitypb.PoolNow{Measured: p.Now.Measured, Used: p.Now.Used, Firm: p.Now.Firm, Held: p.Now.Held, Free: p.Now.Free}
	}
	project := func(h capacityapp.HourUsage) *capacitypb.UsageHour {
		return &capacitypb.UsageHour{Hour: h.Hour, Samples: h.Samples, Total: h.Total, UsedPeak: h.UsedPeak, UsedMean: h.UsedMean, FirmPeak: h.FirmPeak, HeldPeak: h.HeldPeak}
	}
	if p.LastHour != nil {
		out.LastHour = project(*p.LastHour)
	}
	if includeRecent {
		for _, h := range p.RecentHours {
			out.RecentHours = append(out.RecentHours, project(h))
		}
	}
	for day, hours := range p.Week {
		row := &capacitypb.WeekDay{Weekday: int32(day), FirmPct: make([]int32, len(hours))}
		for hour, pct := range hours {
			row.FirmPct[hour] = int32(pct)
		}
		out.Week = append(out.Week, row)
	}
	for _, h := range p.Ahead {
		out.Ahead = append(out.Ahead, &capacitypb.ForecastHour{Hour: h.Hour, Known: h.Known, Firm: h.Firm, Room: h.Room})
	}
	return out
}

// CapacityFootprintsToProto projects the engine's footprint views; markers are
// the engine's (seed-equal, partial), never recomputed here.
func CapacityFootprintsToProto(views []capacityapp.FootprintView) *capacitypb.GetCapacityFootprintsResponse {
	out := &capacitypb.GetCapacityFootprintsResponse{Success: true, Footprints: make([]*capacitypb.CapacityFootprint, 0, len(views))}
	for _, v := range views {
		out.Footprints = append(out.Footprints, &capacitypb.CapacityFootprint{
			Resource:    v.Resource,
			Rung:        v.Rung,
			TunablesKey: v.TunablesKey,
			GpuIndex:    int32(v.GPUIndex),
			PeakBytes:   v.PeakBytes,
			Samples:     v.Samples,
			FirstSeenAt: rfc3339(v.FirstSeenAt),
			LastSeenAt:  rfc3339(v.LastSeenAt),
			Source:      v.Source,
			SeedEqual:   v.SeedEqual,
			Partial:     v.Partial,
		})
	}
	return out
}

// CapacityConsumersToProto projects the engine's consumer view. Unread figures
// stay -1, as the engine marks them; totals and leaders are the engine's.
func CapacityConsumersToProto(c capacityapp.ConsumersOutput) *capacitypb.GetCapacityConsumersResponse {
	out := &capacitypb.GetCapacityConsumersResponse{
		Success:          true,
		ObservedAt:       c.ObservedAt,
		WindowSeconds:    c.WindowSeconds,
		Sort:             c.Sort,
		Units:            int32(c.Units),
		Claiming:         int32(c.Claiming),
		TotalMemoryBytes: c.TotalMemory,
		TotalCpuMillis:   c.TotalCPU,
		TotalTasks:       c.TotalTasks,
		Consumers:        make([]*capacitypb.CapacityConsumer, 0, len(c.Consumers)),
	}
	if c.MostCPU != nil {
		out.MostCpu = consumerToProto(*c.MostCPU)
	}
	if c.MostTasks != nil {
		out.MostTasks = consumerToProto(*c.MostTasks)
	}
	for _, ranking := range c.Rankings {
		extra := &capacitypb.CapacityConsumerRanking{Sort: ranking.Sort}
		for _, row := range ranking.Consumers {
			extra.Consumers = append(extra.Consumers, consumerToProto(row))
		}
		out.Rankings = append(out.Rankings, extra)
	}
	for _, consumer := range c.Consumers {
		out.Consumers = append(out.Consumers, consumerToProto(consumer))
	}
	return out
}

func consumerToProto(c engine.Consumer) *capacitypb.CapacityConsumer {
	return &capacitypb.CapacityConsumer{
		Scope:       c.Scope,
		Kind:        c.Kind,
		Name:        c.Name,
		Instance:    c.Instance,
		Tasks:       c.Tasks,
		MemoryBytes: c.MemoryBytes,
		CacheBytes:  c.CacheBytes,
		SwapBytes:   c.SwapBytes,
		CpuMillis:   c.CPUMillis,
		Claims:      int32(c.Claims),
		Claimed:     c.Claimed,
	}
}

func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func rfc3339Ptr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return rfc3339(*t)
}

func deferredJobToProto(j capacityapp.QueueJob) *capacitypb.DeferredJob {
	return &capacitypb.DeferredJob{
		Id: j.ID, Owner: j.Owner, Series: j.Series, Kind: j.Kind, Tier: j.Tier, State: j.State,
		Hold: j.Hold, Reason: j.Reason, Due: rfc3339(j.Due), Deadline: rfc3339Ptr(j.Deadline),
		Attempts: int32(j.Attempts), MaxAttempts: int32(j.MaxAttempts),
		Demand:     deferredDemand(j.Demand),
		SelfAdmits: j.SelfAdmits, RunSeconds: j.RunSeconds, Measured: j.Measured,
		Command: j.Command, StartedAt: rfc3339Ptr(j.StartedAt),
	}
}

func deferredDemand(d sharedcapacity.Demand) *capacitypb.DeferredDemand {
	return &capacitypb.DeferredDemand{RamBytes: d.RAMBytes, CpuMilli: d.CPUMilli, VramBytes: d.VRAMBytes, GpuUuid: d.GPUUUID}
}

// QueuedJobToProto converts one job's record. The environment and the command
// stay behind: who asks about a job by its id already knows what it sent.
func QueuedJobToProto(j schedule.Job, created bool) *capacitypb.QueuedJob {
	out := &capacitypb.QueuedJob{
		Id: j.ID, Owner: j.Owner, Series: j.Series, State: string(j.State), Hold: j.Hold, Reason: j.LastReason,
		Demand: deferredDemand(j.Demand), RunSeconds: j.Estimate.Seconds,
		Due: rfc3339(j.NotBefore), StartedAt: rfc3339Ptr(j.AttemptStartedAt), CompletedAt: rfc3339Ptr(j.FinishedAt),
		LimitSeconds: j.LimitSeconds, FailureKind: string(j.FailureKind), Created: created,
	}
	if j.ExitCode != nil {
		out.ExitCode = int32(*j.ExitCode)
	}
	if j.Peak != (sharedcapacity.Demand{}) {
		out.Peak = deferredDemand(j.Peak)
	}
	return out
}

// CapacityQueueToProto converts the deferred-work queue to the API message.
func CapacityQueueToProto(q capacityapp.QueueOutput) *capacitypb.GetCapacityQueueResponse {
	out := &capacitypb.GetCapacityQueueResponse{
		Success:    true,
		ObservedAt: rfc3339(q.At),
		Waiting:    make([]*capacitypb.DeferredJob, 0, len(q.Waiting)),
		Running:    make([]*capacitypb.DeferredJob, 0, len(q.Running)),
		Finished:   make([]*capacitypb.FinishedJob, 0, len(q.Finished)),
	}
	for _, j := range q.Waiting {
		out.Waiting = append(out.Waiting, deferredJobToProto(j))
	}
	for _, j := range q.Running {
		out.Running = append(out.Running, deferredJobToProto(j))
	}
	for _, j := range q.Finished {
		out.Finished = append(out.Finished, &capacitypb.FinishedJob{
			Id: j.ID, Owner: j.Owner, Series: j.Series, State: j.State, Reason: j.Reason,
			CompletedAt: rfc3339Ptr(j.FinishedAt), Attempts: int32(j.Attempts), Ran: j.Ran,
			EstimatedSeconds: j.EstimatedSeconds, ActualSeconds: j.ActualSeconds,
		})
	}
	return out
}
