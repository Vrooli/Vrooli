package hostinventory

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

type darwinPlistNode struct {
	XMLName xml.Name
	Text    string            `xml:",chardata"`
	Values  []darwinPlistNode `xml:",any"`
}

func decodeDarwinPlist(data []byte) (darwinPlistNode, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var root darwinPlistNode
	if err := decoder.Decode(&root); err != nil {
		return darwinPlistNode{}, fmt.Errorf("decode IOKit property list: %w", err)
	}
	if root.XMLName.Local != "plist" || len(root.Values) != 1 {
		return darwinPlistNode{}, fmt.Errorf("expected one IOKit property list root")
	}
	return root.Values[0], nil
}

func darwinPlistDict(node darwinPlistNode) map[string]darwinPlistNode {
	if node.XMLName.Local != "dict" || len(node.Values)%2 != 0 {
		return nil
	}
	result := make(map[string]darwinPlistNode, len(node.Values)/2)
	for i := 0; i < len(node.Values); i += 2 {
		if node.Values[i].XMLName.Local != "key" {
			continue
		}
		result[strings.TrimSpace(node.Values[i].Text)] = node.Values[i+1]
	}
	return result
}

func darwinPlistArray(node darwinPlistNode) []darwinPlistNode {
	if node.XMLName.Local != "array" {
		return nil
	}
	return node.Values
}

func darwinPlistString(node darwinPlistNode) string {
	if node.XMLName.Local != "string" {
		return ""
	}
	return strings.TrimSpace(node.Text)
}

func darwinPlistUint(node darwinPlistNode) (uint64, bool) {
	switch node.XMLName.Local {
	case "integer":
		value, err := strconv.ParseUint(strings.TrimSpace(node.Text), 10, 64)
		return value, err == nil
	case "real":
		value, err := strconv.ParseFloat(strings.TrimSpace(node.Text), 64)
		if err != nil || value < 0 || value > math.MaxUint64 {
			return 0, false
		}
		return uint64(value), true
	case "data":
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(node.Text))
		if err != nil {
			return 0, false
		}
		switch len(raw) {
		case 4:
			return uint64(binary.LittleEndian.Uint32(raw)), true
		case 8:
			return binary.LittleEndian.Uint64(raw), true
		default:
			return 0, false
		}
	default:
		return 0, false
	}
}

func darwinPlistFloat(node darwinPlistNode) (float64, bool) {
	switch node.XMLName.Local {
	case "integer", "real":
		value, err := strconv.ParseFloat(strings.TrimSpace(node.Text), 64)
		return value, err == nil && !math.IsNaN(value) && !math.IsInf(value, 0)
	case "data":
		value, ok := darwinPlistUint(node)
		return float64(value), ok
	default:
		return 0, false
	}
}

