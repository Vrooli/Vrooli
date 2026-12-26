package variantjobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const maxOwnerReceiptBytes = 8 << 20

// PublishOwnerReceipts joins LM21's immutable import/runtime receipts to a
// durable variant-job state. If publication persistence succeeds but the
// published-state CAS fails or the caller stops, a retry completes the second
// step without rewriting the first receipt.
func PublishOwnerReceipts(ctx context.Context, store *FileStore, jobID, importReceiptPath, identityPath string, now time.Time) (Record, error) {
	if store == nil {
		return Record{}, errors.New("variant job store is required")
	}
	record, err := store.Load(ctx, jobID)
	if err != nil {
		return Record{}, err
	}
	_, importSHA, err := ReadPinnedReceipt(importReceiptPath)
	if err != nil {
		return record, fmt.Errorf("verify candidate import receipt: %w", err)
	}
	_, identitySHA, err := ReadPinnedReceipt(identityPath)
	if err != nil {
		return record, fmt.Errorf("verify runtime identity receipt: %w", err)
	}
	if record.State == StatePublished {
		if record.Publication == nil || record.Publication.ImportReceiptRef != importReceiptPath || record.Publication.ImportReceiptSHA256 != importSHA || record.Publication.RuntimeIdentityRef != identityPath || record.Publication.RuntimeIdentitySHA != identitySHA {
			return record, errors.New("job is already published against different owner receipts")
		}
		return record, nil
	}
	if record.State != StateVerified {
		return record, fmt.Errorf("job state %q cannot publish owner receipts", record.State)
	}
	if record.Publication == nil {
		published, err := PublicationFromOwnerReceipts(record, importReceiptPath, identityPath, now)
		if err != nil {
			return record, err
		}
		if err := store.CompareAndSwap(ctx, record.Version, published); err != nil {
			return record, err
		}
		record = published
	} else if record.Publication.ImportReceiptRef != importReceiptPath || record.Publication.ImportReceiptSHA256 != importSHA || record.Publication.RuntimeIdentityRef != identityPath || record.Publication.RuntimeIdentitySHA != identitySHA {
		return record, errors.New("verified job already has a publication for different owner receipts")
	}
	next, err := record.Advance(StatePublished, "owner-import-and-runtime-identity-verified", identityPath, identitySHA, now)
	if err != nil {
		return record, err
	}
	if err := store.CompareAndSwap(ctx, record.Version, next); err != nil {
		return record, err
	}
	return next, nil
}

type ownerImportReceipt struct {
	Status         string `json:"status"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	ArtifactBytes  int64  `json:"artifact_bytes"`
	ModelPath      string `json:"model_path"`
	Model          struct {
		Name      string `json:"name"`
		ServedID  string `json:"served_id"`
		Path      string `json:"path"`
		SHA256    string `json:"sha256"`
		SizeBytes int64  `json:"size_bytes"`
		Rights    struct {
			License     string `json:"license"`
			EvidenceURL string `json:"evidence_url"`
			EvidenceRev string `json:"evidence_revision"`
			ObservedAt  string `json:"observed_at"`
			Notes       string `json:"notes"`
		} `json:"rights"`
	} `json:"model"`
	DiskJob struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"disk_job"`
	VariantLineage struct {
		SourceModelID         string `json:"source_model_id"`
		SourceArtifactSHA256  string `json:"source_artifact_sha256"`
		RightsReceiptRef      string `json:"rights_receipt_ref"`
		RightsReceiptSHA256   string `json:"rights_receipt_sha256"`
		ArtifactReceiptRef    string `json:"artifact_receipt_ref"`
		ArtifactReceiptSHA256 string `json:"artifact_receipt_sha256"`
	} `json:"variant_lineage"`
	ActiveForRuntime    bool   `json:"active_for_runtime"`
	ImportReceiptRef    string `json:"import_receipt_ref"`
	ImportReceiptSHA256 string `json:"import_receipt_sha256"`
}

