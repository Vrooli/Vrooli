package applibrary

import (
	"errors"
	"math"
	"slices"

	library "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

var (
	ErrSpaceUnknown  = errors.New("We could not measure free space on every drive. Check your storage and try again.")
	ErrSpaceOverflow = errors.New("The space required for these apps is too large to measure safely.")
)

// DriveCosts adds commitments on each actual drive. Apps may share temporary
// space, so adding the peaks is conservative. Leave the largest reserve free
// once on each drive. Preserve the API's order for the person reading it.
func DriveCosts(costs []*library.VolumeCost) ([]*library.VolumeCost, error) {
	byID := make(map[string]*library.VolumeCost)
	var drives []*library.VolumeCost
	for _, cost := range costs {
		if cost.GetId() == "" || cost.FreeBytes == 0 {
			return nil, ErrSpaceUnknown
		}
		drive := byID[cost.Id]
		if drive == nil {
			drive = &library.VolumeCost{Id: cost.Id, Drive: cost.Drive, FreeBytes: cost.FreeBytes}
			drives = append(drives, drive)
			byID[cost.Id] = drive
		}
		if drive.Drive != cost.Drive {
			return nil, ErrSpaceUnknown
		}
		drive.FreeBytes = min(drive.FreeBytes, cost.FreeBytes)
		drive.ReserveBytes = max(drive.ReserveBytes, cost.ReserveBytes)
		drive.Estimated = drive.Estimated || cost.Estimated
		for _, use := range cost.Uses {
			if !slices.Contains(drive.Uses, use) {
				drive.Uses = append(drive.Uses, use)
			}
		}
		if !add(&drive.DownloadBytes, cost.DownloadBytes) || !add(&drive.ReuseBytes, cost.ReuseBytes) ||
			!add(&drive.RetainedBytes, cost.RetainedBytes) || !add(&drive.RecoveryBytes, cost.RecoveryBytes) ||
			!add(&drive.AllowanceBytes, cost.AllowanceBytes) || !add(&drive.PeakBytes, cost.PeakBytes) ||
			drive.ReserveBytes > math.MaxUint64-drive.PeakBytes || drive.RecoveryBytes > math.MaxUint64-drive.RetainedBytes {
			return nil, ErrSpaceOverflow
		}
	}
	return drives, nil
}

func add(total *uint64, value uint64) bool {
	if value > math.MaxUint64-*total {
		return false
	}
	*total += value
	return true
}
