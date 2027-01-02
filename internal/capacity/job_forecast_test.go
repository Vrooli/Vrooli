package capacity

import (
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

func TestJobWindowsRequireCompleteRun(t *testing.T) {
	now := time.Date(2026, 11, 1, 4, 35, 0, 0, time.UTC)
	var snap hostinventory.Snapshot
	snap.CPU.Cores = 4
	snap.CPU.Utilization = &hostinventory.CPUUtilization{Busy: 0.5}
	snap.Memory.TotalBytes = 16 << 30
	requests := []CapacityRequest{{ResourceKind: ResourceKindCPU, PreferredBytes: 1000}, {ResourceKind: ResourceKindRAM, PreferredBytes: 8 << 30}}
	first := now.Truncate(time.Hour).Add(time.Hour)
	var hours []UsageHour
	for i := 0; i < 4; i++ {
		at := first.Add(time.Duration(i-168) * time.Hour)
		hours = append(hours, UsageHour{Pool: kernel.CPU, Hour: at, FirmMean: 3000, Samples: 1})
		if i != 0 {
			hours = append(hours, UsageHour{Pool: kernel.RAM, Hour: at, FirmPeak: 8 << 30, Samples: 1})
		}
	}
	hours[len(hours)-1].FirmPeak++
	got := JobWindows(snap, requests, hours, now, 61*time.Minute)
	if len(got) != 23 || got[0].Outlook != "unknown" || got[1].Outlook != "room" || got[2].Outlook != "tight" || got[2].LimitingPools[0] != "ram" || got[1].End.Sub(first) != 121*time.Minute {
		t.Fatalf("unexpected candidates: %+v", got)
	}
	if exact := JobWindows(snap, requests, hours, now, time.Hour); len(exact) != 24 || exact[2].Outlook != "room" {
		t.Fatalf("end boundary counted: %+v", exact)
	}
	if day := JobWindows(snap, requests, hours, now, 24*time.Hour); len(day) != 1 || day[0].Outlook != "unknown" {
		t.Fatalf("day: %+v", day)
	}
}

// Only Linux measures how busy the processor is. A Mac goes by its load, and a
// computer without either still knows its memory. Being short of processor makes
// work slower, being short of memory ends it, so only the first may stay open.
func TestJobWindowsWithoutAProcessorReading(t *testing.T) {
	now := time.Date(2026, 11, 1, 4, 35, 0, 0, time.UTC)
	first := now.Truncate(time.Hour).Add(time.Hour)
	week := func(pool kernel.Pool, use int64) UsageHour {
		return UsageHour{Pool: pool, Hour: first.Add(-168 * time.Hour), FirmMean: use, FirmPeak: use, Samples: 1}
	}
	memory := week(kernel.RAM, 2<<30)
	for name, c := range map[string]struct {
		load     float64
		measured bool
		cores    int64
		hours    []UsageHour
		outlook  string
		missing  string
		limiting string
	}{
		"by its load, with room":               {load: 0.25, cores: 1, hours: []UsageHour{memory, week(kernel.CPU, 2000)}, outlook: "room", missing: "cpu"},
		"by its load, usually busy then":       {load: 0.25, cores: 1, hours: []UsageHour{memory, week(kernel.CPU, 7500)}, outlook: "tight", limiting: "cpu"},
		"by its load, without a record":        {load: 0.25, cores: 1, hours: []UsageHour{memory}, outlook: "room", missing: "cpu"},
		"no load either":                       {cores: 1, hours: []UsageHour{memory, week(kernel.CPU, 0)}, outlook: "room", missing: "cpu"},
		"more cores than it has":               {load: 0.25, cores: 9, hours: []UsageHour{memory}, outlook: "tight", limiting: "cpu"},
		"by its load, memory usually full":     {load: 0.25, cores: 1, hours: []UsageHour{week(kernel.RAM, 15<<30)}, outlook: "tight", missing: "cpu", limiting: "ram"},
		"by its load, memory without a record": {load: 0.25, cores: 1, hours: []UsageHour{week(kernel.CPU, 2000)}, outlook: "unknown", missing: "cpu ram"},
		"measured, with a gap in the record":   {measured: true, cores: 1, hours: []UsageHour{memory}, outlook: "unknown", missing: "cpu"},
	} {
		var snap hostinventory.Snapshot
		snap.CPU.Cores = 8
		snap.Load.NormalizedLoad1 = c.load
		if c.measured {
			snap.CPU.Utilization = &hostinventory.CPUUtilization{Busy: 0.25}
		}
		snap.Memory.TotalBytes, snap.Memory.AvailableBytes = 16<<30, 12<<30
		requests := []CapacityRequest{{ResourceKind: ResourceKindCPU, PreferredBytes: c.cores * 1000}, {ResourceKind: ResourceKindRAM, PreferredBytes: 4 << 30}}
		got := JobWindows(snap, requests, c.hours, now, time.Hour)[0]
		if got.Outlook != c.outlook || strings.Join(got.MissingPools, " ") != c.missing || strings.Join(got.LimitingPools, " ") != c.limiting {
			t.Errorf("%s: %s, not known %v, short of %v; want %s, %q, %q", name, got.Outlook, got.MissingPools, got.LimitingPools, c.outlook, c.missing, c.limiting)
		}
	}
}
