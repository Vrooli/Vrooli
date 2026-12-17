package androidsdk

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSessionReadinessChecksOnlyInstalledGuestTools(t *testing.T) {
	root := t.TempDir()
	l := sdkLayout{SDKRoot: root, CmdlineTools: filepath.Join(root, "cmdline-tools"), PlatformTools: filepath.Join(root, "platform-tools"), JDKRoot: filepath.Join(root, "jdk")}
	const image = "system-images;android-36;google_apis;x86_64"
	if reason := l.sessionUnavailable(image); reason != "android_image_unavailable" {
		t.Fatalf("missing image reported as %q", reason)
	}
	add := func(file string) {
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("exit 1"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	add(filepath.Join(root, "system-images", "android-36", "google_apis", "x86_64", "system.img"))
	if reason := l.sessionUnavailable(image); reason != "android_sdk_unavailable" {
		t.Fatalf("missing tools reported as %q", reason)
	}
	for _, tool := range []string{"platform-tools/" + executable("adb"), "cmdline-tools/bin/" + executable("avdmanager"), "emulator/" + executable("emulator"), "jdk/bin/" + executable("java")} {
		add(filepath.Join(root, tool))
	}
	if reason := l.sessionUnavailable(image); reason != "" {
		t.Fatal(reason)
	}
}
