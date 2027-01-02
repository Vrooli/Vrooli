package mcpcatalog

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUpdateReceiptIsPrivateAndBoundToDefinition(t *testing.T) {
	root := t.TempDir()
	catalogPath := filepath.Join(root, "servers.json")
	server := Server{
		ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "fixture",
		Enabled: true, Version: "1.2.3", Package: "fixture-mcp",
		PackageURL: "https://pypi.org/pypi/fixture-mcp/json", UpdateSource: "pypi",
	}
	now := time.Date(2026, 12, 11, 15, 30, 0, 0, time.UTC)
	result := UpdateResult{ID: server.ID, Pinned: server.Version, Latest: server.Version, State: "current", Message: "pinned version matches package metadata"}
	updatesDir := filepath.Join(root, "updates")
	if err := os.Mkdir(updatesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SaveUpdateReceipt(catalogPath, server, result, now); err != nil {
		t.Fatal(err)
	}
	path, err := updateReceiptPath(catalogPath, server.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("update receipt directory is not private: %o", info.Mode().Perm())
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("update receipt is not private: %o", info.Mode().Perm())
	}
	status, err := LoadUpdateStatus(catalogPath, server, now)
	if err != nil || status.State != "current" || status.Pinned != "1.2.3" || status.Latest != "1.2.3" {
		t.Fatalf("fresh receipt did not load: status=%+v err=%v", status, err)
	}

	changed := server
	changed.Version = "1.2.4"
	status, err = LoadUpdateStatus(catalogPath, changed, now)
	if err != nil || status.State != "stale_config" {
		t.Fatalf("changed definition should invalidate receipt: status=%+v err=%v", status, err)
	}
	status, err = LoadUpdateStatus(catalogPath, server, now.Add(UpdateFreshness+time.Second))
	if err != nil || status.State != "stale" {
		t.Fatalf("old receipt should be stale: status=%+v err=%v", status, err)
	}
}

func TestUnknownUpdateResultIsDurable(t *testing.T) {
	catalogPath := filepath.Join(t.TempDir(), "servers.json")
	server := Server{ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "fixture", Enabled: true, Version: "1.0.0", Package: "fixture", PackageURL: "https://pypi.org/pypi/fixture/json", UpdateSource: "pypi"}
	now := time.Now().UTC()
	result := UpdateResult{ID: server.ID, Pinned: server.Version, State: "unknown", Message: "package metadata service unavailable"}
	if err := SaveUpdateReceipt(catalogPath, server, result, now); err != nil {
		t.Fatal(err)
	}
	status, err := LoadUpdateStatus(catalogPath, server, now)
	if err != nil || status.State != "unknown" || status.Message != result.Message {
		t.Fatalf("unknown result was not retained: status=%+v err=%v", status, err)
	}
}
