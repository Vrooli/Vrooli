package hostreqkit

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqspec"
)

const hostreqkitInstallTestSudoPath = "/usr/bin/sudo"

func stubElevation(t *testing.T, facts ElevationFacts) {
	t.Helper()
	previous := ElevationFactsFn
	ElevationFactsFn = func() ElevationFacts { return facts }
	t.Cleanup(func() { ElevationFactsFn = previous })
}

func TestInstallCommandLinuxManagers(t *testing.T) {
	stubLookups(t)

	LookPathFn = func(name string) (string, error) {
		if name == helpersSudo {
			return hostreqkitInstallTestSudoPath, nil
		}
		return "", os.ErrNotExist
	}

	tests := []struct {
		manager    string
		wantCmd    string
		wantPrefix string
	}{
		{"apt-get", helpersSudo, "apt-get install -y testpkg"},
		{"apt", helpersSudo, "apt-get install -y testpkg"},
		{"dnf", helpersSudo, "dnf install -y testpkg"},
		{"yum", helpersSudo, "yum install -y testpkg"},
		{"zypper", helpersSudo, "zypper install -y testpkg"},
		{"pacman", helpersSudo, "pacman -S --noconfirm testpkg"},
		{"apk", helpersSudo, "apk add testpkg"},
		{"brew", "brew", "install testpkg"},
	}

	for _, tt := range tests {
		t.Run(tt.manager, func(t *testing.T) {
			cmd, args, err := InstallCommand(Host{OS: "linux", PackageManager: tt.manager}, "testpkg", "ask")
			if err != nil {
				t.Fatalf("InstallCommand: %v", err)
			}
			if cmd != tt.wantCmd {
				t.Fatalf("command = %q, want %q", cmd, tt.wantCmd)
			}
			joined := strings.Join(args, " ")
			if !strings.Contains(joined, tt.wantPrefix) {
				t.Fatalf("args = %q, want containing %q", joined, tt.wantPrefix)
			}
		})
	}
}

func TestInstallCommandLinuxUnsupportedManager(t *testing.T) {
	_, _, err := InstallCommand(Host{OS: "linux", PackageManager: "unknown"}, "pkg", "ask")
	if err == nil {
		t.Fatal("expected error for unsupported package manager")
	}
}

func TestInstallCommandDarwinBrew(t *testing.T) {
	for _, manager := range []string{"brew", " brew "} {
		t.Run(strings.TrimSpace(manager), func(t *testing.T) {
			cmd, args, err := InstallCommand(Host{OS: "darwin", PackageManager: manager}, "jq", "ask")
			if err != nil {
				t.Fatalf("InstallCommand: %v", err)
			}
			if cmd != "brew" || strings.Join(args, " ") != "install jq" {
				t.Fatalf("got %s %v", cmd, args)
			}
		})
	}
}

func TestInstallCommandDarwinNoBrew(t *testing.T) {
	_, _, err := InstallCommand(Host{OS: "darwin", PackageManager: ""}, "jq", "ask")
	if err == nil || !strings.Contains(err.Error(), "Homebrew") {
		t.Fatalf("expected Homebrew error, got %v", err)
	}
}

func TestInstallCommandWindowsWinget(t *testing.T) {
	stubLookups(t)
	stubElevation(t, ElevationFacts{Platform: "windows", Elevated: true, CanElevate: true, Mechanism: "windows-token"})

	LookPathFn = func(name string) (string, error) {
		if name == "winget" {
			return "C:\\winget.exe", nil
		}
		return "", os.ErrNotExist
	}

	cmd, args, err := InstallCommand(Host{OS: "windows", PackageManager: "winget"}, "Git.Git", "ask")
	if err != nil {
		t.Fatalf("InstallCommand: %v", err)
	}
	if cmd != "winget" {
		t.Fatalf("command = %q", cmd)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "Git.Git") || !strings.Contains(joined, "--accept-package-agreements") {
		t.Fatalf("args = %v", args)
	}
}

