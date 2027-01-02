package ops

import (
	"audio-tools/internal/evidence"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDiagnosticIngestCannotAuthorizeService(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := evidence.Open(filepath.Join(dir, "db"))
	require.NoError(t, err)
	defer store.Close()
	rec := dictateRecord(t, dir, "whisper-medium", "cpu", "single", "the quick brown fox jumps over the lazy dog", 100, "")
	rec.Completed = true
	first, err := IngestProducerRecord(ctx, store, evidence.DefaultSensors(), rec)
	require.NoError(t, err)
	choice, err := evidence.Select(ctx, store, evidence.DefaultRule(), evidence.ChoiceRequest{Job: rec.Job, Platform: rec.Platform, Condition: rec.Condition})
	require.NoError(t, err)
	require.True(t, choice.Degraded)
	require.Contains(t, choice.Reason, "missing_qualification")
	rec.HypothesisText = "different"
	_, err = IngestProducerRecord(ctx, store, evidence.DefaultSensors(), rec)
	require.ErrorContains(t, err, "producer")
	readings, err := store.ListReadings(ctx, first.TakeID)
	require.NoError(t, err)
	for _, r := range readings {
		if r.Metric == "wer" {
			require.Zero(t, r.Value)
		}
	}
}

func TestWorkerSequenceProvesPhase(t *testing.T) {
	seen := map[string]bool{}
	policy := map[string]string{"managed_whisper_generation": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	require.Error(t, verifyPhase(policy, "cold", seen))
	policy["managed_whisper_sequence"] = "2"
	require.Error(t, verifyPhase(policy, "cold", seen), "second inference cannot be called cold after a probe")
	require.NoError(t, verifyPhase(policy, "warm", seen))
	require.Error(t, verifyPhase(policy, "warm", seen), "one inference cannot cover another required case")
	policy["managed_whisper_sequence"] = "1"
	require.Error(t, verifyPhase(policy, "warm", seen))
	require.NoError(t, verifyPhase(policy, "cold", seen))
}

func TestUnpinnedPendingWritesPreventQualification(t *testing.T) {
	db := filepath.Join(t.TempDir(), "pending.db")
	if err := os.WriteFile(db+"-wal", []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := (controlResult{DB: controlFile{Path: db}}).openSnapshot()
	require.ErrorContains(t, err, "standalone database")
	require.Nil(t, snapshot)
}
