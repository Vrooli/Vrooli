package sessions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
)

const maxDesktopReceipts = 1024

// AppDataWrite applies one confirmed, control-lease-owned SQLite write (a
// single DML statement or a bounded atomic DDL/DML migration) below an
// application's declared storage roots. It requires a control lease and the
// explicit "act" operation grant, rejects observation-only leases and
// unconfirmed requests, durably records an outcome_unknown receipt before
// entering the native-effect boundary, rechecks admission and authority around
// the effect, and records the applied/failed outcome in the same receipt store
// as desktop actuation.
func (c *DesktopController) AppDataWrite(ctx context.Context, lease DesktopLease, command DesktopAppDataWriteCommand) (DesktopAppDataWriteResult, DesktopReceipt, error) {
	if !c.valid(lease) || !lease.Control || c.authority.Authorize(ctx, lease, "act") != nil {
		return DesktopAppDataWriteResult{}, DesktopReceipt{}, ErrDesktopAdmission
	}
	if !command.Confirmed {
		return DesktopAppDataWriteResult{}, DesktopReceipt{}, ErrDesktopConfirmationRequired
	}
	if command.ApplicationID == "" || len(command.ApplicationID) > 128 || command.Revision == "" || len(command.Revision) > 128 {
		return DesktopAppDataWriteResult{}, DesktopReceipt{}, ErrDesktopInvalidRequest
	}
	normalized, err := appdata.ValidateRelative(strings.TrimSpace(command.RelativePath))
	if err != nil || normalized == "" {
		return DesktopAppDataWriteResult{}, DesktopReceipt{}, ErrDesktopInvalidRequest
	}
	spec := appdata.WriteSpec{
		Statement: command.Statement, Statements: append([]string(nil), command.Statements...),
		ExpectedChanges: command.ExpectedChanges, MaxSnapshotBytes: command.MaxSnapshotBytes,
	}
	if err := spec.Validate(); err != nil {
		return DesktopAppDataWriteResult{}, DesktopReceipt{}, fmt.Errorf("%w: %v", ErrDesktopInvalidRequest, err)
	}
	writer, ok := c.native.(DesktopAppDataWriter)
	if !ok {
		return DesktopAppDataWriteResult{}, DesktopReceipt{}, ErrDesktopAdmission
	}
	digestPayload, err := json.Marshal(struct {
		ApplicationID    string   `json:"application_id"`
		Revision         string   `json:"revision"`
		RelativePath     string   `json:"path"`
		Statement        string   `json:"statement,omitempty"`
		Statements       []string `json:"statements,omitempty"`
		ExpectedChanges  *int64   `json:"expected_changes,omitempty"`
		MaxSnapshotBytes int64    `json:"max_snapshot_bytes,omitempty"`
	}{command.ApplicationID, command.Revision, normalized, spec.Statement, spec.Statements, spec.ExpectedChanges, spec.MaxSnapshotBytes})
	if err != nil {
		return DesktopAppDataWriteResult{}, DesktopReceipt{}, err
	}
	sum := sha256.Sum256(digestPayload)
	receipt := DesktopReceipt{CommandID: uuid.NewString(), Digest: hex.EncodeToString(sum[:]), Outcome: "outcome_unknown"}
	// Admission is durable before entering the native-effect boundary. A crash
	// or lost acknowledgement after this commit leaves an uncertain receipt that
	// is never silently treated as applied.
	if err := c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) || !lease.Control || c.authority.Authorize(ctx, lease, "act") != nil {
			return ErrDesktopAdmission
		}
		if len(s.Receipts) >= maxDesktopReceipts {
			return fmt.Errorf("session command limit reached")
		}
		if s.Receipts == nil {
			s.Receipts = make(map[string]DesktopReceipt)
		}
		s.Receipts[receipt.CommandID] = receipt
		return nil
	}); err != nil {
		return DesktopAppDataWriteResult{}, DesktopReceipt{}, err
	}
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	var result DesktopAppDataWriteResult
	var writeErr error
	updateErr := c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) || !lease.Control || c.authority.Authorize(ctx, lease, "act") != nil {
			return ErrDesktopAdmission
		}
		result, writeErr = writer.AppDataWrite(ctx, command.ApplicationID, command.Revision, normalized, spec, lease.Ref.SessionID)
		if !c.admitted(s, lease) || !lease.Control || c.authority.Authorize(ctx, lease, "act") != nil {
			receipt.Outcome = "outcome_unknown"
			s.Receipts[receipt.CommandID] = receipt
			if writeErr == nil {
				writeErr = ErrDesktopAdmission
			}
			return nil
		}
		if writeErr != nil {
			if errors.Is(writeErr, appdata.ErrUnexpectedChanges) || errors.Is(writeErr, appdata.ErrInvalidWriteStatement) || errors.Is(writeErr, appdata.ErrInvalidPath) || errors.Is(writeErr, appdata.ErrNotSQLite) || errors.Is(writeErr, appdata.ErrIntegrityCheckFailed) || errors.Is(writeErr, appdata.ErrWriteSnapshotTooLarge) || errors.Is(writeErr, appdata.ErrSnapshotTooLarge) || errors.Is(writeErr, appdata.ErrInvalidSnapshotLimit) {
				receipt.Outcome = "failed"
			} else {
				receipt.Outcome = "outcome_unknown"
			}
			s.Receipts[receipt.CommandID] = receipt
			return nil
		}
		if !validDesktopAppDataWriteResult(result) {
			receipt.Outcome = "outcome_unknown"
			s.Receipts[receipt.CommandID] = receipt
			writeErr = ErrDesktopAppDataWriteFailed
			return nil
		}
		receipt.Outcome = "applied"
		s.Receipts[receipt.CommandID] = receipt
		return nil
	})
	if updateErr != nil {
		receipt.Outcome = "outcome_unknown"
		return result, receipt, updateErr
	}
	if writeErr != nil {
		var public *DesktopPublicError
		if errors.As(writeErr, &public) || errors.Is(writeErr, ErrDesktopAdmission) {
			return result, receipt, writeErr
		}
		if errors.Is(writeErr, appdata.ErrUnexpectedChanges) {
			return result, receipt, &DesktopPublicError{Message: "app-data SQL write changed an unexpected number of rows", Cause: writeErr}
		}
		if errors.Is(writeErr, appdata.ErrIntegrityCheckFailed) {
			return result, receipt, &DesktopPublicError{Message: "app-data SQLite integrity check failed", Cause: writeErr}
		}
		if errors.Is(writeErr, appdata.ErrWriteSnapshotTooLarge) || errors.Is(writeErr, appdata.ErrSnapshotTooLarge) {
			return result, receipt, &DesktopPublicError{Message: ErrDesktopSnapshotTooLarge.Error(), Cause: ErrDesktopSnapshotTooLarge}
		}
		if result.BackupPath != "" && !result.Verified {
			return result, receipt, &DesktopPublicError{Message: fmt.Sprintf("desktop app-data write was not verified; backup path %s; inspect before retrying", result.BackupPath), Cause: writeErr}
		}
		return result, receipt, fmt.Errorf("%w: %v", ErrDesktopAppDataWriteFailed, writeErr)
	}
	return result, receipt, nil
}

func validDesktopAppDataWriteResult(result DesktopAppDataWriteResult) bool {
	if result.WriteAuthority != appdata.WriteAuthorityOnDevice {
		return false
	}
	if result.RowsAffected < 0 || result.BytesWritten == 0 || result.SnapshotBytes == 0 || result.BackupBytes == 0 || result.SnapshotLimitBytes == 0 || result.SnapshotChunks < 1 || !result.Verified {
		return false
	}
	for _, digest := range []string{result.SnapshotSHA256, result.BackupSHA256, result.WrittenSHA256} {
		if len(digest) != 64 {
			return false
		}
		if decoded, err := hex.DecodeString(digest); err != nil || len(decoded) != 32 {
			return false
		}
	}
	if result.Path == "" || len(result.Path) > 4096 || strings.ContainsRune(result.Path, 0) || !filepath.IsAbs(result.Path) || filepath.Clean(result.Path) != result.Path {
		return false
	}
	if result.BackupPath == "" || len(result.BackupPath) > 4096 || strings.ContainsRune(result.BackupPath, 0) || !filepath.IsAbs(result.BackupPath) || filepath.Clean(result.BackupPath) != result.BackupPath {
		return false
	}
	return true
}
