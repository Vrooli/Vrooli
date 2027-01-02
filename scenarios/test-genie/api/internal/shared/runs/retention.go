package runs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	sharedartifacts "test-genie/internal/shared/artifacts"
)

// RetentionPolicy names every durable-evidence budget controlled by the
// lifecycle owner. Retention protection is lease-based: a lease must name an
// owner and expires automatically, so abandoned baseline references cannot
// retain evidence forever.
type RetentionPolicy struct {
	KeepMostRecent int // keep at least this many most-recent unleased runs (0 = unlimited)
	KeepMaxAgeDays int // drop unleased runs older than this (0 = no age limit)
	KeepMaxSizeMB  int // drop oldest unleased runs once total size exceeds this (0 = no size limit)
}

func DefaultRetentionPolicy() RetentionPolicy {
	return RetentionPolicy{KeepMostRecent: 10, KeepMaxAgeDays: 30, KeepMaxSizeMB: 20 * 1024}
}

// RetentionReport makes decisions inspectable before or after cleanup. It
// deliberately reports complete lifecycle footprints (artifact tree + log
// tree) rather than only the coverage/runs directory.
type RetentionReport struct {
	Eligible        []string
	Deleted         []string
	Kept            []string
	TriggeredBounds []string
}

// DetailStore is the persistence side of the evidence lifecycle. The shared
// retention domain owns ordering and recovery; the execution package supplies
// the concrete SQLite implementation without creating an import cycle.
type DetailStore interface {
	DeleteByRunID(ctx context.Context, runID string) error
}

// RetentionService is the single authority for run-scoped filesystem lifecycle
// decisions. With the execution repository attached it journals deletion in
// SQLite before cleanup and reconciles unfinished rows on the next operation.
// The JSON reader remains only as a legacy migration/focused-fixture path.
type RetentionService struct {
	scenarioDir string
	policy      RetentionPolicy
	index       *Index
	leases      *PinLeaseStore
	details     DetailStore
	history     DeletedRunHistoryStore
	now         func() time.Time
}

// WithDetailStore attaches the execution repository to this lifecycle
// authority. The same repository owns compact execution rows and indexed
// deletion history, so callers must not delete either independently.
func (s *RetentionService) WithDetailStore(store DetailStore) *RetentionService {
	if s != nil {
		s.details = store
		if history, ok := store.(DeletedRunHistoryStore); ok {
			s.history = history
		}
	}
	return s
}

func NewRetentionService(scenarioDir string, policy RetentionPolicy) *RetentionService {
	return &RetentionService{scenarioDir: scenarioDir, policy: policy, index: NewIndex(scenarioDir), leases: NewPinLeaseStore(scenarioDir), now: time.Now}
}