func TestInstallCommandWindowsNoWinget(t *testing.T) {
	stubLookups(t)

	LookPathFn = func(string) (string, error) { return "", os.ErrNotExist }

	_, _, err := InstallCommand(Host{OS: "windows"}, "pkg", "ask")
	if err == nil || !strings.Contains(err.Error(), "supported Windows package manager") {
		t.Fatalf("expected package manager error, got %v", err)
	}
}

func TestInstallCommandWindowsManagers(t *testing.T) {
	stubElevation(t, ElevationFacts{Platform: "windows", Elevated: true, CanElevate: true, Mechanism: "windows-token"})
	tests := []struct {
		manager string
		command string
		args    string
	}{
		{manager: "winget", command: "winget", args: "install --id pkg --accept-package-agreements --accept-source-agreements"},
		{manager: "choco", command: "choco", args: "install pkg -y"},
		{manager: "scoop", command: "scoop", args: "install pkg"},
	}
	for _, tt := range tests {
		t.Run(tt.manager, func(t *testing.T) {
			cmd, args, err := InstallCommand(Host{OS: "windows", PackageManager: tt.manager}, "pkg", "ask")
			if err != nil {
				t.Fatalf("InstallCommand: %v", err)
			}
			if cmd != tt.command || strings.Join(args, " ") != tt.args {
				t.Fatalf("got %s %v, want %s %s", cmd, args, tt.command, tt.args)
			}
		})
	}
}

func TestInstallCommandWindowsRequiresElevationWhenStandardToken(t *testing.T) {
	stubElevation(t, ElevationFacts{Platform: "windows", Mechanism: "windows-uac"})
	_, _, err := InstallCommand(Host{OS: "windows", PackageManager: "winget"}, "Git.Git", "ask")
	if !errors.Is(err, ErrElevationRequired) {
		t.Fatalf("error = %v, want ErrElevationRequired", err)
	}
	if !strings.Contains(err.Error(), "winget install --id Git.Git") {
		t.Fatalf("error = %q, want exact elevated prompt command", err)
	}
}

func TestInstallCommandUnknownOS(t *testing.T) {
	_, _, err := InstallCommand(Host{OS: "freebsd"}, "pkg", "ask")
	if err == nil || !strings.Contains(err.Error(), "freebsd") {
		t.Fatalf("expected unsupported error, got %v", err)
	}
}

func TestInstallCommandEmptyOS(t *testing.T) {
	_, _, err := InstallCommand(Host{}, "pkg", "ask")
	if err == nil || !strings.Contains(err.Error(), "this platform") {
		t.Fatalf("expected platform error, got %v", err)
	}
}

func TestInstallCommandPreviewMatchesExecution(t *testing.T) {
	previous := ElevationFactsFn
	t.Cleanup(func() { ElevationFactsFn = previous })

	for _, host := range []Host{
		{OS: "linux", PackageManager: "apt"},
		{OS: "linux", PackageManager: "pacman"},
		{OS: "darwin", PackageManager: "brew"},
		{OS: "windows", PackageManager: "winget"},
		{OS: "windows", PackageManager: "choco"},
		{OS: "windows", PackageManager: "scoop"},
	} {
		platform := host.OS
		if platform == "darwin" {
			platform = "macos"
		}
		ElevationFactsFn = func() ElevationFacts {
			return ElevationFacts{Platform: platform, Elevated: true, CanElevate: true}
		}
		previewCommand, previewArgs, previewErr := InstallCommandPreview(host, "testpkg")
		command, args, err := InstallCommand(host, "testpkg", "ask")
		if err != nil || previewErr != nil || command != previewCommand || strings.Join(args, " ") != strings.Join(previewArgs, " ") {
			t.Errorf("host=%+v preview=(%q %v, %v), install=(%q %v, %v)", host, previewCommand, previewArgs, previewErr, command, args, err)
		}
	}
}

