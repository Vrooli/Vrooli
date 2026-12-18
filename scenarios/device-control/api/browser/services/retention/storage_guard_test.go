package retention

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	coreRetention "github.com/vrooli/api-core/retention"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/executioninventory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/evidence"
)

func TestExternalEvidenceBlocksLocalCleanup(t *testing.T) {
	ctx := t.Context()
	svc, store, run, dir := exactFixture(t, database.ExecutionStatusCompleted, exactFS{})
	id := run.ID
	preview := CleanupPreview{Items: []CleanupItem{{ID: id.String(), Bytes: 1}}}
	// A receipt can arrive after an earlier local-only selection.
	key := executioninventory.RemotePrefix("https://objects.invalid", "records") + "artifacts/" + id.String() + "/trace.zip"
	digest := sha256.Sum256([]byte("trace"))
	ref := evidence.ArtifactInput{ID: uuid.NewString(), Kind: "trace", SizeBytes: 5, SHA256: hex.EncodeToString(digest[:])}
	writeExactManifest(t, dir, id, run.WorkflowID, ref)
	binding := map[string]any{"artifact_id": ref.ID, "scope": "evidence", "storage": "external", "bytes": 5, "sha256": ref.SHA256, "object_key": key}
	writeExactInventory(t, dir, id, run.WorkflowID, []map[string]any{binding})
	exact, err := svc.PreviewExactPurge(ctx, id)
	require.NoError(t, err)
	require.Equal(t, 1, exact.ExternalEvidence)
	_, err = svc.PurgeExact(ctx, id, id.String(), exact)
	require.ErrorIs(t, err, ErrExactExternalArtifacts)

	report, err := svc.Sweep(ctx, Options{})
	require.NoError(t, err)
	require.Empty(t, report.Removed)
	require.Len(t, report.Skipped, 1)
	require.Equal(t, ErrExactExternalArtifacts.Error(), report.Skipped[0].Reason)
	apply, err := svc.ApplyCleanup(ctx, preview, "before-publication", false, true)
	require.NoError(t, err)
	require.Equal(t, []string{id.String()}, apply.SkippedItemIDs)
	require.Len(t, apply.Warnings, 1)
	require.Contains(t, apply.Warnings[0], "storage receipts")
	auto, err := svc.EnforceEvidenceBudget(ctx, "recordings", coreRetention.Budget{Name: "recordings", MaxBytes: 1}, 0)
	require.NoError(t, err)
	require.Zero(t, auto.Deleted)
	require.ErrorIs(t, svc.removeBudgetEntry(ctx, dir, func() error { t.Fatal("deleted a remote receipt"); return nil }), ErrExactExternalArtifacts)
	require.Empty(t, store.deleted)
	// The guard must survive loss of the database row and an orphan scan.
	store.execs = nil
	preview.Items[0].ID = "recording:" + id.String()
	apply, err = svc.ApplyCleanup(ctx, preview, "after-index-loss", false, true)
	require.NoError(t, err)
	require.Equal(t, []string{preview.Items[0].ID}, apply.SkippedItemIDs)
	require.Len(t, apply.Warnings, 1)
	require.DirExists(t, dir)
	require.NoError(t, os.Remove(filepath.Join(dir, "purge-inventory.v1.json")))
	require.ErrorIs(t, recordingHold(filepath.Dir(dir), id), ErrExactInventoryInvalid)
	run.ResultPath = filepath.Join(filepath.Dir(dir), uuid.NewString(), "result.json")
	_, safe := resolveArtifactDir(filepath.Dir(dir), run)
	require.False(t, safe)
}

func TestExternalEvidenceBlocksNestedCaptureCleanup(t *testing.T) {
	svc, _, run, _ := exactFixture(t, database.ExecutionStatusCompleted, exactFS{})
	svc.capturesRoot = t.TempDir()
	folder := filepath.Join(svc.capturesRoot, "review")
	summary := filepath.Join(folder, "nested", run.ID.String(), "result.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(summary), 0700))
	put := func(prefix string) {
		key := prefix + "artifacts/" + run.ID.String() + "/published.zip"
		data := fmt.Sprintf(`{"capture_artifacts":[{"metadata":{"view_url":"/api/v1/browser/artifacts/%s"}}]}`, key)
		require.NoError(t, os.WriteFile(summary, []byte(data), 0600))
	}
	put("")
	ok, err := svc.captureEligible(t.Context(), folder)
	require.NoError(t, err)
	require.True(t, ok)
	put(executioninventory.RemotePrefix("https://objects.invalid", "records"))
	_, err = svc.captureEligible(t.Context(), folder)
	require.ErrorIs(t, err, ErrExactExternalArtifacts)
	apply, err := svc.ApplyCleanup(t.Context(), CleanupPreview{Items: []CleanupItem{{ID: "capture:review"}}}, "selected-before-publication", false, true)
	require.NoError(t, err)
	require.Equal(t, []string{"capture:review"}, apply.SkippedItemIDs)
	require.Len(t, apply.Warnings, 1)
	require.FileExists(t, summary)
}