// Collect reconciles interrupted lifecycle work, computes retention eligibility,
// then deletes only terminal run footprints without an active protection lease.
func (s *RetentionService) Collect(ctx context.Context) (RetentionReport, error) {
	if s == nil || s.index == nil {
		return RetentionReport{}, fmt.Errorf("retention service is not configured")
	}
	unlock, err := s.lockLifecycle()
	if err != nil {
		return RetentionReport{}, err
	}
	defer unlock()
	if err := s.reconcile(ctx); err != nil {
		return RetentionReport{}, err
	}
	runs, err := s.index.List()
	if err != nil {
		return RetentionReport{}, err
	}

	report := RetentionReport{}
	type keptRun struct {
		id     string
		size   int64
		status string
	}
	kept := make([]keptRun, 0, len(runs))
	var keptSize int64
	keptUnpinned := 0
	now := s.now().UTC()

	for _, run := range runs {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		size := runFootprintBytes(s.scenarioDir, run.RunID)
		if run.Status == StatusQueued || run.Status == StatusInProgress {
			report.Kept = append(report.Kept, run.RunID)
			keptSize += size
			continue
		}
		leased, err := s.leases.Active(run.RunID, now)
		if err != nil {
			return report, fmt.Errorf("check pin lease for %s: %w", run.RunID, err)
		}
		if leased {
			report.Kept = append(report.Kept, run.RunID)
			keptSize += size
			continue
		}
		keptUnpinned++
		tooOld := s.policy.KeepMaxAgeDays > 0 && now.Sub(run.StartedAt) > time.Duration(s.policy.KeepMaxAgeDays)*24*time.Hour
		overCount := s.policy.KeepMostRecent > 0 && keptUnpinned > s.policy.KeepMostRecent
		if tooOld || overCount {
			if tooOld {
				report.addTriggeredBound("max_age")
			}
			if overCount {
				report.addTriggeredBound("keep_count")
			}
			report.Eligible = append(report.Eligible, run.RunID)
			if err := s.delete(ctx, run.RunID, DeletionReasonRetentionPolicy, run.Status); err != nil {
				return report, err
			}
			report.Deleted = append(report.Deleted, run.RunID)
			continue
		}
		report.Kept = append(report.Kept, run.RunID)
		keptSize += size
		kept = append(kept, keptRun{id: run.RunID, size: size, status: run.Status})
	}

	if s.policy.KeepMaxSizeMB > 0 {
		capBytes := int64(s.policy.KeepMaxSizeMB) * 1024 * 1024
		for i := len(kept) - 1; i >= 0 && keptSize > capBytes; i-- {
			report.addTriggeredBound("max_bytes")
			report.Eligible = append(report.Eligible, kept[i].id)
			if err := s.delete(ctx, kept[i].id, DeletionReasonRetentionPolicy, kept[i].status); err != nil {
				return report, err
			}
			report.Deleted = append(report.Deleted, kept[i].id)
			keptSize -= kept[i].size
		}
	}
	return report, nil
}

func (r *RetentionReport) addTriggeredBound(bound string) {
	for _, existing := range r.TriggeredBounds {
		if existing == bound {
			return
		}
	}
	r.TriggeredBounds = append(r.TriggeredBounds, bound)
}

// Delete removes an operator-selected run through the same journal and
// reconciliation flow as policy GC. Actively leased evidence needs force explicitly.
func (s *RetentionService) Delete(ctx context.Context, runID string, force bool) error {
	if s == nil || s.index == nil {
		return fmt.Errorf("retention service is not configured")
	}
	if strings.TrimSpace(runID) == "" {
		return fmt.Errorf("run id is required")
	}
	unlock, err := s.lockLifecycle()
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.reconcile(ctx); err != nil {
		return err
	}
	record, err := s.index.Find(runID)
	if err != nil {
		return err
	}
	leased, err := s.leases.Active(runID, s.now().UTC())
	if err != nil {
		return fmt.Errorf("check pin lease for %s: %w", runID, err)
	}
	if leased && !force {
		return ErrRunPinned
	}
	return s.delete(ctx, runID, DeletionReasonExplicit, record.Status)
}

// Pin grants a lease under the same lifecycle lock used by deletion and
// collection, so a successful pin cannot race with evidence removal.
func (s *RetentionService) Pin(ctx context.Context, runID, owner, reason string, ttl time.Duration, now time.Time) (PinLease, error) {
	if s == nil || s.index == nil {
		return PinLease{}, fmt.Errorf("retention service is not configured")
	}
	if strings.TrimSpace(runID) == "" || strings.TrimSpace(owner) == "" {
		return PinLease{}, fmt.Errorf("run id and owner are required")
	}
	unlock, err := s.lockLifecycle()
	if err != nil {
		return PinLease{}, err
	}
	defer unlock()
	if err := s.reconcile(ctx); err != nil {
		return PinLease{}, err
	}
	if _, err := s.index.Find(runID); err != nil {
		return PinLease{}, err
	}
	return s.leases.Grant(runID, owner, reason, ttl, now)
}

// Unpin revokes a lease under the lifecycle lock so collection observes the
// release before making an eligibility decision.
func (s *RetentionService) Unpin(runID, owner string) error {
	if s == nil || s.index == nil {
		return fmt.Errorf("retention service is not configured")
	}
	unlock, err := s.lockLifecycle()
	if err != nil {
		return err
	}
	defer unlock()
	return s.leases.Revoke(runID, owner)
}

