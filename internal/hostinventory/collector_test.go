package hostinventory

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/shell/shelltest"
	"github.com/vrooli/vrooli/internal/testenv"
)

type fakeFileReader map[string][]byte

func (f fakeFileReader) ReadFile(name string) ([]byte, error) {
	if data, ok := f[name]; ok {
		return data, nil
	}
	return nil, errors.New("not found")
}

func TestCollectLinuxSnapshot(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	c := Collector{
		Commands: &shelltest.Fake{
			Paths: map[string]string{
				"nvidia-smi": "/usr/bin/nvidia-smi",
				"docker":     "/usr/bin/docker",
			},
			Outputs: map[string][]byte{
				"nvidia-smi --query-gpu=index,name,uuid,driver_version,utilization.gpu,utilization.memory,memory.total,memory.used,temperature.gpu,fan.speed,power.draw,power.limit,clocks.sm,clocks.mem --format=csv,noheader,nounits": []byte("0, NVIDIA RTX 4090, GPU-abc, 555.42, 35, 20, 24564, 4096, 65, 40, 180, 450, 2100, 10000\n"),
				"nvidia-smi --query-gpu=index,compute_cap --format=csv,noheader,nounits": []byte("0, 8.9\n"),
				"nvidia-smi --query-gpu=index,pci.bus_id --format=csv,noheader,nounits":  []byte("0, 00000000:01:00.0\n"),
				"nvidia-smi pmon -s m -c 1": []byte("# gpu pid type fb ccpm command\n0 1234 C 2048 - /opt/models/python\n0 2222 G 128 - /usr/lib/xorg/Xorg\n"),
				"docker info":               []byte("Runtimes: io.containerd.runc.v2 nvidia runc\n"),
			},
		},
		Files: fakeFileReader{
			"/proc/meminfo": []byte("MemTotal: 16384 kB\nMemAvailable: 8192 kB\nSwapTotal: 1024 kB\nSwapFree: 512 kB\n"),
			"/proc/loadavg": []byte("6.00 3.00 1.50 2/100 4321\n"),
		},
		Clock:    testenv.NewClock(now),
		GOOS:     "linux",
		GOARCH:   "amd64",
		CPUCount: func() int { return 12 },
		DeviceRoots: DeviceRoots{
			Sysfs:  materializeSysfs(t, "two-graphics.sysfs"),
			PCIIDs: []string{filepath.Join("testdata", "devicetree", "pci.ids")},
		},
	}
	got, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if got.CPU.Cores != 12 {
		t.Fatalf("CPU cores = %d", got.CPU.Cores)
	}
	if got.Memory.TotalBytes != 16384*1024 {
		t.Fatalf("memory total = %d", got.Memory.TotalBytes)
	}
	if got.Load.Load1 != 6 || got.Load.NormalizedLoad1 != 0.5 || got.Load.RunningProcs != 2 || got.Load.LastPID != 4321 {
		t.Fatalf("load = %#v", got.Load)
	}
	if len(got.GPUs) != 1 || got.GPUs[0].Name != "NVIDIA RTX 4090" {
		t.Fatalf("gpus = %#v", got.GPUs)
	}
	if got.GPUs[0].UtilizationPercent != 35 || got.GPUs[0].VRAMUsedBytes != 4096*1024*1024 {
		t.Fatalf("gpu detail = %#v", got.GPUs[0])
	}
	if got.GPUs[0].CUDAComputeCapability != acceleratorTestCUDACompute {
		t.Fatalf("gpu compute capability = %q", got.GPUs[0].CUDAComputeCapability)
	}
	if len(got.GPUProcesses) != 2 || got.GPUProcesses[0].PID != 1234 || got.GPUProcesses[0].GPUIndex != 0 || got.GPUProcesses[1].PID != 2222 || got.ProbeStatuses["nvidia_gpu_processes"] != "ok" {
		t.Fatalf("gpu processes = %#v", got.GPUProcesses)
	}
	if !got.HasDockerAddressableNvidiaGPU() {
		t.Fatalf("expected Docker-addressable NVIDIA GPU: %#v", got)
	}
	if got.FieldProvenance["memory.total_bytes"].ObservedAt != now {
		t.Fatalf("memory provenance = %#v", got.FieldProvenance["memory.total_bytes"])
	}
	// The GPU list stays exactly what vendor telemetry reports, while the
	// device tree sees every graphics controller on the host.
	if len(got.DevicesOfClass(DeviceClassGraphics)) != 2 {
		t.Fatalf("graphics devices = %#v, want both controllers", got.Devices)
	}
	if got.GPUs[0].DeviceID != "pci:0000:01:00.0" {
		t.Fatalf("gpu device identity = %q", got.GPUs[0].DeviceID)
	}
	if got.FieldProvenance["devices"].SourceKind != SourceKindFile {
		t.Fatalf("device provenance must not be a vendor command: %#v", got.FieldProvenance["devices"])
	}
}

