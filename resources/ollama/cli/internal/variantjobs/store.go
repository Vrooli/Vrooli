package variantjobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/artifactlock"
)

var ErrNotFound = errors.New("variant job not found")
var ErrConflict = errors.New("variant job version conflict")

// FileStore persists only small job manifests and receipts. Model artifacts and
// temporary weights must stay in separately admitted owner paths.
type FileStore struct {
	Root string
}

func NewFileStore(root string) (*FileStore, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("variant job state root is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, fmt.Errorf("create variant job state root: %w", err)
	}
	info, err := os.Lstat(abs)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("variant job state root must be a private owner-only real directory, not a symlink")
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil || resolved != abs {
		return nil, errors.New("variant job state root resolves through a symlink")
	}
	return &FileStore{Root: abs}, nil
}

func (s *FileStore) Create(ctx context.Context, record Record) error {
	if err := s.validateRecord(record); err != nil {
		return err
	}
	if record.State != StatePlanned || record.Version != 1 {
		return errors.New("new variant job must start at version 1 in planned state")
	}
	unlock, err := s.lock(ctx, record.Plan.JobID)
	if err != nil {
		return err
	}
	defer unlock()
	path := s.recordPath(record.Plan.JobID)
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("variant job %q already exists", record.Plan.JobID)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return s.writeAtomic(path, record)
}

func (s *FileStore) Load(ctx context.Context, jobID string) (Record, error) {
	if !jobIDPattern.MatchString(jobID) {
		return Record{}, errors.New("variant job ID is unsafe")
	}
	unlock, err := s.lock(ctx, jobID)
	if err != nil {
		return Record{}, err
	}
	defer unlock()
	return s.loadUnlocked(jobID)
}

