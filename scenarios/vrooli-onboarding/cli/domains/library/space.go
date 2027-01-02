package library

import (
	"fmt"
	"math"
	"strings"

	"github.com/vrooli/vrooli/packages/proto/contracts/applibrary"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

func measured(bytes uint64) string {
	if bytes == 0 {
		return "none"
	}
	const unit = 1 << 20
	return fmt.Sprintf("%d MiB", 1+(bytes-1)/unit)
}

// Costs describes the same drives and conservative peak the installer uses.
// A missing measurement is never a zero-price claim.
func Costs(plan *libraryv1.PlanChangeResponse) []string {
	var costs []*libraryv1.VolumeCost
	var download uint64
	unknown := false
	for _, change := range plan.Changes {
		costs = append(costs, change.GetSpace()...)
		switch change.GetKind() {
		case libraryv1.ChangeKind_CHANGE_KIND_ADD_APP, libraryv1.ChangeKind_CHANGE_KIND_UPDATE_APP, libraryv1.ChangeKind_CHANGE_KIND_INSTALL_PART, libraryv1.ChangeKind_CHANGE_KIND_CHANGE_COMPUTER:
			if change.DownloadBytes == nil {
				unknown = true
			}
		}
		if change.GetDownloadBytes() > math.MaxUint64-download {
			unknown = true
		} else {
			download += change.GetDownloadBytes()
		}
	}
	costs = append(costs, plan.BlockedSpace...)
	var lines []string
	switch {
	case unknown || len(plan.BlockedSpace) > 0:
		lines = append(lines, "The total download could not be confirmed.")
	case download > 0 || len(costs) > 0:
		lines = append(lines, "Extra download: "+measured(download)+".")
	}
	drives, err := applibrary.DriveCosts(costs)
	if err != nil {
		return append(lines, err.Error())
	}
	for _, d := range drives {
		drive := d.Drive
		if drive == "" {
			drive = "Drive for " + strings.Join(d.Uses, ", ")
		}
		lines = append(lines, fmt.Sprintf("%s · %s added to disk, included in the %s peak during setup. Keep %s free after that. %d MiB is available.", drive, measured(d.RetainedBytes+d.RecoveryBytes), measured(d.PeakBytes), measured(d.ReserveBytes), d.FreeBytes>>20))
	}
	return lines
}