// Reconcile completes any deletion that journaled intent but did not reach the
// index update. It is idempotent: missing directories and index entries are
// treated as already-completed work.
func (s *RetentionService) Reconcile(ctx context.Context) error {
	if s == nil || s.index == nil {
		return fmt.Errorf("retention service is not configured")
	}
	unlock, err := s.lockLifecycle()
	if err != nil {
		return err
	}
	defer unlock()
	return s.reconcile(ctx)
}

func (s *RetentionService) reconcile(ctx context.Context) error {
	if s.history != nil {
		return s.reconcileIndexedHistory(ctx)
	}
	entries, err := os.ReadDir(s.tombstoneDir())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read retention tombstones: %w", err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.tombstoneDir(), entry.Name()))
		if err != nil {
			return err
		}
		var tombstone retentionTombstone
		if err := json.Unmarshal(data, &tombstone); err != nil || tombstone.RunID == "" {
			return fmt.Errorf("invalid retention tombstone %s", entry.Name())
		}
		if expected := sharedartifacts.SanitizeFilename(tombstone.RunID) + ".json"; entry.Name() != expected {
			return fmt.Errorf("retention tombstone %s does not match run id", entry.Name())
		}
		if !tombstone.CompletedAt.IsZero() {
			continue
		}
		if tombstone.Reason == "" {
			tombstone.Reason = string(DeletionReasonUnknown)
		}
		if !validDeletionReason(DeletionReason(tombstone.Reason)) {
			return fmt.Errorf("invalid deletion reason for run %s", tombstone.RunID)
		}
		if tombstone.Status == "" {
			tombstone.Status = "unknown"
		}
		if !validDeletionStatus(tombstone.Status) {
			return fmt.Errorf("invalid deleted run status for run %s", tombstone.RunID)
		}
		if err := s.deleteFootprint(tombstone.RunID); err != nil {
			return err
		}
		if err := s.deleteDetails(ctx, tombstone.RunID); err != nil {
			return err
		}
		if err := s.index.Remove(tombstone.RunID); err != nil {
			return err
		}
		tombstone.CompletedAt = s.now().UTC()
		if err := writeTombstone(filepath.Join(s.tombstoneDir(), entry.Name()), tombstone); err != nil {
			return err
		}
	}
	return nil
}

// reconcileIndexedHistory imports the old per-run JSON journal once, then
// completes only pending SQLite rows. Completed legacy files are removed only
// after their metadata has been committed to SQLite; an interrupted import is
// therefore safe to replay without leaving two production authorities.
func (s *RetentionService) reconcileIndexedHistory(ctx context.Context) error {
	if err := s.migrateLegacyTombstones(ctx); err != nil {
		return err
	}
	pending, err := s.history.ListIncompleteDeletedRuns(ctx, s.scenarioDir)
	if err != nil {
		return fmt.Errorf("list incomplete deleted-run history: %w", err)
	}
	for _, run := range pending {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.finishIndexedDeletion(ctx, run); err != nil {
			return err
		}
		legacyPath := filepath.Join(s.tombstoneDir(), sharedartifacts.SanitizeFilename(run.RunID)+".json")
		if err := os.Remove(legacyPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove recovered legacy tombstone for %s: %w", run.RunID, err)
		}
	}
	return nil
}

