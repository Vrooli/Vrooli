package windowsguest

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestRecorderNativeWitnessArguments(t *testing.T) {
	script, err := filepath.Abs("../../../windows-evidence/Record-WindowsLifecycle.ps1")
	if err != nil {
		t.Fatal(err)
	}
	r := RecorderRequest{Recorder: script, Kind: "install", HostKind: HostKindOwnerLaptop,
		Scenario: "sample-app", Profile: "synthetic-check", ReleaseID: "sample-v1", ReleaseVersion: "1.0.0",
		OutputDir: t.TempDir(), RunID: "trial-1", OwnedWindowOnly: true, WindowIdentityPath: "identities.json",
		GuestSubject: "trial-app", GuestCaseDigest: "sha256:" + strings.Repeat("a", 64),
		Witnesses: []string{`application_executable=C:\Program Files\Sample app\sample.exe`, `saved_work=C:\Trial data\first, second = 3.json`}}
	args, err := RecorderArgs(r)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.Index(args, "-WitnessList")
	if i < 0 || i+1 == len(args) || !slices.Equal(strings.Split(args[i+1], "|"), r.Witnesses) ||
		slices.Contains(args, "-Witness") || slices.Contains(args, "-ExecutionPolicy") {
		t.Fatalf("expected one literal argument and the host policy, got %q", args)
	}
	r.Witnesses = append(r.Witnesses, "saved_work=a|installer=b")
	if _, err := RecorderArgs(r); err == nil {
		t.Fatal("accepted a nested witness")
	}
	// Check binding across a real -File boundary. Never reach desktop probing.
	if runtime.GOOS != "linux" {
		return
	}
	shell, err := exec.LookPath("pwsh")
	if err != nil {
		t.Log("PowerShell Core is unavailable, checked argv only")
		return
	}
	args[slices.Index(args, "-OptIn")] = "-CheckOnly"
	cmd := exec.Command(shell, args...)
	cmd.Env = append(cmd.Environ(), "OS=Linux", "POWERSHELL_TELEMETRY_OPTOUT=1", "POWERSHELL_UPDATECHECK=Off")
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "this recorder runs only on Windows") {
		t.Fatalf("expected platform refusal after argument binding: %v %s", err, output)
	}
}
