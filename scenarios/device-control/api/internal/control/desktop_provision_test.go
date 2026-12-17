package control

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/targetmodel"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
)

type desktopCredentialStore struct {
	values  map[string]string
	failure error
	writes  int
}

func (s *desktopCredentialStore) Get(service, key string) (string, error) {
	if s.failure != nil {
		return "", s.failure
	}
	value, ok := s.values[service+"\x00"+key]
	if !ok {
		return "", credentialauthority.ErrNotFound
	}
	return value, nil
}
func (s *desktopCredentialStore) Put(service, key, value string) error {
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[service+"\x00"+key] = value
	s.writes++
	return nil
}
func (s *desktopCredentialStore) Delete(service, key string) error {
	delete(s.values, service+"\x00"+key)
	return nil
}
func (s *desktopCredentialStore) generatedCredential() string {
	for key, value := range s.values {
		if strings.Contains(key, "\x00active-value/") {
			return value
		}
	}
	return ""
}
func (s *desktopCredentialStore) loseGeneratedCredential() {
	for key := range s.values {
		if strings.Contains(key, "\x00active-value/") {
			delete(s.values, key)
		}
	}
}

func TestDesktopProvisionRetainsPinAndRefusesLostCredential(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux private helper config")
	}
	svc, _ := testService(t)
	store := &desktopCredentialStore{}
	authority, err := credentialauthority.NewAuthority(store)
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	path := filepath.Join(dir, "helper.json")
	config := desktophelper.Config{Version: 1, Surface: targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}, SessionID: "os-session", XAuthorityFile: filepath.Join(dir, "authority"), StateDirectory: filepath.Join(dir, "helper"), GrantStatusFile: filepath.Join(dir, "grants")}
	owner, err := svc.provisionDesktopAdmission(authority, path, "fake", config)
	require.NoError(t, err)
	require.NotNil(t, owner)
	initialWrites := store.writes
	require.Positive(t, initialWrites, "provisioning must store the signing credential")
	provisioned, err := desktophelper.LoadConfig(path)
	require.NoError(t, err)
	public, err := base64.StdEncoding.DecodeString(provisioned.PublicKey)
	require.NoError(t, err)
	require.Len(t, public, 32)
	bytes, err := os.ReadFile(path)
	require.NoError(t, err)
	credential := store.generatedCredential()
	require.NotEmpty(t, credential)
	require.NotContains(t, string(bytes), credential, "helper config must not contain private seed")
	_, err = svc.provisionDesktopAdmission(authority, path, "fake", config)
	require.NoError(t, err)
	require.Equal(t, initialWrites, store.writes, "reprovisioning must retain the key")
	store.loseGeneratedCredential()
	_, err = svc.provisionDesktopAdmission(authority, path, "fake", config)
	var refused *credentialauthority.MintRefusedError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, initialWrites, store.writes, "credential loss must not silently rotate a pinned key")
	store.failure = errors.New("credential provider unavailable")
	_, err = svc.provisionDesktopAdmission(authority, path, "fake", config)
	require.Error(t, err)
	require.Equal(t, initialWrites, store.writes)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, bytes, after, "failed provisioning must retain the existing public pin")
	config.SessionID = "different-session"
	_, err = svc.provisionDesktopAdmission(authority, path, "fake", config)
	require.ErrorIs(t, err, desktophelper.ErrBootstrap)
}