func (s *RetentionService) migrateLegacyTombstones(ctx context.Context) error {
	entries, err := os.ReadDir(s.tombstoneDir())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read legacy retention tombstones: %w", err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(s.tombstoneDir(), entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var tombstone retentionTombstone
		if err := json.Unmarshal(data, &tombstone); err != nil || tombstone.RunID == "" {
			return fmt.Errorf("invalid retention tombstone %s", entry.Name())
		}
		if expected := sharedartifacts.SanitizeFilename(tombstone.RunID) + ".json"; entry.Name() != expected {
			return fmt.Errorf("retention tombstone %s does not match run id", entry.Name())
		}
		reason := DeletionReason(tombstone.Reason)
		if reason == "" {
			reason = DeletionReasonUnknown
		}
		if !validDeletionReason(reason) {
			return fmt.Errorf("invalid deletion reason for run %s", tombstone.RunID)
		}
		status := tombstone.Status
		if status == "" {
			status = DeletedRunStatusUnknown
		}
		if !validDeletionStatus(status) {
			return fmt.Errorf("invalid deleted run status for run %s", tombstone.RunID)
		}
		if err := s.history.BeginDeletedRun(ctx, s.scenarioDir, tombstone.RunID, string(reason), status); err != nil {
			return fmt.Errorf("migrate legacy deletion intent for %s: %w", tombstone.RunID, err)
		}
		if tombstone.CompletedAt.IsZero() {
			continue
		}
		if err := s.history.CompleteDeletedRun(ctx, s.scenarioDir, tombstone.RunID, tombstone.CompletedAt); err != nil {
			return fmt.Errorf("migrate legacy deletion completion for %s: %w", tombstone.RunID, err)
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove migrated legacy tombstone for %s: %w", tombstone.RunID, err)
		}
	}
	return nil
}

func (s *RetentionService) finishIndexedDeletion(ctx context.Context, run DeletedRunHistoryRecord) error {
	if err := s.deleteFootprint(run.RunID); err != nil {
		return err
	}
	if err := s.deleteDetails(ctx, run.RunID); err != nil {
		return err
	}
	if err := s.index.Remove(run.RunID); err != nil {
		return err
	}
	if err := s.history.CompleteDeletedRun(ctx, s.scenarioDir, run.RunID, s.now().UTC()); err != nil {
		return fmt.Errorf("complete indexed deletion for %s: %w", run.RunID, err)
	}
	return nil
}

type retentionTombstone struct {
	RunID       string    `json:"runId"`
	CreatedAt   time.Time `json:"createdAt"`
	Reason      string    `json:"reason,omitempty"`
	Status      string    `json:"status,omitempty"`
	CompletedAt time.Time `json:"completedAt,omitempty"`
}

// DeletionReason distinguishes policy collection from an explicit DeleteRun.
// Unknown is reserved for tombstones written by older Test Genie versions.
type DeletionReason string

const (
	DeletionReasonUnknown         DeletionReason = "unknown"
	DeletionReasonRetentionPolicy DeletionReason = "retention_policy"
	DeletionReasonExplicit        DeletionReason = "explicit"
)

func validDeletionReason(reason DeletionReason) bool {
	return reason == DeletionReasonUnknown || reason == DeletionReasonRetentionPolicy || reason == DeletionReasonExplicit
}

func validDeletionStatus(status string) bool {
	switch status {
	case "unknown", StatusQueued, StatusInProgress, StatusPassed, StatusFailed, StatusAborted:
		return true
	default:
		return false
	}
}

// DeletedRun is the durable identity pointer left after evidence deletion.
// It intentionally contains no run result, artifact path, or user supplied data.
type DeletedRun struct {
	RunID     string
	Reason    DeletionReason
	Status    string
	DeletedAt time.Time
}