func TestCollectGPUReportsAbsentNvidiaDevice(t *testing.T) {
	c := Collector{
		Commands:    &shelltest.Fake{},
		GOOS:        "linux",
		GOARCH:      "amd64",
		DeviceRoots: DeviceRoots{Sysfs: materializeSysfs(t, "one-graphics.sysfs")},
	}

	got, err := c.CollectGPUFacts(context.Background())
	if err != nil {
		t.Fatalf("CollectGPUFacts() error = %v", err)
	}
	if got.ProbeStatuses["nvidia_gpu"] != "not_present" {
		t.Fatalf("nvidia_gpu status = %q, want not_present", got.ProbeStatuses["nvidia_gpu"])
	}
	if len(got.GPUs) != 0 {
		t.Fatalf("GPUs = %#v, want none", got.GPUs)
	}
}

func TestCollectGPUReportsUnsupportedPlatform(t *testing.T) {
	c := Collector{
		Commands: &shelltest.Fake{},
		GOOS:     "plan9",
		GOARCH:   "amd64",
	}

	got, err := c.CollectGPUFacts(context.Background())
	if err != nil {
		t.Fatalf("CollectGPUFacts() error = %v", err)
	}
	if got.ProbeStatuses["nvidia_gpu"] != "unsupported" {
		t.Fatalf("nvidia_gpu status = %q, want unsupported", got.ProbeStatuses["nvidia_gpu"])
	}
	if len(got.GPUs) != 0 {
		t.Fatalf("GPUs = %#v, want none", got.GPUs)
	}
}

func TestCollectPlatformFactsWaylandPolicyUsesOneDistinguishingInputPerCase(t *testing.T) {
	// Each case varies exactly one host input so independent policy signals
	// cannot mask one another.
	tests := []struct {
		name              string
		files             map[string][]byte
		wantAttainable    bool
		wantDisplayServer string
	}{
		{name: "run gdm3 disables wayland", files: map[string][]byte{"/run/gdm3/custom.conf": []byte("WaylandEnable=false\n")}, wantAttainable: false},
		{name: "etc gdm3 disables wayland", files: map[string][]byte{"/etc/gdm3/custom.conf": []byte("WaylandEnable=false\n")}, wantAttainable: false},
		{name: "nvidia marker does not disable wayland", files: map[string][]byte{"/run/udev/gdm-machine-has-vendor-nvidia-driver": []byte("1\n")}, wantAttainable: true},
		{name: "run gdm3 prefers xorg", files: map[string][]byte{"/run/gdm3/custom.conf": []byte("PreferredDisplayServer=xorg\n")}, wantAttainable: true, wantDisplayServer: "xorg"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := platformFiles{"/proc/1/comm": []byte("systemd\n")}
			for path, content := range tt.files {
				files[path] = content
			}
			c := Collector{
				Commands: &shelltest.Fake{
					Paths: map[string]string{"systemctl": "/usr/bin/systemctl", "loginctl": "/usr/bin/loginctl", "cloudflared": "/usr/bin/cloudflared"},
					Outputs: map[string][]byte{
						"loginctl show-session self -p Type --value":           []byte("x11\n"),
						"loginctl show-session self -p Seat --value":           []byte("seat0\n"),
						"systemctl show display-manager.service -p Id --value": []byte("gdm3.service\n"),
					},
				},
				Files: files, GOOS: "linux", Clock: testenv.NewClock(time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)),
			}
			got, err := c.CollectPlatformFacts(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got.Wayland.Attainable != tt.wantAttainable {
				t.Fatalf("Wayland.Attainable = %v, want %v (%#v)", got.Wayland.Attainable, tt.wantAttainable, got.Wayland)
			}
			if tt.wantDisplayServer != "" && got.DisplayServer != tt.wantDisplayServer {
				t.Fatalf("DisplayServer = %q, want %q", got.DisplayServer, tt.wantDisplayServer)
			}
			if got.FieldProvenance["session_type"].Command == "" || got.FieldProvenance["wayland"].File == "" {
				t.Fatalf("missing platform provenance: %#v", got.FieldProvenance)
			}
		})
	}
}

