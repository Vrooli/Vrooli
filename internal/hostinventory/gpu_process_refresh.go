package hostinventory

import (
	"context"
	"fmt"
	"maps"
	"math"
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
var nvidiaMemoryUsedArgs = []string{"--query-gpu=index,uuid,memory.used,memory.free", "--format=csv,noheader,nounits"}

// refreshNvidiaGPUMemoryUsed replaces each GPU's cached memory-in-use with a
// current reading. The cached host facts can be minutes old, and capacity
// admission must not count memory a model released in the meantime, nor miss
// memory one has just taken. A failed or partial reading keeps the cached
// value for diagnostics only. MeasuredVRAM rejects an unwitnessed counter.
func (c Collector) refreshNvidiaGPUMemoryUsed(ctx context.Context, snap *Snapshot) {
	// Invalidate old witnesses before reading, including on an early error.
	delete(snap.FieldProvenance, "gpu_memory_used")
	snap.GPUs = slices.Clone(snap.GPUs)
	for i := range snap.GPUs {
		if g := &snap.GPUs[i]; g.Source == SourceNvidiaSMI && g.VRAMUsedStatus == "measured" {
			g.VRAMUsedStatus = "unavailable"
			g.VRAMReservedBytes = 0
		}
	}
	out, err := c.Commands.Run(ctx, "nvidia-smi", nvidiaMemoryUsedArgs...)
	if err != nil {
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("nvidia-smi GPU memory refresh: %v; cached reading is diagnostic only", err))
		return
	}
	// Reading used and free together protects driver memory that belongs
	// to neither number. An index alone cannot identify a replaced device.
	type counters struct {
		uuid       string
		used, free uint64
	}
	readings := map[int]counters{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Split(line, ",")
		gpu, indexErr := strconv.Atoi(strings.TrimSpace(fields[0]))
		if indexErr != nil || gpu < 0 {
			continue
		}
		_, duplicate := readings[gpu]
		readings[gpu] = counters{}
		if duplicate || len(fields) != 4 {
			continue
		}
		used, usedErr := strconv.ParseUint(strings.TrimSpace(fields[2]), 10, 64)
		free, freeErr := strconv.ParseUint(strings.TrimSpace(fields[3]), 10, 64)
		if usedErr != nil || freeErr != nil || max(used, free) > math.MaxInt64>>20 {
			continue
		}
		readings[gpu] = counters{strings.TrimSpace(fields[1]), used << 20, free << 20}
	}
	refreshed := 0
	for i := range snap.GPUs {
		g := &snap.GPUs[i]
		if g.Source != SourceNvidiaSMI {
			continue
		}
		r := readings[g.Index]
		if r.uuid == "" || (g.UUID != "" && g.UUID != r.uuid) || r.used > g.VRAMBytes || r.free > g.VRAMBytes {
			snap.Warnings = append(snap.Warnings, fmt.Sprintf("nvidia-smi GPU memory refresh has no valid reading for gpu %d. Cached counters are diagnostic only", g.Index))
			continue
		}
		g.VRAMUsedBytes, g.VRAMUsedStatus = r.used, "measured"
		// Whole MiB rounding may put used + free just above total.
		g.VRAMReservedBytes = g.VRAMBytes - min(g.VRAMBytes, r.used+r.free)
		refreshed++
	}
	if refreshed > 0 {
		snap.FieldProvenance["gpu_memory_used"] = Provenance{
			SourceKind: SourceKindCommand, Source: "nvidia-smi", ObservedAt: c.Clock.Now(), Confidence: "high",
			Command: "nvidia-smi " + strings.Join(nvidiaMemoryUsedArgs, " "),
		}
	}
}