// ListDeleted returns completed deletion pointers in stable run-ID order.
func (s *RetentionService) ListDeleted() ([]DeletedRun, error) {
	if s == nil || s.index == nil {
		return nil, fmt.Errorf("retention service is not configured")
	}
	if s.history != nil {
		return s.listAllIndexedHistory()
	}
	if _, err := os.Stat(s.tombstoneDir()); os.IsNotExist(err) {
		return []DeletedRun{}, nil
	} else if err != nil {
		return nil, fmt.Errorf("stat deletion history: %w", err)
	}
	unlock, err := s.lockLifecycleExisting()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			entries, readErr := os.ReadDir(s.tombstoneDir())
			if readErr == nil && noTombstones(entries) {
				return []DeletedRun{}, nil
			}
			if readErr != nil {
				return nil, fmt.Errorf("read deletion pointers without lifecycle lock: %w", readErr)
			}
			return nil, fmt.Errorf("deletion history exists without its lifecycle lock")
		}
		return nil, err
	}
	defer unlock()
	entries, err := os.ReadDir(s.tombstoneDir())
	if os.IsNotExist(err) {
		return []DeletedRun{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read deletion pointers: %w", err)
	}
	deleted := make([]DeletedRun, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.tombstoneDir(), entry.Name()))
		if err != nil {
			return nil, err
		}
		var tombstone retentionTombstone
		if err := json.Unmarshal(data, &tombstone); err != nil || tombstone.RunID == "" {
			return nil, fmt.Errorf("invalid retention tombstone %s", entry.Name())
		}
		if expected := sharedartifacts.SanitizeFilename(tombstone.RunID) + ".json"; entry.Name() != expected {
			return nil, fmt.Errorf("retention tombstone %s does not match run id", entry.Name())
		}
		if tombstone.CompletedAt.IsZero() {
			return nil, fmt.Errorf("deletion history is incomplete for run %s; lifecycle reconciliation is required", tombstone.RunID)
		}
		reason := DeletionReason(tombstone.Reason)
		if reason == "" {
			reason = DeletionReasonUnknown
		}
		if !validDeletionReason(reason) {
			return nil, fmt.Errorf("invalid deletion reason for run %s", tombstone.RunID)
		}
		status := tombstone.Status
		if status == "" {
			status = "unknown"
		}
		if !validDeletionStatus(status) {
			return nil, fmt.Errorf("invalid deleted run status for run %s", tombstone.RunID)
		}
		deleted = append(deleted, DeletedRun{RunID: tombstone.RunID, Reason: reason, Status: status, DeletedAt: tombstone.CompletedAt.UTC()})
	}
	sort.Slice(deleted, func(i, j int) bool { return deleted[i].RunID < deleted[j].RunID })
	return deleted, nil
}

func (s *RetentionService) listAllIndexedHistory() ([]DeletedRun, error) {
	const pageSize = MaxDeletedRunHistoryPage
	var (
		all    = make([]DeletedRun, 0)
		cursor string
		snap   string
	)
	for {
		page, err := s.ListDeletedPage(context.Background(), nil, cursor, snap, pageSize)
		if err != nil {
			return nil, err
		}
		for _, row := range page.Runs {
			all = append(all, DeletedRun{RunID: row.RunID, Reason: DeletionReason(row.Reason), Status: row.Status, DeletedAt: row.DeletedAt})
		}
		if page.NextCursor == "" {
			return all, nil
		}
		cursor, snap = page.NextCursor, page.SnapshotFingerprint
	}
}

