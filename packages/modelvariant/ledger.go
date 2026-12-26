package modelvariant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ProgressStore is the optional append-only progress seam. A ledger that only
// implements Store remains valid; callers type-assert this interface when they
// want to publish execution notes.
type ProgressStore interface {
	AppendProgress(context.Context, string, ProgressEvent, time.Time) (JobRecord, error)
}

// ResumeStore is the optional interrupted-job seam. It increments the attempt
// and moves interrupted back to admitted in one compare-and-swap write.
type ResumeStore interface {
	ResumeInterrupted(context.Context, string, string, string, string, time.Time) (JobRecord, error)
}

// Store is the durable job ledger contract. Implementations must make Create
// fail when the ID exists and Transition fail when the observed state differs
// from the caller's expectation.
type Store interface {
	Create(context.Context, JobRecord) error
	Get(context.Context, string) (JobRecord, error)
	List(context.Context) ([]JobRecord, error)
	Transition(context.Context, string, State, State, string, string, string, time.Time) (JobRecord, error)
	SetResult(context.Context, string, JobResult, time.Time) (JobRecord, error)
}

// FileStore is the portable filesystem ledger. It is safe across goroutines in
// one process and across processes on one host through an exclusive lock file.
// It deliberately does not claim distributed coordination.
type FileStore struct {
	Root string
	Now  func() time.Time
}

// NewFileStore returns a ledger rooted at root. The directory is created on the
// first write, not at construction, so read-only inspection stays side-effect
// free.
func NewFileStore(root string) (*FileStore, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("modelvariant: ledger root is required")
	}
	return &FileStore{Root: filepath.Clean(root), Now: time.Now}, nil
}

// NewRecord creates a planned job from an immutable plan.
func NewRecord(plan Plan, now time.Time) (JobRecord, error) {
	if err := ValidatePlan(plan); err != nil {
		return JobRecord{}, err
	}
	if plan.PlanSHA256 == "" {
		return JobRecord{}, fmt.Errorf("%w: plan digest is required", ErrInvalidPlan)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return JobRecord{
		Schema:     Schema,
		JobID:      plan.JobID,
		PlanSHA256: plan.PlanSHA256,
		State:      StatePlanned,
		Attempt:    1,
		CreatedAt:  now.UTC(),
		UpdatedAt:  now.UTC(),
		Plan:       plan,
		Events:     []Event{{At: now.UTC(), To: StatePlanned, Reason: "plan-created"}},
	}, nil
}

func (s *FileStore) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *FileStore) jobsDir() string { return filepath.Join(s.Root, "jobs") }

func (s *FileStore) jobPath(jobID string) (string, error) {
	if !idPattern.MatchString(jobID) {
		return "", fmt.Errorf("%w: job id %q is invalid", ErrInvalidPlan, jobID)
	}
	return filepath.Join(s.jobsDir(), jobID+".json"), nil
}

func (s *FileStore) ensureRoot() error {
	if err := os.MkdirAll(s.jobsDir(), 0o700); err != nil {
		return fmt.Errorf("modelvariant: create ledger root: %w", err)
	}
	return nil
}

