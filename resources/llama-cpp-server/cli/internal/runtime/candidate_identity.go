package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxCandidateReceiptBytes = 8 << 20

// CandidateIdentityRequest describes an already-loaded inactive candidate.
// It is evidence input only: building an envelope does not mutate activation,
// role policy, or any pointer file.
type CandidateIdentityRequest struct {
	RuntimeID             string     `json:"runtime_id"`
	RuntimePin            RuntimePin `json:"-"`
	ModelImportReceiptRef string     `json:"model_import_receipt_ref"`
	ModelReceiptRef       string     `json:"model_receipt_ref"`
	BuildReceiptRef       string     `json:"build_receipt_ref"`
	ProcessReceiptRef     string     `json:"process_receipt_ref"`
	Endpoint              string     `json:"endpoint"`
	Placement             string     `json:"placement"`
	Slots                 int        `json:"slots"`
	ContextTokens         int        `json:"context_tokens"`
	Lease                 Lease      `json:"-"`
}

// CandidateRuntimeIdentity matches LM23's owner-receipt publication contract.
// The optional admission fields preserve the lease lineage without affecting
// model eligibility or active/default selection.
type CandidateRuntimeIdentity struct {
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
}

// CandidateIdentityEnvelope is the exact outer reply shape consumed by LM23.
type CandidateIdentityEnvelope struct {
	RuntimeIdentity CandidateRuntimeIdentity `json:"runtime_identity"`
}

type candidateImportReceipt struct {
	Status         string      `json:"status"`
	ArtifactSHA256 string      `json:"artifact_sha256"`
	ArtifactBytes  int64       `json:"artifact_bytes"`
	ModelPath      string      `json:"model_path"`
	Model          ModelRecord `json:"model"`
	Active         bool        `json:"active_for_runtime"`
}

type candidateBuildReceipt struct {
	Status         string `json:"status"`
	SourceCommit   string `json:"source_commit"`
	RuntimeVersion string `json:"runtime_version"`
	BinarySHA256   string `json:"binary_sha256"`
}

type candidateProcessReceipt struct {
	ChildPID         int    `json:"child_pid"`
	ChildIncarnation string `json:"child_incarnation"`
	ExecutableSHA256 string `json:"executable_sha256"`
	ModelSHA256      string `json:"model_sha256"`
	ServedID         string `json:"served_id"`
	Endpoint         string `json:"endpoint"`
}