func (s *FileStore) List(ctx context.Context) ([]Record, error) {
	entries, err := os.ReadDir(s.Root)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if !jobIDPattern.MatchString(id) {
			return nil, fmt.Errorf("variant job directory has unexpected record name %q", name)
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	records := make([]Record, 0, len(ids))
	for _, id := range ids {
		record, err := s.Load(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("load variant job %q: %w", id, err)
		}
		records = append(records, record)
	}
	return records, nil
}

func (s *FileStore) loadUnlocked(jobID string) (Record, error) {
	path := s.recordPath(jobID)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 4<<20 {
		return Record{}, errors.New("variant job record is not a bounded regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return Record{}, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return Record{}, err
	}
	named, err := os.Lstat(path)
	if err != nil || named.Mode()&os.ModeSymlink != 0 || !os.SameFile(info, opened) || !os.SameFile(opened, named) {
		return Record{}, errors.New("variant job record changed while opening")
	}
	dec := json.NewDecoder(io.LimitReader(f, 4<<20))
	dec.DisallowUnknownFields()
	var record Record
	if err := dec.Decode(&record); err != nil {
		return Record{}, fmt.Errorf("decode variant job record: %w", err)
	}
	if err := s.validateRecord(record); err != nil {
		return Record{}, fmt.Errorf("validate persisted variant job record: %w", err)
	}
	if record.Plan.JobID != jobID {
		return Record{}, errors.New("variant job record ID does not match its path")
	}
	return record, nil
}

// CompareAndSwap serializes updates across processes and rejects stale writers.
func (s *FileStore) CompareAndSwap(ctx context.Context, expectedVersion uint64, next Record) error {
	if err := s.validateRecord(next); err != nil {
		return err
	}
	unlock, err := s.lock(ctx, next.Plan.JobID)
	if err != nil {
		return err
	}
	defer unlock()
	current, err := s.loadUnlocked(next.Plan.JobID)
	if err != nil {
		return err
	}
	if current.Version != expectedVersion || next.Version != expectedVersion+1 {
		return ErrConflict
	}
	if current.PlanSHA256 != next.PlanSHA256 || current.Plan.JobID != next.Plan.JobID {
		return errors.New("variant job immutable plan changed during update")
	}
	if len(next.Events) != len(current.Events)+1 || !sameJSON(next.Events[:len(current.Events)], current.Events) {
		return errors.New("variant job update must preserve its complete event history and append exactly one event")
	}
	if len(next.Completed) < len(current.Completed) || (len(current.Completed) > 0 && !sameJSON(next.Completed[:len(current.Completed)], current.Completed)) {
		return errors.New("variant job update cannot remove or rewrite completed transform receipts")
	}
	if current.Publication != nil && !sameJSON(next.Publication, current.Publication) {
		return errors.New("variant job update cannot rewrite its managed publication receipt")
	}
	if current.Evaluation != nil && !sameJSON(next.Evaluation, current.Evaluation) {
		return errors.New("variant job update cannot rewrite its held-out evaluation receipt")
	}
	event := next.Events[len(next.Events)-1]
	if event.From != current.State || event.To != next.State || (event.To != event.From && !validTransition(event.From, event.To)) || (event.To == event.From && !validSameStateEvent(event.From)) {
		return errors.New("variant job update event does not match an allowed state transition")
	}
	if (current.LeaseID != next.LeaseID || current.ProcessID != next.ProcessID || current.ProcessStart != next.ProcessStart) && event.Receipt == "" {
		return errors.New("variant job lease or producer identity change requires a digest-pinned owner receipt")
	}
	return s.writeAtomic(s.recordPath(next.Plan.JobID), next)
}

func sameJSON(a, b any) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && string(left) == string(right)
}

func (s *FileStore) validateRecord(record Record) error {
	if record.Schema != ManifestSchema || record.Version == 0 || record.Plan.JobID == "" {
		return errors.New("variant job record has incomplete schema, version, or identity")
	}
	switch record.State {
	case StateAdmitted, StateRunning, StateInterrupted:
		if strings.TrimSpace(record.LeaseID) == "" {
			return errors.New("admitted variant job is missing its capacity lease identity")
		}
	}
	if record.State == StateRunning || record.State == StateInterrupted {
		if record.ProcessID <= 0 || strings.TrimSpace(record.ProcessStart) == "" {
			return errors.New("running or interrupted variant job is missing its producer process incarnation")
		}
	}
	if uint64(len(record.Events)) != record.Version || len(record.Events) == 0 || record.Events[0].From != "" || record.Events[0].To != StatePlanned {
		return errors.New("variant job event history does not match its version or initial state")
	}
	for i := 1; i < len(record.Events); i++ {
		previous, event := record.Events[i-1], record.Events[i]
		if event.At.IsZero() || strings.TrimSpace(event.Phase) == "" || event.At.Before(previous.At) || event.From != previous.To || (strings.TrimSpace(event.Receipt) == "") != (event.ReceiptSHA256 == "") || (event.Receipt != "" && !validDigest(event.ReceiptSHA256)) || (event.To != event.From && !validTransition(event.From, event.To)) || (event.To == event.From && !validSameStateEvent(event.From)) {
			return fmt.Errorf("variant job event history is invalid at version %d", i+1)
		}
		if (event.To == StateAdmitted || event.To == StateInterrupted) && event.Receipt == "" {
			return fmt.Errorf("variant job state event %d lacks its required lease/stop receipt", i+1)
		}
	}
	lastEvent := record.Events[len(record.Events)-1]
	if record.Events[0].At.IsZero() || strings.TrimSpace(record.Events[0].Phase) == "" || lastEvent.To != record.State || !record.UpdatedAt.Equal(lastEvent.At) {
		return errors.New("variant job state does not match its latest event")
	}
	if len(record.Completed) > len(record.Plan.Steps) {
		return errors.New("variant job contains more transform receipts than its immutable plan")
	}
	for i, completed := range record.Completed {
		step := record.Plan.Steps[i]
		if completed.StepID != step.ID || validateArtifact("persisted step output", completed.Output) != nil || completed.Output.Format != step.OutputFormat || !canonicalAbsRef(completed.ReceiptRef) || !validDigest(completed.ReceiptSHA256) || completed.CompletedAt.IsZero() {
			return fmt.Errorf("variant job completed output %d does not match its immutable step", i)
		}
		if step.Operation == "adapter_train" {
			if completed.Adapter == nil || validateAdapterOutput(record.Plan, completed.Output, *completed.Adapter) != nil {
				return fmt.Errorf("variant job adapter output %d lacks a valid base compatibility receipt", i)
			}
		} else if completed.Adapter != nil {
			return fmt.Errorf("variant job non-adapter output %d has an unexpected adapter receipt", i)
		}
	}
	planDigest, err := record.Plan.Digest()
	if err != nil {
		return err
	}
	if planDigest != record.PlanSHA256 {
		return errors.New("variant job plan digest does not match persisted plan")
	}
	seenPublished, seenEvaluated := false, false
	for _, event := range record.Events {
		if event.To == StatePublished {
			seenPublished = true
		}
		if event.To == StateEvaluated || event.To == StateQualified {
			seenEvaluated = true
		}
	}
	publishedState := record.State == StatePublished || record.State == StateEvaluated || record.State == StateQualified
	if seenPublished != publishedState || (record.Publication != nil && record.State != StateVerified && !publishedState) || (publishedState && record.Publication == nil) {
		return errors.New("variant job publication receipt and published state/event history are inconsistent")
	}
	evaluatedState := record.State == StateEvaluated || record.State == StateQualified
	if seenEvaluated != evaluatedState || (record.Evaluation != nil && record.State != StatePublished && !evaluatedState) || (evaluatedState && record.Evaluation == nil) {
		return errors.New("variant job evaluation receipt and evaluated state/event history are inconsistent")
	}
	if (seenPublished || record.Publication != nil) && (len(record.Completed) != len(record.Plan.Steps) || !validPublication(record.Publication) || !matchesRuntimePin(record.Plan.Runtimes, *record.Publication)) {
		return errors.New("variant job publication lacks all completed steps or a valid managed import receipt")
	}
	if record.Publication != nil {
		last := record.Completed[len(record.Completed)-1].Output
		gotDigest, digestErr := ArtifactDigest(last)
		if digestErr != nil || gotDigest != record.Publication.ArtifactSHA256 || artifactBytes(last) != record.Publication.ArtifactBytes {
			return errors.New("variant job publication receipt does not bind the final completed artifact")
		}
	}
	if seenEvaluated && record.Evaluation == nil {
		return errors.New("variant job evaluation state lacks its retained evaluation receipt")
	}
	if record.Evaluation != nil {
		if record.Publication == nil || validateEvaluation(record.Plan, *record.Publication, *record.Evaluation) != nil {
			return errors.New("variant job evaluation receipt does not match its pinned suite and runtime identities")
		}
	}
	if record.State == StateQualified && (record.Evaluation == nil || record.Evaluation.Decision != "pass") {
		return errors.New("qualified variant job lacks a passing held-out evaluation")
	}
	return nil
}

func validSameStateEvent(state State) bool {
	switch state {
	case StateAdmitted, StateRunning, StateVerified, StatePublished, StateEvaluated:
		return true
	default:
		return false
	}
}

func (s *FileStore) lock(ctx context.Context, jobID string) (func(), error) {
	if !jobIDPattern.MatchString(jobID) {
		return nil, errors.New("variant job ID is unsafe")
	}
	return artifactlock.AcquireWithPathContext(ctx, "ollama-variant-job-"+jobID, func(string) (string, error) {
		return filepath.Join(s.Root, "."+jobID+".lock"), nil
	})
}

func (s *FileStore) recordPath(jobID string) string { return filepath.Join(s.Root, jobID+".json") }

func (s *FileStore) writeAtomic(path string, record Record) error {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Root, ".variant-job-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	dir, err := os.Open(s.Root)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