func (s *FileStore) withLock(fn func() error) error {
	if err := s.ensureRoot(); err != nil {
		return err
	}
	lockPath := filepath.Join(s.Root, ".lock")
	deadline := time.Now().Add(10 * time.Second)
	for {
		file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = file.Close()
			defer os.Remove(lockPath)
			return fn()
		}
		if !os.IsExist(err) {
			return fmt.Errorf("modelvariant: acquire ledger lock: %w", err)
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 30*time.Second {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return ErrLockTimeout
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Create writes a new job. It never overwrites an existing record.
func (s *FileStore) Create(ctx context.Context, record JobRecord) error {
	_ = ctx
	if err := ValidateRecord(record); err != nil {
		return err
	}
	return s.withLock(func() error {
		path, err := s.jobPath(record.JobID)
		if err != nil {
			return err
		}
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%w: %s", ErrJobExists, record.JobID)
		} else if !os.IsNotExist(err) {
			return err
		}
		return s.writeAtomic(path, record)
	})
}

// Get reads one job.
func (s *FileStore) Get(ctx context.Context, jobID string) (JobRecord, error) {
	_ = ctx
	path, err := s.jobPath(jobID)
	if err != nil {
		return JobRecord{}, err
	}
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return JobRecord{}, fmt.Errorf("%w: %s", ErrJobNotFound, jobID)
	}
	if err != nil {
		return JobRecord{}, fmt.Errorf("modelvariant: read job: %w", err)
	}
	var record JobRecord
	if err := json.Unmarshal(body, &record); err != nil {
		return JobRecord{}, fmt.Errorf("modelvariant: decode job: %w", err)
	}
	if err := ValidateRecord(record); err != nil {
		return JobRecord{}, err
	}
	return record, nil
}

// List reads every job in stable creation order.
func (s *FileStore) List(ctx context.Context) ([]JobRecord, error) {
	out, _, err := s.list(ctx, false)
	return out, err
}

// RecordIssue identifies one ledger file that could not be trusted as a valid
// job record. File is derived from the directory entry, never from decoded
// record content.
type RecordIssue struct {
	File  string `json:"file"`
	Error string `json:"error"`
}

// ListForInspection is the read-only, best-effort counterpart to List. It
// returns only records that pass the same ValidateRecord checks as Get/List;
// malformed or invalid files are reported separately and never become jobs.
// Mutating operations and callers that require a complete valid ledger must
// continue using List/Get.
func (s *FileStore) ListForInspection(ctx context.Context) ([]JobRecord, []RecordIssue, error) {
	return s.list(ctx, true)
}

// list shares file enumeration, validation through Get, and ordering between
// strict and tolerant reads. Tolerant mode only changes how per-record errors
// are returned; invalid records are never projected in either mode.
func (s *FileStore) list(ctx context.Context, tolerateInvalid bool) ([]JobRecord, []RecordIssue, error) {
	entries, err := os.ReadDir(s.jobsDir())
	if os.IsNotExist(err) {
		return []JobRecord{}, []RecordIssue{}, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("modelvariant: list jobs: %w", err)
	}
	valid := make([]JobRecord, 0, len(entries))
	issues := make([]RecordIssue, 0)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		file := entry.Name()
		record, getErr := s.Get(ctx, strings.TrimSuffix(file, ".json"))
		if getErr != nil {
			if !tolerateInvalid {
				return nil, nil, getErr
			}
			issues = append(issues, RecordIssue{File: file, Error: getErr.Error()})
			continue
		}
		valid = append(valid, record)
	}
	sort.Slice(valid, func(i, j int) bool {
		if valid[i].CreatedAt.Equal(valid[j].CreatedAt) {
			return valid[i].JobID < valid[j].JobID
		}
		return valid[i].CreatedAt.Before(valid[j].CreatedAt)
	})
	return valid, issues, nil
}

// Transition performs a compare-and-swap state change. from must equal the
// record's current state; a mismatch is a conflict, never a silent overwrite.
func (s *FileStore) Transition(ctx context.Context, jobID string, from, to State, reason, receiptRef, receiptSHA string, now time.Time) (JobRecord, error) {
	_ = ctx
	if !validTransition(from, to) {
		return JobRecord{}, fmt.Errorf("%w: %s -> %s is not a supported transition", ErrInvalidPlan, from, to)
	}
	if strings.TrimSpace(reason) == "" {
		return JobRecord{}, fmt.Errorf("%w: transition reason is required", ErrInvalidPlan)
	}
	if receiptRef != "" && !canonicalAbsPath(receiptRef) {
		return JobRecord{}, fmt.Errorf("%w: receipt ref must be canonical and absolute", ErrInvalidPlan)
	}
	if receiptRef != "" && !digestPattern.MatchString(receiptSHA) {
		return JobRecord{}, fmt.Errorf("%w: receipt digest is required with a receipt ref", ErrInvalidPlan)
	}
	if now.IsZero() {
		now = s.now()
	}
	var updated JobRecord
	err := s.withLock(func() error {
		path, err := s.jobPath(jobID)
		if err != nil {
			return err
		}
		record, err := s.readUnlocked(path, jobID)
		if err != nil {
			return err
		}
		if record.State != from {
			return fmt.Errorf("%w: job %s is %s, expected %s", ErrConflict, jobID, record.State, from)
		}
		record.State = to
		record.UpdatedAt = now.UTC()
		record.Events = append(record.Events, Event{At: now.UTC(), From: from, To: to, Reason: reason, ReceiptRef: receiptRef, ReceiptSHA: receiptSHA})
		if err := ValidateRecord(record); err != nil {
			return err
		}
		if err := s.writeAtomic(path, record); err != nil {
			return err
		}
		updated = record
		return nil
	})
	return updated, err
}

