package variantjobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/packages/capacity"
)

// StageRequirement is the exact upstream source object that a variant job
// needs. A source SHA may identify a file in a multi-file artifact; the
// artifact-level digest is not interchangeable with that file digest.
type StageRequirement struct {
	SourceID       string `json:"source_id"`
	SourceRevision string `json:"source_revision"`
	SourceSHA256   string `json:"source_sha256"`
	SourceBytes    int64  `json:"source_bytes"`
}

// VerifiedStage is normalized output from the LM7 owner verifier. The
// variant runner does not accept a proposed or user-authored receipt schema:
// the configured authority must be an owner integration that verifies the
// actual LM7 receipt/API and returns this bound result. No such integration is
// currently wired in this repository, so the production CLI has no authority
// and refuses before opening the job ledger or acquiring capacity.
type VerifiedStage struct {
	AuthorityID           string                  `json:"authority_id"`
	ContractVersion       string                  `json:"contract_version"`
	ReceiptRef            string                  `json:"receipt_ref"`
	ReceiptSHA256         string                  `json:"receipt_sha256"`
	Requirement           StageRequirement        `json:"requirement"`
	StagedPath            string                  `json:"staged_path"`
	StagedSHA256          string                  `json:"staged_sha256"`
	StagedBytes           int64                   `json:"staged_bytes"`
	DiskJob               capacity.DiskJobReceipt `json:"disk_job"`
	DiskJobPath           string                  `json:"disk_job_path"`
	PathPeakBytes         int64                   `json:"path_peak_bytes"`
	FinalMeasuredBytes    int64                   `json:"final_measured_bytes"`
	CleanupReceiptRef     string                  `json:"cleanup_receipt_ref"`
	CleanupReceiptSHA256  string                  `json:"cleanup_receipt_sha256"`
	RollbackReceiptRef    string                  `json:"rollback_receipt_ref"`
	RollbackReceiptSHA256 string                  `json:"rollback_receipt_sha256"`
}

// StageAuthority is implemented only by the supported LM7 owner adapter.
// `present` is an explicit runtime capability check; a fixture or data file
// cannot self-assert that the owner integration exists.
type StageAuthority interface {
	Present(context.Context) error
	Verify(context.Context, StageRequirement) (VerifiedStage, error)
}

var ErrLM7StageAuthorityUnavailable = errors.New("supported LM7 staged-input receipt/API is unavailable")

// UnsupportedStageAuthority is the deliberate production default until LM21
// integrates the exact LM7 contract. It performs no filesystem, capacity or
// process operation.
type UnsupportedStageAuthority struct{}

func (UnsupportedStageAuthority) Present(context.Context) error {
	return ErrLM7StageAuthorityUnavailable
}
func (UnsupportedStageAuthority) Verify(context.Context, StageRequirement) (VerifiedStage, error) {
	return VerifiedStage{}, ErrLM7StageAuthorityUnavailable
}

