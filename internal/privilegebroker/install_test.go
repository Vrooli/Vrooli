package privilegebroker

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
)

func TestSetupBrokerInstallationHonorsElevationConsent(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux broker")
	}
	original := hostreqkit.ElevationFactsFn
	t.Cleanup(func() { hostreqkit.ElevationFactsFn = original })
	hostreqkit.ElevationFactsFn = func() hostreqkit.ElevationFacts {
		return hostreqkit.ElevationFacts{Platform: "linux", CanElevate: true}
	}
	t.Setenv("VROOLI_PRIVILEGE_BROKER_SOCKET", filepath.Join(t.TempDir(), "absent.sock"))
	session := &setupSessionStub{}
	installer := Installer{RepoRoot: "/project", effectiveUID: func() int { return 1000 }, SetupSession: session}
	install := func(mode string) (SetupStatus, error) {
		return installer.InstallForSetup(context.Background(), mode, io.Discard, io.Discard)
	}
	status, err := install("skip")
	if err != nil || status.Available || !strings.Contains(status.Recovery, SetupRecoveryCommand) {
		t.Fatalf("skip status=%+v err=%v", status, err)
	}
	if _, err := install("error"); !errors.Is(err, hostreqkit.ErrSudoUnavailable) {
		t.Fatalf("error mode: %v", err)
	}
	if _, err := install("invalid"); err == nil || session.calls != 0 {
		t.Fatalf("unconsented session calls=%d err=%v", session.calls, err)
	}
	status, err = install("ask")
	if err != nil || !status.Available || session.calls != 1 || session.root != "/project" {
		t.Fatalf("status=%+v err=%v session=%+v", status, err, session)
	}
	installer.SetupSession = nil
	if status, err := install("ask"); err == nil || status.Available {
		t.Fatalf("missing session status=%+v err=%v", status, err)
	}
}

type setupSessionStub struct {
	root  string
	calls int
}

func (s *setupSessionStub) InstallPrivilegeBroker(_ context.Context, root string) (SetupStatus, error) {
	s.root = root
	s.calls++
	return SetupStatus{Available: true, Supported: true, Capabilities: capabilities()}, nil
}

func TestSystemdUnitPinsBrokerInvocationAndWritePaths(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	unit := systemdUnit("/usr/local/lib/vrooli/vrooli-privilege-broker", 1000, 1000)
	for _, want := range []string{
		"User=root",
		"ExecStartPre=+/usr/bin/touch -- /run/ufw.lock\nExecStart=",
		"__privilege-broker serve",
		"--socket /run/vrooli/privilege-broker.sock",
		"--allowed-uid 1000",
		"--socket-gid 1000",
		"RuntimeDirectoryMode=755",
		"After=network.target user@1000.service",
		"StateDirectory=vrooli/host-reboot",
		"StateDirectoryMode=700",
		"NoNewPrivileges=true",
		"ProtectSystem=strict",
		"PrivateTmp=false",
		"ReadOnlyPaths=/tmp /var/tmp",
		"LogsDirectory=vrooli",
		// "-" lets the broker start on a server whose firewall was never used.
		"\nReadWritePaths=/run/vrooli -/run/ufw.lock -/etc/ufw /var/log/vrooli /var/lib/vrooli/local-service-admission\n",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	for _, forbidden := range []string{"sudo ", "sh -c", "--command", "--argv", "tcp://"} {
		if strings.Contains(unit, forbidden) {
			t.Fatalf("unit must not contain %q:\n%s", forbidden, unit)
		}
	}
}

func TestSystemdUnitProvidesWritableTemporaryStorageForUFW(t *testing.T) {
	unit := systemdUnit("/usr/local/lib/vrooli/vrooli-privilege-broker", 1000, 1000)
	temporaryRoot := ""
	for _, line := range strings.Split(unit, "\n") {
		if strings.HasPrefix(line, "Environment=") {
			for _, field := range strings.Fields(strings.TrimPrefix(line, "Environment=")) {
				if strings.HasPrefix(field, "TMPDIR=") {
					temporaryRoot = strings.TrimPrefix(field, "TMPDIR=")
				}
			}
		}
	}
	if temporaryRoot == "" {
		t.Fatal("UFW rule persistence needs a writable temporary directory while host /tmp and /var/tmp stay read-only")
	}
	if !strings.HasPrefix(temporaryRoot, "/run/vrooli") || !strings.Contains(unit, "ReadWritePaths=/run/vrooli ") || !strings.Contains(unit, "ReadOnlyPaths=/tmp /var/tmp") {
		t.Fatalf("temporary storage must be inside the existing managed writable root, preserving host observation restrictions: %s", unit)
	}
}

func TestCopyAtomicallyReplacesExistingBrokerBinary(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	destination := filepath.Join(dir, "vrooli-privilege-broker")
	if err := os.WriteFile(source, []byte("new broker"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("old broker"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyAtomically(source, destination, func(string, int, int) error { return nil }); err != nil {
		t.Fatalf("replace running broker path: %v", err)
	}
	got, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new broker" {
		t.Fatalf("destination=%q want new broker", got)
	}
	if mode, err := os.Stat(destination); err != nil || mode.Mode().Perm() != 0o755 {
		t.Fatalf("destination mode=%v err=%v", mode.Mode(), err)
	}
}

func TestBrokerServiceCommandsRestartAfterInstall(t *testing.T) {
	got := brokerServiceCommands()
	want := [][]string{
		{"daemon-reload"},
		{"enable", serviceName},
		{"restart", serviceName},
		{"is-active", "--quiet", serviceName},
	}
	if len(got) != len(want) {
		t.Fatalf("commands=%#v", got)
	}
	for index := range want {
		if strings.Join(got[index], " ") != strings.Join(want[index], " ") {
			t.Fatalf("command[%d]=%q want %q", index, got[index], want[index])
		}
	}
}

func TestSocketPathUsesRuntimeDirectoryWhenConfigured(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "runtime"))
	if runtime.GOOS == "linux" {
		if got := SocketPath(); got != DefaultSocketPath {
			t.Fatalf("SocketPath() = %q, want system broker path %q", got, DefaultSocketPath)
		}
		return
	}
	want := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "vrooli", "privilege-broker.sock")
	if got := SocketPath(); got != want {
		t.Fatalf("SocketPath() = %q, want %q", got, want)
	}
}