func TestCollectPlatformFactsReadsAutoLoginFromDisplayPolicy(t *testing.T) {
	c := Collector{
		Commands: &shelltest.Fake{},
		Files: platformFiles{
			"/etc/gdm3/custom.conf": []byte("[daemon]\nAutomaticLoginEnable=true\nAutomaticLogin=alice\n"),
		},
		GOOS: "linux", GOARCH: "amd64", Clock: testenv.NewClock(time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)),
	}
	got, err := c.CollectPlatformFacts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.AutoLoginUser != "alice" {
		t.Fatalf("AutoLoginUser = %q, want alice", got.AutoLoginUser)
	}
}

type platformFiles map[string][]byte

func (f platformFiles) ReadFile(path string) ([]byte, error) {
	data, ok := f[path]
	if !ok {
		return nil, errors.New("not found")
	}
	return data, nil
}

func (f platformFiles) IsDir(path string) bool {
	return path == "/etc/sysctl.d" || path == "/run/systemd/system"
}

func (f platformFiles) Glob(pattern string) []string {
	var paths []string
	for path := range f {
		if ok, _ := filepath.Match(pattern, path); ok {
			paths = append(paths, path)
		}
	}
	return paths
}

func TestCollectPlatformFactsReportsAttachedDisplay(t *testing.T) {
	c := Collector{
		Commands: &shelltest.Fake{},
		Files: platformFiles{
			"/sys/class/drm/card0-HDMI-A-1/status": []byte("connected\n"),
		},
		GOOS: "linux", GOARCH: "amd64", Clock: testenv.NewClock(time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)),
	}
	got, err := c.CollectPlatformFacts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.DisplayAttached {
		t.Fatalf("DisplayAttached = false, want true: %#v", got)
	}
}

func TestCollectDarwinGPUFromSystemProfiler(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	c := Collector{
		Commands: &shelltest.Fake{
			Paths: map[string]string{
				"system_profiler": "/usr/sbin/system_profiler",
			},
			Outputs: map[string][]byte{
				"system_profiler SPDisplaysDataType": []byte("Graphics/Displays:\n    Chipset Model: Apple M3 Pro\n    Metal Support: Metal 3\n"),
				"sysctl -n hw.memsize":               []byte("34359738368\n"),
			},
		},
		NativeDevices: func(context.Context, CommandRunner) NativeDeviceObservation {
			return NativeDeviceObservation{Mechanism: "IORegistry", Devices: []DeviceInfo{{ID: "ioreg:IOService:/gpu@0", Class: "display controller", DeviceName: "gpu@0"}}, ProbeStatus: map[string]IntegrityProbeState{"devices": IntegrityProbeOK}}
		},
		Clock:    testenv.NewClock(now),
		GOOS:     "darwin",
		GOARCH:   "arm64",
		CPUCount: func() int { return 12 },
	}
	got, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if len(got.GPUs) != 1 || got.GPUs[0].Name != "Apple M3 Pro" || got.GPUs[0].Source != SourceNativeDevice || !got.GPUs[0].MetalSupported || got.GPUs[0].VRAMBytes != 0 || got.GPUs[0].DeviceID != "ioreg:IOService:/gpu@0" {
		t.Fatalf("gpus = %#v", got.GPUs)
	}
	if got.ProbeStatuses["darwin_gpu"] != "ok" {
		t.Fatalf("darwin gpu status = %#v", got.ProbeStatuses)
	}
}

