package wayland

import (
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

func TestPortalPermissionConsumedAtMostOnceAcrossRestarts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, "test.enc")
	pass := uuid.NewString()
	open := func() (*credentialauthority.Authority, error) {
		return credentialauthority.OpenEncryptedFile(path, pass)
	}
	permissions := portalPermissions{compositor: "gnome", open: open}
	prior, err := permissions.Take()
	require.NoError(t, err)
	require.Empty(t, prior)
	require.Error(t, permissions.Remember("not a portal token"))
	next := uuid.NewString()
	require.NoError(t, permissions.Remember(next))
	kde := portalPermissions{compositor: "kde", open: open}
	prior, err = kde.Take()
	require.NoError(t, err)
	require.Empty(t, prior)
	prior, err = permissions.Take()
	require.NoError(t, err)
	require.Equal(t, next, prior)
	prior, err = permissions.Take()
	require.NoError(t, err)
	require.Empty(t, prior)
}

func TestOwnerPermissionBoundToSignerAndActor(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_REMEMBER_SHARING", "1")
	home := t.TempDir()
	t.Setenv("HOME", home)
	file, key := filepath.Join(home, "test.enc"), uuid.NewString()
	open := func() (*credentialauthority.Authority, error) {
		return credentialauthority.OpenEncryptedFile(file, key)
	}
	studio := func(publicKey string) *RestoreGrant { return OwnerGrant("gnome", publicKey, "local", open) }
	require.Nil(t, studio(""))
	require.Nil(t, OwnerGrant("gnome", "first", "", open))
	first := studio("first")
	value := uuid.NewString()
	require.NoError(t, first.Store.Remember(value))
	for _, store := range []interface{ Take() (string, error) }{
		studio("second").Store,
		OwnerGrant("gnome", "first", "account", open).Store,
		portalPermissions{compositor: "gnome", open: open},
	} {
		got, err := store.Take()
		require.NoError(t, err)
		require.Empty(t, got)
	}
	got, err := studio("first").Store.Take()
	require.NoError(t, err)
	require.Equal(t, value, got)
	t.Setenv("VROOLI_DESKTOP_REMEMBER_SHARING", "0")
	require.Nil(t, studio("first").Store)
	require.Nil(t, CompanionGrant("gnome", true).Store)
}
