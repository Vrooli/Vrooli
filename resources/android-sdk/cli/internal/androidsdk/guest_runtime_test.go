package androidsdk

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/platform-go/substrate"
)

func TestGuestLaunchPlanUsesHostSubstrate(t *testing.T) {
	kind := substrate.GuestKind()
	plan := guestLaunchPlan()
	if kind == "" {
		t.Fatal("expected a known guest substrate on this host")
	}
	if plan.Kind != kind {
		t.Fatalf("launch plan kind = %q, want host guest substrate %q", plan.Kind, kind)
	}
	if plan.GPU == "" || plan.Cores < 1 || plan.MemoryMB < 1 {
		t.Fatalf("incomplete launch plan: %+v", plan)
	}
}

func TestGuestRuntimeIsImplementedForEveryDeclaredGuestSubstrate(t *testing.T) {
	if substrate.GuestKind() == "" {
		t.Fatal("expected a declared guest substrate")
	}
	if reason := guestRuntimeUnavailable(); reason != "" {
		t.Fatalf("guestRuntimeUnavailable() = %q, want implemented", reason)
	}
}

func TestGuestSubstrateStatusReportsSharedKindAndReason(t *testing.T) {
	kind, present, ready, reason := guestSubstrateStatus()
	if kind != substrate.GuestKind() {
		t.Fatalf("status kind = %q, want %q", kind, substrate.GuestKind())
	}
	if strings.TrimSpace(reason) == "" {
		t.Fatal("guest substrate status must explain its reason")
	}
	if ready && !present {
		t.Fatalf("guest substrate marked ready without presence: present=%t ready=%t reason=%s", present, ready, reason)
	}
}

func TestIsolatedGuestEnvironmentKeepsHostOnlySystemVars(t *testing.T) {
	home := filepath.Join(t.TempDir(), "agent-avd-home")
	layout := sdkLayout{
		SDKRoot:       filepath.Join(t.TempDir(), "sdk"),
		PlatformTools: filepath.Join(t.TempDir(), "platform-tools"),
		JDKRoot:       filepath.Join(t.TempDir(), "jdk"),
		AVDHome:       home,
		SessionPort:   "5701",
	}
	t.Setenv("ADB_SERVER_SOCKET", "tcp:127.0.0.1:5037")
	t.Setenv("ANDROID_ADB_SERVER_ADDRESS", "127.0.0.1")
	t.Setenv("ANDROID_ADB_SERVER_PORT", "5037")
	t.Setenv("SystemRoot", `C:\Windows`)
	t.Setenv("SystemDrive", `C:`)
	t.Setenv("windir", `C:\Windows`)
	t.Setenv("ComSpec", `C:\Windows\System32\cmd.exe`)
	t.Setenv("PATHEXT", ".COM;.EXE")
	values := map[string]string{}
	for _, entry := range sdkEnvironment(layout) {
		name, value, ok := strings.Cut(entry, "=")
		if ok {
			values[name] = value
		}
	}
	for _, name := range []string{"HOME", "USERPROFILE", "TMPDIR", "TEMP", "TMP", "LOCALAPPDATA", "APPDATA"} {
		if values[name] != home {
			t.Fatalf("%s = %q, want isolated home %q", name, values[name], home)
		}
	}
	if values["ANDROID_AVD_HOME"] != home || values["ANDROID_SDK_ROOT"] != layout.SDKRoot || values["ANDROID_ADB_SERVER_PORT"] != "5701" {
		t.Fatalf("isolated Android environment = %v", values)
	}
	for _, name := range []string{"SystemRoot", "SystemDrive", "windir", "ComSpec", "PATHEXT"} {
		if values[name] == "" {
			t.Fatalf("system variable %s was dropped from isolated guest environment", name)
		}
	}
	for _, name := range []string{"ADB_SERVER_SOCKET", "ANDROID_ADB_SERVER_ADDRESS"} {
		if _, leaked := values[name]; leaked {
			t.Fatalf("operator variable %s leaked into isolated guest environment", name)
		}
	}
}

func TestAVDLifecycleLockIsExclusiveAcrossPlatforms(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "lifecycle.lock")
	release, err := lockAVD(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockAVD(lockPath); !errors.Is(err, errAVDBusy) {
		t.Fatalf("second lock error = %v, want busy", err)
	}
	release()
	release, err = lockAVD(lockPath)
	if err != nil {
		t.Fatalf("relock after release: %v", err)
	}
	release()
}
