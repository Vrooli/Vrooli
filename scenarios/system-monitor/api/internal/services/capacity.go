package services

import (
	"context"
	"fmt"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
)

// capacityApp is the slice of the platform capacity application service this
// scenario depends on. It is an interface so tests inject a fake and the
// handler never opens the real ledger or shells out to nvidia-smi.
type capacityApp interface {
	List(ctx context.Context, req capacityapp.ListRequest) (capacityapp.ListOutput, error)
	Reconcile(ctx context.Context) (capacityapp.ReconcileOutput, error)
	PolicyGet(ctx context.Context, key string) (capacityapp.PolicyOutput, error)
	PolicySet(ctx context.Context, key, value string) (capacityapp.PolicyOutput, error)
	Usage(ctx context.Context, req capacityapp.UsageRequest) (capacityapp.UsageOutput, error)
	Queue(ctx context.Context, home string) (capacityapp.QueueOutput, error)
	Footprint(ctx context.Context, req capacityapp.FootprintRequest) (capacityapp.FootprintOutput, error)
	CheckJobFit(context.Context, capacityapp.JobDemand) (capacityapp.JobFit, error)
	Consumers(ctx context.Context, req capacityapp.ConsumersRequest) (capacityapp.ConsumersOutput, error)
}

// CapacityService is system-monitor's read/governance adapter over the platform
// `internal/capacity` ledger. It reads the ledger (active claims, reconciliation
// findings, policy) and the live host inventory (per-GPU contention) and mutates
// only policy. Dependency direction is strictly system-monitor -> capacity.
type CapacityService struct {
	app     capacityApp
	collect func(ctx context.Context) (hostinventory.Snapshot, error)
}

// NewCapacityService constructs the production capacity service backed by the
// real ledger (default SQLite store) and live host inventory.
func NewCapacityService() *CapacityService {
	return &CapacityService{
		app:     capacityapp.Service{},
		collect: hostinventory.Collect,
	}
}

// NewCapacityServiceWith constructs a capacity service with injected seams (tests).
func NewCapacityServiceWith(app capacityApp, collect func(ctx context.Context) (hostinventory.Snapshot, error)) *CapacityService {
	return &CapacityService{app: app, collect: collect}
}

// GpuContention is the per-GPU contention picture. Total and used are what the
// device reports. Free and claimed are the broker's own figures: free is what
// admission would grant from (total less occupied, where occupied also counts
// what live claims hold and have not loaded yet), and claimed is what live
// claims hold. Nothing here is computed a second time.
type GpuContention struct {
	Index                    int
	Name                     string
	TotalBytes               *int64
	UsedBytes                *int64
	FreeBytes                *int64
	ClaimedBytes             *int64
	MemoryUtilizationPercent *float64
}

// CapacityOverview is the dashboard payload: per-GPU contention, the active
// claim table, and any sensing warnings (never silently dropped).
type CapacityOverview struct {
	GPUs             []GpuContention
	Claims           []capacityapp.ClaimView
	SensingAvailable bool
	Warnings         []string
}

// Overview combines a live host-inventory snapshot with the active claim ledger
// into the per-GPU contention picture plus the claim table.
func (s *CapacityService) Overview(ctx context.Context) (CapacityOverview, error) {
	listed, err := s.app.List(ctx, capacityapp.ListRequest{ActiveOnly: true})
	if err != nil {
		return CapacityOverview{}, err
	}

	out := CapacityOverview{Claims: listed.Claims}

	snapshot, snapErr := s.collect(ctx)
	if snapErr != nil {
		// Sensing failure is not fatal — the claim table still renders. Surface
		// the failure honestly as a warning rather than dropping it.
		out.SensingAvailable = false
		out.Warnings = append(out.Warnings, "capacity sensing unavailable: "+snapErr.Error())
		return out, nil
	}

	out.SensingAvailable = snapshot.RuntimeTools["nvidia-smi"].Present
	out.Warnings = append(out.Warnings, snapshot.Warnings...)
	if snapshot.ProbeStatuses["nvidia_gpu"] == "not_present" {
		out.Warnings = append(out.Warnings, "nvidia-smi binary not found")
	}

	// Occupancy comes from the broker, read with the sampler its usage record
	// is written with. If that reading is unavailable the card shows the
	// device figures alone and says so.
	occupancy := map[int]capacityapp.PoolUsage{}
	if usage, usageErr := s.app.Usage(ctx, capacityapp.UsageRequest{Pool: engine.ResourceKindVRAM}); usageErr != nil {
		out.Warnings = append(out.Warnings, "broker occupancy unavailable: "+usageErr.Error())
	} else {
		for _, pool := range usage.Pools {
			if pool.GPUIndex != nil && pool.Now != nil {
				occupancy[*pool.GPUIndex] = pool
			}
		}
	}
	out.GPUs = make([]GpuContention, 0, len(snapshot.GPUs))
	for _, gpu := range snapshot.GPUs {
		contention := GpuContention{Index: gpu.Index, Name: gpu.Name}
		contention.TotalBytes, contention.UsedBytes = gpu.MeasuredVRAM()
		if gpu.MemoryUtilizationStatus == "measured" {
			contention.MemoryUtilizationPercent = &gpu.MemoryUtilizationPercent
		}
		if pool, ok := occupancy[gpu.Index]; ok {
			// Keep the bytes in one sampling interval. A separately cached
			// inventory reading can predate admission by several seconds.
			now := pool.Now
			contention.TotalBytes, contention.UsedBytes = &pool.Total, now.Measured
			contention.FreeBytes, contention.ClaimedBytes = &now.Free, &now.Held
		} else {
			out.Warnings = append(out.Warnings, fmt.Sprintf("gpu %d: the broker has no current reading; free and claimed are not shown", gpu.Index))
		}
		out.GPUs = append(out.GPUs, contention)
	}
	return out, nil
}

