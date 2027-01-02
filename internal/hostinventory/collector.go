package hostinventory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/clock"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/envkit-go"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/shell"
)

const (
	collectorNoDevices      = "no_devices"
	collectorUnsupported    = "unsupported"
	collectorToolNotPresent = "tool_not_present"
)

type CommandRunner = shell.Runner

type EnvironmentCommandRunner interface {
	RunWithEnv(ctx context.Context, env []string, name string, args ...string) ([]byte, error)
}

type FileReader interface {
	ReadFile(name string) ([]byte, error)
}

type EnvReader interface {
	Getenv(key string) string
}

type Collector struct {
	Commands CommandRunner
	Files    FileReader
	Env      EnvReader
	Clock    clock.Clock
	GOOS     string
	GOARCH   string
	CPUCount func() int
	// NativeMemory supplies physical memory counters for Windows fixtures.
	NativeMemory func() (HostMemory, error)
	// NativeDevices injects the shared Windows/macOS identity adapter for fixtures.
	NativeDevices func(context.Context, CommandRunner) NativeDeviceObservation
	// DeviceRoots overrides the filesystem locations device-tree enumeration
	// reads. The zero value means the live host.
	DeviceRoots DeviceRoots
}

type (
	osCommandRunner struct{}
	osFileReader    struct{}
	osEnvReader     struct{}
)

func (osCommandRunner) LookPath(file string) (string, error) { return exec.LookPath(file) }

func (osCommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return runOSCommand(ctx, nil, name, args...)
}

func (osCommandRunner) RunWithEnv(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	return runOSCommand(ctx, env, name, args...)
}

func runOSCommand(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	command := shell.NewCommandContext(ctx, name, args...)
	if len(env) > 0 {
		command.Env = envkit.WithOverlay(envkit.Env(os.Environ()), envkit.Resource, envkit.Env(env))
	}
	configureCommandProcessGroup(command)
	// The context must cancel the whole process group, not only a wrapper
	// process, or a wedged child can retain CombinedOutput's pipe indefinitely.
	command.Cancel = func() error { return terminateCommandProcessGroup(command) }
	command.WaitDelay = tuning.FastHealthPollInterval()
	return command.CombinedOutput()
}

func configureCommandProcessGroup(command *exec.Cmd) {
	_ = platform.ConfigureCommand(command, platform.ProcessOptions{Detached: true})
}

func terminateCommandProcessGroup(command *exec.Cmd) error {
	if command == nil || command.Process == nil {
		return nil
	}
	return platform.KillProcess(command.Process.Pid, true)
}

func (osFileReader) ReadFile(name string) ([]byte, error) { return os.ReadFile(name) }
func (osFileReader) Glob(pattern string) []string {
	paths, _ := filepath.Glob(pattern)
	return paths
}
func (osEnvReader) Getenv(key string) string { return os.Getenv(key) }
func SystemCollector() Collector {
	return Collector{
		Commands: osCommandRunner{},
		Files:    osFileReader{},
		Env:      osEnvReader{},
		Clock:    clock.Real{},
		GOOS:     runtime.GOOS,
		GOARCH:   runtime.GOARCH,
		CPUCount: runtime.NumCPU,
	}
}

func Collect(ctx context.Context) (Snapshot, error) {
	var snapshot Snapshot
	if raw, err := sharedFactsReader().Read(ctx, "inventory"); err == nil && json.Unmarshal(raw, &snapshot) == nil {
		return snapshot, nil
	}
	return SystemCollector().Collect(ctx)
}

var (
	factsReaderMu sync.Mutex
	factsReader   *hostFactsReader
)

