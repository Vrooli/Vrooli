package seeds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/storage"
	platform "github.com/vrooli/platform-go"
)

const maxOperationRecordBytes = 1 << 20

// Owner holds the process-lifetime lock for native seed work and recovers every
// persisted operation before the API accepts requests. It never resumes seed
// execution; recovery only revokes, stops, and releases recorded operations.
type Owner struct {
	root    string
	release func()
}

func DefaultOwnerDir() (string, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{})
	if err != nil {
		return "", err
	}
	namespace, err := storage.ScenarioNamespace("workflow-health")
	if err != nil {
		return "", err
	}
	return resolver.Path(storage.Options{ScenarioID: namespace}, storage.ClassState, "seed-owner")
}

// OpenOwner refuses a second serving owner and fail-closes on any incomplete
// recovery. The caller holds the returned lock until API shutdown.
func OpenOwner(ctx context.Context, dir string) (*Owner, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.Join(errors.New("seed owner directory must be a private real directory"), err)
	}
	lock, err := platform.OpenLockFile(filepath.Join(dir, "owner.lock"), 0600)
	if err != nil {
		return nil, err
	}
	lockCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	unlock, err := platform.LockFileContext(lockCtx, lock)
	if err != nil {
		lock.Close()
		return nil, fmt.Errorf("workflow-health seed owner is already held or unavailable: %w", err)
	}
	if err := platform.VerifyLockFile(lock, filepath.Join(dir, "owner.lock")); err != nil {
		unlock()
		lock.Close()
		return nil, err
	}
	owner := &Owner{root: dir, release: func() { unlock(); lock.Close() }}
	if err := owner.Recover(ctx); err != nil {
		owner.release()
		return nil, fmt.Errorf("recover workflow-health seed owner: %w", err)
	}
	return owner, nil
}

func (o *Owner) OperationRoot() string { return filepath.Join(o.root, "gates") }

// SessionRoot stores private routed-seed lease journals beside process evidence.
func (o *Owner) SessionRoot() string { return filepath.Join(o.root, "sessions") }

// RecordOperation is suitable for FileManager.WithOperationRecorder. Each
// transition is atomically persisted before dispatch and after native start.
func (o *Owner) RecordOperation(record *OperationRecord) error {
	if o == nil || record == nil || record.AttemptID == "" || uuid.Validate(record.AttemptID) != nil {
		return errors.New("seed operation journal identity is invalid")
	}
	path := filepath.Join(o.OperationRoot(), record.AttemptID+".json")
	if record.Gate == nil || record.Gate.ReadyPath != filepath.Join(o.OperationRoot(), record.AttemptID+".ready") {
		return errors.New("seed operation journal gate identity is invalid")
	}
	if record.DispatchCommitted && (record.Intent.ValidateIdentity() != nil || record.Intent.Owner != "workflow-health-seed" || record.Intent.AttemptID != record.AttemptID) {
		return errors.New("seed operation journal intent identity is invalid")
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(data) > maxOperationRecordBytes {
		return errors.New("seed operation journal exceeds its owner bound")
	}
	return writeWorkerJSON(path, record)
}

// Recover stops every unresolved operation from its exact journal identity.
// A malformed or unknown record blocks startup rather than implying absence.
func (o *Owner) Recover(ctx context.Context) error {
	root := o.OperationRoot()
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.Join(errors.New("seed operation root must be a private real directory"), err)
	}
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root {
				return errors.New("unexpected nested seed operation directory")
			}
			info, err := entry.Info()
			if err != nil || info.Mode().Perm()&0077 != 0 {
				return errors.Join(errors.New("seed operation directory is not private"), err)
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".json") {
			return nil
		}
		if strings.HasSuffix(entry.Name(), ".input.json") || strings.HasSuffix(entry.Name(), ".grant.json") {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("seed operation journal must not be a symlink")
		}
		record, err := readOperationRecord(path)
		if err != nil {
			return err
		}
		if err := validateOperationRecord(path, record); err != nil {
			return err
		}
		if err := StopOperation(ctx, record); err != nil {
			return fmt.Errorf("stop recovered seed operation: %w", err)
		}
		if err := o.persistRecovered(path, record); err != nil {
			return err
		}
		if err := ReleaseOperation(ctx, record); err != nil {
			return fmt.Errorf("release recovered seed operation: %w", err)
		}
		if err := o.persistRecovered(path, record); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return syncDir(filepath.Dir(path))
	})
}

func readOperationRecord(path string) (*OperationRecord, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxOperationRecordBytes {
		return nil, errors.New("seed operation journal is not bounded private state")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("seed operation journal identity changed")
	}
	var record OperationRecord
	decoder := json.NewDecoder(io.LimitReader(file, maxOperationRecordBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("seed operation journal must contain one JSON document")
	}
	return &record, nil
}

func validateOperationRecord(path string, record *OperationRecord) error {
	if record == nil || uuid.Validate(record.AttemptID) != nil || filepath.Base(path) != record.AttemptID+".json" {
		return errors.New("seed operation journal identity is invalid")
	}
	root := filepath.Dir(path)
	worker, input, grant, log := privateWorkerPaths(root, record.AttemptID)
	if record.Gate == nil || record.Gate.ReadyPath != filepath.Join(root, record.AttemptID+".ready") ||
		record.WorkerPath != worker || record.InputPath != input || record.GrantPath != grant || record.LogPath != log {
		return errors.New("seed operation journal files escape their private owner identity")
	}
	if record.DispatchCommitted && (record.Intent.ValidateIdentity() != nil || record.Intent.Owner != "workflow-health-seed" || record.Intent.AttemptID != record.AttemptID) {
		return errors.New("seed operation journal intent is invalid")
	}
	if record.Ref != nil && (!record.DispatchCommitted || record.Ref.ValidateIdentity() != nil || record.Ref.Intent != record.Intent) {
		return errors.New("seed operation journal ref does not match its dispatch")
	}
	if record.Released && !record.Quiescent {
		return errors.New("seed operation was released without quiescence")
	}
	return nil
}

func (o *Owner) persistRecovered(path string, record *OperationRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(data) > maxOperationRecordBytes {
		return errors.New("seed operation journal exceeds its owner bound")
	}
	if err := storage.WriteFileAtomic(path, data, 0600); err != nil {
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

// Close retires leftover operations before releasing process-lifetime ownership.
func (o *Owner) Close(ctx context.Context) error {
	if o == nil || o.release == nil {
		return nil
	}
	if err := o.Recover(ctx); err != nil {
		return err
	}
	o.release()
	o.release = nil
	return nil
}
