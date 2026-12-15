package collectors

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/devicegraph"
)

type fixedCPUDeviceGraph struct{ graph devicegraph.Graph }

func (p fixedCPUDeviceGraph) DeviceGraph(context.Context) devicegraph.Graph { return p.graph }

func TestCPUCollectorSeparatesTemperatureFromThrottleEvidence(t *testing.T) {
	observedAt := time.Now().Add(-time.Second).UTC()
	collector := NewCPUCollector()
	collector.SetInterval(10 * time.Second)
	collector.SetDeviceGraphProvider(fixedCPUDeviceGraph{graph: devicegraph.Graph{
		CollectedAt: observedAt,
		Devices: []devicegraph.Device{{Class: devicegraph.ClassThermalSensor, Readings: map[string]float64{
			"temperature_celsius":  78,
			"setpoint_max_celsius": 95,
		}}},
	}})

	data, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data.Values["thermal_temperature_celsius_status"] != "measured" || data.Values["thermal_temperature_celsius"] != float64(78) {
		t.Fatalf("thermal temperature = (%v, %v), want measured 78 C", data.Values["thermal_temperature_celsius_status"], data.Values["thermal_temperature_celsius"])
	}
	if got, ok := data.Values["thermal_temperature_celsius_observed_at"].(time.Time); !ok || !got.Equal(observedAt) {
		t.Fatalf("temperature observation time = %#v, want source time %s", data.Values["thermal_temperature_celsius_observed_at"], observedAt)
	}
	if data.Values["thermal_throttle_evidence_status"] != "unsupported" {
		t.Fatalf("throttle counter state = %v, want unsupported", data.Values["thermal_throttle_evidence_status"])
	}
	if _, exists := data.Values["thermal_throttle_evidence"]; exists {
		t.Fatal("temperature was projected as a CPU throttle counter")
	}
}

func TestCPUCollectorMarksOldCachedThermalObservationStale(t *testing.T) {
	collector := NewCPUCollector()
	collector.SetInterval(time.Second)
	collector.SetDeviceGraphProvider(fixedCPUDeviceGraph{graph: devicegraph.Graph{
		CollectedAt: time.Now().Add(-time.Minute),
		Devices:     []devicegraph.Device{{Class: devicegraph.ClassThermalSensor, Readings: map[string]float64{"temperature_celsius": 78}}},
	}})
	data, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data.Values["thermal_temperature_celsius_status"] != "stale" {
		t.Fatalf("thermal temperature state = %v, want stale", data.Values["thermal_temperature_celsius_status"])
	}
	if _, exists := data.Values["thermal_temperature_celsius"]; exists {
		t.Fatal("stale thermal temperature retained a numeric reading")
	}
}

func TestCPUCollectorCatalogResolvesEverySignal(t *testing.T) {
	data, err := NewCPUCollector().Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, signal := range cpuSignalCatalog {
		status, ok := data.Values[signal.Key+"_status"].(string)
		if !ok || status == "" {
			t.Errorf("signal %q has no resolved state", signal.Key)
			continue
		}
		if status == "measured" {
			if _, present := data.Values[signal.Key]; !present {
				t.Errorf("signal %q is measured without a value", signal.Key)
			}
		}
	}
}

func TestCPUCatalogMatchesMetricContract(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/internal/METRIC_CONTRACT.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	const heading = "## CPU signal catalog"
	sectionStart := strings.Index(doc, heading)
	if sectionStart < 0 {
		t.Fatal("CPU signal catalog section is missing from METRIC_CONTRACT.md")
	}
	doc = doc[sectionStart+len(heading):]
	if nextSection := strings.Index(doc, "\n## "); nextSection >= 0 {
		doc = doc[:nextSection]
	}
	for _, signal := range cpuSignalCatalog {
		var row string
		for _, line := range strings.Split(doc, "\n") {
			if strings.HasPrefix(line, "| "+signal.Key+" | ") {
				row = line
				break
			}
		}
		if row == "" {
			t.Errorf("catalogued CPU signal %q is absent from METRIC_CONTRACT.md", signal.Key)
			continue
		}
		cells := strings.Split(row, "|")
		if len(cells) != 13 {
			t.Errorf("catalog row for %q has %d columns, want 11", signal.Key, len(cells)-2)
			continue
		}
		for _, column := range []struct{ name, got, want string }{
			{"meaning", strings.TrimSpace(cells[2]), signal.Meaning},
			{"kind", strings.TrimSpace(cells[3]), signal.Kind},
			{"unit", strings.TrimSpace(cells[4]), signal.Unit},
			{"capability", strings.Trim(strings.TrimSpace(cells[6]), "`"), signal.Capability},
		} {
			if column.got != column.want {
				t.Errorf("%s for %q = %q, catalog says %q", column.name, signal.Key, column.got, column.want)
			}
		}
		if strings.TrimSpace(cells[5]) == "" || signal.Meaning == "" || signal.Freshness == "" || signal.Capability == "" || signal.Unit == "" || signal.Tier < 1 || signal.Tier > 3 {
			t.Errorf("incomplete observation contract for %q: %+v", signal.Key, signal)
		}
		for platform, backend := range map[string]string{"linux": signal.Linux, "darwin": signal.Darwin, "windows": signal.Windows, "unsupported": signal.Unsupported} {
			if backend == "" {
				t.Errorf("%s backend/refusal missing for %q", platform, signal.Key)
			}
		}
	}
}

func TestCPUCollectorHasNoPlatformBranch(t *testing.T) {
	raw, err := os.ReadFile("cpu.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "collectorOS") || strings.Contains(string(raw), "runtime.GOOS") {
		t.Fatal("cpu.go must remain platform-neutral")
	}
}

func TestCPUCatalogUsesMechanismRefusals(t *testing.T) {
	for _, s := range cpuSignalCatalog {
		for _, refusal := range []string{s.Darwin, s.Windows, s.Unsupported} {
			if strings.HasPrefix(refusal, "refuse: ") && strings.TrimSpace(strings.TrimPrefix(refusal, "refuse: ")) == runtime.GOOS {
				t.Errorf("%s refusal names only an operating system", s.Key)
			}
		}
	}
}
