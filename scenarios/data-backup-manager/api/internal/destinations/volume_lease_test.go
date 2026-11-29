package destinations

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"data-backup-manager/internal/destinationreadiness"
)

func TestHostVolumeOperationLeaseWaitsForHandshakeAndTerminatesOnRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX executable")
	}
	dir := t.TempDir()
	pidPath := filepath.Join(dir, "pid")
	argsPath := filepath.Join(dir, "args")
	binary := filepath.Join(dir, "vrooli")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > '" + argsPath + "'\nprintf '%s\\n' \"$$\" > '" + pidPath + "'\nprintf '{\"status\":\"leased\",\"device\":\"/dev/fixture\"}\\n'\nexec sleep 30\n"
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	identity := destinationreadiness.DeviceIdentity{DevicePath: "/dev/fixture", Filesystem: "ntfs", UUID: "fixture-uuid", Serial: "fixture-serial"}
	release, err := NewHostVolumeOperationLease(binary).Acquire(context.Background(), identity)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	t.Cleanup(release)
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatalf("read command args: %v", err)
	}
	for _, want := range []string{"host volume lease", "--device /dev/fixture", "--uuid fixture-uuid", "--serial fixture-serial", "--filesystem ntfs", "--json"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("command args %q do not contain %q", args, want)
		}
	}
	rawPID, err := os.ReadFile(pidPath)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if err != nil {
		t.Fatal(err)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = proc.Release() })
	if err := proc.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("lease command did not remain alive after handshake: %v", err)
	}
	finished := make(chan struct{})
	go func() {
		release()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("release did not terminate and reap the lease process")
	}
}

func TestHostVolumeOperationLeaseTimesOutWhenTheControlPlaneNeverAnswers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX executable")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "vrooli")
	// Produce no readiness line: a hung control plane. It must not freeze the
	// caller forever.
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexec sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	lease := HostVolumeOperationLease{Binary: binary, ReadyTimeout: 150 * time.Millisecond}
	started := time.Now()
	_, err := lease.Acquire(context.Background(), destinationreadiness.DeviceIdentity{DevicePath: "/dev/fixture", UUID: "fixture-uuid"})
	if err == nil {
		t.Fatal("Acquire should fail when the lease handshake never arrives")
	}
	if !strings.Contains(err.Error(), "did not become ready") {
		t.Fatalf("error = %v, want a bounded readiness timeout", err)
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("Acquire took %s, want it bounded near the configured timeout", elapsed)
	}
}

func TestHostVolumeOperationLeaseRejectsInvalidIdentityOrHandshake(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX executable")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "vrooli")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '{\"status\":\"leased\",\"device\":\"/dev/other\"}\\n'\nexec sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	lease := NewHostVolumeOperationLease(binary)
	if _, err := lease.Acquire(context.Background(), destinationreadiness.DeviceIdentity{DevicePath: "/dev/fixture"}); err == nil {
		t.Fatal("lease accepted path-only identity")
	}
	if _, err := lease.Acquire(context.Background(), destinationreadiness.DeviceIdentity{DevicePath: "/dev/fixture", UUID: "fixture-uuid"}); err == nil {
		t.Fatal("lease accepted a readiness handshake for a different device")
	}
}
