package releaseinstall

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func recoveryHex(value byte) string {
	return strings.Repeat(string([]byte{value}), 64)
}

func recoveryHomePaths(t *testing.T, home string) (install, source, from, to string) {
	t.Helper()
	return filepath.Join(home, "bin"), filepath.Join(home, "source"), filepath.Join(home, "from"), filepath.Join(home, "to")
}

func writeRecoveryGeneration(t *testing.T, home, manifest, profile string, target publicbundle.Target) {
	t.Helper()
	dir := fullSetupGenerationDir(home, manifest)
	if err := config.EnsurePrivateDirectory(dir, config.PrivatePathPolicy{}); err != nil {
		t.Fatal(err)
	}
	if err := config.EnsurePrivateDirectory(filepath.Join(dir, fullSetupGenerationFilesName), config.PrivatePathPolicy{}); err != nil {
		t.Fatal(err)
	}
	record := fullSetupGenerationRecord{
		SchemaVersion: fullSetupGenerationSchemaVersion, ManifestSHA256: manifest,
		Target: target, Profile: profile, Version: "v1.2.3", Revision: strings.Repeat("1", 40),
		Channel: ChannelRelease, SourceDigest: recoveryHex('a'),
	}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := config.WritePrivateFileDurable(filepath.Join(dir, fullSetupGenerationMetaName), append(raw, '\n'), 0o600, config.PrivatePathPolicy{}); err != nil {
		t.Fatal(err)
	}
}

func writeRecoveryMarker(t *testing.T, home, operation, retained string) {
	t.Helper()
	install, source, from, to := recoveryHomePaths(t, home)
	marker := fullSetupTransitionMarker{
		SchemaVersion: fullSetupTransitionSchemaVersion, Operation: operation,
		ReviewSHA256: recoveryHex('e'), From: FullSetupRelease{Version: "v1.2.3", Revision: strings.Repeat("1", 40), Channel: ChannelRelease, ManifestSHA256: recoveryHex('b')},
		To:                FullSetupRelease{Version: "v1.2.4", Revision: strings.Repeat("2", 40), Channel: ChannelRelease, ManifestSHA256: recoveryHex('c')},
		Retained:          FullSetupGenerationRef{ManifestSHA256: retained, Version: "v1.2.3", Profile: "development"},
		CurrentGeneration: FullSetupGenerationRef{ManifestSHA256: recoveryHex('c'), Version: "v1.2.4", Profile: "development"},
		Target:            currentTarget(), Profile: "development", InstallDir: install,
		SourceRootFrom: from, SourceRootTo: to,
	}
	_ = source
	if err := writeFullSetupTransitionMarker(home, marker); err != nil {
		t.Fatal(err)
	}
}

