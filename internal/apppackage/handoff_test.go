package apppackage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	component "github.com/vrooli/vrooli/packages/desktop-component"
)

func handoffFile(t *testing.T, path string, value any) string {
	t.Helper()
	sum, err := saveCheckDocument(path, value)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

// The worker is simulated in this contract test. No application is started
// and no receipt here is used to sign a release.
func TestHandoffBindsAllStagesBeforeResumingPackaging(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	w := workerIdentity{SchemaVersion: 1, OS: "windows", Arch: "amd64", WorkerSHA256: opaqueDigest("approved host"), CheckerSHA256: opaqueDigest("approved checker"), HostBuild: 26100, SandboxSHA256: opaqueDigest("signed sandbox")}
	workerFile := filepath.Join(base, "worker.json")
	identity := handoffFile(t, workerFile, w)
	var stages []string
	for _, name := range []string{"one-app", "two-app"} {
		d := filepath.Join(base, name)
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
		e := component.Entry{SchemaVersion: 1, Kind: component.KindApp, ID: name, Owner: name, Version: "1.0.0", OS: w.OS, Arch: w.Arch, StateClass: component.StateOwnStorage, License: "private", Publisher: "Fixture", ReleasedAt: "2025-01-01T00:00:00Z", Size: int64(len(name)), SHA256: opaqueDigest(name), TreeSHA256: opaqueDigest(name + "tree"), Entries: 2, ExpandedBytes: 100, Desktop: &component.DesktopLaunch{SchemaVersion: 1, UI: "ui", Health: "/health", Binary: "api/worker.exe"}, Manifest: []byte(fmt.Sprintf(`{"service":{"name":"%s"},"components":{"api":{}}}`, name))}
		handoffFile(t, filepath.Join(d, EntryFile), e)
		if err := os.WriteFile(filepath.Join(d, ArchiveFile), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "private"), []byte("not for worker"), 0600); err != nil {
			t.Fatal(err)
		}
		stages = append(stages, d)
	}
	packet := filepath.Join(base, "out")
	if _, err := PrepareDesktopHandoff(ctx, stages, workerFile, opaqueDigest("other"), packet); err == nil {
		t.Fatal("unreviewed worker identity")
	}
	digest, err := PrepareDesktopHandoff(ctx, stages, workerFile, identity, packet)
	if err != nil {
		t.Fatal(err)
	}
	r, err := openRequest(ctx, packet, digest)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.entries) != 2 {
		t.Fatal("incomplete handoff")
	}
	expected := workerResult{SchemaVersion: 1, Worker: w, RequestSHA256: digest}
	for i, e := range r.entries {
		if err := component.RequireStarted(stages[i], e); err == nil {
			t.Fatal("old proof remained valid during recheck")
		}
		expected.Checks = append(expected.Checks, component.StartCheck{SchemaVersion: 2, SHA256: e.SHA256, Started: true, CheckedAt: r.Issued, OS: w.OS, Arch: w.Arch, TreeSHA256: e.TreeSHA256, Isolation: component.DesktopIsolation(w.OS), Windows: component.WindowsIsolation{HostBuild: w.HostBuild, CheckerSHA256: w.CheckerSHA256, SandboxSHA256: w.SandboxSHA256, ConfigurationSHA256: opaqueDigest("settings"), SessionSHA256: opaqueDigest(e.ID)}})
	}

	accept := func(path, hash string) error { return AcceptDesktopHandoff(ctx, packet, digest, path, hash, stages) }
	for name, change := range map[string]func(*workerResult){
		"other-review":  func(result *workerResult) { result.RequestSHA256 = opaqueDigest("old") },
		"other-worker":  func(result *workerResult) { result.Worker.WorkerSHA256 = opaqueDigest("other") },
		"other-os":      func(result *workerResult) { result.Checks[1].OS = "linux" },
		"other-build":   func(result *workerResult) { result.Checks[1].Windows.HostBuild++ },
		"other-tool":    func(result *workerResult) { result.Checks[1].Windows.CheckerSHA256 = opaqueDigest("other") },
		"other-sandbox": func(result *workerResult) { result.Checks[1].Windows.SandboxSHA256 = opaqueDigest("other") },
		"old-check":     func(result *workerResult) { result.Checks[1].CheckedAt = r.Issued.Add(-time.Hour) },
		"missing-app":   func(result *workerResult) { result.Checks = result.Checks[:1] },
		"changed-tree":  func(result *workerResult) { result.Checks[1].TreeSHA256 = opaqueDigest("other") },
		"emulated":      func(result *workerResult) { result.Checks[1].Isolation = "wine" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := expected
			bad.Checks = append([]component.StartCheck(nil), bad.Checks...)
			change(&bad)
			path := filepath.Join(base, name+".json")
			if err := accept(path, handoffFile(t, path, bad)); err == nil {
				t.Fatal("accepted mismatched evidence")
			}
			if err := component.RequireStarted(stages[0], r.entries[0]); err == nil {
				t.Fatal("a subset was accepted")
			}
		})
	}
	response := filepath.Join(base, "returned.json")
	reviewed := handoffFile(t, response, expected)
	if err := accept(response, strings.Repeat("0", 64)); err == nil {
		t.Fatal("accepted an unchecked document")
	}
	archive := filepath.Join(stages[1], ArchiveFile)
	if err := os.WriteFile(archive, []byte("other-x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := accept(response, reviewed); err == nil {
		t.Fatal("accepted a changed original package")
	}
	if err := os.WriteFile(archive, []byte(r.entries[1].ID), 0600); err != nil {
		t.Fatal(err)
	}
	// Simulate interruption between the two atomic file publications.
	if err := (StartRequest{Stage: stages[0]}).record(expected.Checks[0]); err != nil {
		t.Fatal(err)
	}
	if err := accept(response, reviewed); err != nil {
		t.Fatal(err)
	}
	for i, e := range r.entries {
		bound, err := e.WithStartProof(stages[i])
		if err != nil || !bound.HasDesktopProof() {
			t.Fatalf("catalog cannot consume the accepted startup check: %v", err)
		}
	}
	if _, err := PrepareDesktopHandoff(ctx, stages, workerFile, identity, filepath.Join(base, "new")); err != nil {
		t.Fatal(err)
	}
	if err := accept(response, reviewed); err == nil {
		t.Fatal("replayed a superseded review")
	}
}
