package nodebootstrap

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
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

func TestInspectNodeStatusFailsWhenReleaseSourceRootIsMissing(t *testing.T) {
	home := t.TempDir()
	stateDir := t.TempDir()
	now := time.Unix(1_700_000_100, 0)
	missingRoot := filepath.Join(home, ".vrooli", "src", "abc", "Vrooli")
	writeText(t, repocontract.SourceRootPointerPath(home), missingRoot+"\n")
	writeText(t, filepath.Join(stateDir, "node-status.json"), `{"state":"connected","node_id":"node-1","updated_unix":1700000000}`)
	status, err := InspectNodeStatus(stateDir, now, NodeInspectOptions{Home: home, GOOS: "linux"})
	if err != nil {
		t.Fatalf("InspectNodeStatus: %v", err)
	}
	if status.Healthy {
		t.Fatalf("missing source root reported healthy: %+v", status)
	}
	found := false
	for _, check := range status.Checks {
		if check.ID == "source" {
			found = true
			if check.Status != NodeCheckFail || !strings.Contains(check.Detail, "missing") {
				t.Fatalf("source check = %+v", check)
			}
		}
	}
	if !found {
		t.Fatalf("source check missing: %+v", status.Checks)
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

func TestInspectNodeStatusReportsInstalledReleaseReceipt(t *testing.T) {
	home := t.TempDir()
	stateDir := t.TempDir()
	now := time.Unix(1_700_000_100, 0)
	revision := strings.Repeat("a", 40)
	writeText(t, filepath.Join(home, ".vrooli", "release-receipt.json"), `{
  "schema_version": 1,
  "version": "v0.0.0-edge.0123456789ab",
  "channel": "edge",
  "revision": "`+revision+`",
  "dirty": true,
  "installed_at": "2026-12-17T00:00:00Z",
  "install_dir": "`+filepath.Join(home, ".vrooli", "bin")+`",
  "binary_path": "`+filepath.Join(home, ".vrooli", "bin", "vrooli")+`",
  "source_root": "`+filepath.Join(home, ".vrooli", "src", "digest", "Vrooli")+`",
  "source_digest": "digest",
  "setup_profile": "minimal"
}
`)
	writeText(t, filepath.Join(stateDir, "node-status.json"), `{"state":"connected","node_id":"node-1","updated_unix":1700000000}`)
	status, err := InspectNodeStatus(stateDir, now, NodeInspectOptions{Home: home, GOOS: "linux"})
	if err != nil {
		t.Fatalf("InspectNodeStatus: %v", err)
	}
	if status.Release == nil || status.Release.Version != "v0.0.0-edge.0123456789ab" || status.Release.Channel != "edge" || !status.Release.Dirty || status.Release.SetupProfile != "minimal" {
		t.Fatalf("release = %+v", status.Release)
	}
	found := false
	for _, check := range status.Checks {
		if check.ID == "release" {
			found = true
			if check.Status != NodeCheckOK || !strings.Contains(check.Detail, "v0.0.0-edge.0123456789ab") || !strings.Contains(check.Detail, "revision aaaaaaaaaaaa+dirty") {
				t.Fatalf("release check = %+v", check)
			}
		}
	}
	if !found {
		t.Fatalf("release check missing: %+v", status.Checks)
	}
}

func TestInspectNodeStatusFlagsCorruptReleaseReceipt(t *testing.T) {
	home := t.TempDir()
	stateDir := t.TempDir()
	writeText(t, filepath.Join(home, ".vrooli", "release-receipt.json"), "{not-json")
	writeText(t, filepath.Join(stateDir, "node-status.json"), `{"state":"connected","node_id":"node-1","updated_unix":1700000000}`)
	status, err := InspectNodeStatus(stateDir, time.Unix(1_700_000_100, 0), NodeInspectOptions{Home: home, GOOS: "linux"})
	if err != nil {
		t.Fatalf("InspectNodeStatus: %v", err)
	}
	if status.Healthy {
		t.Fatalf("corrupt release receipt reported healthy: %+v", status)
	}
	for _, check := range status.Checks {
		if check.ID == "release" {
			if check.Status != NodeCheckFail || !strings.Contains(check.Detail, "release receipt unreadable") {
				t.Fatalf("release check = %+v", check)
			}
			return
		}
	}
	t.Fatalf("release check missing: %+v", status.Checks)
}
