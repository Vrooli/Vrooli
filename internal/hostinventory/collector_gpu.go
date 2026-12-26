package hostinventory

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func (c Collector) collectNvidiaGPUProcesses(ctx context.Context, snap *Snapshot, observedAt time.Time) {
	snap.GPUProcesses = nil
	delete(snap.FieldProvenance, "gpu_processes")
	snap.ProbeStatuses["nvidia_gpu_processes"] = "failed"
	args := []string{"pmon", "-s", "m", "-c", "1"}
	if c.GOOS != "linux" {
		// NVIDIA's process monitor covers compute and graphics processes on
		// supported Linux GPUs. Keep a best-effort compute-only view elsewhere,
		// but never label it complete because graphics consumers are omitted.
		args = []string{"--query-compute-apps=pid,process_name,used_memory,gpu_uuid", "--format=csv,noheader,nounits"}
	}
	out, err := c.Commands.Run(ctx, "nvidia-smi", args...)
	if err != nil && strings.Contains(string(out), "No running processes found") {
		if c.GOOS == "linux" {
			out = []byte("# gpu pid type fb ccpm command\nNo running processes found\n")
		} else {
			out = nil
		}
		err = nil
	}
	if err != nil {
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("nvidia-smi GPU process inventory: %v", err))
		snap.ProbeStatuses["nvidia_gpu_processes"] = scenarioruntime.StatusFailed
		return
	}
	processObservedAt := observedAt
	if c.Clock != nil {
		// The process query can finish long after collection began. Residency
		// transitions compare this witness with claim heartbeats, so timestamp
		// the process snapshot when its probe completed instead of reusing the
		// host inventory's earlier start time.
		processObservedAt = c.Clock.Now()
	}
	var processes []GPUProcess
	var warnings []string
	if c.GOOS == "linux" {
		processes, warnings, err = ParseNvidiaPmonMemory(string(out))
	} else {
		processes, warnings, err = ParseNvidiaComputeAppsCSV(string(out))
		warnings = append(warnings, "compute-only process inventory omits graphics consumers")
	}
	if err != nil {
		snap.Warnings = append(snap.Warnings, err.Error())
		snap.ProbeStatuses["nvidia_gpu_processes"] = scenarioruntime.StatusFailed
		return
	}
	if c.GOOS == "linux" {
		knownGPU := map[int]string{}
		for _, gpu := range snap.GPUs {
			knownGPU[gpu.Index] = gpu.UUID
		}
		for i, process := range processes {
			if uuid, ok := knownGPU[process.GPUIndex]; ok {
				processes[i].GPUUUID = uuid
			} else {
				warnings = append(warnings, fmt.Sprintf("pmon process pid %d references unknown gpu index %d", process.PID, process.GPUIndex))
			}
		}
	}
	snap.GPUProcesses = append(snap.GPUProcesses, processes...)
	snap.Warnings = append(snap.Warnings, warnings...)
	snap.ProbeStatuses["nvidia_gpu_processes"] = "ok"
	if len(warnings) > 0 {
		snap.ProbeStatuses["nvidia_gpu_processes"] = "incomplete"
	}
	snap.FieldProvenance["gpu_processes"] = Provenance{
		SourceKind: SourceKindCommand,
		Source:     "nvidia-smi",
		ObservedAt: processObservedAt,
		Confidence: "high",
		Command:    "nvidia-smi " + strings.Join(args, " "),
	}
}

func (c Collector) collectDockerGPU(ctx context.Context, snap *Snapshot, observedAt time.Time) {
	path, err := c.Commands.LookPath("docker")
	snap.RuntimeTools["docker"] = Tool{Present: err == nil, Path: path}
	if err != nil {
		snap.ProbeStatuses["docker_gpu"] = "docker_not_present"
		return
	}
	out, err := c.Commands.Run(ctx, "docker", "info")
	if err != nil {
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("docker info: %v", err))
		snap.ProbeStatuses["docker_gpu"] = scenarioruntime.StatusFailed
		return
	}
	snap.DockerGPU.NvidiaRuntime = DockerInfoHasNvidiaRuntime(string(out))
	snap.ProbeStatuses["docker_gpu"] = "ok"
	snap.FieldProvenance["docker_gpu.nvidia_runtime"] = Provenance{
		SourceKind: SourceKindCommand,
		Source:     "docker info",
		ObservedAt: observedAt,
		Confidence: "medium",
		Command:    "docker info",
	}
}

func (c Collector) collectDarwinGPUs(ctx context.Context, snap *Snapshot, observedAt time.Time) {
	if hostreqspec.PlatformFromGOOS(snap.OS) != hostreqspec.PlatformMacOS {
		return
	}
	projectNativeGraphics(snap)
	path, err := c.Commands.LookPath("system_profiler")
	snap.RuntimeTools["system_profiler"] = Tool{Present: err == nil, Path: path}
	if err != nil {
		snap.ProbeStatuses["darwin_gpu"] = collectorToolNotPresent
		return
	}
	out, err := c.Commands.Run(ctx, "system_profiler", "SPDisplaysDataType")
	if err != nil {
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("system_profiler SPDisplaysDataType: %v", err))
		snap.ProbeStatuses["darwin_gpu"] = scenarioruntime.StatusFailed
		return
	}
	metadata := ParseSystemProfilerGPUs(string(out))
	// Display metadata may enrich only a device already observed by IORegistry.
	// With several adapters, only unique exact model matches are safe; ordering
	// is not identity. Unknown memory remains unknown.
	for _, info := range metadata {
		modelCount := 0
		for _, candidate := range metadata {
			if strings.EqualFold(candidate.Name, info.Name) {
				modelCount++
			}
		}
		if modelCount != 1 {
			continue
		}
		match := -1
		for i, gpu := range snap.GPUs {
			if gpu.Source != SourceNativeDevice {
				continue
			}
			if (snap.ProbeStatuses["device_tree"] == "ok" && len(metadata) == 1 && len(snap.GPUs) == 1) || strings.EqualFold(gpu.Name, info.Name) {
				if match >= 0 {
					match = -1
					break
				}
				match = i
			}
		}
		if match < 0 {
			continue
		}
		snap.GPUs[match].Name = info.Name
		snap.GPUs[match].MetalSupported = info.MetalSupported
	}
	snap.ProbeStatuses["darwin_gpu"] = snap.ProbeStatuses["device_tree"]
	snap.FieldProvenance["gpus.darwin"] = Provenance{
		SourceKind: SourceKindCommand, Source: "system_profiler metadata over native identity",
		ObservedAt: observedAt, Confidence: "medium", Command: "system_profiler SPDisplaysDataType",
	}
}

// collectWindowsGPUs projects the native identity inventory; optional WMIC is
// never a prerequisite for seeing an adapter. Vendor telemetry enriches it separately.
func (c Collector) collectWindowsGPUs(ctx context.Context, snap *Snapshot, observedAt time.Time) {
	if hostreqspec.PlatformFromGOOS(snap.OS) == hostreqspec.PlatformWindows {
		projectNativeGraphics(snap)
		snap.ProbeStatuses["windows_gpu"] = snap.ProbeStatuses["device_tree"]
	}
}
