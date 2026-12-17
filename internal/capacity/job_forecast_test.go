package capacity

import (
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
