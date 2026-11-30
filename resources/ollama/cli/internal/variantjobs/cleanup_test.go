package variantjobs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanupInterruptedStageRequiresStoppedWriterAndPreservesInputsAndOutputs(t *testing.T) {
	root := t.TempDir()
	jobID := "job-cleanup-fixture"
	stage := filepath.Join(root, jobID, "staging")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(stage, "partial.gguf")
	if err := os.WriteFile(partial, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "source.safetensors")
	output := filepath.Join(root, "qualified.gguf")
	for path, content := range map[string]string{source: "source", output: "qualified"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := CleanupInterruptedStage(context.Background(), root, jobID, CleanupEvidence{StopReceiptRef: "stop-receipt"}, time.Now()); err == nil {
		t.Fatal("staging removed without process-stop verification")
	}
	if _, err := os.Stat(partial); err != nil {
		t.Fatalf("partial output disappeared before verified stop: %v", err)
	}
	if _, err := CleanupInterruptedStage(context.Background(), root, jobID, CleanupEvidence{StopReceiptRef: "stop-receipt", StopReceiptSHA256: digestBase}, time.Now()); err == nil {
		t.Fatal("staging removed without an actual canonical stop receipt")
	}

	stopRef, stopSHA := writeCleanupStopReceipt(t, root, jobID)
	if _, err := CleanupInterruptedStage(context.Background(), root, jobID, CleanupEvidence{StopReceiptRef: stopRef, StopReceiptSHA256: digestBase}, time.Now()); err == nil {
		t.Fatal("staging removed after stop receipt digest mismatch")
	}
	receipt, err := CleanupInterruptedStage(context.Background(), root, jobID, CleanupEvidence{StopReceiptRef: stopRef, StopReceiptSHA256: stopSHA}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if receipt.RemovedBytes != int64(len("partial")) || receipt.FileCount != 1 || receipt.StopReceipt != stopRef || receipt.StopSHA256 != stopSHA {
		t.Fatalf("cleanup receipt lost bytes or stop evidence: %+v", receipt)
	}
	if _, err := os.Stat(filepath.Join(root, jobID, "staging")); !os.IsNotExist(err) {
		t.Fatalf("stage still exists after cleanup: %v", err)
	}
	for _, path := range []string{source, output} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("cleanup touched source/published artifact %s: %v", path, err)
		}
	}
}

func TestCleanupInterruptedStageRefusesSymlinkEntries(t *testing.T) {
	root := t.TempDir()
	jobID := "job-symlink-fixture"
	stage := filepath.Join(root, jobID, "staging")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(root, "keep.gguf")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(stage, "unexpected-link")); err != nil {
		t.Skipf("symlink fixture unavailable: %v", err)
	}
	stopRef, stopSHA := writeCleanupStopReceipt(t, root, jobID)
	if _, err := CleanupInterruptedStage(context.Background(), root, jobID, CleanupEvidence{StopReceiptRef: stopRef, StopReceiptSHA256: stopSHA}, time.Now()); err == nil {
		t.Fatal("symlink-bearing staging tree was removed")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatalf("cleanup followed/removes symlink target: %v", err)
	}
}

func writeCleanupStopReceipt(t *testing.T, root, jobID string) (string, string) {
	t.Helper()
	path := filepath.Join(root, jobID, "attempt-001", "stop.json")
	sha, err := persistWorkerReceipt(path, workerReceipt{Schema: WorkerReceiptSchema, JobID: jobID, Status: "recovered-stopped", PID: 42, Incarnation: "fixture-incarnation", StopVerified: true, StoppedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	return path, sha
}
