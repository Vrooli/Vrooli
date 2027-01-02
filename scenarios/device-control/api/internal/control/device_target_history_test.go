package control

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devicehistory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

type historyWorkspaceFixture struct {
	*nativeWorkspaceFixture
	capture func(context.Context) (strategy.Frame, error)
}

func (f *historyWorkspaceFixture) CaptureWorkspaceHistory(ctx context.Context, _, _ int) (strategy.Frame, error) {
	return f.capture(ctx)
}

func verifiedHistoryGrant(context.Context) error { return nil }

func TestDeviceHistoryPersistsAcrossOfflineRestartAndIsScopedToOwner(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "device-history.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, native := newNativeWorkspaceFixture(t)
	fake := &historyWorkspaceFixture{nativeWorkspaceFixture: native, capture: native.Observe}
	service, err := NewWithDB(strategyregistry.New(fake), db)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = service.QuiesceDeviceTargetHistory(context.Background())
		_ = service.QuiesceObservers(context.Background())
	})
	binding := targetRun("owner")
	target := service.ListDeviceTargets(ctx, binding.Owner)[0]
	turn, err := service.ShareDeviceTarget(ctx, binding, "", target.ControlID)
	require.NoError(t, err)
	service.QueueDeviceTargetCheckpoint(ctx, binding, turn.ControlID, "attach", verifiedHistoryGrant)
	var checkpoint devicehistory.Checkpoint
	require.Eventually(t, func() bool {
		entries, err := service.ListDeviceTargetHistory(ctx, target.ID, binding.Owner)
		if err != nil || len(entries) != 1 {
			return false
		}
		checkpoint = entries[0]
		return true
	}, 3*time.Second, 10*time.Millisecond)
	require.Equal(t, devicehistory.Available, checkpoint.Availability)
	require.Equal(t, binding.RunID.String(), checkpoint.AgentRunID)
	require.Equal(t, "attach", checkpoint.Action)
	require.Equal(t, 2, checkpoint.Width)
	require.NoError(t, service.ReleaseDeviceTargetAgent(ctx, binding, turn.ControlID))
	image, err := service.DeviceTargetHistoryImage(ctx, target.ID, binding.Owner, checkpoint.ID)
	require.NoError(t, err)
	require.Equal(t, []byte{0x89, 'P', 'N', 'G'}, image[:4])
	require.NoError(t, service.QuiesceDeviceTargetHistory(ctx))
	require.NoError(t, service.QuiesceObservers(ctx))

	require.NoError(t, db.Close())
	reopened, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopened.Close() })
	offline, err := NewWithDB(strategyregistry.New(), reopened)
	require.NoError(t, err)
	entries, err := offline.ListDeviceTargetHistory(ctx, target.ID, binding.Owner)
	require.NoError(t, err)
	require.Equal(t, []devicehistory.Checkpoint{checkpoint}, entries)
	retainedImage, err := offline.DeviceTargetHistoryImage(ctx, target.ID, binding.Owner, checkpoint.ID)
	require.NoError(t, err)
	require.Equal(t, image, retainedImage)
	otherEntries, err := offline.ListDeviceTargetHistory(ctx, target.ID, "another-owner")
	require.NoError(t, err)
	require.Empty(t, otherEntries)
	_, err = offline.DeviceTargetHistoryImage(ctx, target.ID, "another-owner", checkpoint.ID)
	require.ErrorIs(t, err, devicehistory.ErrCheckpointNotFound)
}

func TestDeviceHistoryCannotDelayTakeoverOrPublishAfterIt(t *testing.T) {
	ctx := t.Context()
	_, db := testService(t)
	_, native := newNativeWorkspaceFixture(t)
	started := make(chan struct{})
	unblock := make(chan struct{})
	fake := &historyWorkspaceFixture{nativeWorkspaceFixture: native, capture: func(ctx context.Context) (strategy.Frame, error) {
		close(started)
		select {
		case <-unblock:
			return native.Observe(ctx)
		case <-ctx.Done():
			return strategy.Frame{}, ctx.Err()
		}
	}}
	service, err := NewWithDB(strategyregistry.New(fake), db)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = service.QuiesceDeviceTargetHistory(context.Background())
		_ = service.QuiesceObservers(context.Background())
	})
	binding := targetRun("owner")
	target := service.ListDeviceTargets(ctx, binding.Owner)[0]
	turn, err := service.ShareDeviceTarget(ctx, binding, "", target.ControlID)
	require.NoError(t, err)
	service.QueueDeviceTargetCheckpoint(ctx, binding, turn.ControlID, "attach", verifiedHistoryGrant)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("history capture did not start")
	}
	takeoverCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	human, err := service.TakeDeviceTarget(takeoverCtx, target.ID, binding.Owner, turn.ControlID)
	require.NoError(t, err)
	require.NoError(t, service.InputDeviceTarget(takeoverCtx, target.ID, binding.Owner, human.LeaseToken, workspaceTap(0, 0, 2, 2)))
	close(unblock)
	require.Eventually(t, func() bool {
		service.deviceHistoryJobs.mu.Lock()
		defer service.deviceHistoryJobs.mu.Unlock()
		return len(service.deviceHistoryJobs.pending) == 0
	}, 2*time.Second, 10*time.Millisecond)
	entries, err := service.ListDeviceTargetHistory(ctx, target.ID, binding.Owner)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestDeviceHistoryRequiresFreshGrantAfterCaptureAndWithholdsUnapprovedPixels(t *testing.T) {
	ctx := t.Context()
	_, db := testService(t)
	_, native := newNativeWorkspaceFixture(t)
	fake := &historyWorkspaceFixture{nativeWorkspaceFixture: native, capture: func(context.Context) (strategy.Frame, error) {
		return strategy.Frame{MediaType: "image/png", Bytes: []byte("must not persist"), Width: 2, Height: 2}, androidadb.ErrWorkspaceCaptureWithheld
	}}
	service, err := NewWithDB(strategyregistry.New(fake), db)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = service.QuiesceDeviceTargetHistory(context.Background())
		_ = service.QuiesceObservers(context.Background())
	})
	binding := targetRun("owner")
	target := service.ListDeviceTargets(ctx, binding.Owner)[0]
	turn, err := service.ShareDeviceTarget(ctx, binding, "", target.ControlID)
	require.NoError(t, err)
	var checks atomic.Int32
	service.QueueDeviceTargetCheckpoint(ctx, binding, turn.ControlID, "attach", func(context.Context) error {
		if checks.Add(1) == 1 {
			return nil
		}
		return errors.New("grant no longer active")
	})
	service.QueueDeviceTargetCheckpoint(ctx, binding, turn.ControlID, "tap", verifiedHistoryGrant)
	var checkpoint devicehistory.Checkpoint
	require.Eventually(t, func() bool {
		entries, err := service.ListDeviceTargetHistory(ctx, target.ID, binding.Owner)
		if err != nil || len(entries) != 1 {
			return false
		}
		checkpoint = entries[0]
		return true
	}, 3*time.Second, 10*time.Millisecond)
	require.Equal(t, int32(2), checks.Load())
	require.Equal(t, "tap", checkpoint.Action)
	require.Equal(t, devicehistory.Withheld, checkpoint.Availability)
	require.Zero(t, checkpoint.Width)
	require.Zero(t, checkpoint.Height)
	_, err = service.DeviceTargetHistoryImage(ctx, target.ID, binding.Owner, checkpoint.ID)
	require.ErrorIs(t, err, devicehistory.ErrCheckpointNotFound)
}
