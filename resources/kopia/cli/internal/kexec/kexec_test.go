package kexec

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBinaryRunnerMaterializesAuthorityKeyAsPrivateTemporaryFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test helper is a POSIX executable")
	}
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	keyPathFile := filepath.Join(dir, "keypath")
	keyBody := "#!/bin/sh\nprintf '%s' \"$*\" > '" + argsFile + "'\nprintf '%s' \"$VROOLI_KOPIA_SFTP_PRIVATE_KEY\" > '" + filepath.Join(dir, "leaked-env") + "'\nwhile [ $# -gt 0 ]; do if [ \"$1\" = --keyfile ]; then shift; keyfile=$1; break; fi; shift; done\nprintf '%s' \"$keyfile\" > '" + keyPathFile + "'\nstat -c '%a' \"$keyfile\" > '" + filepath.Join(dir, "mode") + "'\ncat \"$keyfile\" > '" + filepath.Join(dir, "key-content") + "'\n"
	bin := filepath.Join(dir, "kopia")
	if err := os.WriteFile(bin, []byte(keyBody), 0o700); err != nil {
		t.Fatal(err)
	}
	key := "private-key-material\n"
	_, err := NewBinaryRunner(bin).Run(context.Background(), Call{
		Args: []string{"repository", "create", "sftp", "--keyfile", SFTPKeyFilePlaceholder},
		Env:  map[string]string{SFTPPrivateKeyEnv: key},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "key-content")); string(got) != key {
		t.Fatalf("key file content = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "mode")); strings.TrimSpace(string(got)) != "600" {
		t.Fatalf("key file mode = %q, want 600", got)
	}
	path, _ := os.ReadFile(keyPathFile)
	if _, err := os.Stat(string(path)); !os.IsNotExist(err) {
		t.Fatalf("temporary key file remains at %q (err=%v)", path, err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "leaked-env")); len(got) != 0 {
		t.Fatal("private key was passed into child environment")
	}
}

// Kopia adds a due clean-up to the end of a command that writes. On a store of
// 250 GB that took nine minutes after a backup of two seconds.
func TestABackupNeverCleansUpAndMaintenanceRunDoes(t *testing.T) {
	kopia, err := exec.LookPath("kopia")
	if err != nil {
		t.Skip("kopia is not installed here")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := NewBinaryRunner(kopia).Run(t.Context(), Call{
			Args: append([]string{"--config-file", filepath.Join(dir, "config"), "--log-dir", filepath.Join(dir, "log")}, args...),
			Env:  map[string]string{"KOPIA_PASSWORD": "only-for-this-test", "KOPIA_CHECK_FOR_UPDATES": "false"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	source, store := filepath.Join(dir, "source"), filepath.Join(dir, "store")
	for _, folder := range []string{source, store} {
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	run("repository", "create", "filesystem", "--path", store, "--cache-directory", filepath.Join(dir, "cache"), "--no-persist-credentials", "--no-use-keyring")
	run("maintenance", "set", "--full-interval", "1ns", "--quick-interval", "1ns")
	history := func() string { return run("maintenance", "info", "--json") }
	before := history()
	run("snapshot", "create", source)
	run("policy", "set", source, "--keep-latest", "1")
	if after := history(); after != before {
		t.Fatalf("a backup cleaned up:\n%s", after)
	}
	run("maintenance", "run", "--full")
	if history() == before {
		t.Fatal("maintenance run cleaned nothing up")
	}
}
