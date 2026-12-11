package models

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity"
	modelruntime "github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/runtime"
)

type noAdmission struct{ calls int }

func (n *noAdmission) ReserveDiskJob(context.Context, capacity.DiskJobRequest) (capacity.DiskJobLease, error) {
	n.calls++
	return nil, os.ErrPermission
}

func TestImportRefusesUnpinnedSourceBeforeDiskAdmission(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "small.gguf")
	if err := os.WriteFile(source, []byte("not the pinned artifact"), 0o600); err != nil {
		t.Fatal(err)
	}
	admitter := &noAdmission{}
	_, err := ImportGGUF(context.Background(), source, filepath.Join(root, "data"), admitter, time.Now())
	if err == nil {
		t.Fatal("accepted an unpinned source")
	}
	if admitter.calls != 0 {
		t.Fatalf("disk admission called %d times for rejected source", admitter.calls)
	}
}

func TestImportRequiresResourceOwnedDataRootAndAdmitter(t *testing.T) {
	if _, err := ImportGGUF(context.Background(), "source.gguf", "", &noAdmission{}, time.Now()); err == nil {
		t.Fatal("accepted empty data root")
	}
	if _, err := ImportGGUF(context.Background(), "source.gguf", t.TempDir(), nil, time.Now()); err == nil {
		t.Fatal("accepted missing shared disk admission owner")
	}
}

