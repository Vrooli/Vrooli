package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakePoster struct {
	blobs   map[string][]byte
	posts   []ResultUpload
	blobErr error
	postErr error
}

func (f *fakePoster) PutBlob(_ context.Context, sha string, bytes int64, reader io.Reader) (Blob, error) {
	if f.blobErr != nil {
		return Blob{}, f.blobErr
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		return Blob{}, err
	}
	if int64(len(body)) != bytes {
		return Blob{}, fmt.Errorf("blob is %d bytes, expected %d", len(body), bytes)
	}
	if got := sha256HexBytes(body); got != sha {
		return Blob{}, fmt.Errorf("blob digest %s, expected %s", got, sha)
	}
	if f.blobs == nil {
		f.blobs = map[string][]byte{}
	}
	f.blobs[sha] = body
	return Blob{Schema: BlobSchema, SHA256: sha, Bytes: int64(len(body))}, nil
}

func (f *fakePoster) PostResult(_ context.Context, jobID string, upload ResultUpload) (ResultManifest, error) {
	if f.postErr != nil {
		return ResultManifest{}, f.postErr
	}
	f.posts = append(f.posts, upload)
	return ResultManifest{Schema: ResultSchema, JobID: jobID, Artifacts: upload.Artifacts}, nil
}

func TestOutboxRoundTripAndRemove(t *testing.T) {
	root := t.TempDir()
	for _, job := range []string{"job-outbox-a", "job-outbox-b"} {
		if _, err := SaveOutbox(root, OutboxEntry{JobID: job, Coordinator: "http://coord", WorkerID: "w", Upload: ResultUpload{WorkerID: "w", State: "failed"}}); err != nil {
			t.Fatal(err)
		}
	}
	pending, err := ListOutbox(root)
	if err != nil || len(pending) != 2 {
		t.Fatalf("list = %+v, %v", pending, err)
	}
	loaded, err := LoadOutbox(root, "job-outbox-a")
	if err != nil || loaded.JobID != "job-outbox-a" || loaded.Schema != OutboxSchema {
		t.Fatalf("load = %+v, %v", loaded, err)
	}
	if err := RemoveOutbox(root, "job-outbox-a"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveOutbox(root, "job-outbox-a"); err != nil {
		t.Fatalf("removing a missing entry should be a no-op: %v", err)
	}
	pending, err = ListOutbox(root)
	if err != nil || len(pending) != 1 || pending[0].JobID != "job-outbox-b" {
		t.Fatalf("list after remove = %+v, %v", pending, err)
	}
}

func TestFlushOutboxUploadsArtifactsAndPosts(t *testing.T) {
	root := t.TempDir()
	artifactPath := filepath.Join(root, "artifacts", "job-outbox-1", "model.gguf")
	if err := os.MkdirAll(filepath.Dir(artifactPath), 0o700); err != nil {
		t.Fatal(err)
	}
	body := []byte("artifact bytes")
	if err := os.WriteFile(artifactPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256HexBytes(body)
	entry := OutboxEntry{
		JobID: "job-outbox-1", Coordinator: "http://coord", WorkerID: "w",
		Upload: ResultUpload{WorkerID: "w", State: "completed", LocalPlanSHA256: strings.Repeat("a", 64)},
		Artifacts: []OutboxArtifact{{
			Name: "model.gguf", Path: artifactPath, SHA256: digest, Bytes: int64(len(body)),
		}},
	}
	if _, err := SaveOutbox(root, entry); err != nil {
		t.Fatal(err)
	}
	poster := &fakePoster{}
	report, err := FlushOutbox(context.Background(), poster, root, "http://coord")
	if err != nil || report.Flushed != 1 {
		t.Fatalf("flush = %+v, %v", report, err)
	}
	if string(poster.blobs[digest]) != string(body) {
		t.Fatalf("blob was not uploaded: %#v", poster.blobs)
	}
	if len(poster.posts) != 1 || len(poster.posts[0].Artifacts) != 1 || poster.posts[0].Artifacts[0].Path != "model.gguf" {
		t.Fatalf("posted = %+v", poster.posts)
	}
	pending, err := ListOutbox(root)
	if err != nil || len(pending) != 0 {
		t.Fatalf("outbox after flush = %+v, %v", pending, err)
	}
}

func TestFlushOutboxRetainsEntryUntilPostSucceeds(t *testing.T) {
	root := t.TempDir()
	artifactPath := filepath.Join(root, "artifact.bin")
	body := []byte("bytes")
	if err := os.WriteFile(artifactPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	entry := OutboxEntry{
		JobID: "job-outbox-2", Coordinator: "http://coord", WorkerID: "w",
		Upload: ResultUpload{WorkerID: "w", State: "completed"},
		Artifacts: []OutboxArtifact{{
			Name: "artifact.bin", Path: artifactPath, SHA256: sha256HexBytes(body), Bytes: int64(len(body)),
		}},
	}
	if _, err := SaveOutbox(root, entry); err != nil {
		t.Fatal(err)
	}
	poster := &fakePoster{postErr: errors.New("coordinator offline")}
	report, err := FlushOutbox(context.Background(), poster, root, "http://coord")
	if err == nil || report.Pending != 1 {
		t.Fatalf("expected pending result, got %+v, %v", report, err)
	}
	pending, err := ListOutbox(root)
	if err != nil || len(pending) != 1 || pending[0].Attempts != 1 || !strings.Contains(pending[0].LastError, "offline") {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	poster.postErr = nil
	report, err = FlushOutbox(context.Background(), poster, root, "http://coord")
	if err != nil || report.Flushed != 1 {
		t.Fatalf("retry = %+v, %v", report, err)
	}
	pending, err = ListOutbox(root)
	if err != nil || len(pending) != 0 {
		t.Fatalf("outbox after retry = %+v, %v", pending, err)
	}
}

func TestFlushOutboxSkipsAnotherCoordinator(t *testing.T) {
	root := t.TempDir()
	if _, err := SaveOutbox(root, OutboxEntry{JobID: "job-outbox-3", Coordinator: "http://other", WorkerID: "w"}); err != nil {
		t.Fatal(err)
	}
	report, err := FlushOutbox(context.Background(), &fakePoster{}, root, "http://coord")
	if err != nil || report.Skipped != 1 || report.Flushed != 0 {
		t.Fatalf("flush = %+v, %v", report, err)
	}
	pending, err := ListOutbox(root)
	if err != nil || len(pending) != 1 {
		t.Fatalf("entry should remain: %+v, %v", pending, err)
	}
}

func TestFlushOutboxRetainsEntryWhenArtifactIsMissing(t *testing.T) {
	root := t.TempDir()
	entry := OutboxEntry{
		JobID: "job-outbox-4", Coordinator: "http://coord", WorkerID: "w",
		Artifacts: []OutboxArtifact{{
			Name: "missing.bin", Path: filepath.Join(root, "missing.bin"), SHA256: strings.Repeat("a", 64), Bytes: 10,
		}},
	}
	if _, err := SaveOutbox(root, entry); err != nil {
		t.Fatal(err)
	}
	report, err := FlushOutbox(context.Background(), &fakePoster{}, root, "http://coord")
	if err == nil || report.Pending != 1 {
		t.Fatalf("expected pending missing artifact, got %+v, %v", report, err)
	}
	pending, listErr := ListOutbox(root)
	if listErr != nil || len(pending) != 1 || !strings.Contains(pending[0].LastError, "open artifact") {
		t.Fatalf("pending = %+v, %v", pending, listErr)
	}
}

func TestSaveOutboxRejectsInvalidEntry(t *testing.T) {
	root := t.TempDir()
	cases := []OutboxEntry{
		{JobID: "Bad ID", WorkerID: "w"},
		{JobID: "job-outbox-5", WorkerID: ""},
		{JobID: "job-outbox-6", WorkerID: "w", Artifacts: []OutboxArtifact{{Name: "x", Path: "/x", SHA256: "short", Bytes: 1}}},
	}
	for _, entry := range cases {
		if _, err := SaveOutbox(root, entry); err == nil {
			t.Fatalf("accepted invalid entry %+v", entry)
		}
	}
}

func TestOutboxCreatedAtDefaultsToNow(t *testing.T) {
	root := t.TempDir()
	if _, err := SaveOutbox(root, OutboxEntry{JobID: "job-outbox-7", WorkerID: "w"}); err != nil {
		t.Fatal(err)
	}
	entry, err := LoadOutbox(root, "job-outbox-7")
	if err != nil || entry.CreatedAt.IsZero() {
		t.Fatalf("entry = %+v, %v", entry, err)
	}
	if time.Since(entry.CreatedAt) > time.Minute {
		t.Fatalf("created_at is not recent: %s", entry.CreatedAt)
	}
}
