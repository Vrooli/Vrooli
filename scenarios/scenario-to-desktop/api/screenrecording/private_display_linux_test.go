package screenrecording

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateXvfbLifecycle(t *testing.T) {
	for _, tool := range []string{"Xvfb", "xdpyinfo"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	manager := NewXvfbDisplayManager()
	first, err := manager.CreatePrivateDisplay(640, 480)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(first.Stop)
	second, err := manager.CreatePrivateDisplay(800, 600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(second.Stop)
	if first.DisplayID == second.DisplayID || first.X11AuthorityFile() == second.X11AuthorityFile() {
		t.Fatal("simultaneous private displays share a display or authority file")
	}
	authority := first.X11AuthorityFile()
	checkPrivateMode(t, authority, 0o600)
	checkPrivateMode(t, filepath.Dir(authority), os.ModeDir|0o700)

	probe := exec.Command("xdpyinfo", "-display", first.DisplayID)
	probe.Env = append(os.Environ(), "XAUTHORITY="+authority)
	if output, err := probe.CombinedOutput(); err != nil || !strings.Contains(string(output), "640x480") {
		t.Fatalf("owned X11 client did not see expected geometry: %v", err)
	}
	probe = exec.Command("xdpyinfo", "-display", first.DisplayID)
	probe.Env = append(os.Environ(), "XAUTHORITY="+filepath.Join(t.TempDir(), "absent"))
	if err := probe.Run(); err == nil {
		t.Fatal("private X11 server accepted a client without its authority")
	}

	socket := filepath.Join("/tmp/.X11-unix", "X"+strings.TrimPrefix(first.DisplayID, ":"))
	info, err := os.Lstat(socket)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("managed display socket unavailable: %v", err)
	}
	first.Stop()
	first.Stop()
	if first.IsRunning() || !second.IsRunning() {
		t.Fatal("stop did not end only the selected private display")
	}
	if _, err := os.Stat(filepath.Dir(authority)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("private authority directory was retained: %v", err)
	}
	if current, err := os.Lstat(socket); err == nil && os.SameFile(info, current) {
		t.Fatal("private Xvfb socket was retained")
	}
}

func checkPrivateMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode() != mode {
		t.Fatalf("private display mode = %v, want %v", info.Mode(), mode)
	}
}

func TestPrivateXvfbStartFailureRemovesAuthority(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	t.Setenv("PATH", t.TempDir())
	if display, err := NewXvfbDisplayManager().CreatePrivateDisplay(640, 480); err == nil || display != nil {
		t.Fatal("private display startup succeeded without Xvfb")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("failed display startup retained a private authority directory")
	}
}
