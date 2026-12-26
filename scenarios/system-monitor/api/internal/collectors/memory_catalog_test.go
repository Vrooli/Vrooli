package collectors

import (
	"context"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

func TestMemoryCollectorCatalogMatchesMetricContract(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/internal/METRIC_CONTRACT.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	const heading = "## Primary memory observation"
	sectionStart := strings.Index(doc, heading)
	if sectionStart < 0 {
		t.Fatal("primary memory observation section is missing from METRIC_CONTRACT.md")
	}
	doc = doc[sectionStart+len(heading):]
	if nextSection := strings.Index(doc, "\n## "); nextSection >= 0 {
		doc = doc[:nextSection]
	}
	for _, signal := range memorySignalCatalog {
		if signal.Key == "" || signal.Meaning == "" || signal.Kind == "" || signal.Unit == "" || signal.Freshness == "" || signal.Capability == "" || signal.Linux == "" || signal.Darwin == "" || signal.Windows == "" || signal.Unsupported == "" {
			t.Errorf("incomplete memory observation contract: %+v", signal)
			continue
		}
		var row string
		for _, line := range strings.Split(doc, "\n") {
			if strings.HasPrefix(line, "| "+signal.Key+" | ") {
				row = line
				break
			}
		}
		if row == "" {
			t.Errorf("catalogued memory signal %q is absent from METRIC_CONTRACT.md", signal.Key)
			continue
		}
		cells := strings.Split(row, "|")
		if len(cells) != 12 {
			t.Errorf("catalog row for %q has %d columns, want 10", signal.Key, len(cells)-2)
			continue
		}
		got := make([]string, 10)
		for i := range got {
			got[i] = strings.ReplaceAll(strings.TrimSpace(cells[i+1]), "`", "")
		}
		want := []string{signal.Key, signal.Meaning, signal.Kind, signal.Unit, signal.Freshness, signal.Capability, signal.Linux, signal.Darwin, signal.Windows, signal.Unsupported}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("memory catalog column %d for %q = %q, want %q", i+1, signal.Key, got[i], want[i])
			}
		}
	}
}

func TestMemoryDetailsTreatsMeasuredZeroAvailableAsFullyUsed(t *testing.T) {
	collector := NewMemoryCollector()
	details := collector.getMemoryDetails(hostinventory.Snapshot{
		Memory: hostinventory.Memory{TotalBytes: 100, AvailableBytes: 0},
	})
	if details["used"] != 100 || details["available"] != 0 {
		t.Fatalf("memory details = %#v, want 100 used and 0 available", details)
	}
}

func TestMemoryCollectorResolvesCatalogStateAndProvenance(t *testing.T) {
	data, err := NewMemoryCollector().Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, signal := range memorySignalCatalog {
		status, ok := data.Values[signal.Key+"_status"].(string)
		if !ok || status == "" {
			t.Errorf("signal %q has no explicit state: %#v", signal.Key, data.Values)
			continue
		}
		if provenance, ok := data.Values[signal.Key+"_provenance"].(string); !ok || provenance == "" {
			t.Errorf("signal %q has no source", signal.Key)
		}
		value, measured := data.Values[signal.Key]
		if status == "measured" {
			number, ok := value.(float64)
			if !measured || !ok || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 || number > 100 {
				t.Errorf("measured signal %q has invalid value %#v", signal.Key, value)
			}
			observedAt, ok := data.Values[signal.Key+"_observed_at"].(time.Time)
			if !ok || observedAt.IsZero() {
				t.Errorf("measured signal %q has no source observation time", signal.Key)
			}
		} else if measured {
			t.Errorf("unavailable signal %q leaked numeric value %#v with status %s", signal.Key, value, status)
		}
	}
}
