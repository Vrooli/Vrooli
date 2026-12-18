package gateway

import (
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	sharedtelemetry "github.com/vrooli/ai-provider-go/telemetry"
)

// HostPressureSample contains only aggregate host signals suitable for a
// request receipt. Missing /proc fields stay nil; sampling failure never
// changes inference admission or its result.
type HostPressureSample = sharedtelemetry.HostPressureSample

func captureHostPressure() *HostPressureSample {
	return readHostPressure("/proc", time.Now())
}

func (h *Handlers) hostPressureSnapshot() *HostPressureSample {
	if h == nil || h.HostPressureSnapshot == nil {
		return nil
	}
	return h.HostPressureSnapshot()
}

func readHostPressure(root string, at time.Time) *HostPressureSample {
	sample := &HostPressureSample{ObservedAt: at.UTC().Format(time.RFC3339Nano)}
	if raw, err := os.ReadFile(root + "/meminfo"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			var target **int64
			switch strings.TrimSuffix(fields[0], ":") {
			case "MemTotal":
				target = &sample.MemTotalBytes
			case "MemAvailable":
				target = &sample.MemAvailableBytes
			case "SwapTotal":
				target = &sample.SwapTotalBytes
			case "SwapFree":
				target = &sample.SwapFreeBytes
			}
			if target == nil || fields[2] != "kB" {
				continue
			}
			value, err := strconv.ParseInt(fields[1], 10, 64)
			if err == nil && value >= 0 && value <= math.MaxInt64/1024 {
				bytes := value * 1024
				*target = &bytes
			}
		}
	}
	if raw, err := os.ReadFile(root + "/pressure/cpu"); err == nil {
		sample.CPUSomeAvg10, _ = parsePressureAvg10(string(raw), "some")
	}
	if raw, err := os.ReadFile(root + "/pressure/memory"); err == nil {
		sample.MemorySomeAvg10, _ = parsePressureAvg10(string(raw), "some")
		sample.MemoryFullAvg10, _ = parsePressureAvg10(string(raw), "full")
	}
	if raw, err := os.ReadFile(root + "/pressure/io"); err == nil {
		sample.IOSomeAvg10, _ = parsePressureAvg10(string(raw), "some")
		sample.IOFullAvg10, _ = parsePressureAvg10(string(raw), "full")
	}
	return sample
}

func parsePressureAvg10(raw, kind string) (*float64, bool) {
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != kind {
			continue
		}
		for _, field := range fields[1:] {
			key, value, found := strings.Cut(field, "=")
			if !found || key != "avg10" {
				continue
			}
			parsed, err := strconv.ParseFloat(value, 64)
			if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 || parsed > 100 {
				return nil, false
			}
			return &parsed, true
		}
		return nil, false
	}
	return nil, false
}
