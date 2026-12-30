package hostreqkit

import (
	"path/filepath"
	"testing"
)

func TestToolLauncherRenderMatchesRuntimeBytes(t *testing.T) {
	optDir := "/home/drill/.vrooli/opt/go"
	entry := filepath.Join(optDir, "go", "bin", "go")
	launcher, err := NewToolLauncher("linux", "go", optDir, entry, map[string]string{"GOROOT": "go"})
	if err != nil {
		t.Fatal(err)
	}
	want := "#!/bin/sh\n" +
		"DIR='/home/drill/.vrooli/opt/go/go/bin'\n" +
		"export LD_LIBRARY_PATH=\"$DIR:$LD_LIBRARY_PATH\"\n" +
		"export GOROOT='/home/drill/.vrooli/opt/go/go'\n" +
		"exec '/home/drill/.vrooli/opt/go/go/bin/go' \"$@\"\n"
	if got := string(launcher.Render()); got != want {
		t.Fatalf("launcher bytes = %q, want %q", got, want)
	}
	if got := launcher.Path("/home/drill/.vrooli/bin"); got != "/home/drill/.vrooli/bin/go" {
		t.Fatalf("launcher path = %q", got)
	}

	winEntry := filepath.Join(optDir, "go", "bin", "go.exe")
	win, err := NewToolLauncher("windows", "go", optDir, winEntry, map[string]string{"GOROOT": "go"})
	if err != nil {
		t.Fatal(err)
	}
	wantWin := "@echo off\r\n" +
		"set \"PATH=" + filepath.Dir(winEntry) + ";%PATH%\"\r\n" +
		"set \"GOROOT=" + filepath.Join(optDir, "go") + "\"\r\n" +
		"\"" + winEntry + "\" %*\r\n"
	if got := string(win.Render()); got != wantWin {
		t.Fatalf("windows launcher bytes = %q, want %q", got, wantWin)
	}
	if got := win.FileName(); got != "go.bat" {
		t.Fatalf("windows launcher name = %q", got)
	}
}

func TestToolLauncherDerivesExpectedPayloadAndRefusesUnsafeInputs(t *testing.T) {
	target := ToolSourceTarget{
		Layout: "dir", BinPath: "node-v24/bin/node",
		RuntimeEnv: map[string]string{"NODE_HOME": "node-v24"},
	}
	launcher, err := ToolLauncherForTarget("darwin", "node", "/home/drill/.vrooli/opt/node", target)
	if err != nil {
		t.Fatal(err)
	}
	wantEntry := filepath.Join("/home/drill/.vrooli/opt/node", "node-v24/bin/node")
	if launcher.OptBinPath != wantEntry {
		t.Fatalf("payload path = %q, want %q", launcher.OptBinPath, wantEntry)
	}
	if wantEnv := filepath.Join("/home/drill/.vrooli/opt/node", "node-v24"); launcher.RuntimeEnv["NODE_HOME"] != wantEnv {
		t.Fatalf("runtime env = %+v, want %q", launcher.RuntimeEnv, wantEnv)
	}
	if got := launcher.Path("/home/drill/.vrooli/bin"); filepath.Base(got) != "node" {
		t.Fatalf("non-windows launcher name = %q", got)
	}

	for name, call := range map[string]func() error{
		"unknown platform": func() error {
			_, err := NewToolLauncher("plan9", "go", "/opt", "/opt/go", nil)
			return err
		},
		"bad command": func() error {
			_, err := NewToolLauncher("linux", "../go", "/opt", "/opt/go", nil)
			return err
		},
		"bad env name": func() error {
			_, err := NewToolLauncher("linux", "go", "/opt", "/opt/go", map[string]string{"1BAD": "x"})
			return err
		},
		"env escape": func() error {
			_, err := NewToolLauncher("linux", "go", "/opt", "/opt/go", map[string]string{"GOROOT": "../outside"})
			return err
		},
		"payload escape": func() error {
			_, err := ToolLauncherForTarget("linux", "go", "/opt", ToolSourceTarget{Layout: "dir", BinPath: "../go"})
			return err
		},
		"not dir layout": func() error {
			_, err := ToolLauncherForTarget("linux", "go", "/opt", ToolSourceTarget{Layout: "file", BinPath: "go"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(); err == nil {
				t.Fatal("unsafe launcher input admitted")
			}
		})
	}
}
