//go:build linux

package androidsdk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeAVDTool(t *testing.T, path, script string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func fixtureAVDLayout(t *testing.T, adbScript, emulatorScript string) sdkLayout {
	t.Helper()
	dir := t.TempDir()
	layout := sdkLayout{
		Root: dir, SDKRoot: dir, PlatformTools: filepath.Join(dir, "platform-tools"),
		CmdlineTools: filepath.Join(dir, "cmdline-tools"),
	}
	writeAVDTool(t, filepath.Join(layout.CmdlineTools, "bin", "avdmanager"), `printf 'Available Android Virtual Devices:\n    Name: zeta\n    Path: /avd/zeta.avd\n    Name: alpha\n    Path: /avd/alpha.avd\n    Name: ../unsafe\n    Path: /unsafe\nThe following Android Virtual Devices could not be loaded:\n    Name: broken\n    Path: /broken\n'`)
	writeAVDTool(t, filepath.Join(layout.PlatformTools, "adb"), adbScript)
	writeAVDTool(t, layout.emulatorPath(), emulatorScript)
	t.Setenv("ADB_SERVER_SOCKET", "")
	t.Setenv("ANDROID_ADB_SERVER_ADDRESS", "")
	t.Setenv("ANDROID_ADB_SERVER_PORT", "")
	return layout
}

func TestAVDStartReusesExactRunningProfile(t *testing.T) {
	layout := fixtureAVDLayout(t, `
case "$*" in
 devices) printf 'List of devices attached\nphone device\nemulator-5554 device\nemulator-5556 device\n' ;;
 "-s emulator-5554 emu avd name") printf 'zeta\r\nOK\r\n' ;;
 "-s emulator-5556 emu avd name") printf 'alpha\r\nOK\r\n' ;;
 "-s emulator-5556 emu avd path") printf '/avd/alpha.avd\r\nOK\r\n' ;;
 "-s emulator-5556 shell getprop sys.boot_completed") printf '1\r\n' ;;
 *) exit 10 ;;
esac`, `exit 20`)
	profiles, err := layout.avdProfiles(t.Context())
	if err != nil || len(profiles) != 2 || profiles[0] != (avdProfile{ID: "alpha", Name: "alpha", path: "/avd/alpha.avd"}) || profiles[1].ID != "zeta" {
		t.Fatalf("profiles = %#v, err = %v", profiles, err)
	}
	ready, err := layout.startAVD(t.Context(), layout.Root, "alpha")
	if err != nil || ready != (avdReady{Profile: "alpha", Serial: "emulator-5556"}) {
		t.Fatalf("ready = %#v, err = %v", ready, err)
	}
	if _, err := layout.startAVD(t.Context(), layout.Root, "missing"); !errors.Is(err, errAVDUnknown) {
		t.Fatalf("unknown profile = %v", err)
	}
}

func TestAVDStopSelectsExplicitVerifiedProfile(t *testing.T) {
	layout := fixtureAVDLayout(t, `
case "$*" in
 devices) printf 'List of devices attached\nphone device\nemulator-5554 device\nemulator-5556 device\n' ;;
 "-s emulator-5554 emu avd name") printf 'zeta\r\nOK\r\n' ;;
 "-s emulator-5556 emu avd name") printf 'alpha\r\nOK\r\n' ;;
 "-s emulator-5556 emu avd path") printf '/avd/alpha.avd\r\nOK\r\n' ;;
 "-s emulator-5556 emu kill") printf 'OK\n' ;;
 *) exit 10 ;;
esac`, `exit 20`)
	t.Setenv("ANDROID_SERIAL", "")
	if err := layout.stopAVD(t.Context(), ""); err == nil {
		t.Fatal("ambiguous stop was accepted")
	}
	if err := layout.stopAVD(t.Context(), "alpha"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_SERIAL", "phone")
	if err := layout.stopAVD(t.Context(), ""); err == nil {
		t.Fatal("physical device was accepted as an emulator stop selector")
	}
}

func TestAVDBootRejectsDifferentProfileOnReadySerial(t *testing.T) {
	layout := fixtureAVDLayout(t, `
case "$*" in
 "-s emulator-5554 emu avd name") printf 'zeta\r\nOK\r\n' ;;
 "-s emulator-5554 shell getprop sys.boot_completed") printf '1\r\n' ;;
 *) exit 10 ;;
esac`, `exit 20`)
	if _, err := layout.awaitAVD(t.Context(), avdProfile{ID: "alpha", path: "/avd/alpha.avd"}, "emulator-5554", nil); err == nil {
		t.Fatal("readiness incorrectly attributed another profile's boot to this AVD")
	}
}

func TestAVDBootRejectsSameNameFromAnotherAVDHome(t *testing.T) {
	layout := fixtureAVDLayout(t, `
case "$*" in
 "-s emulator-5554 emu avd name") printf 'alpha\r\nOK\r\n' ;;
 "-s emulator-5554 emu avd path") printf '/other/alpha.avd\r\nOK\r\n' ;;
 "-s emulator-5554 shell getprop sys.boot_completed") printf '1\r\n' ;;
 *) exit 10 ;;
esac`, `exit 20`)
	if _, err := layout.awaitAVD(t.Context(), avdProfile{ID: "alpha", path: "/avd/alpha.avd"}, "emulator-5554", nil); err == nil {
		t.Fatal("readiness accepted a same-name profile from the wrong AVD home")
	}
}

func TestAVDLifecycleLockRefusesConcurrentMutation(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "lifecycle.lock")
	release, err := lockAVD(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockAVD(lockPath); !errors.Is(err, errAVDBusy) {
		t.Fatalf("second lock error = %v", err)
	}
	release()
	release, err = lockAVD(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestAVDAwaitRespectsBootDeadline(t *testing.T) {
	layout := fixtureAVDLayout(t, `exit 10`, `exit 20`)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	_, err := layout.awaitAVD(ctx, avdProfile{ID: "alpha", path: "/avd/alpha.avd"}, "emulator-5554", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}
}