// Usage returns the broker's usage record: each pool now, by local hour of the
// week, the next 24 hours, and how admission requests were answered. pool is
// a kind prefix ("", "vram", "ram", "cpu"); days zero reads all history kept.
// Every figure is the engine's; this adapter only forwards the request.
func (s *CapacityService) Usage(ctx context.Context, pool string, days int) (capacityapp.UsageOutput, error) {
	return s.app.Usage(ctx, capacityapp.UsageRequest{Pool: pool, Days: days})
}

// Queue returns the host's deferred-work queue for the invoking user's
// runtime home: what waits and why, what runs, and what finished recently.
func (s *CapacityService) Queue(ctx context.Context) (capacityapp.QueueOutput, error) {
	return s.app.Queue(ctx, "")
}

// Footprints lists the measured footprints sizing reads, optionally for one
// resource. It only reads: the engine's reset action is not reachable here.
func (s *CapacityService) Footprints(ctx context.Context, resource string) ([]capacityapp.FootprintView, error) {
	out, err := s.app.Footprint(ctx, capacityapp.FootprintRequest{Action: "list", Resource: resource})
	if err != nil {
		return nil, err
	}
	return out.Footprints, nil
}

// Consumers returns who is using the machine: every unit of the host with its
// memory, CPU and threads beside what its claims reserve. order is one of the
// engine's orderings (memory when empty); limit keeps the first that many
// units (all when zero). CPU is measured over the engine's default window.
// Every figure is the engine's; this adapter only forwards the request.
func (s *CapacityService) Consumers(ctx context.Context, req capacityapp.ConsumersRequest) (capacityapp.ConsumersOutput, error) {
	return s.app.Consumers(ctx, req)
}

// ListClaims returns claims, optionally filtered to one owner / active only.
func (s *CapacityService) ListClaims(ctx context.Context, ownerID string, activeOnly bool) ([]capacityapp.ClaimView, error) {
	out, err := s.app.List(ctx, capacityapp.ListRequest{OwnerID: ownerID, ActiveOnly: activeOnly})
	if err != nil {
		return nil, err
	}
	return out.Claims, nil
}

// Reconcile classifies observed GPU consumers against the ledger.
func (s *CapacityService) Reconcile(ctx context.Context) ([]engine.Finding, error) {
	out, err := s.app.Reconcile(ctx)
	if err != nil {
		return nil, err
	}
	return out.Findings, nil
}

// Policy returns all tunable policy levers.
func (s *CapacityService) Policy(ctx context.Context) ([]capacityapp.PolicyEntry, error) {
	out, err := s.app.PolicyGet(ctx, "")
	if err != nil {
		return nil, err
	}
	return out.Entries, nil
}

// SetPolicy validates and persists one lever, returning the full policy.
func (s *CapacityService) SetPolicy(ctx context.Context, key, value string) ([]capacityapp.PolicyEntry, error) {
	out, err := s.app.PolicySet(ctx, key, value)
	if err != nil {
		return nil, err
	}
	return out.Entries, nil
}

func (s *CapacityService) CheckJobFit(ctx context.Context, demand capacityapp.JobDemand) (capacityapp.JobFit, error) {
	return s.app.CheckJobFit(ctx, demand)
}
