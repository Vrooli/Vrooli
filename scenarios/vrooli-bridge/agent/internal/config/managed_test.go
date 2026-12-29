package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
)

func TestManagedConnectionRefusesBroaderOperationBeforeState(t *testing.T) {
	state := filepath.Join(t.TempDir(), "unselected")
	for _, bad := range []string{"--system-service", "--provision-helper", "--capabilities=*", "--desktop-companion", "--cleanup-stdin", "--device-sync-url=https://fixture.invalid"} {
		args := []string{nodestate.ManagedConnectionPrefix + strings.Repeat("a", 64), "--state-dir", state, bad}
		if _, err := Load(args); err == nil || !strings.Contains(err.Error(), "cannot select") {
			t.Fatal(bad, err)
		}
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("created private state before review", err)
	}
}

func TestManagedConnectionRequiresSameRelease(t *testing.T) {
	digest := strings.Repeat("b", 64)
	root := filepath.Join(t.TempDir(), "managed", digest)
	exe := filepath.Join(root, nodestate.AgentServiceName+".exe")
	cli := filepath.Join(root, "vrooli.exe")
	r := repocontract.ReleaseReceipt{InstallDir: root, BinaryPath: cli, Runtime: &repocontract.InstalledRuntime{OS: "windows", Arch: "amd64", ManifestSHA256: digest}}
	c := Config{WorkDir: root, VrooliBin: cli, ManagedConnection: true}
	if err := c.checkManagedPaths(r, exe, "windows", "amd64"); err != nil {
		t.Fatal(err)
	}
	wrong := c
	wrong.VrooliBin = filepath.Join(filepath.Dir(root), "vrooli.exe")
	if err := wrong.checkManagedPaths(r, exe, "windows", "amd64"); err == nil {
		t.Fatal("mixed releases")
	}
	r.Runtime.ManifestSHA256 = strings.Repeat("a", 64)
	if err := c.checkManagedPaths(r, exe, "windows", "amd64"); err == nil {
		t.Fatal("retired generation")
	}
}
