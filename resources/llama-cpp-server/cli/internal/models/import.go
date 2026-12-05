package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/packages/capacity"
	llamabuild "github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/build"
	modelruntime "github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/runtime"
)

const (
	ModelID      = "sensenova-loop-9b-q4_k_m"
	ModelSHA256  = "5528b06c41a92d0a2413e827ab08531be56b10f881606c6659361b5da507eeed"
	ModelBytes   = int64(5818631072)
	ModelFile    = "sensenova-loop-9b-q4_k_m.gguf"
	ModelLicense = "Apache-2.0"
	RightsSource = "https://huggingface.co/sensenova/SenseNova-Loop-9B-GGUF/tree/b489b15c1e359e6ad429566ab02067bc4b1b12b5"
)

type ImportReceipt struct {
	Status              string                   `json:"status"`
	SourcePath          string                   `json:"source_path"`
	ArtifactSHA256      string                   `json:"artifact_sha256"`
	ArtifactBytes       int64                    `json:"artifact_bytes"`
	ModelPath           string                   `json:"model_path"`
	Model               modelruntime.ModelRecord `json:"model"`
	DiskJob             capacity.DiskJobReceipt  `json:"disk_job"`
	ImportedAt          time.Time                `json:"imported_at"`
	VariantLineage      *VariantLineage          `json:"variant_lineage,omitempty"`
	ActiveForRuntime    bool                     `json:"active_for_runtime"`
	ImportReceiptRef    string                   `json:"import_receipt_ref,omitempty"`
	ImportReceiptSHA256 string                   `json:"import_receipt_sha256,omitempty"`
}

// VariantLineage binds an imported derivative to the LM23 transform output
// and rights evidence. Importing does not make a model eligible for a role.
type VariantLineage struct {
	SourceModelID         string `json:"source_model_id"`
	SourceArtifactSHA256  string `json:"source_artifact_sha256"`
	RightsReceiptRef      string `json:"rights_receipt_ref"`
	RightsReceiptSHA256   string `json:"rights_receipt_sha256"`
	ArtifactReceiptRef    string `json:"artifact_receipt_ref"`
	ArtifactReceiptSHA256 string `json:"artifact_receipt_sha256"`
}

type DiskAdmitter interface {
	ReserveDiskJob(context.Context, capacity.DiskJobRequest) (capacity.DiskJobLease, error)
}

func ImportGGUF(ctx context.Context, source, dataDir string, admitter DiskAdmitter, now time.Time) (ImportReceipt, error) {
	model := modelruntime.ModelRecord{Name: ModelID, ServedID: ModelID, Path: filepath.Join(dataDir, "models", ModelFile), SHA256: ModelSHA256, SizeBytes: ModelBytes,
		Rights: modelruntime.RightsMetadata{License: ModelLicense, EvidenceURL: RightsSource, EvidenceRev: "b489b15c1e359e6ad429566ab02067bc4b1b12b5", ObservedAt: "2026-11-24", Notes: "Stored for later production review; personal-local ranking is unaffected."}}
	return importGGUF(ctx, source, dataDir, admitter, model, nil, true, now)
}

func ImportPinnedGGUF(ctx context.Context, source, dataDir string, admitter DiskAdmitter, model modelruntime.ModelRecord, lineage VariantLineage, now time.Time) (ImportReceipt, error) {
	if err := validateVariantLineage(lineage, source, model); err != nil {
		return ImportReceipt{}, err
	}
	return importGGUF(ctx, source, dataDir, admitter, model, &lineage, false, now)
}

