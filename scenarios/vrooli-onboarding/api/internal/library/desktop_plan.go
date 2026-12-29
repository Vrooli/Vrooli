package library

import (
	"context"
	"crypto/sha256"
	"fmt"
	"runtime"
	"slices"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/packages/proto/contracts/applibrary"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/proto"
)

// desktopBinding joins the account's settings and installation to exactly
// the library revision we inspected. Local paths never leave this process.
func (l *Library) desktopBinding(ctx context.Context, revision string) (string, error) {
	var settingsRevision string
	if l.Settings != nil {
		doc, err := l.Settings(ctx)
		if err != nil {
			return "", err
		}
		settingsRevision = operatorstate.Revision(doc)
	}
	machine, err := proto.MarshalOptions{Deterministic: true}.Marshal(l.ThisComputer())
	if err != nil {
		return "", err
	}
	data := []string{runtime.GOOS, runtime.GOARCH, string(machine), l.Files.Root, l.Files.Home, l.Installation.StateRoot, l.Installation.Source, appinstall.DesktopPin(), settingsRevision, revision}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%q", data)))), nil
}

func (p *planning) mayAdd(app *libraryv1.App) bool {
	if !p.Library.Files.Bundled || Reviewable(app.GetEligibility()) {
		return true
	}
	reason := app.GetEligibility().GetReason()
	if reason == "" {
		reason = "We could not verify this app. Check for a working version before adding it."
	}
	p.block("%s", reason)
	return false
}

func packageCost(change *libraryv1.Change, planned appinstall.Plan) {
	if to := planned.To; to != nil {
		change.Version, change.Included, change.Reused = to.Version, to.Included, to.Reused
		if to.Included || to.Reused || planned.Wish.Action == appinstall.ActionGoBack {
			change.DownloadBytes = proto.Uint64(0)
		} else if to.DownloadBytes > 0 {
			change.DownloadBytes = proto.Uint64(to.DownloadBytes)
		}
	}
	change.Space = wireSpace(planned.Space)
}

func wireSpace(volumes []appinstall.VolumeCost) []*libraryv1.VolumeCost {
	var space []*libraryv1.VolumeCost
	for _, cost := range volumes {
		space = append(space, &libraryv1.VolumeCost{
			Id: cost.ID, Drive: cost.Drive, Uses: slices.Clone(cost.Uses), FreeBytes: cost.FreeBytes, DownloadBytes: cost.DownloadBytes,
			ReuseBytes: cost.ReuseBytes, RetainedBytes: cost.RetainedBytes, RecoveryBytes: cost.RecoveryBytes,
			AllowanceBytes: cost.AllowanceBytes, PeakBytes: cost.PeakBytes, ReserveBytes: cost.ReserveBytes, Estimated: cost.Estimated,
		})
	}
	return space
}

// Individual packages plan against availability before any writes. Reserve
// room for the entire selection on each actual drive before the first write.
// Addition is conservative because two steps may share temporary space.
func (p *planning) checkSpace() {
	var costs []*libraryv1.VolumeCost
	for _, step := range p.plan.Steps {
		costs = append(costs, step.Change.GetSpace()...)
	}
	drives, err := applibrary.DriveCosts(costs)
	if err != nil {
		p.block("%s", err)
		return
	}
	for _, drive := range drives {
		cost := appinstall.VolumeCost{Drive: drive.Drive, Uses: drive.Uses, FreeBytes: drive.FreeBytes, PeakBytes: drive.PeakBytes, ReserveBytes: drive.ReserveBytes}
		if reason := cost.Shortage(); reason != "" {
			p.block("%s", reason)
		}
	}
}
