package retention

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	coreRetention "github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/executionartifactlock"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/capabilities"
)

// RunAutomaticRetention owns the delayed, bounded enforcement schedule.
func (s *Service) RunAutomaticRetention(ctx context.Context) {
	policy := config.Load().Retention
	if !policy.Enabled {
		return
	}
	budgets, err := configuredEvidenceBudgets(policy)
	if err != nil {
		if s.log != nil {
			s.log.WithError(err).Error("browser evidence retention configuration invalid")
		}
		return
	}
	ticker := time.NewTicker(policy.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			sweepCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
			release, lockErr := s.acquireRecoveryLock()
			if lockErr != nil {
				cancel()
				if s.log != nil {
					s.log.WithError(lockErr).Debug("automatic owner retention deferred while storage recovery is active")
				}
				continue
			}
			if err := s.EnforceEvidenceBudgets(sweepCtx, budgets, policy.KeepLatest); err != nil && s.log != nil {
				s.log.WithError(err).Warn("automatic owner retention sweep failed")
			}
			release()
			cancel()
		case <-ctx.Done():
			return
		}
	}
}

// configuredEvidenceBudgets reads the retained-capacity declarations storage-manager inventories.
func configuredEvidenceBudgets(policy config.RetentionConfig) (map[string]coreRetention.Budget, error) {
	path, err := capabilities.ManifestPath()
	if err != nil {
		return nil, err
	}
	specs, err := coreRetention.LoadSpecs(coreRetention.ScenarioConfig{ManifestPath: path})
	if err != nil {
		return nil, err
	}
	budgets := make(map[string]coreRetention.Budget)
	for _, spec := range specs {
		b := spec.Budget
		var limits coreRetention.Budget
		switch b.Name {
		case "recordings":
			limits = policy.Recordings
		case "captures":
			limits = policy.Captures
		default:
			continue
		}
		if limits.HasAgeBound() {
			b.MaxAge = limits.MaxAge
		}
		if limits.HasByteBound() {
			b.MaxBytes = limits.MaxBytes
		}
		if !b.HasAgeBound() || !b.HasByteBound() {
			return nil, fmt.Errorf("%s retention requires age and byte bounds", b.Name)
		}
		budgets[b.Name] = b
	}
	if len(budgets) != 2 {
		return nil, errors.New("recordings and captures retention declarations are required")
	}
	return budgets, nil
}

func (s *Service) EnforceEvidenceBudget(ctx context.Context, name string, budget coreRetention.Budget, keep int) (coreRetention.Result, error) {
	if err := requireLocalArchive(ctx); err != nil {
		return coreRetention.Result{}, err
	}
	root := s.recordingsRoot
	if name == "captures" {
		root = s.capturesRoot
	}
	if strings.TrimSpace(root) == "" {
		return coreRetention.Result{}, fmt.Errorf("%s root is not configured", name)
	}
	batch := config.Load().Retention.BatchSize
	var groups []string
	if name == "recordings" {
		groups = []string{"artifacts"}
		if err := s.reconcileErasures(ctx, batch); err != nil {
			return coreRetention.Result{}, err
		}
	}
	var hold error
	pruner, err := coreRetention.NewDirectoryPruner(coreRetention.DirectoryConfig{
		Path: root, MaxItems: batch, KeepLatest: keep, ExpandDirs: groups,
		Eligible: func(ctx context.Context, path string) (bool, error) {
			if EvidenceActive(path) || EvidenceActive("execution:"+filepath.Base(path)) {
				return false, nil
			}
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return false, nil
			}
			if name == "captures" {
				eligible, err := s.captureEligible(ctx, path)
				if errors.Is(err, ErrExactExternalArtifacts) || errors.Is(err, ErrExactInventoryInvalid) {
					hold = err
					return false, nil
				}
				return eligible, err
			}
			id, err := parseExecutionDirectoryID(path)
			if err != nil {
				return false, nil
			}
			if s.store == nil {
				return false, errors.New("execution repository unavailable")
			}
			if err := recordingHold(root, id); err != nil {
				hold = err
				return false, nil
			}
			exec, err := s.store.GetExecution(ctx, id)
			if errors.Is(err, database.ErrNotFound) {
				// An unindexed directory may belong to an export still starting.
				return time.Since(info.ModTime()) >= time.Hour, nil
			}
			if err != nil {
				return false, err
			}
			return exec != nil && database.IsTerminalStatus(exec.Status), nil
		},
		RemoveHook: func(path string, remove func() error) error {
			removeWithEvidence := func(lockCtx context.Context) error {
				return WithInactiveEvidence([]string{path, "execution:" + filepath.Base(path)}, func() error {
					if name != "recordings" {
						if _, err := captureEvidence(path); err != nil {
							return err
						}
						return remove()
					}
					return s.removeBudgetEntry(lockCtx, path, remove)
				})
			}
			if name != "recordings" {
				return removeWithEvidence(ctx)
			}
			id, err := parseExecutionDirectoryID(path)
			if err != nil {
				return err
			}
			return executionartifactlock.WithLock(ctx, root, id, removeWithEvidence)
		},
	})
	if err != nil {
		return coreRetention.Result{}, err
	}
	result, err := pruner.Prune(ctx, budget)
	if hold != nil && s.log != nil {
		s.log.WithField("budget", name).WithError(hold).Warn("Browser evidence retained for storage review")
	}
	return result, err
}

