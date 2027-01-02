package retention

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/executionartifactlock"
)

// The routed SQLite repository owns these receipts. Non-persistent stores
// have no durable transaction to reconcile.
type erasureStore interface {
	RememberErasure(context.Context, *database.ExecutionIndex, string) error
	ForgetErasure(context.Context, uuid.UUID, string) error
	PendingErasures(context.Context, uuid.UUID, int) ([]database.PendingErasure, error)
}

func erasureKey(entry *database.ExecutionIndex, path string) string {
	h := sha256.New()
	_ = json.NewEncoder(h).Encode([]any{entry.ID, entry.WorkflowID, entry.Status, entry.ResultPath, entry.StartedAt.UnixNano(), filepath.Clean(path)})
	return hex.EncodeToString(h.Sum(nil))
}

var errRemovingFiles = errors.New("remove execution artifacts")

// removeExecution runs under the execution lock. Persist the intent, remove
// the authorized directory, then delete the row. Never lose the index if the
// filesystem refuses. An interrupted final commit leaves the intent for a
// bounded retry against the same row and an already absent directory.
func (s *Service) removeExecution(ctx context.Context, entry *database.ExecutionIndex, path string, remove func() error) error {
	journal, _ := s.store.(erasureStore)
	key := erasureKey(entry, path)
	if journal != nil {
		if err := journal.RememberErasure(ctx, entry, key); err != nil {
			return err
		}
	}
	err := remove()
	if err == nil && journal != nil {
		_, statErr := os.Lstat(path)
		if !errors.Is(statErr, os.ErrNotExist) {
			err = ErrExactVerificationFailed
		}
	}
	if err != nil {
		err = fmt.Errorf("%w: %w", errRemovingFiles, err)
		if journal != nil {
			return errors.Join(err, journal.ForgetErasure(ctx, entry.ID, key))
		}
		return err
	}
	return s.store.DeleteExecution(ctx, entry.ID)
}

func (s *Service) pendingErasure(ctx context.Context, entry *database.ExecutionIndex, path string) (bool, error) {
	journal, ok := s.store.(erasureStore)
	if !ok {
		return false, nil
	}
	rows, err := journal.PendingErasures(ctx, entry.ID, 1)
	return len(rows) == 1 && rows[0].ID == entry.ID && rows[0].Fingerprint == erasureKey(entry, path), err
}

// reconcileErasures never selects a new execution or removes files. A missing
// directory on its own is not authorization to delete a record.
func (s *Service) reconcileErasures(ctx context.Context, limit int) error {
	journal, ok := s.store.(erasureStore)
	if !ok {
		return nil
	}
	pending, err := journal.PendingErasures(ctx, uuid.Nil, limit)
	if err != nil {
		return err
	}
	for _, item := range pending {
		err := executionartifactlock.WithLock(ctx, s.recordingsRoot, item.ID, func(lockCtx context.Context) error {
			entry, err := s.store.GetExecution(lockCtx, item.ID)
			if errors.Is(err, database.ErrNotFound) {
				return journal.ForgetErasure(lockCtx, item.ID, item.Fingerprint)
			}
			if err != nil {
				return err
			}
			if entry == nil || entry.ID != item.ID || !database.IsTerminalStatus(entry.Status) {
				return journal.ForgetErasure(lockCtx, item.ID, item.Fingerprint)
			}
			path, safe := resolveArtifactDir(filepath.Clean(s.recordingsRoot), entry)
			if !safe || item.Fingerprint != erasureKey(entry, path) {
				return journal.ForgetErasure(lockCtx, item.ID, item.Fingerprint)
			}
			return s.retireMissingIndex(lockCtx, entry, path)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// The execution lock is already held. Never touch a recreated directory,
// even if the new contents share the old execution ID.
func (s *Service) retireMissingIndex(ctx context.Context, entry *database.ExecutionIndex, path string) error {
	return WithInactiveEvidence([]string{path, "execution:" + entry.ID.String()}, func() error {
		yes, err := s.pendingErasure(ctx, entry, path)
		if err != nil {
			return err
		}
		if !yes {
			return ErrExactPreviewChanged
		}
		_, err = os.Lstat(path)
		if err == nil {
			return s.store.(erasureStore).ForgetErasure(ctx, entry.ID, erasureKey(entry, path))
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return s.store.DeleteExecution(ctx, entry.ID)
	})
}
