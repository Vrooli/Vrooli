package nodebootstrap

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

func TestToolchainDirsFollowTargetPlatform(t *testing.T) {
	home := t.TempDir()
	rt, _, _, _ := newTestRuntime(t, home, &fakeExec{}, "windows", "amd64", 0)
	programFiles := filepath.Join(home, "Program Files")
	localAppData := filepath.Join(home, "AppData", "Local")
	rt.Environ = append(rt.Environ, "ProgramFiles="+programFiles, "LOCALAPPDATA="+localAppData)
	engine := New(Options{}, rt)
	windowsDirs := engine.toolchainDirs()
	goBin := filepath.Join(programFiles, "Go", "bin")
	if len(windowsDirs) == 0 || windowsDirs[0] != goBin {
		t.Fatalf("windows toolchain dirs = %v, want %s first", windowsDirs, goBin)
	}
	for _, dir := range windowsDirs {
		if dir == "/usr/local/go/bin" || dir == "/opt/homebrew/bin" {
			t.Fatalf("windows toolchain dirs contain a Unix-only path: %v", windowsDirs)
		}
	}

	rtUnix, _, _, _ := newTestRuntime(t, home, &fakeExec{}, "linux", "amd64", 0)
	unixDirs := New(Options{}, rtUnix).toolchainDirs()
	foundGo := false
	for _, dir := range unixDirs {
		if dir == "/usr/local/go/bin" {
			foundGo = true
		}
	}
	if !foundGo {
		t.Fatalf("linux toolchain dirs = %v, want /usr/local/go/bin", unixDirs)
	}
	for _, dir := range unixDirs {
		if strings.Contains(dir, "Go\\bin") {
			t.Fatalf("linux toolchain dirs contain a Windows path: %v", unixDirs)
		}
	}
}

func TestInteractiveLinuxSetupUsesOperatorSudoPrompt(t *testing.T) {
	home := t.TempDir()
	fake := &fakeExec{}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 1000)
	rt.Interactive = true
	engine := New(Options{SetupProfile: projectsetup.ProfileMinimal}, rt)
	flags := strings.Join(engine.setupFlags(context.Background(), false), " ")
	if !strings.Contains(flags, "--sudo-mode ask") {
		t.Fatalf("interactive Linux setup flags = %q, want --sudo-mode ask", flags)
	}

	unattended, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 1000)
	unattended.Interactive = false
	flags = strings.Join(New(Options{SetupProfile: projectsetup.ProfileMinimal}, unattended).setupFlags(context.Background(), false), " ")
	if strings.Contains(flags, "--sudo-mode") {
		t.Fatalf("unattended Linux setup flags = %q, must not prompt", flags)
	}
}

func TestPasswordlessLinuxJoinLeavesSetupAndPackagesWithTheEnrolledUser(t *testing.T) {
	home := t.TempDir()
	fake := &fakeExec{fn: func(ExecSpec) (ExecResult, error) { return ExecResult{}, nil }}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 1000)
	engine := New(Options{VrooliBin: rt.ExePath, StateDir: filepath.Join(home, "agent"), CheckoutDir: filepath.Join(home, "vrooli")}, rt)
	if _, err := engine.stepSetup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, wrapped := fake.find("sudo", "setup"); wrapped {
		t.Fatal("sudo would generate the first package snapshot in the administrator's home")
	}
	setup, found := fake.find(rt.ExePath, "setup", "--sudo-mode ask")
	if !found || envValue(setup.Env, "VROOLI_NONINTERACTIVE") != "1" || envValue(setup.Env, "VROOLI_SOURCE_ROOT") != engine.opts.CheckoutDir {
		t.Fatalf("expected unattended setup with a scoped privilege session, got %+v", fake.snapshot())
	}
}

func TestReadSetupResultUsesStructuredNeedsSudoContract(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup-result.json")
	data := `{"version":"v1","status":"success","category":"success","stage":"complete","needs_sudo_requirements":["kdump-tools","sysctl-hardening"]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	result, ok := readSetupResult(path)
	if !ok || result.Category != "success" || len(result.NeedsSudoRequirements) != 2 {
		t.Fatalf("readSetupResult(ok=%v, result=%+v)", ok, result)
	}
	if got := formatNeedsSudoRequirements(result, ok); !strings.Contains(got, "2 root-required requirement(s) skipped for privilege") || !strings.Contains(got, "kdump-tools") || !strings.Contains(got, "sysctl-hardening") {
		t.Fatalf("formatted needs-sudo = %q", got)
	}
	if got := formatNeedsSudoRequirements(projectsetup.SetupResult{}, false); got != "" {
		t.Fatalf("missing result formatted as %q", got)
	}
}