// SetResult stores the durable outcome. A result may only be attached after the
// artifact has been exported, and an evaluation result must pass its own
// contract validation.
func (s *FileStore) SetResult(ctx context.Context, jobID string, result JobResult, now time.Time) (JobRecord, error) {
	_ = ctx
	if result.Evaluation != nil {
		if err := ValidateEvaluation(*result.Evaluation); err != nil {
			return JobRecord{}, err
		}
	}
	if result.Status == "" {
		return JobRecord{}, fmt.Errorf("%w: result status is required", ErrInvalidPlan)
	}
	if now.IsZero() {
		now = s.now()
	}
	var updated JobRecord
	err := s.withLock(func() error {
		path, err := s.jobPath(jobID)
		if err != nil {
			return err
		}
		record, err := s.readUnlocked(path, jobID)
		if err != nil {
			return err
		}
		switch record.State {
		case StateExported, StateEvaluated, StateQualified, StateRejected, StateFailed:
		default:
			return fmt.Errorf("%w: cannot attach a result while job %s is %s", ErrConflict, jobID, record.State)
		}
		result.RecordedAt = now.UTC()
		record.Result = &result
		record.UpdatedAt = now.UTC()
		if err := ValidateRecord(record); err != nil {
			return err
		}
		if err := s.writeAtomic(path, record); err != nil {
			return err
		}
		updated = record
		return nil
	})
	return updated, err
}

// AppendProgress adds one progress note under the ledger lock. It never
// changes the job state and never overwrites earlier notes.
func (s *FileStore) AppendProgress(ctx context.Context, jobID string, event ProgressEvent, now time.Time) (JobRecord, error) {
	_ = ctx
	if now.IsZero() {
		now = s.now()
	}
	event.At = now.UTC()
	if err := ValidateProgressEvent(event); err != nil {
		return JobRecord{}, err
	}
	var updated JobRecord
	err := s.withLock(func() error {
		path, err := s.jobPath(jobID)
		if err != nil {
			return err
		}
		record, err := s.readUnlocked(path, jobID)
		if err != nil {
			return err
		}
		if len(record.Progress) >= MaxProgressEvents {
			return fmt.Errorf("%w: job %s progress is full", ErrProgressFull, jobID)
		}
		if len(record.Progress) > 0 && event.At.Before(record.Progress[len(record.Progress)-1].At) {
			event.At = record.Progress[len(record.Progress)-1].At
		}
		if event.At.Before(record.UpdatedAt) {
			event.At = record.UpdatedAt
		}
		record.Progress = append(record.Progress, event)
		record.UpdatedAt = event.At
		if err := ValidateRecord(record); err != nil {
			return err
		}
		if err := s.writeAtomic(path, record); err != nil {
			return err
		}
		updated = record
		return nil
	})
	return updated, err
}

// ResumeInterrupted records a new attempt and moves an interrupted job back to
// admitted. The receipt arguments use the same rules as Transition.
func (s *FileStore) ResumeInterrupted(ctx context.Context, jobID, reason, receiptRef, receiptSHA string, now time.Time) (JobRecord, error) {
	_ = ctx
	if strings.TrimSpace(reason) == "" {
		return JobRecord{}, fmt.Errorf("%w: resume reason is required", ErrInvalidPlan)
	}
	if receiptRef != "" && !canonicalAbsPath(receiptRef) {
		return JobRecord{}, fmt.Errorf("%w: receipt ref must be canonical and absolute", ErrInvalidPlan)
	}
	if receiptRef != "" && !digestPattern.MatchString(receiptSHA) {
		return JobRecord{}, fmt.Errorf("%w: receipt digest is required with a receipt ref", ErrInvalidPlan)
	}
	if now.IsZero() {
		now = s.now()
	}
	var updated JobRecord
	err := s.withLock(func() error {
		path, err := s.jobPath(jobID)
		if err != nil {
			return err
		}
		record, err := s.readUnlocked(path, jobID)
		if err != nil {
			return err
		}
		if record.State != StateInterrupted {
			return fmt.Errorf("%w: job %s is %s; only interrupted jobs can resume", ErrConflict, jobID, record.State)
		}
		record.Attempt++
		record.State = StateAdmitted
		record.UpdatedAt = now.UTC()
		record.Events = append(record.Events, Event{
			At: now.UTC(), From: StateInterrupted, To: StateAdmitted,
			Reason: reason, ReceiptRef: receiptRef, ReceiptSHA: receiptSHA,
		})
		if err := ValidateRecord(record); err != nil {
			return err
		}
		if err := s.writeAtomic(path, record); err != nil {
			return err
		}
		updated = record
		return nil
	})
	return updated, err
}

func (s *FileStore) readUnlocked(path, jobID string) (JobRecord, error) {
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return JobRecord{}, fmt.Errorf("%w: %s", ErrJobNotFound, jobID)
	}
	if err != nil {
		return JobRecord{}, fmt.Errorf("modelvariant: read job: %w", err)
	}
	var record JobRecord
	if err := json.Unmarshal(body, &record); err != nil {
		return JobRecord{}, fmt.Errorf("modelvariant: decode job: %w", err)
	}
	if err := ValidateRecord(record); err != nil {
		return JobRecord{}, err
	}
	return record, nil
}

