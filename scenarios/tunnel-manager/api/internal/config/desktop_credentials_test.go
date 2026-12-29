package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

func TestDesktopCredentialsNeverFallBackToAnotherInstallation(t *testing.T) {
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(t.TempDir(), "fixture.enc"), "test passphrase")
	require.NoError(t, err)
	host, err := credentialauthority.ParseIdentity(cloudflareCredentialID)
	require.NoError(t, err)
	require.NoError(t, authority.Put(host, "cloudflare-api-token", "host-fixture"))
	store, err := NewCloudflareCredentialStore(CredentialStoreOptions{Authority: authority})
	require.NoError(t, err)
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("APP_DATA_DIR", "")
	_, err = store.Save(t.Context(), CredentialUpdate{APIToken: "invalid"})
	require.Error(t, err)
	first := t.TempDir()
	t.Setenv("APP_DATA_DIR", first)
	id, err := cloudflareIdentity()
	require.NoError(t, err)
	require.NotContains(t, string(id), first)
	_, err = store.Save(t.Context(), CredentialUpdate{APIToken: "first-fixture"})
	require.NoError(t, err)
	t.Setenv("APP_DATA_DIR", t.TempDir())
	other, err := cloudflareIdentity()
	require.NoError(t, err)
	_, err = authority.Resolve(other, "cloudflare-api-token")
	require.ErrorIs(t, err, credentialauthority.ErrUnconfigured)
	for scope, want := range map[credentialauthority.Identity]string{host: "host-fixture", id: "first-fixture"} {
		got, err := authority.Resolve(scope, "cloudflare-api-token")
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}
