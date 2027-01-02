//go:build linux

package resources

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

const companionHelperEnv = "RESOURCES_COMPANION_HELPER"

// TestCompanionHelperProcess is not a test: it is a long-lived stand-in for a
// companion so the tests below inspect a real process image and argv.
func TestCompanionHelperProcess(t *testing.T) {
	if os.Getenv(companionHelperEnv) != "1" {
		t.Skip("helper process only")
	}
	time.Sleep(30 * time.Second)
	os.Exit(0)
}

// startCompanionHelper runs a private copy of the test binary as bin with the
// given trailing argv, the way a companion runs its installed command.
func startCompanionHelper(t *testing.T, args ...string) (string, *exec.Cmd) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "resource-fixture")
	copyExecutable(t, os.Args[0], bin)
	cmd := exec.Command(bin, append([]string{"-test.run=^TestCompanionHelperProcess$", "--"}, args...)...)
	cmd.Env = append(os.Environ(), companionHelperEnv+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return bin, cmd
}

func copyExecutable(t *testing.T, from, to string) {
	t.Helper()
	src, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCompanionExecutableReplacedDetectsAReinstalledCommand(t *testing.T) {
	bin, helper := startCompanionHelper(t)
	if companionExecutableReplaced(helper.Process.Pid, bin) {
		t.Fatal("a companion running the installed file was reported replaced")
	}
	// Installs replace a command by rename; the running image keeps the old inode.
	staged := bin + ".new"
	copyExecutable(t, os.Args[0], staged)
	if err := os.Rename(staged, bin); err != nil {
		t.Fatal(err)
	}
	if !companionExecutableReplaced(helper.Process.Pid, bin) {
		t.Fatal("a companion running a superseded file was not reported replaced")
	}
	if companionExecutableReplaced(helper.Process.Pid, filepath.Join(t.TempDir(), "missing")) {
		t.Fatal("unreadable install evidence must keep the running companion")
	}
}

func TestBridgeAuthorizesOnlyTheRecordedEdge(t *testing.T) {
	_, bridge := startCompanionHelper(t, "--socket", "/tmp/vru-fixture/upstream.sock", "--peer-pid", "4242")
	dir := t.TempDir()
	write := func(pid int) {
		if err := os.WriteFile(filepath.Join(dir, "activity-edge.pid"), []byte(strconv.Itoa(pid)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(4242)
	if !bridgeAuthorizesCurrentEdge(dir, bridge.Process.Pid) {
		t.Fatal("bridge admitting the recorded edge must be kept")
	}
	write(4343)
	if bridgeAuthorizesCurrentEdge(dir, bridge.Process.Pid) {
		t.Fatal("bridge admitting a replaced edge must be restarted")
	}
	if err := os.Remove(filepath.Join(dir, "activity-edge.pid")); err != nil {
		t.Fatal(err)
	}
	if !bridgeAuthorizesCurrentEdge(dir, bridge.Process.Pid) {
		t.Fatal("missing edge evidence must keep the bridge")
	}
}