func sharedFactsReader() *hostFactsReader {
	factsReaderMu.Lock()
	defer factsReaderMu.Unlock()
	if factsReader != nil {
		return factsReader
	}
	// The repository contract designates ~/.vrooli as the cross-process
	// operator runtime home. Do not use os.UserConfigDir here: that would put
	// the cache under ~/.config on Linux and a different platform-specific
	// location elsewhere, preventing the short-lived CLI processes from
	// sharing the same facts file as the rest of the control plane.
	root, err := config.HomeDir()
	if err != nil || root == "" {
		root = os.TempDir()
	}
	factsReader = &hostFactsReader{Path: filepath.Join(root, repocontractmeta.ProjectConfigDir, "cache", "hostfacts.json"), TTL: map[string]time.Duration{"inventory": tuning.HostInventoryTTL(), "platform": tuning.HostPlatformInventoryTTL(), "gpu": tuning.HostGPUInventoryTTL(), "workloads": tuning.HostWorkloadInventoryTTL()}, BootID: hostsession.CurrentBootID, Probe: func(ctx context.Context, class string) (json.RawMessage, error) {
		var s Snapshot
		var err error
		switch class {
		case "gpu":
			s, err = SystemCollector().CollectGPUFacts(ctx)
		case "platform":
			s, err = SystemCollector().CollectPlatformFacts(ctx)
		case "workloads":
			w, workloadErr := SystemCollector().CollectWorkloads(ctx)
			if workloadErr != nil {
				return nil, workloadErr
			}
			return json.Marshal(w)
		default:
			s, err = SystemCollector().Collect(ctx)
		}
		if err != nil {
			return nil, err
		}
		return json.Marshal(s)
	}}
	return factsReader
}

// CollectGPUFacts performs only the NVIDIA and Docker GPU probes needed to
// decide whether a resource should receive its GPU runtime overlay. It avoids
// unrelated platform probes (notably credential-store discovery) so a slow
// desktop probe cannot make a healthy GPU resource fall back to a CPU image.
func CollectGPUFacts(ctx context.Context) (Snapshot, error) {
	var snapshot Snapshot
	if raw, err := sharedFactsReader().Read(ctx, "gpu"); err == nil && json.Unmarshal(raw, &snapshot) == nil {
		return snapshot, nil
	}
	return SystemCollector().CollectGPUFacts(ctx)
}

func (c Collector) CollectGPUFacts(ctx context.Context) (Snapshot, error) {
	c = c.withDefaults()
	now := c.Clock.Now()
	snap := Snapshot{OS: c.GOOS, Arch: c.GOARCH, RuntimeTools: map[string]Tool{}, ProbeStatuses: map[string]string{}, FieldProvenance: map[string]Provenance{}}
	c.collectDevices(ctx, &snap, now)
	c.collectNvidiaGPUs(ctx, &snap, now)
	c.linkNvidiaDevices(ctx, &snap, now)
	c.collectDockerGPU(ctx, &snap, now)
	c.collectDarwinGPUs(ctx, &snap, now)
	c.collectWindowsGPUs(ctx, &snap, now)
	c.collectNvidiaNodeAccess(&snap, now)
	c.collectROCm(ctx, &snap, now)
	c.collectVulkanICDs(&snap, now)
	c.collectMemory(&snap, now)
	return snap, nil
}

// CollectLoadAndMemory samples volatile readings without the cross-process
// inventory cache or device and runtime discovery.
func (c Collector) CollectLoadAndMemory() Snapshot {
	c = c.withDefaults()
	return c.loadAndMemory(c.Clock.Now())
}

func (c Collector) loadAndMemory(now time.Time) Snapshot {
	snap := Snapshot{
		OS:              c.GOOS,
		Arch:            c.GOARCH,
		RuntimeTools:    map[string]Tool{},
		ProbeStatuses:   map[string]string{},
		FieldProvenance: map[string]Provenance{},
	}
	if c.CPUCount != nil {
		snap.CPU.Cores = c.CPUCount()
		snap.FieldProvenance["cpu.cores"] = Provenance{
			SourceKind: SourceKindRuntime,
			Source:     "runtime.NumCPU",
			ObservedAt: now,
			Confidence: "high",
		}
	}

	c.collectMemory(&snap, now)
	c.collectLoad(&snap, now)
	return snap
}

