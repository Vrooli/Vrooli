package variantjobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/artifactlock"
)

type CleanupEvidence struct {
	StopReceiptRef    string
	StopReceiptSHA256 string
}

type CleanupReceipt struct {
	JobID        string    `json:"job_id"`
	Path         string    `json:"path"`
	RemovedBytes int64     `json:"removed_bytes"`
	FileCount    int       `json:"file_count"`
	StopReceipt  string    `json:"stop_receipt_ref"`
	StopSHA256   string    `json:"stop_receipt_sha256"`
	RemovedAt    time.Time `json:"removed_at"`
}

// CleanupInterruptedStage removes only the deterministic job-owned partial
// staging tree. It refuses to act until the owner has verified the writer is
// stopped; source and published artifact roots are not addressable here.
func CleanupInterruptedStage(ctx context.Context, root, jobID string, evidence CleanupEvidence, now time.Time) (CleanupReceipt, error) {
	if !jobIDPattern.MatchString(jobID) {
		return CleanupReceipt{}, errors.New("variant cleanup requires a safe job ID")
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return CleanupReceipt{}, errors.New("variant cleanup root is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return CleanupReceipt{}, errors.New("resolve variant cleanup root")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if err := verifyCleanupStopReceipt(abs, jobID, evidence); err != nil {
		return CleanupReceipt{}, err
	}
	info, err := os.Lstat(abs)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return CleanupReceipt{}, errors.New("variant cleanup root must be an owned real directory")
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil || resolved != abs {
		return CleanupReceipt{}, errors.New("variant cleanup root resolves through a symlink")
	}
	unlock, err := artifactlock.AcquireWithPathContext(ctx, "ollama-variant-cleanup-"+jobID, func(string) (string, error) {
		return filepath.Join(abs, "."+jobID+".cleanup.lock"), nil
	})
	if err != nil {
		return CleanupReceipt{}, err
	}
	defer unlock()
	jobDir := filepath.Join(abs, jobID)
	jobInfo, err := os.Lstat(jobDir)
	if errors.Is(err, os.ErrNotExist) {
		return CleanupReceipt{JobID: jobID, Path: filepath.Join(jobDir, "staging"), StopReceipt: evidence.StopReceiptRef, StopSHA256: evidence.StopReceiptSHA256, RemovedAt: now}, nil
	}
	if err != nil || !jobInfo.IsDir() || jobInfo.Mode()&os.ModeSymlink != 0 {
		return CleanupReceipt{}, errors.New("variant job directory is unavailable or not a real directory")
	}
	stage := filepath.Join(jobDir, "staging")
	stageInfo, err := os.Lstat(stage)
	if errors.Is(err, os.ErrNotExist) {
		return CleanupReceipt{JobID: jobID, Path: stage, StopReceipt: evidence.StopReceiptRef, StopSHA256: evidence.StopReceiptSHA256, RemovedAt: now}, nil
	}
	if err != nil || !stageInfo.IsDir() || stageInfo.Mode()&os.ModeSymlink != 0 {
		return CleanupReceipt{}, errors.New("variant staging path is unavailable or not a real directory")
	}
	bytes, files, err := measureStage(stage)
	if err != nil {
		return CleanupReceipt{}, err
	}
	if err := os.RemoveAll(stage); err != nil {
		return CleanupReceipt{}, fmt.Errorf("remove interrupted variant staging tree: %w", err)
	}
	if _, err := os.Lstat(stage); !errors.Is(err, os.ErrNotExist) {
		return CleanupReceipt{}, errors.New("variant staging cleanup could not be verified")
	}
	return CleanupReceipt{JobID: jobID, Path: stage, RemovedBytes: bytes, FileCount: files, StopReceipt: evidence.StopReceiptRef, StopSHA256: evidence.StopReceiptSHA256, RemovedAt: now}, nil
}

func verifyCleanupStopReceipt(root, jobID string, evidence CleanupEvidence) error {
	path := strings.TrimSpace(evidence.StopReceiptRef)
	if !canonicalAbsRef(path) || !validDigest(evidence.StopReceiptSHA256) {
		return errors.New("variant staging cleanup requires a canonical, digest-pinned process-stop receipt")
	}
	jobRoot := filepath.Join(root, jobID)
	if !pathWithin(jobRoot, path) || filepath.Base(path) != "stop.json" {
		return errors.New("variant process-stop receipt must be stop.json inside this job's recovery tree")
	}
	if err := verifyReceiptDigest(path, evidence.StopReceiptSHA256); err != nil {
		return fmt.Errorf("verify variant process-stop receipt bytes: %w", err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read variant process-stop receipt: %w", err)
	}
	var receipt workerReceipt
	if err := json.Unmarshal(body, &receipt); err != nil || receipt.Schema != WorkerReceiptSchema || receipt.JobID != jobID || receipt.PID <= 0 || strings.TrimSpace(receipt.Incarnation) == "" || !receipt.StopVerified || receipt.StoppedAt.IsZero() {
		return errors.New("variant process-stop receipt does not prove this job's exact stopped worker")
	}
	return nil
}

func measureStage(root string) (int64, int, error) {
	var size int64
	var files int
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("variant staging tree contains a symlink: %s", path)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() || info.Size() < 0 || size > int64(^uint64(0)>>1)-info.Size() {
			return fmt.Errorf("variant staging tree contains an unsupported or oversized entry: %s", path)
		}
		size += info.Size()
		files++
		return nil
	})
	return size, files, err
}
