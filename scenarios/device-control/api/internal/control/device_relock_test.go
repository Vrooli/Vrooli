package control

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// [REQ:DVC-P0-036]
func TestDeviceFoundLockedIsLockedAgainOnceNobodyUsesIt(t *testing.T) {
	svc, phone, other, owner := newDeviceTargetPrepareFixture(t)
	ctx := WithWorkspacePrepareOwner(t.Context(), owner)
	policy := Relock{Interval: time.Second, Grace: 30 * time.Second}
	started := time.Now()
	read := func(id string) DeviceTarget {
		target, err := svc.GetDeviceTarget(ctx, id, owner)
		require.NoError(t, err)
		return target
	}

	// Found locked and opened here: the debt is shown and nothing is locked
	// while a picture is watched or a control turn is held.
	opened, err := svc.PrepareDeviceTarget(ctx, preparePhoneID, owner)
	require.NoError(t, err)
	require.True(t, opened.Relock)
	require.True(t, opened.CanLock)
	leave := svc.locks.watch(preparePhoneID)
	svc.restoreLocks(ctx, policy, started.Add(10*time.Minute))
	require.Equal(t, "unlocked", read(preparePhoneID).LockState)
	leave()
	claim, err := svc.ClaimDeviceTarget(ctx, preparePhoneID, owner, "")
	require.NoError(t, err)
	svc.restoreLocks(ctx, policy, time.Now().Add(policy.Grace+time.Second))
	require.Equal(t, "unlocked", read(preparePhoneID).LockState)
	require.NoError(t, svc.ReleaseDeviceTarget(ctx, preparePhoneID, owner, claim.LeaseToken))

	// A reload or a short absence is inside the grace period.
	svc.locks.use(preparePhoneID, started)
	svc.restoreLocks(ctx, policy, started.Add(policy.Grace-time.Second))
	require.Equal(t, []string{"on"}, phone.calls)
	svc.restoreLocks(ctx, policy, started.Add(policy.Grace))
	require.Equal(t, []string{"on", "off"}, phone.calls)
	after := read(preparePhoneID)
	require.Equal(t, "off", after.ScreenState)
	require.False(t, after.Relock)
	svc.restoreLocks(ctx, policy, started.Add(time.Hour))
	require.Equal(t, []string{"on", "off"}, phone.calls, "a settled debt is not acted on again")

	// A device found unlocked is only woken. Leaving it changes nothing.
	other.state.LockState = "unlocked"
	woken, err := svc.PrepareDeviceTarget(ctx, otherPreparePhoneID, owner)
	require.NoError(t, err)
	require.False(t, woken.Relock)
	left, err := svc.LockDeviceTarget(ctx, otherPreparePhoneID, owner, true)
	require.NoError(t, err)
	require.Equal(t, "on", left.ScreenState)
	svc.restoreLocks(ctx, policy, started.Add(time.Hour))
	require.Equal(t, []string{"on"}, other.calls)

	// Its owner may still lock it on request, and only its owner.
	_, err = svc.LockDeviceTarget(t.Context(), otherPreparePhoneID, owner, false)
	require.ErrorIs(t, err, ErrDeviceTargetPrepareForbidden)
	locked, err := svc.LockDeviceTarget(ctx, otherPreparePhoneID, owner, false)
	require.NoError(t, err)
	require.Equal(t, "off", locked.ScreenState)
	require.False(t, locked.CanLock)
	require.Equal(t, []string{"on", "off"}, other.calls)

	// Leaving on purpose locks at once, without waiting for the grace period.
	phone.state.ScreenState, phone.state.LockState = "off", "locked"
	_, err = svc.PrepareDeviceTarget(ctx, preparePhoneID, owner)
	require.NoError(t, err)
	left, err = svc.LockDeviceTarget(ctx, preparePhoneID, owner, true)
	require.NoError(t, err)
	require.Equal(t, "off", left.ScreenState)

	// A page that closes while it still holds its turn asks to restore in the
	// same moment. The lock follows the release, without the grace period.
	phone.state.ScreenState, phone.state.LockState = "off", "locked"
	_, err = svc.PrepareDeviceTarget(ctx, preparePhoneID, owner)
	require.NoError(t, err)
	claim, err = svc.ClaimDeviceTarget(ctx, preparePhoneID, owner, "")
	require.NoError(t, err)
	left, err = svc.LockDeviceTarget(ctx, preparePhoneID, owner, true)
	require.NoError(t, err)
	require.Equal(t, "on", left.ScreenState)
	_, err = svc.LockDeviceTarget(ctx, preparePhoneID, owner, false)
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	require.NoError(t, svc.ReleaseDeviceTarget(ctx, preparePhoneID, owner, claim.LeaseToken))
	svc.restoreLocks(ctx, policy, time.Now())
	require.Equal(t, "off", read(preparePhoneID).ScreenState)

	// Locking it on the device itself settles the debt.
	phone.state.ScreenState, phone.state.LockState = "off", "locked"
	_, err = svc.PrepareDeviceTarget(ctx, preparePhoneID, owner)
	require.NoError(t, err)
	phone.state.LockState = "locked"
	require.False(t, read(preparePhoneID).Relock)
	calls := len(phone.calls)
	svc.restoreLocks(ctx, policy, time.Now().Add(time.Hour))
	require.Len(t, phone.calls, calls)
	require.Empty(t, svc.ListLiveSessions())

	for raw, want := range map[string]Relock{"": DefaultRelock, "TRUE": DefaultRelock, "false": {}} {
		parsed, err := ParseRelock(raw)
		require.NoError(t, err)
		require.Equal(t, want, parsed)
	}
	_, err = ParseRelock("later")
	require.Error(t, err)
}
