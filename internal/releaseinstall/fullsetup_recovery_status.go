package releaseinstall

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/config"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

const (
	// FullSetupRecoveryStateNone means no transition is pending and no retained
	// signed generation is recorded for rollback review.
	FullSetupRecoveryStateNone = "none"
	// FullSetupRecoveryStateRetained means a retained owned signed generation is
	// recorded and its private evidence is readable for rollback review.
	FullSetupRecoveryStateRetained = "retained"
	// FullSetupRecoveryStatePending means a full setup upgrade or rollback
	// transition is pending and requires recovery. RollbackAvailable reports
	// whether a retained predecessor is also readable for rollback review.
	FullSetupRecoveryStatePending = "pending"
	// FullSetupRecoveryStateProblem means recovery evidence is unreadable or a
	// recorded retained generation is unavailable. No availability is implied.
	FullSetupRecoveryStateProblem = "problem"

	FullSetupRecoveryProblemTransitionRecordUnreadable  = "transition-record-unreadable"
	FullSetupRecoveryProblemTransitionHistoryUnreadable = "transition-history-unreadable"
	FullSetupRecoveryProblemRetainedUnavailable         = "retained-generation-unavailable"
	FullSetupRecoveryProblemRetainedUnreadable          = "retained-generation-unreadable"
)

// FullSetupRecoveryStatus is the lightweight, read-only projection of the
// current account's pending transition and retained predecessor evidence. It
// never performs a full rollback review or mutation; ReviewFullSetupRollback
// independently validates the evidence before any confirmation.
type FullSetupRecoveryStatus struct {
	SchemaVersion     int    `json:"schema_version"`
	State             string `json:"state"`
	Pending           bool   `json:"pending"`
	PendingOperation  string `json:"pending_operation,omitempty"`
	RollbackAvailable bool   `json:"rollback_available"`
	Problem           string `json:"problem,omitempty"`
}

// InspectFullSetupRecoveryStatus reads only the maintained transition marker,
// transition history record, and private retained generation metadata. It
// changes no files, runs no full rollback review and performs no hashing of
// retained generation files or signed proof re-authentication; full review
// remains mandatory and independently validates evidence. Unreadable evidence
// returns an explicit problem state with an accessible stable code and no raw
// paths. Only an invalid home or context cancellation returns an error.
func InspectFullSetupRecoveryStatus(ctx context.Context, home string) (FullSetupRecoveryStatus, error) {
	status := FullSetupRecoveryStatus{SchemaVersion: FullSetupTransitionSchemaVersion, State: FullSetupRecoveryStateNone}
	if err := ctx.Err(); err != nil {
		return status, err
	}
	home, err := normalizeFullSetupHome(home)
	if err != nil {
		return status, err
	}
	marker, markerErr := readFullSetupTransitionMarker(home)
	if markerErr != nil {
		status.State = FullSetupRecoveryStateProblem
		status.Problem = FullSetupRecoveryProblemTransitionRecordUnreadable
		return status, nil
	}
	if err := ctx.Err(); err != nil {
		return status, err
	}
	history, historyErr := readFullSetupTransitionRecord(home)
	if err := ctx.Err(); err != nil {
		return status, err
	}
	if marker != nil {
		status.Pending = true
		status.PendingOperation = marker.Operation
	}
	retainedManifest := ""
	switch {
	case marker != nil:
		retainedManifest = marker.Retained.ManifestSHA256
	case history != nil && history.RetainedManifestSHA256 != "":
		retainedManifest = history.RetainedManifestSHA256
	}
	problem := ""
	if historyErr != nil {
		problem = FullSetupRecoveryProblemTransitionHistoryUnreadable
	}
	available := false
	if retainedManifest != "" {
		ok, code := fullSetupRetainedGenerationForReview(home, retainedManifest)
		available = ok
		if !ok && problem == "" {
			problem = code
		}
	}
	if problem != "" {
		status.State = FullSetupRecoveryStateProblem
		status.Problem = problem
		status.RollbackAvailable = false
		return status, nil
	}
	status.RollbackAvailable = available
	switch {
	case status.Pending:
		status.State = FullSetupRecoveryStatePending
	case status.RollbackAvailable:
		status.State = FullSetupRecoveryStateRetained
	}
	return status, nil
}

// fullSetupRetainedGenerationForReview checks only that the recorded retained
// generation directory and its private metadata are present and readable for
// the current target/profile. It does not hash retained files or re-verify the
// signed proof; that remains ReviewFullSetupRollback's job.
func fullSetupRetainedGenerationForReview(home, manifest string) (bool, string) {
	if !isHexSHA256(manifest) {
		return false, FullSetupRecoveryProblemRetainedUnreadable
	}
	dir := fullSetupGenerationDir(home, manifest)
	if err := checkRuntimePath(filepath.Dir(dir)); err != nil {
		return false, FullSetupRecoveryProblemRetainedUnreadable
	}
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, FullSetupRecoveryProblemRetainedUnavailable
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, FullSetupRecoveryProblemRetainedUnreadable
	}
	if err := config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}); err != nil {
		return false, FullSetupRecoveryProblemRetainedUnreadable
	}
	raw, err := readPrivateEvidenceFile(dir, fullSetupGenerationMetaName, fullSetupTransitionMaxRecordBytes)
	if err != nil {
		return false, FullSetupRecoveryProblemRetainedUnreadable
	}
	var record fullSetupGenerationRecord
	if err := json.Unmarshal(raw, &record); err != nil ||
		record.SchemaVersion != fullSetupGenerationSchemaVersion ||
		record.ManifestSHA256 != manifest ||
		record.Target != currentTarget() {
		return false, FullSetupRecoveryProblemRetainedUnreadable
	}
	profile, err := setupcontract.Resolve(record.Profile)
	if err != nil || profile.Name != record.Profile || profile.Name == setupcontract.ProfileMinimal {
		return false, FullSetupRecoveryProblemRetainedUnreadable
	}
	filesDir := filepath.Join(dir, fullSetupGenerationFilesName)
	filesInfo, err := os.Lstat(filesDir)
	if err != nil {
		return false, FullSetupRecoveryProblemRetainedUnreadable
	}
	if !filesInfo.IsDir() || filesInfo.Mode()&os.ModeSymlink != 0 {
		return false, FullSetupRecoveryProblemRetainedUnreadable
	}
	if err := config.VerifyPrivatePath(filesDir, filesInfo, config.PrivatePathPolicy{}); err != nil {
		return false, FullSetupRecoveryProblemRetainedUnreadable
	}
	return true, ""
}
