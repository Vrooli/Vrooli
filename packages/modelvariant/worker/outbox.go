package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// OutboxSchema identifies a worker-side pending result. An entry is written
// before the first post attempt and removed only after the coordinator accepts
// both every artifact blob and the result manifest.
const OutboxSchema = "model-variant-worker-outbox/v1"

// OutboxArtifact records one local artifact and the digest the coordinator must
// receive. The path is worker-local; the coordinator never sees it.
type OutboxArtifact struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// OutboxEntry is one result waiting for the coordinator. It is deliberately
// self-contained so a worker that restarts can replay it without the original
// process or the coordinator's filesystem.
type OutboxEntry struct {
	Schema        string           `json:"schema"`
	JobID         string           `json:"job_id"`
	Coordinator   string           `json:"coordinator,omitempty"`
	WorkerID      string           `json:"worker_id"`
	Upload        ResultUpload     `json:"upload"`
	Artifacts     []OutboxArtifact `json:"artifacts,omitempty"`
	CreatedAt     time.Time        `json:"created_at"`
	LastAttemptAt *time.Time       `json:"last_attempt_at,omitempty"`
	LastError     string           `json:"last_error,omitempty"`
	Attempts      int              `json:"attempts,omitempty"`
}

// ResultPoster is the narrow coordinator surface FlushOutbox needs. *Client
// implements it, and tests can substitute a failing transport.
type ResultPoster interface {
	PutBlob(ctx context.Context, sha string, bytes int64, reader io.Reader) (Blob, error)
	PostResult(ctx context.Context, jobID string, upload ResultUpload) (ResultManifest, error)
}

// FlushReport summarizes one outbox retry pass.
type FlushReport struct {
	Flushed int      `json:"flushed"`
	Skipped int      `json:"skipped"`
	Pending int      `json:"pending"`
	Errors  []string `json:"errors,omitempty"`
}

// OutboxDir is the worker-local pending-result directory.
func OutboxDir(root string) string { return filepath.Join(root, "work", "outbox") }

// OutboxPath is the pending entry for one job.
func OutboxPath(root, jobID string) string {
	return filepath.Join(OutboxDir(root), jobID+".json")
}

// SaveOutbox atomically records a pending result. A repeated save replaces the
// entry, which is safe because the job id names one result.
func SaveOutbox(root string, entry OutboxEntry) (string, error) {
	if err := validateRoot(root); err != nil {
		return "", err
	}
	if !idPattern.MatchString(strings.TrimSpace(entry.JobID)) {
		return "", errors.New("outbox job id must be a lowercase identifier")
	}
	if strings.TrimSpace(entry.WorkerID) == "" {
		return "", errors.New("outbox worker id is required")
	}
	entry.Schema = OutboxSchema
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	for _, artifact := range entry.Artifacts {
		if !digestPattern.MatchString(artifact.SHA256) {
			return "", fmt.Errorf("outbox artifact %s has an invalid digest", artifact.Name)
		}
		if strings.TrimSpace(artifact.Path) == "" {
			return "", fmt.Errorf("outbox artifact %s has no local path", artifact.Name)
		}
		if artifact.Bytes <= 0 {
			return "", fmt.Errorf("outbox artifact %s has no byte count", artifact.Name)
		}
	}
	dir := OutboxDir(root)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	body, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return "", err
	}
	body = append(body, '\n')
	path := OutboxPath(root, entry.JobID)
	temp, err := os.CreateTemp(dir, ".outbox-*.tmp")
	if err != nil {
		return "", err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return "", err
	}
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tempPath, path); err != nil {
		return "", err
	}
	return path, nil
}

// LoadOutbox reads one pending entry.
func LoadOutbox(root, jobID string) (OutboxEntry, error) {
	body, err := os.ReadFile(OutboxPath(root, jobID)) // #nosec G304 -- job id is validated by callers.
	if err != nil {
		return OutboxEntry{}, err
	}
	var entry OutboxEntry
	if err := json.Unmarshal(body, &entry); err != nil {
		return OutboxEntry{}, err
	}
	if entry.Schema != OutboxSchema || entry.JobID != jobID {
		return OutboxEntry{}, errors.New("outbox entry is malformed")
	}
	return entry, nil
}

