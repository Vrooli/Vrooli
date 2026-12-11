package technique

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// VulkanDevice is one Vulkan physical device in the loader's enumeration order,
// which is the index space ncnn-vulkan tools take on `-g`.
type VulkanDevice struct {
	Index int
	Name  string
	// UUID is the lowercase device UUID without the "GPU-" prefix, empty when the
	// enumerator could not read it.
	UUID string
	// Software marks CPU-implemented Vulkan (llvmpipe, SwiftShader, lavapipe).
	Software bool
}

// VulkanDevices enumerates the host's Vulkan devices. It is a variable so tests
// can supply a fixed host. The default prefers `vulkaninfo --summary` (carries
// UUIDs, which are the only identity shared with the capacity ledger) and falls
// back to the device banner the ncnn tool itself prints.
var VulkanDevices = enumerateVulkanDevices

func enumerateVulkanDevices() ([]VulkanDevice, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var devices []VulkanDevice
	devices, _ = ObserveHeadlessVulkanDevices(ctx)
	if len(devices) == 0 {
		// A bogus device id makes the tool print its device banner and exit
		// without doing any work.
		cmd := exec.CommandContext(ctx, "realesrgan-ncnn-vulkan", "-g", "9999")
		cmd.Env = HeadlessVulkanEnv(os.Environ())
		out, _ := cmd.CombinedOutput()
		devices = parseNcnnBanner(string(out))
	}
	if len(devices) == 0 {
		return nil, fmt.Errorf("no Vulkan devices could be enumerated (vulkaninfo and the ncnn device banner both reported none)")
	}
	return devices, nil
}

// ObserveVulkanDevices returns the loader's current physical device order and
// UUIDs. Callers binding a capacity claim need fresh enumeration.
func ObserveVulkanDevices(ctx context.Context) ([]VulkanDevice, error) {
	out, err := exec.CommandContext(ctx, "vulkaninfo", "--summary").Output()
	if err != nil {
		return nil, err
	}
	return parseVulkaninfoSummary(string(out)), nil
}

// HeadlessVulkanEnv removes window-system connections for tools that only use
// Vulkan for compute. Keep all loader and device-selection variables intact.
// The enumerator and worker must use the same environment so their Vulkan
// ordinals describe the same physical devices.
func HeadlessVulkanEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if key != "DISPLAY" && key != "WAYLAND_DISPLAY" {
			out = append(out, entry)
		}
	}
	return out
}

// ObserveHeadlessVulkanDevices enumerates without requiring access to a GUI
// session; stale display credentials must not hide a usable compute device.
func ObserveHeadlessVulkanDevices(ctx context.Context) ([]VulkanDevice, error) {
	cmd := exec.CommandContext(ctx, "vulkaninfo", "--summary")
	cmd.Env = HeadlessVulkanEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseVulkaninfoSummary(string(out)), nil
}

var (
	vulkaninfoGPU    = regexp.MustCompile(`^GPU(\d+):\s*$`)
	vulkaninfoField  = regexp.MustCompile(`^\s+(deviceName|deviceType|deviceUUID)\s*=\s*(.+?)\s*$`)
	ncnnBannerDevice = regexp.MustCompile(`^\[(\d+) (.+?)\]\s+queueC=`)
)

func parseVulkaninfoSummary(out string) []VulkanDevice {
	var devices []VulkanDevice
	for _, line := range strings.Split(out, "\n") {
		if m := vulkaninfoGPU.FindStringSubmatch(line); m != nil {
			index, _ := strconv.Atoi(m[1])
			devices = append(devices, VulkanDevice{Index: index})
			continue
		}
		m := vulkaninfoField.FindStringSubmatch(line)
		if m == nil || len(devices) == 0 {
			continue
		}
		d := &devices[len(devices)-1]
		switch m[1] {
		case "deviceName":
			d.Name = m[2]
		case "deviceUUID":
			d.UUID = strings.ToLower(m[2])
		case "deviceType":
			d.Software = m[2] == "PHYSICAL_DEVICE_TYPE_CPU"
		}
	}
	return devices
}

func parseNcnnBanner(out string) []VulkanDevice {
	var devices []VulkanDevice
	seen := map[int]bool{}
	for _, line := range strings.Split(out, "\n") {
		m := ncnnBannerDevice.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		index, _ := strconv.Atoi(m[1])
		if seen[index] {
			continue
		}
		seen[index] = true
		name := m[2]
		lower := strings.ToLower(name)
		devices = append(devices, VulkanDevice{Index: index, Name: name, Software: strings.Contains(lower, "llvmpipe") || strings.Contains(lower, "swiftshader") || strings.Contains(lower, "lavapipe")})
	}
	return devices
}

// NcnnDeviceArgs returns the `-g <index>` selection that makes an ncnn-vulkan
// tool run where the request was admitted. The tool otherwise opens the first
// Vulkan GPU on its own, outside any capacity lease, whatever tier the job was
// scheduled on. A GPU request binds the leased physical device by UUID; a CPU
// request binds the software Vulkan device. An unknown mapping is refused:
// the tool's default could be a hardware GPU that was not admitted.
func NcnnDeviceArgs(gpu bool, gpuUUID string) ([]string, error) {
	devices, err := VulkanDevices()
	if err != nil {
		return nil, fmt.Errorf("cannot bind ncnn execution to an admitted Vulkan device: %w", err)
	}
	if !gpu {
		for _, d := range devices {
			if d.Software {
				return []string{"-g", strconv.Itoa(d.Index)}, nil
			}
		}
		return nil, fmt.Errorf("CPU execution of an ncnn-vulkan backend needs a software Vulkan device (llvmpipe/lavapipe); none is installed, and the tool would otherwise open a hardware GPU without a lease")
	}
	want := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(gpuUUID, "GPU-"), "gpu-"))
	if want == "" {
		return nil, fmt.Errorf("GPU execution of an ncnn-vulkan backend requires an admitted GPU UUID")
	}
	for i := range devices {
		d := &devices[i]
		if d.Software {
			continue
		}
		if d.UUID == want {
			return []string{"-g", strconv.Itoa(d.Index)}, nil
		}
	}
	return nil, fmt.Errorf("leased GPU %s is not a Vulkan device on this host or its Vulkan UUID is unavailable", gpuUUID)
}
