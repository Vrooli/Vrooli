package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestScopedWineCommandPreservesDesktopLaunch(t *testing.T) {
	wine := exec.Command("/fixture/runtime/wine", "/fixture/RobloxStudioBeta.exe", `Z:\places\Two Words.rbxlx`)
	wine.Dir = "/fixture"
	wine.Env = []string{"DISPLAY=:1", "XAUTHORITY=/fixture/X authority", "WINEPREFIX=/fixture/prefix"}
	log, err := os.CreateTemp(t.TempDir(), "studio")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	unit := studioScopeUnit("/fixture/prefix")
	cmd := scopedWineCommand(wine, unit, log)
	wantArgs := []string{"--user", "--scope", "--quiet", "--unit=" + unit, "--slice=vrooli-services.slice",
		"-p", "Before=vrooli-agents.slice", "-p", "MemoryHigh=8G", "-p", "MemoryMax=10G", "-p", "MemorySwapMax=2G",
		"--", "/fixture/runtime/wine", "/fixture/RobloxStudioBeta.exe", `Z:\places\Two Words.rbxlx`}
	if !reflect.DeepEqual(cmd.Args[1:], wantArgs) {
		t.Fatalf("launch args = %q, want %q", cmd.Args[1:], wantArgs)
	}
	if cmd.Dir != wine.Dir || !reflect.DeepEqual(cmd.Env, wine.Env) || cmd.Stdout != log || cmd.Stderr != log || !cmd.SysProcAttr.Setsid {
		t.Fatal("launch must preserve desktop environment, working directory, log files and session detachment")
	}
	admitted := "0::/user.slice/user@1000.service/vrooli.slice/vrooli-services.slice/" + unit + "\n"
	agent := "0::/user.slice/user@1000.service/vrooli.slice/vrooli-agents.slice/" + unit + "\n"
	if !inStudioScope(admitted, unit) || inStudioScope(agent, unit) || inStudioScope(admitted, studioScopeUnit("/other/prefix")) {
		t.Fatal("launch must verify the exact resource scope")
	}
}

func TestScopedWineCurrentHostProbe(t *testing.T) {
	if os.Getenv("ROBLOX_STUDIO_SCOPE_PROBE") != "1" {
		t.Skip("set ROBLOX_STUDIO_SCOPE_PROBE=1 to use the user systemd manager")
	}
	root := t.TempDir()
	prefix := filepath.Join(root, "prefix")
	if err := os.Mkdir(prefix, 0700); err != nil {
		t.Fatal(err)
	}
	prefix, err := filepath.EvalSymlinks(prefix)
	if err != nil {
		t.Fatal(err)
	}
	unit := studioScopeUnit(prefix)
	t.Cleanup(func() { _ = exec.Command("systemctl", "--user", "stop", unit).Run() })
	log, err := os.Create(filepath.Join(root, "studio.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	wine := exec.Command("/bin/sh", "-c", `printf '%s\n' "$DISPLAY" "$1"; cat /proc/self/cgroup; sleep 5`, "probe", `Z:\places\Two Words.rbxlx`)
	wine.Env = append(os.Environ(), "DISPLAY=:700")
	if err := (studio{prefix: prefix}).startScopedWine(wine, log); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		output, err := os.ReadFile(log.Name())
		if err != nil {
			t.Fatal(err)
		}
		want := ":700\nZ:\\places\\Two Words.rbxlx\n"
		if len(output) > len(want) && string(output[:len(want)]) == want && inStudioScope(string(output[len(want):]), unit) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("scoped process did not log the expected display, file argument and child cgroup")
}
