package collectors

import (
	"os"
	"strings"
	"testing"
)

func TestGPUCatalogMatchesMetricContract(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/internal/METRIC_CONTRACT.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	const heading = "## GPU signal catalog"
	start := strings.Index(doc, heading)
	if start < 0 {
		t.Fatal("GPU signal catalog section is missing from METRIC_CONTRACT.md")
	}
	doc = doc[start+len(heading):]
	if next := strings.Index(doc, "\n## "); next >= 0 {
		doc = doc[:next]
	}
	for _, signal := range gpuSignalCatalog {
		if signal.Key == "" || signal.Meaning == "" || signal.Kind == "" || signal.Unit == "" || signal.Freshness == "" || signal.Capability == "" || signal.Linux == "" || signal.Darwin == "" || signal.Windows == "" || signal.Unsupported == "" {
			t.Errorf("incomplete GPU signal contract: %+v", signal)
			continue
		}
		var row string
		for _, line := range strings.Split(doc, "\n") {
			if strings.HasPrefix(line, "| `"+signal.Key+"` | ") {
				row = line
				break
			}
		}
		if row == "" {
			t.Errorf("catalogued GPU signal %q is absent from METRIC_CONTRACT.md", signal.Key)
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
				t.Errorf("GPU catalog column %d for %q = %q, want %q", i+1, signal.Key, got[i], want[i])
			}
		}
	}
}

func TestPlatformMatrixMatchesImplementedGPUBackends(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/reference/platform-capabilities.md")
	if err != nil {
		t.Fatal(err)
	}
	var row string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "| GPU utilization | ") {
			row = line
			break
		}
	}
	if row == "" {
		t.Fatal("GPU utilization row is missing from platform capability matrix")
	}
	cells := strings.Split(row, "|")
	if len(cells) != 7 {
		t.Fatalf("GPU capability row has %d columns; want 5", len(cells)-2)
	}
	for _, index := range []int{2, 4} {
		if !strings.Contains(cells[index], "nvidia-smi") {
			t.Errorf("GPU platform cell %d does not name the implemented nvidia-smi backend: %q", index, cells[index])
		}
	}
	if !strings.Contains(cells[3], "unsupported") {
		t.Errorf("macOS GPU capability cell does not state unsupported: %q", cells[3])
	}
}
