package ssh

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestForgetHostRemovesEveryPortOfOnlyThatAddress(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, knownHostsFileName)
	key, _ := ed25519KnownHostsLine(t, "127.0.0.1", 22, false)
	mapped, _ := ed25519KnownHostsLine(t, "127.0.0.1", 40022, false)
	other, _ := ed25519KnownHostsLine(t, "127.0.0.2", 22, false)
	require.NoError(t, os.WriteFile(path, []byte(key+"\n"+mapped+"\n"+other+"\n"), 0o600))
	svc := NewService(dir)
	require.NoError(t, svc.ForgetHost("127.0.0.1", 0))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotContains(t, string(data), "127.0.0.1")
	require.Contains(t, string(data), "127.0.0.2")
}

func TestForgetHostWithAPortKeepsTheNeighboursPin(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, knownHostsFileName)
	mine, _ := ed25519KnownHostsLine(t, "127.0.0.1", 40022, false)
	theirs, _ := ed25519KnownHostsLine(t, "127.0.0.1", 40023, false)
	require.NoError(t, os.WriteFile(path, []byte(mine+"\n"+theirs+"\n"), 0o600))
	require.NoError(t, NewService(dir).ForgetHost("127.0.0.1", 40022))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotContains(t, string(data), "40022")
	require.Contains(t, string(data), "40023")
}