// ListDeletedPage returns a bounded keyset page from the canonical indexed
// journal when one is wired. Legacy callers without the SQLite owner retain
// the filesystem reader for compatibility with focused lifecycle fixtures.
func (s *RetentionService) ListDeletedPage(ctx context.Context, statuses []string, cursor, snapshotFingerprint string, pageSize int) (DeletedRunHistoryPage, error) {
	if s == nil || s.index == nil {
		return DeletedRunHistoryPage{}, fmt.Errorf("retention service is not configured")
	}
	if pageSize < 1 || pageSize > MaxDeletedRunHistoryPage {
		return DeletedRunHistoryPage{}, fmt.Errorf("page size must be between 1 and %d", MaxDeletedRunHistoryPage)
	}
	cursor = strings.TrimSpace(cursor)
	snapshotFingerprint = strings.TrimSpace(snapshotFingerprint)
	if cursor != "" && snapshotFingerprint == "" {
		return DeletedRunHistoryPage{}, errors.New("snapshot fingerprint is required with cursor")
	}
	normalizedStatuses := make([]string, 0, len(statuses))
	seenStatuses := make(map[string]struct{}, len(statuses))
	for _, raw := range statuses {
		status := strings.TrimSpace(raw)
		if !validDeletionStatus(status) {
			return DeletedRunHistoryPage{}, fmt.Errorf("unsupported deleted-run status %q", raw)
		}
		if _, exists := seenStatuses[status]; !exists {
			seenStatuses[status] = struct{}{}
			normalizedStatuses = append(normalizedStatuses, status)
		}
	}
	sort.Strings(normalizedStatuses)
	statuses = normalizedStatuses
	if s.history == nil {
		return s.listDeletedPageFromFiles(statuses, cursor, snapshotFingerprint, pageSize)
	}
	if entries, err := os.ReadDir(s.tombstoneDir()); err == nil && !noTombstones(entries) {
		unlock, lockErr := s.lockLifecycleExisting()
		if errors.Is(lockErr, os.ErrNotExist) {
			unlock, lockErr = s.lockLifecycle()
		}
		if lockErr != nil {
			return DeletedRunHistoryPage{}, lockErr
		}
		defer unlock()
		if err := s.reconcile(ctx); err != nil {
			return DeletedRunHistoryPage{}, err
		}
	} else if err != nil && !os.IsNotExist(err) {
		return DeletedRunHistoryPage{}, fmt.Errorf("read retention history directory: %w", err)
	}
	page, err := s.history.ListDeletedRunsPage(ctx, s.scenarioDir, statuses, cursor, snapshotFingerprint, pageSize)
	if !errors.Is(err, ErrDeletedRunHistoryIncomplete) {
		return page, err
	}
	// A prior process may have died after journaling intent. Repair under the
	// lifecycle lock, then retry the same snapshot request against the owner.
	unlock, lockErr := s.lockLifecycle()
	if lockErr != nil {
		return DeletedRunHistoryPage{}, lockErr
	}
	defer unlock()
	if err := s.reconcile(ctx); err != nil {
		return DeletedRunHistoryPage{}, err
	}
	return s.history.ListDeletedRunsPage(ctx, s.scenarioDir, statuses, cursor, snapshotFingerprint, pageSize)
}

func (s *RetentionService) listDeletedPageFromFiles(statuses []string, cursor, snapshotFingerprint string, pageSize int) (DeletedRunHistoryPage, error) {
	all, err := s.ListDeleted()
	if err != nil {
		return DeletedRunHistoryPage{}, err
	}
	statusSet := make(map[string]struct{}, len(statuses))
	for _, status := range statuses {
		statusSet[strings.TrimSpace(status)] = struct{}{}
	}
	filtered := make([]DeletedRun, 0, len(all))
	for _, run := range all {
		if len(statusSet) == 0 {
			filtered = append(filtered, run)
		} else if _, ok := statusSet[run.Status]; ok {
			filtered = append(filtered, run)
		}
	}
	encoded, err := json.Marshal(struct {
		Statuses []string
		Deleted  []DeletedRun
	}{Statuses: statuses, Deleted: filtered})
	if err != nil {
		return DeletedRunHistoryPage{}, err
	}
	digest := sha256.Sum256(encoded)
	fingerprint := hex.EncodeToString(digest[:])
	if snapshotFingerprint != "" && snapshotFingerprint != fingerprint {
		return DeletedRunHistoryPage{}, ErrDeletedRunHistoryChanged
	}
	start := 0
	if cursor != "" {
		found := false
		for i, run := range filtered {
			if run.RunID == cursor {
				start, found = i+1, true
				break
			}
		}
		if !found {
			return DeletedRunHistoryPage{}, ErrDeletedRunCursorNotFound
		}
	}
	end := min(start+pageSize, len(filtered))
	page := DeletedRunHistoryPage{Runs: make([]DeletedRunHistoryRecord, 0, end-start), SnapshotFingerprint: fingerprint}
	for _, run := range filtered[start:end] {
		page.Runs = append(page.Runs, DeletedRunHistoryRecord{RunID: run.RunID, Reason: string(run.Reason), Status: run.Status, DeletedAt: run.DeletedAt})
	}
	if end < len(filtered) && end > start {
		page.NextCursor = filtered[end-1].RunID
	}
	return page, nil
}

func noTombstones(entries []os.DirEntry) bool {
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			return false
		}
	}
	return true
}

