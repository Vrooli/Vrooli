package nodebootstrap

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/platform-go/desktopowner"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func TestDarwinCompanionVerifiesNativeBuildBeforeReplacement(t *testing.T) {
	home := t.TempDir()
	destination := filepath.Join(nodebundle.RuntimeBinDir(home), "device-control-companion")
	writeExecutable(t, destination, "previous")
	links := "/ScreenCaptureKit.framework/ScreenCaptureKit\n/CoreGraphics.framework/CoreGraphics\n"
	fake := &fakeExec{fn: func(spec ExecSpec) (ExecResult, error) {
		switch spec.Name {
		case "go":
			if !slices.Contains(spec.Env, "CGO_ENABLED=1") || !slices.Contains(spec.Env, "GOWORK=off") ||
				!slices.Contains(spec.Args, "./cmd/desktop-companion") || strings.Contains(strings.Join(spec.Args, " "), "main.companionVersion=") {
				t.Fatalf("unexpected native companion build %v", spec.Args)
			}
			i := slices.Index(spec.Args, "-o")
			if i < 0 || i+1 >= len(spec.Args) || spec.Args[i+1] == destination {
				t.Fatal("expected a staged build")
			}
			writeExecutable(t, spec.Args[i+1], "next")
			return ExecResult{}, os.Chmod(spec.Args[i+1], 0o755)
		case "file":
			return ExecResult{Stdout: "Mach-O 64-bit executable arm64"}, nil
		case "otool":
			return ExecResult{Stdout: links}, nil
		default:
			t.Fatalf("unexpected companion command %s", spec.Name)
			return ExecResult{}, nil
		}
	}}
	rt, _, _, _ := newTestRuntime(t, home, fake, platformDarwin, "arm64", 501)
	e := New(Options{SetupProfile: projectsetup.ProfileMinimal, DesktopCompanion: true, CheckoutDir: home}, rt)
	if _, err := e.stepBuildNativeCompanion(t.Context()); err == nil || readFileString(destination) != "previous" || e.companionBin != "" {
		t.Fatalf("incomplete linkage changed the installed helper: %v", err)
	}
	links += "/CoreVideo.framework/CoreVideo\n"
	if _, err := e.stepBuildNativeCompanion(t.Context()); err != nil || readFileString(destination) != "next" || e.companionBin != destination {
		t.Fatalf("verified binary not installed: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(destination))
	if err != nil || len(entries) != 1 {
		t.Fatalf("staged artifacts remain: %v %v", entries, err)
	}
}

func TestWindowsCompanionInvalidUpgradePreservesInstallation(t *testing.T) {
	e := &Engine{home: t.TempDir(), goos: platformWindows, goarch: "amd64", prebuilt: true, prebuiltFingerprint: "current", opts: Options{VrooliBin: filepath.Join(t.TempDir(), "vrooli.exe")}}
	dir := nodebundle.RuntimeBinDir(e.home)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(dir, nodebundle.WindowsCompanion)
	source := filepath.Join(filepath.Dir(e.opts.VrooliBin), nodebundle.WindowsCompanion)
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(destination, "last good")
	write(source, "damaged executable")
	for _, fingerprint := range []string{"stale", "current"} {
		write(source+nodebundle.SidecarSuffix, fingerprint)
		if _, err := e.stepBuildNativeCompanion(t.Context()); err == nil {
			t.Fatalf("accepted damaged bundle %q", fingerprint)
		}
		if readFileString(destination) != "last good" || e.companionBin != "" {
			t.Fatal("failed update changed existing installation")
		}
	}
}

func TestWindowsCompanionNeedsExplicitServiceOptIn(t *testing.T) {
	e := &Engine{goos: platformWindows, agentBin: filepath.Join(t.TempDir(), "agent.exe")}
	if err := os.WriteFile(e.agentBin, []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	before := e.serviceArtifactIdentity()
	if before == "" || slices.Contains(e.agentServiceArgs(t.Context()), "--desktop-companion") {
		t.Fatal("invalid default agent configuration")
	}
	e.rt.Environ = []string{desktopowner.OptInEnvironment + "=1"}
	if e.serviceArtifactIdentity() == before || !slices.Contains(e.agentServiceArgs(t.Context()), "--desktop-companion") {
		t.Fatal("desktop setting did not update the paired service")
	}
}

func TestDesktopEnrollmentEnablesOnlyThePairedService(t *testing.T) {
	for _, platform := range []string{"linux", "darwin", "windows"} {
		t.Run(platform, func(t *testing.T) {
			env := stateDirEnv(t.TempDir(), t.TempDir())
			env.GOOS = platform
			opts, err := ParseOptions([]string{"--control-plane-url", "http://cp:18767", "--setup-profile", "minimal", "--desktop-companion"}, env)
			if err != nil {
				t.Fatal(err)
			}
			e := Engine{opts: opts, goos: platform}
			args := e.agentServiceArgs(t.Context())
			if !slices.Contains(args, "--desktop-companion") || !slices.Contains(args, "--presence-only=true") {
				t.Fatalf("expected typed desktop opt-in with presence only: %v", args)
			}
		})
	}
}
