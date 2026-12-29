package appinstall

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/vrooli/internal/appdata"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// VolumeCost covers additional bytes for one installation operation. Peak is
// a conservative admission bound, not an estimate of future user data or OS
// cache growth. Reserve is kept free separately. The identifier is a local
// opaque join key and reveals neither a user path nor a volume serial.
type VolumeCost struct {
	ID             string   `json:"id"`
	Drive          string   `json:"drive,omitempty"`
	Uses           []string `json:"uses"`
	FreeBytes      uint64   `json:"free_bytes"`
	DownloadBytes  uint64   `json:"download_bytes"`
	ReuseBytes     uint64   `json:"reuse_bytes"`
	RetainedBytes  uint64   `json:"retained_bytes"`
	RecoveryBytes  uint64   `json:"recovery_bytes"`
	AllowanceBytes uint64   `json:"allowance_bytes"`
	PeakBytes      uint64   `json:"peak_bytes"`
	ReserveBytes   uint64   `json:"reserve_bytes"`
	// Estimated is true only for a legacy entry with no signed expanded size.
	Estimated bool `json:"estimated,omitempty"`
}

// driveLetter is only a familiar local label. Never expose the user path,
// server name, network share or a device identifier to a renderer.
func driveLetter(volume string) string {
	if len(volume) == 2 && volume[1] == ':' && (volume[0] >= 'A' && volume[0] <= 'Z' || volume[0] >= 'a' && volume[0] <= 'z') {
		return strings.ToUpper(volume)
	}
	return ""
}

type workVolume struct {
	VolumeCost
	unit uint64
}

// Shortage reports the extra room needed on this drive. Keep raw byte
// counts on the plan so a caller can also aggregate a multi-app selection.
// Use purpose names because the drive ID is private and not a user label.
func (v VolumeCost) Shortage() string {
	if v.PeakBytes > math.MaxUint64-v.ReserveBytes {
		return "The space required for this change is too large to measure safely."
	}
	total := v.PeakBytes + v.ReserveBytes
	if total <= v.FreeBytes {
		return ""
	}
	var uses []string
	for _, purpose := range v.Uses {
		label := map[string]string{"apps": "apps", "config": "settings", "data": "saved data", "state": "app state"}[purpose]
		if label != "" && !slices.Contains(uses, label) {
			uses = append(uses, label)
		}
	}
	drive := "the installation drive"
	if len(uses) > 0 {
		drive = "the drive for " + list(uses)
	}
	if letter := driveLetter(v.Drive); letter != "" {
		drive = letter
		if len(uses) > 0 {
			drive += " (" + list(uses) + ")"
		}
	}
	gap := total - v.FreeBytes
	required, available := admissionSize(total, true), admissionSize(v.FreeBytes, false)
	// A 1.8 MiB shortage should not look like a 0.1 GiB disagreement
	// between required and available. Quote both in the same unit.
	if total >= 1<<30 && gap < 1<<30 {
		digits := 2
		if gap < 1<<20 {
			digits = 4
		}
		if gap < 1<<10 {
			digits = 6
		}
		required = admissionUnits(total, 1<<20, "MiB", digits, true)
		available = admissionUnits(v.FreeBytes, 1<<20, "MiB", digits, false)
	}
	return fmt.Sprintf("Free at least %s more on %s, then try again. This change needs %s free, including a %s reserve. Available space is %s.",
		admissionSize(gap, true), drive, required, admissionSize(v.ReserveBytes, true), available)
}

// Round requirements up and available room down to one decimal place.
// Splitting before scaling avoids overflow even at the unsigned limit.
func admissionSize(n uint64, up bool) string {
	unit, suffix := uint64(1<<20), "MiB"
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		unit, suffix = 1<<10, "KiB"
	case n >= 1<<30:
		unit, suffix = 1<<30, "GiB"
	}
	return admissionUnits(n, unit, suffix, 1, up)
}

func admissionUnits(n, unit uint64, suffix string, digits int, up bool) string {
	scale := uint64(1)
	for range digits {
		scale *= 10
	}
	remainder := n % unit * scale
	if up {
		remainder += unit - 1
	}
	whole, fraction := n/unit, remainder/unit
	if fraction == scale {
		whole++
		fraction = 0
	}
	if fraction == 0 {
		return fmt.Sprintf("%d %s", whole, suffix)
	}
	return fmt.Sprintf("%d.%s %s", whole, strings.TrimRight(fmt.Sprintf("%0*d", digits, fraction), "0"), suffix)
}

func volumeAt(path string) (string, uint64, error) {
	return retention.VolumeAt(path)
}