func TestVariantImportBindsLineageWithoutActivatingOrGrantingRoleEligibility(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "resource-data")
	artifact := []byte("fixture derivative GGUF")
	source := filepath.Join(root, "candidate-q5.gguf")
	if err := os.WriteFile(source, artifact, 0o600); err != nil {
		t.Fatal(err)
	}
	sha := sha256.Sum256(artifact)
	digest := hex.EncodeToString(sha[:])
	rightsPath := filepath.Join(root, "rights.json")
	artifactReceiptPath := filepath.Join(root, "transform.json")
	rightsBody, err := json.Marshal(map[string]string{"license": "Apache-2.0", "evidence_url": "https://example.invalid/rights", "evidence_revision": "rights-rev", "observed_at": "2026-11-24", "notes": ""})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rightsPath, rightsBody, 0o600); err != nil {
		t.Fatal(err)
	}
	artifactReceipt, err := json.Marshal(map[string]any{"output": map[string]any{"format": "gguf", "files": []map[string]any{{"path": filepath.Base(source), "sha256": digest, "bytes": len(artifact)}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifactReceiptPath, artifactReceipt, 0o600); err != nil {
		t.Fatal(err)
	}
	rightsSHA, err := fileSHA256(rightsPath)
	if err != nil {
		t.Fatal(err)
	}
	artifactSHA, err := fileSHA256(artifactReceiptPath)
	if err != nil {
		t.Fatal(err)
	}
	lineage := VariantLineage{SourceModelID: "base-q4", SourceArtifactSHA256: strings.Repeat("a", 64), RightsReceiptRef: rightsPath, RightsReceiptSHA256: rightsSHA, ArtifactReceiptRef: artifactReceiptPath, ArtifactReceiptSHA256: artifactSHA}
	model := modelruntime.ModelRecord{Name: "candidate-q5", ServedID: "candidate-q5", SHA256: digest, SizeBytes: int64(len(artifact)), Rights: modelruntime.RightsMetadata{License: "Apache-2.0", EvidenceURL: "https://example.invalid/rights", EvidenceRev: "rights-rev", ObservedAt: "2026-11-24"}}
	admitter := &successfulAdmitter{}
	receipt, err := ImportPinnedGGUF(context.Background(), source, data, admitter, model, lineage, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Status != "ready" || receipt.ActiveForRuntime || receipt.Model.Name != model.Name || receipt.ArtifactSHA256 != digest || receipt.VariantLineage == nil || receipt.VariantLineage.ArtifactReceiptSHA256 != artifactSHA || receipt.DiskJob.Status != "completed" {
		t.Fatalf("candidate import receipt lost exact identity or implied runtime eligibility: %+v", receipt)
	}
	if _, err := os.Stat(filepath.Join(data, "runtime", "active-model.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("candidate import replaced active model pointer: %v", err)
	}
	if _, err := os.Stat(filepath.Join(data, "models", model.Name+".gguf")); err != nil {
		t.Fatalf("candidate artifact missing: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(data, "runtime", "imports", model.Name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted ImportReceipt
	if err := json.Unmarshal(body, &persisted); err != nil || persisted.VariantLineage == nil || persisted.VariantLineage.RightsReceiptRef != rightsPath {
		t.Fatalf("persisted derivative lineage: %+v err=%v", persisted, err)
	}
	if admitter.request.FloorBytes != 0 {
		t.Fatalf("import disk job named its own floor instead of the host floor: %+v", admitter.request)
	}
	duplicate, err := ImportPinnedGGUF(context.Background(), source, data, &noAdmission{}, model, lineage, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("idempotent duplicate import: %v", err)
	}
	if duplicate.ImportReceiptSHA256 != receipt.ImportReceiptSHA256 || duplicate.ImportReceiptRef != receipt.ImportReceiptRef || duplicate.ImportedAt != receipt.ImportedAt {
		t.Fatalf("duplicate import rewrote immutable receipt: first=%+v duplicate=%+v", receipt, duplicate)
	}
}

func TestVariantImportRefusesChangedRightsOrTransformReceipt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "receipt.json")
	if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	lineage := VariantLineage{SourceModelID: "base", SourceArtifactSHA256: strings.Repeat("a", 64), RightsReceiptRef: path, RightsReceiptSHA256: strings.Repeat("0", 64), ArtifactReceiptRef: path, ArtifactReceiptSHA256: strings.Repeat("0", 64)}
	model := modelruntime.ModelRecord{Name: "candidate", ServedID: "candidate", Path: filepath.Join(t.TempDir(), "candidate.gguf"), SHA256: strings.Repeat("a", 64), SizeBytes: 1}
	if err := validateVariantLineage(lineage, filepath.Join(t.TempDir(), "candidate.gguf"), model); err == nil || !strings.Contains(err.Error(), "rights receipt SHA-256 mismatch") {
		t.Fatalf("changed rights receipt error=%v", err)
	}
}

func TestVariantImportCLIRejectsTraversalBeforeCreatingDataPaths(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "not-created")
	env := func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return dataDir
		}
		return ""
	}
	err := runImportPinned([]string{"--file", "fixture.gguf", "--model-id", "a/../../escape"}, env, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "safe path components") {
		t.Fatalf("unsafe model ID error=%v", err)
	}
	if _, err := os.Stat(dataDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsafe ID created resource data path: %v", err)
	}
}

func TestCopyVerifiedRefusesInterruptedAndMutatedArtifacts(t *testing.T) {
	input := []byte("exact GGUF fixture")
	digest := sha256.Sum256(input)
	want := hex.EncodeToString(digest[:])
	var got bytes.Buffer
	written, err := copyVerified(&got, bytes.NewReader(input), sha256.New(), int64(len(input)), want)
	if err != nil || written != int64(len(input)) || !bytes.Equal(got.Bytes(), input) {
		t.Fatalf("valid copy: bytes=%d err=%v", written, err)
	}
	got.Reset()
	broken := &interruptingReader{}
	written, err = copyVerified(&got, broken, sha256.New(), int64(len(input)), want)
	if err == nil || written == 0 {
		t.Fatalf("interrupted copy accepted: bytes=%d err=%v", written, err)
	}
	got.Reset()
	changed := []byte("mutated GGUF fixture")
	written, err = copyVerified(&got, bytes.NewReader(changed), sha256.New(), int64(len(changed)), want)
	if err == nil || written != int64(len(changed)) || !strings.Contains(err.Error(), "digest changed") {
		t.Fatalf("mutated copy accepted: bytes=%d err=%v", written, err)
	}
}

type interruptingReader struct{ sent bool }

func (r *interruptingReader) Read(p []byte) (int, error) {
	if r.sent {
		return 0, errors.New("injected source interruption")
	}
	r.sent = true
	return copy(p, []byte("partial")), nil
}

type successfulAdmitter struct{ request capacity.DiskJobRequest }

func (a *successfulAdmitter) ReserveDiskJob(_ context.Context, req capacity.DiskJobRequest) (capacity.DiskJobLease, error) {
	a.request = req
	return &successfulLease{receipt: capacity.DiskJobReceipt{ID: "disk-job", OwnerID: req.OwnerID, JobID: req.JobID, Status: "active"}}, nil
}

type successfulLease struct{ receipt capacity.DiskJobReceipt }

func (l *successfulLease) Heartbeat(context.Context) error { return nil }
func (l *successfulLease) Observe(context.Context) (capacity.DiskJobHeadroom, error) {
	return capacity.DiskJobHeadroom{Status: "active", Filesystems: []capacity.DiskJobHeadroomFilesystem{{CurrentFreeBytes: 200 << 30, FloorBytes: 120 << 30}}}, nil
}
func (l *successfulLease) Extend(context.Context, []capacity.DiskJobPath) (capacity.DiskJobReceipt, error) {
	return l.receipt, nil
}
func (l *successfulLease) SamplePath(_ context.Context, path string, bytes, peak int64) (capacity.DiskJobReceipt, error) {
	l.receipt.Paths = []capacity.DiskJobPathReceipt{{Path: path, Role: "pinned-gguf-model-import", PeakBytes: peak, Samples: []capacity.DiskJobPathSample{{Path: path, Bytes: bytes, DeltaBytes: bytes, ReservedPeakBytes: peak}}}}
	return l.receipt, nil
}
func (l *successfulLease) Complete(context.Context) (capacity.DiskJobReceipt, error) {
	l.receipt.Status = "completed"
	return l.receipt, nil
}
func (l *successfulLease) Release(context.Context) error        { l.receipt.Status = "released"; return nil }
func (l *successfulLease) Reservation() capacity.DiskJobReceipt { return l.receipt }
