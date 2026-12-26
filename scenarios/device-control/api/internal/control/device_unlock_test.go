package control

import (
	"context"
	"errors"
	"strings"
	"testing"

	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"

	"github.com/stretchr/testify/require"
)

// unlockVault stands in for the credential store and records what it holds.
type unlockVault struct {
	held map[string]string
	down bool
}

func (v *unlockVault) Provision(_ context.Context, identity, field, value string) error {
	if v.down {
		return errors.New("store offline")
	}
	v.held[identity+"#"+field] = value
	return nil
}

func (v *unlockVault) Resolve(_ context.Context, identity, field string) (string, error) {
	return v.held[identity+"#"+field], nil
}

func (v *unlockVault) Delete(_ context.Context, identity, field string) error {
	delete(v.held, identity+"#"+field)
	return nil
}

func (v *unlockVault) Status(_ context.Context, identity, field string) authdomain.ProviderStatus {
	_, held := v.held[identity+"#"+field]
	return authdomain.ProviderStatus{ProviderState: "available", Configured: held}
}

// [REQ:DVC-P0-035]
func TestOwnerSavesChangesAndRemovesHowADeviceUnlocks(t *testing.T) {
	svc, _, phone, owner := newDeviceTargetPrepareFixture(t)
	vault := &unlockVault{held: map[string]string{}}
	var err error
	svc.auth, err = authdomain.NewStore(nil, vault)
	require.NoError(t, err)
	ctx := WithWorkspacePrepareOwner(t.Context(), owner)
	id, entry := otherPreparePhoneID, authdomain.CredentialNamespace+otherPreparePhoneID+"/unlock"
	lock := func() { phone.state.ScreenState, phone.state.LockState = "off", "locked" }

	// Only the owner of this workspace may read or change it.
	_, err = svc.DeviceUnlock(t.Context(), id, owner)
	require.ErrorIs(t, err, ErrDeviceTargetPrepareForbidden)
	_, err = svc.SetDeviceUnlock(WithWorkspacePrepareOwner(t.Context(), strings.Repeat("b", 64)), id, owner, "pin", []byte("2580"))
	require.ErrorIs(t, err, ErrDeviceTargetPrepareForbidden)
	_, err = svc.SetDeviceUnlock(ctx, "missing", owner, "pin", []byte("2580"))
	require.ErrorIs(t, err, ErrDeviceTargetUnknown)

	unlock, err := svc.DeviceUnlock(ctx, id, owner)
	require.NoError(t, err)
	require.Equal(t, DeviceUnlock{Method: authdomain.MethodSwipe, Methods: authdomain.UnlockMethods()}, unlock)

	// A code of the wrong form is refused and nothing is stored.
	for method, code := range map[string]string{"pin": "12a4", "pattern": "1123", "password": "abc", "swipe": "1234", "face": "1234"} {
		_, err = svc.SetDeviceUnlock(ctx, id, owner, method, []byte(code))
		require.ErrorIs(t, err, ErrDeviceTargetInput, method)
	}
	require.Empty(t, vault.held)
	require.Empty(t, svc.auth.List(ctx))

	// Each saved method is the one entered, and replaces the one before it.
	for _, saved := range []struct{ method, code string }{{"pin", "2580"}, {"pattern", "14789"}, {"password", "open sesame"}, {"pin", "1111"}} {
		code := []byte(saved.code)
		unlock, err = svc.SetDeviceUnlock(ctx, id, owner, saved.method, code)
		require.NoError(t, err)
		require.Equal(t, DeviceUnlock{Method: saved.method, Methods: authdomain.UnlockMethods()}, unlock)
		require.Equal(t, make([]byte, len(code)), code, "the code is cleared from memory")
		require.Equal(t, map[string]string{entry + "#" + saved.method: saved.code}, vault.held)
		require.NotContains(t, string(mustJSON(t, unlock)), saved.code)
		lock()
		target, err := svc.PrepareDeviceTarget(ctx, id, owner)
		require.NoError(t, err)
		require.Equal(t, "unlocked", target.LockState)
		require.Equal(t, saved.method+":"+saved.code, phone.entered[len(phone.entered)-1])
	}
	active := 0
	for _, profile := range svc.auth.List(ctx) {
		require.Equal(t, id, profile.DeviceID)
		if profile.Status == authdomain.ProfileActive {
			active++
		}
	}
	require.Equal(t, 1, active)

	// A code the device refused is replaced by saving the current one.
	lock()
	phone.wrongCredential = true
	_, err = svc.PrepareDeviceTarget(ctx, id, owner)
	require.ErrorIs(t, err, ErrDeviceTargetUnlockRejected)
	unlock, _ = svc.DeviceUnlock(ctx, id, owner)
	require.Equal(t, UnlockRejected, unlock.Attention)
	phone.wrongCredential = false
	unlock, err = svc.SetDeviceUnlock(ctx, id, owner, "pin", []byte("2222"))
	require.NoError(t, err)
	require.Empty(t, unlock.Attention)
	_, err = svc.PrepareDeviceTarget(ctx, id, owner)
	require.NoError(t, err)

	// A store that cannot take the code leaves the saved method as it was.
	vault.down = true
	_, err = svc.SetDeviceUnlock(ctx, id, owner, "password", []byte("never stored"))
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	vault.down = false
	unlock, _ = svc.DeviceUnlock(ctx, id, owner)
	require.Equal(t, "pin", unlock.Method)
	require.Equal(t, map[string]string{entry + "#pin": "2222"}, vault.held)

	// Swipe removes the code. Another device's saved method is untouched.
	unlock, err = svc.SetDeviceUnlock(ctx, id, owner, "swipe", nil)
	require.NoError(t, err)
	require.Equal(t, authdomain.MethodSwipe, unlock.Method)
	require.Empty(t, vault.held)
	for _, profile := range svc.auth.List(ctx) {
		require.Equal(t, authdomain.ProfileRevoked, profile.Status)
	}
}
