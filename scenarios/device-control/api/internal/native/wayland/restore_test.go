package wayland

import (
	"errors"
	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/require"
	"testing"
)

type permissionFixture struct {
	token string
	fail  error
}

func (f *permissionFixture) Take() (string, error) {
	token := f.token
	f.token = ""
	return token, f.fail
}
func (f *permissionFixture) Remember(token string) error { f.token = token; return f.fail }

func TestPersistentPermissionUsesOnlyPortalResponse(t *testing.T) {
	store := &permissionFixture{token: "approved"}
	grant := RestoreGrant{Store: store}
	opts := map[string]dbus.Variant{}
	grant.selectDevices(opts)
	require.Equal(t, uint32(2), opts["persist_mode"].Value())
	require.Equal(t, "approved", opts["restore_token"].Value())
	require.Empty(t, store.token)
	grant.remember("rotated")
	require.Equal(t, "rotated", store.token)
	grant.selectDevices(map[string]dbus.Variant{})
	grant.remember("")
	require.Empty(t, store.token, "portal declined to issue a new permission")
	store.fail = errors.New("locked")
	opts = map[string]dbus.Variant{}
	grant.selectDevices(opts)
	require.Equal(t, uint32(1), opts["persist_mode"].Value())
	require.NotContains(t, opts, "restore_token")
	grant.remember("in-memory")
	require.Empty(t, store.token)
}
