//go:build windows

package nodebootstrap

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	nodestate "github.com/vrooli/platform-go/nodestate"
)

func TestWindowsParseOptionsDefaultsServiceUserStateDirAndProfile(t *testing.T) {
	home := `C:\Users\alice`
	localAppData := `C:\Users\alice\AppData\Local`
	env := ParseEnv{
		Getenv: func(key string) string {
			if key == "LOCALAPPDATA" {
				return localAppData
			}
			return ""
		},
		Home:     home,
		Hostname: "win-box",
		UserName: "alice",
		GOOS:     "windows",
	}
	opts, err := ParseOptions([]string{"--control-plane-url", "http://cp:18767", "--profile", "presence"}, env)
	if err != nil {
		t.Fatalf("ParseOptions: %v", err)
	}
	if opts.SetupProfile != "minimal" {
		t.Fatalf("SetupProfile = %q, want canonical minimal", opts.SetupProfile)
	}
	if opts.ServiceUser != "alice" {
		t.Fatalf("ServiceUser = %q, want current Windows user", opts.ServiceUser)
	}
	wantStateDir := nodestate.DefaultStateDir("windows", home, env.Getenv)
	if opts.StateDir != wantStateDir {
		t.Fatalf("StateDir = %q, want %q", opts.StateDir, wantStateDir)
	}
	if !strings.HasPrefix(opts.CheckoutDir, home+string(filepath.Separator)) {
		t.Fatalf("CheckoutDir = %q, want under home %q", opts.CheckoutDir, home)
	}
}

func TestWindowsDetectOSRequiresElevationThenSetsNamedPipe(t *testing.T) {
	opts := Options{
		ControlPlaneURL: "http://cp:18767",
		NodeName:        "win-box",
		StateDir:        `C:\Users\alice\AppData\Local\Vrooli\Bridge\agent`,
		SetupProfile:    "minimal",
		PresenceOnly:    "true",
		VerifyTimeout:   120,
	}
	rt, _, _, _ := newTestRuntime(t, `C:\Users\alice`, &fakeExec{}, "windows", "amd64", 0)
	rt.ProcessElevated = func() (bool, error) { return false, nil }
	engine := New(opts, rt)
	if _, err := engine.stepDetectOS(context.Background()); err == nil {
		t.Fatal("non-elevated Windows node join was accepted")
	} else {
		var failure *stepFailure
		if !errors.As(err, &failure) || failure.code != 1 || !strings.Contains(failure.detail, "elevated Administrator") {
			t.Fatalf("non-elevated error = %v, want exit 1 with elevation guidance", err)
		}
	}

	rt.ProcessElevated = func() (bool, error) { return true, nil }
	engine = New(opts, rt)
	if _, err := engine.stepDetectOS(context.Background()); err != nil {
		t.Fatalf("elevated stepDetectOS: %v", err)
	}
	if engine.opts.ProvisionSocket != `\\.\pipe\vrooli-bridge-provision` {
		t.Fatalf("ProvisionSocket = %q", engine.opts.ProvisionSocket)
	}
}

func TestWindowsStatusAndSupportPathsUseWindowsContracts(t *testing.T) {
	check := checkStateDirPermissions(`C:\Users\alice\AppData\Local\Vrooli\Bridge\agent`, NodeInspectOptions{GOOS: "windows"})
	if check.Status != NodeCheckOK {
		t.Fatalf("Windows state-dir check = %+v, want ok", check)
	}
	watchdog, loop, manifest := prebuiltSupportPathsFor("windows", `C:\Users\alice\.vrooli\bin`)
	if watchdog != "vrooli-watchdog.exe" || loop != "vrooli-autoheal-loop.exe" || manifest != "vrooli-autoheal-loop.exe.freshness.json" {
		t.Fatalf("support paths = %q %q %q", watchdog, loop, manifest)
	}
}