func (c Collector) Collect(ctx context.Context) (Snapshot, error) {
	c = c.withDefaults()
	now := c.Clock.Now()
	snap := c.loadAndMemory(now)
	c.collectPlatformFacts(ctx, &snap, now)
	c.collectDevices(ctx, &snap, now)
	c.collectNvidiaGPUs(ctx, &snap, now)
	c.linkNvidiaDevices(ctx, &snap, now)
	c.collectDarwinGPUs(ctx, &snap, now)
	c.collectWindowsGPUs(ctx, &snap, now)
	c.collectDockerGPU(ctx, &snap, now)
	c.collectNvidiaNodeAccess(&snap, now)
	c.collectROCm(ctx, &snap, now)
	c.collectVulkanICDs(&snap, now)
	c.collectAppleToolchain(ctx, &snap, now)
	c.collectAndroidToolchain(ctx, &snap, now)
	c.collectDesktopToolchain(ctx, &snap, now)
	return snap, nil
}

func (c Collector) withDefaults() Collector {
	if c.Commands == nil {
		c.Commands = osCommandRunner{}
	}
	if c.Files == nil {
		c.Files = osFileReader{}
	}
	if c.Env == nil {
		c.Env = osEnvReader{}
	}
	if c.Clock == nil {
		c.Clock = clock.Real{}
	}
	if c.GOOS == "" {
		c.GOOS = runtime.GOOS
	}
	if c.GOARCH == "" {
		c.GOARCH = runtime.GOARCH
	}
	if c.CPUCount == nil {
		c.CPUCount = runtime.NumCPU
	}
	// A simulated target must never inherit the build host's memory.
	if c.NativeMemory == nil && c.GOOS == runtime.GOOS {
		c.NativeMemory = HostMemoryFacts
	}
	return c
}

func (c Collector) collectLoad(snap *Snapshot, observedAt time.Time) {
	if hostreqspec.PlatformFromGOOS(snap.OS) != hostreqspec.PlatformLinux {
		if collectPlatformLoad(snap, observedAt) {
			return
		}
		snap.ProbeStatuses["load"] = collectorUnsupported
		return
	}
	data, err := c.Files.ReadFile("/proc/loadavg")
	if err != nil {
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("read /proc/loadavg: %v", err))
		snap.ProbeStatuses["load"] = scenarioruntime.StatusFailed
		return
	}
	load, err := ParseLinuxLoadavg(string(data), snap.CPU.Cores)
	if err != nil {
		snap.Warnings = append(snap.Warnings, err.Error())
		snap.ProbeStatuses["load"] = scenarioruntime.StatusFailed
		return
	}
	snap.Load = load
	snap.ProbeStatuses["load"] = "ok"
	snap.FieldProvenance["load"] = Provenance{
		SourceKind: SourceKindFile,
		Source:     "linux procfs",
		ObservedAt: observedAt,
		Confidence: "high",
		File:       "/proc/loadavg",
	}
}

