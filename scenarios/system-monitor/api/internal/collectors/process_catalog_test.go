package collectors

import (
	"os"
	"strings"
	"testing"
)

func TestProcessCatalogDefinesPortableSnapshotSignals(t *testing.T) {
	for _, signal := range ProcessSignals() {
		switch signal.Key {
		case "total_process_count", "zombie_count", "high_thread_process_count", "leak_candidate_count":
			if signal.Unit != "processes" {
				t.Errorf("%s unit = %q, want processes", signal.Key, signal.Unit)
			}
		}
	}
	want := map[string]bool{
		"total_process_count":       false,
		"zombie_count":              false,
		"high_thread_process_count": false,
		"high_thread_processes":     false,
		"leak_candidate_count":      false,
	}
	for _, signal := range ProcessSignals() {
		if _, ok := want[signal.Key]; !ok {
			t.Errorf("unexpected process signal %q", signal.Key)
		}
		if want[signal.Key] {
			t.Errorf("duplicate process signal %q", signal.Key)
		}
		want[signal.Key] = true
		for name, value := range map[string]string{
			"meaning": signal.Meaning, "kind": signal.Kind, "unit": signal.Unit,
			"freshness": signal.Freshness, "capability": signal.Capability,
			"Linux": signal.Linux, "macOS": signal.Darwin, "Windows": signal.Windows,
			"unsupported": signal.Unsupported,
		} {
			if strings.TrimSpace(value) == "" {
				t.Errorf("signal %s has no %s", signal.Key, name)
			}
		}
	}
	for key, found := range want {
		if !found {
			t.Errorf("process catalog omits %s", key)
		}
	}
}

func TestProcessCatalogMatchesMetricContract(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/internal/METRIC_CONTRACT.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	const heading = "## Process snapshot signals"
	start := strings.Index(doc, heading)
	if start < 0 {
		t.Fatal("process snapshot signal section is missing from METRIC_CONTRACT.md")
	}
	doc = doc[start+len(heading):]
	if next := strings.Index(doc, "\n## "); next >= 0 {
		doc = doc[:next]
	}
	for _, signal := range processSignalCatalog {
		if signal.Key == "" || signal.Meaning == "" || signal.Kind == "" || signal.Unit == "" || signal.Freshness == "" || signal.Capability == "" || signal.Linux == "" || signal.Darwin == "" || signal.Windows == "" || signal.Unsupported == "" {
			t.Errorf("incomplete process signal contract: %+v", signal)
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
			t.Errorf("catalogued process signal %q is absent from METRIC_CONTRACT.md", signal.Key)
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
				t.Errorf("process catalog column %d for %q = %q, catalog says %q", i+1, signal.Key, got[i], want[i])
			}
		}
	}
}

func TestZombieStateCapabilityDoesNotTurnWindowsIntoMeasuredZero(t *testing.T) {
	for _, tc := range []struct {
		os, status string
	}{
		{os: "linux", status: "measured"},
		{os: "darwin", status: "measured"},
		{os: "windows", status: "unsupported"},
		{os: "freebsd", status: "unsupported"},
	} {
		status, _ := zombieStateCapability(tc.os)
		if status != tc.status {
			t.Errorf("zombieStateCapability(%q) = %q, want %q", tc.os, status, tc.status)
		}
	}
}