func TestCollectDarwinAutoLoginUserFromLoginWindowPreference(t *testing.T) {
	c := Collector{
		Commands: &shelltest.Fake{
			Paths: map[string]string{
				"defaults":        "/usr/bin/defaults",
				"sysadminctl":     "/usr/sbin/sysadminctl",
				"launchctl":       "/bin/launchctl",
				"id":              "/usr/bin/id",
				"system_profiler": "/usr/sbin/system_profiler",
			},
			Outputs: map[string][]byte{
				"defaults read /Library/Preferences/com.apple.loginwindow autoLoginUser": []byte("matthalloran8\n"),
				"sysadminctl -autologin status":                                          []byte("Auto login is enabled for user matthalloran8\n"),
				"id -u":                                                                  []byte("501\n"),
				"id -un":                                                                 []byte("matthalloran8\n"),
				"launchctl print gui/501":                                                []byte("gui/501 = {\n"),
				"system_profiler SPDisplaysDataType":                                     []byte("Graphics/Displays:\n"),
			},
		},
		Clock:  testenv.NewClock(time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)),
		GOOS:   "darwin",
		GOARCH: "amd64",
	}

	got, err := c.CollectPlatformFacts(context.Background())
	if err != nil {
		t.Fatalf("CollectPlatformFacts() error = %v", err)
	}
	if got.AutoLoginUser != "matthalloran8" {
		t.Fatalf("AutoLoginUser = %q, want matthalloran8", got.AutoLoginUser)
	}
	if got.ProbeStatuses["macos_auto_login"] != "enabled" {
		t.Fatalf("macOS automatic-login status = %q, want enabled", got.ProbeStatuses["macos_auto_login"])
	}
	if got.SessionType != "aqua" || got.ActiveSessionUser != "matthalloran8" {
		t.Fatalf("session = %#v, want Aqua session", got.DesktopSession)
	}
	if got.FieldProvenance["auto_login_user"].Command == "" {
		t.Fatal("auto-login provenance command is empty")
	}
}

func TestDarwinAutoLoginStatusUnknownRetainsRedactedDiagnosticLine(t *testing.T) {
	c := Collector{
		Commands: &shelltest.Fake{
			Paths: map[string]string{"defaults": "/usr/bin/defaults", "sysadminctl": "/usr/sbin/sysadminctl", "launchctl": "/bin/launchctl", "id": "/usr/bin/id", "system_profiler": "/usr/sbin/system_profiler"},
			Outputs: map[string][]byte{
				"defaults read /Library/Preferences/com.apple.loginwindow autoLoginUser": []byte("alice\n"),
				"sysadminctl -autologin status":                                          []byte("operation not supported on this host\n"),
				"system_profiler SPDisplaysDataType":                                     []byte("Graphics/Displays:\n"),
			},
		},
		Clock:  testenv.NewClock(time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)),
		GOOS:   "darwin",
		GOARCH: "amd64",
	}
	got, err := c.CollectPlatformFacts(context.Background())
	if err != nil {
		t.Fatalf("CollectPlatformFacts() error = %v", err)
	}
	if got.ProbeStatuses["macos_auto_login"] != "unknown" || got.ProbeStatuses["macos_auto_login_detail"] != "operation not supported on this host" {
		t.Fatalf("probe status = %#v", got.ProbeStatuses)
	}
}

func TestWindowsMemoryFromNativeCounters(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	commands := &shelltest.Fake{}
	c := Collector{
		GOOS:     "windows",
		Clock:    testenv.NewClock(now),
		Commands: commands,
		NativeMemory: func() (HostMemory, error) {
			return HostMemory{TotalBytes: 1 << 30, AvailableBytes: 1 << 29, Trustworthy: true}, nil
		},
	}
	snap := c.CollectLoadAndMemory()
	if snap.ProbeStatuses["memory"] != "ok" || snap.Memory.TotalBytes != 1<<30 || snap.Memory.AvailableBytes != 1<<29 {
		t.Fatalf("memory = %+v, status = %q, warnings = %v", snap.Memory, snap.ProbeStatuses["memory"], snap.Warnings)
	}
	for _, field := range []string{"memory.total_bytes", "memory.available_bytes"} {
		p := snap.FieldProvenance[field]
		if p.SourceKind != SourceKindRuntime || p.Source != "GlobalMemoryStatusEx" || !p.ObservedAt.Equal(now) {
			t.Errorf("provenance for %s = %+v", field, p)
		}
	}
	if calls := commands.Calls(); len(calls) != 0 {
		t.Errorf("unexpected external commands: %v", calls)
	}
}

