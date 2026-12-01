package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestExecutableFindsNewestInstalledBuild(t *testing.T) {
	base := t.TempDir()
	s := studio{root: base, prefix: filepath.Join(base, "prefix")}
	root := filepath.Join(s.prefix, "drive_c", "users", "user", "AppData", "Local", "Roblox", "Versions")
	fixed := time.Unix(100, 0)
	for i, version := range []string{"version-zOld", "version-aCurrent", "version-Unfinished"} {
		dir := filepath.Join(root, version)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if version == "version-Unfinished" {
			continue
		}
		path := filepath.Join(dir, "RobloxStudioBeta.exe")
		if err := os.WriteFile(path, []byte("MZ"), 0600); err != nil {
			t.Fatal(err)
		}
		mtime := fixed.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.executable("RobloxStudioBeta.exe")
	if err != nil || got.build != "version-aCurrent" {
		t.Fatalf("selected = (%v, %v), want current build", got, err)
	}
	if err := os.WriteFile(s.incompleteInstallPath(), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.executable("RobloxStudioBeta.exe"); !errors.Is(err, errIncompleteInstall) {
		t.Fatalf("incomplete install was treated as usable: %v", err)
	}
}

func TestWineUsesManagedPrefixAndRuntime(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ROBLOX_STUDIO_HOME", base)
	t.Setenv("ROBLOX_STUDIO_WINE", "")
	t.Setenv("WINEPREFIX", "/foreign/prefix")
	studio, err := openStudio()
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(base, "App", "RobloxStudioBeta.exe")
	const callback = "roblox-studio-auth:opaque&token=value"
	cmd := studio.wineCommandWithArgs(exe, callback)
	if !slices.Equal(cmd.Args, []string{studio.wine, exe, callback}) {
		t.Fatalf("unexpected command args: %v", cmd.Args)
	}
	if !slices.Contains(cmd.Environ(), "WINEPREFIX="+filepath.Join(base, "prefix")) {
		t.Fatal("Wine must use the managed prefix")
	}
	if cmd.Dir != filepath.Dir(exe) || !strings.HasPrefix(studio.wine, filepath.Join(base, "runtime", "kombucha-"+runtimeVersion)) {
		t.Fatalf("unexpected Wine command: %+v", cmd)
	}
}

func TestAuthRejectsForeignURIsBeforeLaunchingWine(t *testing.T) {
	s := studio{wine: "test-nonexistent-wine"}
	for _, uri := range []string{"", "https://example.com", "roblox-studio-auth:", "roblox-studio-auth:one\ntwo"} {
		err := s.auth(uri)
		if err == nil || !strings.Contains(err.Error(), "expected a Roblox Studio authentication callback URI") {
			t.Fatalf("expected callback validation error, got %v", err)
		}
	}
}

func TestLifecycleLockRejectsOverlappingMutation(t *testing.T) {
	s := studio{root: t.TempDir()}
	if err := s.lock(func() error {
		err := s.lock(func() error {
			t.Fatal("acquired a second lifecycle lock")
			return nil
		})
		if err == nil || !strings.Contains(err.Error(), "lifecycle command is in progress") {
			t.Fatalf("expected lifecycle contention, got %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
