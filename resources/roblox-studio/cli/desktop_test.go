package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestStudioPIDsRequireWineAndExactPrefix(t *testing.T) {
	proc := t.TempDir()
	prefix := filepath.Join(t.TempDir(), "studio prefix")
	exe := filepath.Join("drive_c", "users", "operator", "AppData", "Local", "Roblox", "Versions", "version-1", "RobloxStudioBeta.exe")
	fixtures := []struct {
		pid    string
		loader string
		mapped string
	}{
		{"100", "/runtime/wine-preloader", filepath.Join(prefix, exe)},
		{"101", "/runtime/wine-preloader", filepath.Join(prefix+"-other", exe)},
		{"102", "/usr/bin/editor", filepath.Join(prefix, exe)},
		{"103", "/runtime/wine64", filepath.Join(prefix, "outside", exe)},
		{"104", "/runtime/wine64-preloader", filepath.Join(prefix, exe) + " (deleted)"},
	}
	for _, fixture := range fixtures {
		dir := filepath.Join(proc, fixture.pid)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(fixture.loader, filepath.Join(dir, "exe")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "maps"), []byte("7ff722 7ff733 r--p 000015 01:02 34380 "+fixture.mapped+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := studioPIDsIn(proc, prefix), []string{"100", "104"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("owned processes = %v, want %v", got, want)
	}
}

func TestAssessWindows(t *testing.T) {
	for _, test := range []struct {
		name   string
		input  []window
		title  string
		failed bool
	}{
		{name: "DRI helper", input: []window{{id: "1", title: "wine D3D device window"}}},
		{name: "Studio open", input: []window{{id: "2", title: "Project – Roblox Studio"}}, title: "Project – Roblox Studio"},
		{name: "Launch failure takes priority", input: []window{{id: "1", title: "Launch Failed"}, {id: "2", title: "Roblox Studio"}}, title: "Launch Failed", failed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			title, failed := assessWindows(test.input)
			if title != test.title || failed != test.failed {
				t.Fatalf("got (%q, %t), want (%q, %t)", title, failed, test.title, test.failed)
			}
		})
	}
}

func TestRequireHealthyStatus(t *testing.T) {
	if err := requireHealthyStatus(status{Healthy: true}); err != nil {
		t.Fatalf("healthy Studio status returned %v", err)
	}
	if err := requireHealthyStatus(status{Message: "Roblox Studio is installed and closed"}); err == nil || err.Error() != "Roblox Studio is installed and closed" {
		t.Fatalf("closed Studio status returned %v, want the status diagnostic", err)
	}
	if err := requireHealthyStatus(status{}); err == nil || err.Error() != "Roblox Studio is not healthy on the current desktop" {
		t.Fatalf("empty status returned %v, want fallback diagnostic", err)
	}
}

func TestRequestWindowClose(t *testing.T) {
	for _, test := range []struct {
		name   string
		binary string
		check  string
	}{
		{"wmctrl", "wmctrl", `[ "$#" = 2 ] && [ "$1" = -ic ] && [ "$2" = 12345 ]`},
		{"X11 fallback", "python3", `[ "$#" = 3 ] && [ "$1" = -c ] && [ "$3" = 12345 ] &&
case "$2" in *'_NET_CLOSE_WINDOW'*) exit 0 ;; *) exit 1 ;; esac`},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			binary := filepath.Join(dir, test.binary)
			makePlaceFixture(t, binary, "#!/bin/sh\n"+test.check+"\n", 0700)
			if err := requestWindowClose("12345"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRequestWindowCloseReportsX11Failure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	makePlaceFixture(t, filepath.Join(dir, "python3"), "#!/bin/sh\nprintf 'cannot open display' >&2\nexit 1\n", 0700)
	if err := requestWindowClose("12345"); err == nil || !strings.Contains(err.Error(), "cannot open display") {
		t.Fatalf("requestWindowClose returned %v, want the helper diagnostic", err)
	}
}