func (c Collector) collectMemory(snap *Snapshot, observedAt time.Time) {
	switch hostreqspec.PlatformFromGOOS(snap.OS) {
	case hostreqspec.PlatformLinux:
		data, err := c.Files.ReadFile("/proc/meminfo")
		if err != nil {
			snap.Warnings = append(snap.Warnings, fmt.Sprintf("read /proc/meminfo: %v", err))
			snap.ProbeStatuses["memory"] = scenarioruntime.StatusFailed
			return
		}
		mem, swap, err := ParseLinuxMeminfo(string(data))
		if err != nil {
			snap.Warnings = append(snap.Warnings, err.Error())
			snap.ProbeStatuses["memory"] = scenarioruntime.StatusFailed
			return
		}
		snap.Memory = mem
		snap.Swap = swap
		snap.ProbeStatuses["memory"] = "ok"
		snap.FieldProvenance["memory.total_bytes"] = Provenance{
			SourceKind: SourceKindFile,
			Source:     "linux procfs",
			ObservedAt: observedAt,
			Confidence: "high",
			File:       "/proc/meminfo",
		}
	case hostreqspec.PlatformMacOS:
		out, err := c.Commands.Run(context.Background(), "sysctl", "-n", "hw.memsize")
		if err != nil {
			snap.Warnings = append(snap.Warnings, fmt.Sprintf("sysctl hw.memsize: %v", err))
			snap.ProbeStatuses["memory"] = scenarioruntime.StatusFailed
			return
		}
		total, err := ParseUintBytes(strings.TrimSpace(string(out)))
		if err != nil {
			snap.Warnings = append(snap.Warnings, fmt.Sprintf("parse hw.memsize: %v", err))
			snap.ProbeStatuses["memory"] = scenarioruntime.StatusFailed
			return
		}
		snap.Memory.TotalBytes = total
		snap.ProbeStatuses["memory"] = "ok"
		snap.FieldProvenance["memory.total_bytes"] = Provenance{
			SourceKind: SourceKindCommand,
			Source:     "darwin sysctl",
			ObservedAt: observedAt,
			Confidence: "high",
			Command:    "sysctl -n hw.memsize",
		}
	case hostreqspec.PlatformWindows:
		if c.NativeMemory == nil {
			snap.ProbeStatuses["memory"] = collectorUnsupported
			return
		}
		facts, err := c.NativeMemory()
		if err != nil || !facts.Trustworthy {
			warning := "Windows physical memory counters are unavailable"
			if err != nil {
				warning += ": " + err.Error()
			}
			snap.Warnings = append(snap.Warnings, warning)
			snap.ProbeStatuses["memory"] = scenarioruntime.StatusFailed
			return
		}
		snap.Memory.TotalBytes = facts.TotalBytes
		snap.Memory.AvailableBytes = facts.AvailableBytes
		snap.ProbeStatuses["memory"] = "ok"
		source := Provenance{
			SourceKind: SourceKindRuntime,
			Source:     "GlobalMemoryStatusEx",
			ObservedAt: observedAt,
			Confidence: "high",
		}
		snap.FieldProvenance["memory.total_bytes"] = source
		snap.FieldProvenance["memory.available_bytes"] = source
	default:
		snap.ProbeStatuses["memory"] = collectorUnsupported
	}
}

func (c Collector) collectNvidiaGPUs(ctx context.Context, snap *Snapshot, observedAt time.Time) {
	hostOS := hostreqspec.PlatformFromGOOS(snap.OS)
	if hostOS != hostreqspec.PlatformLinux && hostOS != hostreqspec.PlatformMacOS && hostOS != hostreqspec.PlatformWindows {
		snap.ProbeStatuses["nvidia_gpu"] = collectorUnsupported
		return
	}
	path, err := c.Commands.LookPath("nvidia-smi")
	snap.RuntimeTools["nvidia-smi"] = Tool{Present: err == nil, Path: path}
	if err != nil {
		snap.ProbeStatuses["nvidia_gpu"] = "not_present"
		return
	}
	c.readNvidiaTelemetry(ctx, snap, observedAt)
	if snap.ProbeStatuses["nvidia_gpu"] != "ok" {
		return
	}
	c.collectNvidiaComputeCapabilities(ctx, snap, observedAt)
	if hostreqspec.PlatformFromGOOS(snap.OS) == hostreqspec.PlatformLinux {
		snap.NvidiaDeviceNodes = linuxNvidiaDeviceNodes()
	}
	c.collectNvidiaGPUProcesses(ctx, snap, observedAt)
}

