package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenPlaceUsesManagedStudio(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ROBLOX_STUDIO_HOME", root)
	t.Setenv("ROBLOX_STUDIO_WINE", "")
	t.Setenv("WINEPREFIX", "/foreign/prefix")
	t.Setenv("DISPLAY", ":123")

	bin := filepath.Join(root, "fake-desktop")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, command := range []string{"xdotool", "xdpyinfo"} {
		makePlaceFixture(t, filepath.Join(bin, command), "#!/bin/sh\nexit 0\n", 0700)
	}

	prefix := filepath.Join(root, "prefix")
	exe := filepath.Join(prefix, "drive_c", "users", "test", "AppData", "Local", "Roblox", "Versions", "version-test", "RobloxStudioBeta.exe")
	makePlaceFixture(t, exe, "MZ", 0600)
	project := filepath.Join(root, "project")
	// Whitespace, mixed case, and shell metacharacters must stay in one argument.
	place := filepath.Join(project, "The Third Knock & rain.RBXLX")
	makePlaceFixture(t, place, "test place", 0600)

	drives := filepath.Join(prefix, "dosdevices")
	if err := os.Mkdir(drives, 0700); err != nil {
		t.Fatal(err)
	}
	for drive, target := range map[string]string{"z:": "/", "p:": project} {
		if err := os.Symlink(target, filepath.Join(drives, drive)); err != nil {
			t.Fatal(err)
		}
	}
	s, err := openStudio()
	if err != nil {
		t.Fatal(err)
	}
	outsideProject := filepath.Join(root, "outside.rbxl")
	wantFallback := "Z:" + strings.ReplaceAll(outsideProject, "/", `\`)
	if got, err := s.windowsPlacePath(outsideProject); err != nil || got != wantFallback {
		t.Fatalf("root drive conversion = (%q, %v), want %q", got, err, wantFallback)
	}

	receipt := filepath.Join(root, "wine-invocation")
	t.Setenv("STUDIO_CANARY_RECEIPT", receipt)
	makePlaceFixture(t, filepath.Join(root, "runtime", runtimeName, "bin", "wine"), `#!/bin/sh
printf '%s\n' "$WINEPREFIX" "$PWD" "$@" > "$STUDIO_CANARY_RECEIPT"
`, 0700)

	// The fake Wine exits immediately. Scope admission is covered separately
	// by the opt-in systemd host probe.
	s.startWine = func(wine *exec.Cmd, log *os.File) error {
		wine.Stdout, wine.Stderr = log, log
		return wine.Run()
	}
	t.Chdir(root)
	if err := runWithStudio([]string{"open", filepath.Join("project", filepath.Base(place))}, func() (studio, error) {
		return s, nil
	}); err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{prefix, filepath.Dir(exe), exe, `P:\The Third Knock & rain.RBXLX`, ""}, "\n")
	got, err := os.ReadFile(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("managed Wine received %q, want %q", got, want)
	}
}

func TestOpenPlaceRejectsInvalidInput(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ROBLOX_STUDIO_HOME", root)
	t.Setenv("ROBLOX_STUDIO_WINE", filepath.Join(root, "absent-wine"))
	directory := filepath.Join(root, "folder.rbxl")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"https://example.com/place":       "expected a local",
		filepath.Join(root, "place.rbxl"): "read local place",
		directory:                         "place is not a regular file",
	} {
		if err := run([]string{"open", path}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("open %q returned %v, want %q", path, err, want)
		}
	}
}

func makePlaceFixture(t *testing.T, path, data string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}
