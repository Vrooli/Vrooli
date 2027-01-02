package collectors

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestDiskCatalogMatchesMetricContract(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/internal/METRIC_CONTRACT.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	const heading = "## Disk signal catalog"
	sectionStart := strings.Index(doc, heading)
	if sectionStart < 0 {
		t.Fatal("disk signal catalog section is missing from METRIC_CONTRACT.md")
	}
	doc = doc[sectionStart+len(heading):]
	if nextSection := strings.Index(doc, "\n## "); nextSection >= 0 {
		doc = doc[:nextSection]
	}
	for _, signal := range diskSignalCatalog {
		var row string
		for _, line := range strings.Split(doc, "\n") {
			if strings.HasPrefix(line, "| `"+signal.Key+"` | ") {
				row = line
				break
			}
		}
		if row == "" {
			t.Errorf("catalogued disk signal %q is absent from METRIC_CONTRACT.md", signal.Key)
			continue
		}
		cells := strings.Split(row, "|")
		if len(cells) != 12 {
			t.Errorf("catalog row for %q has %d columns, want 10", signal.Key, len(cells)-2)
			continue
		}
		for _, column := range []struct{ name, got, want string }{
			{"meaning", strings.TrimSpace(cells[2]), signal.Meaning},
			{"kind", strings.TrimSpace(cells[3]), signal.Kind},
			{"unit", strings.TrimSpace(cells[4]), signal.Unit},
			{"freshness", strings.TrimSpace(cells[5]), signal.Freshness},
			{"capability", strings.Trim(strings.TrimSpace(cells[6]), "`"), signal.Capability},
			{"Linux source", strings.Trim(strings.TrimSpace(cells[7]), "`"), signal.Linux},
			{"macOS source", strings.Trim(strings.TrimSpace(cells[8]), "`"), signal.Darwin},
			{"Windows source", strings.Trim(strings.TrimSpace(cells[9]), "`"), signal.Windows},
			{"unsupported behavior", strings.TrimSpace(cells[10]), signal.Unsupported},
		} {
			if column.got != column.want {
				t.Errorf("%s for %q = %q, catalog says %q", column.name, signal.Key, column.got, column.want)
			}
		}
		if signal.Meaning == "" || signal.Kind == "" || signal.Unit == "" || signal.Freshness == "" || signal.Capability == "" || signal.Linux == "" || signal.Darwin == "" || signal.Windows == "" || signal.Unsupported == "" {
			t.Errorf("incomplete disk signal contract: %+v", signal)
		}
	}
}

func TestDiskCollectorEmitsExplicitStateForEveryCatalogSignal(t *testing.T) {
	data, err := NewDiskCollector().Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	observations := map[string]map[string]interface{}{
		"root_filesystem_capacity": data.Values["usage"].(map[string]interface{}),
		"file_descriptors":         data.Values["file_descriptors"].(map[string]interface{}),
		"inotify_watchers":         data.Values["inotify_watchers"].(map[string]interface{}),
	}
	for _, signal := range diskSignalCatalog {
		observation := observations[signal.Key]
		status, ok := observation["status"].(string)
		if !ok || status == "" {
			t.Errorf("signal %q has no resolved status: %#v", signal.Key, observation)
			continue
		}
		if status == "measured" {
			if observation["provenance"] == "" || observation["observed_at"] == nil {
				t.Errorf("measured signal %q lacks source or source time: %#v", signal.Key, observation)
			}
			continue
		}
		for _, key := range []string{"used", "total", "available", "percent", "max", "watches_used", "watches_max", "watches_percent", "instances_used", "instances_max", "instances_percent"} {
			if _, present := observation[key]; present {
				t.Errorf("non-measured signal %q exposes numeric %s=%v", signal.Key, key, observation[key])
			}
		}
	}
}