func (s *FileStore) writeAtomic(path string, record JobRecord) error {
	body, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".modelvariant-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

// ValidateRecord checks a ledger record's internal consistency.
func ValidateRecord(record JobRecord) error {
	if record.Schema != Schema {
		return fmt.Errorf("%w: job schema must be %q", ErrInvalidPlan, Schema)
	}
	if record.JobID == "" || record.JobID != record.Plan.JobID {
		return fmt.Errorf("%w: job id does not match plan", ErrInvalidPlan)
	}
	if record.PlanSHA256 == "" || record.PlanSHA256 != record.Plan.PlanSHA256 {
		return fmt.Errorf("%w: job plan digest does not match plan", ErrInvalidPlan)
	}
	if err := ValidatePlan(record.Plan); err != nil {
		return fmt.Errorf("job plan: %w", err)
	}
	if len(record.Events) == 0 {
		return fmt.Errorf("%w: job has no events", ErrInvalidPlan)
	}
	if record.Events[0].To != StatePlanned || record.Events[0].From != "" {
		return fmt.Errorf("%w: first event must create the planned state", ErrInvalidPlan)
	}
	for i := 1; i < len(record.Events); i++ {
		if record.Events[i].From != record.Events[i-1].To {
			return fmt.Errorf("%w: event %d does not continue the previous state", ErrInvalidPlan, i)
		}
		if !validTransition(record.Events[i].From, record.Events[i].To) {
			return fmt.Errorf("%w: event %d is not a supported transition", ErrInvalidPlan, i)
		}
	}
	if record.Events[len(record.Events)-1].To != record.State {
		return fmt.Errorf("%w: job state does not match its last event", ErrInvalidPlan)
	}
	if record.Attempt <= 0 {
		return fmt.Errorf("%w: attempt must be positive", ErrInvalidPlan)
	}
	if record.CreatedAt.IsZero() || record.UpdatedAt.IsZero() {
		return fmt.Errorf("%w: job timestamps are required", ErrInvalidPlan)
	}
	if len(record.Progress) > MaxProgressEvents {
		return fmt.Errorf("%w: job progress has %d events, limit is %d", ErrInvalidPlan, len(record.Progress), MaxProgressEvents)
	}
	for i, event := range record.Progress {
		if err := ValidateProgressEvent(event); err != nil {
			return fmt.Errorf("progress event %d: %w", i, err)
		}
		if i > 0 && event.At.Before(record.Progress[i-1].At) {
			return fmt.Errorf("%w: progress event %d predates the previous event", ErrInvalidPlan, i)
		}
	}
	if record.Result != nil && record.Result.Evaluation != nil {
		if err := ValidateEvaluation(*record.Result.Evaluation); err != nil {
			return fmt.Errorf("job result evaluation: %w", err)
		}
	}
	return nil
}

// ValidateProgressEvent checks one progress note.
func ValidateProgressEvent(event ProgressEvent) error {
	if event.At.IsZero() {
		return fmt.Errorf("%w: progress timestamp is required", ErrInvalidPlan)
	}
	if !event.Kind.Valid() {
		return fmt.Errorf("%w: progress kind %q is not supported", ErrInvalidPlan, event.Kind)
	}
	message := strings.TrimSpace(event.Message)
	if message == "" {
		return fmt.Errorf("%w: progress message is required", ErrInvalidPlan)
	}
	if len(event.Message) > MaxProgressMessageBytes {
		return fmt.Errorf("%w: progress message exceeds %d bytes", ErrInvalidPlan, MaxProgressMessageBytes)
	}
	if event.Percent < 0 || event.Percent > 100 {
		return fmt.Errorf("%w: progress percent must be in 0..100", ErrInvalidPlan)
	}
	return nil
}

func validTransition(from, to State) bool {
	allowed := map[State]map[State]bool{
		StatePlanned:     {StateAdmitted: true, StateCancelled: true, StateFailed: true},
		StateAdmitted:    {StateRunning: true, StateInterrupted: true, StateCancelled: true, StateFailed: true},
		StateRunning:     {StateInterrupted: true, StateExported: true, StateCancelled: true, StateFailed: true},
		StateInterrupted: {StateAdmitted: true, StateCancelled: true, StateFailed: true},
		StateExported:    {StateEvaluated: true, StateCancelled: true, StateFailed: true},
		StateEvaluated:   {StateQualified: true, StateRejected: true, StateCancelled: true},
		// A rejected job may be re-evaluated by an explicit operator action,
		// for example after a grader defect is corrected. The transition is
		// audited like every other state change; it does not rewrite history.
		StateRejected: {StateEvaluated: true},
	}
	return allowed[from][to]
}

// SortedStates returns the closed state vocabulary in a stable order.
func SortedStates() []State {
	return []State{
		StatePlanned, StateAdmitted, StateRunning, StateInterrupted,
		StateExported, StateEvaluated, StateQualified, StateRejected,
		StateCancelled, StateFailed,
	}
}