func TestWithSudoAskMode(t *testing.T) {
	stubLookups(t)

	LookPathFn = func(name string) (string, error) {
		if name == helpersSudo {
			return hostreqkitInstallTestSudoPath, nil
		}
		return "", os.ErrNotExist
	}

	cmd, args, err := WithSudo("ask", "apt-get", []string{"install", "-y", "jq"})
	if err != nil {
		t.Fatal(err)
	}
	if cmd != helpersSudo {
		t.Fatalf("command = %q", cmd)
	}
	if args[0] != "apt-get" {
		t.Fatalf("args[0] = %q", args[0])
	}
}

func TestWithSudoEmptyModeDefaultsToSkip(t *testing.T) {
	// Empty `--sudo-mode` is the operator typing `vrooli setup` with no
	// flag. We default to "skip" so the run is non-interactive — items
	// requiring root land in the Needs-sudo group via the typed sentinel
	// and the action block points at `sudo vrooli setup`.
	stubLookups(t)
	origRoot := RunningAsRootFn
	defer func() { RunningAsRootFn = origRoot }()
	RunningAsRootFn = func() bool { return false }

	LookPathFn = func(name string) (string, error) {
		if name == helpersSudo {
			return hostreqkitInstallTestSudoPath, nil
		}
		return "", os.ErrNotExist
	}

	_, _, err := WithSudo("", "apt-get", []string{"install"})
	if !IsSudoSkipped(err) {
		t.Fatalf("empty mode should default to skip (got err=%v)", err)
	}
}

func TestWithSudoRootSkipsWrap(t *testing.T) {
	// Already running as root: WithSudo must be a no-op regardless of mode,
	// otherwise `sudo vrooli setup` would self-fail with ErrSudoSkipped on
	// every privileged command.
	stubLookups(t)
	origRoot := RunningAsRootFn
	defer func() { RunningAsRootFn = origRoot }()
	RunningAsRootFn = func() bool { return true }

	LookPathFn = func(name string) (string, error) {
		if name == helpersSudo {
			return hostreqkitInstallTestSudoPath, nil
		}
		return "", os.ErrNotExist
	}

	for _, mode := range []string{"", "ask", "skip", "error"} {
		t.Run(mode, func(t *testing.T) {
			cmd, args, err := WithSudo(mode, "apt-get", []string{"install"})
			if err != nil {
				t.Fatalf("mode=%q: unexpected error %v", mode, err)
			}
			if cmd != "apt-get" || strings.Join(args, " ") != "install" {
				t.Fatalf("mode=%q: expected bare command, got %s %v", mode, cmd, args)
			}
		})
	}
}

func TestWithSudoSkipMode(t *testing.T) {
	stubAvailableSudo(t)

	_, _, err := WithSudo("skip", "apt-get", []string{"install"})
	if err == nil || !strings.Contains(err.Error(), "skip") {
		t.Fatalf("expected skip error, got %v", err)
	}
}

func TestWithSudoErrorMode(t *testing.T) {
	stubAvailableSudo(t)

	_, _, err := WithSudo("error", "apt-get", []string{"install"})
	if err == nil || !strings.Contains(err.Error(), "error") {
		t.Fatalf("expected error mode error, got %v", err)
	}
}

func TestWithSudoInvalidMode(t *testing.T) {
	stubAvailableSudo(t)

	_, _, err := WithSudo("bogus", "apt-get", []string{"install"})
	if err == nil || !strings.Contains(err.Error(), "invalid sudo mode") {
		t.Fatalf("expected invalid mode error, got %v", err)
	}
}

func TestWithSudoUnavailableFailsClosed(t *testing.T) {
	stubUnavailableLookups(t)

	_, _, err := WithSudo("ask", "apt-get", []string{"install", "-y", "jq"})
	if !errors.Is(err, ErrElevationUnavailable) {
		t.Fatalf("expected typed elevation error, got %v", err)
	}
}

func TestWithSudoUnavailableErrorModeFailsClosed(t *testing.T) {
	stubUnavailableLookups(t)

	_, _, err := WithSudo("error", "apt-get", []string{"install", "-y", "jq"})
	if !errors.Is(err, ErrElevationUnavailable) {
		t.Fatalf("expected typed elevation error, got %v", err)
	}
}