func writeRecoveryHistory(t *testing.T, home, current, retained string) {
	t.Helper()
	if err := writeFullSetupTransitionRecord(home, fullSetupTransitionRecord{
		SchemaVersion: fullSetupTransitionSchemaVersion, CurrentManifestSHA256: current, RetainedManifestSHA256: retained,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestInspectFullSetupRecoveryStatusAbsent(t *testing.T) {
	home := t.TempDir()
	status, err := InspectFullSetupRecoveryStatus(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	if status.SchemaVersion != FullSetupTransitionSchemaVersion || status.State != FullSetupRecoveryStateNone || status.Pending || status.RollbackAvailable || status.Problem != "" {
		t.Fatalf("absent status = %+v", status)
	}
}

func TestInspectFullSetupRecoveryStatusPendingUpgradeAfterReloadAndReadOnly(t *testing.T) {
	home := t.TempDir()
	retained := recoveryHex('b')
	writeRecoveryGeneration(t, home, retained, "development", currentTarget())
	writeRecoveryMarker(t, home, fullSetupOpUpgrade, retained)
	markerBefore, err := os.ReadFile(fullSetupTransitionPlanPath(home))
	if err != nil {
		t.Fatal(err)
	}
	first, err := InspectFullSetupRecoveryStatus(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := InspectFullSetupRecoveryStatus(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []FullSetupRecoveryStatus{first, reloaded} {
		if status.State != FullSetupRecoveryStatePending || !status.Pending || status.PendingOperation != fullSetupOpUpgrade || !status.RollbackAvailable || status.Problem != "" {
			t.Fatalf("pending upgrade status = %+v", status)
		}
	}
	markerAfter, err := os.ReadFile(fullSetupTransitionPlanPath(home))
	if err != nil || string(markerAfter) != string(markerBefore) {
		t.Fatalf("pending marker changed or removed: %v", err)
	}
	if _, err := os.Lstat(fullSetupGenerationDir(home, retained)); err != nil {
		t.Fatalf("retained generation changed: %v", err)
	}
}

func TestInspectFullSetupRecoveryStatusRetainedAfterCompletedUpgrade(t *testing.T) {
	home := t.TempDir()
	retained := recoveryHex('b')
	writeRecoveryGeneration(t, home, retained, "production", currentTarget())
	writeRecoveryHistory(t, home, recoveryHex('c'), retained)
	status, err := InspectFullSetupRecoveryStatus(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != FullSetupRecoveryStateRetained || status.Pending || status.PendingOperation != "" || !status.RollbackAvailable || status.Problem != "" {
		t.Fatalf("retained status = %+v", status)
	}
}

func TestInspectFullSetupRecoveryStatusPendingRollback(t *testing.T) {
	home := t.TempDir()
	retained := recoveryHex('b')
	writeRecoveryGeneration(t, home, retained, "development", currentTarget())
	writeRecoveryMarker(t, home, fullSetupOpRollback, retained)
	status, err := InspectFullSetupRecoveryStatus(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != FullSetupRecoveryStatePending || !status.Pending || status.PendingOperation != fullSetupOpRollback || !status.RollbackAvailable || status.Problem != "" {
		t.Fatalf("pending rollback status = %+v", status)
	}
}

func TestInspectFullSetupRecoveryStatusDoesNotSuggestMissingRetainedPredecessor(t *testing.T) {
	home := t.TempDir()
	retained := recoveryHex('b')
	writeRecoveryMarker(t, home, fullSetupOpUpgrade, retained)
	status, err := InspectFullSetupRecoveryStatus(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != FullSetupRecoveryStateProblem || !status.Pending || status.PendingOperation != fullSetupOpUpgrade || status.RollbackAvailable || status.Problem != FullSetupRecoveryProblemRetainedUnavailable {
		t.Fatalf("missing retained status = %+v", status)
	}
	// A history record that names a retained generation whose snapshot is absent
	// is a problem, never an offered rollback.
	other := t.TempDir()
	writeRecoveryHistory(t, other, recoveryHex('c'), retained)
	status, err = InspectFullSetupRecoveryStatus(t.Context(), other)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != FullSetupRecoveryStateProblem || status.Pending || status.RollbackAvailable || status.Problem != FullSetupRecoveryProblemRetainedUnavailable {
		t.Fatalf("missing history retained status = %+v", status)
	}
}

func TestInspectFullSetupRecoveryStatusMalformedEvidenceIsExplicitProblem(t *testing.T) {
	t.Run("transition marker", func(t *testing.T) {
		home := t.TempDir()
		if err := config.EnsurePrivateDirectory(fullSetupTransitionRoot(home), config.PrivatePathPolicy{}); err != nil {
			t.Fatal(err)
		}
		if err := config.WritePrivateFileDurable(fullSetupTransitionPlanPath(home), []byte("{bad"), 0o600, config.PrivatePathPolicy{}); err != nil {
			t.Fatal(err)
		}
		status, err := InspectFullSetupRecoveryStatus(t.Context(), home)
		if err != nil {
			t.Fatal(err)
		}
		if status.State != FullSetupRecoveryStateProblem || status.Pending || status.RollbackAvailable || status.Problem != FullSetupRecoveryProblemTransitionRecordUnreadable {
			t.Fatalf("malformed marker status = %+v", status)
		}
	})
	t.Run("transition history", func(t *testing.T) {
		home := t.TempDir()
		dir := filepath.Dir(fullSetupTransitionRecordPath(home))
		if err := config.EnsurePrivateDirectory(dir, config.PrivatePathPolicy{}); err != nil {
			t.Fatal(err)
		}
		if err := config.WritePrivateFileDurable(fullSetupTransitionRecordPath(home), []byte("{bad"), 0o600, config.PrivatePathPolicy{}); err != nil {
			t.Fatal(err)
		}
		status, err := InspectFullSetupRecoveryStatus(t.Context(), home)
		if err != nil {
			t.Fatal(err)
		}
		if status.State != FullSetupRecoveryStateProblem || status.Pending || status.RollbackAvailable || status.Problem != FullSetupRecoveryProblemTransitionHistoryUnreadable {
			t.Fatalf("malformed history status = %+v", status)
		}
	})
	t.Run("retained generation metadata", func(t *testing.T) {
		home := t.TempDir()
		retained := recoveryHex('b')
		writeRecoveryMarker(t, home, fullSetupOpUpgrade, retained)
		if err := config.EnsurePrivateDirectory(fullSetupGenerationDir(home, retained), config.PrivatePathPolicy{}); err != nil {
			t.Fatal(err)
		}
		if err := config.WritePrivateFileDurable(filepath.Join(fullSetupGenerationDir(home, retained), fullSetupGenerationMetaName), []byte("{bad"), 0o600, config.PrivatePathPolicy{}); err != nil {
			t.Fatal(err)
		}
		status, err := InspectFullSetupRecoveryStatus(t.Context(), home)
		if err != nil {
			t.Fatal(err)
		}
		if status.State != FullSetupRecoveryStateProblem || !status.Pending || status.RollbackAvailable || status.Problem != FullSetupRecoveryProblemRetainedUnreadable {
			t.Fatalf("malformed generation status = %+v", status)
		}
	})
	t.Run("retained generation target mismatch", func(t *testing.T) {
		home := t.TempDir()
		retained := recoveryHex('b')
		writeRecoveryMarker(t, home, fullSetupOpUpgrade, retained)
		other := publicbundle.Target{OS: "plan9", Arch: "mips"}
		if currentTarget() == other {
			other = publicbundle.Target{OS: "plan9", Arch: "other"}
		}
		writeRecoveryGeneration(t, home, retained, "development", other)
		status, err := InspectFullSetupRecoveryStatus(t.Context(), home)
		if err != nil {
			t.Fatal(err)
		}
		if status.State != FullSetupRecoveryStateProblem || !status.Pending || status.RollbackAvailable || status.Problem != FullSetupRecoveryProblemRetainedUnreadable {
			t.Fatalf("target mismatch status = %+v", status)
		}
	})
}

func TestInspectFullSetupRecoveryStatusContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := InspectFullSetupRecoveryStatus(ctx, t.TempDir()); err == nil {
		t.Fatal("canceled context was ignored")
	}
}