func (s *RetentionService) delete(ctx context.Context, runID string, reason DeletionReason, status string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.tombstoneDir(), 0o755); err != nil {
		return err
	}
	tombstonePath := filepath.Join(s.tombstoneDir(), sharedartifacts.SanitizeFilename(runID)+".json")
	if status == "" {
		status = "unknown"
	}
	if !validDeletionStatus(status) {
		return fmt.Errorf("invalid deleted run status %q", status)
	}
	if s.history != nil {
		if err := s.history.BeginDeletedRun(ctx, s.scenarioDir, runID, string(reason), status); err != nil {
			return fmt.Errorf("journal deletion intent for %s: %w", runID, err)
		}
		return s.finishIndexedDeletion(ctx, DeletedRunHistoryRecord{RunID: runID, Reason: string(reason), Status: status})
	}
	tombstone := retentionTombstone{RunID: runID, CreatedAt: s.now().UTC(), Reason: string(reason), Status: status}
	if err := writeTombstone(tombstonePath, tombstone); err != nil {
		return err
	}
	if err := s.deleteFootprint(runID); err != nil {
		return err
	}
	if err := s.deleteDetails(ctx, runID); err != nil {
		return err
	}
	if err := s.index.Remove(runID); err != nil {
		return err
	}
	tombstone.CompletedAt = s.now().UTC()
	return writeTombstone(tombstonePath, tombstone)
}

func writeTombstone(path string, tombstone retentionTombstone) error {
	payload, err := json.Marshal(tombstone)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tombstone-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(payload); err != nil {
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
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	if dirHandle, err := os.Open(dir); err == nil {
		_ = dirHandle.Sync()
		_ = dirHandle.Close()
	}
	return nil
}

func (s *RetentionService) deleteFootprint(runID string) error {
	if err := os.RemoveAll(sharedartifacts.RunDir(s.scenarioDir, runID)); err != nil {
		return err
	}
	return os.RemoveAll(sharedartifacts.RunLogsDir(s.scenarioDir, runID))
}

func (s *RetentionService) deleteDetails(ctx context.Context, runID string) error {
	if s.details == nil {
		return nil
	}
	if err := s.details.DeleteByRunID(ctx, runID); err != nil {
		return fmt.Errorf("delete execution detail for %s: %w", runID, err)
	}
	return nil
}

func (s *RetentionService) tombstoneDir() string {
	return filepath.Join(s.scenarioDir, sharedartifacts.CoverageRoot, "retention-tombstones")
}

func (s *RetentionService) lockLifecycle() (func(), error) {
	dir := s.tombstoneDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return s.openLifecycleLock(os.O_CREATE | os.O_RDWR)
}

func (s *RetentionService) lockLifecycleExisting() (func(), error) {
	return s.openLifecycleLock(os.O_RDWR)
}

func (s *RetentionService) openLifecycleLock(flags int) (func(), error) {
	dir := s.tombstoneDir()
	lockPath := filepath.Join(dir, ".lifecycle.lock")
	file, err := os.OpenFile(lockPath, flags, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open retention lifecycle lock: %w", err)
	}
	unlock, err := lockFile(file)
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("acquire retention lifecycle lock: %w", err)
	}
	return func() {
		unlock()
		_ = file.Close()
	}, nil
}

// DeleteRun remains the public run API but delegates to the lifecycle owner.
func DeleteRun(scenarioDir, runID string, force bool) error {
	return NewRetentionService(scenarioDir, DefaultRetentionPolicy()).Delete(context.Background(), runID, force)
}

func runFootprintBytes(scenarioDir, runID string) int64 {
	return dirSizeBytes(sharedartifacts.RunDir(scenarioDir, runID)) + dirSizeBytes(sharedartifacts.RunLogsDir(scenarioDir, runID))
}

func dirSizeBytes(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, infoErr := d.Info(); infoErr == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// Ensure the report stays deterministic for operator output if a future source
// supplies candidates out of index order.
func (r *RetentionReport) Sort() {
	sort.Strings(r.Eligible)
	sort.Strings(r.Deleted)
	sort.Strings(r.Kept)
	sort.Strings(r.TriggeredBounds)
}