type ownerRuntimeIdentityReply struct {
	RuntimeIdentity struct {
		RuntimeID                string    `json:"runtime_id"`
		RuntimeCommit            string    `json:"runtime_commit"`
		RuntimeSHA256            string    `json:"runtime_sha256"`
		Model                    string    `json:"model"`
		ArtifactSHA256           string    `json:"artifact_sha256"`
		ProcessIncarnation       string    `json:"process_incarnation"`
		Endpoint                 string    `json:"endpoint"`
		Placement                string    `json:"placement"`
		Slots                    int       `json:"slots"`
		ContextTokens            int       `json:"context_tokens"`
		Ready                    bool      `json:"ready"`
		BuildReceiptRef          string    `json:"build_receipt_ref"`
		BuildReceiptSHA256       string    `json:"build_receipt_sha256"`
		ProcessReceiptRef        string    `json:"process_receipt_ref"`
		ProcessReceiptSHA256     string    `json:"process_receipt_sha256"`
		ModelReceiptRef          string    `json:"model_receipt_ref"`
		ModelReceiptSHA256       string    `json:"model_receipt_sha256"`
		ModelImportReceiptRef    string    `json:"model_import_receipt_ref"`
		ModelImportReceiptSHA256 string    `json:"model_import_receipt_sha256"`
		ReservationID            string    `json:"reservation_id"`
		CapacityClaimID          string    `json:"capacity_claim_id"`
		CapacityRequestedBytes   int64     `json:"capacity_requested_bytes"`
		CapacityAdmittedBytes    int64     `json:"capacity_admitted_bytes"`
		LeaseExpiresAt           time.Time `json:"lease_expires_at"`
	} `json:"runtime_identity"`
}

