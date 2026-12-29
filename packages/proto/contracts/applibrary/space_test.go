package applibrary

import (
	"math"
	"strings"
	"testing"

	library "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

func TestDriveCostsSharesOnlyReserveAndUsesLowestMeasurement(t *testing.T) {
	costs := []*library.VolumeCost{
		{Id: "v", Drive: "C:", Uses: []string{"apps"}, FreeBytes: 110, ReserveBytes: 12, PeakBytes: 24, RetainedBytes: 9},
		{Id: "elsewhere", Drive: "D:", Uses: []string{"data"}, FreeBytes: 22, ReserveBytes: 1, PeakBytes: 10},
		{Id: "v", Drive: "C:", Uses: []string{"apps", "data"}, FreeBytes: 100, ReserveBytes: 9, PeakBytes: 13, RetainedBytes: 4, Estimated: true},
	}
	drives, err := DriveCosts(costs)
	if err != nil || len(drives) != 2 {
		t.Fatal(drives, err)
	}
	d := drives[0]
	if d.FreeBytes != 100 || d.ReserveBytes != 12 || d.PeakBytes != 37 || d.RetainedBytes != 13 || !d.Estimated || strings.Join(d.Uses, ",") != "apps,data" || drives[1].Drive != "D:" {
		t.Fatal(drives)
	}
	if costs[0].PeakBytes != 24 {
		t.Fatal("mutated the plan")
	}
}

func TestDriveCostsRejectsUnknownAndOverflow(t *testing.T) {
	for _, bad := range []*library.VolumeCost{nil, {}, {Id: "v"}, {Id: "v", Drive: "D:", FreeBytes: 1}, {Id: "v", FreeBytes: 10, PeakBytes: math.MaxUint64}, {Id: "v", FreeBytes: 10, ReserveBytes: math.MaxUint64}} {
		if _, err := DriveCosts([]*library.VolumeCost{{Id: "v", FreeBytes: 10, PeakBytes: 1}, bad}); err == nil {
			t.Fatal(bad)
		}
	}
}
