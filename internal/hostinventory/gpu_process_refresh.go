package hostinventory

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/tuning"
)

// RefreshNvidiaGPUProcesses observes current GPU process occupancy while
// reusing the host's stable GPU identities and tool inventory. Unlike Collect,
// this deliberately bypasses the host-facts cache for process rows.
func RefreshNvidiaGPUProcesses(ctx context.Context, snapshot Snapshot) (Snapshot, error) {
	return SystemCollector().RefreshNvidiaGPUProcesses(ctx, snapshot)
}

// RefreshNvidiaGPUProcesses reuses stable inventory but observes current
// occupancy: the process list and each GPU's memory in use. It does not write
// the shared hardware cache or run unrelated probes.
// NVIDIA is currently the collector that populates GPUProcesses; other backends
// retain their existing observation contract when the NVIDIA tool is absent.
func (c Collector) RefreshNvidiaGPUProcesses(ctx context.Context, snapshot Snapshot) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if !snapshot.HasVendorTool(ToolNvidiaSMI) {
		return snapshot, nil
	}
	c = c.withDefaults()
	snapshot.ProbeStatuses = maps.Clone(snapshot.ProbeStatuses)
	if snapshot.ProbeStatuses == nil {
		snapshot.ProbeStatuses = map[string]string{}
	}
	snapshot.FieldProvenance = maps.Clone(snapshot.FieldProvenance)
	if snapshot.FieldProvenance == nil {
		snapshot.FieldProvenance = map[string]Provenance{}
	}
	snapshot.Warnings = append([]string(nil), snapshot.Warnings...)
	probeCtx, cancel := context.WithTimeout(ctx, tuning.ServiceHealthTimeout())
	defer cancel()
	c.collectNvidiaGPUProcesses(probeCtx, &snapshot, c.Clock.Now())
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	c.refreshNvidiaGPUMemoryUsed(probeCtx, &snapshot)
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	// Probe failure/incomplete rows stay explicit in the snapshot; placement
	// reports unknown rather than turning missing data into zero occupancy.
	return snapshot, nil
}

// nvidiaMemoryUsedArgs asks only for what changes between cached readings.
var nvidiaMemoryUsedArgs = []string{"--query-gpu=index,memory.used", "--format=csv,noheader,nounits"}

// refreshNvidiaGPUMemoryUsed replaces each GPU's cached memory-in-use with a
// current reading. The cached host facts can be minutes old, and capacity
// admission must not count memory a model released in the meantime, nor miss
// memory one has just taken. A failed or partial reading keeps the cached
// value for the GPUs it did not cover and says so; it never reads as zero.
func (c Collector) refreshNvidiaGPUMemoryUsed(ctx context.Context, snap *Snapshot) {
	out, err := c.Commands.Run(ctx, "nvidia-smi", nvidiaMemoryUsedArgs...)
	if err != nil {
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("nvidia-smi GPU memory refresh: %v; using the cached reading", err))
		return
	}
	used := map[int]uint64{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		index, mib, ok := strings.Cut(line, ",")
		if !ok {
			continue
		}
		gpu, indexErr := strconv.Atoi(strings.TrimSpace(index))
		megabytes, usedErr := strconv.ParseUint(strings.TrimSpace(mib), 10, 64)
		if indexErr != nil || usedErr != nil {
			continue
		}
		used[gpu] = megabytes * 1024 * 1024
	}
	// The GPU slice belongs to the cached facts; refresh a copy.
	gpus := slices.Clone(snap.GPUs)
	refreshed := 0
	for i := range gpus {
		if gpus[i].Source != SourceNvidiaSMI {
			continue
		}
		bytes, ok := used[gpus[i].Index]
		if !ok {
			snap.Warnings = append(snap.Warnings, fmt.Sprintf("nvidia-smi GPU memory refresh did not report gpu %d; using the cached reading", gpus[i].Index))
			continue
		}
		gpus[i].VRAMUsedBytes, gpus[i].VRAMUsedStatus = bytes, "measured"
		refreshed++
	}
	snap.GPUs = gpus
	if refreshed > 0 {
		snap.FieldProvenance["gpu_memory_used"] = Provenance{
			SourceKind: SourceKindCommand, Source: "nvidia-smi", ObservedAt: c.Clock.Now(), Confidence: "high",
			Command: "nvidia-smi " + strings.Join(nvidiaMemoryUsedArgs, " "),
		}
	}
}
