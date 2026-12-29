package managedhost

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/config"
)

const (
	enrollmentFile = "enrollment.json"
	pendingFile    = "pending.json"
	lockFile       = "operation.lock"
	maxRecordBytes = 128 << 10
)

type pendingRecord struct {
	SchemaVersion int     `json:"schema_version"`
	Request       Request `json:"request"`
	Plan          Plan    `json:"plan"`
}

func enrollmentPath(stateDir string) string { return filepath.Join(stateDir, enrollmentFile) }
func pendingPath(stateDir string) string    { return filepath.Join(stateDir, pendingFile) }

func readPrivateJSON(path string, into any) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxRecordBytes {
		return false, errors.New("managed host record has an invalid type or size")
	}
	if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
		return false, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if len(raw) > maxRecordBytes {
		return false, errors.New("managed host record exceeds its bound")
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return false, err
	}
	return true, nil
}

func writePrivateJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if len(raw) > maxRecordBytes {
		return errors.New("managed host record exceeds its bound")
	}
	return config.WritePrivateFileDurable(path, raw, 0o600, config.PrivatePathPolicy{})
}

func readEnrollment(stateDir string) (*Enrollment, bool, error) {
	var record Enrollment
	found, err := readPrivateJSON(enrollmentPath(stateDir), &record)
	if err != nil || !found {
		return nil, found, err
	}
	if record.SchemaVersion != SchemaVersion || record.Kind != Kind || record.Revision == 0 || record.Principal == "" || !validDigest(record.ReviewSHA256) || record.Target.OS == "" || record.Target.Arch == "" {
		return nil, true, errors.New("managed host enrollment record is invalid or belongs to another format")
	}
	if record.State != StateRunning && record.State != StateReverted {
		return nil, true, errors.New("managed host enrollment record has an unknown state")
	}
	return &record, true, nil
}

func writeEnrollment(stateDir string, record *Enrollment) error {
	return writePrivateJSON(enrollmentPath(stateDir), record)
}

func readPending(stateDir string) (*pendingRecord, bool, error) {
	var record pendingRecord
	found, err := readPrivateJSON(pendingPath(stateDir), &record)
	if err != nil || !found {
		return nil, found, err
	}
	if record.SchemaVersion != SchemaVersion || record.Plan.ReviewSHA256 == "" {
		return nil, true, errors.New("managed host pending change is invalid")
	}
	return &record, true, nil
}

func writePending(stateDir string, record pendingRecord) error {
	return writePrivateJSON(pendingPath(stateDir), record)
}

func removePending(stateDir string) error {
	return config.RemovePrivateFileDurable(pendingPath(stateDir), config.PrivatePathPolicy{})
}

func withStateLock(ctx context.Context, stateDir string, fn func() error) error {
	unlock, err := config.AcquirePrivateFileLock(ctx, filepath.Join(stateDir, lockFile), config.PrivatePathPolicy{})
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}
