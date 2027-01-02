package releaseinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/cliinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func installedRuntimeFixture(t *testing.T, versions ...string) (*runtimeFixture, string, Options) {
	t.Helper()
	f := newRuntimeFixture(t)
	home := t.TempDir()
	o := f.optionsFor(t, home, versions[0])
	review := f.prepare(t, o)
	if _, err := installRuntime(t.Context(), o, f.anchor); err != nil {
		t.Fatal(err)
	}
	_ = review
	for _, version := range versions[1:] {
		next := f.optionsFor(t, home, version)
		f.prepare(t, next)
		if _, err := installRuntime(t.Context(), next, f.anchor); err != nil {
			t.Fatal(err)
		}
		o = next
	}
	return f, home, o
}

func TestManagedRuntimeRemovalRemovesOnlyVerifiedRuntimeAndKeepsData(t *testing.T) {
	f, home, o := installedRuntimeFixture(t, "v1.2.3")
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	work := filepath.Join(home, ".vrooli", "apps", "made.txt")
	if err := os.MkdirAll(filepath.Dir(work), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work, []byte("customer work"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := reviewRuntimeRemoval(t.Context(), home, target, f.anchor)
	if err != nil {
		t.Fatalf("reviewRuntimeRemoval: %v", err)
	}
	if plan.ReviewSHA256 == "" || len(plan.Paths) != 2 || len(plan.Goes) != len(plan.Paths) || len(plan.Retained) == 0 || plan.RemovedBytes == 0 {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := confirmRuntimeRemoval(t.Context(), home, strings.Repeat("0", 64), target, f.anchor, os.RemoveAll); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("wrong review error = %v", err)
	}
	result, err := confirmRuntimeRemoval(t.Context(), home, plan.ReviewSHA256, target, f.anchor, os.RemoveAll)
	if err != nil {
		t.Fatalf("confirmRuntimeRemoval: %v", err)
	}
	if !result.Complete || len(result.Remaining) != 0 || len(result.Removed) != len(plan.Paths) {
		t.Fatalf("result = %+v", result)
	}
	for _, path := range plan.Paths {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("planned path still exists %s: %v", path, err)
		}
	}
	if data, err := os.ReadFile(work); err != nil || string(data) != "customer work" {
		t.Fatalf("app data = %q, %v", data, err)
	}
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range record.Entries {
		if strings.HasPrefix(entry.Path, plan.InstallDir) || entry.Path == plan.ReceiptPath {
			t.Fatalf("stale runtime install record entry remains: %+v", entry)
		}
	}
	if _, statErr := os.Lstat(runtimeRemovalMarkerPath(home)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("removal marker remains: %v", statErr)
	}
	if _, err := ReviewRuntimeRemoval(t.Context(), home); err == nil {
		t.Fatal("removed runtime still reviewed")
	}
	_ = o
}

func TestManagedRuntimeRemovalRefusesExternalLegacyDamagedInUseAndRunsRetry(t *testing.T) {
	f, home, _ := installedRuntimeFixture(t, "v1.2.3")
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	// In-use recorded service is refused before any removal.
	servicePath := filepath.Join(home, ".vrooli", "svc.example")
	if err := cliinstall.RecordInstallEntries(home, cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryService, Path: servicePath, Prefix: filepath.Dir(servicePath), ServiceManager: "systemd", ServiceName: "vrooli-agent"}); err != nil {
		t.Fatal(err)
	}
	if _, err := reviewRuntimeRemoval(t.Context(), home, target, f.anchor); err == nil || !strings.Contains(err.Error(), "still in use") {
		t.Fatalf("in-use error = %v", err)
	}
	// Remove recorded service; foreign file in generation makes it damaged and refused.
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		t.Fatal(err)
	}
	filtered := make([]cliinstall.InstallEntry, 0, len(record.Entries))
	for _, entry := range record.Entries {
		if entry.Kind != cliinstall.EntryService {
			filtered = append(filtered, entry)
		}
	}
	record.Entries = filtered
	if err := cliinstall.WriteInstallRecord(home, record); err != nil {
		t.Fatal(err)
	}
	receipt, found, err := ReadReceipt(home)
	if err != nil || !found || receipt.Runtime == nil {
		t.Fatalf("receipt = %+v, found %v, err %v", receipt, found, err)
	}
	generation := receipt.InstallDir
	extra := filepath.Join(generation, "foreign.txt")
	if err := os.WriteFile(extra, []byte("not ours"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reviewRuntimeRemoval(t.Context(), home, target, f.anchor); err == nil || !strings.Contains(err.Error(), "missing or changed") {
		t.Fatalf("damaged error = %v", err)
	}
	if _, err := os.Lstat(extra); err != nil {
		t.Fatalf("damaged review removed foreign file: %v", err)
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	// External different installation is refused.
	externalHome := t.TempDir()
	pointer := filepath.Join(externalHome, ".vrooli", "source-root")
	if err := os.MkdirAll(filepath.Dir(pointer), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pointer, []byte("/somewhere/checkout\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reviewRuntimeRemoval(t.Context(), externalHome, target, f.anchor); err == nil || !strings.Contains(err.Error(), "separate") {
		t.Fatalf("external error = %v", err)
	}
	// Partial removal leaves a retryable marker; the same review retries.
	plan, err := reviewRuntimeRemoval(t.Context(), home, target, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	failed := false
	remove := func(path string) error {
		if !failed && path == plan.InstallDir {
			failed = true
			return errors.New("file open")
		}
		return os.RemoveAll(path)
	}
	partial, err := confirmRuntimeRemoval(t.Context(), home, plan.ReviewSHA256, target, f.anchor, remove)
	if err != nil || partial.Complete || len(partial.Remaining) == 0 || !strings.Contains(partial.Message, "partway") {
		t.Fatalf("partial = %+v, %v", partial, err)
	}
	if _, statErr := os.Lstat(plan.ReceiptPath); statErr != nil {
		t.Fatalf("receipt removed during partial stop: %v", statErr)
	}
	retried, err := confirmRuntimeRemoval(t.Context(), home, plan.ReviewSHA256, target, f.anchor, os.RemoveAll)
	if err != nil || !retried.Complete || len(retried.Remaining) != 0 {
		t.Fatalf("retried = %+v, %v", retried, err)
	}
	// Legacy non-runtime receipt is external and refused.
	legacyHome := t.TempDir()
	legacy := filepath.Join(legacyHome, ".vrooli", "release-receipt.json")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte(`{"schema_version":1,"version":"v1.0.0","channel":"release","revision":"`+strings.Repeat("a", 40)+`","installed_at":"2026-01-01T00:00:00Z","install_dir":"/tmp/x","binary_path":"/tmp/x/vrooli"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reviewRuntimeRemoval(t.Context(), legacyHome, target, f.anchor); err == nil || !strings.Contains(err.Error(), "no managed runtime") {
		t.Fatalf("legacy error = %v", err)
	}
}

func TestManagedRuntimeRemovalIncludesRetainedPredecessor(t *testing.T) {
	f, home, _ := installedRuntimeFixture(t, "v1.0.0", "v1.1.0")
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	plan, err := reviewRuntimeRemoval(t.Context(), home, target, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	if plan.PreviousDir == "" || len(plan.Paths) != 3 {
		t.Fatalf("plan = %+v", plan)
	}
	result, err := confirmRuntimeRemoval(t.Context(), home, plan.ReviewSHA256, target, f.anchor, os.RemoveAll)
	if err != nil || !result.Complete {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if _, err := os.Lstat(plan.PreviousDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retained generation still present: %v", err)
	}
	_ = context.Background()
}