// PublicationFromOwnerReceipts verifies the managed importer and runtime
// identity files against the pinned plan and final transform receipt, then
// records the candidate publication. It does not change the state to published;
// the caller must append a separate state-transition receipt after publication
// reconciliation with the runtime owner.
func PublicationFromOwnerReceipts(record Record, importReceiptPath, identityPath string, now time.Time) (Record, error) {
	if record.State != StateVerified || len(record.Completed) != len(record.Plan.Steps) {
		return record, errors.New("owner publication receipts require a verified variant with every planned step committed")
	}
	for _, pin := range []struct{ ref, sha string }{
		{record.Plan.BaseRightsRef, record.Plan.BaseRightsSHA},
		{record.Plan.Dataset.RightsRef, record.Plan.Dataset.RightsSHA256},
	} {
		if _, got, err := ReadPinnedReceipt(pin.ref); err != nil || got != pin.sha {
			return record, errors.New("pinned base or training-dataset rights receipt is missing or changed")
		}
	}
	if record.Plan.Distillation != nil {
		if _, got, err := ReadPinnedReceipt(record.Plan.Distillation.TeacherRightsRef); err != nil || got != record.Plan.Distillation.TeacherRightsSHA {
			return record, errors.New("pinned distillation-teacher rights receipt is missing or changed")
		}
	}
	importBytes, importSHA, err := ReadPinnedReceipt(importReceiptPath)
	if err != nil {
		return record, fmt.Errorf("read managed import receipt: %w", err)
	}
	var imported ownerImportReceipt
	if err := json.Unmarshal(importBytes, &imported); err != nil {
		return record, fmt.Errorf("decode managed import receipt: %w", err)
	}
	last := record.Completed[len(record.Completed)-1]
	artifactSHA, err := ArtifactDigest(last.Output)
	if err != nil {
		return record, fmt.Errorf("identify final transform artifact: %w", err)
	}
	if !strings.EqualFold(last.Output.Format, "gguf") || len(last.Output.Files) != 1 {
		return record, errors.New("managed candidate import requires exactly one final GGUF artifact file")
	}
	stepBytes, stepSHA, err := ReadPinnedReceipt(last.ReceiptRef)
	if err != nil || stepSHA != last.ReceiptSHA256 {
		return record, errors.New("final transform receipt file does not match its ledger digest")
	}
	var stepReceipt struct {
		Output struct {
			Source       string `json:"source"`
			Revision     string `json:"revision"`
			Format       string `json:"format"`
			Architecture string `json:"architecture"`
			Files        []struct {
				Path   string `json:"path"`
				SHA256 string `json:"sha256"`
				Bytes  int64  `json:"bytes"`
			} `json:"files"`
		} `json:"output"`
	}
	if err := json.Unmarshal(stepBytes, &stepReceipt); err != nil || stepReceipt.Output.Source != last.Output.Source || stepReceipt.Output.Revision != last.Output.Revision || stepReceipt.Output.Format != last.Output.Format || stepReceipt.Output.Architecture != last.Output.Architecture || len(stepReceipt.Output.Files) != len(last.Output.Files) {
		return record, errors.New("final transform receipt body does not match the committed output source, revision, format, architecture and file count")
	}
	for _, file := range last.Output.Files {
		found := false
		for _, receiptFile := range stepReceipt.Output.Files {
			if receiptFile.Path == file.Path && receiptFile.SHA256 == file.SHA256 && receiptFile.Bytes == file.Bytes {
				found = true
				break
			}
		}
		if !found {
			return record, errors.New("final transform receipt file pins do not match the committed output artifact")
		}
	}
	stagedSHA, stagedBytes, err := hashArtifactFile(record.Plan.ArtifactPath)
	if err != nil || stagedSHA != artifactSHA || stagedBytes != artifactBytes(last.Output) {
		return record, errors.New("admitted staged artifact path does not contain the exact final transform output")
	}
	rightsBytes, rightsSHA, rightsErr := ReadPinnedReceipt(record.Plan.RightsRef)
	if rightsErr != nil || rightsSHA != record.Plan.RightsRefSHA {
		return record, errors.New("candidate rights receipt file does not match its plan digest")
	}
	var rights struct {
		License          string `json:"license"`
		EvidenceURL      string `json:"evidence_url"`
		EvidenceRevision string `json:"evidence_revision"`
		ObservedAt       string `json:"observed_at"`
		Notes            string `json:"notes"`
	}
	if err := json.Unmarshal(rightsBytes, &rights); err != nil || rights.License != imported.Model.Rights.License || rights.EvidenceURL != imported.Model.Rights.EvidenceURL || rights.EvidenceRevision != imported.Model.Rights.EvidenceRev || rights.ObservedAt != imported.Model.Rights.ObservedAt || rights.Notes != imported.Model.Rights.Notes {
		return record, errors.New("managed import model rights facts do not match the pinned rights receipt")
	}
	if imported.Status != "ready" || imported.ActiveForRuntime || imported.ArtifactSHA256 != artifactSHA || imported.ArtifactBytes != artifactBytes(last.Output) || imported.Model.Name != record.Plan.VariantModelID || imported.Model.ServedID != record.Plan.VariantModelID || imported.Model.SHA256 != artifactSHA || imported.Model.SizeBytes != imported.ArtifactBytes || !canonicalAbsRef(imported.ModelPath) || imported.ModelPath != imported.Model.Path || imported.DiskJob.ID == "" || imported.DiskJob.Status != "completed" || imported.VariantLineage.SourceModelID != record.Plan.BaseModelID || imported.VariantLineage.SourceArtifactSHA256 != artifactDigest(record.Plan.Base) || imported.VariantLineage.RightsReceiptRef != record.Plan.RightsRef || imported.VariantLineage.RightsReceiptSHA256 != record.Plan.RightsRefSHA || imported.VariantLineage.ArtifactReceiptRef != last.ReceiptRef || imported.VariantLineage.ArtifactReceiptSHA256 != last.ReceiptSHA256 {
		return record, errors.New("managed import receipt does not match the pinned base, candidate, artifact, rights and transform lineage")
	}
	identityBytes, identitySHA, err := ReadPinnedReceipt(identityPath)
	if err != nil {
		return record, fmt.Errorf("read runtime identity receipt: %w", err)
	}
	var identity ownerRuntimeIdentityReply
	if err := json.Unmarshal(identityBytes, &identity); err != nil {
		return record, fmt.Errorf("decode runtime identity receipt: %w", err)
	}
	id := identity.RuntimeIdentity
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !id.Ready || id.Model != record.Plan.VariantModelID || id.ArtifactSHA256 != artifactSHA || id.ModelImportReceiptRef != importReceiptPath || id.ModelImportReceiptSHA256 != importSHA {
		return record, errors.New("runtime identity is not ready for this exact candidate and managed import receipt")
	}
	if !canonicalAbsRef(id.ModelReceiptRef) || !validDigest(id.ModelReceiptSHA256) {
		return record, errors.New("runtime identity lacks a canonical model-receipt path and SHA-256")
	}
	modelReceiptBytes, gotModelReceiptSHA, err := ReadPinnedReceipt(id.ModelReceiptRef)
	if err != nil || gotModelReceiptSHA != id.ModelReceiptSHA256 {
		return record, errors.New("runtime model receipt file does not match its identity digest")
	}
	if id.ModelReceiptRef == importReceiptPath {
		if id.ModelReceiptSHA256 != importSHA {
			return record, errors.New("candidate-scoped runtime identity has a different immutable model receipt")
		}
	} else {
		var activeModel ownerImportReceipt
		if err := json.Unmarshal(modelReceiptBytes, &activeModel); err != nil || !activeModel.ActiveForRuntime || activeModel.Status != "ready" || activeModel.Model.Name != record.Plan.VariantModelID || activeModel.Model.ServedID != record.Plan.VariantModelID || activeModel.Model.SHA256 != artifactSHA || activeModel.Model.SizeBytes != artifactBytes(last.Output) || activeModel.Model.Rights != imported.Model.Rights || activeModel.ModelPath != activeModel.Model.Path || activeModel.Model.Path != imported.Model.Path || activeModel.ImportReceiptRef != importReceiptPath || activeModel.ImportReceiptSHA256 != importSHA || activeModel.VariantLineage.SourceModelID != imported.VariantLineage.SourceModelID || activeModel.VariantLineage.SourceArtifactSHA256 != imported.VariantLineage.SourceArtifactSHA256 || activeModel.VariantLineage.RightsReceiptRef != imported.VariantLineage.RightsReceiptRef || activeModel.VariantLineage.RightsReceiptSHA256 != imported.VariantLineage.RightsReceiptSHA256 || activeModel.VariantLineage.ArtifactReceiptRef != imported.VariantLineage.ArtifactReceiptRef || activeModel.VariantLineage.ArtifactReceiptSHA256 != imported.VariantLineage.ArtifactReceiptSHA256 {
			return record, errors.New("runtime model receipt does not prove active selection of the exact imported candidate")
		}
	}
	var matched *RuntimePin
	for i := range record.Plan.Runtimes {
		pin := &record.Plan.Runtimes[i]
		if pin.Name == id.RuntimeID && pin.Revision == id.RuntimeCommit && pin.BinarySHA256 == id.RuntimeSHA256 && strings.EqualFold(pin.Format, "gguf") && pin.ModelDigestKind == "artifact_sha256" {
			matched = pin
			break
		}
	}
	if matched == nil {
		return record, errors.New("runtime identity does not match a pinned GGUF artifact-digest runtime target")
	}
	buildRef, buildSHA := "", ""
	processRef, processSHA := "", ""
	if id.BuildReceiptRef != "" || id.BuildReceiptSHA256 != "" {
		if !canonicalAbsRef(id.BuildReceiptRef) || !validDigest(id.BuildReceiptSHA256) {
			return record, errors.New("runtime identity has an invalid build receipt reference")
		}
		buildBytes, got, err := ReadPinnedReceipt(id.BuildReceiptRef)
		if err != nil || got != id.BuildReceiptSHA256 {
			return record, errors.New("runtime build receipt file does not match its identity digest")
		}
		var build struct {
			Status         string `json:"status"`
			SourceCommit   string `json:"source_commit"`
			RuntimeVersion string `json:"runtime_version"`
			BinarySHA256   string `json:"binary_sha256"`
		}
		if err := json.Unmarshal(buildBytes, &build); err != nil || build.Status != "ready" || build.SourceCommit != id.RuntimeCommit || build.RuntimeVersion == "" || build.BinarySHA256 != id.RuntimeSHA256 {
			return record, errors.New("runtime build receipt does not bind its published source and executable identity")
		}
		buildRef, buildSHA = id.BuildReceiptRef, id.BuildReceiptSHA256
	}
	if id.ProcessReceiptRef != "" || id.ProcessReceiptSHA256 != "" {
		if !canonicalAbsRef(id.ProcessReceiptRef) || !validDigest(id.ProcessReceiptSHA256) {
			return record, errors.New("runtime identity has an invalid process receipt reference")
		}
		processBytes, got, err := ReadPinnedReceipt(id.ProcessReceiptRef)
		if err != nil || got != id.ProcessReceiptSHA256 {
			return record, errors.New("runtime process receipt file does not match its identity digest")
		}
		var process struct {
			ChildPID         int    `json:"child_pid"`
			ChildIncarnation string `json:"child_incarnation"`
			ExecutableSHA256 string `json:"executable_sha256"`
			ModelSHA256      string `json:"model_sha256"`
			ServedID         string `json:"served_id"`
			Endpoint         string `json:"endpoint"`
		}
		if err := json.Unmarshal(processBytes, &process); err != nil || process.ChildPID <= 0 || process.ChildIncarnation != id.ProcessIncarnation || process.ExecutableSHA256 != id.RuntimeSHA256 || process.ModelSHA256 != artifactSHA || process.ServedID != record.Plan.VariantModelID || process.Endpoint != id.Endpoint {
			return record, errors.New("runtime process receipt does not bind the observed candidate process, executable, model and endpoint")
		}
		processRef, processSHA = id.ProcessReceiptRef, id.ProcessReceiptSHA256
	}
	if !loopbackHTTP(id.Endpoint) || (id.Placement != "cpu" && id.Placement != "gpu") || id.Slots != 1 || id.ContextTokens <= 0 || strings.TrimSpace(id.ProcessIncarnation) == "" || strings.TrimSpace(id.ReservationID) == "" || strings.TrimSpace(id.CapacityClaimID) == "" || id.CapacityRequestedBytes <= 0 || id.CapacityAdmittedBytes < id.CapacityRequestedBytes || id.LeaseExpiresAt.IsZero() || !id.LeaseExpiresAt.After(now) {
		return record, errors.New("runtime identity is missing its bounded loopback, placement, process, slot or context evidence")
	}
	receipt := PublicationReceipt{
		SourceModelID: record.Plan.BaseModelID, SourceArtifactSHA256: artifactDigest(record.Plan.Base),
		VariantModelID: record.Plan.VariantModelID, ArtifactSHA256: artifactSHA, ArtifactBytes: artifactBytes(last.Output),
		ArtifactPath: record.Plan.ArtifactPath, ArtifactReceiptRef: last.ReceiptRef, ArtifactReceiptSHA: last.ReceiptSHA256,
		ImportStatus: imported.Status, RuntimeName: id.RuntimeID, RuntimeRevision: id.RuntimeCommit, RuntimeBinarySHA256: id.RuntimeSHA256,
		RuntimeFormat: matched.Format, RuntimeModelID: id.Model, RuntimeModelDigest: id.ArtifactSHA256,
		RuntimeIdentityRef: identityPath, RuntimeIdentitySHA: identitySHA,
		RuntimeModelImportReceiptRef: id.ModelImportReceiptRef, RuntimeModelImportReceiptSHA: id.ModelImportReceiptSHA256,
		RuntimeModelReceiptRef: id.ModelReceiptRef, RuntimeModelReceiptSHA: id.ModelReceiptSHA256,
		RuntimeReservationID: id.ReservationID, RuntimeCapacityClaimID: id.CapacityClaimID,
		RuntimeCapacityRequested: id.CapacityRequestedBytes, RuntimeCapacityAdmitted: id.CapacityAdmittedBytes, RuntimeCapacityLeaseExpires: id.LeaseExpiresAt,
		RuntimeBuildReceiptRef: buildRef, RuntimeBuildReceiptSHA: buildSHA, RuntimeProcessReceiptRef: processRef, RuntimeProcessReceiptSHA: processSHA,
		RightsRef: imported.VariantLineage.RightsReceiptRef, RightsRefSHA: imported.VariantLineage.RightsReceiptSHA256,
		DiskJobReceiptID: imported.DiskJob.ID, DiskJobStatus: imported.DiskJob.Status,
		ImportReceiptRef: importReceiptPath, ImportReceiptSHA256: importSHA,
	}
	return record.setPublished(receipt, now)
}