// BuildCandidateIdentityEnvelope verifies all pinned receipts and the loaded
// inactive model artifact, then emits candidate-scoped runtime identity. Model
// and model-import refs must be identical so this operation cannot accidentally
// describe the currently active model as the candidate.
func BuildCandidateIdentityEnvelope(req CandidateIdentityRequest, now time.Time) (CandidateIdentityEnvelope, error) {
	if strings.TrimSpace(req.RuntimeID) == "" || strings.TrimSpace(req.RuntimeID) != req.RuntimeID {
		return CandidateIdentityEnvelope{}, errors.New("runtime ID is required")
	}
	if err := req.RuntimePin.Validate(); err != nil {
		return CandidateIdentityEnvelope{}, fmt.Errorf("validate runtime pin: %w", err)
	}
	if req.RuntimePin.SourceCommit == "" || req.RuntimePin.Version == "" {
		return CandidateIdentityEnvelope{}, errors.New("runtime source commit and version are required")
	}
	if err := req.Lease.Validate(now); err != nil {
		return CandidateIdentityEnvelope{}, err
	}
	if req.ModelReceiptRef != req.ModelImportReceiptRef || !canonicalCandidateRef(req.ModelReceiptRef) {
		return CandidateIdentityEnvelope{}, errors.New("candidate model and model-import receipt references must be the same canonical absolute path")
	}
	if req.Slots != 1 || req.ContextTokens <= 0 {
		return CandidateIdentityEnvelope{}, errors.New("candidate runtime requires exactly one slot and a positive context size")
	}
	if req.Placement != "cpu" && req.Placement != "gpu" {
		return CandidateIdentityEnvelope{}, errors.New("candidate runtime placement must be cpu or gpu")
	}
	endpoint, err := loopbackEndpoint(req.Endpoint)
	if err != nil {
		return CandidateIdentityEnvelope{}, err
	}

	importBytes, importSHA, err := readCandidateReceipt(req.ModelImportReceiptRef)
	if err != nil {
		return CandidateIdentityEnvelope{}, fmt.Errorf("read candidate model-import receipt: %w", err)
	}
	var imported candidateImportReceipt
	if err := json.Unmarshal(importBytes, &imported); err != nil {
		return CandidateIdentityEnvelope{}, fmt.Errorf("decode candidate model-import receipt: %w", err)
	}
	if imported.Status != "ready" || imported.Active || imported.ArtifactSHA256 == "" || imported.ArtifactBytes <= 0 ||
		imported.Model.Name == "" || imported.Model.ServedID == "" || imported.Model.Name != imported.Model.ServedID || imported.Model.SHA256 != imported.ArtifactSHA256 ||
		imported.Model.SizeBytes != imported.ArtifactBytes || imported.ModelPath != imported.Model.Path || !canonicalCandidateRef(imported.Model.Path) {
		return CandidateIdentityEnvelope{}, errors.New("model-import receipt must identify a ready inactive candidate and its exact artifact")
	}
	if err := VerifyArtifact(imported.Model); err != nil {
		return CandidateIdentityEnvelope{}, fmt.Errorf("verify imported candidate artifact: %w", err)
	}
	if err := verifyExecutable(req.RuntimePin); err != nil {
		return CandidateIdentityEnvelope{}, err
	}

	buildBytes, buildSHA, err := readCandidateReceipt(req.BuildReceiptRef)
	if err != nil {
		return CandidateIdentityEnvelope{}, fmt.Errorf("read runtime build receipt: %w", err)
	}
	var build candidateBuildReceipt
	if err := json.Unmarshal(buildBytes, &build); err != nil {
		return CandidateIdentityEnvelope{}, fmt.Errorf("decode runtime build receipt: %w", err)
	}
	if build.Status != "ready" || build.SourceCommit != req.RuntimePin.SourceCommit || build.RuntimeVersion != req.RuntimePin.Version || build.BinarySHA256 != req.RuntimePin.ExecutableSHA256 {
		return CandidateIdentityEnvelope{}, errors.New("runtime build receipt does not match the pinned executable")
	}

	processBytes, processSHA, err := readCandidateReceipt(req.ProcessReceiptRef)
	if err != nil {
		return CandidateIdentityEnvelope{}, fmt.Errorf("read runtime process receipt: %w", err)
	}
	var process candidateProcessReceipt
	if err := json.Unmarshal(processBytes, &process); err != nil {
		return CandidateIdentityEnvelope{}, fmt.Errorf("decode runtime process receipt: %w", err)
	}
	if process.ChildPID <= 0 || strings.TrimSpace(process.ChildIncarnation) == "" ||
		process.ExecutableSHA256 != build.BinarySHA256 || process.ModelSHA256 != imported.ArtifactSHA256 ||
		process.ServedID != imported.Model.ServedID || process.Endpoint != req.Endpoint {
		return CandidateIdentityEnvelope{}, errors.New("runtime process receipt does not bind the candidate model, build, process, and endpoint")
	}
	if _, err := loopbackEndpoint(process.Endpoint); err != nil {
		return CandidateIdentityEnvelope{}, fmt.Errorf("process receipt endpoint: %w", err)
	}
	if err := req.Lease.Validate(time.Now().UTC()); err != nil {
		return CandidateIdentityEnvelope{}, fmt.Errorf("capacity lease expired while building candidate identity: %w", err)
	}

	identity := CandidateRuntimeIdentity{
		RuntimeID: req.RuntimeID, RuntimeCommit: build.SourceCommit, RuntimeSHA256: build.BinarySHA256,
		Model: imported.Model.Name, ArtifactSHA256: imported.ArtifactSHA256,
		ProcessIncarnation: process.ChildIncarnation, Endpoint: endpoint.String(), Placement: req.Placement,
		Slots: req.Slots, ContextTokens: req.ContextTokens, Ready: true,
		BuildReceiptRef: req.BuildReceiptRef, BuildReceiptSHA256: buildSHA,
		ProcessReceiptRef: req.ProcessReceiptRef, ProcessReceiptSHA256: processSHA,
		ModelReceiptRef: req.ModelReceiptRef, ModelReceiptSHA256: importSHA,
		ModelImportReceiptRef: req.ModelImportReceiptRef, ModelImportReceiptSHA256: importSHA,
		ReservationID: req.Lease.ReservationID, CapacityClaimID: req.Lease.ClaimID,
		CapacityRequestedBytes: req.Lease.RequestedBytes, CapacityAdmittedBytes: req.Lease.AdmittedBytes,
		LeaseExpiresAt: req.Lease.ExpiresAt,
	}
	return CandidateIdentityEnvelope{RuntimeIdentity: identity}, nil
}

func canonicalCandidateRef(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path
}

func readCandidateReceipt(path string) ([]byte, string, error) {
	if !canonicalCandidateRef(path) {
		return nil, "", errors.New("receipt reference must be a canonical absolute path")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > maxCandidateReceiptBytes {
		return nil, "", errors.New("receipt must be a bounded regular non-symlink file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, "", errors.New("receipt changed while opening")
	}
	body, err := io.ReadAll(io.LimitReader(f, maxCandidateReceiptBytes+1))
	if err != nil || len(body) > maxCandidateReceiptBytes {
		return nil, "", errors.New("receipt read failed or exceeded the size limit")
	}
	named, err := os.Lstat(path)
	if err != nil || !os.SameFile(opened, named) || named.Mode()&os.ModeSymlink != 0 {
		return nil, "", errors.New("receipt changed while reading")
	}
	digest := sha256.Sum256(body)
	return body, hex.EncodeToString(digest[:]), nil
}
