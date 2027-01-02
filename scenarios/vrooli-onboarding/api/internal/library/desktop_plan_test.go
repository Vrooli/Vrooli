package library

import (
	"context"
	"math"
	"testing"

	"github.com/vrooli/vrooli/internal/appinstall"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

func TestDesktopChangeBindsCostsButRemeasuresFreeSpace(t *testing.T) {
	change := &libraryv1.Change{}
	pkg := appinstall.Plan{To: &appinstall.Release{Version: "1.3", Included: true},
		Space: []appinstall.VolumeCost{{ID: "d", Drive: "C:", Uses: []string{"apps"}, FreeBytes: 1024, ReuseBytes: 8, RetainedBytes: 30, AllowanceBytes: 10, RecoveryBytes: 3, PeakBytes: 43, ReserveBytes: 20}}}
	packageCost(change, pkg)
	if change.DownloadBytes == nil || change.GetDownloadBytes() != 0 || !change.Included || change.Version != "1.3" || len(change.Space) != 1 || change.Space[0].ReuseBytes != 8 || change.Space[0].Drive != "C:" {
		t.Fatal(change)
	}
	plan := Plan{desktopBinding: "one", Steps: []Step{{Change: change}}}
	digest := plan.digest()
	change.Space[0].FreeBytes = 96
	if plan.digest() != digest || change.Space[0].FreeBytes != 96 {
		t.Fatal("measuring free space changed the contract")
	}
	change.Space[0].ReserveBytes++
	if plan.digest() == digest {
		t.Fatal("reserve omitted from consent")
	}
	change.Space[0].ReserveBytes--
	plan.desktopBinding = "two"
	if plan.digest() == digest {
		t.Fatal("account or target omitted from consent")
	}
	pkg.To = &appinstall.Release{Version: "unknown"}
	unknown := &libraryv1.Change{}
	packageCost(unknown, pkg)
	if unknown.DownloadBytes != nil {
		t.Fatal("unknown download reported as zero")
	}
}

func TestDesktopSpaceChecksWholeSelectionByDrive(t *testing.T) {
	step := func(id string, peak, free uint64) Step {
		return Step{Change: &libraryv1.Change{Space: []*libraryv1.VolumeCost{{Id: id, PeakBytes: peak, FreeBytes: free, ReserveBytes: 10}}}}
	}
	for _, tc := range []struct {
		name    string
		steps   []Step
		blocked bool
	}{
		{"shared drive one reserve", []Step{step("a", 60, 100), step("a", 30, 100)}, false},
		{"combined peak", []Step{step("a", 60, 100), step("a", 31, 100)}, true},
		{"smaller later reading", []Step{step("a", 60, 100), step("a", 30, 99)}, true},
		{"separate drives", []Step{step("a", 60, 100), step("b", 31, 100)}, false},
		{"unknown drive", []Step{step("", 30, 100)}, true},
		{"unmeasured drive", []Step{step("a", 30, 0)}, true},
		{"overflow", []Step{step("a", math.MaxUint64-10, math.MaxUint64), step("a", 60, math.MaxUint64)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := planning{plan: Plan{Steps: tc.steps}}
			p.checkSpace()
			if (len(p.plan.Blockers) != 0) != tc.blocked {
				t.Fatal(p.plan.Blockers)
			}
		})
	}
}

type recoveryShortfall struct{}

func (recoveryShortfall) Plan(_ context.Context, w appinstall.Wish) (appinstall.Plan, error) {
	return appinstall.Plan{Wish: w, Blocked: "No room for a recovery copy.", Space: []appinstall.VolumeCost{
		{ID: "disk", Drive: "C:", FreeBytes: 100, PeakBytes: 40, ReserveBytes: 70, RecoveryBytes: 5},
	}}, nil
}

func TestRefusedDesktopPackageHasMeasuredCostsButNoExecutableStep(t *testing.T) {
	p := planning{Planner: &Planner{Library: New(Config{Files: &Files{Bundled: true}}), Packages: recoveryShortfall{}}, ctx: t.Context()}
	_, ok, err := p.changePackage(appinstall.Wish{Action: appinstall.ActionUpdate}, &libraryv1.App{Id: "kitchen", Name: "Kitchen"}, false)
	if err != nil || ok || len(p.plan.Blockers) != 1 || len(p.plan.Steps) != 0 || len(p.plan.BlockedSpace) != 1 {
		t.Fatal(err, p.plan)
	}
	cost := p.plan.BlockedSpace[0]
	if cost.Drive != "C:" || cost.RecoveryBytes != 5 || cost.PeakBytes+cost.ReserveBytes <= cost.FreeBytes {
		t.Fatal(cost)
	}
}
