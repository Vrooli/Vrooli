package windowsguest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecorderArgsOwnedWindowFlags(t *testing.T) {
	base := RecorderRequest{
		Recorder: `C:\Kit\Record-WindowsLifecycle.ps1`, Kind: "install", HostKind: HostKindDisposableLab,
		Scenario: "hello-desktop", Profile: "owned-window-test",
		ReleaseID: "hello-desktop-1.0.0", ReleaseVersion: "1.0.0",
		OutputDir: `C:\Qual\run-1\data\state\evidence`, RunID: "win-run-1",
	}
	args, err := RecorderArgs(base)
	if err != nil {
		t.Fatalf("RecorderArgs(base) error = %v", err)
	}
	if strings.Contains(strings.Join(args, " "), "OwnedWindowOnly") || strings.Contains(strings.Join(args, " "), "WindowIdentityPath") {
		t.Fatalf("default args unexpectedly set owned-window mode: %v", args)
	}
	owned := base
	owned.HostKind = HostKindOwnerLaptop
	owned.OwnedWindowOnly = true
	owned.WindowIdentityPath = `C:\Transfer\owned-window-targets.json`
	args, err = RecorderArgs(owned)
	if err != nil {
		t.Fatalf("RecorderArgs(owned) error = %v", err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-OwnedWindowOnly -WindowIdentityPath C:\\Transfer\\owned-window-targets.json") {
		t.Fatalf("owned-window switches missing or misordered: %v", args)
	}
	partial := owned
	partial.WindowIdentityPath = ""
	if _, err := RecorderArgs(partial); err == nil {
		t.Fatal("owned-window mode without identity file must be refused")
	}
	ownedWithoutFlag := owned
	ownedWithoutFlag.OwnedWindowOnly = false
	if _, err := RecorderArgs(ownedWithoutFlag); err == nil {
		t.Fatal("owner_laptop without owned-window mode must be refused")
	}
}

func TestRunRefusesPartialOwnedWindowRuntime(t *testing.T) {
	casePath, stateDir, host := fixture(t, standardActions()[:1])
	now := func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }
	if _, err := Run(casePath, Runtime{
		Host: host, Prompter: &fakePrompter{}, StateDir: stateDir, Now: now,
		OwnedWindowOnly: true,
	}, false); err == nil || !strings.Contains(err.Error(), "both") {
		t.Fatalf("partial owned-window runtime error = %v", err)
	}
	if _, err := Run(casePath, Runtime{
		Host: host, Prompter: &fakePrompter{}, StateDir: stateDir, Now: now,
		WindowIdentityPath: `C:\Transfer\owned-window-targets.json`,
	}, false); err == nil || !strings.Contains(err.Error(), "both") {
		t.Fatalf("identity-only runtime error = %v", err)
	}
}

func TestWriteOwnedWindowTargetsMatchesReviewedCaseIdentities(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "owned-window-targets.json")
	identity := FileIdentity{Path: `C:\Transfer\Hello.exe`, SHA256: sha([]byte("hello-exe")), Bytes: 9}
	value := ApprovedCase{
		HostKind: HostKindOwnerLaptop,
		ExistingMachine: &ExistingMachine{
			OwnedWindowTargets: []FileIdentity{identity},
		},
	}
	if err := writeOwnedWindowTargets(path, value); err != nil {
		t.Fatalf("writeOwnedWindowTargets() error = %v", err)
	}
	var decoded struct {
		SchemaVersion string         `json:"schema_version"`
		Targets       []windowTarget `json:"targets"`
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.SchemaVersion != WindowTargetsSchema || len(decoded.Targets) != 1 ||
		decoded.Targets[0].Path != identity.Path || decoded.Targets[0].SHA256 != identity.SHA256 {
		t.Fatalf("decoded targets = %#v", decoded)
	}
	if err := writeOwnedWindowTargets(path, value); err != nil {
		t.Fatalf("idempotent writeOwnedWindowTargets() error = %v", err)
	}
	changed := value
	changed.ExistingMachine = &ExistingMachine{OwnedWindowTargets: []FileIdentity{{
		Path: `C:\Transfer\Other.exe`, SHA256: sha([]byte("other-exe")), Bytes: 9,
	}}}
	if err := writeOwnedWindowTargets(path, changed); err == nil {
		t.Fatal("existing identity file for different targets was accepted")
	}
}