func TestWindowsMemoryFailureIsUnknown(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"untrusted", nil},
		{"unavailable", errors.New("native read failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Collector{
				GOOS:     "windows",
				Commands: &shelltest.Fake{},
				NativeMemory: func() (HostMemory, error) {
					return HostMemory{TotalBytes: 1 << 30}, tc.err
				},
			}
			snap := c.CollectLoadAndMemory()
			if snap.ProbeStatuses["memory"] != "failed" || len(snap.Warnings) == 0 || snap.Memory != (Memory{}) {
				t.Fatalf("memory = %+v, status = %q, warnings = %v", snap.Memory, snap.ProbeStatuses["memory"], snap.Warnings)
			}
		})
	}
}

func TestCollectWindowsGPUFromNativeInventory(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	c := Collector{
		Commands: &shelltest.Fake{},
		NativeDevices: func(context.Context, CommandRunner) NativeDeviceObservation {
			return NativeDeviceObservation{Mechanism: "SetupAPI", Devices: []DeviceInfo{{ID: "pnp:PCI\\VEN_10DE&DEV_2206\\fixture", Class: "display controller", DeviceName: "NVIDIA GeForce RTX 3080"}}, ProbeStatus: map[string]IntegrityProbeState{"devices": IntegrityProbeOK}}
		},
		Clock:    testenv.NewClock(now),
		GOOS:     "windows",
		GOARCH:   "amd64",
		CPUCount: func() int { return 8 },
	}
	got, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if len(got.GPUs) != 1 || got.GPUs[0].Name != "NVIDIA GeForce RTX 3080" || got.GPUs[0].Source != SourceNativeDevice {
		t.Fatalf("gpus = %#v", got.GPUs)
	}
	if got.ProbeStatuses["windows_gpu"] != "ok" {
		t.Fatalf("windows gpu status = %#v", got.ProbeStatuses)
	}
}

func TestParseLinuxLoadavg(t *testing.T) {
	got, err := ParseLinuxLoadavg("1.50 0.75 0.25 3/120 9876\n", 6)
	if err != nil {
		t.Fatalf("ParseLinuxLoadavg() error = %v", err)
	}
	if got.Load1 != 1.5 || got.Load5 != 0.75 || got.Load15 != 0.25 {
		t.Fatalf("loads = %#v", got)
	}
	if got.RunningProcs != 3 || got.TotalProcs != 120 || got.LastPID != 9876 {
		t.Fatalf("process fields = %#v", got)
	}
	if got.NormalizedLoad1 != 0.25 || got.NormalizedLoad5 != 0.125 {
		t.Fatalf("normalized loads = %#v", got)
	}
}

func TestParseNvidiaDetailedGPUCSV(t *testing.T) {
	got, warnings, err := ParseNvidiaDetailedGPUCSV("0, RTX 4090, GPU-1, 555.42, 30, 15, 24564, 1024, 60, N/A, 170, 450, 2100, 10000\n")
	if err != nil {
		t.Fatalf("ParseNvidiaDetailedGPUCSV() error = %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %#v", warnings)
	}
	if len(got) != 1 {
		t.Fatalf("gpus = %#v", got)
	}
	if got[0].UUID != "GPU-1" || got[0].DriverVersion != "555.42" || got[0].FanSpeedPercent != nil {
		t.Fatalf("gpu = %#v", got[0])
	}
	if got[0].VRAMBytes != 24564*1024*1024 || got[0].VRAMUsedBytes != 1024*1024*1024 {
		t.Fatalf("gpu memory = %#v", got[0])
	}
}

