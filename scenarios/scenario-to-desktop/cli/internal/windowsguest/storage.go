package windowsguest

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

const (
	storageRoleInstall  = "install"
	storageRoleData     = "data"
	storageRoleStaging  = "staging"
	storageRoleEvidence = "evidence"

	storageStatusComplete = "complete"
	storageStatusPartial  = "partial"

	maxStorageDrives             = 8
	defaultStorageSampleInterval = time.Second
)

// StorageDriveReceipt is one bounded, path-free aggregate observation for one
// local Windows drive. It never names a path, user, volume GUID or label.
type StorageDriveReceipt struct {
	Drive                            string   `json:"drive"`
	Roles                            []string `json:"roles"`
	BaselineFreeBytes                *int64   `json:"baseline_free_bytes"`
	MinFreeBytes                     *int64   `json:"min_free_bytes"`
	FinalFreeBytes                   *int64   `json:"final_free_bytes"`
	MaxObservedDropFromBaselineBytes *int64   `json:"max_observed_drop_from_baseline_bytes"`
	SampleCount                      *int     `json:"sample_count"`
	SampleFailures                   *int     `json:"sample_failures"`
	Status                           string   `json:"status"`
}

type storageDrivePlan struct {
	Drive string
	Root  string
	Roles []string
}

// deriveStoragePlan uses only approved case paths and the evidence directory.
// It never enumerates volumes or inspects user data. Absolute Windows drive
// paths contribute only their drive letter; UNC, device and relative paths are
// ignored and case path validation already refuses them.
func deriveStoragePlan(c ApprovedCase, evidenceDir string) ([]storageDrivePlan, error) {
	byDrive := map[string]map[string]bool{}
	add := func(role, path string) {
		drive, ok := windowsDriveLetter(path)
		if !ok {
			return
		}
		if byDrive[drive] == nil {
			byDrive[drive] = map[string]bool{}
		}
		byDrive[drive][role] = true
	}
	add(storageRoleInstall, c.Installer.Path)
	add(storageRoleInstall, c.RollbackImage.Path)
	add(storageRoleData, c.DataRoot)
	add(storageRoleStaging, c.LabRoot)
	add(storageRoleEvidence, evidenceDir)
	if m := c.ExistingMachine; m != nil {
		add(storageRoleInstall, m.SourceApp.Path)
		add(storageRoleInstall, m.RecoverableBaseline.Path)
		for _, path := range m.OwnedTargets {
			add(storageRoleInstall, path)
		}
		for _, target := range m.OwnedWindowTargets {
			add(storageRoleInstall, target.Path)
		}
		for _, path := range m.AppProfilePaths {
			add(storageRoleData, path)
		}
	}
	if len(byDrive) == 0 {
		return nil, fmt.Errorf("no approved Windows drive is available for storage observation")
	}
	if len(byDrive) > maxStorageDrives {
		return nil, fmt.Errorf("approved storage observation covers %d drives, above the %d-drive bound", len(byDrive), maxStorageDrives)
	}
	drives := make([]string, 0, len(byDrive))
	for drive := range byDrive {
		drives = append(drives, drive)
	}
	sort.Strings(drives)
	plan := make([]storageDrivePlan, 0, len(drives))
	for _, drive := range drives {
		roles := make([]string, 0, len(byDrive[drive]))
		for role := range byDrive[drive] {
			roles = append(roles, role)
		}
		sort.Strings(roles)
		plan = append(plan, storageDrivePlan{Drive: drive, Root: drive + `\`, Roles: roles})
	}
	return plan, nil
}

func windowsDriveLetter(path string) (string, bool) {
	if len(path) < 3 || path[1] != ':' || (path[2] != '\\' && path[2] != '/') {
		return "", false
	}
	letter := path[0]
	if letter >= 'a' && letter <= 'z' {
		letter -= 'a' - 'A'
	}
	if letter < 'A' || letter > 'Z' {
		return "", false
	}
	return string([]byte{letter, ':'}), true
}

func isValidStorageDrive(drive string) bool {
	return len(drive) == 2 && drive[0] >= 'A' && drive[0] <= 'Z' && drive[1] == ':'
}

type storageDriveState struct {
	plan     storageDrivePlan
	baseline int64
	min      int64
	final    int64
	samples  int
	failures int
}

type storageObserver struct {
	host     Host
	interval time.Duration
	drives   []storageDriveState
	stopCh   chan struct{}
	doneCh   chan struct{}
	started  bool
	stopOnce sync.Once
}

func newStorageObserver(c ApprovedCase, evidenceDir string, host Host, interval time.Duration) (*storageObserver, error) {
	plan, err := deriveStoragePlan(c, evidenceDir)
	if err != nil {
		return nil, err
	}
	if interval <= 0 {
		interval = defaultStorageSampleInterval
	}
	observer := &storageObserver{host: host, interval: interval, stopCh: make(chan struct{}), doneCh: make(chan struct{})}
	for _, item := range plan {
		free, err := host.DiskFree(item.Root)
		if err != nil {
			return nil, fmt.Errorf("disk baseline unreadable for drive %s: %w", item.Drive, err)
		}
		observer.drives = append(observer.drives, storageDriveState{
			plan: item, baseline: free, min: free, final: free, samples: 1,
		})
	}
	return observer, nil
}

// start launches the bounded aggregate sampler. stop joins it on every return.
func (o *storageObserver) start() {
	ticker := time.NewTicker(o.interval)
	o.startLoop(ticker.C, ticker.Stop)
}

func (o *storageObserver) startLoop(ticks <-chan time.Time, cleanup func()) {
	if o.started {
		return
	}
	o.started = true
	go func() {
		if cleanup != nil {
			defer cleanup()
		}
		defer close(o.doneCh)
		for {
			select {
			case <-o.stopCh:
				return
			case <-ticks:
				select {
				case <-o.stopCh:
					return
				default:
				}
				o.sample()
			}
		}
	}()
}

func (o *storageObserver) sample() {
	for i := range o.drives {
		drive := &o.drives[i]
		free, err := o.host.DiskFree(drive.plan.Root)
		if err != nil {
			drive.failures++
			continue
		}
		drive.samples++
		if free < drive.min {
			drive.min = free
		}
	}
}

func (o *storageObserver) stop() {
	if !o.started {
		return
	}
	o.stopOnce.Do(func() { close(o.stopCh) })
	<-o.doneCh
}

// finish takes the final observation after stop/join and returns the bounded
// per-drive aggregates. Baseline/final failures are explicit errors, never a
// silent zero or a successful receipt.
func (o *storageObserver) finish() ([]StorageDriveReceipt, error) {
	if !o.started {
		return nil, fmt.Errorf("storage observer was not started before final observation")
	}
	select {
	case <-o.doneCh:
	default:
		return nil, fmt.Errorf("storage observer was not stopped before final observation")
	}
	receipts := make([]StorageDriveReceipt, 0, len(o.drives))
	for i := range o.drives {
		drive := &o.drives[i]
		free, err := o.host.DiskFree(drive.plan.Root)
		if err != nil {
			return nil, fmt.Errorf("disk final observation unreadable for drive %s: %w", drive.plan.Drive, err)
		}
		drive.samples++
		drive.final = free
		if free < drive.min {
			drive.min = free
		}
		status := storageStatusComplete
		if drive.failures > 0 {
			status = storageStatusPartial
		}
		baseline, min, final := drive.baseline, drive.min, drive.final
		maxDrop := baseline - min
		samples, failures := drive.samples, drive.failures
		receipts = append(receipts, StorageDriveReceipt{
			Drive: drive.plan.Drive, Roles: append([]string(nil), drive.plan.Roles...),
			BaselineFreeBytes: &baseline, MinFreeBytes: &min, FinalFreeBytes: &final,
			MaxObservedDropFromBaselineBytes: &maxDrop, SampleCount: &samples, SampleFailures: &failures,
			Status: status,
		})
	}
	return receipts, nil
}

func validateStorageDrives(receipt *Receipt, c ApprovedCase, evidenceDir string) error {
	plan, err := deriveStoragePlan(c, evidenceDir)
	if err != nil {
		return err
	}
	if len(receipt.StorageDrives) == 0 || len(receipt.StorageDrives) > maxStorageDrives || len(receipt.StorageDrives) != len(plan) {
		return fmt.Errorf("storage observation does not exactly cover the approved drives")
	}
	for i, want := range plan {
		got := receipt.StorageDrives[i]
		if got.Drive != want.Drive || !sameStrings(got.Roles, want.Roles) || !isValidStorageDrive(got.Drive) {
			return fmt.Errorf("storage observation drive %q roles or order do not match the approved storage roles", got.Drive)
		}
		if got.BaselineFreeBytes == nil || got.MinFreeBytes == nil || got.FinalFreeBytes == nil ||
			got.MaxObservedDropFromBaselineBytes == nil || got.SampleCount == nil || got.SampleFailures == nil {
			return fmt.Errorf("storage observation for drive %q is missing required bounds or counts", got.Drive)
		}
		baseline, min, final := *got.BaselineFreeBytes, *got.MinFreeBytes, *got.FinalFreeBytes
		maxDrop, samples, failures := *got.MaxObservedDropFromBaselineBytes, *got.SampleCount, *got.SampleFailures
		if baseline < 0 || min < 0 || final < 0 || maxDrop < 0 || samples < 2 || failures < 0 {
			return fmt.Errorf("storage observation for drive %q has invalid bounds or counts", got.Drive)
		}
		if min > baseline || min > final || maxDrop != baseline-min {
			return fmt.Errorf("storage observation for drive %q has inconsistent minimum/drop values", got.Drive)
		}
		switch got.Status {
		case storageStatusComplete:
			if failures != 0 {
				return fmt.Errorf("storage observation for drive %q claims complete status with sample failures", got.Drive)
			}
		case storageStatusPartial:
			if failures == 0 {
				return fmt.Errorf("storage observation for drive %q claims partial status without sample failures", got.Drive)
			}
		default:
			return fmt.Errorf("storage observation for drive %q has unknown status %q", got.Drive, got.Status)
		}
	}
	dataDrive, ok := windowsDriveLetter(c.DataRoot)
	if !ok {
		return fmt.Errorf("approved data_root has no local drive letter")
	}
	for _, drive := range receipt.StorageDrives {
		if drive.Drive == dataDrive {
			if receipt.DiskFreeBeforeBytes != *drive.BaselineFreeBytes || receipt.DiskFreeAfterBytes != *drive.FinalFreeBytes {
				return fmt.Errorf("legacy disk_free_bytes do not match the approved data drive observation")
			}
			return nil
		}
	}
	return fmt.Errorf("storage observation does not cover the approved data drive")
}
