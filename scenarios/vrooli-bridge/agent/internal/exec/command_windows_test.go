package exec

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
)

func TestWindowsDriveSeparatorsAreOnlyAllowedInTheLocalBinary(t *testing.T) {
	binary := `C:\Users\First Last\.vrooli\bin\vrooli.exe`
	job := &channelv1.JobPush{Verb: "host inventory", Args: []string{"--json"}}
	argv, err := BuildArgv(binary, job)
	require.NoError(t, err)
	require.Equal(t, []string{binary, "host", "inventory", "--json"}, argv)

	for _, bad := range []string{`.\vrooli.exe`, `C:bin\vrooli.exe`, `\\server\share\vrooli.exe`, `C:\bad&name\vrooli.exe`} {
		_, err := BuildArgv(bad, job)
		require.Error(t, err, "binary %q", bad)
	}
	for _, bad := range []*channelv1.JobPush{
		{Verb: `host\inventory`},
		{Verb: "scenario status", Scenario: `a\b`},
		{Verb: "host inventory", Args: []string{binary}},
	} {
		_, err := BuildArgv(binary, bad)
		require.Error(t, err, "job %v", bad)
	}
}

func TestWindowsExecutableResolution(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "node bin")
	require.NoError(t, os.Mkdir(dir, 0o700))
	binary := filepath.Join(dir, "vrooli.exe")
	require.NoError(t, os.WriteFile(binary, []byte("fixture"), 0o444))
	env := []string{`Path="` + dir + `"`, "PATHEXT=.CMD;.BAT;.EXE"}

	for _, name := range []string{binary, "vrooli", "vrooli.exe"} {
		resolved, err := resolveExecutable(name, env)
		require.NoError(t, err, "binary %q", name)
		require.Equal(t, binary, resolved)
	}

	// Never resolve a missing absolute name via PATH or select a command script.
	_, err := resolveExecutable(filepath.Join(t.TempDir(), "vrooli.exe"), env)
	require.Error(t, err)
	for _, name := range []string{"other.cmd", "other.bat", "other.ps1", "other"} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("fixture"), 0o666))
		_, err := resolveExecutable(path, env)
		require.Error(t, err, "binary %q", path)
		_, err = resolveExecutable(name, env)
		require.Error(t, err, "command %q", name)
	}
	require.NoError(t, os.Mkdir(filepath.Join(dir, "other.exe"), 0o700))
	_, err = resolveExecutable("other", env)
	require.Error(t, err)
	t.Chdir(dir)
	_, err = resolveExecutable("vrooli.exe", []string{"PATH=;."})
	require.Error(t, err)
}