// ListOutbox returns pending entries oldest first. A malformed entry is skipped
// rather than blocking the rest of the outbox; FlushOutbox reports it instead.
func ListOutbox(root string) ([]OutboxEntry, error) {
	entries, err := os.ReadDir(OutboxDir(root))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	pending := make([]OutboxEntry, 0, len(entries))
	for _, file := range entries {
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(OutboxDir(root), file.Name())) // #nosec G304 -- managed directory entry.
		if err != nil {
			continue
		}
		var entry OutboxEntry
		if json.Unmarshal(body, &entry) != nil || entry.Schema != OutboxSchema || entry.JobID == "" {
			continue
		}
		pending = append(pending, entry)
	}
	sort.Slice(pending, func(i, j int) bool {
		if pending[i].CreatedAt.Equal(pending[j].CreatedAt) {
			return pending[i].JobID < pending[j].JobID
		}
		return pending[i].CreatedAt.Before(pending[j].CreatedAt)
	})
	return pending, nil
}

// RemoveOutbox drops a delivered entry. A missing entry is already delivered.
func RemoveOutbox(root, jobID string) error {
	err := os.Remove(OutboxPath(root, jobID))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// FlushOutbox retries every pending result for one coordinator. It uploads each
// artifact by digest, posts the result, and removes the entry only when both
// steps succeed. A failure leaves the entry with its attempt count and last
// error, so the next join or explicit flush can retry it.
func FlushOutbox(ctx context.Context, poster ResultPoster, root, coordinator string) (FlushReport, error) {
	report := FlushReport{}
	pending, err := ListOutbox(root)
	if err != nil {
		return report, err
	}
	for _, entry := range pending {
		if coordinator != "" && entry.Coordinator != "" && entry.Coordinator != coordinator {
			report.Skipped++
			continue
		}
		if err := flushOutboxEntry(ctx, poster, root, entry); err != nil {
			report.Pending++
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", entry.JobID, err))
			continue
		}
		report.Flushed++
	}
	if len(report.Errors) > 0 {
		return report, fmt.Errorf("outbox has %d pending result(s): %s", report.Pending, strings.Join(report.Errors, "; "))
	}
	return report, nil
}

func flushOutboxEntry(ctx context.Context, poster ResultPoster, root string, entry OutboxEntry) error {
	if poster == nil {
		return errors.New("outbox flush needs a coordinator poster")
	}
	for _, artifact := range entry.Artifacts {
		handle, err := os.Open(artifact.Path) // #nosec G304 -- path is the worker's own artifact.
		if err != nil {
			return markOutboxAttempt(root, entry, fmt.Errorf("open artifact %s: %w", artifact.Name, err))
		}
		blob, putErr := poster.PutBlob(ctx, artifact.SHA256, artifact.Bytes, handle)
		_ = handle.Close()
		if putErr != nil {
			return markOutboxAttempt(root, entry, fmt.Errorf("upload artifact %s: %w", artifact.Name, putErr))
		}
		if blob.SHA256 != "" && blob.SHA256 != artifact.SHA256 {
			return markOutboxAttempt(root, entry, fmt.Errorf("coordinator stored artifact %s as %s, expected %s", artifact.Name, blob.SHA256, artifact.SHA256))
		}
	}
	upload := entry.Upload
	upload.Artifacts = make([]ArtifactUpload, 0, len(entry.Artifacts))
	for _, artifact := range entry.Artifacts {
		upload.Artifacts = append(upload.Artifacts, ArtifactUpload{
			Path: artifact.Name, SHA256: artifact.SHA256, Bytes: artifact.Bytes,
		})
	}
	if _, err := poster.PostResult(ctx, entry.JobID, upload); err != nil {
		return markOutboxAttempt(root, entry, fmt.Errorf("post result: %w", err))
	}
	return RemoveOutbox(root, entry.JobID)
}

func markOutboxAttempt(root string, entry OutboxEntry, failure error) error {
	now := time.Now().UTC()
	entry.Attempts++
	entry.LastAttemptAt = &now
	entry.LastError = failure.Error()
	if _, err := SaveOutbox(root, entry); err != nil {
		return fmt.Errorf("%w (also failed to update outbox: %v)", failure, err)
	}
	return failure
}