// spaceFor places the download beside the unpacked tree. An archive that
// shipped in the installer is read in place, never downloaded or copied.
// App data can reside on other volumes. Reserve for a verified recovery copy
// before stopping a writer, including room to put a kept copy back.
func (a *Apps) spaceFor(ctx context.Context, p *Plan, look appdata.Look, wanted DataCopy) (bool, error) {
	if p.Wish.Action == ActionRemove && wanted.ID == "" {
		return false, nil
	}
	var volumes []*workVolume
	measure := func(usage, path string) (*workVolume, error) {
		id, unit, err := volumeAt(path)
		if err != nil {
			return nil, &DetailError{Sentence: "The installation drive could not be identified. Check the drive and try again.", Detail: err}
		}
		for _, v := range volumes {
			if v.ID == id {
				v.Uses = append(v.Uses, usage)
				return v, nil
			}
		}
		free, err := a.free(path)
		if err != nil || free < 0 {
			return nil, &DetailError{Sentence: "The available space could not be measured. Check the drive and try again.", Detail: errors.Join(err, errors.New("free space unavailable"))}
		}
		// The trial, swap and copy records can each coexist with a durable
		// temporary write. Budget these even when both releases already
		// exist. Small directory, lock and pointer entries need clusters too.
		v := &workVolume{VolumeCost: VolumeCost{ID: id, Uses: []string{usage}, FreeBytes: uint64(free), ReserveBytes: roomToFinish, AllowanceBytes: 6*appdata.MaxRecordBytes + 16*unit}, unit: unit}
		v.Drive = driveLetter(filepath.VolumeName(path))
		volumes = append(volumes, v)
		return v, nil
	}
	apps, err := measure("apps", a.appsRoot)
	if err != nil {
		return false, err
	}
	if p.To != nil && (p.Wish.Action == ActionAdd || p.Wish.Action == ActionUpdate || p.Wish.Action == ActionGoBack) {
		to := p.To
		apps.DownloadBytes = to.DownloadBytes
		if to.Included || to.Reused {
			apps.ReuseBytes = to.ArchiveBytes
		}
		if !to.Reused {
			apps.RetainedBytes = to.ExpandedBytes
			count := to.Entries
			if to.ExpandedBytes == 0 {
				// The extractor's hard limits are safe even for highly
				// compressible legacy archives.
				apps.Estimated = true
				apps.RetainedBytes = component.MaxPackageBytes
				count = component.MaxPackageEntries
			}
			apps.AllowanceBytes += count*apps.unit + maxEntryBytes + maxKeptBytes
		}
	}
	restoring := map[string]appdata.Location{}
	if wanted.ID != "" {
		locations, err := a.dataOf(p.Wish.App).CopyLocations(ctx, wanted.ID)
		if err != nil {
			return false, err
		}
		for _, loc := range locations {
			restoring[loc.Class] = loc
		}
	}
	for _, loc := range look.Locations {
		v, err := measure(loc.Class, loc.Path)
		if err != nil {
			return false, err
		}
		if wanted.ID != "" {
			// The old live directory is kept by renaming it. Only the
			// restored class must be copied into a new directory.
			if err := v.reserveCopy(restoring[loc.Class]); err != nil {
				return false, err
			}
		} else {
			// Keep() writes to the apps drive. Rolling back across volumes
			// additionally needs a waiting directory on the live drive.
			if err := apps.reserveCopy(loc); err != nil {
				return false, err
			}
			if v != apps {
				if err := v.reserveCopy(loc); err != nil {
					return false, err
				}
			}
		}
	}
	fits, minimumFits := true, true
	for _, v := range volumes {
		v.PeakBytes = v.DownloadBytes + v.RetainedBytes + v.AllowanceBytes
		if v.FreeBytes < v.PeakBytes+roomToFinish {
			minimumFits = false
		}
		if !look.Nothing && (v == apps || v.RecoveryBytes > 0) || wanted.ID != "" && v.RecoveryBytes > 0 {
			v.ReserveBytes = roomLeft
		}
		if v.RecoveryBytes > math.MaxUint64-v.PeakBytes-v.ReserveBytes {
			return false, appdata.Refusal("The recovery copy is too large to measure safely.")
		}
		if v.FreeBytes < v.PeakBytes+v.RecoveryBytes+v.ReserveBytes {
			fits = false
		}
	}
	var shortages []string
	for _, v := range volumes {
		if !fits && !a.bundled && p.Wish.WithoutCopy {
			v.RecoveryBytes = 0
			v.ReserveBytes = roomToFinish
		}
		v.PeakBytes += v.RecoveryBytes
		p.Space = append(p.Space, v.VolumeCost)
		if detail := v.Shortage(); detail != "" {
			shortages = append(shortages, detail)
		}
	}
	if !minimumFits || !fits && a.bundled {
		return false, appdata.Refusal(strings.Join(shortages, " "))
	}
	return fits, nil
}

func (v *workVolume) reserveCopy(loc appdata.Location) error {
	// One unit per file covers rounding. Include directories as well. The
	// class root itself is included in the fixed transaction allowance.
	names := uint64(loc.Files) + uint64(max(0, loc.Directories-1))
	if names > (math.MaxUint64-loc.Bytes)/v.unit || loc.Bytes+names*v.unit > math.MaxUint64-v.RecoveryBytes {
		return appdata.Refusal("The recovery copy is too large to measure safely.")
	}
	v.RecoveryBytes += loc.Bytes + names*v.unit
	return nil
}

// checkRecoveryRoom runs after the previous writer has stopped. The archive
// and expanded release are already on disk. Confirm the remaining work still
// fits the same approved volumes and the actual free space before moving data.
func (c *change) checkRecoveryRoom(ctx context.Context) error {
	if !c.bundled || c.plan.Wish.Action == ActionRemove && c.plan.Wish.DataCopy == "" {
		return nil
	}
	store := c.folder.data
	owner, found, err := store.Ownership()
	if err != nil {
		return err
	}
	if !found || owner.Binding != c.folder.owner.Binding {
		return ErrPlanChanged
	}
	look, err := store.Look(ctx)
	if err != nil {
		return err
	}
	selected, err := c.plan.Data.wanted(c.plan.Wish.DataCopy)
	if err != nil {
		return err
	}
	remaining := Plan{Wish: c.plan.Wish}
	fits, err := c.spaceFor(ctx, &remaining, look, selected)
	if err != nil {
		return err
	}
	if !fits || len(c.plan.Space) != len(remaining.Space) {
		return ErrPlanChanged
	}
	for i, cost := range remaining.Space {
		allowed := c.plan.Space[i]
		if allowed.ID != cost.ID || cost.RecoveryBytes > allowed.RecoveryBytes || cost.ReserveBytes > allowed.ReserveBytes {
			return ErrPlanChanged
		}
	}
	return nil
}