func artifactDigest(artifact ArtifactPin) string {
	digest, _ := ArtifactDigest(artifact)
	return digest
}

func ReadPinnedReceipt(path string) ([]byte, string, error) {
	if !canonicalAbsRef(path) {
		return nil, "", errors.New("receipt reference must be a canonical absolute path")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > maxOwnerReceiptBytes {
		return nil, "", errors.New("receipt must be a bounded regular non-symlink file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, "", err
	}
	named, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, opened) || !os.SameFile(opened, named) || named.Mode()&os.ModeSymlink != 0 {
		return nil, "", errors.New("receipt changed while opening")
	}
	body, err := io.ReadAll(io.LimitReader(f, maxOwnerReceiptBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) > maxOwnerReceiptBytes {
		return nil, "", errors.New("receipt exceeds the bounded size limit")
	}
	digest := sha256.Sum256(body)
	return body, hex.EncodeToString(digest[:]), nil
}

func hashArtifactFile(path string) (string, int64, error) {
	if !canonicalAbsRef(path) {
		return "", 0, errors.New("artifact path must be canonical and absolute")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", 0, errors.New("staged model artifact must be a regular non-symlink file")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Size() != info.Size() {
		return "", 0, errors.New("staged model artifact changed while opening")
	}
	h := sha256.New()
	bytes, err := io.Copy(h, f)
	if err != nil || bytes != info.Size() {
		return "", 0, errors.New("staged model artifact changed while hashing")
	}
	named, err := os.Lstat(path)
	if err != nil || !os.SameFile(opened, named) || named.Mode()&os.ModeSymlink != 0 {
		return "", 0, errors.New("staged model artifact changed while hashing")
	}
	return hex.EncodeToString(h.Sum(nil)), bytes, nil
}

func loopbackHTTP(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port < 1 || port > 65535 {
		return false
	}
	host := parsed.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
