package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/destinations"
	destinationmocks "data-backup-manager/internal/destinations/mocks"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/failures"
	"data-backup-manager/internal/makeway"
	"data-backup-manager/internal/runs"
	runmocks "data-backup-manager/internal/runs/mocks"
	"data-backup-manager/internal/sources"
	"data-backup-manager/internal/sysmounts"
	backupmocks "data-backup-manager/internal/testutil/mocks"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

// usbDrive answers for a mounted drive with room left.
type usbDrive struct {
	identity destinationreadiness.DeviceIdentity
}

func (d usbDrive) InspectDevice(context.Context, destinationreadiness.DeviceIdentity) (destinationreadiness.Inspection, error) {
	return destinationreadiness.Inspection{
		Identity: d.identity, Mounted: true, LocationExists: true, LocationIsDirectory: true,
		FilesystemState: sysmounts.FilesystemStateClean, FreeBytes: 1 << 40,
	}, nil
}

func (d usbDrive) Analyze(ctx context.Context, in destinationreadiness.AnalyzeInput) (destinationreadiness.Report, error) {
	return destinationreadiness.NewService(d, nil).Analyze(ctx, in)
}

func (d usbDrive) Inspect(ctx context.Context, _ string) (destinationreadiness.Inspection, error) {
	return d.InspectDevice(ctx, d.identity)
}

func (d usbDrive) WriteProbe(context.Context, string) (destinationreadiness.WriteProbeResult, error) {
	return destinationreadiness.WriteProbeResult{Ran: true, Passed: true}, nil
}

type freeLease struct{}

func (freeLease) Acquire(context.Context, destinationreadiness.DeviceIdentity) (func(), error) {
	return func() {}, nil
}

// slowly works for d, or until ctx ends as a killed command does.
func slowly(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return errors.New("resource-kopia: signal: killed")
	}
}

// A whole run against a disk on which nothing about the repository can be found
// out within minutes, with a verification reading from it.
func TestABackupSucceedsOnASlowDisk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mount, home := t.TempDir(), t.TempDir()
		usb := usbDrive{destinationreadiness.DeviceIdentity{DevicePath: "/dev/usb1", Mountpoint: mount, Filesystem: "ext4", UUID: "usb", Serial: "usb", TotalBytes: 2 << 40}}
		store := destinations.Destination{
			ID: "usb", Name: "usb", BackendKind: destinations.BackendFilesystem, RelativePath: "backups", Location: filepath.Join(mount, "backups"),
			SecretRef: "ref", CapBytes: 1 << 40, CapPolicy: destinations.CapPolicyAlertBlock, DeviceIdentity: &usb.identity,
		}
		store.RepositoryLocation = destinations.RepositoryPathFor(store.Location, store.Name)
		require.NoError(t, os.MkdirAll(store.RepositoryLocation, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(store.RepositoryLocation, "kopia.repository.f"), []byte(`{"uniqueID":"one"}`), 0o600))
		bundle := &destinations.FSBundleWriter{}
		require.NoError(t, bundle.WriteMetadata(t.Context(), destinations.BundleMetadata{
			DestinationID: store.ID, Name: store.Name, Backend: string(store.BackendKind), BundleRoot: store.Location,
			RelativePath: store.RelativePath, RepositoryPath: store.RepositoryLocation, SecretRef: store.SecretRef,
		}))
		registered := destinationmocks.NewFakeRepository()
		_, err := registered.Create(t.Context(), store)
		require.NoError(t, err)

		kopia := &backupmocks.FakeKopiaEngine{
			SnapshotListFn: func(ctx context.Context, _, _ string) ([]engine.Snapshot, error) {
				return nil, slowly(ctx, 20*time.Minute)
			},
			RepoStatusFn: func(ctx context.Context, _ string) (engine.RepoStatus, error) {
				_ = slowly(ctx, 90*time.Second)
				return engine.RepoStatus{}, errors.New("kopia repository status: signal: killed")
			},
			RepoStatsFn: func(ctx context.Context, _ string) (engine.RepoStats, error) {
				t.Error("a backup measured the repository")
				return engine.RepoStats{}, slowly(ctx, 5*time.Hour)
			},
			SnapshotCreateFn: func(ctx context.Context, _, path string, _ engine.SnapshotMetadata) (engine.Snapshot, error) {
				return engine.Snapshot{ID: "snap", Source: path}, slowly(ctx, 3*time.Hour)
			},
		}
		disks := makeway.New()
		dests := destinations.NewService(registered, kopia, bundle, filepath.Join(t.TempDir(), "protected"),
			destinations.WithReadinessGate(usb), destinations.WithVolumeOperationLease(freeLease{}))

		targets := map[string]runs.TargetForRun{}
		for _, app := range []string{"mail", "notes", "clock"} {
			path := filepath.Join(home, app+".json")
			if app != "clock" {
				require.NoError(t, os.WriteFile(path, []byte("{}"), 0o600))
			}
			targets[app] = runs.TargetForRun{ID: app, Owner: app, Name: "report", Kind: sources.KindFilesystem, Locator: path}
		}
		repo := runmocks.NewFakeRepository()
		svc := runs.NewService(runs.Deps{
			Repo:         repo,
			Plans:        &runmocks.FakePlanLookup{Plans: map[string]runs.PlanForRun{"daily": {ID: "daily", TargetIDs: []string{"clock", "mail", "notes"}, DestinationIDs: []string{"usb"}, KeepLatest: 3}}},
			Targets:      &runmocks.FakeTargetLookup{Targets: targets},
			Destinations: destinationLookup{svc: dests}, Disks: disks, Engine: kopia,
			Sources: sources.NewProductionRegistry(sources.ExecRunner{}), Clock: schedule.System(), StagingRoot: t.TempDir(),
			PreflightSourcePaths: true, Executor: runmocks.NewSyncExecutor(), Logger: log.New(os.Stderr, "", 0),
		})

		verification, end := disks.Background(t.Context(), destinationreadiness.DiskKey(store.DeviceIdentity, store.ID))
		defer end()
		run, err := svc.TriggerRun(t.Context(), "daily", runs.TriggerScheduler)
		require.NoError(t, err)
		run, err = svc.GetRun(t.Context(), run.ID)
		require.NoError(t, err)

		got := map[string]runs.TargetOutcome{}
		for _, o := range run.Outcomes {
			got[o.TargetID] = o
		}
		require.Equal(t, runs.OutcomeSucceeded, got["mail"].Status, got["mail"].Error)
		require.Equal(t, runs.OutcomeSucceeded, got["notes"].Status, got["notes"].Error)
		require.Equal(t, failures.SourceMissing, got["clock"].FailureCode, "the missing file is its own app's matter")
		require.Equal(t, runs.RunPartialFailed, run.Status)
		listings := 0
		for _, call := range kopia.Calls {
			if strings.HasPrefix(call, "SnapshotList(") {
				listings++
			}
		}
		require.Equal(t, 1, listings, "the repository was opened again for every app: %v", kopia.Calls)
		require.True(t, makeway.GaveWay(verification), "the verification read on during the backup")
		require.False(t, disks.InBackup(destinationreadiness.DiskKey(store.DeviceIdentity, store.ID)), "the disk stays taken after the run")
	})
}
