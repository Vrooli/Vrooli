//go:build linux

package collectors

import (
	"os"
	"testing"
)

func TestParseBuddyInfoFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/buddyinfo_linux.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := parseBuddyInfo(string(raw))
	if got.minOrder != 6 {
		t.Fatalf("minimum highest free order = %d, want 6", got.minOrder)
	}
	if got.values["fragmentation_max_free_order"] != 6 {
		t.Fatalf("max order payload = %#v", got.values)
	}
	if _, ok := got.values["buddyinfo_Node0_Normal"]; !ok {
		t.Fatalf("Normal zone missing: %#v", got.values)
	}
	if share, ok := got.values["fragmentation_low_order_share"].(float64); !ok || share < 0 || share > 1 {
		t.Fatalf("low-order share = %#v", got.values["fragmentation_low_order_share"])
	}
}

func TestParseBuddyInfoRetainsSameZoneForEveryNode(t *testing.T) {
	got := parseBuddyInfo("Node 0, zone Normal 0 0 1\nNode 1, zone Normal 0 2 0\n")
	histogram, ok := got.values["buddyinfo"].(map[string]string)
	if !ok || len(histogram) != 2 {
		t.Fatalf("buddyinfo = %#v, want both NUMA nodes", got.values["buddyinfo"])
	}
	if histogram["Node 0 · Normal"] != "[0 0 1]" || histogram["Node 1 · Normal"] != "[0 2 0]" {
		t.Fatalf("node zone histograms = %#v", histogram)
	}
	if _, ok := got.values["buddyinfo_Node0_Normal"]; !ok {
		t.Fatalf("node 0 order counts missing: %#v", got.values)
	}
	if _, ok := got.values["buddyinfo_Node1_Normal"]; !ok {
		t.Fatalf("node 1 order counts missing: %#v", got.values)
	}
}

func TestParseBuddyInfoFullyFragmentedZone(t *testing.T) {
	got := parseBuddyInfo("Node 0, zone Normal 7 0 0 0 0 0 0 0 0 0 0\n")
	if got.minOrder != 0 {
		t.Fatalf("fully fragmented index = %d, want 0", got.minOrder)
	}
}