// The budget includes detached artifact bundles under artifacts/<id>.
// Removing one of those bundles cannot retire the main execution record.
func (s *Service) removeBudgetEntry(ctx context.Context, path string, remove func() error) error {
	id, err := parseExecutionDirectoryID(path)
	if err != nil {
		return err
	}
	if s.store == nil {
		return errors.New("execution repository unavailable")
	}
	if err := recordingHold(s.recordingsRoot, id); err != nil {
		return err
	}
	entry, err := s.store.GetExecution(ctx, id)
	if errors.Is(err, database.ErrNotFound) {
		return remove()
	}
	if err != nil {
		return err
	}
	if entry == nil || entry.ID != id || !database.IsTerminalStatus(entry.Status) {
		return errors.New("execution changed during retention")
	}
	dir, safe := resolveArtifactDir(filepath.Clean(s.recordingsRoot), entry)
	if !safe {
		return errors.New(ReasonUnsafePath)
	}
	if path != dir {
		if path == filepath.Join(s.recordingsRoot, "artifacts", id.String()) {
			return remove()
		}
		return errors.New(ReasonUnsafePath)
	}
	return s.removeExecution(ctx, entry, path, remove)
}

func parseExecutionDirectoryID(path string) (uuid.UUID, error) {
	return uuid.Parse(filepath.Base(path))
}

func (s *Service) EnforceEvidenceBudgets(ctx context.Context, budgets map[string]coreRetention.Budget, keep int) error {
	if err := requireLocalArchive(ctx); err != nil {
		return err
	}
	var cycleErr error
	for _, name := range []string{"recordings", "captures"} {
		result, err := s.EnforceEvidenceBudget(ctx, name, budgets[name], keep)
		if err != nil {
			cycleErr = errors.Join(cycleErr, fmt.Errorf("%s: %w", name, err))
		}
		if s.log != nil {
			s.log.WithFields(map[string]interface{}{"budget": name, "used_bytes": result.After.Bytes,
				"max_bytes": budgets[name].MaxBytes, "freed_bytes": result.FreedBytes,
				"deleted": result.Deleted, "incomplete": result.Incomplete}).Info("browser evidence retention cycle")
		}
	}
	namespace, err := storage.ScenarioNamespace("device-control")
	if err != nil {
		return errors.Join(cycleErr, err)
	}
	if err := coreRetention.RecordEnforcementReceipt(namespace, time.Now().UTC(), cycleErr); err != nil {
		cycleErr = errors.Join(cycleErr, err)
	}
	return cycleErr
}

func (s *Service) captureEligible(ctx context.Context, path string) (bool, error) {
	if EvidenceActive(path) {
		return false, nil
	}
	if s.store == nil {
		return false, errors.New("execution repository unavailable")
	}
	ids, err := captureEvidence(path)
	if err != nil {
		return false, err
	}
	indexed := false
	for _, id := range ids {
		exec, err := s.store.GetExecution(ctx, id)
		if errors.Is(err, database.ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		if exec != nil {
			indexed = true
			if !database.IsTerminalStatus(exec.Status) {
				return false, nil
			}
		}
	}
	if !indexed {
		info, err := os.Stat(path)
		if err != nil {
			return false, err
		}
		return time.Since(info.ModTime()) >= time.Hour, nil
	}
	return true, nil
}