func TestParseNvidiaDetailedGPUCSVPreservesSignalValidity(t *testing.T) {
	rows, warnings, err := ParseNvidiaDetailedGPUCSV("0, RTX, GPU-1, 555, N/A, 101, N/A, 32, invalid, 40, NaN, 450, -1, 10000\n")
	if err != nil || len(rows) != 1 {
		t.Fatalf("parse = %#v, warnings=%v, err=%v", rows, warnings, err)
	}
	gpu := rows[0]
	if gpu.UtilizationStatus != "unsupported" || gpu.MemoryUtilizationStatus != "failed" || gpu.VRAMTotalStatus != "unsupported" || gpu.VRAMUsedStatus != "measured" {
		t.Fatalf("percentage/memory states = %+v", gpu)
	}
	if gpu.TemperatureStatus != "failed" || gpu.FanSpeedStatus != "measured" || gpu.PowerDrawStatus != "failed" || gpu.SMClockStatus != "failed" {
		t.Fatalf("optional states = %+v", gpu)
	}
	if gpu.DedicatedVRAMBytes() != 0 || gpu.DedicatedVRAMUsedBytes() != gpu.VRAMUsedBytes {
		t.Fatalf("invalid or missing VRAM totals passed capacity projection: %+v", gpu)
	}
	if len(warnings) < 4 {
		t.Fatalf("invalid fields did not produce warnings: %v", warnings)
	}
}

func TestParseNvidiaDetailedGPUCSVKeepsMeasuredZero(t *testing.T) {
	rows, _, err := ParseNvidiaDetailedGPUCSV("0, RTX, GPU-1, 555, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0\n")
	if err != nil || len(rows) != 1 {
		t.Fatalf("parse = %#v, err=%v", rows, err)
	}
	gpu := rows[0]
	if gpu.UtilizationStatus != "measured" || gpu.UtilizationPercent != 0 || gpu.MemoryUtilizationStatus != "measured" || gpu.VRAMTotalStatus != "measured" || gpu.VRAMUsedStatus != "measured" || gpu.TemperatureStatus != "measured" || gpu.TemperatureC == nil || *gpu.TemperatureC != 0 {
		t.Fatalf("measured zeros lost their evidence: %+v", gpu)
	}
}

func TestParseNvidiaComputeCapabilityCSV(t *testing.T) {
	got := ParseNvidiaComputeCapabilityCSV("0, 8.9\n1, N/A\nmalformed\n")
	if len(got) != 1 || got[0] != "8.9" {
		t.Fatalf("compute capabilities = %#v", got)
	}
}

func TestAcceleratorFactsOmitAbsentComputeCapability(t *testing.T) {
	withoutGPU := (Snapshot{OS: "linux", Arch: "arm64"}).AcceleratorFacts()
	if _, ok := withoutGPU["gpu.cuda_compute"]; ok {
		t.Fatalf("absent GPU emitted compute fact: %#v", withoutGPU)
	}
	withGPUs := (Snapshot{OS: "linux", Arch: "amd64", GPUs: []GPU{
		{Source: "nvidia-smi", CUDAComputeCapability: "8.0"},
		{Source: "nvidia-smi", CUDAComputeCapability: "8.9"},
		{Source: "system_profiler", CUDAComputeCapability: "9.0"},
	}}).AcceleratorFacts()
	if got := withGPUs["gpu.cuda_compute"]; got != "8.9" {
		t.Fatalf("gpu.cuda_compute = %q, want highest NVIDIA capability", got)
	}
}

func TestParseNvidiaComputeAppsCSV(t *testing.T) {
	got, warnings, err := ParseNvidiaComputeAppsCSV("123, python, 2048, GPU-1\n")
	if err != nil {
		t.Fatalf("ParseNvidiaComputeAppsCSV() error = %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %#v", warnings)
	}
	if len(got) != 1 || got[0].PID != 123 || got[0].GPUUUID != "GPU-1" || got[0].UsedBytes != 2048*1024*1024 {
		t.Fatalf("processes = %#v", got)
	}
}

func TestParseNvidiaPmonMemoryIncludesComputeAndGraphics(t *testing.T) {
	input := "# gpu pid type fb ccpm command\n0 1234 C 2048 - /opt/models/python\n0 2222 G 128 - /usr/lib/xorg/Xorg\n0 - - - - -\n"
	got, warnings, err := ParseNvidiaPmonMemory(input)
	if err != nil {
		t.Fatalf("ParseNvidiaPmonMemory() error = %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %#v", warnings)
	}
	if len(got) != 2 || got[0].PID != 1234 || got[0].UsedBytes != 2048*1024*1024 || got[1].PID != 2222 || got[1].UsedBytes != 128*1024*1024 {
		t.Fatalf("process inventory = %#v", got)
	}
}