// CollectNvidiaTelemetry reads device counters and process occupancy together.
// It bypasses cached hardware facts and omits discovery and capability probes.
func (c Collector) CollectNvidiaTelemetry(ctx context.Context) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	c = c.withDefaults()
	snap := Snapshot{OS: c.GOOS, Arch: c.GOARCH, ProbeStatuses: map[string]string{}, FieldProvenance: map[string]Provenance{}}
	ctx, cancel := context.WithTimeout(ctx, tuning.ServiceHealthTimeout())
	defer cancel()
	c.readNvidiaTelemetry(ctx, &snap, c.Clock.Now())
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if snap.ProbeStatuses["nvidia_gpu"] != "ok" {
		return Snapshot{}, fmt.Errorf("GPU telemetry %s: %v", snap.ProbeStatuses["nvidia_gpu"], snap.Warnings)
	}
	c.collectNvidiaGPUProcesses(ctx, &snap, c.Clock.Now())
	return snap, ctx.Err()
}

func (c Collector) readNvidiaTelemetry(ctx context.Context, snap *Snapshot, observedAt time.Time) {
	const query = "--query-gpu=index,name,uuid,driver_version,utilization.gpu,utilization.memory,memory.total,memory.used,temperature.gpu,fan.speed,power.draw,power.limit,clocks.sm,clocks.mem"
	out, err := c.Commands.Run(ctx, "nvidia-smi", query, "--format=csv,noheader,nounits")
	if err != nil {
		if strings.Contains(string(out), "No devices were found") {
			snap.ProbeStatuses["nvidia_gpu"] = collectorNoDevices
			return
		}
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("nvidia-smi query gpu: %v", err))
		snap.ProbeStatuses["nvidia_gpu"] = scenarioruntime.StatusFailed
		return
	}
	gpus, warnings, err := ParseNvidiaDetailedGPUCSV(string(out))
	if err != nil {
		snap.Warnings = append(snap.Warnings, err.Error())
		snap.ProbeStatuses["nvidia_gpu"] = scenarioruntime.StatusFailed
		return
	}
	snap.GPUs = append(snap.GPUs, gpus...)
	snap.Warnings = append(snap.Warnings, warnings...)
	snap.ProbeStatuses["nvidia_gpu"] = "ok"
	snap.FieldProvenance["gpus"] = Provenance{
		SourceKind: SourceKindCommand,
		Source:     "nvidia-smi",
		ObservedAt: observedAt,
		Confidence: "high",
		Command:    "nvidia-smi " + query + " --format=csv,noheader,nounits",
	}
}

func (c Collector) collectNvidiaComputeCapabilities(ctx context.Context, snap *Snapshot, observedAt time.Time) {
	const query = "--query-gpu=index,compute_cap"
	out, err := c.Commands.Run(ctx, "nvidia-smi", query, "--format=csv,noheader,nounits")
	if err != nil {
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("nvidia-smi query compute capability: %v", err))
		snap.ProbeStatuses["nvidia_gpu_compute_capability"] = scenarioruntime.StatusFailed
		return
	}
	capabilities := ParseNvidiaComputeCapabilityCSV(string(out))
	for index := range snap.GPUs {
		if capability, ok := capabilities[snap.GPUs[index].Index]; ok {
			snap.GPUs[index].CUDAComputeCapability = capability
		}
	}
	snap.ProbeStatuses["nvidia_gpu_compute_capability"] = "ok"
	snap.FieldProvenance["gpus.cuda_compute_capability"] = Provenance{
		SourceKind: SourceKindCommand,
		Source:     "nvidia-smi",
		ObservedAt: observedAt,
		Confidence: "high",
		Command:    "nvidia-smi " + query + " --format=csv,noheader,nounits",
	}
}

func linuxNvidiaDeviceNodes() []string {
	paths, _ := filepath.Glob("/dev/nvidia*")
	nodes := make([]string, 0, len(paths))
	for _, path := range paths {
		info, err := os.Stat(path)
		if err == nil && info.Mode()&os.ModeCharDevice != 0 {
			nodes = append(nodes, path)
		}
	}
	slices.Sort(nodes)
	return nodes
}
