package nodebootstrap

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadNodeStatusCombinesAgentRecordAndPairingFiles(t *testing.T) {
	stateDir := t.TempDir()
	now := time.Unix(1_700_000_100, 0)
	statusPath := filepath.Join(stateDir, "node-status.json")
	writeText(t, statusPath, `{"state":"connected","node_id":"node-1","control_plane_url":"http://cp:18767","updated_unix":1700000000,"updated_at":"2023-11-14T22:13:20Z","detail":"dial-out stream open"}`)
	writeText(t, filepath.Join(stateDir, "control_plane.pub"), "pin")
	status, err := ReadNodeStatus(stateDir, now)
	if err != nil {
		t.Fatalf("ReadNodeStatus: %v", err)
	}
	if status.State != "connected" || !status.Fresh || !status.PairingComplete || !status.PinPresent || status.NodeID != "node-1" {
		t.Fatalf("status = %+v", status)
	}

	// 121 seconds after the update the connected record is stale; the 120-second
	// freshness window keeps slow heartbeats honest.
	stale, err := ReadNodeStatus(stateDir, time.Unix(1_700_000_000+121, 0))
	if err != nil {
		t.Fatal(err)
	}
	if stale.Fresh {
		t.Fatalf("stale status reported fresh: %+v", stale)
	}

	// Missing status file reports unknown state but still exposes pairing.
	missingDir := t.TempDir()
	writeText(t, filepath.Join(missingDir, "node_id"), "node-2\n")
	writeText(t, filepath.Join(missingDir, "control_plane.pub"), "pin")
	missing, err := ReadNodeStatus(missingDir, now)
	if err != nil {
		t.Fatalf("missing status error: %v", err)
	}
	if missing.State != "" || missing.NodeID != "node-2" || !missing.PairingComplete || missing.Fresh {
		t.Fatalf("missing status = %+v", missing)
	}
}

func TestReadNodeStatusRejectsCorruptRecord(t *testing.T) {
	stateDir := t.TempDir()
	writeText(t, filepath.Join(stateDir, "node-status.json"), "{not-json")
	if _, err := ReadNodeStatus(stateDir, time.Now()); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("corrupt status error = %v", err)
	}
	if _, err := ReadNodeStatus("", time.Now()); err == nil {
		t.Fatalf("empty state dir accepted")
	}
}

func TestDefaultStateDirMatchesAgentCanonicalLocations(t *testing.T) {
	lookup := func(string) string { return "" }
	if got := DefaultStateDir("linux", "/home/u", lookup); got != filepath.Join("/home/u", ".local", "state", "vrooli-bridge-agent") {
		t.Fatalf("linux default = %q", got)
	}
	win := DefaultStateDir("windows", `C:\Users\u`, lookup)
	if !strings.HasSuffix(filepath.ToSlash(win), "AppData/Local/Vrooli/Bridge/agent") {
		t.Fatalf("windows default = %q", win)
	}
}