func TestParseNvidiaPmonMemoryHandlesProtectedColumnAndUnknownMemory(t *testing.T) {
	input := "# gpu pid type fb ccpm command\n0 17 C 64 8 model-worker\n0 18 G - - xorg\n"
	got, warnings, err := ParseNvidiaPmonMemory(input)
	if err != nil {
		t.Fatalf("ParseNvidiaPmonMemory() error = %v", err)
	}
	if len(got) != 1 || got[0].UsedBytes != 72*1024*1024 {
		t.Fatalf("process inventory = %#v", got)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "pid 18") {
		t.Fatalf("warnings = %#v", warnings)
	}
}

func TestParseNvidiaPmonMemoryRejectsMissingCoverageHeader(t *testing.T) {
	if _, _, err := ParseNvidiaPmonMemory("0 17 C 64 8 worker\n"); err == nil {
		t.Fatal("missing header was treated as a complete inventory")
	}
	if rows, warnings, err := ParseNvidiaPmonMemory("# gpu pid type fb ccpm command\nNo running processes found\n"); err != nil || len(rows) != 0 || len(warnings) != 0 {
		t.Fatalf("empty process sample = rows %v warnings %v err %v", rows, warnings, err)
	}
}

func TestParseSystemProfilerGPUs(t *testing.T) {
	got := ParseSystemProfilerGPUs("Graphics/Displays:\n    Chipset Model: Apple M1 Pro\n    Type: GPU\n")
	if len(got) != 1 || got[0].Name != "Apple M1 Pro" || got[0].Source != "system_profiler" {
		t.Fatalf("gpus = %#v", got)
	}
}

func TestParseWindowsGPUNames(t *testing.T) {
	got := ParseWindowsGPUNames("Name\nIntel UHD Graphics 630\nMicrosoft Basic Display Adapter\nAMD Radeon RX 6800\n")
	if len(got) != 2 {
		t.Fatalf("gpus = %#v", got)
	}
	if got[0].Name != "Intel UHD Graphics 630" || got[1].Name != "AMD Radeon RX 6800" {
		t.Fatalf("gpus = %#v", got)
	}
}

func TestParseLinuxMeminfo(t *testing.T) {
	mem, swap, err := ParseLinuxMeminfo("MemTotal: 100 kB\nMemAvailable: 40 kB\nSwapTotal: 10 kB\nSwapFree: 5 kB\n")
	if err != nil {
		t.Fatalf("ParseLinuxMeminfo() error = %v", err)
	}
	if mem.TotalBytes != 100*1024 || mem.AvailableBytes != 40*1024 {
		t.Fatalf("memory = %#v", mem)
	}
	if swap.TotalBytes != 10*1024 || swap.FreeBytes != 5*1024 {
		t.Fatalf("swap = %#v", swap)
	}
}

func TestParseLinuxMeminfoPreservesSlabAccountingAndAbsence(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		want        map[string]float64
	}{
		{"measured", "Slab: 18000 kB\nSReclaimable: 5000 kB\nSUnreclaim: 13000 kB\n", map[string]float64{"slab_bytes": 18000 * 1024, "slab_reclaimable_bytes": 5000 * 1024, "slab_unreclaimable_bytes": 13000 * 1024}},
		{"measured zero", "Slab: 0 kB\nSReclaimable: 0 kB\nSUnreclaim: 0 kB\n", map[string]float64{"slab_bytes": 0, "slab_reclaimable_bytes": 0, "slab_unreclaimable_bytes": 0}},
		{"missing", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mem, _, err := ParseLinuxMeminfo("MemTotal: 64000 kB\nMemAvailable: 32000 kB\n" + tc.extra)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(mem)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]interface{}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"slab_bytes", "slab_reclaimable_bytes", "slab_unreclaimable_bytes"} {
				want, measured := tc.want[key]
				value, present := got[key]
				if measured && (!present || value != want) {
					t.Errorf("%s=%v (present=%v), want measured %v", key, value, present, want)
				}
				if !measured && present {
					t.Errorf("missing %s became %v", key, value)
				}
			}
		})
	}
}

func TestParseLinuxMeminfoRejectsMissingOrInvalidAvailableMemory(t *testing.T) {
	for name, input := range map[string]string{
		"missing available":         "MemTotal: 100 kB\n",
		"available exceeds total":   "MemTotal: 100 kB\nMemAvailable: 101 kB\n",
		"byte conversion overflows": "MemTotal: 18014398509481984 kB\nMemAvailable: 1 kB\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := ParseLinuxMeminfo(input); err == nil {
				t.Fatal("ParseLinuxMeminfo() accepted invalid memory capacity")
			}
		})
	}
}

