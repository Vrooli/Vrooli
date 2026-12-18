package capacity

import (
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	"google.golang.org/protobuf/encoding/protojson"
	"strings"
	"testing"
)

func TestGPUReadingsPreservePresence(t *testing.T) {
	var device capacitypb.GpuCapacity
	if err := protojson.Unmarshal([]byte(`{"usedBytes":"0","memoryUtilizationPercent":0}`), &device); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(gpuReadings(&device), "\n")
	for _, want := range []string{"Measured: 0 B", "Free: unavailable", "Reserved: unavailable", "Memory utilization: 0.0%", "Total: unavailable"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q: %s", want, text)
		}
	}
}