// ParseDarwinIOAcceleratorTelemetry reads `ioreg -r -c IOAccelerator -k
// PerformanceStatistics -a`. Intel and Apple accelerators expose utilization
// and memory counters in different keys, so absent fields remain unsupported
// rather than becoming measured zeroes.
func ParseDarwinIOAcceleratorTelemetry(data []byte, profilerOutput string) ([]GPU, error) {
	root, err := decodeDarwinPlist(data)
	if err != nil {
		return nil, err
	}
	entries := darwinPlistArray(root)
	if len(entries) == 0 {
		return nil, fmt.Errorf("IOAccelerator property list has no entries")
	}
	profiler := ParseSystemProfilerGPUs(profilerOutput)
	gpus := make([]GPU, 0, len(entries))
	for _, value := range entries {
		entry := darwinPlistDict(value)
		if entry == nil {
			continue
		}
		stats := darwinPlistDict(entry["PerformanceStatistics"])
		if stats == nil {
			continue
		}
		name := darwinPlistString(entry["IORegistryEntryName"])
		if name == "" {
			name = darwinPlistString(entry["IOClass"])
		}
		if name == "" {
			name = "IOAccelerator"
		}
		if len(entries) == 1 && len(profiler) == 1 {
			name = profiler[0].Name
		}
		gpu := GPU{
			Index:                   len(gpus),
			Name:                    name,
			Source:                  SourceDarwinIOAccelerator,
			MetalSupported:          len(entries) == 1 && len(profiler) == 1 && profiler[0].MetalSupported,
			UtilizationStatus:       "unsupported",
			MemoryUtilizationStatus: "unsupported",
			VRAMTotalStatus:         "unsupported",
			VRAMUsedStatus:          "unsupported",
			TemperatureStatus:       "unsupported",
		}
		if utilization, ok := darwinPlistFloat(stats["Device Utilization %"]); ok && utilization >= 0 && utilization <= 100 {
			gpu.UtilizationPercent = utilization
			gpu.UtilizationStatus = "measured"
		}
		totalMB, haveTotal := darwinPlistUint(entry["VRAM,totalMB"])
		if !haveTotal || totalMB == 0 || totalMB > uint64(math.MaxUint64)/(1024*1024) {
			haveTotal = false
		}
		if haveTotal {
			gpu.VRAMBytes = totalMB * 1024 * 1024
			gpu.VRAMTotalStatus = "measured"
		}
		var usedBytes uint64
		usedValid := false
		for _, key := range []string{"inUseVidMemoryBytes", "inUseSysMemoryBytes"} {
			if value, ok := darwinPlistUint(stats[key]); ok {
				if ^uint64(0)-usedBytes < value {
					usedBytes = 0
					usedValid = false
					break
				}
				usedBytes += value
				usedValid = true
			}
		}
		if haveTotal && usedValid {
			if usedBytes > gpu.VRAMBytes {
				usedBytes = gpu.VRAMBytes
			}
			gpu.VRAMUsedBytes = usedBytes
			gpu.VRAMUsedStatus = "measured"
			gpu.MemoryUtilizationPercent = float64(usedBytes) / float64(gpu.VRAMBytes) * 100
			gpu.MemoryUtilizationStatus = "measured"
		}
		gpus = append(gpus, gpu)
	}
	if len(gpus) == 0 {
		return nil, fmt.Errorf("IOAccelerator entries exposed no PerformanceStatistics")
	}
	return gpus, nil
}

// CollectDarwinTelemetry reads native macOS accelerator counters for the GPU
// collector without requiring a full device-tree walk on each poll.
func (c Collector) CollectDarwinTelemetry(ctx context.Context) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	c = c.withDefaults()
	snap := Snapshot{OS: c.GOOS, Arch: c.GOARCH, ProbeStatuses: map[string]string{}, FieldProvenance: map[string]Provenance{}}
	if c.GOOS != "darwin" {
		return snap, fmt.Errorf("darwin GPU telemetry is only available on macOS")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	out, err := c.Commands.Run(ctx, "/usr/sbin/ioreg", "-r", "-c", "IOAccelerator", "-k", "PerformanceStatistics", "-a")
	if err != nil {
		snap.ProbeStatuses["darwin_gpu_telemetry"] = scenarioruntime.StatusFailed
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("ioreg IOAccelerator: %v", err))
		return snap, fmt.Errorf("darwin GPU telemetry failed: %w", err)
	}
	var profilerOutput string
	if _, lookupErr := c.Commands.LookPath("system_profiler"); lookupErr == nil {
		if profilerBytes, runErr := c.Commands.Run(ctx, "system_profiler", "SPDisplaysDataType"); runErr == nil {
			profilerOutput = string(profilerBytes)
		}
	}
	gpus, parseErr := ParseDarwinIOAcceleratorTelemetry(out, profilerOutput)
	if parseErr != nil {
		snap.ProbeStatuses["darwin_gpu_telemetry"] = scenarioruntime.StatusFailed
		snap.Warnings = append(snap.Warnings, parseErr.Error())
		return snap, parseErr
	}
	now := c.Clock.Now()
	snap.GPUs = gpus
	snap.ProbeStatuses["darwin_gpu_telemetry"] = "ok"
	snap.ProbeStatuses["nvidia_gpu_processes"] = "unsupported"
	snap.FieldProvenance["gpus"] = Provenance{
		SourceKind: SourceKindCommand,
		Source:     "macOS IOKit IOAccelerator PerformanceStatistics",
		ObservedAt: now,
		Confidence: "high",
		Command:    "ioreg -r -c IOAccelerator -k PerformanceStatistics -a",
	}
	return snap, nil
}