func TestParseLinuxMeminfoAcceptsMeasuredZeroAvailableMemory(t *testing.T) {
	mem, _, err := ParseLinuxMeminfo("MemTotal: 100 kB\nMemAvailable: 0 kB\n")
	if err != nil {
		t.Fatalf("ParseLinuxMeminfo() error = %v", err)
	}
	if mem.TotalBytes != 100*1024 || mem.AvailableBytes != 0 {
		t.Fatalf("memory = %#v, want measured zero availability", mem)
	}
}

func TestParseNvidiaGPUCSVSkipsMalformedRows(t *testing.T) {
	got := ParseNvidiaGPUCSV("garbage\n0, RTX 4090, 24564\nbad, RTX, 10\n1, RTX 3070, nope\n")
	if len(got) != 1 {
		t.Fatalf("got %#v", got)
	}
	if got[0].Index != 0 || got[0].VRAMBytes != 24564*1024*1024 {
		t.Fatalf("gpu = %#v", got[0])
	}
}

func TestDarwinCollectionNeverInventsGPUFromSystemMemory(t *testing.T) {
	for _, entry := range []string{"inventory", "gpu"} {
		t.Run(entry, func(t *testing.T) {
			collector := Collector{
				GOOS: "darwin", GOARCH: "arm64", Files: fakeFileReader{},
				Commands: &shelltest.Fake{Paths: map[string]string{"system_profiler": "/usr/sbin/system_profiler"}, Outputs: map[string][]byte{
					"sysctl -n hw.memsize":               []byte("34359738368\n"),
					"system_profiler SPDisplaysDataType": []byte("Chipset Model: Apple M3 Pro\nMetal Support: Metal 3\n"),
				}}, NativeDevices: func(context.Context, CommandRunner) NativeDeviceObservation {
					return NativeDeviceObservation{Mechanism: "IORegistry", ProbeStatus: map[string]IntegrityProbeState{"devices": IntegrityProbeFailed}, ProbeErrors: map[string]string{"devices": "fixture probe unavailable"}}
				},
			}
			var snapshot Snapshot
			var err error
			if entry == "gpu" {
				snapshot, err = collector.CollectGPUFacts(context.Background())
			} else {
				snapshot, err = collector.Collect(context.Background())
			}
			if err != nil {
				t.Fatal(err)
			}
			if snapshot.Memory.TotalBytes != 32<<30 {
				t.Fatalf("memory fixture missing: %#v", snapshot.Memory)
			}
			if len(snapshot.GPUs) != 0 || len(snapshot.Devices) != 0 {
				t.Fatalf("display metadata invented identity: %#v", snapshot.GPUs)
			}
			facts := snapshot.AcceleratorFacts()
			if _, ok := facts[FactAccelVRAMBytes]; ok || facts[FactAccelBackends] != BackendCPU {
				t.Fatalf("invented accelerator facts: %v", facts)
			}
		})
	}
}

func TestLoadAndMemoryReadsCurrentProcfs(t *testing.T) {
	files := fakeFileReader{"/proc/loadavg": []byte("1.00 2.00 3.00 1/20 101\n")}
	c := Collector{GOOS: "linux", Files: files, CPUCount: func() int { return 4 }}
	for i, available := range []string{"8192", "4096"} {
		now := time.Unix(100+int64(i)*10, 0)
		c.Clock = testenv.NewClock(now)
		files["/proc/meminfo"] = []byte("MemTotal: 16384 kB\nMemAvailable: " + available + " kB\nSwapTotal: 1024 kB\nSwapFree: 512 kB\n")
		s := c.CollectLoadAndMemory()
		if s.Memory.AvailableBytes != 8388608>>i || s.CPU.Cores != 4 || !s.FieldProvenance["memory.total_bytes"].ObservedAt.Equal(now) || !s.FieldProvenance["load"].ObservedAt.Equal(now) || len(s.ProbeStatuses) != 2 {
			t.Fatalf("sample %d: %+v", i, s)
		}
	}
}
