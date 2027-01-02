package collectors

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestNetworkCatalogMatchesMetricContract(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/internal/METRIC_CONTRACT.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	const heading = "## Network telemetry"
	start := strings.Index(doc, heading)
	if start < 0 {
		t.Fatal("network telemetry section is missing from METRIC_CONTRACT.md")
	}
	doc = doc[start+len(heading):]
	if next := strings.Index(doc, "\n## "); next >= 0 {
		doc = doc[:next]
	}
	for _, signal := range networkSignalCatalog {
		if signal.Key == "" || signal.Meaning == "" || signal.Kind == "" || signal.Unit == "" || signal.Freshness == "" || signal.Capability == "" || signal.Linux == "" || signal.Darwin == "" || signal.Windows == "" || signal.Unsupported == "" {
			t.Errorf("incomplete network signal contract: %+v", signal)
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
			t.Errorf("catalogued network signal %q is absent from METRIC_CONTRACT.md", signal.Key)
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
				t.Errorf("network catalog column %d for %q = %q, want %q", i+1, signal.Key, got[i], want[i])
			}
		}
	}
}

func TestNativeInterfaceProjectionPreservesBaselineAndMeasuredRates(t *testing.T) {
	tracker := newCounterRateTracker()
	first := time.Unix(100, 0).UTC()
	counters := map[string]uint64{"bytes_recv": 100, "bytes_sent": 200, "packets_recv": 10, "packets_sent": 20}
	row, err := nativeNetworkInterfaceRow("eth0", "00:11", true, counters, tracker, 20*time.Second, "native fixture", first)
	if err != nil {
		t.Fatal(err)
	}
	if row["received_bytes_rate_status"] != "not_yet_sampled" || row["received_bytes_per_second"] != nil {
		t.Fatalf("first native sample manufactured a rate: %+v", row)
	}
	counters["bytes_recv"], counters["packets_recv"] = 300, 14
	row, err = nativeNetworkInterfaceRow("eth0", "00:11", true, counters, tracker, 20*time.Second, "native fixture", first.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if row["received_bytes_rate_status"] != "measured" || row["received_bytes_per_second"] != float64(20) || row["received_packets_per_second"] != float64(0.4) {
		t.Fatalf("second native sample lost rate: %+v", row)
	}
	if row["provenance"] != "native fixture" || row["observed_at"] != first.Add(10*time.Second) || row["hardware_address"] != "00:11" || row["up"] != true {
		t.Fatalf("native row lost identity or evidence: %+v", row)
	}
	counters["bytes_recv"] = ^uint64(0)
	_, err = nativeNetworkInterfaceRow("eth0", "", true, counters, tracker, 20*time.Second, "native fixture", first.Add(11*time.Second))
	if err == nil || !strings.Contains(err.Error(), "exceeds int64") {
		t.Fatalf("overflowing native counter returned err=%v", err)
	}

	macCounters := map[string]uint64{"bytes_recv": 0, "bytes_sent": 0, "packets_recv": 0, "packets_sent": 0}
	row, err = nativeNetworkInterfaceRow("en0", "", true, macCounters, newCounterRateTracker(), 20*time.Second, "native fixture", first)
	if err != nil {
		t.Fatal(err)
	}
	if row["transmit_drops_status"] != "unsupported" || row["transmit_drops"] != nil {
		t.Fatalf("missing native counter was turned into a measured zero: %+v", row)
	}
}

func TestNativePacketCounterSumIncludesNonUnicastAndFailsOnOverflow(t *testing.T) {
	got, err := addNativePacketCounters(12, 3)
	if err != nil || got != 15 {
		t.Fatalf("packet sum = %d, err=%v; want 15", got, err)
	}
	if _, err := addNativePacketCounters(^uint64(0), 1); err == nil {
		t.Fatal("overflowing non-unicast packet addition was accepted")
	}
}