func TestWithSudoUnavailableSkipModeFailsClosed(t *testing.T) {
	stubUnavailableLookups(t)

	_, _, err := WithSudo("skip", "apt-get", []string{"install"})
	if !errors.Is(err, ErrElevationUnavailable) {
		t.Fatalf("expected typed elevation error, got %v", err)
	}
}

func TestWithSudoWindowsRequiresManualElevation(t *testing.T) {
	stubLookups(t)
	ElevationFactsFn = func() ElevationFacts { return ElevationFacts{Platform: "windows", Mechanism: "windows-uac"} }
	_, _, err := WithSudo("ask", "winget", []string{"install", "pkg"})
	if !errors.Is(err, ErrElevationRequired) || !strings.Contains(err.Error(), "winget install pkg") {
		t.Fatalf("expected exact manual elevation command, got %v", err)
	}
}

func TestWindowsElevationFactsFailClosed(t *testing.T) {
	tests := []struct {
		name     string
		elevated bool
		err      error
		want     ElevationFacts
	}{
		{name: "elevated token", elevated: true, want: ElevationFacts{Platform: "windows", Elevated: true, CanElevate: true, Mechanism: "windows-token"}},
		{name: "standard token", want: ElevationFacts{Platform: "windows", Mechanism: "windows-uac"}},
		{name: "token unavailable", err: errors.New("token query failed"), want: ElevationFacts{Platform: "windows", Mechanism: "windows-token-unknown"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := windowsElevationFacts(tt.elevated, tt.err); got != tt.want {
				t.Fatalf("windowsElevationFacts() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestWithSudoElevationMatrixNeverFailsOpen(t *testing.T) {
	stubLookups(t)

	tests := []struct {
		name       string
		facts      ElevationFacts
		mode       string
		wantCmd    string
		wantErr    error
		wantPrefix string
	}{
		{name: "linux elevated skip", facts: ElevationFacts{Platform: "linux", Elevated: true, CanElevate: true}, mode: "skip", wantCmd: "apt-get"},
		{name: "linux sudo ask", facts: ElevationFacts{Platform: "linux", CanElevate: true, Mechanism: helpersSudo}, mode: "ask", wantCmd: helpersSudo, wantPrefix: "apt-get install"},
		{name: "linux sudo skip", facts: ElevationFacts{Platform: "linux", CanElevate: true, Mechanism: helpersSudo}, mode: "skip", wantErr: ErrSudoSkipped},
		{name: "linux no elevation", facts: ElevationFacts{Platform: "linux", Mechanism: "none"}, mode: "ask", wantErr: ErrElevationUnavailable},
		{name: "darwin no elevation", facts: ElevationFacts{Platform: "darwin", Mechanism: "none"}, mode: "ask", wantErr: ErrElevationUnavailable},
		{name: "windows uac", facts: ElevationFacts{Platform: "windows", Mechanism: "windows-uac"}, mode: "ask", wantErr: ErrElevationRequired},
		{name: "windows elevated token", facts: ElevationFacts{Platform: "windows", Elevated: true, CanElevate: true, Mechanism: "windows-token"}, mode: "ask", wantCmd: "apt-get"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ElevationFactsFn = func() ElevationFacts { return tt.facts }
			cmd, args, err := WithSudo(tt.mode, "apt-get", []string{"install", "pkg"})
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if cmd != "" || args != nil {
					t.Fatalf("failed command returned executable: %q %v", cmd, args)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cmd != tt.wantCmd || (tt.wantPrefix != "" && !strings.Contains(strings.Join(args, " "), tt.wantPrefix)) {
				t.Fatalf("command = %q %v", cmd, args)
			}
		})
	}
}

func TestWithSudoSkipModeReturnsTypedSentinel(t *testing.T) {
	stubAvailableSudo(t)

	_, _, err := WithSudo("skip", "apt-get", []string{"install"})
	if !IsSudoSkipped(err) {
		t.Fatalf("IsSudoSkipped(%v) = false, want true", err)
	}
}

func TestWithSudoErrorModeReturnsTypedSentinel(t *testing.T) {
	stubAvailableSudo(t)

	_, _, err := WithSudo("error", "apt-get", []string{"install"})
	if !IsSudoSkipped(err) {
		t.Fatalf("IsSudoSkipped(%v) = false, want true", err)
	}
}

func TestIsSudoSkippedRecognizesWrappedErrors(t *testing.T) {
	wrapped := fmt.Errorf("apt install kdump-tools failed: %w: automatic install skipped because --sudo-mode=skip", ErrSudoSkipped)
	if !IsSudoSkipped(wrapped) {
		t.Fatalf("expected wrapped sentinel to be detected: %v", wrapped)
	}
}

func TestSudoAvailable(t *testing.T) {
	stubLookups(t)

	LookPathFn = func(name string) (string, error) {
		if name == helpersSudo {
			return hostreqkitInstallTestSudoPath, nil
		}
		return "", os.ErrNotExist
	}
	if !SudoAvailable() {
		t.Fatal("sudo should be available")
	}

	LookPathFn = func(string) (string, error) { return "", os.ErrNotExist }
	if SudoAvailable() {
		t.Fatal("sudo should not be available")
	}
}

func TestPackageNameForHost(t *testing.T) {
	m := ToolManifest{
		DefaultPackage: "fallback",
		Packages: map[string]string{
			"brew":    "brew-pkg",
			"apt-get": "apt-pkg",
		},
	}

	if got := m.PackageNameForHost(Host{PackageManager: "brew"}); got != "brew-pkg" {
		t.Fatalf("brew = %q", got)
	}
	if got := m.PackageNameForHost(Host{PackageManager: "apt-get"}); got != "apt-pkg" {
		t.Fatalf("apt-get = %q", got)
	}
	if got := m.PackageNameForHost(Host{PackageManager: "dnf"}); got != "fallback" {
		t.Fatalf("dnf fallback = %q", got)
	}
	if got := m.PackageNameForHost(Host{PackageManager: ""}); got != "fallback" {
		t.Fatalf("empty = %q", got)
	}
}

func TestPackageNameForHostEmptyManifest(t *testing.T) {
	m := ToolManifest{}
	if got := m.PackageNameForHost(Host{PackageManager: "brew"}); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}

func TestAptRepoInstallerInspectPlatforms(t *testing.T) {
	stubLookups(t)
	LookPathFn = func(name string) (string, error) {
		if name == "vault" {
			return "/usr/bin/vault", nil
		}
		return "", os.ErrNotExist
	}
	installer := AptRepoInstaller{
		Manifest: ToolManifest{
			Name: "vault", Commands: []string{"vault"},
			Packages: map[string]string{"brew": "hashicorp/tap/vault", "winget": "Hashicorp.Vault"},
		},
		AptPackage: "vault",
	}
	requirement := hostreqspec.ResolvedRequirement{Name: "vault", Kind: hostreqspec.KindTool}
	tests := []struct {
		name        string
		host        Host
		wantPkg     string
		wantStatus  SupportClass
		wantInstall bool
	}{
		{name: "apt", host: Host{OS: "linux", PackageManager: "apt"}, wantPkg: "vault", wantInstall: true, wantStatus: SupportSupported},
		{name: "brew", host: Host{OS: "darwin", PackageManager: "brew"}, wantPkg: "hashicorp/tap/vault", wantInstall: true, wantStatus: SupportSupported},
		{name: "winget", host: Host{OS: "windows", PackageManager: "winget"}, wantPkg: "Hashicorp.Vault", wantInstall: true, wantStatus: SupportSupported},
		{name: "unsupported", host: Host{OS: "linux", PackageManager: "dnf"}, wantStatus: SupportUnsupported},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			status := installer.Inspect(test.host, requirement)
			if status.SupportClass != test.wantStatus {
				t.Fatalf("SupportClass = %q, want %q", status.SupportClass, test.wantStatus)
			}
			if status.PackageName != test.wantPkg {
				t.Fatalf("PackageName = %q, want %q", status.PackageName, test.wantPkg)
			}
			if status.InstallSupported != test.wantInstall {
				t.Fatalf("InstallSupported = %t, want %t", status.InstallSupported, test.wantInstall)
			}
		})
	}
}

type aptRepositorySetupSessionStub struct {
	repository string
	key        []byte
	source     string
	packages   []string
	repoErr    error
}

func (s *aptRepositorySetupSessionStub) InstallPackage(manager, packageName string) error {
	s.packages = append(s.packages, manager+":"+packageName)
	return nil
}

func (s *aptRepositorySetupSessionStub) InstallAptRepository(repository string, key []byte, source string) error {
	s.repository, s.key, s.source = repository, append([]byte(nil), key...), source
	return s.repoErr
}

func (*aptRepositorySetupSessionStub) InstallOnboardingApplyGrant([]string, []string) error {
	return nil
}

func (*aptRepositorySetupSessionStub) InstallAppArmorProfile(string) error { return nil }

func TestAptRepoInstallerUsesSetupSessionForRepositoryAndPackage(t *testing.T) {
	stubLookups(t)
	LookPathFn = func(name string) (string, error) {
		if name == "vault" {
			return "/usr/bin/vault", nil
		}
		if name == helpersSudo {
			return hostreqkitInstallTestSudoPath, nil
		}
		return "", os.ErrNotExist
	}
	originalRecord, originalProbe, originalRun := RecordPackageInstallFn, ProbePackageStateFn, RunCommandFn
	RecordPackageInstallFn = func(PackageInstallRecord) error { return nil }
	ProbePackageStateFn = func(string, string) (PackageObservation, string, error) {
		return PackageAbsent, "", nil
	}
	RunCommandFn = func(string, []string, EnsureOptions) error {
		t.Fatal("setup APT installation escaped the shared session")
		return nil
	}
	t.Cleanup(func() {
		RecordPackageInstallFn, ProbePackageStateFn, RunCommandFn = originalRecord, originalProbe, originalRun
	})

	session := &aptRepositorySetupSessionStub{}
	installer := AptRepoInstaller{
		Manifest:   ToolManifest{Name: "vault", Commands: []string{"vault"}},
		Repository: "hashicorp",
		AptPackage: "vault", KeyringPath: "/usr/share/keyrings/hashicorp-archive-keyring.gpg",
		SourcePath: "/etc/apt/sources.list.d/hashicorp.list", BinaryKey: true,
		DownloadKey: func() ([]byte, error) { return []byte("test-key"), nil },
		SourceLine: func(Host) string {
			return "deb [signed-by=/usr/share/keyrings/hashicorp-archive-keyring.gpg arch=amd64] https://apt.releases.hashicorp.com jammy main"
		},
	}
	status := ItemStatus{SupportClass: SupportSupported}
	result, err := installer.Apply(Host{OS: "linux", PackageManager: "apt"}, status, EnsureOptions{SudoMode: "ask", SetupPrivilegeSession: session})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Installed || session.repository != "hashicorp" || string(session.key) != "test-key" || session.source != "deb [signed-by=/usr/share/keyrings/hashicorp-archive-keyring.gpg arch=amd64] https://apt.releases.hashicorp.com jammy main" {
		t.Fatalf("repository operation = %+v, result = %+v", session, result)
	}
	if strings.Join(session.packages, ",") != "apt-get:vault" {
		t.Fatalf("package operations = %v", session.packages)
	}
}

func TestAptRepoInstallerDoesNotInstallPackageAfterRepositoryFailure(t *testing.T) {
	stubLookups(t)
	LookPathFn = func(name string) (string, error) {
		if name == helpersSudo {
			return hostreqkitInstallTestSudoPath, nil
		}
		return "", os.ErrNotExist
	}
	session := &aptRepositorySetupSessionStub{repoErr: errors.New("index update failed")}
	installer := AptRepoInstaller{
		Manifest: ToolManifest{Name: "vault", Commands: []string{"vault"}}, Repository: "hashicorp",
		AptPackage: "vault", KeyringPath: "/usr/share/keyrings/hashicorp-archive-keyring.gpg",
		SourcePath: "/etc/apt/sources.list.d/hashicorp.list", BinaryKey: true,
		DownloadKey: func() ([]byte, error) { return []byte("test-key"), nil },
		SourceLine: func(Host) string {
			return "deb [signed-by=/usr/share/keyrings/hashicorp-archive-keyring.gpg arch=amd64] https://apt.releases.hashicorp.com jammy main"
		},
	}
	result, err := installer.ApplyWithNotes(Host{OS: "linux", PackageManager: "apt"}, ItemStatus{SupportClass: SupportSupported, Applied: true, Notes: []string{"inspection detail"}}, EnsureOptions{SudoMode: "ask", SetupPrivilegeSession: session})
	if err != nil {
		t.Fatal(err)
	}
	if result.ExecutionState != ExecutionFailed || !result.Applied || strings.Join(result.Notes, "\n") != "inspection detail\nindex update failed" {
		t.Fatalf("repository failure status = %+v", result)
	}
	if len(session.packages) != 0 {
		t.Fatalf("package install ran after repository failure: %v", session.packages)
	}
}

func TestGoInstallInstallerInspectPresentAbsentAndVersionMismatch(t *testing.T) {
	stubLookups(t)
	manifest := ToolManifest{Name: "plugin", Commands: []string{"plugin"}, VersionArgs: []string{"--version"}}
	installer := GoInstallInstaller{Manifest: manifest, ModulePath: "example/plugin", Version: "v1.2.3", BinaryName: "plugin", Kind: InstallKindGo}
	requirement := hostreqspec.ResolvedRequirement{Name: "plugin", Kind: hostreqspec.KindTool}

	LookPathFn = func(name string) (string, error) {
		if name == "go" {
			return "/usr/local/go/bin/go", nil
		}
		if name == "plugin" {
			return "/usr/local/bin/plugin", nil
		}
		return "", os.ErrNotExist
	}
	CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "plugin" {
			return []byte("plugin v9.9.9\n"), nil
		}
		return nil, os.ErrNotExist
	}
	present := installer.Inspect(Host{OS: "linux"}, requirement)
	if !present.Installed || present.ExecutionState != ExecutionAlreadyPresent {
		t.Fatalf("present status = %+v", present)
	}
	if present.Version != "plugin v9.9.9" {
		t.Fatalf("observed version = %q", present.Version)
	}
	if present.PackageName != "example/plugin@v1.2.3" {
		t.Fatalf("package reference = %q", present.PackageName)
	}

	LookPathFn = func(name string) (string, error) {
		if name == "go" {
			return "/usr/local/go/bin/go", nil
		}
		return "", os.ErrNotExist
	}
	absent := installer.Inspect(Host{OS: "linux"}, requirement)
	if absent.Installed || !absent.InstallSupported {
		t.Fatalf("absent status = %+v", absent)
	}
}

func TestSysctlApplierInspectStates(t *testing.T) {
	stubLookups(t)
	applier := SysctlApplier{
		ConfigPath: "/etc/sysctl.d/test.conf",
		Parameters: []SysctlParameter{{Name: "net.test.one", Value: 4}, {Name: "net.test.minimum", Value: 8, Minimum: true, ReadFailure: -1}},
	}
	requirement := hostreqspec.ResolvedRequirement{Name: "test", Kind: hostreqspec.KindSafeguard}
	fullConfig := applier.ConfigContent()
	ReadFileFn = func(path string) ([]byte, error) {
		switch path {
		case "/proc/sys/net/test/one":
			return []byte("4"), nil
		case "/proc/sys/net/test/minimum":
			return []byte("9"), nil
		case applier.ConfigPath:
			return []byte(fullConfig), nil
		default:
			return nil, os.ErrNotExist
		}
	}
	ready := applier.Inspect(Host{OS: "linux", SupportsSysctl: true}, requirement)
	if !ready.Applied || ready.ExecutionState != ExecutionAlreadyPresent {
		t.Fatalf("already-applied status = %+v", ready)
	}

	ReadFileFn = func(path string) ([]byte, error) {
		if path == "/proc/sys/net/test/one" {
			return []byte("2"), nil
		}
		if path == "/proc/sys/net/test/minimum" {
			return []byte("9"), nil
		}
		return []byte(fullConfig), nil
	}
	needsApply := applier.Inspect(Host{OS: "linux", SupportsSysctl: true}, requirement)
	if needsApply.Applied || needsApply.ExecutionState != ExecutionPending {
		t.Fatalf("needs-apply status = %+v", needsApply)
	}

	ReadFileFn = func(string) ([]byte, error) { return nil, os.ErrPermission }
	readFailure := applier.Inspect(Host{OS: "linux", SupportsSysctl: true}, requirement)
	if readFailure.Applied || readFailure.ExecutionState != ExecutionPending {
		t.Fatalf("read-failure status = %+v", readFailure)
	}
}

func TestPackageRemovalCommandUsesCanonicalManagers(t *testing.T) {
	tests := []struct {
		manager string
		command string
		args    string
	}{
		{manager: "apt", command: "apt-get", args: "remove -y -- testpkg"},
		{manager: "apt-get", command: "apt-get", args: "remove -y -- testpkg"},
		{manager: "dnf", command: "dnf", args: "remove -y testpkg"},
		{manager: "yum", command: "yum", args: "remove -y testpkg"},
		{manager: "zypper", command: "zypper", args: "remove -y testpkg"},
		{manager: "pacman", command: "pacman", args: "-Rns --noconfirm testpkg"},
		{manager: "apk", command: "apk", args: "del testpkg"},
		{manager: "homebrew", command: "brew", args: "uninstall -- testpkg"},
		{manager: "winget", command: "winget", args: "uninstall --id testpkg --exact --silent"},
		{manager: "choco", command: "choco", args: "uninstall testpkg -y"},
		{manager: "scoop", command: "scoop", args: "uninstall testpkg"},
	}
	for _, tt := range tests {
		t.Run(tt.manager, func(t *testing.T) {
			command, args, err := PackageRemovalCommand(tt.manager, "testpkg")
			if err != nil {
				t.Fatalf("PackageRemovalCommand: %v", err)
			}
			if command != tt.command || strings.Join(args, " ") != tt.args {
				t.Fatalf("got %s %v, want %s %s", command, args, tt.command, tt.args)
			}
		})
	}
	if _, _, err := PackageRemovalCommand("unknown", "testpkg"); err == nil {
		t.Fatal("expected error for unsupported package manager")
	}
}

func TestLinuxPackageManagerCandidatesAreSupportedByInstall(t *testing.T) {
	for _, manager := range LinuxPackageManagers() {
		if manager == helpersBrew {
			t.Fatalf("LinuxPackageManagers must contain only system managers, got %q", manager)
		}
		if _, _, err := InstallCommandPreview(Host{OS: "linux", PackageManager: manager}, "testpkg"); err != nil {
			t.Fatalf("LinuxPackageManagers entry %q is not installable: %v", manager, err)
		}
	}
}

func TestWindowsAndDarwinPackageManagerCandidatesAreInstallable(t *testing.T) {
	for _, manager := range WindowsHostPackageManagers() {
		if _, _, err := InstallCommandPreview(Host{OS: "windows", PackageManager: manager}, "Git.Git"); err != nil {
			t.Fatalf("WindowsHostPackageManagers entry %q is not installable: %v", manager, err)
		}
	}
	for _, manager := range DarwinHostPackageManagers() {
		if _, _, err := InstallCommandPreview(Host{OS: "darwin", PackageManager: manager}, "jq"); err != nil {
			t.Fatalf("DarwinHostPackageManagers entry %q is not installable: %v", manager, err)
		}
	}
}