// VerifyStageEvidence applies a second independent integrity check after the
// owner adapter verifies its native receipt. It checks receipt bytes, source
// revision/hash, staged file bytes, completed DiskJob path samples, peak and
// final size measurements, and retained cleanup/rollback receipt references.
// The function alone cannot establish that a receipt was issued by LM7.
func VerifyStageEvidence(evidence VerifiedStage, requirement StageRequirement) error {
	if strings.TrimSpace(requirement.SourceID) == "" || !isImmutableRevision(requirement.SourceRevision) || !validDigest(requirement.SourceSHA256) || requirement.SourceBytes <= 0 {
		return errors.New("LM7 stage requirement must pin immutable source ID, revision, digest, and byte count")
	}
	if evidence.AuthorityID == "" || evidence.ContractVersion == "" {
		return errors.New("LM7 stage authority identity and supported contract version are required")
	}
	if evidence.Requirement != requirement {
		return errors.New("LM7 stage receipt source ID, revision, digest, or byte count differs from the plan")
	}
	if !canonicalAbsRef(evidence.ReceiptRef) || !validDigest(evidence.ReceiptSHA256) {
		return errors.New("LM7 stage receipt requires a canonical absolute reference and SHA-256")
	}
	if err := verifyReceiptDigest(evidence.ReceiptRef, evidence.ReceiptSHA256); err != nil {
		return fmt.Errorf("verify LM7 stage receipt bytes: %w", err)
	}
	if !canonicalAbsRef(evidence.StagedPath) || !validDigest(evidence.StagedSHA256) || evidence.StagedSHA256 != requirement.SourceSHA256 || evidence.StagedBytes != requirement.SourceBytes || evidence.StagedBytes <= 0 {
		return errors.New("LM7 staged path, digest, bytes, path peak, or final sample does not bind the source file")
	}
	if err := verifyFileDigest(evidence.StagedPath, requirement.SourceSHA256, requirement.SourceBytes); err != nil {
		return fmt.Errorf("verify LM7 staged file: %w", err)
	}
	job := evidence.DiskJob
	if job.ID == "" || job.OwnerID == "" || job.JobID == "" || job.Status != "completed" {
		return errors.New("LM7 stage receipt requires its completed owner DiskJob")
	}
	if !canonicalAbsRef(evidence.DiskJobPath) || evidence.PathPeakBytes <= 0 || evidence.FinalMeasuredBytes < evidence.StagedBytes || evidence.PathPeakBytes < evidence.FinalMeasuredBytes {
		return errors.New("LM7 stage DiskJob path peak and final sample do not cover the staged file")
	}
	diskInfo, err := os.Lstat(evidence.DiskJobPath)
	if err != nil || (!diskInfo.IsDir() && !diskInfo.Mode().IsRegular()) || diskInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("LM7 DiskJob sampled path must be an existing real file or directory")
	}
	if err := rejectSymlinkAncestors(evidence.DiskJobPath); err != nil {
		return fmt.Errorf("verify LM7 DiskJob sampled path ancestry: %w", err)
	}
	if (diskInfo.IsDir() && !pathWithin(evidence.DiskJobPath, evidence.StagedPath)) || (diskInfo.Mode().IsRegular() && evidence.DiskJobPath != evidence.StagedPath) {
		return errors.New("LM7 staged file is outside the DiskJob sampled path")
	}
	matched := 0
	for _, path := range job.Paths {
		if filepath.Clean(path.Path) != evidence.DiskJobPath {
			continue
		}
		if path.PeakBytes != evidence.PathPeakBytes || path.PeakBytes < evidence.FinalMeasuredBytes {
			return errors.New("LM7 DiskJob peak does not cover the exact staged path and source size")
		}
		for _, sample := range path.Samples {
			if filepath.Clean(sample.Path) == evidence.DiskJobPath && sample.Bytes == evidence.FinalMeasuredBytes && sample.ReservedPeakBytes == evidence.PathPeakBytes && !sample.ExceedsPeak {
				matched++
			}
		}
	}
	if matched == 0 {
		return errors.New("LM7 completed DiskJob has no final measured sample for the staged path")
	}
	if !canonicalAbsRef(evidence.CleanupReceiptRef) || !validDigest(evidence.CleanupReceiptSHA256) || !canonicalAbsRef(evidence.RollbackReceiptRef) || !validDigest(evidence.RollbackReceiptSHA256) || evidence.CleanupReceiptRef == evidence.RollbackReceiptRef {
		return errors.New("LM7 stage receipt must retain distinct absolute cleanup and rollback receipt references")
	}
	if err := verifyReceiptDigest(evidence.CleanupReceiptRef, evidence.CleanupReceiptSHA256); err != nil {
		return fmt.Errorf("verify LM7 cleanup receipt: %w", err)
	}
	if err := verifyReceiptDigest(evidence.RollbackReceiptRef, evidence.RollbackReceiptSHA256); err != nil {
		return fmt.Errorf("verify LM7 rollback receipt: %w", err)
	}
	return nil
}

func verifyReceiptDigest(path, expected string) error {
	got, _, err := hashNoFollow(path)
	if err != nil {
		return err
	}
	if got != expected {
		return errors.New("receipt SHA-256 differs from owner API result")
	}
	return nil
}

func verifyFileDigest(path, expected string, expectedBytes int64) error {
	got, bytes, err := hashNoFollow(path)
	if err != nil {
		return err
	}
	if got != expected || bytes != expectedBytes {
		return errors.New("file SHA-256 or byte count differs from pinned source")
	}
	return nil
}

func hashNoFollow(path string) (string, int64, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return "", 0, errors.New("path must be canonical absolute")
	}
	if err := rejectSymlinkAncestors(path); err != nil {
		return "", 0, err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", 0, errors.New("path must be a regular non-symlink file")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", 0, errors.New("file changed while opening")
	}
	hash := sha256.New()
	bytes, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	named, err := os.Lstat(path)
	if err != nil || !os.SameFile(opened, named) || named.Mode()&os.ModeSymlink != 0 {
		return "", 0, errors.New("file changed while reading")
	}
	return hex.EncodeToString(hash.Sum(nil)), bytes, nil
}

// rejectSymlinkAncestors closes the gap where Lstat on a final regular file
// follows a symlinked parent directory. Every existing path component is
// checked without following it; missing components are rejected as well.
func rejectSymlinkAncestors(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("path must be canonical absolute")
	}
	current := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(path, current), current) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return fmt.Errorf("path component %q is unavailable: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("path component %q is a symlink", current)
		}
	}
	return nil
}

var _ = strings.TrimSpace