func importGGUF(ctx context.Context, source, dataDir string, admitter DiskAdmitter, model modelruntime.ModelRecord, lineage *VariantLineage, activate bool, now time.Time) (ImportReceipt, error) {
	receipt := ImportReceipt{Status: "preparing", SourcePath: source, ArtifactSHA256: model.SHA256, ArtifactBytes: model.SizeBytes, Model: model, VariantLineage: lineage}
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(source) == "" || strings.TrimSpace(dataDir) == "" || admitter == nil {
		return receipt, errors.New("source, resource data root, and shared disk admitter are required")
	}
	model.Path = filepath.Join(dataDir, "models", model.Name+".gguf")
	receipt.Model = model
	if err := model.Validate(); err != nil {
		return receipt, err
	}
	if model.SizeBytes <= 0 || model.SHA256 == "" {
		return receipt, errors.New("exact model byte length and SHA-256 are required")
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "runtime", "import-locks"), 0o700); err != nil {
		return receipt, fmt.Errorf("create managed import lock directory: %w", err)
	}
	lockName := fmt.Sprintf("%x.lock", sha256.Sum256([]byte(model.Name)))
	unlock, err := platform.AcquireFileLockContext(ctx, filepath.Join(dataDir, "runtime", "import-locks", lockName))
	if err != nil {
		return receipt, fmt.Errorf("lock managed model import %q: %w", model.Name, err)
	}
	defer unlock()
	source = filepath.Clean(source)
	info, err := os.Lstat(source)
	if err != nil {
		return receipt, fmt.Errorf("inspect LM7-staged GGUF: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() != model.SizeBytes {
		return receipt, errors.New("staged GGUF must be a regular file with the pinned byte length")
	}
	digest, err := fileSHA256(source)
	if err != nil {
		return receipt, err
	}
	if digest != model.SHA256 {
		return receipt, fmt.Errorf("staged GGUF digest mismatch: got %s", digest)
	}
	modelDir := filepath.Join(dataDir, "models")
	if err := os.MkdirAll(modelDir, 0o700); err != nil {
		return receipt, fmt.Errorf("create managed model directory: %w", err)
	}
	target := model.Path
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return receipt, fmt.Errorf("create managed model path: %w", err)
	}
	receipt.ModelPath = target
	if existing, err := os.Lstat(target); err == nil {
		if !existing.Mode().IsRegular() {
			return receipt, errors.New("existing managed model path is not a regular file")
		}
		if existing.Size() != model.SizeBytes {
			return receipt, errors.New("existing managed model has a different size; refusing overwrite")
		}
		got, err := fileSHA256(target)
		if err != nil || got != model.SHA256 {
			return receipt, errors.Join(errors.New("existing managed model differs from the pinned artifact; refusing overwrite"), err)
		}
		if existingReceipt, found, err := loadExistingImportReceipt(dataDir, receipt); err != nil {
			return receipt, err
		} else if found {
			if activate {
				if err := atomicJSON(filepath.Join(dataDir, "runtime", "active-model.json"), existingReceipt, 0o600); err != nil {
					return receipt, fmt.Errorf("restore active model pointer from immutable import receipt: %w", err)
				}
				active := "LLAMA_CPP_MODEL_PATH=" + target + "\nLLAMA_CPP_MODEL_ID=" + model.Name + "\nLLAMA_CPP_CONTEXT=4096\n"
				if err := atomicWrite(filepath.Join(dataDir, "active-model.env"), []byte(active), 0o600); err != nil {
					return receipt, fmt.Errorf("restore active model projection: %w", err)
				}
			}
			return existingReceipt, nil
		}
		return recordImported(receipt, dataDir, target, capacity.DiskJobReceipt{}, now, activate)
	} else if !os.IsNotExist(err) {
		return receipt, fmt.Errorf("inspect managed model target: %w", err)
	}
	lease, err := admitter.ReserveDiskJob(ctx, capacity.DiskJobRequest{
		OwnerID:    "resource-llama-cpp-server:model-import",
		JobID:      fmt.Sprintf("sensenova-%d", time.Now().UTC().UnixNano()),
		FloorBytes: 120 << 30,
		Paths:      []capacity.DiskJobPath{{Path: modelDir, Role: "pinned-gguf-model-import", PeakBytes: model.SizeBytes}},
	})
	if err != nil {
		return receipt, fmt.Errorf("shared disk admission refused model import: %w", err)
	}
	settled := false
	defer func() {
		if !settled {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			_ = lease.Release(cleanupCtx)
		}
	}()
	if err := lease.Heartbeat(ctx); err != nil {
		return receipt, fmt.Errorf("heartbeat model import disk job: %w", err)
	}
	tmp, err := os.CreateTemp(modelDir, ".sensenova-import-*.part")
	if err != nil {
		return receipt, fmt.Errorf("create model import staging file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return receipt, err
	}
	in, err := os.Open(source)
	if err != nil {
		_ = tmp.Close()
		return receipt, fmt.Errorf("open LM7-staged GGUF: %w", err)
	}
	h := sha256.New()
	_, copyErr := copyVerified(tmp, in, h, model.SizeBytes, model.SHA256)
	closeInErr := in.Close()
	if copyErr != nil {
		_ = tmp.Close()
		return receipt, errors.Join(fmt.Errorf("copy staged GGUF: %w", copyErr), closeInErr)
	}
	if closeInErr != nil {
		_ = tmp.Close()
		return receipt, fmt.Errorf("close staged GGUF source: %w", closeInErr)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return receipt, fmt.Errorf("sync staged model: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return receipt, fmt.Errorf("close staged model: %w", err)
	}
	if _, err := lease.SamplePath(ctx, modelDir, model.SizeBytes, model.SizeBytes); err != nil {
		return receipt, fmt.Errorf("record model import disk usage: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return receipt, fmt.Errorf("publish pinned model atomically: %w", err)
	}
	if err := syncDir(filepath.Dir(target)); err != nil {
		return receipt, fmt.Errorf("sync model directory: %w", err)
	}
	receipt.DiskJob, err = lease.Complete(ctx)
	if err != nil {
		return receipt, fmt.Errorf("complete model import disk job: %w", err)
	}
	settled = true
	return recordImported(receipt, dataDir, target, receipt.DiskJob, now, activate)
}

func loadExistingImportReceipt(dataDir string, requested ImportReceipt) (ImportReceipt, bool, error) {
	path := filepath.Join(dataDir, "runtime", "imports", requested.Model.Name+".json")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return ImportReceipt{}, false, nil
	}
	if err != nil {
		return ImportReceipt{}, false, fmt.Errorf("inspect existing immutable import receipt: %w", err)
	}
	if !info.Mode().IsRegular() {
		return ImportReceipt{}, false, errors.New("existing import receipt must be a regular non-symlink file")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return ImportReceipt{}, false, fmt.Errorf("read existing immutable import receipt: %w", err)
	}
	var existing ImportReceipt
	if err := json.Unmarshal(body, &existing); err != nil {
		return ImportReceipt{}, false, fmt.Errorf("decode existing immutable import receipt: %w", err)
	}
	if existing.Status != "ready" || existing.ActiveForRuntime != requested.ActiveForRuntime || existing.Model.Name != requested.Model.Name || existing.Model.SHA256 != requested.Model.SHA256 || existing.Model.SizeBytes != requested.Model.SizeBytes || existing.Model.Path != requested.Model.Path || !equalVariantLineage(existing.VariantLineage, requested.VariantLineage) {
		return ImportReceipt{}, false, errors.New("existing import receipt conflicts with requested model or lineage; refusing overwrite")
	}
	digest := sha256.Sum256(body)
	existing.ImportReceiptRef = path
	existing.ImportReceiptSHA256 = hex.EncodeToString(digest[:])
	return existing, true, nil
}

func equalVariantLineage(a, b *VariantLineage) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func copyVerified(dst io.Writer, src io.Reader, digest hash.Hash, expectedBytes int64, expectedSHA256 string) (int64, error) {
	if expectedBytes <= 0 || !validSHA256(expectedSHA256) {
		return 0, errors.New("expected staged artifact size and SHA-256 are required")
	}
	written, err := io.Copy(io.MultiWriter(dst, digest), io.LimitReader(src, expectedBytes+1))
	if err != nil {
		return written, fmt.Errorf("copy staged GGUF: %w", err)
	}
	if written != expectedBytes {
		return written, fmt.Errorf("staged GGUF byte length changed during import: got %d, want %d", written, expectedBytes)
	}
	if hex.EncodeToString(digest.Sum(nil)) != expectedSHA256 {
		return written, errors.New("staged GGUF digest changed during import")
	}
	return written, nil
}

func recordImported(receipt ImportReceipt, dataDir, target string, disk capacity.DiskJobReceipt, now time.Time, activate bool) (ImportReceipt, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	model := receipt.Model
	model.Path = target
	receipt.Model = model
	if err := modelruntime.VerifyArtifact(model); err != nil {
		return receipt, err
	}
	receipt.Model, receipt.DiskJob, receipt.Status, receipt.ImportedAt = model, disk, "ready", now.UTC()
	receipt.ActiveForRuntime = activate
	importPath := filepath.Join(dataDir, "runtime", "imports", model.Name+".json")
	if err := atomicJSON(importPath, receipt, 0o600); err != nil {
		return receipt, fmt.Errorf("persist managed model lineage receipt: %w", err)
	}
	receipt.ImportReceiptRef = importPath
	importDigest, err := fileSHA256(importPath)
	if err != nil {
		return receipt, fmt.Errorf("hash persisted import receipt: %w", err)
	}
	receipt.ImportReceiptSHA256 = importDigest
	if !activate {
		return receipt, nil
	}
	if err := atomicJSON(filepath.Join(dataDir, "runtime", "active-model.json"), receipt, 0o600); err != nil {
		return receipt, fmt.Errorf("project active managed model receipt: %w", err)
	}
	active := "LLAMA_CPP_MODEL_PATH=" + target + "\nLLAMA_CPP_MODEL_ID=" + model.Name + "\nLLAMA_CPP_CONTEXT=4096\n"
	if err := atomicWrite(filepath.Join(dataDir, "active-model.env"), []byte(active), 0o600); err != nil {
		return receipt, fmt.Errorf("project active managed model: %w", err)
	}
	return receipt, nil
}

func validateVariantLineage(lineage VariantLineage, source string, model modelruntime.ModelRecord) error {
	if modelruntime.ValidateModelID(lineage.SourceModelID) != nil || !validSHA256(lineage.SourceArtifactSHA256) {
		return errors.New("variant import requires the exact source model ID and artifact SHA-256")
	}
	for _, receipt := range []struct{ name, path, digest string }{
		{"rights", lineage.RightsReceiptRef, lineage.RightsReceiptSHA256},
		{"artifact", lineage.ArtifactReceiptRef, lineage.ArtifactReceiptSHA256},
	} {
		if !filepath.IsAbs(receipt.path) || filepath.Clean(receipt.path) != receipt.path || !validSHA256(receipt.digest) {
			return fmt.Errorf("variant import requires an exact %s receipt path and SHA-256", receipt.name)
		}
		info, err := os.Lstat(receipt.path)
		if err != nil {
			return fmt.Errorf("inspect variant %s receipt: %w", receipt.name, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("variant %s receipt must be a regular non-symlink file", receipt.name)
		}
		got, err := fileSHA256(receipt.path)
		if err != nil {
			return fmt.Errorf("hash variant %s receipt: %w", receipt.name, err)
		}
		if got != receipt.digest {
			return fmt.Errorf("variant %s receipt SHA-256 mismatch", receipt.name)
		}
	}
	var rights struct {
		License          string `json:"license"`
		EvidenceURL      string `json:"evidence_url"`
		EvidenceRevision string `json:"evidence_revision"`
		ObservedAt       string `json:"observed_at"`
		Notes            string `json:"notes"`
	}
	rightsBody, err := os.ReadFile(lineage.RightsReceiptRef)
	if err != nil {
		return fmt.Errorf("read LM23 rights facts receipt: %w", err)
	}
	if err := json.Unmarshal(rightsBody, &rights); err != nil {
		return fmt.Errorf("decode LM23 rights facts receipt: %w", err)
	}
	if rights.License != model.Rights.License || rights.EvidenceURL != model.Rights.EvidenceURL || rights.EvidenceRevision != model.Rights.EvidenceRev || rights.ObservedAt != model.Rights.ObservedAt || rights.Notes != model.Rights.Notes {
		return errors.New("candidate rights facts do not match the SHA-pinned rights receipt")
	}
	artifactBytes, err := os.ReadFile(lineage.ArtifactReceiptRef)
	if err != nil {
		return fmt.Errorf("read final transform artifact receipt: %w", err)
	}
	var artifact struct {
		Output struct {
			Format string `json:"format"`
			Files  []struct {
				Path   string `json:"path"`
				SHA256 string `json:"sha256"`
				Bytes  int64  `json:"bytes"`
			} `json:"files"`
		} `json:"output"`
	}
	if err := json.Unmarshal(artifactBytes, &artifact); err != nil {
		return fmt.Errorf("decode final transform artifact receipt: %w", err)
	}
	if strings.ToLower(artifact.Output.Format) != "gguf" || len(artifact.Output.Files) != 1 {
		return errors.New("LM23 final artifact receipt must identify exactly one GGUF file")
	}
	file := artifact.Output.Files[0]
	sourceAbs, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	if filepath.IsAbs(file.Path) || filepath.Clean(file.Path) != file.Path || strings.HasPrefix(file.Path, ".."+string(filepath.Separator)) {
		return errors.New("LM23 artifact output path must be canonical and relative")
	}
	if filepath.Base(file.Path) != filepath.Base(sourceAbs) || file.SHA256 != model.SHA256 || file.Bytes != model.SizeBytes {
		return errors.New("LM23 transform artifact receipt does not bind the staged candidate basename, digest and bytes")
	}
	return nil
}

func validSHA256(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && strings.ToLower(value) == value
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func atomicJSON(path string, value any, mode os.FileMode) error {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, append(body, '\n'), mode)
}

func atomicWrite(path string, body []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".llama-state-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(body); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// Commands exposes the model owner, not a raw llama-server import shortcut.
func Commands(getEnv func(string) string, stdout, stderr io.Writer) cliapp.SubcommandGroup {
	if getEnv == nil {
		getEnv = os.Getenv
	}
	return cliapp.SubcommandGroup{Name: "models", Description: "Inspect and import exact managed GGUF artifacts", Subcommands: []cliapp.Command{
		{Name: "resolve", Description: "Resolve a declared model for a coding role", Usage: "resource-llama-cpp-server models resolve --role code.local --json", Run: func(args []string) error {
			return runResolve(args, getEnv, stdout, stderr)
		}},
		{Name: "import-gguf", Description: "Import the pinned SenseNova GGUF from an LM7-staged path under shared disk admission", Usage: "resource-llama-cpp-server models import-gguf --file PATH", Run: func(args []string) error {
			return runImport(args, getEnv, stdout, stderr)
		}},
		{Name: "import-pinned-gguf", Description: "Import an exact LM23-published GGUF derivative with source, rights, and transform lineage; does not authorize role selection", Usage: "resource-llama-cpp-server models import-pinned-gguf --file PATH --model-id ID --sha256 HEX --bytes N --source-model-id ID --source-artifact-sha256 HEX --rights-ref PATH --rights-sha256 HEX --artifact-receipt-ref PATH --artifact-receipt-sha256 HEX", Run: func(args []string) error {
			return runImportPinned(args, getEnv, stdout, stderr)
		}},
	}}
}

func runImportPinned(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("models import-pinned-gguf", flag.ContinueOnError)
	fs.SetOutput(stderr)
	source := fs.String("file", "", "LM7-staged candidate GGUF path")
	modelID := fs.String("model-id", "", "immutable managed model ID from LM23 plan")
	modelSHA := fs.String("sha256", "", "exact candidate artifact digest")
	modelBytes := fs.Int64("bytes", 0, "exact candidate artifact bytes")
	license := fs.String("license", "", "recorded license fact; not a personal-local ranking score")
	rightsURL := fs.String("rights-url", "", "pinned rights evidence URL")
	rightsRevision := fs.String("rights-revision", "", "rights source revision")
	rightsObservedAt := fs.String("rights-observed-at", "", "UTC date rights facts were captured")
	rightsNotes := fs.String("rights-notes", "", "notes in the rights receipt")
	sourceModelID := fs.String("source-model-id", "", "exact base/source model identity")
	sourceModelSHA := fs.String("source-artifact-sha256", "", "exact base/source artifact digest")
	var rightsRef, rightsSHA string
	fs.StringVar(&rightsRef, "rights-ref", "", "LM23 rights receipt path")
	fs.StringVar(&rightsRef, "rights-receipt-ref", "", "alias for --rights-ref")
	fs.StringVar(&rightsSHA, "rights-sha256", "", "LM23 rights receipt digest")
	fs.StringVar(&rightsSHA, "rights-receipt-sha256", "", "alias for --rights-sha256")
	artifactRef := fs.String("artifact-receipt-ref", "", "LM23 final transform/publication artifact receipt path")
	artifactSHA := fs.String("artifact-receipt-sha256", "", "LM23 final transform/publication artifact receipt digest")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := modelruntime.ValidateModelID(*modelID); err != nil {
		return err
	}
	if fs.NArg() != 0 || *source == "" || *modelID == "" || *modelSHA == "" || *modelBytes <= 0 || *sourceModelID == "" || *sourceModelSHA == "" || rightsRef == "" || rightsSHA == "" || *artifactRef == "" || *artifactSHA == "" || *license == "" || *rightsURL == "" || *rightsRevision == "" || *rightsObservedAt == "" {
		return errors.New("file, exact model ID/digest/bytes, source identity, rights receipt, artifact receipt, and no positional args are required")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	if dataDir == "" {
		return errors.New("RESOURCE_DATA_DIR is required")
	}
	model := modelruntime.ModelRecord{Name: *modelID, ServedID: *modelID, Path: filepath.Join(dataDir, "models", *modelID+".gguf"), SHA256: *modelSHA, SizeBytes: *modelBytes,
		Rights: modelruntime.RightsMetadata{License: *license, EvidenceURL: *rightsURL, EvidenceRev: *rightsRevision, ObservedAt: *rightsObservedAt, Notes: *rightsNotes}}
	lineage := VariantLineage{SourceModelID: *sourceModelID, SourceArtifactSHA256: *sourceModelSHA, RightsReceiptRef: rightsRef, RightsReceiptSHA256: rightsSHA, ArtifactReceiptRef: *artifactRef, ArtifactReceiptSHA256: *artifactSHA}
	ctx := context.Background()
	broker, err := capacity.NewBroker(ctx, "")
	if err != nil {
		return fmt.Errorf("open shared capacity broker: %w", err)
	}
	defer broker.Close()
	receipt, err := ImportPinnedGGUF(ctx, *source, dataDir, broker, model, lineage, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(receipt)
}

func runResolve(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("models resolve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	role := fs.String("role", "", "coding role")
	asJSON := fs.Bool("json", false, "emit model identity JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *role != "code.local" || !*asJSON {
		return errors.New("only declared role code.local is supported; --json is required")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	if dataDir == "" {
		return errors.New("RESOURCE_DATA_DIR is required")
	}
	path := filepath.Join(dataDir, "models", ModelFile)
	model := modelruntime.ModelRecord{Name: ModelID, ServedID: ModelID, Path: path, SHA256: ModelSHA256, SizeBytes: ModelBytes,
		Rights: modelruntime.RightsMetadata{License: ModelLicense, EvidenceURL: RightsSource, EvidenceRev: "b489b15c1e359e6ad429566ab02067bc4b1b12b5", ObservedAt: "2026-11-24"}}
	if err := modelruntime.VerifyArtifact(model); err != nil {
		return fmt.Errorf("declared model is not prepared: %w", err)
	}
	port := strings.TrimSpace(getEnv("RESOURCE_PORT_HTTP"))
	if port == "" {
		port = "11435"
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return errors.New("RESOURCE_PORT_HTTP must be a valid TCP port")
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d", portNumber)
	var build llamabuild.Receipt
	buildBytes, err := os.ReadFile(filepath.Join(dataDir, "runtime", "active-build.json"))
	if err != nil {
		return fmt.Errorf("pinned llama.cpp runtime has not been built and admitted: %w", err)
	}
	if err := json.Unmarshal(buildBytes, &build); err != nil {
		return fmt.Errorf("decode active llama.cpp build receipt: %w", err)
	}
	if build.Status != "ready" || build.SourceCommit != llamabuild.SourceCommit || build.BinarySHA256 == "" || build.RuntimeVersion == "" {
		return errors.New("active llama.cpp runtime receipt does not match the pinned source build")
	}
	return json.NewEncoder(stdout).Encode(map[string]any{"role": *role, "model": ModelID, "endpoint": endpoint, "artifact_sha256": ModelSHA256, "artifact_bytes": ModelBytes, "license_affects_ranking": false, "slots": 1, "context_tokens": 4096, "runtime_commit": build.SourceCommit, "runtime_version": build.RuntimeVersion, "runtime_sha256": build.BinarySHA256})
}

func runImport(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("models import-gguf", flag.ContinueOnError)
	fs.SetOutput(stderr)
	source := fs.String("file", "", "LM7-staged GGUF source file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*source) == "" {
		return errors.New("--file is required; positional arguments are not accepted")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	if dataDir == "" {
		return errors.New("RESOURCE_DATA_DIR is required")
	}
	ctx := context.Background()
	broker, err := capacity.NewBroker(ctx, "")
	if err != nil {
		return fmt.Errorf("open shared capacity broker: %w", err)
	}
	defer broker.Close()
	receipt, err := ImportGGUF(ctx, *source, dataDir, broker, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(receipt)
}
